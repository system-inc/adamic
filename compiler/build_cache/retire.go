package build_cache

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"sync/atomic"
	"time"
)

// A product's read sets are a union over every build that wrote one, and each set alone is acyclic where their union
// need not be: a product test's reads vary from run to run, so one probe read a sibling's product on the day the
// sibling happened to be in the cache, and the sibling's newest set read the probe's product back. Every set was valid
// when it was recorded and no set of either product was wrong, yet the next set recorded for the sibling would close a
// ring, which recordUnion refuses, and a product that can't record its set falls back untraced and unpublishes its tree
// (markdownblocks' whitespace probes, Dec 4, #7hmjmvm). The fix is to give up the older sets that close the ring, never
// to record one that does: a set reading its own product's component is never used by a lookup anyway (readComponents),
// so the one given up is a set no key would have chosen.
//
// retireRing finds the sets and recordUnion retires them, under the cache's graph lock and before it records the set,
// so a crash between the two leaves fewer sets, a miss, and never a ring. It retires nothing, and the ring refuses as
// it always did, when any set it would give up is pinned to this tree (a set settled after it reads its product by its
// bytes, #xjqwsad), was recorded since this process began (a sibling's build in this tree, whose reader may not have
// recorded yet), has no recording time that reads, or when a file along the way can't be read, or when a product would
// be left with no set that a lookup on this tree would use.
//
// A way back is broken by any of its edges, so every edge that can go is given up and the way is refused only when none
// can: a set recorded by this build on one edge never refuses a ring an older set on another edge would break. And a
// product's last sets may go when the lookup, asked in a fresh pass on this tree, finds that none of them values as
// recorded or has its product at the key it values to (ringWalk.unused): a seed's set over an input the tree has moved
// finds nothing, so giving it up loses nothing (#s3hvxxv, system_adamic_loom's ruling on Dec 4's rule).

// processStarted is when this process began: a set recorded at or after its second was recorded by this build. It is
// the wall clock's, as every set's recording time is, so a clock stepped across a recording reads that set older or
// newer than it is: a set judged recent is refused, a miss and no more, and one judged old is retired only when it is
// not pinned to this tree either, which no step of the clock changes. The tree builder could name the build's own
// start; until it does, a clock's step is the accepted miss.
var processStarted = time.Now()

// setsRetired counts the sets this process retired: a test asks it.
var setsRetired atomic.Int64

// maximumRetireRounds is the most rings one set's retirement breaks before it gives up and the set is refused. Each
// round finds the shortest way back and gives up the sets that make its edges. A var, so a test can lower it.
var maximumRetireRounds = 16

// readsProduct says whether set reads the product named product, as a product's set or a test's set reads one.
func readsProduct(set readSet, product string) bool {
	return slices.ContainsFunc(set.Entries, func(entry readEntry) bool {
		return (entry.Kind == "product" || entry.Kind == productKeyKind) && entry.Path == product
	})
}

// retirable says why set, a set of a product in cache, is never given up, "" when it may be.
func retirable(cache string, set readSet) string {
	if set.Pinned == pinTree(cache) {
		return "it's pinned to this tree"
	}
	recorded, parseError := time.Parse(time.RFC3339, set.Recorded)
	if parseError != nil {
		return fmt.Sprintf("its recording time %q doesn't read", set.Recorded)
	}
	if !recorded.Before(processStarted.Truncate(time.Second)) {
		return "it was recorded since this process began"
	}
	return ""
}

// retireRing is the older sets to give up, by name key and identity, so that a set of nameKey reading the product from
// is no ring through the recorded sets: each round, the sets of the shortest way back from from to nameKey that carry
// its edges that can go, all of a file's that read the next product on each, and the rounds again until none is
// left. The reason it can't come back instead, "" when it can: nothing is given up unless every ring can be broken,
// and the sets of a product are never all given up unless none of them is one a lookup on this tree (root) would use.
func retireRing(root, cache, from, nameKey string) (map[string]map[string]readSet, string) {
	walk := &ringWalk{
		root:  root,
		cache: cache,
		files: map[string]readsFile{},
		gone:  map[string]map[string]bool{},
		plan:  map[string]map[string]readSet{},
	}
	for range maximumRetireRounds {
		way, pathError := walk.path(from, nameKey)
		switch {
		case pathError != nil:
			return nil, fmt.Sprintf("a file on the way can't be read (%v)", pathError)
		case way == nil:
			return walk.plan, ""
		case len(way) == 1:
			return nil, "the set reads its own product"
		}
		// A way is broken once any edge of it is given up: every edge that can go does, and the way is refused only
		// when none can, so a set this build recorded on one edge never refuses a ring an older set on another would
		// break.
		given, firstWhy := 0, ""
		for index := 0; index+1 < len(way); index++ {
			switch why := walk.giveEdge(way[index], way[index+1]); {
			case why == "":
				given++
			case firstWhy == "":
				firstWhy = why
			}
		}
		if given == 0 {
			return nil, firstWhy
		}
	}
	return nil, fmt.Sprintf("more than %d rings", maximumRetireRounds)
}

// applyRetirements gives up plan's sets, each product's in one write of its file, in name key order: the sets leave and
// their identities are recorded in the file's Retired (readsFile.retire), so the build cache's own copy, which this
// process doesn't write, never brings them back. It says each in the build's log.
func applyRetirements(cache, nameKey string, plan map[string]map[string]readSet) error {
	return retireSets(
		cache,
		fmt.Sprintf("which read a product that reads %s back through recorded sets", nameKey[:min(12, len(nameKey))]),
		plan,
		nil,
	)
}

// retireSets is applyRetirements for any reason: because is what each set's line in the build's log says after its
// recording time. With traces named (retireTraces) a file drops only the sets of those traces, whatever other set
// shares an identity with one of them.
//
// It gives up every product's sets or none: before it writes anything it keeps each file as it stands, and when a write
// fails it puts back the files it already wrote, so a failure never leaves some of a trace's sets retired and the rest
// reading them. The count and the log lines come after the last write.
func retireSets(cache, because string, plan map[string]map[string]readSet, traces []string) error {
	owners := slices.Sorted(maps.Keys(plan))
	kept := map[string][]byte{}
	for _, owner := range owners {
		content, readError := os.ReadFile(readsPath(cache, owner))
		switch {
		case errors.Is(readError, fs.ErrNotExist):
			kept[owner] = nil
		case readError != nil:
			return fmt.Errorf(
				"reading product %s's sets before retiring them: %w",
				owner[:min(12, len(owner))],
				readError,
			)
		default:
			kept[owner] = content
		}
	}
	for index, owner := range owners {
		ids := map[string]bool{}
		for id := range plan[owner] {
			ids[id] = true
		}
		if withReadsError := withReads(cache, owner, func(file *readsFile) error {
			file.retire(ids, traces)
			return nil
		}); withReadsError != nil {
			failure := fmt.Errorf("retiring product %s's sets: %w", owner[:min(12, len(owner))], withReadsError)
			for _, written := range owners[:index+1] {
				if restoreError := restoreReads(cache, written, kept[written]); restoreError != nil {
					failure = errors.Join(failure, restoreError)
				}
			}
			return failure
		}
	}
	for _, owner := range owners {
		for _, id := range slices.Sorted(maps.Keys(plan[owner])) {
			set := plan[owner][id]
			note(
				"reads %s: retired set %s (recorded %s), %s",
				owner[:min(12, len(owner))],
				set.Key[:min(12, len(set.Key))],
				set.Recorded,
				because,
			)
			setsRetired.Add(1)
		}
	}
	return nil
}

// restoreReads puts nameKey's read set file in cache back as content, the bytes it held before a retirement wrote it,
// or takes it away when it held none (content nil), writing as withReads does: whole, by rename.
func restoreReads(cache, nameKey string, content []byte) error {
	path := readsPath(cache, nameKey)
	if content == nil {
		if removeError := os.Remove(path); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
			return fmt.Errorf("putting product %s's sets back: %w", nameKey[:min(12, len(nameKey))], removeError)
		}
		return nil
	}
	temporary, createError := os.CreateTemp(cache, ".reads-")
	if createError != nil {
		return fmt.Errorf("putting product %s's sets back: %w", nameKey[:min(12, len(nameKey))], createError)
	}
	_, writeError := temporary.Write(content)
	if writeError == nil {
		writeError = temporary.Close()
	}
	if writeError == nil {
		writeError = os.Rename(temporary.Name(), path)
	}
	if writeError != nil {
		return errors.Join(
			fmt.Errorf("putting product %s's sets back: %w", nameKey[:min(12, len(nameKey))], writeError),
			os.Remove(temporary.Name()),
		)
	}
	return nil
}
