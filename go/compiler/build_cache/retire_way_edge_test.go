package build_cache

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// retirePlace makes the product of nameKey's set, valued on this tree, as a build would have placed it: the directory
// at the key the set values to, which is where a lookup finds it.
func retirePlace(test *testing.T, rig *rig, nameKey string, set readSet) string {
	test.Helper()
	evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
	if evaluateError != nil {
		test.Fatal(evaluateError)
	}
	write(test, filepath.Join(rig.cache, evaluated.key), "out", "a product")
	return evaluated.key
}

// recordReadingA records the new set of product B that reads product A, as a retry's build does once it has read A.
func recordReadingA(rig *rig, productA, productB string) (readSet, error) {
	set := readSet{
		Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: productA}}),
	}
	recorded, _, _, recordUnionError := recordUnion(rig.root, rig.cache, productB, "probe", set, placingIn(rig.cache))
	return recorded, recordUnionError
}

// A way back through recorded sets is broken by any edge of it that can go, so a set this build recorded on one edge
// doesn't refuse a ring an older set on another edge breaks: product A has a set reading C that was recorded by this
// process (it can't go) and a sibling, C has an old set reading B and a sibling, and B's new set reads A. The way A,
// C, B is broken at C's edge to B, A keeps its set, and B's set is recorded with C's file left holding its sibling.
// Mutant: every edge of a way must be given up or the way is refused (the whole recording is refused, naming the set
// recorded since this process began).
// Not parallel: newRig changes the working directory and the build environment.
func TestAWayBackIsBrokenByAnEdgeThatCanGoWhenAnotherCant(test *testing.T) {
	productA, productB, productC := retireKey(0xa), retireKey(0xb), retireKey(0xc)
	rig := newRig(test)
	recent := retireReading(0x22, productC)
	recent.Recorded = time.Now().UTC().Format(time.RFC3339)
	sibling := retirePlain(0x11)
	old := retireReading(0x23, productB)
	writeReadsFile(test, rig.cache, productA, readsFile{Sets: []readSet{recent, sibling}})
	writeReadsFile(test, rig.cache, productC, readsFile{Sets: []readSet{old, sibling}})
	writeReadsFile(test, rig.cache, productB, readsFile{Sets: []readSet{retirePlain(0x33)}})
	// A's sibling is the set a lookup finds A's product by, so B's new set can be valued once the ring is gone.
	retirePlace(test, rig, productA, sibling)
	forgetHeldForLife()
	retiredBefore := setsRetired.Load()
	recorded, recordError := recordReadingA(rig, productA, productB)
	if recordError != nil {
		test.Fatalf("B's set reading A, whose way back has an old edge, was refused: %v", recordError)
	}
	afterA, loadReadsError := loadReads(rig.cache, productA)
	if loadReadsError != nil || len(afterA.Sets) != 2 || len(afterA.Retired) != 0 {
		test.Errorf("A's file is %+v (%v), want both its sets and nothing retired", afterA, loadReadsError)
	}
	afterC, loadReadsError := loadReads(rig.cache, productC)
	if loadReadsError != nil || len(afterC.Sets) != 1 || afterC.Sets[0].Key != sibling.Key ||
		!slices.Equal(afterC.Retired, []string{setId(old)}) {
		test.Errorf("C's file is %+v (%v), want the sibling alone and the old set retired", afterC, loadReadsError)
	}
	afterB, loadReadsError := loadReads(rig.cache, productB)
	if loadReadsError != nil || len(afterB.Sets) == 0 || afterB.Sets[0].Key != recorded.Key {
		test.Errorf("B's sets are %+v (%v), want the new set %s first", afterB.Sets, loadReadsError, recorded.Key)
	}
	if back := readsBackTo(rig.cache, productA, productB); back != "" {
		test.Errorf("a ring is left after the retirement: %s", back)
	}
	if retired := setsRetired.Load() - retiredBefore; retired != 1 {
		test.Errorf("%d sets retired, want 1", retired)
	}
}

// A way whose every edge is a set recorded by this build is refused as it always was, with the cache's files as they
// were: product A's only way back to B is a set recorded since this process began, beside a sibling.
// Not parallel: newRig changes the working directory and the build environment.
func TestAWayBackWhoseEveryEdgeIsRecentIsStillRefused(test *testing.T) {
	productA, productB := retireKey(0xa), retireKey(0xb)
	rig := newRig(test)
	recent := retireReading(0x22, productB)
	recent.Recorded = time.Now().UTC().Format(time.RFC3339)
	writeReadsFile(test, rig.cache, productA, readsFile{Sets: []readSet{recent, retirePlain(0x11)}})
	writeReadsFile(test, rig.cache, productB, readsFile{Sets: []readSet{retirePlain(0x33)}})
	forgetHeldForLife()
	files, retiredBefore := cacheFiles(test, rig.cache), setsRetired.Load()
	_, recordError := recordReadingA(rig, productA, productB)
	if recordError == nil || !strings.Contains(recordError.Error(), "it was recorded since this process began") {
		test.Fatalf("B's set was recorded or refused for another reason: %v", recordError)
	}
	if after := cacheFiles(test, rig.cache); !maps.Equal(after, files) {
		test.Errorf("a refused set changed the cache's files:\nbefore %q\nafter  %q", files, after)
	}
	if retired := setsRetired.Load() - retiredBefore; retired != 0 {
		test.Errorf("%d sets were retired by a recording that was refused", retired)
	}
}
