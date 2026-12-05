package build_cache

import (
	"fmt"
	"maps"
	"slices"
	"sync/atomic"
	"time"

	"github.com/system-inc/adamic/internal/build_cache/location"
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
// be left with no set at all.

// processStarted is when this process began: a set recorded at or after its second was recorded by this build. It is
// the wall clock's, as every set's recording time is, so a clock stepped across a recording reads that set older or
// newer than it is: a set judged recent is refused, a miss and no more, and one judged old is retired only when it is
// not pinned to this tree either, which no step of the clock changes. The tree builder could name the build's own
// start; until it does, a clock's step is the accepted miss.
var processStarted = time.Now()

// setsRetired counts the sets this process retired: a test asks it.
var setsRetired atomic.Int64

// maxRetireRounds is the most rings one set's retirement breaks before it gives up and the set is refused. Each round
// finds the shortest way back and gives up the sets that make its edges. A var, so a test can lower it.
var maxRetireRounds = 16

// A ringWalk is the recorded sets of a cache as retireRing reads them, each file once, less the sets it has decided to
// give up.
type ringWalk struct {
	cache string
	files map[string]readsFile
	gone  map[string]map[string]bool
	// plan is the sets given up, by name key and identity.
	plan map[string]map[string]readSet
}

// file is nameKey's recorded sets (loadReads), read once.
func (walk *ringWalk) file(nameKey string) (readsFile, error) {
	if file, ok := walk.files[nameKey]; ok {
		return file, nil
	}
	file, loadReadsError := loadReads(walk.cache, nameKey)
	if loadReadsError != nil {
		return readsFile{}, loadReadsError
	}
	walk.files[nameKey] = file
	return file, nil
}

// readsProduct says whether set reads the product named product, as a product's set or a test's set reads one.
func readsProduct(set readSet, product string) bool {
	return slices.ContainsFunc(set.Entries, func(entry readEntry) bool {
		return (entry.Kind == "product" || entry.Kind == productKeyKind) && entry.Path == product
	})
}

// path is the shortest way from name key from to name key to through the sets the walk still holds: every name key on
// it, from first, or nil when there is none. A file along the way that can't be read is its error, never no way.
func (walk *ringWalk) path(from, to string) ([]string, error) {
	parent := map[string]string{from: ""}
	next := []string{from}
	for len(next) > 0 {
		at := next[0]
		next = next[1:]
		if at == to {
			var way []string
			for name := at; name != ""; name = parent[name] {
				way = append(way, name)
			}
			slices.Reverse(way)
			return way, nil
		}
		file, fileError := walk.file(at)
		if fileError != nil {
			return nil, fileError
		}
		for _, set := range file.Sets {
			if walk.gone[at][setId(set)] {
				continue
			}
			for _, entry := range set.Entries {
				if entry.Kind != "product" && entry.Kind != productKeyKind {
					continue
				}
				if _, seen := parent[entry.Path]; !seen {
					parent[entry.Path] = at
					next = append(next, entry.Path)
				}
			}
		}
	}
	return nil, nil
}

// give puts set, a set of owner's, among the sets to give up, and says why it can't, "": it is held to retirable
// whatever the identity of another set already given up, so a set pinned to this tree that shares an identity with an
// older one is refused with it. The union of owner's places shows one set of the same entries, the newest, so each
// place's own file is read too and every set in it of the same entries goes with it: left in the older place, the next
// read of the union would bring it back and the ring would stand with the newer set already retired.
func (walk *ringWalk) give(owner string, set readSet) string {
	sets := []readSet{set}
	for _, place := range location.ReadPlaces(readsPath(walk.cache, owner)) {
		file, readsAtError := readsAt(place)
		if readsAtError != nil {
			return fmt.Sprintf("a file on the way can't be read (%v)", readsAtError)
		}
		for _, other := range file.Sets {
			if sameEntries(other.Entries, set.Entries) {
				sets = append(sets, other)
			}
		}
	}
	for _, one := range sets {
		if why := retirable(walk.cache, one); why != "" {
			return fmt.Sprintf(
				"product %s's set %s reads a product on the way, and %s",
				owner[:min(12, len(owner))],
				one.Key[:min(12, len(one.Key))],
				why,
			)
		}
	}
	if walk.gone[owner] == nil {
		walk.gone[owner], walk.plan[owner] = map[string]bool{}, map[string]readSet{}
	}
	for _, one := range sets {
		id := setId(one)
		walk.gone[owner][id], walk.plan[owner][id] = true, one
	}
	return ""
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
// its edges, all of a file's that read the next product on it, and the rounds again until none is left. The reason it
// can't come back instead, "" when it can: nothing is given up unless every ring can be broken, and the sets of a
// product are never all given up.
func retireRing(cache, from, nameKey string) (map[string]map[string]readSet, string) {
	walk := &ringWalk{
		cache: cache,
		files: map[string]readsFile{},
		gone:  map[string]map[string]bool{},
		plan:  map[string]map[string]readSet{},
	}
	for range maxRetireRounds {
		way, pathError := walk.path(from, nameKey)
		switch {
		case pathError != nil:
			return nil, fmt.Sprintf("a file on the way can't be read (%v)", pathError)
		case way == nil:
			return walk.plan, ""
		case len(way) == 1:
			return nil, "the set reads its own product"
		}
		for index := 0; index+1 < len(way); index++ {
			owner, read := way[index], way[index+1]
			file, fileError := walk.file(owner)
			if fileError != nil {
				return nil, fmt.Sprintf("a file on the way can't be read (%v)", fileError)
			}
			for _, set := range file.Sets {
				if !readsProduct(set, read) {
					continue
				}
				if why := walk.give(owner, set); why != "" {
					return nil, why
				}
			}
			kept := 0
			for _, set := range file.Sets {
				if !walk.gone[owner][setId(set)] {
					kept++
				}
			}
			if kept == 0 {
				return nil, fmt.Sprintf(
					"every set of product %s reads product %s, so none would be left",
					owner[:min(12, len(owner))],
					read[:min(12, len(read))],
				)
			}
		}
	}
	return nil, fmt.Sprintf("more than %d rings", maxRetireRounds)
}

// applyRetirements gives up plan's sets, each product's in one write of its file, in name key order: the sets leave and
// their identities are recorded in the file's Retired (readsFile.retire), so the build cache's own copy, which this
// process doesn't write, never brings them back. It says each in the build's log.
func applyRetirements(cache, nameKey string, plan map[string]map[string]readSet) error {
	for _, owner := range slices.Sorted(maps.Keys(plan)) {
		ids := map[string]bool{}
		for id := range plan[owner] {
			ids[id] = true
		}
		if withReadsError := withReads(cache, owner, func(file *readsFile) error {
			file.retire(ids)
			return nil
		}); withReadsError != nil {
			return fmt.Errorf("retiring product %s's sets: %w", owner[:min(12, len(owner))], withReadsError)
		}
		for _, id := range slices.Sorted(maps.Keys(plan[owner])) {
			set := plan[owner][id]
			note(
				"reads %s: retired set %s (recorded %s), which read a product that reads %s back through recorded sets",
				owner[:min(12, len(owner))],
				set.Key[:min(12, len(set.Key))],
				set.Recorded,
				nameKey[:min(12, len(nameKey))],
			)
			setsRetired.Add(1)
		}
	}
	return nil
}
