package build_cache

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache/location"
)

// noProductValue is what a read set in these tests records of a product no set gives: no product directory in the
// cache has bytes that value so.
const noProductValue = "bbbbbbbbbbbbbbbb"

// tracedSetsOfT1 is how many sets of trace t1 writeTracedChain writes: two for each of products one to six.
const tracedSetsOfT1 = 12

// lostValueWhy is what RetireTraces says when a reader outside the traces would lose the value it recorded.
const lostValueWhy = "by a value only the traces' sets give the lookup"

// guardedSetsOfT1 is how many sets of trace t1 writeReaderOfProductThree writes, both in product three.
const guardedSetsOfT1 = 2

// tracedKey is a key whose first four hex digits are number, so the twelve characters a message names a key by tell one
// from the next.
func tracedKey(number int) string {
	return fmt.Sprintf("%04x%060x", number, 0)
}

// tracedProduct is the name key of product number.
func tracedProduct(number int) string {
	return tracedKey(0xa000 + number)
}

// tracedSetKey is the key of the variant-th set of product number.
func tracedSetKey(number, variant int) string {
	return tracedKey(0x5000 + number*0x10 + variant)
}

// tracedSet is a set of key recorded retireOld under trace that reads go.mod and entries.
func tracedSet(trace, key string, entries ...readEntry) readSet {
	return readSet{
		Recorded: retireOld,
		Key:      key,
		Trace:    trace,
		Entries:  slices.Concat([]readEntry{{Kind: "content", Path: "go.mod", Value: "aaaaaaaaaaaaaaaa"}}, entries),
	}
}

// tracedRead is the entry that reads product number by a value no product has (noProductValue).
func tracedRead(number int) readEntry {
	return readEntry{Kind: "product", Path: tracedProduct(number), Value: noProductValue}
}

// tracedReader is product seven's one set, of trace t0: it reads products one to six, and three by the entry given.
func tracedReader(three readEntry) readSet {
	var entries []readEntry
	for number := 1; number <= 6; number++ {
		if number == 3 {
			entries = append(entries, three)
		} else {
			entries = append(entries, tracedRead(number))
		}
	}
	return tracedSet("t0", tracedSetKey(7, 1), entries...)
}

// writeTracedChain writes into cache the read sets of a refused run of trace t1 as the real clique leaves them, and
// says the sets of t1 by product number. Each of products one to six holds two sets of t1: a pinned one that reads the
// products before it by `product` entries, so product six reads back to product one, and an unpinned one that reads
// other.txt. Product three also holds a set of trace t0, key variant three, that reads products one and two, and
// product seven one set of trace t0 that reads products one to six (tracedReader).
func writeTracedChain(test *testing.T, cache string) map[int][]readSet {
	test.Helper()
	retiring := map[int][]readSet{}
	for number := 1; number <= 6; number++ {
		var reads []readEntry
		for earlier := 1; earlier < number; earlier++ {
			reads = append(reads, tracedRead(earlier))
		}
		chain := tracedSet("t1", tracedSetKey(number, 1), reads...)
		chain.Pinned = pinTree(cache)
		loose := tracedSet(
			"t1",
			tracedSetKey(number, 2),
			readEntry{Kind: "content", Path: "other.txt", Value: "aaaaaaaaaaaaaaaa"},
		)
		retiring[number] = []readSet{chain, loose}
		sets := []readSet{chain, loose}
		if number == 3 {
			sets = append(sets, tracedSet("t0", tracedSetKey(3, 3), tracedRead(1), tracedRead(2)))
		}
		writeReadsFile(test, cache, tracedProduct(number), readsFile{Sets: sets})
	}
	writeReadsFile(test, cache, tracedProduct(7), readsFile{Sets: []readSet{tracedReader(tracedRead(3))}})
	return retiring
}

// madeSet records into cache, as nameKey's newest set, a set of trace that reads reads (entries that read no product,
// or product entries by name key with no value yet), and makes its product: the set evaluates on rig's tree
// (evaluate), its key is the key it evaluated to, each entry carries shortValue of what it evaluated to (as
// recordUnion fills them), and a directory under that key in cache holds content as its one file, so the lookup finds
// the product where the set's evaluation puts it. A product entry needs the upstream's product to exist already, so
// products are made in dependency order, and it takes the value of the newest set of its upstream whose product
// exists at that moment. It returns the set and the value a `product` entry reading it records: shortValue of
// productDigest of that directory. Two sets of one product need different keys, so they differ in an entry the tree
// values differently.
func madeSet(
	test *testing.T,
	rig *rig,
	cache, nameKey, trace, content string,
	pinned bool,
	reads ...readEntry,
) (readSet, string) {
	test.Helper()
	set := readSet{
		Recorded: retireOld,
		Trace:    trace,
		Entries:  sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}}, reads),
	}
	forgetHeldForLife()
	evaluated, evaluateError := evaluate(rig.root, cache, nameKey, set, 0, nil)
	if evaluateError != nil {
		test.Fatalf("product %s's set of trace %s doesn't evaluate on the tree: %v", nameKey[:12], trace, evaluateError)
	}
	set.Key = evaluated.key
	for index := range set.Entries {
		set.Entries[index].Value = shortValue(evaluated.values[index])
	}
	write(test, filepath.Join(cache, set.Key), "out", content)
	digest, digestError := productDigest(filepath.Join(cache, set.Key))
	if digestError != nil {
		test.Fatal(digestError)
	}
	if pinned {
		set.Pinned = pinTree(cache)
	}
	file, loadReadsError := loadReads(cache, nameKey)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	file.Sets = append([]readSet{set}, file.Sets...)
	writeReadsFile(test, cache, nameKey, file)
	return set, shortValue(digest)
}

// writeReaderOfProductThree writes into rig's cache the layout the guard's tests share, and leaves out the rest of
// writeTracedChain since nothing here reads it. Product three holds, newest first, a pinned set of t1 and a loose one
// of t1 (reading notes.txt), both giving the bytes x, and under them a stand-in set of t0 (reading source/a.c, so its
// key is its own) whose product holds standInContent. Product seven holds one set of t0 that reads product three by
// readKind, which values product three as the pinned set of t1 does, since it is the newest whose product exists. It
// returns the stand-in, the two sets of t1 (guardedSetsOfT1) and the reader.
func writeReaderOfProductThree(
	test *testing.T,
	rig *rig,
	standInContent, readKind string,
) (readSet, []readSet, readSet) {
	test.Helper()
	standIn, _ := madeSet(
		test,
		rig,
		rig.cache,
		tracedProduct(3),
		"t0",
		standInContent,
		false,
		readEntry{Kind: "content", Path: "source/a.c"},
	)
	loose, _ := madeSet(
		test,
		rig,
		rig.cache,
		tracedProduct(3),
		"t1",
		"x",
		false,
		readEntry{Kind: "content", Path: "notes.txt"},
	)
	pinned, bytesValue := madeSet(test, rig, rig.cache, tracedProduct(3), "t1", "x", true)
	reader, _ := madeSet(
		test,
		rig,
		rig.cache,
		tracedProduct(7),
		"t0",
		"reader",
		false,
		readEntry{Kind: readKind, Path: tracedProduct(3)},
	)
	// The reader records what the pinned set of t1 gives, so a retire of t1 leaves it asking the stand-in.
	want := bytesValue
	if readKind == productKeyKind {
		want = shortValue(pinned.Key)
	}
	if index := slices.IndexFunc(reader.Entries, func(entry readEntry) bool {
		return entry.Path == tracedProduct(3)
	}); index < 0 || reader.Entries[index].Value != want {
		test.Fatalf("the reader of product three records %+v, want %s, the pinned set of t1's", reader.Entries, want)
	}
	return standIn, []readSet{pinned, loose}, reader
}

// tracedIdentities is the identities of sets, sorted, as a file lists them in Retired.
func tracedIdentities(sets ...readSet) []string {
	identities := make([]string, 0, len(sets))
	for _, set := range sets {
		identities = append(identities, setId(set))
	}
	slices.Sort(identities)
	return identities
}

// setsOfTrace is the first twelve characters of the key of every set of trace that products one to eight hold.
func setsOfTrace(test *testing.T, cache, trace string) []string {
	test.Helper()
	var held []string
	for number := 1; number <= 8; number++ {
		file, loadReadsError := loadReads(cache, tracedProduct(number))
		if loadReadsError != nil {
			test.Fatal(loadReadsError)
		}
		for _, set := range file.Sets {
			if set.Trace == trace {
				held = append(held, set.Key[:12])
			}
		}
	}
	return held
}

// retireTakesNothing asks RetireTraces for traces, as the run recording own, and holds it to giving up no set: zero,
// the reason it gives holding why (exactly none when why is empty), every file in cache as it was and the retired
// counter where it was.
func retireTakesNothing(test *testing.T, cache string, traces []string, own, why string) {
	test.Helper()
	files, retiredBefore := cacheFiles(test, cache), setsRetired.Load()
	count, gaveWhy := RetireTraces(cache, traces, own)
	if count != 0 {
		test.Errorf("RetireTraces gave up %d sets, want none", count)
	}
	if why == "" && gaveWhy != "" {
		test.Errorf("RetireTraces says %q, want no reason, since it had nothing to give up", gaveWhy)
	}
	if why != "" && !strings.Contains(gaveWhy, why) {
		test.Errorf("RetireTraces says %q, want a reason holding %q", gaveWhy, why)
	}
	if after := cacheFiles(test, cache); !maps.Equal(after, files) {
		test.Errorf("a retire that gave up nothing changed the cache's files:\nbefore %q\nafter  %q", files, after)
	}
	if retired := setsRetired.Load() - retiredBefore; retired != 0 {
		test.Errorf("%d sets were counted retired by a retire that gave up none", retired)
	}
}

// A run's sets are given up together, pinned or not: products one to six each hold two sets of trace t1, a pinned one
// that reads the products before it, the shape of the real clique, so no set can go alone, and an unpinned one, and
// product three also holds a set of trace t0 and product seven another that reads products one to six. A new set of
// product one reading product six is a ring before the retire. RetireTraces for t1 gives up all twelve and says no
// reason; after it no file holds a set of t1, product three keeps its t0 set and product seven its own, every
// product's file lists the identities it gave up, the ring is gone and the retired counter is up by twelve. Mutants:
// only the first set of each product's file retired (the second set of each is still there); every trace but the
// caller's own retired (the t0 sets go with them). The readers of product seven value no product the lookup finds, so
// the guard ignores them; the rig gives the guard a tree to ask on.
// Not parallel: newRig changes the working directory and the build environment.
func TestATracesSetsAreRetiredTogetherWhateverTheirPins(test *testing.T) {
	rig := newRig(test)
	cache := rig.cache
	retiring := writeTracedChain(test, cache)
	if readsBackTo(cache, tracedProduct(6), tracedProduct(1)) == "" {
		test.Fatal("the chain built for the test reads no way from product six back to product one")
	}
	retiredBefore := setsRetired.Load()
	count, why := RetireTraces(cache, []string{"t1"}, "t2")
	if count != tracedSetsOfT1 || why != "" {
		test.Fatalf("RetireTraces gave up %d sets with reason %q, want %d and none", count, why, tracedSetsOfT1)
	}
	if held := setsOfTrace(test, cache, "t1"); len(held) != 0 {
		test.Errorf("the files still hold sets of t1: %q", held)
	}
	for number := 1; number <= 6; number++ {
		file, loadReadsError := loadReads(cache, tracedProduct(number))
		if loadReadsError != nil {
			test.Fatal(loadReadsError)
		}
		if want := tracedIdentities(retiring[number]...); !slices.Equal(file.Retired, want) {
			test.Errorf("product %d lists %q as retired, want %q", number, file.Retired, want)
		}
	}
	for number, key := range map[int]string{3: tracedSetKey(3, 3), 7: tracedSetKey(7, 1)} {
		file, loadReadsError := loadReads(cache, tracedProduct(number))
		if loadReadsError != nil || len(file.Sets) != 1 || file.Sets[0].Key != key || file.Sets[0].Trace != "t0" {
			test.Errorf(
				"product %d holds %+v (%v), want its set of t0 %s alone",
				number,
				file.Sets,
				loadReadsError,
				key[:12],
			)
		}
	}
	if back := readsBackTo(cache, tracedProduct(6), tracedProduct(1)); back != "" {
		test.Errorf("a ring is left after the retire: %s", back)
	}
	if retired := setsRetired.Load() - retiredBefore; retired != tracedSetsOfT1 {
		test.Errorf("%d sets counted retired, want %d", retired, tracedSetsOfT1)
	}
}

// A retire is given up when a set of another trace reads a product by a value only the retired sets give the lookup.
// Product three holds two sets of t1 whose product has the bytes x and a stand-in set of t0 whose product has the bytes
// y, and product seven's set of t0 reads product three by the value of x, which the lookup finds through the newest set
// of t1. Without the sets of t1 the lookup finds y, so the reader would lose its value. RetireTraces for t1 gives up
// none, says which set reads which product, changes no file and counts none. Only the layout product three and seven
// need is built (writeReaderOfProductThree): nothing of the chain's other products is read here.
// Mutants: readersKeepTheirValues returning "" at its start (the guard dropped: the two sets are retired), the
// `hiddenTraces.Store(&tracesToHide)` taken out (the lookup finds the sets of t1 in both passes, so nothing is lost and
// the two sets are retired), and `entryValued` true once the lookup finds any product (the stand-in's y counts as the
// value).
// Not parallel: newRig changes the working directory and the build environment.
func TestARetireIsGivenUpWhenAnotherTracesReaderWouldLoseItsValue(test *testing.T) {
	rig := newRig(test)
	_, _, reader := writeReaderOfProductThree(test, rig, "y", "product")
	// The reason names the reader's product and set and the product it reads, each by its first twelve characters.
	retireTakesNothing(test, rig.cache, []string{"t1"}, "t2", lostValueWhy)
	_, why := RetireTraces(rig.cache, []string{"t1"}, "t2")
	for _, named := range []string{tracedProduct(7)[:12], reader.Key[:12], tracedProduct(3)[:12]} {
		if !strings.Contains(why, named) {
			test.Errorf("the reason %q doesn't name %s", why, named)
		}
	}
}

// A value another set of the product also gives the lookup holds the retire no more: the layout of the test before
// (writeReaderOfProductThree), a reader of product three recording the value of its pinned set of t1, and each row says
// what the stand-in set of t0 gives. A stand-in whose product has the same bytes and evaluates on the tree gives the
// value too (a reproducible product read by name from yesterday's traces), so the retire goes ahead: the two sets of t1
// go and product three's stand-in and product seven's reader stay. A stand-in whose product has other bytes gives
// another value, so the reader would lose its own: refused. A reader of kind `product key` records the key of the
// retired set, which no other set has even when the stand-in's product has the same bytes: refused. Mutant: the guard
// refusing every reader of a retired name key, whatever another set gives (the second row is refused).
// Not parallel: newRig changes the working directory and the build environment.
func TestAReadersValueAnotherSetAlsoGivesDoesNotHoldTheRetire(test *testing.T) {
	for _, testCase := range []struct {
		name           string
		standInContent string
		readKind       string
		retires        bool
	}{
		{"the stand-in's product has other bytes", "y", "product", false},
		{"the stand-in's product has the same bytes and evaluates", "x", "product", true},
		{"a product key no other set has", "x", productKeyKind, false},
	} {
		// Not parallel: newRig sets the build cache and trace variables through test.Setenv.
		test.Run(testCase.name, func(test *testing.T) {
			rig := newRig(test)
			standIn, retiring, reader := writeReaderOfProductThree(
				test,
				rig,
				testCase.standInContent,
				testCase.readKind,
			)
			if !testCase.retires {
				retireTakesNothing(test, rig.cache, []string{"t1"}, "t2", lostValueWhy)
				return
			}
			retiredBefore := setsRetired.Load()
			count, why := RetireTraces(rig.cache, []string{"t1"}, "t2")
			if count != guardedSetsOfT1 || why != "" {
				test.Errorf("RetireTraces gave up %d sets with reason %q, want %d", count, why, guardedSetsOfT1)
			}
			if held := setsOfTrace(test, rig.cache, "t1"); len(held) != 0 {
				test.Errorf("the files still hold sets of t1: %q", held)
			}
			for number, want := range map[int]readSet{3: standIn, 7: reader} {
				file, loadReadsError := loadReads(rig.cache, tracedProduct(number))
				if loadReadsError != nil || len(file.Sets) != 1 || file.Sets[0].Key != want.Key {
					test.Errorf(
						"product %d holds %+v (%v), want the set of t0 %s alone",
						number,
						file.Sets,
						loadReadsError,
						want.Key[:12],
					)
				}
			}
			file, loadReadsError := loadReads(rig.cache, tracedProduct(3))
			if want := tracedIdentities(retiring...); loadReadsError != nil || !slices.Equal(file.Retired, want) {
				test.Errorf("product three lists %q as retired (%v), want %q", file.Retired, loadReadsError, want)
			}
			if retired := setsRetired.Load() - retiredBefore; retired != guardedSetsOfT1 {
				test.Errorf("%d sets counted retired, want %d", retired, guardedSetsOfT1)
			}
		})
	}
}

// A stand-in the lookup would not use is no value for a reader to keep: the layout of the second row before, but the
// stand-in's recorded key is not the key it evaluates to. Its product is at the stored key, with the same bytes, and
// nothing is at the key it evaluates to, so counting the stored key's product would let the retire go ahead while the
// lookup, which finds a product where a set evaluates to, finds none and leaves the reader with no value. RetireTraces
// for t1 gives up none and changes no file. Mutants: `entryValued` true once the lookup finds any product, and the
// `hiddenTraces.Store(&tracesToHide)` taken out (each is retired here, as the first row of the test before is).
// Not parallel: newRig changes the working directory and the build environment.
func TestARetireTakesNothingWhenAStandInTheLookupWouldNotUseIsTheOnlyOtherWay(test *testing.T) {
	rig := newRig(test)
	standIn, _, _ := writeReaderOfProductThree(test, rig, "x", "product")
	storedKey := tracedSetKey(3, 4)
	if renameError := os.Rename(
		filepath.Join(rig.cache, standIn.Key),
		filepath.Join(rig.cache, storedKey),
	); renameError != nil {
		test.Fatal(renameError)
	}
	file, loadReadsError := loadReads(rig.cache, tracedProduct(3))
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	index := slices.IndexFunc(file.Sets, func(set readSet) bool { return set.Key == standIn.Key })
	if index < 0 {
		test.Fatalf("product three holds no set of key %s: %+v", standIn.Key[:12], file.Sets)
	}
	file.Sets[index].Key = storedKey
	writeReadsFile(test, rig.cache, tracedProduct(3), file)
	retireTakesNothing(test, rig.cache, []string{"t1"}, "t2", lostValueWhy)
}

// A retire gives up nothing, changes no file and counts none when a set of the traces was recorded since this process
// began (a sibling's build in this tree, whose reader may not have recorded yet). Product four's loose set of t1 is
// recorded now, so RetireTraces for t1 says so and leaves the other eleven. Mutant: the recorded-since check dropped
// (the twelve are retired).
// Not parallel: readsAlone sets the output directory and build log variables through test.Setenv.
func TestARetireTakesNothingWhenASetWasRecordedSinceThisProcessBegan(test *testing.T) {
	readsAlone(test)
	cache := test.TempDir()
	retiring := writeTracedChain(test, cache)
	recent := retiring[4][1]
	recent.Recorded = time.Now().UTC().Format(time.RFC3339)
	file, loadReadsError := loadReads(cache, tracedProduct(4))
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	file.Sets[1] = recent
	writeReadsFile(test, cache, tracedProduct(4), file)
	retireTakesNothing(test, cache, []string{"t1"}, "t2", "was recorded since this process began")
}

// A retire gives up nothing when a file can't be read, since what reads the traces' products is then unknown: product
// eight's file is not JSON, so RetireTraces for t1 says it can't be read and leaves all twelve sets. Mutant: the
// unreadable file skipped (the twelve are retired).
// Not parallel: readsAlone sets the output directory and build log variables through test.Setenv.
func TestARetireTakesNothingWhenAFileCannotBeRead(test *testing.T) {
	readsAlone(test)
	cache := test.TempDir()
	writeTracedChain(test, cache)
	write(test, cache, tracedProduct(8)+".reads", "not json at all")
	retireTakesNothing(test, cache, []string{"t1"}, "t2", "read sets can't be read")
}

// A retire gives up nothing when the trace this run is recording is among the traces: asked for t1 and t2 as the run
// recording t2, RetireTraces leaves the twelve sets of t1 and says why. Mutant: the check of the caller's own trace
// dropped (the sets of t1 are retired).
// Not parallel: readsAlone sets the output directory and build log variables through test.Setenv.
func TestARetireTakesNothingWhenOwnIsAmongTheTraces(test *testing.T) {
	readsAlone(test)
	cache := test.TempDir()
	writeTracedChain(test, cache)
	retireTakesNothing(test, cache, []string{"t1", "t2"}, "t2", "is the one this run is recording")
}

// A retire for a trace no set carries gives up nothing and says nothing: the answer is zero and no reason, and every
// file is as it was. No mutant: with the early return removed the plan is empty and the answer the same.
// Not parallel: readsAlone sets the output directory and build log variables through test.Setenv.
func TestARetireTakesNothingWhenNoSetCarriesThem(test *testing.T) {
	readsAlone(test)
	cache := test.TempDir()
	writeTracedChain(test, cache)
	retireTakesNothing(test, cache, []string{"t9"}, "t2", "")
}

// A run that wasn't refused names no traces, so it retires nothing, though the cache holds sets of several: an absent
// list and one holding only an empty id each give zero and no reason and leave every file. Mutant: an empty list taken
// as every trace but the caller's own (the sets of t0, t1 and t3 are retired).
// Not parallel: readsAlone sets the output directory and build log variables through test.Setenv.
func TestARetireWithNoTracesRetiresNothing(test *testing.T) {
	readsAlone(test)
	cache := test.TempDir()
	writeTracedChain(test, cache)
	writeReadsFile(test, cache, tracedProduct(8), readsFile{Sets: []readSet{tracedSet("t3", tracedSetKey(8, 1))}})
	for _, traces := range [][]string{nil, {""}, {"", ""}} {
		retireTakesNothing(test, cache, traces, "t2", "")
	}
}

// A retire in an output directory is written there and never in the build cache, which this process only reads: the
// sets of t1 live in the cache's files and the output directory is empty. After RetireTraces(output) no product's union
// of the two shows a set of t1, each of products one to six has a file in the output directory listing the identities
// it gave up (product three's holding its t0 set and the rest no set), and every file of the cache is as it was.
// Mutant: the sets retired through the last place a lookup reads, the cache, in place of the one this process writes
// (the output directory has no file and the cache's change).
// Not parallel: newRig changes the working directory and the build environment, and test.Setenv sets the output
// directory.
func TestRetiredByTraceInAnOutputDirectoryTheCacheStillHoldsIsLeftOutOfTheUnion(test *testing.T) {
	rig := newRig(test)
	output := test.TempDir()
	test.Setenv(location.OutputDirectoryVariable, output)
	retiring := writeTracedChain(test, rig.cache)
	cacheBefore, retiredBefore := cacheFiles(test, rig.cache), setsRetired.Load()
	count, why := RetireTraces(output, []string{"t1"}, "t2")
	if count != tracedSetsOfT1 || why != "" {
		test.Fatalf("RetireTraces gave up %d sets with reason %q, want %d and none", count, why, tracedSetsOfT1)
	}
	if held := setsOfTrace(test, output, "t1"); len(held) != 0 {
		test.Errorf("the output directory's union with the cache still shows sets of t1: %q", held)
	}
	for number := 1; number <= 6; number++ {
		written, readsAtError := readsAt(readsPath(output, tracedProduct(number)))
		if readsAtError != nil {
			test.Fatal(readsAtError)
		}
		if want := tracedIdentities(retiring[number]...); !slices.Equal(written.Retired, want) {
			test.Errorf(
				"the output directory's file of product %d lists %q as retired, want %q",
				number,
				written.Retired,
				want,
			)
		}
		wantSets := 0
		if number == 3 {
			wantSets = 1
		}
		if len(written.Sets) != wantSets {
			test.Errorf(
				"the output directory's file of product %d holds %d sets, want %d",
				number,
				len(written.Sets),
				wantSets,
			)
		}
	}
	if after := cacheFiles(test, rig.cache); !maps.Equal(after, cacheBefore) {
		test.Errorf("the build cache's files changed:\nbefore %q\nafter  %q", cacheBefore, after)
	}
	if retired := setsRetired.Load() - retiredBefore; retired != tracedSetsOfT1 {
		test.Errorf("%d sets counted retired, want %d", retired, tracedSetsOfT1)
	}
}

// A retire whose write fails leaves every file as it was: products one to six hold sets of t1 (the chain), and a
// directory where the lock file of one product belongs makes that product's write fail (withReads opens the path as a
// file). Each row fails a product's write, the second owner's (product one's write has landed by then and is put back)
// and the first's. RetireTraces gives up none and says which product it was retiring, every file of the cache is as it
// was, none is counted retired and every set of t1 is still there. Mutant: the loop of `retireSets` that puts the
// files back taking `owners[:0]` (the second row's product one stays written: red there).
// Not parallel: newRig changes the working directory and the build environment.
func TestARetireThatCannotWriteASecondOwnersFileLeavesEveryFileAsItWas(test *testing.T) {
	for _, testCase := range []struct {
		name   string
		failed int
	}{
		{"the second owner's write fails", 2},
		{"the first owner's write fails", 1},
	} {
		// Not parallel: newRig sets the build cache and trace variables through test.Setenv.
		test.Run(testCase.name, func(test *testing.T) {
			rig := newRig(test)
			writeTracedChain(test, rig.cache)
			if createDirectoryError := os.Mkdir(
				filepath.Join(rig.cache, tracedProduct(testCase.failed)+".reads.lock"),
				0o755,
			); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			retireTakesNothing(test, rig.cache, []string{"t1"}, "t2", "retiring product")
			if held := setsOfTrace(test, rig.cache, "t1"); len(held) != tracedSetsOfT1 {
				test.Errorf("%d sets of t1 are held after the failure, want %d: %q", len(held), tracedSetsOfT1, held)
			}
			for number := 1; number <= 6; number++ {
				file, loadReadsError := loadReads(rig.cache, tracedProduct(number))
				if loadReadsError != nil || len(file.Retired) != 0 {
					test.Errorf("product %d lists %q as retired (%v), want none", number, file.Retired, loadReadsError)
				}
			}
		})
	}
}

// A retire drops only the named trace's set when another trace holds one with the same key and entries: product one
// holds a set of t1 and a set of t0 with one key and one list of entries, so one identity (setId hashes neither the
// trace), both written as they are, and product two holds a set of t1. RetireTraces for t1 gives up two sets, product
// one holds the set of t0 alone and its file doesn't list the identity as retired (the set of t0 holds it), and product
// two holds none and lists its own. Mutant: `file.retire(ids, traces)` in `retireSets` called with nil traces, so a set
// goes by its identity alone (product one's set of t0 goes with the other).
// Not parallel: newRig changes the working directory and the build environment.
func TestARetireDropsOnlyTheNamedTracesSetWhenAnotherTraceHoldsOneWithTheSameKeyAndEntries(test *testing.T) {
	rig := newRig(test)
	byT1, byT0 := tracedSet("t1", tracedSetKey(1, 1)), tracedSet("t0", tracedSetKey(1, 1))
	if setId(byT1) != setId(byT0) {
		test.Fatal("the two sets of product one don't share an identity")
	}
	other := tracedSet("t1", tracedSetKey(2, 1))
	writeReadsFile(test, rig.cache, tracedProduct(1), readsFile{Sets: []readSet{byT1, byT0}})
	writeReadsFile(test, rig.cache, tracedProduct(2), readsFile{Sets: []readSet{other}})
	retiredBefore := setsRetired.Load()
	count, why := RetireTraces(rig.cache, []string{"t1"}, "t2")
	if count != 2 || why != "" {
		test.Fatalf("RetireTraces gave up %d sets with reason %q, want 2 and none", count, why)
	}
	one, loadOneError := loadReads(rig.cache, tracedProduct(1))
	if loadOneError != nil || len(one.Sets) != 1 || one.Sets[0].Trace != "t0" || one.Sets[0].Key != byT0.Key {
		test.Errorf("product one holds %+v (%v), want the set of t0 alone", one.Sets, loadOneError)
	}
	if slices.Contains(one.Retired, setId(byT0)) {
		test.Errorf("product one lists %q as retired, which names the set of t0 it still holds", one.Retired)
	}
	two, loadTwoError := loadReads(rig.cache, tracedProduct(2))
	if loadTwoError != nil || len(two.Sets) != 0 || !slices.Equal(two.Retired, tracedIdentities(other)) {
		test.Errorf(
			"product two holds %+v and lists %q as retired (%v), want no set and its own",
			two.Sets,
			two.Retired,
			loadTwoError,
		)
	}
	if retired := setsRetired.Load() - retiredBefore; retired != 2 {
		test.Errorf("%d sets counted retired, want 2", retired)
	}
}

// A retire's guard asks each reader in a pass of its own, as a lookup of that reader's set would, so what an earlier
// reader spent of the fallback bound never decides a later one. The bound is two sets. Product five holds a newest set
// of t0 giving y, an older one of t0 giving x and the oldest of t1, and product six's set reads product five by x: its
// lookup needs the fallback and spends both sets of the bound, and the older set of t0 gives x, so it is valued before
// the retire and after. Product three holds a newest set of t0 giving y and an older set of t1 giving x, and product
// seven's set reads it by x: valued through the fallback before the retire, and lost after it, since only the set of t1
// gave x. Product six is asked first. RetireTraces for t1 refuses and changes no file. Mutant: one pass for every
// reader (the memo made once outside the loop): product six spends the bound, product seven reads as not valued before,
// and the retire goes ahead.
// Not parallel: newRig changes the working directory and the build environment, and the test sets the fallback bound.
func TestARetireTakesNothingWhenALaterReadersValueNeedsTheFallbackAnEarlierReaderSpent(test *testing.T) {
	rig := newRig(test)
	original := fallbackBound
	fallbackBound = 2
	test.Cleanup(func() { fallbackBound = original })
	// Product five holds a set of t1 too, the oldest, so its readers are asked at all (the guard asks the readers of
	// the products it retires); its fallback finds the older set of t0 before it reaches it.
	madeSet(test, rig, rig.cache, tracedProduct(5), "t1", "z", false, readEntry{Kind: "content", Path: "include/x.h"})
	_, valueFive := madeSet(
		test,
		rig,
		rig.cache,
		tracedProduct(5),
		"t0",
		"x",
		false,
		readEntry{Kind: "content", Path: "notes.txt"},
	)
	madeSet(test, rig, rig.cache, tracedProduct(5), "t0", "y", false, readEntry{Kind: "content", Path: "source/a.c"})
	_, valueThree := madeSet(test, rig, rig.cache, tracedProduct(3), "t1", "x", false)
	madeSet(test, rig, rig.cache, tracedProduct(3), "t0", "y", false, readEntry{Kind: "content", Path: "source/a.c"})
	for number, read := range map[int]readEntry{
		6: {Kind: "product", Path: tracedProduct(5), Value: valueFive},
		7: {Kind: "product", Path: tracedProduct(3), Value: valueThree},
	} {
		writeReadsFile(test, rig.cache, tracedProduct(number), readsFile{
			Sets: []readSet{tracedSet("t0", tracedSetKey(number, 1), read)},
		})
	}
	retireTakesNothing(test, rig.cache, []string{"t1"}, "t2", lostValueWhy)
}

// A retire that fails after it wrote a file the place didn't hold takes that file away: a retry's cache is its own
// output directory, the sets of t1 live only in the build cache, and the first owner's retire writes the whole union
// into a new file of the output directory. The second owner's write fails (a directory where its lock belongs), so
// RetireTraces gives up none and the output directory is as it was, empty, with the build cache untouched. Mutant: the
// removal of a file the retire made does nothing in `restoreReads` (product one's file stays in the output directory).
// Not parallel: newRig changes the working directory and the build environment, and test.Setenv sets the output
// directory.
func TestARetireThatFailsAfterWritingAFileThePlaceDidNotHoldTakesItAway(test *testing.T) {
	rig := newRig(test)
	output := test.TempDir()
	test.Setenv(location.OutputDirectoryVariable, output)
	writeTracedChain(test, rig.cache)
	if createDirectoryError := os.Mkdir(
		filepath.Join(output, tracedProduct(2)+".reads.lock"),
		0o755,
	); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	cacheBefore := cacheFiles(test, rig.cache)
	retireTakesNothing(test, output, []string{"t1"}, "t2", "retiring product")
	if files := cacheFiles(test, output); len(files) != 0 {
		test.Errorf(
			"the output directory holds %q after the failed retire, want no file",
			slices.Sorted(maps.Keys(files)),
		)
	}
	if after := cacheFiles(test, rig.cache); !maps.Equal(after, cacheBefore) {
		test.Errorf("the build cache's files changed")
	}
}

// RetireRequested is the ids RetireVariable names, trimmed, sorted and each once, and the variable is out of the
// environment after it: " 20261207T083959Z-2 ,20261207T083959Z-1,,20261207T083959Z-2" is the two trace ids, the
// variable is not set afterwards, and an unset variable names none. A variable holding one id that is no trace
// directory's name returns no id at all and an error naming it, and is taken out too, so a malformed list retires
// nothing. Mutants: the ids not sorted; not each once; not trimmed; the variable left in the environment; the id's
// pattern check dropped (the bad id is returned and no error is).
// Not parallel: test.Setenv sets the variable.
func TestRetireRequestedReadsTheVariableOnceAndTakesItOut(test *testing.T) {
	first, second := "20261207T083959Z-1", "20261207T083959Z-2"
	test.Setenv(RetireVariable, " "+second+" ,"+first+",,"+second)
	traces, retireRequestedError := RetireRequested()
	if retireRequestedError != nil {
		test.Fatal(retireRequestedError)
	}
	if !slices.Equal(traces, []string{first, second}) {
		test.Errorf("RetireRequested is %q, want %q and %q", traces, first, second)
	}
	if value, present := os.LookupEnv(RetireVariable); present {
		test.Errorf("the variable is still in the environment, holding %q", value)
	}
	test.Setenv(RetireVariable, first+",not-a-trace")
	traces, retireRequestedError = RetireRequested()
	if len(traces) != 0 ||
		retireRequestedError == nil ||
		!strings.Contains(retireRequestedError.Error(), "not-a-trace") {
		test.Errorf(
			"with a bad id RetireRequested is %q (%v), want no ids and an error naming not-a-trace",
			traces,
			retireRequestedError,
		)
	}
	if value, present := os.LookupEnv(RetireVariable); present {
		test.Errorf("a variable with a bad id is still in the environment, holding %q", value)
	}
	test.Setenv(RetireVariable, "")
	if unsetError := os.Unsetenv(RetireVariable); unsetError != nil {
		test.Fatal(unsetError)
	}
	traces, retireRequestedError = RetireRequested()
	if retireRequestedError != nil || len(traces) != 0 {
		test.Errorf("with the variable unset RetireRequested is %q (%v), want none", traces, retireRequestedError)
	}
}

// A report line names the run that wrote it in its trace field, which a retry reads to ask for the run's sets to be
// given up, and a line with no trace leaves the field out, as the older lines do and as an older reader decodes them.
// Mutant: the field's omitempty dropped (the line with no trace carries "trace":"").
func TestAReportNamesItsRunInItsTraceField(test *testing.T) {
	test.Parallel()
	named, marshalNamedError := json.Marshal(Report{Outcome: ReportSettled, Key: "k", Trace: "t1"})
	if marshalNamedError != nil {
		test.Fatal(marshalNamedError)
	}
	if !strings.Contains(string(named), `"trace":"t1"`) {
		test.Errorf("a report of run t1 is %s, want its trace field", named)
	}
	unnamed, marshalUnnamedError := json.Marshal(Report{Outcome: ReportSettled, Key: "k"})
	if marshalUnnamedError != nil {
		test.Fatal(marshalUnnamedError)
	}
	if strings.Contains(string(unnamed), `"trace"`) {
		test.Errorf("a report of no run is %s, want no trace field", unnamed)
	}
	var older Report
	if decodeError := json.Unmarshal([]byte(`{"key":"k","outcome":"settled"}`), &older); decodeError != nil ||
		older.Trace != "" ||
		older.Key != "k" {
		test.Errorf("a line from before the field decoded as %+v (%v), want its key and no trace", older, decodeError)
	}
}
