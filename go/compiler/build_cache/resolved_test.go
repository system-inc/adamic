package build_cache

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// resolvedLookedUp is nameKey's product as a new process's lookup answers it, holding nothing an earlier lookup or map
// read: the test changes the map and the cache between lookups, which a resolved unit's runner never does.
func resolvedLookedUp(test *testing.T, rig *rig, nameKey string) found {
	test.Helper()
	forgetHeldForLife()
	resolvedMaps.Clear()
	looked, productForError := productFor(rig.root, rig.cache, nameKey, 0, nil)
	if productForError != nil {
		test.Fatalf("name key %s: %v", nameKey[:12], productForError)
	}
	return looked
}

// resolvedMapAt lays a map as Loom's runner writes it, its content given whole, and points ADAMIC_BUILD_RESOLVED at it.
func resolvedMapAt(test *testing.T, content string) {
	test.Helper()
	path := filepath.Join(test.TempDir(), "resolved.json")
	if writeError := os.WriteFile(path, []byte(content), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	test.Setenv(resolvedVariable, path)
}

// resolvedNaming is a version 1 map naming each name key's product key, its sum a stand-in build_cache never reads.
func resolvedNaming(products map[string]string) string {
	var entries []string
	for nameKey, key := range products {
		entries = append(entries, fmt.Sprintf(`%q:{"key":%q,"sum":%q}`, nameKey, key, strings.Repeat("5", 64)))
	}
	return `{"version":1,"products":{` + strings.Join(entries, ",") + `}}`
}

// A resolved lookup finds exactly the product the index would pick, from the map alone: with every read set gone it
// still answers, and a map naming another laid product answers that one, so the map decides and never the index. A name
// key the map lacks, a key it names that isn't laid, and a map that doesn't read are each a miss with its reason, even
// when the read sets would have found the product. Mutants: the map consulted but the read sets answering a name it
// holds; a miss falling back to the read sets; the laid check dropped.
// Not parallel: newRig, and test.Setenv for ADAMIC_BUILD_RESOLVED.
func TestAResolvedLookupFindsTheProductTheIndexWouldPick(test *testing.T) {
	rig := newRig(test)
	Product(test, port, building("port"))
	notes := Inputs{Name: "notes"}
	Product(test, notes, building("notes"))
	built := rig.built(test)
	rig.window(built["port"].Build, func() { rig.open(rig.pid, "source/a.c") })
	rig.window(built["notes"].Build, func() { rig.open(rig.pid, "notes.txt") })
	if settlement := rig.settle(test); len(settlement.Settled) != 2 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	portNameKey, notesNameKey := built["port"].NameKey, built["notes"].NameKey
	for _, nameKey := range []string{portNameKey, notesNameKey} {
		if _, statError := os.Stat(readsPath(rig.cache, nameKey)); statError != nil {
			test.Fatalf("the settled build recorded no read sets: %v", statError)
		}
	}

	// The index's answers, with the variable unset, are what a resolved lookup must give.
	test.Setenv(resolvedVariable, "")
	portIndexed, notesIndexed := resolvedLookedUp(test, rig, portNameKey), resolvedLookedUp(test, rig, notesNameKey)
	if portIndexed.directory == "" || notesIndexed.directory == "" || portIndexed.key == notesIndexed.key {
		test.Fatalf("the index found port %+v and notes %+v; want two laid products", portIndexed, notesIndexed)
	}
	if portIndexed.directory != filepath.Join(rig.cache, portIndexed.key) {
		test.Fatalf("the index found port at %s, not under its key %s", portIndexed.directory, portIndexed.key)
	}

	resolvedMapAt(test, resolvedNaming(map[string]string{portNameKey: portIndexed.key, notesNameKey: notesIndexed.key}))
	for _, want := range []struct {
		nameKey string
		found   found
	}{{portNameKey, portIndexed}, {notesNameKey, notesIndexed}} {
		if looked := resolvedLookedUp(
			test,
			rig,
			want.nameKey,
		); looked.key != want.found.key || looked.directory != want.found.directory {
			test.Fatalf(
				"the map found %s at %q, %q (%s); the index found %s at %s",
				want.nameKey[:12],
				looked.key,
				looked.directory,
				looked.why,
				want.found.key,
				want.found.directory,
			)
		}
	}

	// A map naming port's name key to notes's product answers notes's: the index would have said port's.
	resolvedMapAt(test, resolvedNaming(map[string]string{portNameKey: notesIndexed.key}))
	if looked := resolvedLookedUp(
		test,
		rig,
		portNameKey,
	); looked.key != notesIndexed.key || looked.directory != notesIndexed.directory {
		test.Fatalf(
			"a map naming notes's product for port found %q, %q (%s); want %s",
			looked.key,
			looked.directory,
			looked.why,
			notesIndexed.key,
		)
	}

	// A name key the map lacks misses, though its read sets are still there and the index would find it.
	resolvedMapAt(test, resolvedNaming(map[string]string{notesNameKey: notesIndexed.key}))
	if looked := resolvedLookedUp(
		test,
		rig,
		portNameKey,
	); looked.directory != "" || !strings.Contains(looked.why, "the resolved map names no product") {
		test.Fatalf("a name key the map lacks found %q (%s); want a miss naming the map", looked.directory, looked.why)
	}

	// A key the map names that isn't laid in the cache misses rather than handing out a path to nothing.
	unlaid := strings.Repeat("ab", 32)
	resolvedMapAt(test, resolvedNaming(map[string]string{portNameKey: unlaid}))
	if looked := resolvedLookedUp(
		test,
		rig,
		portNameKey,
	); looked.directory != "" || !strings.Contains(looked.why, "isn't laid") {
		test.Fatalf("a map naming an unlaid key found %q (%s); want a miss", looked.directory, looked.why)
	}

	// A map that doesn't read misses every lookup, even a name key it names well, and never reads the index instead.
	for name, content := range map[string]string{
		"an unknown field": `{"version":1,"products":{"` +
			portNameKey +
			`":{"key":"` +
			portIndexed.key +
			`","sum":"","size":1}}}`,
		"version 2": strings.Replace(
			resolvedNaming(map[string]string{portNameKey: portIndexed.key}),
			`"version":1`,
			`"version":2`,
			1,
		),
		"a key not 64 hex": resolvedNaming(
			map[string]string{portNameKey: portIndexed.key, notesNameKey: "../" + notesIndexed.key},
		),
	} {
		resolvedMapAt(test, content)
		for _, nameKey := range []string{portNameKey, notesNameKey} {
			if looked := resolvedLookedUp(
				test,
				rig,
				nameKey,
			); looked.directory != "" || !strings.Contains(looked.why, "the resolved map doesn't read") {
				test.Errorf(
					"%s: %s found %q (%s); want a miss saying the map doesn't read",
					name,
					nameKey[:12],
					looked.directory,
					looked.why,
				)
			}
		}
	}

	// With the read sets gone, the map alone still answers: the lookup never needed them. Only the files this test's
	// builds recorded are removed.
	for _, nameKey := range []string{portNameKey, notesNameKey} {
		if removeError := os.Remove(readsPath(rig.cache, nameKey)); removeError != nil {
			test.Fatal(removeError)
		}
	}
	test.Setenv(resolvedVariable, "")
	if looked := resolvedLookedUp(test, rig, portNameKey); looked.directory != "" {
		test.Fatalf("the index found port at %s with its read sets removed", looked.directory)
	}
	resolvedMapAt(test, resolvedNaming(map[string]string{portNameKey: portIndexed.key, notesNameKey: notesIndexed.key}))
	for _, want := range []struct {
		nameKey string
		found   found
	}{{portNameKey, portIndexed}, {notesNameKey, notesIndexed}} {
		if looked := resolvedLookedUp(
			test,
			rig,
			want.nameKey,
		); looked.key != want.found.key || looked.directory != want.found.directory {
			test.Fatalf(
				"with no read sets the map found %s at %q, %q (%s); want %s at %s",
				want.nameKey[:12],
				looked.key,
				looked.directory,
				looked.why,
				want.found.key,
				want.found.directory,
			)
		}
	}
}
