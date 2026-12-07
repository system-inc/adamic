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

	"github.com/system-inc/adamic/internal/build_cache/location"
)

// noProductValue is what a read set in these tests records of a product no set gives: no product directory in the
// cache has bytes that value so.
const noProductValue = "bbbbbbbbbbbbbbbb"

// tracedSetsOfT1 is how many sets of trace t1 writeTracedChain writes: two for each of products one to six.
const tracedSetsOfT1 = 12

// lostValueWhy is what RetireTraces says when a reader outside the traces would lose the value it recorded.
const lostValueWhy = "by a value only the traces' set gives"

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

// madeProduct makes the product a set of key key gives: a directory under the key in cache holding content as its one
// file. It says what a `product` entry records of that product, through the same digest the lookup reads. The digest
// is kept beside the product as the lookup keeps it, so a snapshot taken after this one holds it.
func madeProduct(test *testing.T, cache, key, content string) string {
	test.Helper()
	directory := filepath.Join(cache, key)
	write(test, directory, "out", content)
	digest, digestError := productDigest(directory)
	if digestError != nil {
		test.Fatal(digestError)
	}
	return shortValue(digest)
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
// caller's own retired (the t0 sets go with them).
// Not parallel: readsAlone sets the output directory and build log variables through test.Setenv.
func TestATracesSetsAreRetiredTogetherWhateverTheirPins(test *testing.T) {
	readsAlone(test)
	cache := test.TempDir()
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

// A retire is given up when a set of another trace reads a product by a value only the retired set gives. Product
// three's pinned set of t1 has its product in the cache, bytes x, and product seven's set of t0 reads product three by
// the digest value of those bytes; product three's only other set, of t0, has no product there, so nothing else gives
// the value. RetireTraces for t1 gives up none, says which set reads which product, changes no file and counts none.
// Mutant: readersKeepTheirValues returning "" at once (the guard dropped: the twelve sets are retired).
// Not parallel: readsAlone sets the output directory and build log variables through test.Setenv.
func TestARetireIsGivenUpWhenAnotherTracesReaderWouldLoseItsValue(test *testing.T) {
	readsAlone(test)
	cache := test.TempDir()
	writeTracedChain(test, cache)
	value := madeProduct(test, cache, tracedSetKey(3, 1), "x")
	reader := tracedReader(readEntry{Kind: "product", Path: tracedProduct(3), Value: value})
	writeReadsFile(test, cache, tracedProduct(7), readsFile{Sets: []readSet{reader}})
	// The reason names the reader's product and set and the product it reads, each by its first twelve characters.
	retireTakesNothing(test, cache, []string{"t1"}, "t2", lostValueWhy)
	_, why := RetireTraces(cache, []string{"t1"}, "t2")
	for _, named := range []string{tracedProduct(7)[:12], reader.Key[:12], tracedProduct(3)[:12]} {
		if !strings.Contains(why, named) {
			test.Errorf("the reason %q doesn't name %s", why, named)
		}
	}
}

// A value another set of the product also gives holds the retire no more: the same layout as the one before, a reader
// of product three recording the value of a pinned set of t1 that exists in the cache, and each row says what else
// product three has. Another set of t0 whose product has the same bytes gives the value too (a reproducible product
// read by name from yesterday's traces), so the retire goes ahead and all twelve sets go, product three's t0 set
// staying. A set of t0 whose product has other bytes gives another value, so the reader would lose its own: refused.
// A reader of kind `product key` records the key of the retired set, which no other set has even when its product
// exists: refused. Mutants: any reader of a retired name key refusing, whatever another set gives (the first row is
// refused); a value matched by whether the product exists, not by what it values as (the second row is retired).
// Not parallel: readsAlone sets the output directory and build log variables through test.Setenv.
func TestAReadersValueAnotherSetAlsoGivesDoesNotHoldTheRetire(test *testing.T) {
	readsAlone(test)
	for _, testCase := range []struct {
		name    string
		made    func(test *testing.T, cache string) readEntry
		retires bool
	}{
		{"another set gives the same bytes", func(test *testing.T, cache string) readEntry {
			value := madeProduct(test, cache, tracedSetKey(3, 1), "x")
			madeProduct(test, cache, tracedSetKey(3, 3), "x")
			return readEntry{Kind: "product", Path: tracedProduct(3), Value: value}
		}, true},
		{"another set's product has other bytes", func(test *testing.T, cache string) readEntry {
			value := madeProduct(test, cache, tracedSetKey(3, 1), "x")
			madeProduct(test, cache, tracedSetKey(3, 3), "y")
			return readEntry{Kind: "product", Path: tracedProduct(3), Value: value}
		}, false},
		{"a product key no other set has", func(test *testing.T, cache string) readEntry {
			madeProduct(test, cache, tracedSetKey(3, 1), "x")
			madeProduct(test, cache, tracedSetKey(3, 3), "x")
			return readEntry{Kind: productKeyKind, Path: tracedProduct(3), Value: shortValue(tracedSetKey(3, 1))}
		}, false},
	} {
		cache := test.TempDir()
		writeTracedChain(test, cache)
		reader := tracedReader(testCase.made(test, cache))
		writeReadsFile(test, cache, tracedProduct(7), readsFile{Sets: []readSet{reader}})
		if !testCase.retires {
			retireTakesNothing(test, cache, []string{"t1"}, "t2", lostValueWhy)
			continue
		}
		retiredBefore := setsRetired.Load()
		count, why := RetireTraces(cache, []string{"t1"}, "t2")
		if count != tracedSetsOfT1 || why != "" {
			test.Errorf(
				"%s: RetireTraces gave up %d sets with reason %q, want %d and none",
				testCase.name,
				count,
				why,
				tracedSetsOfT1,
			)
		}
		if held := setsOfTrace(test, cache, "t1"); len(held) != 0 {
			test.Errorf("%s: the files still hold sets of t1: %q", testCase.name, held)
		}
		if held := setsOfTrace(test, cache, "t0"); len(held) != 2 {
			test.Errorf(
				"%s: the files hold the sets of t0 %q, want product three's and product seven's",
				testCase.name,
				held,
			)
		}
		if retired := setsRetired.Load() - retiredBefore; retired != tracedSetsOfT1 {
			test.Errorf("%s: %d sets counted retired, want %d", testCase.name, retired, tracedSetsOfT1)
		}
	}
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

// RetireRequested is the ids RetireVariable names, trimmed, sorted and each once, and the variable is out of the
// environment after it: " b ,a,,b" is a and b, the variable is not set afterwards, and an unset variable names none.
// Mutants: the ids not sorted; not each once; not trimmed; the variable left in the environment.
// Not parallel: test.Setenv sets the variable.
func TestRetireRequestedReadsTheVariableOnceAndTakesItOut(test *testing.T) {
	test.Setenv(RetireVariable, " b ,a,,b")
	traces, retireRequestedError := RetireRequested()
	if retireRequestedError != nil {
		test.Fatal(retireRequestedError)
	}
	if !slices.Equal(traces, []string{"a", "b"}) {
		test.Errorf("RetireRequested is %q, want a and b", traces)
	}
	if value, present := os.LookupEnv(RetireVariable); present {
		test.Errorf("the variable is still in the environment, holding %q", value)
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
