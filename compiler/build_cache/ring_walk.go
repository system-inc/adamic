package build_cache

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/system-inc/adamic/compiler/build_cache/location"
)

// A ringWalk is the recorded sets of a cache as retireRing reads them, each file once, less the sets it has decided to
// give up.
type ringWalk struct {
	root  string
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
	sets, why := walk.canGive(owner, set)
	if why != "" {
		return why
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

// canGive is the sets that go with set if it is given up, and why they can't, "": give's check, without giving.
func (walk *ringWalk) canGive(owner string, set readSet) ([]readSet, string) {
	sets := []readSet{set}
	for _, place := range location.ReadPlaces(readsPath(walk.cache, owner)) {
		file, readsAtError := readsAt(place)
		if readsAtError != nil {
			return nil, fmt.Sprintf("a file on the way can't be read (%v)", readsAtError)
		}
		for _, other := range file.Sets {
			if sameEntries(other.Entries, set.Entries) {
				sets = append(sets, other)
			}
		}
	}
	for _, one := range sets {
		if why := retirable(walk.cache, one); why != "" {
			return nil, fmt.Sprintf(
				"product %s's set %s reads a product on the way, and %s",
				owner[:min(12, len(owner))],
				one.Key[:min(12, len(one.Key))],
				why,
			)
		}
	}
	return sets, ""
}

// giveEdge gives up every set of owner's that the walk still holds and that reads read, the edge from owner to read,
// and says why it can't, "", leaving the walk as it was: one of those sets can't go (canGive), or owner would be left
// with no set and one of the sets it loses, these or any given earlier, is one a lookup would use (unused).
func (walk *ringWalk) giveEdge(owner, read string) string {
	file, fileError := walk.file(owner)
	if fileError != nil {
		return fmt.Sprintf("a file on the way can't be read (%v)", fileError)
	}
	kept := 0
	var given []readSet
	for _, set := range file.Sets {
		if walk.gone[owner][setId(set)] {
			continue
		}
		if !readsProduct(set, read) {
			kept++
			continue
		}
		if _, why := walk.canGive(owner, set); why != "" {
			return why
		}
		given = append(given, set)
	}
	if kept == 0 && !walk.unused(owner, append(slices.Collect(maps.Values(walk.plan[owner])), given...)) {
		return fmt.Sprintf(
			"every set of product %s reads product %s, and a lookup would use one, so none would be left",
			owner[:min(12, len(owner))],
			read[:min(12, len(read))],
		)
	}
	for _, set := range given {
		if why := walk.give(owner, set); why != "" {
			return why
		}
	}
	return ""
}

// unused says whether no lookup on this tree would use any of sets, the last sets of the product nameKey: the lookup,
// asked in a fresh pass (productMemo's freshLookups, as entryValued asks it), finds that the set doesn't value as it
// recorded, or that no product is at the key it values to. Giving up such a set loses no find the tree had, so the rule
// that a product is never left with no set stands only for a set that does value (#s3hvxxv, system_adamic_loom's
// ruling). A set the lookup can't value at all, an error naming a product with none for this tree among them, is one it
// doesn't use.
func (walk *ringWalk) unused(nameKey string, sets []readSet) bool {
	for _, set := range sets {
		pass := productMemo{freshLookups: &productLookup{done: true}}
		evaluated, evaluateError := evaluate(walk.root, walk.cache, nameKey, set, 0, pass)
		if evaluateError != nil || len(differing(set, evaluated)) > 0 {
			continue
		}
		if _, placed := existingPlace(filepath.Join(walk.cache, evaluated.key)); !placed {
			continue
		}
		return false
	}
	return len(sets) > 0
}
