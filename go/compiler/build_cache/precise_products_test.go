package build_cache

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Two settlements of one product on one tree never lose each other's reads: each set recorded while the other still
// values as recorded is their union, so a change to a file either build read misses, under any interleaving.
// Not parallel: newRig.
func TestSettlementsOfOneProductKeepEveryRead(test *testing.T) {
	rig := newRig(test)
	nameKey := NameKey(rig.root, port)
	names := []string{"source/a.c", "source/b.c", "include/x.h", "notes.txt", "go.sum", "go.mod"}
	done := make(chan error, len(names))
	for _, name := range names {
		go func() {
			_, _, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, "port", readSet{
				Entries: []readEntry{{Kind: "content", Path: name}},
			}, func(key string) string {
				if createDirectoryError := os.MkdirAll(
					filepath.Join(rig.cache, key),
					0o755,
				); createDirectoryError != nil {
					test.Error(createDirectoryError)
				}
				return filepath.Join(rig.cache, key)
			})
			done <- recordUnionError
		}()
	}
	for range names {
		if recordUnionError := <-done; recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
	}
	file, loadReadsError := loadReads(rig.cache, nameKey)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	if len(file.Sets) != 1 || len(file.Sets[0].Entries) != len(names) {
		test.Fatalf("after %d settlements on one tree: %+v", len(names), file.Sets)
	}
	for _, name := range names[:4] {
		before, readError := os.ReadFile(filepath.Join(rig.root, name))
		if readError != nil {
			test.Fatal(readError)
		}
		write(test, rig.root, name, "changed\n")
		if _, readingError := reading(
			test,
			port,
		); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "content "+name) {
			test.Fatalf("a change to %s read as %v", name, readingError)
		}
		write(test, rig.root, name, string(before))
	}
}

// A checkout values a clean file by the id git's index holds, without reading it, and an unpacked source with no git
// hashes the same file to the same id; a file changed after git was asked is hashed, never valued by the stale id.
// Not parallel: newRig.
func TestAFileIsValuedByItsGitObject(test *testing.T) {
	rig := newRig(test)
	set := readSet{Entries: []readEntry{
		{Kind: "content", Path: "source/a.c"},
		{Kind: "content", Path: "go.mod"},
		{Kind: "listing", Path: "source"},
	}}
	nameKey := NameKey(rig.root, port)
	// Old enough to be clean by git's racy margin and ours.
	for _, name := range []string{"source/a.c", "go.mod"} {
		old := time.Now().Add(-time.Hour)
		if changeTimesError := os.Chtimes(filepath.Join(rig.root, name), old, old); changeTimesError != nil {
			test.Fatal(changeTimesError)
		}
	}
	gitIn(test, rig.root, "update-index", "--refresh", "-q")
	forgetTracked()
	inCheckout, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
	if evaluateError != nil {
		test.Fatal(evaluateError)
	}
	object, outputError := toolchain.GitCommand("-C", rig.root, "rev-parse", "HEAD:source/a.c").Output()
	if outputError != nil || inCheckout.values[0] != "file false "+strings.TrimSpace(string(object)) {
		test.Fatalf("source/a.c values %q, git names it %q (%v)", inCheckout.values[0], object, outputError)
	}
	unpacked := test.TempDir()
	for _, name := range []string{"source/a.c", "source/b.c", "go.mod"} {
		content, readError := os.ReadFile(filepath.Join(rig.root, name))
		if readError != nil {
			test.Fatal(readError)
		}
		write(test, unpacked, name, string(content))
	}
	if inSource, evaluateError := evaluate(
		unpacked,
		rig.cache,
		nameKey,
		set,
		0,
		nil,
	); evaluateError != nil || inSource.key != inCheckout.key {
		test.Fatalf("a checkout keyed %s, its unpacked source %s (%v)", inCheckout.key, inSource.key, evaluateError)
	}
	// Changed after git was asked, with git's answer still held: hashed, so the key moves. Valued by a new process: the
	// rig's trace makes this one hold what it valued for its life, and a traced run whose tree changed is refused
	// whole.
	write(test, rig.root, "source/a.c", "int a2;\n")
	forgetHeldForLife()
	if after, evaluateError := evaluate(
		rig.root,
		rig.cache,
		nameKey,
		set,
		0,
		nil,
	); evaluateError != nil || after.key == inCheckout.key {
		test.Fatalf("a file changed after git was asked kept its old id (%v)", evaluateError)
	}
}

// A product another test binary built (a sibling under go test, ended before this build) is an input, by its key:
// what a sibling wrote is never this build's output, and a product is a product whoever wrote it (review 1).
// Not parallel: newRig.
func TestASiblingsProductIsAnInput(test *testing.T) {
	rig := newRig(test)
	header := Inputs{Name: "header", Files: []string{"include"}}
	headerProduct := Product(test, header, building("header v1"))
	Product(test, port, building("port built from header v1"))
	built := rig.built(test)
	goTest, first, second := rig.pid, rig.pid+1, rig.pid+2
	rig.add(goTest, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, first)
	rig.marker(first, "build-begin", built["header"].Build)
	rig.open(first, "include/x.h")
	rig.write(first, filepath.Join(filepath.Dir(headerProduct), ".building-x", "product"))
	rig.add(first, `rename(%q, %q) = 0`, filepath.Join(filepath.Dir(headerProduct), ".building-x"), headerProduct)
	rig.marker(first, "build-end", built["header"].Build)
	rig.add(first, "+++ exited with 0 +++")
	rig.add(goTest, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, second)
	rig.marker(second, "build-begin", built["port"].Build)
	rig.open(second, filepath.Join(headerProduct, "product"))
	rig.open(second, "source/a.c")
	rig.marker(second, "build-end", built["port"].Build)
	rig.add(second, "+++ exited with 0 +++")
	if settlement := rig.settle(test); len(settlement.Settled) != 2 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if got := rig.entries(test, built["port"].NameKey); !slices.Contains(got, "product "+built["header"].NameKey) {
		test.Fatalf("port's read set %q doesn't name header's product", got)
	}
	if _, readingError := reading(test, port); readingError != nil {
		test.Fatal(readingError)
	}
	write(test, rig.root, "include/x.h", "#define X 2\n")
	if _, readingError := reading(test, port); !errors.Is(readingError, ErrorNotBuilt) {
		test.Fatalf("header's input changed and port read as %v", readingError)
	}
}

// Two products built at once in one test process each hold the other's reads in their windows (the superset Kirk
// accepted), but a read of a product while its build hadn't ended is that build writing its own output, never an
// input: both settle, and neither names the other (Home's dry run, Oct 11: bridge-test-api and tsgo-asan.a were each
// refused for reading the other, a cycle no key can value). A product read after its build ended stays an input,
// which TestAProductReadingAnotherIsKeyedByItsKey holds. Mutants: the rule dropped (the cycle refuses both); every
// product this trace built dropped (TestAProductReadingAnotherIsKeyedByItsKey reds).
// Not parallel: newRig.
func TestSiblingsBuildingAtOnceAreNotEachOthersInputs(test *testing.T) {
	rig := newRig(test)
	header := Inputs{Name: "header", Files: []string{"include"}}
	headerProduct := Product(test, header, building("header"))
	portProduct := Product(test, port, building("port"))
	built := rig.built(test)
	rig.marker(rig.pid, "build-begin", built["header"].Build)
	rig.marker(rig.pid, "build-begin", built["port"].Build)
	rig.open(rig.pid, "include/x.h")
	rig.write(rig.pid, filepath.Join(headerProduct, "product"))
	rig.open(rig.pid, filepath.Join(headerProduct, "product"))
	rig.open(rig.pid, "source/a.c")
	rig.write(rig.pid, filepath.Join(portProduct, "product"))
	rig.open(rig.pid, filepath.Join(portProduct, "product"))
	rig.marker(rig.pid, "build-end", built["header"].Build)
	rig.marker(rig.pid, "build-end", built["port"].Build)
	if settlement := rig.settle(test); len(settlement.Settled) != 2 || len(settlement.Refused) != 0 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	for _, pair := range [][2]string{{"header", "port"}, {"port", "header"}} {
		if got := rig.entries(test, built[pair[0]].NameKey); slices.Contains(got, "product "+built[pair[1]].NameKey) {
			test.Fatalf(
				"%s's read set names %s, a sibling still being built when it was read: %q",
				pair[0],
				pair[1],
				got,
			)
		}
	}
}

// A set that would read its own product back is refused, never recorded, since no runner can value it (#p80h8e6,
// #kfjqsnh: Eve's ab8e96b0's manifest found native-false and native-true, each built by its own test, and recorded each
// reading the other; every runner missed both). Here native-true's set reads native-false, whose newest set reads
// native-true: recordUnion refuses it and keeps native-true's file as it was. With an older set of native-false that
// doesn't read native-true and holds a product, native-false values by that set, but its newest still reads
// native-true, so once recorded the two files would read each other, one component, and no lookup would use the set
// (readComponents): it's refused the same way, and a runner finds native-true by its own test's set. A set reading its
// own product is refused too. Mutant: the record-time walk dropped (the variant with an older set is recorded).
// Not parallel: newRig.
func TestASetThatWouldReadItselfBackIsRefused(test *testing.T) {
	for _, olderUpstream := range []bool{false, true} {
		rig := newRig(test)
		nativeFalse, nativeTrue := fmt.Sprintf("%064x", 1), fmt.Sprintf("%064x", 2)
		record := func(nameKey string, entries ...readEntry) {
			test.Helper()
			set := readSet{Entries: sortedEntries(append([]readEntry{{Kind: "content", Path: "go.mod"}}, entries...))}
			evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
			if evaluateError != nil {
				test.Fatal(evaluateError)
			}
			set.Key = evaluated.key
			if recordReadsError := recordReads(rig.cache, nameKey, nameKey[62:], set); recordReadsError != nil {
				test.Fatal(recordReadsError)
			}
			if createDirectoryError := os.MkdirAll(
				filepath.Join(rig.cache, evaluated.key),
				0o755,
			); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
		}
		// native-true's own test's set, which reads nothing of native-false's.
		record(nativeTrue)
		if olderUpstream {
			record(nativeFalse)
		}
		// native-false as the manifest recorded it: reading native-true.
		record(nativeFalse, readEntry{Kind: "product", Path: nativeTrue})
		before, loadReadsError := loadReads(rig.cache, nativeTrue)
		if loadReadsError != nil {
			test.Fatal(loadReadsError)
		}
		for _, read := range []string{nativeFalse, nativeTrue} {
			set := readSet{
				Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: read}}),
			}
			_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nativeTrue, "native-true", set, func(
				key string,
			) string {
				if createDirectoryError := os.MkdirAll(
					filepath.Join(rig.cache, key),
					0o755,
				); createDirectoryError != nil {
					test.Error(createDirectoryError)
				}
				return filepath.Join(rig.cache, key)
			})
			if recordUnionError == nil || !strings.Contains(recordUnionError.Error(), "cycle") {
				test.Fatalf(
					"older upstream %v: native-true reading %s, which reads it back: recorded %s, %v",
					olderUpstream,
					read[62:],
					evaluated.key,
					recordUnionError,
				)
			}
			after, loadReadsError := loadReads(rig.cache, nativeTrue)
			if loadReadsError != nil {
				test.Fatal(loadReadsError)
			}
			if len(after.Sets) != len(before.Sets) || after.Sets[0].Key != before.Sets[0].Key {
				test.Fatalf(
					"older upstream %v: a refused set changed native-true's file: %d sets, newest %s",
					olderUpstream,
					len(after.Sets),
					after.Sets[0].Key,
				)
			}
		}
		// A runner is a fresh process: nothing this one held answers for it.
		if found, productForError := productFor(
			rig.root,
			rig.cache,
			nativeTrue,
			0,
			productMemo{freshLookups: &productLookup{done: true}},
		); productForError != nil || found.key != before.Sets[0].Key {
			test.Fatalf(
				"older upstream %v: a runner looking up native-true found %+v, %v; its own test's set is %s",
				olderUpstream,
				found,
				productForError,
				before.Sets[0].Key,
			)
		}
	}
}

// Two products recorded at once, each set naming the other, as go/compiler/lower's test.Parallel rows record theirs
// (Planner's M1): the reach-back check and the write hold one lock for the whole cache (lockReadsGraph), so the second
// checks after the first wrote, exactly one is refused, and the files hold no ring. reachBackChecked holds a recorder
// that passed its check until the other passes too, or a second goes by: under the lock the other can't, and without it
// both pass and both are recorded. Mutant: the lock dropped (both recorded).
// Not parallel: newRig, and reachBackChecked.
func TestTwoProductsRecordedAtOnceMakeNoRing(test *testing.T) {
	rig := newRig(test)
	first, second := fmt.Sprintf("%064x", 0x90), fmt.Sprintf("%064x", 0xa0)
	for _, nameKey := range []string{first, second} {
		set := readSet{Entries: []readEntry{{Kind: "content", Path: "go.mod"}}}
		evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
		if evaluateError != nil {
			test.Fatal(evaluateError)
		}
		set.Key = evaluated.key
		if recordReadsError := recordReads(rig.cache, nameKey, nameKey[60:], set); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
		write(test, filepath.Join(rig.cache, evaluated.key), "out", nameKey)
	}
	var arrivals atomic.Int32
	both := make(chan struct{})
	original := reachBackChecked
	test.Cleanup(func() { reachBackChecked = original })
	reachBackChecked = func(string) {
		if arrivals.Add(1) == 2 {
			close(both)
		}
		// Under the lock the other recorder can't arrive, so a correct run waits out the second and goes on. A slow box
		// can only make a recorder without the lock miss the meeting, a missed mutant, never fail one with it.
		select {
		case <-both:
		case <-time.After(time.Second):
		}
	}
	forgetHeldForLife()
	refusals := make([]error, 2)
	var recorders sync.WaitGroup
	for index, pair := range [][2]string{{first, second}, {second, first}} {
		recorders.Go(func() {
			set := readSet{Entries: sortedEntries(
				[]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: pair[1]}},
			)}
			_, _, _, refusals[index] = recordUnion(rig.root, rig.cache, pair[0], pair[0][60:], set, func(
				key string,
			) string {
				if createDirectoryError := os.MkdirAll(
					filepath.Join(rig.cache, key),
					0o755,
				); createDirectoryError != nil {
					test.Error(createDirectoryError)
				}
				return filepath.Join(rig.cache, key)
			})
		})
	}
	recorders.Wait()
	refused := 0
	for _, refusal := range refusals {
		if refusal != nil {
			if !strings.Contains(refusal.Error(), "reads it back through recorded sets") {
				test.Fatalf("a recorder failed otherwise than refused: %v", refusal)
			}
			refused++
		}
	}
	components := map[string]string{}
	walkComponents(rig.cache, first, components)
	walkComponents(rig.cache, second, components)
	if refused != 1 || components[first] == components[second] {
		test.Fatalf(
			"two recorded at once, each naming the other: %d refused (%v), one component %v",
			refused,
			refusals,
			components[first] == components[second],
		)
	}
}

// A reach that runs through a file the walk can't read or decode could hide the edge that closes a ring, so it's
// refused as one, naming the file (Node's must on #egjbcre): reader's set reads upstream, whose set reads beyond, and
// beyond's file is garbled or unreadable. Through a beyond that isn't there, or is another version's, the walk sees no
// edge, so the set isn't refused as a cycle. Loom's copy-in walk names the same cases
// (TestACopyInWhoseWalkCantReadAFileIsRefused). Mutant: a read error back to no edges (both refusals recorded).
// Not parallel: newRig.
func TestAReachThroughAFileThatWontReadIsRefused(test *testing.T) {
	reader, upstream, beyond := fmt.Sprintf("%064x", 0xd0), fmt.Sprintf("%064x", 0xe0), fmt.Sprintf("%064x", 0xf0)
	for _, testCase := range []struct {
		name    string
		beyond  string
		mode    os.FileMode
		refused bool
	}{
		{"garbled", `{"version":` + strconv.Quote(readsVersion) + `,"sets":[{"key":5}]}`, 0o644, true},
		{"unreadable", `{"version":` + strconv.Quote(readsVersion) + `,"sets":[]}`, 0, true},
		{"not there", "", 0, false},
		{
			"another version's",
			`{"version":"reads v0","sets":[{"key":"k","entries":[{"kind":"product","path":"` + reader + `"}]}]}`,
			0o644,
			false,
		},
	} {
		rig := newRig(test)
		reaching, encodeError := json.Marshal(readsFile{
			Version: readsVersion,
			Name:    "upstream",
			Sets:    []readSet{{Key: fmt.Sprintf("%064x", 1), Entries: []readEntry{{Kind: "product", Path: beyond}}}},
		})
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		write(test, rig.cache, upstream+".reads", string(reaching))
		if testCase.beyond != "" {
			write(test, rig.cache, beyond+".reads", testCase.beyond)
			// Not WriteProgram: it is JSON, which nothing runs
			if changeModeError := os.Chmod(
				filepath.Join(rig.cache, beyond+".reads"),
				testCase.mode,
			); changeModeError != nil {
				test.Fatal(changeModeError)
			}
		}
		if testCase.mode == 0 && testCase.beyond != "" && os.Getuid() == 0 {
			test.Logf("%s: skipped, root reads a 0000 file", testCase.name)
			continue
		}
		forgetHeldForLife()
		set := readSet{
			Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: upstream}}),
		}
		_, _, _, recordUnionError := recordUnion(rig.root, rig.cache, reader, "reader", set, func(key string) string {
			if createDirectoryError := os.MkdirAll(filepath.Join(rig.cache, key), 0o755); createDirectoryError != nil {
				test.Error(createDirectoryError)
			}
			return filepath.Join(rig.cache, key)
		})
		refused := recordUnionError != nil &&
			strings.Contains(recordUnionError.Error(), "can't be read") &&
			strings.Contains(recordUnionError.Error(), beyond[:12])
		if refused != testCase.refused ||
			!testCase.refused && recordUnionError != nil && strings.Contains(recordUnionError.Error(), "cycle") {
			test.Errorf("%s: %v, want refused as a reach back %v", testCase.name, recordUnionError, testCase.refused)
		}
		file, loadReadsError := loadReads(rig.cache, reader)
		if loadReadsError != nil {
			test.Errorf("%s: reader's read sets: %v", testCase.name, loadReadsError)
		}
		if testCase.refused && len(file.Sets) != 0 {
			test.Errorf("%s: a refused set was recorded: %+v", testCase.name, file.Sets)
		}
	}
}

// The under-way mark (freshMemo) refuses what the reach-back walk can't see: a product whose file changes between the
// walk and the valuation, reading nameKey back by then (one an output directory recorded arriving in the build cache,
// which location.ReadPlaces reads after it). The walk sees upstream's plain set; by the valuation upstream's only set
// reads reader and holds a product, so only meeting reader's own lookup under way refuses reader's set. Mutant: the
// memo unmarked (the set is recorded).
// Not parallel: newRig, and reachBackChecked.
func TestAnUpstreamChangedUnderTheValuationIsRefused(test *testing.T) {
	rig := newRig(test)
	reader, upstream := fmt.Sprintf("%064x", 0xb0), fmt.Sprintf("%064x", 0xc0)
	// keyed is set as it values now in a pass of its own, with its product in the cache.
	keyed := func(nameKey string, entries ...readEntry) readSet {
		test.Helper()
		forgetHeldForLife()
		set := readSet{Entries: sortedEntries(append([]readEntry{{Kind: "content", Path: "go.mod"}}, entries...))}
		evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
		if evaluateError != nil {
			test.Fatal(evaluateError)
		}
		set.Key = evaluated.key
		write(test, filepath.Join(rig.cache, evaluated.key), "out", nameKey+" "+evaluated.key)
		return set
	}
	for _, nameKey := range []string{reader, upstream} {
		if recordReadsError := recordReads(rig.cache, nameKey, nameKey[60:], keyed(nameKey)); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
	}
	readingBack := keyed(upstream, readEntry{Kind: "product", Path: reader})
	before, loadReadsError := loadReads(rig.cache, reader)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	original := reachBackChecked
	test.Cleanup(func() { reachBackChecked = original })
	reachBackChecked = func(nameKey string) {
		if nameKey != reader {
			return
		}
		if withReadsError := withReads(
			rig.cache,
			upstream,
			func(file *readsFile) error { file.Sets = []readSet{readingBack}; return nil },
		); withReadsError != nil {
			test.Error(withReadsError)
		}
	}
	forgetHeldForLife()
	set := readSet{
		Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: upstream}}),
	}
	_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, reader, "reader", set, func(
		key string,
	) string {
		if createDirectoryError := os.MkdirAll(filepath.Join(rig.cache, key), 0o755); createDirectoryError != nil {
			test.Error(createDirectoryError)
		}
		return filepath.Join(rig.cache, key)
	})
	if recordUnionError == nil || !strings.Contains(recordUnionError.Error(), "cycle") {
		test.Fatalf(
			"reader's set, whose upstream reads it back by its valuation: recorded %s, %v",
			evaluated.key,
			recordUnionError,
		)
	}
	after, loadReadsError := loadReads(rig.cache, reader)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	if len(after.Sets) != len(before.Sets) || after.Sets[0].Key != before.Sets[0].Key {
		test.Fatalf("a refused set changed reader's file: %d sets, newest %s", len(after.Sets), after.Sets[0].Key)
	}
}

// A product's answer is the same whatever its pass looked up first (#kfjqsnh), the one it gives looked up alone, since
// whether a recorded set may be used is a property of the recorded files alone (readComponents). 0ac52080's
// markdown-list-layout-lowered and its canary each recorded a set reading the other: lowered's newest reads the
// canary, the canary's newest reads lowered, and each has an older plain set, the canary's no longer matching the tree.
// The two are one component, so neither set reading the other is ever used: lowered is found by its plain set, the
// canary misses, and shared-v3, which reads both, misses with it. A miss falls back to its declared key and rebuilds,
// so the rule fails closed. In the variant, the canary's plain set matches, so the canary is found by it and shared-v3
// is found too. Every order of the three lookups in one pass gives each its answer looked up alone. Mutant: the rule
// turned off, so a set in its own product's component is used (the plain case: the canary is found alone by its set
// reading lowered).
// Not parallel: newRig.
func TestAProductsAnswerIsTheSameInAnyOrder(test *testing.T) {
	for _, olderCanaryMatches := range []bool{false, true} {
		rig := newRig(test)
		lowered, canary, shared := fmt.Sprintf("%064x", 0x10), fmt.Sprintf("%064x", 0x20), fmt.Sprintf("%064x", 0x30)
		// record keeps set under nameKey, keyed as it values now in a pass of its own, and its product, holding
		// content, when content isn't "" and the set values at all: shared-v3's doesn't when the canary misses, and
		// it's kept unkeyed.
		record := func(nameKey, content string, entries ...readEntry) string {
			test.Helper()
			forgetHeldForLife()
			set := readSet{Entries: sortedEntries(append([]readEntry{{Kind: "content", Path: "go.mod"}}, entries...))}
			evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
			set.Key = evaluated.key
			if recordReadsError := recordReads(rig.cache, nameKey, nameKey[60:], set); recordReadsError != nil {
				test.Fatal(recordReadsError)
			}
			if content != "" && evaluateError == nil {
				write(test, filepath.Join(rig.cache, evaluated.key), "out", content)
			}
			return evaluated.key
		}
		plainLowered := record(lowered, "lowered")
		// The canary's older set: with no product here it no longer matches, as 0ac52080's didn't.
		olderCanary := ""
		if olderCanaryMatches {
			olderCanary = "another canary"
		}
		plainCanary := record(canary, olderCanary, readEntry{Kind: "content", Path: "notes.txt"})
		record(canary, "canary", readEntry{Kind: "product", Path: lowered})
		record(lowered, "lowered reading the canary", readEntry{Kind: "product", Path: canary})
		sharedKey := record(
			shared,
			"shared",
			readEntry{Kind: "product", Path: lowered},
			readEntry{Kind: "product", Path: canary},
		)
		expected := map[string]string{lowered: plainLowered, canary: "", shared: ""}
		if olderCanaryMatches {
			expected[canary], expected[shared] = plainCanary, sharedKey
		}
		alone := map[string]string{}
		for _, nameKey := range []string{lowered, canary, shared} {
			forgetHeldForLife()
			looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, nil)
			if productForError != nil || looked.key != expected[nameKey] {
				test.Fatalf(
					"older canary matching %v: %s alone gave %q (%s), %v; the rule gives %q",
					olderCanaryMatches,
					nameKey[60:],
					looked.key,
					looked.why,
					productForError,
					expected[nameKey],
				)
			}
			alone[nameKey] = looked.key
		}
		for _, order := range [][]string{
			{lowered, canary, shared}, {lowered, shared, canary}, {canary, lowered, shared},
			{canary, shared, lowered}, {shared, lowered, canary}, {shared, canary, lowered},
		} {
			forgetHeldForLife()
			known := productMemo{}
			for _, nameKey := range order {
				looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, known)
				if productForError != nil || looked.key != alone[nameKey] {
					test.Errorf(
						"older canary matching %v, order %s: %s gave %q (%s), %v; alone it gives %q",
						olderCanaryMatches,
						orderNames(order),
						nameKey[60:],
						looked.key,
						looked.why,
						productForError,
						alone[nameKey],
					)
				}
			}
		}
	}
}

// A ring of three products, each with a set reading the next and a plain set, is one component however long the way
// back is: no set reading the next is ever used, so each is found by its plain set, and a fourth reading the ring is
// found through it, in every order of the four lookups in one pass as looked up alone. A set reading its own product
// is a component of one, and never used either. Mutant: only a pair reading each other cut (the ring's sets are used).
// Not parallel: newRig.
func TestARingOfProductsIsOneComponent(test *testing.T) {
	rig := newRig(test)
	ring := []string{fmt.Sprintf("%064x", 0x40), fmt.Sprintf("%064x", 0x50), fmt.Sprintf("%064x", 0x60)}
	reader, itself := fmt.Sprintf("%064x", 0x70), fmt.Sprintf("%064x", 0x80)
	// record keeps set under nameKey, keyed as it values now in a pass of its own, with its product holding content.
	record := func(nameKey, content string, entries ...readEntry) string {
		test.Helper()
		forgetHeldForLife()
		set := readSet{Entries: sortedEntries(append([]readEntry{{Kind: "content", Path: "go.mod"}}, entries...))}
		evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
		if evaluateError != nil {
			test.Fatal(evaluateError)
		}
		set.Key = evaluated.key
		if recordReadsError := recordReads(rig.cache, nameKey, nameKey[60:], set); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
		write(test, filepath.Join(rig.cache, evaluated.key), "out", content)
		return evaluated.key
	}
	expected := map[string]string{}
	for _, nameKey := range ring {
		expected[nameKey] = record(nameKey, "plain "+nameKey[60:])
	}
	for index, nameKey := range ring {
		record(nameKey, "reading the next "+nameKey[60:], readEntry{Kind: "product", Path: ring[(index+1)%len(ring)]})
	}
	expected[reader] = record(reader, "reader", readEntry{Kind: "product", Path: ring[0]})
	expected[itself] = record(itself, "plain itself")
	if recordReadsError := recordReads(rig.cache, itself, "itself", readSet{
		Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: itself}}),
	}); recordReadsError != nil {
		test.Fatal(recordReadsError)
	}
	all := append(slices.Clone(ring), reader)
	alone := map[string]string{}
	for _, nameKey := range append(slices.Clone(all), itself) {
		forgetHeldForLife()
		looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, nil)
		if productForError != nil || looked.key != expected[nameKey] {
			test.Fatalf(
				"%s alone gave %q (%s), %v; the rule gives %q",
				nameKey[60:],
				looked.key,
				looked.why,
				productForError,
				expected[nameKey],
			)
		}
		alone[nameKey] = looked.key
	}
	var orders [][]string
	var permute func(order, rest []string)
	permute = func(order, rest []string) {
		if len(rest) == 0 {
			orders = append(orders, order)
			return
		}
		for index := range rest {
			permute(append(slices.Clone(order), rest[index]), append(slices.Clone(rest[:index]), rest[index+1:]...))
		}
	}
	permute(nil, all)
	if len(orders) != 24 {
		test.Fatalf("%d orders of four lookups", len(orders))
	}
	for _, order := range orders {
		forgetHeldForLife()
		known := productMemo{}
		for _, nameKey := range order {
			looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, known)
			if productForError != nil || looked.key != alone[nameKey] {
				test.Errorf(
					"order %s: %s gave %q (%s), %v; alone it gives %q",
					orderNames(order),
					nameKey[60:],
					looked.key,
					looked.why,
					productForError,
					alone[nameKey],
				)
			}
		}
	}
}

// A ring shaped like lower agreement v2's 14 natives (#gjfdj0n, Hot's #zzrkp2c: about one line run in four red by Go's
// map order) is decided from the files alone: each native's newest set reads the next and its older set reads none, so
// every newest set reads into its own component and each native is found by its older set, whichever is asked first.
// One pass, sharing its memo as find.go's batch does, asks all 14 from each start in turn, and every native's key is
// the same from every start. Node's case on #gjfdj0n, a ring head B whose newest set reads A and whose older set reads
// none, beside an A whose only set reads B: B is found by its older set and A by none, asked first or second. Mutants,
// each red: the component rule dropped (a set reading back is looked up, so the memo answers by order); the rule cut to
// a set naming its own product.
// Not parallel: newRig.
func TestALowerAgreementRingIsDecidedFromEveryStart(test *testing.T) {
	rig := newRig(test)
	// record keeps set under nameKey, keyed as it values now in a pass of its own, with its product holding content.
	record := func(nameKey, content string, entries ...readEntry) string {
		test.Helper()
		forgetHeldForLife()
		set := readSet{Entries: sortedEntries(append([]readEntry{{Kind: "content", Path: "go.mod"}}, entries...))}
		evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKey, set, 0, nil)
		if evaluateError != nil {
			test.Fatal(evaluateError)
		}
		set.Key = evaluated.key
		if recordReadsError := recordReads(rig.cache, nameKey, nameKey[60:], set); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
		write(test, filepath.Join(rig.cache, evaluated.key), "out", content)
		return evaluated.key
	}
	ring := []string{}
	for index := range 14 {
		ring = append(ring, fmt.Sprintf("%064x", 0x100+index))
	}
	plain := map[string]string{}
	for _, nameKey := range ring {
		plain[nameKey] = record(nameKey, "older "+nameKey[60:])
	}
	for index, nameKey := range ring {
		record(nameKey, "newest "+nameKey[60:], readEntry{Kind: "product", Path: ring[(index+1)%len(ring)]})
	}
	for start := range ring {
		forgetHeldForLife()
		known := productMemo{}
		for step := range ring {
			nameKey := ring[(start+step)%len(ring)]
			looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, known)
			if productForError != nil || looked.key != plain[nameKey] {
				test.Errorf(
					"from %s, %s gave %q (%s), %v; its older set's key is %q",
					ring[start][60:],
					nameKey[60:],
					looked.key,
					looked.why,
					productForError,
					plain[nameKey],
				)
			}
		}
	}

	head, follower := fmt.Sprintf("%064x", 0x200), fmt.Sprintf("%064x", 0x201)
	headPlain := record(head, "head's older")
	// The follower first, so the head's newest set values while its follower is found, as a ring forms in a tree.
	record(follower, "follower", readEntry{Kind: "product", Path: head})
	record(head, "head's newest", readEntry{Kind: "product", Path: follower})
	for _, order := range [][]string{{head, follower}, {follower, head}} {
		forgetHeldForLife()
		known := productMemo{}
		for _, nameKey := range order {
			looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, known)
			want := map[string]string{head: headPlain, follower: ""}[nameKey]
			if productForError != nil || looked.key != want || nameKey == follower && looked.directory != "" {
				test.Errorf(
					"order %s: %s gave %q (%s), %v; want %q",
					orderNames(order),
					nameKey[60:],
					looked.key,
					looked.why,
					productForError,
					want,
				)
			}
		}
	}
}

// orderNames is an order of name keys by their last four digits, for a failure's message.
func orderNames(order []string) string {
	names := []string{}
	for _, nameKey := range order {
		names = append(names, nameKey[60:])
	}
	return strings.Join(names, ", ")
}

// A product many others read is valued once per pass: 12 layers of 3 products, each reading the 3 below, is 3^12
// evaluations without a memo (Home's dry run, Oct 11: nine traces settled for over two hours, ten deep) and 36 with
// one. Two products reading each other fail at once, named as a cycle. The lookups are counted, never timed, so the
// check holds on a box of any speed. Mutants: productFor without its memo (the graph's lookups run past 36); the cycle
// never marked (it runs to depth 16 down every branch).
// Not parallel: newRig.
func TestAProductIsValuedOncePerPass(test *testing.T) {
	rig := newRig(test)
	nameKeyOf := func(layer, index int) string {
		return fmt.Sprintf("%064x", layer*16+index+1)
	}
	for layer := range 12 {
		for index := range 3 {
			set := readSet{Entries: []readEntry{{Kind: "content", Path: "go.mod"}}}
			if layer > 0 {
				for below := range 3 {
					set.Entries = append(set.Entries, readEntry{Kind: "product", Path: nameKeyOf(layer-1, below)})
				}
			}
			set.Entries = sortedEntries(set.Entries)
			evaluated, evaluateError := evaluate(rig.root, rig.cache, nameKeyOf(layer, index), set, 0, nil)
			if evaluateError != nil {
				test.Fatal(evaluateError)
			}
			set.Key = evaluated.key
			if recordReadsError := recordReads(
				rig.cache,
				nameKeyOf(layer, index),
				fmt.Sprintf("layer %d product %d", layer, index),
				set,
			); recordReadsError != nil {
				test.Fatal(recordReadsError)
			}
			if createDirectoryError := os.MkdirAll(
				filepath.Join(rig.cache, evaluated.key),
				0o755,
			); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
		}
	}
	lookedUp := productsLookedUp.Load()
	top, productForError := productFor(rig.root, rig.cache, nameKeyOf(11, 0), 0, nil)
	if productForError != nil || top.directory == "" {
		test.Fatalf("the top of the graph: %+v, %v", top, productForError)
	}
	if lookups := productsLookedUp.Load() - lookedUp; lookups > 36 {
		test.Fatalf("valuing 36 products looked them up %d times", lookups)
	}
	cycle := func(from, to string) {
		test.Helper()
		set := readSet{
			Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: to}}),
		}
		if recordReadsError := recordReads(rig.cache, from, "cycle "+from[:4], set); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
	}
	first, second := strings.Repeat("e", 64), strings.Repeat("f", 64)
	cycle(first, second)
	cycle(second, first)
	looked, productForError := productFor(rig.root, rig.cache, first, 0, nil)
	if productForError != nil || looked.directory != "" || !strings.Contains(looked.why, "cycle") {
		test.Fatalf("two products reading each other: %+v, %v", looked, productForError)
	}
}

// A write into the tree by any process of the run (go generate before go test, a test rewriting a golden file)
// refuses every build: what they read isn't the tree that would be keyed (review 1).
// Not parallel: newRig.
func TestATreeWriteAnywhereInTheRunRefusesIt(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("built from generated"))
	build := rig.built(test)["port"]
	shell, generate, testBinary := rig.pid, rig.pid+1, rig.pid+2
	rig.add(shell, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, generate)
	rig.open(generate, "include/x.h")
	rig.write(generate, "source/a.c")
	rig.add(generate, "+++ exited with 0 +++")
	rig.add(shell, `clone(child_stack=NULL, flags=SIGCHLD) = %d`, testBinary)
	rig.marker(testBinary, "build-begin", build.Build)
	rig.open(testBinary, "source/a.c")
	rig.marker(testBinary, "build-end", build.Build)
	if settlement := rig.settle(
		test,
	); len(settlement.Refused) != 1 || !strings.Contains(settlement.Refused[0], "tree write: source/a.c") {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
}

// A read set is valued when the run settles, so a tree that changed during the run (a commit, an edit) refuses every
// build rather than key what was built under what the tree is now (review 2).
// Not parallel: newRig.
func TestATreeThatChangedDuringTheRunRefusesIt(test *testing.T) {
	for name, run := range map[string]struct{ before, during func(rig *rig) }{
		"a commit": {during: func(rig *rig) {
			write(test, rig.root, "source/a.c", "int a_changed_mid_run;\n")
			gitIn(test, rig.root, "commit", "-qam", "next")
		}},
		"an edit":           {during: func(rig *rig) { write(test, rig.root, "notes.txt", "edited mid-run\n") }},
		"an untracked file": {during: func(rig *rig) { write(test, rig.root, "left.txt", "a leftover\n") }},
		// Status says a file is modified, never what it holds: one dirty before the run and edited again during it.
		"a dirty file edited again": {
			before: func(rig *rig) { write(test, rig.root, "source/a.c", "int dirty_before;\n") },
			during: func(rig *rig) { write(test, rig.root, "source/a.c", "int edited_mid_run;\n") },
		},
		"an untracked file edited again": {
			before: func(rig *rig) { write(test, rig.root, "left.txt", "a leftover\n") },
			during: func(rig *rig) { write(test, rig.root, "left.txt", "another leftover\n") },
		},
		"a submodule's dirty file edited again": {
			before: func(rig *rig) {
				module := test.TempDir()
				write(test, module, "inner.c", "int inner;\n")
				gitIn(test, module, "init", "-q")
				gitIn(test, module, "add", ".")
				gitIn(test, module, "commit", "-q", "-m", "module")
				gitIn(test, rig.root, "-c", "protocol.file.allow=always", "submodule", "add", "-q", module, "module")
				gitIn(test, rig.root, "commit", "-q", "-m", "module")
				write(test, rig.root, "module/inner.c", "int dirty_before;\n")
			},
			during: func(rig *rig) { write(test, rig.root, "module/inner.c", "int edited_mid_run;\n") },
		},
		"a package upgraded": {
			before: func(rig *rig) {
				dpkg := test.TempDir()
				write(test, dpkg, "status", "Package: libc6-dev\nArchitecture: amd64\nVersion: 2.39-0ubuntu8\n")
				original := dpkgDirectory
				dpkgDirectory = dpkg
				test.Cleanup(func() { dpkgDirectory = original })
			},
			during: func(rig *rig) {
				write(
					test,
					dpkgDirectory,
					"status",
					"Package: libc6-dev\nArchitecture: amd64\nVersion: 2.39-0ubuntu9\n",
				)
			},
		},
	} {
		// Not parallel: newRig changes the working directory (test.Chdir), repositoryRoot and the
		// build environment (ADAMIC_BUILD_TRACE, ADAMIC_BUILD_CACHE_DIR) through test.Setenv.
		test.Run(name, func(test *testing.T) {
			rig := newRig(test)
			if run.before != nil {
				run.before(rig)
				forgetTracked()
			}
			before, treeStateError := TreeState()
			if treeStateError != nil {
				test.Fatal(treeStateError)
			}
			rig.before = before
			Product(test, port, building("built"))
			rig.window(rig.built(test)["port"].Build, func() { rig.open(rig.pid, "source/a.c") })
			run.during(rig)
			forgetTracked()
			if settlement := rig.settle(test); len(settlement.Refused) != 1 ||
				!strings.Contains(settlement.Refused[0], "the tree changed during the run") {
				test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
			}
		})
	}
}
