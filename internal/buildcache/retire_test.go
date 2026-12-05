package buildcache

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/buildcache/location"
)

// retireFixtures is testdata/retire as an absolute path, read once as the package starts, since a rig changes the working
// directory and a relative path would stop meeting the files. Its before and after directories hold the same two read
// set files as Loom's twin tests do: product A with a newest set reading product B and an older one that doesn't, and
// product B with one plain set. After is before with A's newest set retired.
var retireFixtures = func() string {
	relative := filepath.Join("testdata", "retire")
	if absolute, err := filepath.Abs(relative); err == nil {
		return absolute
	}
	return relative
}()

// retiredIdentity is the setID of the set the fixture's after directory retires from product A: key ...22, content go.mod
// and product B.
const retiredIdentity = "1bec3ca96e169f1ac97c486b78ca37cbf8b8be7c50cc34e8e14f2cfce57075f9"

// retireOld is when the fixture's sets were recorded, long before any run of the suite began.
const retireOld = "2026-12-01T10:00:05Z"

// retireKey is a name key or a key made of number, as the fixture spells its own.
func retireKey(number int) string {
	return fmt.Sprintf("%064x", number)
}

// retirePlain is a set of key number that reads go.mod and no product, recorded retireOld.
func retirePlain(number int) readSet {
	return readSet{Recorded: retireOld, Key: retireKey(number), Trace: "t", Entries: []readEntry{{Kind: "content", Path: "go.mod", Value: "aaaaaaaaaaaaaaaa"}}}
}

// retireReading is a set of key number that reads go.mod and the product upstream, recorded retireOld.
func retireReading(number int, upstream string) readSet {
	set := retirePlain(number)
	set.Entries = append(set.Entries, readEntry{Kind: "product", Path: upstream, Value: "bbbbbbbbbbbbbbbb"})
	return set
}

// readsAlone points a test at read sets that live in one place and a build log that goes nowhere, whatever output directory
// and log the process running the tests was given.
func readsAlone(t *testing.T) {
	t.Helper()
	t.Setenv(location.OutputDirectoryVariable, "")
	t.Setenv("ADAMIC_BUILD_LOG", "")
}

// copyRetireFixtureInto copies each file of the fixture directory from into cache.
func copyRetireFixtureInto(t *testing.T, from, cache string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(retireFixtures, from))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(retireFixtures, from, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cache, entry.Name()), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// copyRetireFixture is a fresh cache holding a copy of the fixture directory from, read alone (readsAlone).
func copyRetireFixture(t *testing.T, from string) string {
	t.Helper()
	readsAlone(t)
	cache := t.TempDir()
	copyRetireFixtureInto(t, from, cache)
	return cache
}

// writeReadsFile writes file as nameKey's read sets in directory, as withReads writes them.
func writeReadsFile(t *testing.T, directory, nameKey string, file readsFile) {
	t.Helper()
	file.Version, file.Name = cmp.Or(file.Version, readsVersion), cmp.Or(file.Name, "probe")
	encoded, err := json.MarshalIndent(file, "", "\t")
	if err != nil {
		t.Fatal(err)
	}
	write(t, directory, nameKey+".reads", string(encoded)+"\n")
}

// cacheFiles is every file directly in cache by name, with its bytes, less lock files: what a refused recording must
// leave exactly as it was. A file that won't read is named by why it won't, which is the same before and after.
func cacheFiles(t *testing.T, cache string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(cache)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() || strings.HasSuffix(entry.Name(), ".lock") {
			continue
		}
		content, err := os.ReadFile(filepath.Join(cache, entry.Name()))
		if err != nil {
			content = []byte("unreadable: " + err.Error())
		}
		files[entry.Name()] = string(content)
	}
	return files
}

// placingIn is recordUnion's placing for a test: a directory under the key in cache.
func placingIn(cache string) func(key string) string {
	return func(key string) string {
		os.MkdirAll(filepath.Join(cache, key), 0o755)
		return filepath.Join(cache, key)
	}
}

// The shared fixture is what the two repositories' tests agree on: before, product A's newest set reads product B, so
// B's file reads A back through recorded sets, and after, that set is retired and no ring is left. Loom's twin
// (builder.readsBackTo) asserts the same of the same files in its repository, so a change to either side's reading of
// them shows in both. No mutant: the test pins the fixture.
// Not parallel: t.Setenv.
func TestTheSharedFixtureReadsAsRingBeforeAndNoRingAfter(t *testing.T) {
	a, b := retireKey(0xa), retireKey(0xb)
	before, after := copyRetireFixture(t, "before"), copyRetireFixture(t, "after")
	if back := readsBackTo(before, a, b); back == "" {
		t.Errorf("the fixture before the retirement reads no way from A to B")
	}
	if back := readsBackTo(after, a, b); back != "" {
		t.Errorf("the fixture after the retirement still reads a way from A to B: %s", back)
	}
	if edges, err := recordedEdges(before, a); err != nil || !slices.Contains(edges, b) {
		t.Errorf("A's recorded edges before the retirement are %q (%v), want B among them", edges, err)
	}
	if edges, err := recordedEdges(after, a); err != nil || len(edges) != 0 {
		t.Errorf("A's recorded edges after the retirement are %q (%v), want none", edges, err)
	}
}

// A set that would close a ring is recorded once the older sets that close it are given up: B's new set reads A, whose
// newest set reads B, and A has a sibling set that doesn't. recordUnion retires A's newest set, leaves the sibling,
// records B's set first, and says so once in the build log. A's product for its sibling is made here, so evaluating B's
// set finds it once the ring is gone. The test holds A's file to the sibling alone and its Retired to the one identity,
// B's file to the new set first, no ring left, the retired counter up by one, and one log line naming the set it gave
// up. Mutants: retireRing never called (the ring is refused as it always was); every set of A retired (the sibling
// is gone, and the product would be left with none).
// Not parallel: newRig.
func TestARingsOlderSetIsRetiredAndTheNewSetIsRecorded(t *testing.T) {
	a, b := retireKey(0xa), retireKey(0xb)
	r := newRig(t)
	copyRetireFixtureInto(t, "before", r.cache)
	forgetHeldForLife()
	recorded, err := loadReads(r.cache, a)
	if err != nil || len(recorded.Sets) != 2 || setID(recorded.Sets[0]) != retiredIdentity || recorded.Sets[1].Key != retireKey(0x11) {
		t.Fatalf("the fixture's product A reads %+v (%v), want its newest set, then the sibling %s", recorded, err, retireKey(0x11))
	}
	// A's sibling is the set a lookup finds once the other is gone, so its product is there to be found.
	keyed, err := evaluate(r.root, r.cache, a, recorded.Sets[1], 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(r.cache, keyed.key), "out", "a's product")
	retiredBefore := setsRetired.Load()
	forgetHeldForLife()
	set := readSet{Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: a}})}
	recordedSet, _, _, err := recordUnion(r.root, r.cache, b, "probe", set, placingIn(r.cache))
	if err != nil {
		t.Fatalf("B's set reading A, whose newest set reads B, was refused: %v", err)
	}
	afterA, err := loadReads(r.cache, a)
	if err != nil || len(afterA.Sets) != 1 || afterA.Sets[0].Key != recorded.Sets[1].Key {
		t.Errorf("A's sets after the retirement are %+v (%v), want the sibling %s alone", afterA.Sets, err, recorded.Sets[1].Key)
	}
	if !slices.Equal(afterA.Retired, []string{retiredIdentity}) {
		t.Errorf("A's retired identities are %q, want %q", afterA.Retired, []string{retiredIdentity})
	}
	afterB, err := loadReads(r.cache, b)
	if err != nil || len(afterB.Sets) != 2 || afterB.Sets[0].Key != recordedSet.Key || afterB.Sets[1].Key != retireKey(0x33) {
		t.Errorf("B's sets are %+v (%v), want the new set %s first, then the one it had", afterB.Sets, err, recordedSet.Key)
	}
	if back := readsBackTo(r.cache, a, b); back != "" {
		t.Errorf("a ring is left after the retirement: %s", back)
	}
	if retired := setsRetired.Load() - retiredBefore; retired != 1 {
		t.Errorf("%d sets retired, want 1", retired)
	}
	log, err := os.ReadFile(os.Getenv("ADAMIC_BUILD_LOG"))
	if err != nil {
		t.Fatal(err)
	}
	// The line names the set by its key's first twelve characters as note prints them, and the time it was recorded,
	// which tells it from its sibling.
	want := fmt.Sprintf("retired set %s (recorded %s)", recorded.Sets[0].Key[:12], recorded.Sets[0].Recorded)
	if strings.Count(string(log), "retired set") != 1 || !strings.Contains(string(log), want) {
		t.Errorf("the build log holds %q, want one line with %q", log, want)
	}
}

// The file a retirement writes is the same whatever order the sets were named in: product A has four sets, two are
// retired by plans that name them in either order, and every written A.reads is byte for byte one file, its Retired the
// two identities ascending, each once (map order is random, so each order is run twenty times). Retiring a set that is
// already gone, as a second retirement of the same identity does, leaves its identity in Retired once. Mutants:
// sortedRetired without the sort (the two orders write two files); without the Compact (the second retirement writes the
// identity twice).
// Not parallel: t.Setenv.
func TestTwoRetirementOrdersWriteOneFile(t *testing.T) {
	readsAlone(t)
	a, b := retireKey(0xa), retireKey(0xb)
	keep, older := retirePlain(0x11), []readSet{retireReading(0x21, b), retireReading(0x22, b), retireReading(0x23, b)}
	// written is A's file after a retirement of the first two of older, named in order.
	written := func(order ...readSet) (string, readsFile) {
		t.Helper()
		cache := t.TempDir()
		writeReadsFile(t, cache, a, readsFile{Sets: slices.Concat([]readSet{keep}, older)})
		plan := map[string]map[string]readSet{a: {}}
		for _, set := range order {
			plan[a][setID(set)] = set
		}
		if err := applyRetirements(cache, b, plan); err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(readsPath(cache, a))
		if err != nil {
			t.Fatal(err)
		}
		file, err := readsAt(readsPath(cache, a))
		if err != nil {
			t.Fatal(err)
		}
		return string(content), file
	}
	identities := []string{setID(older[0]), setID(older[1])}
	slices.Sort(identities)
	want := ""
	for range 20 {
		for _, order := range [][]readSet{{older[0], older[1]}, {older[1], older[0]}} {
			content, file := written(order...)
			if want == "" {
				want = content
			}
			if content != want {
				t.Fatalf("two retirements of the same sets wrote two files:\n%s\n%s", want, content)
			}
			if !slices.Equal(file.Retired, identities) {
				t.Fatalf("the written Retired is %q, want %q, ascending and each once", file.Retired, identities)
			}
			if len(file.Sets) != 2 || file.Sets[0].Key != keep.Key || file.Sets[1].Key != older[2].Key {
				t.Fatalf("the sets left are %+v, want %s and %s", file.Sets, keep.Key, older[2].Key)
			}
		}
	}
	cache := t.TempDir()
	writeReadsFile(t, cache, a, readsFile{Sets: slices.Concat([]readSet{keep}, older)})
	plan := map[string]map[string]readSet{a: {setID(older[0]): older[0]}}
	for range 2 {
		if err := applyRetirements(cache, b, plan); err != nil {
			t.Fatal(err)
		}
	}
	if file, err := readsAt(readsPath(cache, a)); err != nil || !slices.Equal(file.Retired, []string{setID(older[0])}) {
		t.Errorf("after the same set was retired twice, Retired is %q (%v), want its identity once", file.Retired, err)
	}
}

// A retired set stays out of the union while the build cache's older copy still holds it, and the marker lasts only as
// long as it does something. The output directory holds A's file with the set retired and the build cache holds A's file
// from before: reading the two gives the sibling alone and the one identity, and writing the file again with no change
// keeps the identity, since the cache's copy dropped a set. Once the cache's copy is the retired file too, nothing holds
// the set and the next write leaves the identity out. Mutants: unionReads ignoring Retired (the older set comes back
// from the cache); settleRetired keeping every identity (the marker stays after nothing holds it).
// Not parallel: t.Setenv.
func TestARetiredSetStaysOutOfTheUnionAndTheMarkerLastsWhileItDoesSomething(t *testing.T) {
	a := retireKey(0xa)
	cache, output := t.TempDir(), t.TempDir()
	t.Setenv("ADAMIC_BUILD_CACHE_DIR", cache)
	t.Setenv(location.OutputDirectoryVariable, output)
	t.Setenv("ADAMIC_BUILD_LOG", "")
	copyRetireFixtureInto(t, "after", output)
	copyRetireFixtureInto(t, "before", cache)
	union, err := loadReads(output, a)
	if err != nil || len(union.Sets) != 1 || union.Sets[0].Key != retireKey(0x11) || !slices.Equal(union.Retired, []string{retiredIdentity}) {
		t.Fatalf("the output directory's file and the cache's older one read together are %+v (%v), want the sibling alone and the one identity", union, err)
	}
	unchanged := func(*readsFile) error { return nil }
	if err := withReads(output, a, unchanged); err != nil {
		t.Fatal(err)
	}
	written, err := readsAt(readsPath(output, a))
	if err != nil || len(written.Sets) != 1 || !slices.Equal(written.Retired, []string{retiredIdentity}) {
		t.Fatalf("a write with no change, the cache still holding the set, wrote %+v (%v), want the sibling and the identity", written, err)
	}
	copyRetireFixtureInto(t, "after", cache)
	if err := withReads(output, a, unchanged); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(readsPath(output, a))
	if err != nil {
		t.Fatal(err)
	}
	settled, err := readsAt(readsPath(output, a))
	if err != nil || len(settled.Sets) != 1 || len(settled.Retired) != 0 || strings.Contains(string(content), `"retired"`) {
		t.Errorf("a write with no change, nothing holding the set, wrote %s (%v), want the sibling and no Retired", content, err)
	}
}

// A retirement is refused, and the ring refuses as it always did, when the set to give up is pinned to this tree (a set
// settled after it reads its product by its bytes), was recorded since this process began (a sibling's build in this
// tree, whose reader may not have recorded yet), has a recording time that doesn't read, or is all of its product's sets;
// when B's set reads B itself; and when a file along the way can't be read, garbled or unreadable. Each row builds A and
// B in a fresh cache by hand, records B's set reading A, and holds the error to the ring's own words and the reason it
// gives after "weren't retired: ", every file in the cache to the bytes it had, and the retired counter where it was.
// The row for a set pinned to this tree and recorded in 2020 is Loom's ruling that a set of this tree recorded by another
// process before this one began is refused, never retired: the pin is what holds it, not the age. Mutants: retirable
// returning "" (the rows for pins, a recent set and an unreadable time are recorded instead); the check that a product
// keeps a set removed (the only set of a product is retired).
// Not parallel: newRig.
func TestARetirementIsRefusedWhenItsSetIsRecentPinnedUnreadableOrTheProductsLast(t *testing.T) {
	a, b, c := retireKey(0xa), retireKey(0xb), retireKey(0xc)
	// reached writes A with a newest set reading B, recorded at recorded and pinned to pinned, beside a plain sibling.
	reached := func(r *rig, recorded, pinned string) {
		newest := retireReading(0x22, b)
		newest.Recorded, newest.Pinned = recorded, pinned
		writeReadsFile(t, r.cache, a, readsFile{Sets: []readSet{newest, retirePlain(0x11)}})
	}
	for _, test := range []struct {
		name       string
		build      func(r *rig)
		reading    string
		back, why  string
		unreadable bool
	}{
		{"pinned to this tree", func(r *rig) { reached(r, retireOld, pinTree(r.cache)) }, a, "reads it back through recorded sets", "it's pinned to this tree", false},
		{"pinned to this tree and recorded in 2020", func(r *rig) { reached(r, "2020-01-01T00:00:00Z", pinTree(r.cache)) }, a, "reads it back through recorded sets", "it's pinned to this tree", false},
		{"recorded since this process began", func(r *rig) { reached(r, time.Now().UTC().Format(time.RFC3339), "") }, a, "reads it back through recorded sets", "it was recorded since this process began", false},
		{"recorded at a time that doesn't read", func(r *rig) { reached(r, "yesterday", "") }, a, "reads it back through recorded sets", "its recording time", false},
		{"the product's only set", func(r *rig) {
			writeReadsFile(t, r.cache, a, readsFile{Sets: []readSet{retireReading(0x22, b)}})
		}, a, "reads it back through recorded sets", "so none would be left", false},
		{"B's set reads B", func(r *rig) { writeReadsFile(t, r.cache, a, readsFile{Sets: []readSet{retirePlain(0x11)}}) }, b, "reads it back through recorded sets", "the set reads its own product", false},
		{"a file on the way is garbled", func(r *rig) {
			writeReadsFile(t, r.cache, a, readsFile{Sets: []readSet{retireReading(0x22, c)}})
			write(t, r.cache, c+".reads", `{"version":`+fmt.Sprintf("%q", readsVersion)+`,"sets":[{"key":5}]}`)
		}, a, "can't be read", "can't be read", false},
		{"a file on the way is unreadable", func(r *rig) {
			writeReadsFile(t, r.cache, a, readsFile{Sets: []readSet{retireReading(0x22, c)}})
			write(t, r.cache, c+".reads", `{"version":`+fmt.Sprintf("%q", readsVersion)+`,"sets":[]}`)
			if err := os.Chmod(filepath.Join(r.cache, c+".reads"), 0); err != nil {
				t.Fatal(err)
			}
		}, a, "can't be read", "can't be read", true},
	} {
		if test.unreadable && os.Getuid() == 0 {
			t.Logf("%s: skipped, root reads a 0000 file", test.name)
			continue
		}
		r := newRig(t)
		writeReadsFile(t, r.cache, b, readsFile{Sets: []readSet{retirePlain(0x33)}})
		test.build(r)
		forgetHeldForLife()
		files, retiredBefore := cacheFiles(t, r.cache), setsRetired.Load()
		set := readSet{Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: test.reading}})}
		_, evaluated, _, err := recordUnion(r.root, r.cache, b, "probe", set, placingIn(r.cache))
		if err == nil {
			t.Errorf("%s: B's set reading %s was recorded as %s", test.name, test.reading[62:], evaluated.key)
			continue
		}
		if !strings.Contains(err.Error(), test.back) {
			t.Errorf("%s: the error %q doesn't name the ring (%q)", test.name, err, test.back)
		}
		if _, why, found := strings.Cut(err.Error(), "weren't retired: "); !found || !strings.Contains(why, test.why) {
			t.Errorf("%s: the error %q doesn't end with the reason %q after \"weren't retired: \"", test.name, err, test.why)
		}
		if after := cacheFiles(t, r.cache); !maps.Equal(after, files) {
			t.Errorf("%s: a refused set changed the cache's files:\nbefore %q\nafter  %q", test.name, files, after)
		}
		if retired := setsRetired.Load() - retiredBefore; retired != 0 {
			t.Errorf("%s: %d sets were retired by a recording that was refused", test.name, retired)
		}
	}
}

// A set recorded again under an identity that was retired takes the identity out of Retired at once. The output
// directory holds A's file with a set retired, which the build cache's older copy still holds, so a write keeps the
// identity as something it did. A write that puts that very set (same key, same entries) back among A's sets leaves it
// out: the file holds the set, and a marker naming a set the file holds would drop it from the next union. Mutant:
// settleRetired without the held check (the identity stays beside the set it names).
// Not parallel: t.Setenv.
func TestAReRecordedSetTakesItsIdentityOutOfRetired(t *testing.T) {
	a := retireKey(0xa)
	cache, output := t.TempDir(), t.TempDir()
	t.Setenv("ADAMIC_BUILD_CACHE_DIR", cache)
	t.Setenv(location.OutputDirectoryVariable, output)
	t.Setenv("ADAMIC_BUILD_LOG", "")
	other, given := retirePlain(0x11), retireReading(0x22, retireKey(0xb))
	other.Entries = []readEntry{{Kind: "content", Path: "other.txt", Value: "aaaaaaaaaaaaaaaa"}}
	writeReadsFile(t, cache, a, readsFile{Sets: []readSet{given, other}})
	writeReadsFile(t, output, a, readsFile{Sets: []readSet{other}, Retired: []string{setID(given)}})
	if err := withReads(output, a, func(*readsFile) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if file, err := readsAt(readsPath(output, a)); err != nil || len(file.Sets) != 1 || !slices.Equal(file.Retired, []string{setID(given)}) {
		t.Fatalf("a write with no change, the cache still holding the set, wrote %+v (%v), want the identity kept", file, err)
	}
	if err := withReads(output, a, func(file *readsFile) error {
		file.Sets = append([]readSet{given}, file.Sets...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	file, err := readsAt(readsPath(output, a))
	if err != nil || len(file.Sets) != 2 || file.Sets[0].Key != given.Key {
		t.Fatalf("the write that recorded the set again wrote %+v (%v), want it first of two", file, err)
	}
	if len(file.Retired) != 0 {
		t.Errorf("the file holds the set and still lists %q as retired", file.Retired)
	}
}

// A binary from before the field reads a file with Retired as one with an unknown field: it decodes, its sets intact,
// and its ring check then refuses as it did. previousReadsFile is the struct as it was. No mutant: the test pins that the
// field is an addition a decoder that doesn't know it takes.
func TestAnOlderBinarysStructReadsAFileWithRetiredAsAnUnknownField(t *testing.T) {
	t.Parallel()
	type previousReadsFile struct {
		Version string    `json:"version"`
		Name    string    `json:"name"`
		Sets    []readSet `json:"sets"`
	}
	content, err := os.ReadFile(filepath.Join(retireFixtures, "after", retireKey(0xa)+".reads"))
	if err != nil {
		t.Fatal(err)
	}
	var file previousReadsFile
	if err := json.Unmarshal(content, &file); err != nil {
		t.Fatalf("a file with Retired didn't decode as the previous struct: %v", err)
	}
	if file.Version != readsVersion || len(file.Sets) != 1 || file.Sets[0].Key != retireKey(0x11) {
		t.Errorf("the previous struct read %+v, want one set %s", file, retireKey(0x11))
	}
}

// A set's identity is the sha256, in hex, of its key and its entries as encoding/json writes them, joined by one space:
// a quoted key, a space, the compact entries. The literal is that hash of exactly `"k" [{"kind":"content","path":"a","value":"v"}]`,
// which Loom's twin pins too, so each side's retirements name the sets the other holds. The identity is the same after a
// round trip through the file, the same whatever else the set records (its time, trace, drift, lean flag and pin), and
// another when the key, or an entry's kind, path or value, differs. Mutants: the entries hashed indented, or the key
// unquoted (the literal moves); Recorded or Pinned hashed in (the same set under another time has another identity).
func TestSetIDIsPinned(t *testing.T) {
	t.Parallel()
	const want = "80aa1eec88e5cb73c8659dbb95528633929bc88dcbb58d6d7df8927c9e0f489d"
	set := readSet{Key: "k", Entries: []readEntry{{Kind: "content", Path: "a", Value: "v"}}}
	if got := setID(set); got != want {
		t.Fatalf("setID is %s, want %s", got, want)
	}
	encoded, err := json.MarshalIndent(set, "", "\t")
	if err != nil {
		t.Fatal(err)
	}
	var decoded readSet
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if got := setID(decoded); got != want {
		t.Errorf("the set after a round trip through the file has identity %s, want %s", got, want)
	}
	same := map[string]func(*readSet){
		"recorded": func(set *readSet) { set.Recorded = "2026-12-01T10:00:05Z" },
		"trace":    func(set *readSet) { set.Trace = "t" },
		"drift":    func(set *readSet) { set.Drift = &drift{Undeclared: 1} },
		"lean":     func(set *readSet) { set.Lean = true },
		"pinned":   func(set *readSet) { set.Pinned = "/tree" },
	}
	for name, change := range same {
		other := readSet{Key: set.Key, Entries: slices.Clone(set.Entries)}
		change(&other)
		if got := setID(other); got != want {
			t.Errorf("a set differing only in %s has identity %s, want %s", name, got, want)
		}
	}
	different := map[string]func(*readSet){
		"value":     func(set *readSet) { set.Entries[0].Value = "w" },
		"path":      func(set *readSet) { set.Entries[0].Path = "b" },
		"kind":      func(set *readSet) { set.Entries[0].Kind = "listing" },
		"key":       func(set *readSet) { set.Key = "l" },
		"an entry":  func(set *readSet) { set.Entries = append(set.Entries, readEntry{Kind: "exists", Path: "c"}) },
		"no entry":  func(set *readSet) { set.Entries = nil },
		"no values": func(set *readSet) { set.Entries[0].Value = "" },
	}
	for name, change := range different {
		other := readSet{Key: set.Key, Entries: slices.Clone(set.Entries)}
		change(&other)
		if got := setID(other); got == want {
			t.Errorf("a set differing in %s has the same identity %s", name, got)
		}
	}
}

// A recorder whose set names no product can still come to retire another product's sets, since the older sets it folds
// in add their entries to its own, so it holds the graph lock like any recorder of a set that names one. Product A has a
// plain set and an older one reading B, valued as it stands now so recording a plain set for A folds it in; product B
// has a plain set and an older one reading A. Recorder 1 records a set for A that names no product, folds in A's older
// set, and finds the ring A reads B reads A; recorder 2 records a set for B reading A, whose ring runs through that same
// older set. Each would retire a set in the file the other holds locked, and without the graph lock they wait on each
// other forever. beforeRetire holds each recorder where it stands until both are there or a second goes by, and a
// watchdog fails the test if both are not done in ten seconds. After, recorder 1 is recorded (it either retires B's set
// and records first, or records a plain set after recorder 2 retired A's), recorder 2 is recorded or refused as a ring,
// and no ring is left. Mutant: the load of the file before the lock in recordUnion dropped, so recorder 1 doesn't take
// the graph lock: it is refused for the lock it doesn't hold, which fails the test; with the refusal removed too, the
// two wait on each other and the watchdog fails it.
// Not parallel: newRig, and beforeRetire.
func TestTwoRecordersThatCouldRetireEachOthersFilesFinish(t *testing.T) {
	a, b := retireKey(0xa), retireKey(0xb)
	r := newRig(t)
	// keyed is a set of nameKey's reading entries beside go.mod, valued as it values now on this tree, with its product
	// made, so a set reading it evaluates.
	keyed := func(nameKey string, entries ...readEntry) readSet {
		t.Helper()
		forgetHeldForLife()
		set := readSet{Recorded: retireOld, Trace: "t", Entries: sortedEntries(append([]readEntry{{Kind: "content", Path: "go.mod"}}, entries...))}
		evaluated, err := evaluate(r.root, r.cache, nameKey, set, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		set.Key = evaluated.key
		for index := range set.Entries {
			set.Entries[index].Value = shortValue(evaluated.values[index])
		}
		write(t, filepath.Join(r.cache, evaluated.key), "out", nameKey+" "+evaluated.key)
		return set
	}
	plainB := keyed(b)
	writeReadsFile(t, r.cache, b, readsFile{Sets: []readSet{plainB}})
	plainA, olderA := keyed(a), keyed(a, readEntry{Kind: "product", Path: b})
	writeReadsFile(t, r.cache, a, readsFile{Sets: []readSet{plainA, olderA}})
	olderB := keyed(b, readEntry{Kind: "product", Path: a})
	writeReadsFile(t, r.cache, b, readsFile{Sets: []readSet{plainB, olderB}})
	if readsBackTo(r.cache, a, b) == "" || readsBackTo(r.cache, b, a) == "" {
		t.Fatal("the files built for the test hold no ring between A and B")
	}
	var arrivals atomic.Int32
	both := make(chan struct{})
	original := beforeRetire
	t.Cleanup(func() { beforeRetire = original })
	beforeRetire = func(string) {
		if arrivals.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-time.After(time.Second):
		}
	}
	forgetHeldForLife()
	var errs [2]error
	var recorders sync.WaitGroup
	recorders.Go(func() {
		set := readSet{Entries: []readEntry{{Kind: "content", Path: "go.mod"}}}
		_, _, _, errs[0] = recordUnion(r.root, r.cache, a, "a", set, placingIn(r.cache))
	})
	recorders.Go(func() {
		set := readSet{Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: a}})}
		_, _, _, errs[1] = recordUnion(r.root, r.cache, b, "b", set, placingIn(r.cache))
	})
	done := make(chan struct{})
	go func() {
		recorders.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("two recorders, each able to retire a set in the other's file, were not done in ten seconds: a deadlock")
	}
	if errs[0] != nil {
		t.Errorf("the recorder of a set naming no product was refused: %v", errs[0])
	}
	if errs[1] != nil && !strings.Contains(errs[1].Error(), "reads it back through recorded sets") {
		t.Errorf("the recorder of B's set failed otherwise than as a ring: %v", errs[1])
	}
	if readsBackTo(r.cache, a, b) != "" && readsBackTo(r.cache, b, a) != "" {
		t.Errorf("the files hold a ring between A and B after both recorders: A %+v, B %+v", loadReadsOrNone(r.cache, a), loadReadsOrNone(r.cache, b))
	}
}

// loadReadsOrNone is nameKey's read sets, or none when they can't be read, for a message.
func loadReadsOrNone(cache, nameKey string) []readSet {
	file, err := loadReads(cache, nameKey)
	if err != nil {
		return nil
	}
	return file.Sets
}

// A set is retired from every place a product's read sets are read from, not only the one the walk saw: the output
// directory holds A's set X, which reads B, and the build cache holds X', a set of the same entries under another key,
// which the union shows nothing of beside X. Retiring X alone leaves X' in the cache's file, which comes back as soon as
// X is gone and closes the ring again, so B's set would be refused. Retiring both leaves A with its sibling, lists both
// identities in A's Retired, and records B's set. The recording is made in the output directory, as a build run as a
// user that can't write the cache makes it. Mutant: the loop over location.ReadPlaces in `(*ringWalk).give` removed (X'
// is back and the recording is refused by the check after the retirement).
// Not parallel: newRig, and t.Setenv.
func TestARetirementTakesEveryPlacesCopyOfASet(t *testing.T) {
	a, b := retireKey(0xa), retireKey(0xb)
	r := newRig(t)
	output := t.TempDir()
	t.Setenv(location.OutputDirectoryVariable, output)
	sibling := retirePlain(0x11)
	first, second := retireReading(0x21, b), retireReading(0x22, b)
	writeReadsFile(t, output, a, readsFile{Sets: []readSet{first, sibling}})
	writeReadsFile(t, r.cache, a, readsFile{Sets: []readSet{second, sibling}})
	// A's sibling is the set a lookup finds once both are gone, so its product is there to be found.
	keyed, err := evaluate(r.root, output, a, sibling, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(output, keyed.key), "out", "a's product")
	if union, err := loadReads(output, a); err != nil || len(union.Sets) != 2 || union.Sets[0].Key != first.Key {
		t.Fatalf("A's two places read together are %+v (%v), want the output directory's set and the sibling", union, err)
	}
	retiredBefore := setsRetired.Load()
	forgetHeldForLife()
	set := readSet{Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: a}})}
	if _, _, _, err := recordUnion(r.root, output, b, "probe", set, placingIn(output)); err != nil {
		t.Fatalf("B's set reading A, whose set exists in two places, was refused: %v", err)
	}
	union, err := loadReads(output, a)
	if err != nil || len(union.Sets) != 1 || union.Sets[0].Key != sibling.Key {
		t.Errorf("A's two places read together after the retirement are %+v (%v), want the sibling alone", union, err)
	}
	if back := readsBackTo(output, a, b); back != "" {
		t.Errorf("A still reaches B after the retirement: %s", back)
	}
	written, err := readsAt(readsPath(output, a))
	identities := []string{setID(first), setID(second)}
	slices.Sort(identities)
	if err != nil || !slices.Equal(written.Retired, identities) {
		t.Errorf("A's retired identities are %q (%v), want both %q", written.Retired, err, identities)
	}
	if retired := setsRetired.Load() - retiredBefore; retired != 2 {
		t.Errorf("%d sets retired, want the two copies", retired)
	}
}

// A set pinned to this tree is never retired, whatever else shares its identity: A holds two sets of one key and entries,
// so one setID, one unpinned and listed first and one pinned to this tree, beside a plain sibling. Retiring the pair
// would retire the pinned one with the other, so the recording is refused for the pin, whichever of the two the walk met
// first, and no file changes and nothing is counted as retired. When the pair is all A holds, neither pinned to this
// tree (one pinned to another tree), the refusal is that no set would be left, which counts A's sets that stay, not the
// identities given up: the pair is one identity and two sets. Mutants: the loop over the sets of the same entries in
// `(*ringWalk).give` checking only the first (the unpinned one, so the pinned set is retired and the first case is
// recorded); the count in retireRing taken as identities given up against sets (the second case retires all of A).
// Not parallel: newRig.
func TestAPinnedSetSharingAnIdentityWithAnOlderOneIsNotRetired(t *testing.T) {
	a, b := retireKey(0xa), retireKey(0xb)
	for _, test := range []struct {
		name string
		sets func(cache string) []readSet
		why  string
	}{
		{"one pinned to this tree, beside a sibling", func(cache string) []readSet {
			unpinned := retireReading(0x22, b)
			pinned := unpinned
			pinned.Pinned = pinTree(cache)
			return []readSet{unpinned, pinned, retirePlain(0x11)}
		}, "it's pinned to this tree"},
		{"the pair is all A holds", func(cache string) []readSet {
			unpinned := retireReading(0x22, b)
			elsewhere := unpinned
			elsewhere.Pinned = "/another/tree"
			return []readSet{unpinned, elsewhere}
		}, "so none would be left"},
	} {
		r := newRig(t)
		sets := test.sets(r.cache)
		if setID(sets[0]) != setID(sets[1]) {
			t.Fatalf("%s: the pair has two identities", test.name)
		}
		writeReadsFile(t, r.cache, a, readsFile{Sets: sets})
		writeReadsFile(t, r.cache, b, readsFile{Sets: []readSet{retirePlain(0x33)}})
		forgetHeldForLife()
		files, retiredBefore := cacheFiles(t, r.cache), setsRetired.Load()
		set := readSet{Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: a}})}
		_, evaluated, _, err := recordUnion(r.root, r.cache, b, "probe", set, placingIn(r.cache))
		if err == nil {
			t.Errorf("%s: B's set reading A was recorded as %s", test.name, evaluated.key)
			continue
		}
		if _, why, found := strings.Cut(err.Error(), "weren't retired: "); !found || !strings.Contains(why, test.why) {
			t.Errorf("%s: the error %q doesn't give the reason %q after \"weren't retired: \"", test.name, err, test.why)
		}
		if after := cacheFiles(t, r.cache); !maps.Equal(after, files) {
			t.Errorf("%s: a refused set changed the cache's files:\nbefore %q\nafter  %q", test.name, files, after)
		}
		if retired := setsRetired.Load() - retiredBefore; retired != 0 {
			t.Errorf("%s: %d sets were retired by a recording that was refused", test.name, retired)
		}
	}
}

// A ring that takes more than one round, through a way of more than one edge, is retired whole. B's set reads A; A holds
// a plain sibling, s1 reading B directly and s2 reading C; C holds a plain sibling and c1 reading B. The first round's
// shortest way from A to B retires s1; the second, A to C to B, retires s2 in A and c1 in C, and the third finds none. The
// recording succeeds with no ring left, the siblings of A and C kept, A's Retired the identities of s1 and s2, C's that of
// c1, and the retired counter up by three. Run again with the rounds bounded to one, the same files are refused ("more
// than 1 rings") with nothing retired and every file as it was. Mutant: maxRetireRounds one, which the second subtest
// sets itself and expects the refusal of; a walk that took only the first way (the first subtest is refused).
// Not parallel: newRig, and maxRetireRounds.
func TestARingThatTakesTwoRoundsAndATwoEdgePathIsRetiredWhole(t *testing.T) {
	a, b, c := retireKey(0xa), retireKey(0xb), retireKey(0xc)
	s1, s2, c1 := retireReading(0x21, b), retireReading(0x22, c), retireReading(0x23, b)
	sibling := retirePlain(0x11)
	// built is a rig holding the three files and the product B's set will find A by.
	built := func(t *testing.T) *rig {
		t.Helper()
		r := newRig(t)
		writeReadsFile(t, r.cache, a, readsFile{Sets: []readSet{sibling, s1, s2}})
		writeReadsFile(t, r.cache, c, readsFile{Sets: []readSet{sibling, c1}})
		writeReadsFile(t, r.cache, b, readsFile{Sets: []readSet{retirePlain(0x33)}})
		keyed, err := evaluate(r.root, r.cache, a, sibling, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(r.cache, keyed.key), "out", "a's product")
		forgetHeldForLife()
		return r
	}
	record := func(r *rig) error {
		set := readSet{Entries: sortedEntries([]readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: a}})}
		_, _, _, err := recordUnion(r.root, r.cache, b, "probe", set, placingIn(r.cache))
		return err
	}
	t.Run("whole", func(t *testing.T) {
		r := built(t)
		retiredBefore := setsRetired.Load()
		if err := record(r); err != nil {
			t.Fatalf("B's set reading A, whose ring takes two rounds, was refused: %v", err)
		}
		if readsBackTo(r.cache, a, b) != "" && readsBackTo(r.cache, b, a) != "" {
			t.Error("a ring is left between A and B")
		}
		for _, check := range []struct {
			nameKey string
			retired []readSet
		}{{a, []readSet{s1, s2}}, {c, []readSet{c1}}} {
			file, err := loadReads(r.cache, check.nameKey)
			if err != nil || len(file.Sets) != 1 || file.Sets[0].Key != sibling.Key {
				t.Errorf("%s's sets after the retirement are %+v (%v), want the sibling alone", check.nameKey[62:], file.Sets, err)
			}
			var identities []string
			for _, set := range check.retired {
				identities = append(identities, setID(set))
			}
			slices.Sort(identities)
			if !slices.Equal(file.Retired, identities) {
				t.Errorf("%s's retired identities are %q, want %q", check.nameKey[62:], file.Retired, identities)
			}
		}
		if retired := setsRetired.Load() - retiredBefore; retired != 3 {
			t.Errorf("%d sets retired, want 3", retired)
		}
	})
	t.Run("bounded to one round", func(t *testing.T) {
		original := maxRetireRounds
		t.Cleanup(func() { maxRetireRounds = original })
		maxRetireRounds = 1
		r := built(t)
		files, retiredBefore := cacheFiles(t, r.cache), setsRetired.Load()
		err := record(r)
		if err == nil || !strings.Contains(err.Error(), "more than 1 rings") {
			t.Fatalf("B's set with the rounds bounded to one: %v, want the refusal \"more than 1 rings\"", err)
		}
		if after := cacheFiles(t, r.cache); !maps.Equal(after, files) {
			t.Errorf("a refused set changed the cache's files:\nbefore %q\nafter  %q", files, after)
		}
		if retired := setsRetired.Load() - retiredBefore; retired != 0 {
			t.Errorf("%d sets were retired by a recording that was refused", retired)
		}
	})
}
