package build_cache

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A read through a symbolic link and then `..` is keyed where the kernel lands, the link's target's parent, never where
// filepath.Clean puts it by the spelling: chg_6p4j4p8f's node_fs_directory_inputs, whose oracles read link-deep/..,
// with link-deep a link to nested/deeper, so an entry read there, link-deep/../link-inside, is nested/link-inside, a
// link the tree carries, where the spelling's link-inside beside link-deep is no path at all, and was refused as
// untracked (Adam, Oct 18). The link a `..` stepped out of is keyed too, since it decides where the read lands, even
// where it lands where the spelling does (link-directory/..), which keeps the spelling; a dangling link's `..` stops at
// the link, as the kernel's lookup does. Mutants that each fail it: kernelPath back to filepath.Clean, which refuses
// the run; the crossed links unrecorded; a link crossed only when it lands elsewhere; a dangling link's `..` taken by
// its spelling.
// Not parallel: newRig.
func TestAReadThroughALinkThenDotDotIsKeyedWhereTheKernelLands(test *testing.T) {
	rig := newRig(test)
	inputs := filepath.Join(rig.root, "inputs")
	write(test, inputs, "nested/inside.txt", "inside\n")
	write(test, inputs, "nested/deeper/leaf.txt", "leaf\n")
	write(test, inputs, "plain.txt", "plain\n")
	for link, target := range map[string]string{
		"nested/link-inside": "inside.txt",
		"link-deep":          "nested/deeper",
		"link-directory":     "nested",
		"dangling":           "absent",
	} {
		if symlinkError := os.Symlink(target, filepath.Join(inputs, link)); symlinkError != nil {
			test.Fatal(symlinkError)
		}
	}
	gitIn(test, rig.root, "add", "inputs")
	gitIn(test, rig.root, "commit", "-q", "-m", "inputs")
	forgetTracked()
	Product(test, port, building("built"))
	build := rig.built(test)["port"]
	child := rig.pid + 1
	// Spelled by hand: r.path joins, and filepath.Join cleans the `..` away before the trace holds it.
	rig.window(build.Build, func() {
		rig.add(
			rig.pid,
			`newfstatat(AT_FDCWD, %q, {st_mode=S_IFLNK|0777, st_size=10, ...}, AT_SYMLINK_NOFOLLOW) = 0`,
			rig.root+"/inputs/link-deep/../link-inside",
		)
		rig.add(rig.pid, `clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD) = %d`, child)
		rig.add(child, `chdir(%q) = 0`, rig.path("inputs"))
		rig.add(
			child,
			`newfstatat(AT_FDCWD, "link-deep/../deeper/leaf.txt", {st_mode=S_IFREG|0644, st_size=5, ...}, 0) = 0`,
		)
		rig.add(
			child,
			`newfstatat(AT_FDCWD, "link-directory/../link-deep", {st_mode=S_IFLNK|0777, st_size=13, ...}, AT_SYMLINK_NOFOLLOW) = 0`,
		)
		rig.add(
			child,
			`newfstatat(AT_FDCWD, "dangling/../plain.txt", 0x7ffc, 0) = -1 ENOENT (No such file or directory)`,
		)
		rig.add(child, "+++ exited with 0 +++")
	})
	settlement := rig.settle(test)
	if len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	got := rig.entries(test, build.NameKey)
	for _, want := range []string{
		"link inputs/link-deep",
		"link inputs/nested/link-inside",
		"exists inputs/nested/deeper/leaf.txt",
		"link inputs/link-directory",
		"link inputs/dangling",
	} {
		if !slices.Contains(got, want) {
			test.Fatalf("the read set %q lacks %q", got, want)
		}
	}
	for _, spelled := range []string{
		"inputs/link-inside",
		"inputs/deeper/leaf.txt",
		"inputs/deeper",
		"inputs/plain.txt",
	} {
		if slices.ContainsFunc(got, func(entry string) bool { return strings.HasSuffix(entry, " "+spelled) }) {
			test.Fatalf("the read set %q keys the spelling's %s", got, spelled)
		}
	}
}

// handedBuilding is a LeanProductOf build, a top-level function of what it's handed: it writes port's product.
func handedBuilding(_ Handed, directory string) error {
	return building("built")(directory)
}

// A LeanProductOf build is keyed by its window and its declared files, as a lean build is, and its handed paths never
// key it by their spelling (#zb9268t, Node's and Tests' rulings). Settle already refuses reading what a handed path
// holds outside the tree's and the cache's places ("other"), and what's under the temporary directory that the run
// didn't make; what it keys by spelling is a path only looked for, an absolute entry. So a handed build that looks for
// a path at or under a handed root refuses the settle, named; one reading only the tree settles; and a lean build that
// isn't handed keeps today's absolute entry for the same lookup. A lookup under home, kept as a home entry by its ~/
// spelling, refuses as an absolute one does. Mutants that each fail it: the refusal off; the handed paths never
// journaled; a root matched by prefix without its separator; Settle handing the refusal no home.
// Not parallel: newRig.
func TestAHandedBuildsAbsoluteReadUnderItsPathsRefusesIt(test *testing.T) {
	outside := "/var/lib/adamic-handed-zb9268t"
	home, homeDirectoryError := os.UserHomeDir()
	if homeDirectoryError != nil {
		test.Fatal(homeDirectoryError)
	}
	inHome := filepath.Join(home, "adamic-handed-zb9268t")
	for _, each := range []struct {
		name, root, path string
		read             func(rig *rig, pid int, path string)
		handed           bool
		refused          string
	}{
		{"looked for under a handed path", outside, outside + "/specs.json", (*rig).missing, true, "by its spelling"},
		{
			"looked for beside a handed path, not under it",
			outside,
			outside + "-sibling/specs.json",
			(*rig).missing,
			true,
			"",
		},
		{"content under a handed path", outside, outside + "/specs.json", (*rig).open, true, "other"},
		{
			"content under the temporary directory",
			outside,
			filepath.Join(os.TempDir(), "adamic-handed-zb9268t", "specs.json"),
			(*rig).open,
			true,
			"temp not made by this run",
		},
		{"the tree alone", outside, "source/a.c", (*rig).open, true, ""},
		{"looked for by a lean build that isn't handed", outside, outside + "/specs.json", (*rig).missing, false, ""},
		{
			"looked for under a handed path in home",
			inHome,
			inHome + "/node_modules/missing.js",
			(*rig).missing,
			true,
			"by its spelling",
		},
	} {
		// Not parallel: newRig changes the working directory (test.Chdir), repositoryRoot and the
		// build environment (ADAMIC_BUILD_TRACE, ADAMIC_BUILD_CACHE_DIR) through test.Setenv.
		test.Run(each.name, func(test *testing.T) {
			rig := newRig(test)
			if each.handed {
				LeanProductOf(test, Handed{Inputs: port, Paths: []string{each.root}}, handedBuilding)
			} else {
				LeanProduct(test, port, building("built"))
			}
			build := rig.built(test)["port"]
			rig.window(build.Build, func() { each.read(rig, rig.pid, each.path) })
			settlement := rig.settle(test)
			refusals := strings.Join(settlement.Refused, "\n")
			switch {
			case each.refused != "" && (len(settlement.Refused) != 1 || !strings.Contains(refusals, each.refused)):
				test.Fatalf(
					"settled %q, refused %q; want refused for %q",
					settlement.Settled,
					settlement.Refused,
					each.refused,
				)
			case each.refused == "" && len(settlement.Settled) != 1:
				test.Fatalf("settled %q, refused %q; want it settled", settlement.Settled, settlement.Refused)
			}
		})
	}
}

// A path is classed by the deepest of home and the temporary places that holds it, whichever way they nest (#e1wpvc7,
// Loom's ruling): a sealed image's home is /tmp/home, under a temporary place, and a keeper box's job tmpdir is
// ~/.cache/loom-keeper-tmp, a temporary place under home. With home under the test's temporary directory, a content
// read in home refuses naming home, a handed build's lookup under a handed path in home refuses by its spelling, and a
// lean build's lookup in home is kept as a home entry. With `TMPDIR` under home, a content read in it refuses as temp
// the run didn't make, a lean build's lookup in it keeps no home entry, and a content read beside it in home refuses
// naming home. Mutants that each fail it: the temporary places matched first, first match wins (home under a temporary
// place); home matched first (the temporary place under home).
// Not parallel: newRig, and it sets `HOME` and `TMPDIR`.
func TestAPathIsClassedByTheDeepestOfHomeAndTheTemporaryPlaces(test *testing.T) {
	keeper := filepath.Join(".cache", "loom-keeper-tmp")
	// port built whole, lean, and lean handed a path in home.
	whole := func(test *testing.T, _ string) { Product(test, port, building("built")) }
	lean := func(test *testing.T, _ string) { LeanProduct(test, port, building("built")) }
	handed := func(test *testing.T, home string) {
		LeanProductOf(
			test,
			Handed{Inputs: port, Paths: []string{filepath.Join(home, "adamic-handed-e1wpvc7")}},
			handedBuilding,
		)
	}
	for _, each := range []struct {
		name string
		// temporary is `TMPDIR`, relative to home, or "" to leave `TMPDIR` as the run has it; path is the read,
		// relative to home too.
		temporary, path string
		build           func(test *testing.T, home string)
		read            func(rig *rig, pid int, path string)
		// refused is what the refusal names, followed by the read's path when it ends in ": " as a class's list does,
		// or "" for a settled build, whose set holds entry when kept and doesn't when not.
		refused, entry string
		kept           bool
	}{
		{
			"home under a temporary place, its content read",
			"",
			".adamic-not-keyable",
			whole,
			(*rig).open,
			"home: ",
			"",
			false,
		},
		{
			"home under a temporary place, a handed build's lookup",
			"",
			"adamic-handed-e1wpvc7/node_modules/missing.js",
			handed,
			(*rig).missing,
			"by its spelling",
			"",
			false,
		},
		{
			"home under a temporary place, a lean build's lookup",
			"",
			"adamic-e1wpvc7/missing.js",
			lean,
			(*rig).missing,
			"",
			"home ~/adamic-e1wpvc7/missing.js",
			true,
		},
		{
			"a temporary place under home, its content read",
			keeper,
			filepath.Join(keeper, "adamic-left-by-someone"),
			whole,
			(*rig).open,
			"temp not made by this run: ",
			"",
			false,
		},
		{
			"a temporary place under home, a lean build's lookup",
			keeper,
			filepath.Join(keeper, "adamic-e1wpvc7", "missing.js"),
			lean,
			(*rig).missing,
			"",
			"home ~/" + filepath.ToSlash(filepath.Join(keeper, "adamic-e1wpvc7", "missing.js")),
			false,
		},
		{
			"a temporary place under home, a content read beside it",
			keeper,
			filepath.Join(".cache", "adamic-not-keyable"),
			whole,
			(*rig).open,
			"home: ",
			"",
			false,
		},
	} {
		// Not parallel: newRig changes the working directory (test.Chdir) and repositoryRoot, and the
		// subtest sets `HOME` and `TMPDIR` through test.Setenv for the settle.
		test.Run(each.name, func(test *testing.T) {
			rig := newRig(test)
			// Resolved, as the rig's root is: a read recorded through a link is classed as what it resolves to.
			directory, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
			if resolveSymlinksError != nil {
				test.Fatal(resolveSymlinksError)
			}
			home := filepath.Join(directory, "home")
			if createDirectoryError := os.MkdirAll(filepath.Join(home, keeper), 0o755); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			each.build(test, home)
			build := rig.built(test)["port"]
			path := filepath.Join(home, each.path)
			rig.window(build.Build, func() { each.read(rig, rig.pid, path) })
			// Only the settle reads them: the build ran under the run's own home and temporary directory.
			test.Setenv("HOME", home)
			if each.temporary != "" {
				test.Setenv("TMPDIR", filepath.Join(home, each.temporary))
			}
			settlement := rig.settle(test)
			if each.refused != "" {
				want := each.refused
				if strings.HasSuffix(want, ": ") {
					want += path
				}
				if len(settlement.Refused) != 1 ||
					!strings.Contains(settlement.Refused[0], want) ||
					len(settlement.Settled) != 0 {
					test.Fatalf(
						"settled %q, refused %q; want a refusal naming %q",
						settlement.Settled,
						settlement.Refused,
						want,
					)
				}
				return
			}
			if len(settlement.Settled) != 1 {
				test.Fatalf("settled %q, refused %q; want it settled", settlement.Settled, settlement.Refused)
			}
			if entries := rig.entries(test, build.NameKey); slices.Contains(entries, each.entry) != each.kept {
				test.Fatalf("the read set %q holding %q is %v; want %v", entries, each.entry, !each.kept, each.kept)
			}
		})
	}
}

// A LeanProductOf build's read of a file of the tree its Files don't name is keyed by its window (Tests' condition on
// stage3/lane/adapted_tree): a lean caller's census holds what its Go code reaches, and no census sees what a process
// it starts reads, as the adapted tree's python reads the adaptations beside apply.py. So a handed build whose child
// reads an undeclared file settles with that file's content in its set, a runner finds the product, and an edit to the
// file misses, naming it. Outside a trace every product, lean or not, is keyed by its declared inputs alone, for its
// own machine, and never leaves it: the tree builder refuses an untraced build, and a runner never builds. Mutants
// that each fail it: a lean build's reads taken without its window; the window's subprocesses dropped.
// Not parallel: newRig.
func TestAHandedBuildsUndeclaredReadIsKeyedByItsWindow(test *testing.T) {
	rig := newRig(test)
	LeanProductOf(test, Handed{Inputs: port, Paths: []string{"/var/lib/adamic-handed-undeclared"}}, handedBuilding)
	build := rig.built(test)["port"]
	child := rig.pid + 1
	rig.window(build.Build, func() {
		rig.open(rig.pid, "source/a.c")
		rig.add(rig.pid, `clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD) = %d`, child)
		rig.open(child, "notes.txt")
		rig.add(child, "+++ exited with 0 +++")
	})
	settlement := rig.settle(test)
	if len(settlement.Settled) != 1 {
		test.Fatalf("settled %q, refused %q", settlement.Settled, settlement.Refused)
	}
	if slices.Contains(port.Files, "notes.txt") {
		test.Fatalf("port declares notes.txt, so its read proves nothing undeclared: %q", port.Files)
	}
	if entries := rig.entries(test, build.NameKey); !slices.Contains(entries, "content notes.txt") {
		test.Fatalf("the set of a handed build whose child read notes.txt lacks it: %q", entries)
	}
	product, readingError := reading(test, port)
	if readingError != nil {
		test.Fatalf("a runner didn't find the settled product: %v", readingError)
	}
	write(test, rig.root, "notes.txt", "another note\n")
	if found, readingError := reading(
		test,
		port,
	); !errors.Is(readingError, ErrorNotBuilt) || !strings.Contains(readingError.Error(), "content notes.txt") {
		test.Fatalf(
			"an edit to the undeclared file it read found %q, %v; want a miss naming content notes.txt (it was %s)",
			found,
			readingError,
			product,
		)
	}
}

// refusedHandedRead holds a handed build's reads by where they sit, as spelled and as resolved, whatever kind keys them
// by their spelling (Tests' musts on c4e510e52d): a root handed through a link against the path the window recorded
// resolved, and the other way round; a temporary directory reached through a link; a lookup under home, which the
// window keeps as a home entry by its ~/ spelling (Builder's npm installs sit at ~/loom-builder/node/<hash>); and a
// system directory, keyed by whether it's there. A product and a system file are valued by content, and a tree entry is
// the tree's, so those are kept. Mutants that each fail it: roots and reads compared only as spelled; a home entry left
// unexpanded; only absolute entries checked.
func TestAHandedBuildRefusesAReadKeyedBySpellingUnderItsPathsHoweverItsSpelled(test *testing.T) {
	test.Parallel()
	real, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	link := filepath.Join(test.TempDir(), "link")
	if symlinkError := os.Symlink(real, link); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	home := "/home/adamic-handed-zb9268t"
	install := home + "/loom-builder/node/abc"
	elsewhere := "/var/lib/adamic-handed-zb9268t-temporary"
	for _, each := range []struct {
		name      string
		handed    []string
		temporary string
		read      readEntry
		refused   bool
	}{
		{
			"a root handed through a link, the read recorded resolved",
			[]string{filepath.Join(link, "handed")},
			elsewhere,
			readEntry{Kind: "absolute", Path: filepath.Join(real, "handed", "specs.json")},
			true,
		},
		{
			"a root handed resolved, the read recorded through a link",
			[]string{filepath.Join(real, "handed")},
			elsewhere,
			readEntry{Kind: "absolute", Path: filepath.Join(link, "handed", "specs.json")},
			true,
		},
		{
			"a temporary directory reached through a link",
			nil,
			link,
			readEntry{Kind: "absolute", Path: filepath.Join(real, "specs.json")},
			true,
		},
		{
			"beside a root handed through a link",
			[]string{filepath.Join(link, "handed")},
			elsewhere,
			readEntry{Kind: "absolute", Path: filepath.Join(real, "handed-sibling", "specs.json")},
			false,
		},
		{
			"a lookup under home kept by its spelling",
			[]string{install},
			elsewhere,
			readEntry{Kind: "home", Path: "~/loom-builder/node/abc/node_modules/missing.js"},
			true,
		},
		{
			"a lookup under home beside the root",
			[]string{install},
			elsewhere,
			readEntry{Kind: "home", Path: "~/loom-builder/node/abcd/node_modules/missing.js"},
			false,
		},
		{
			"a system directory under a root",
			[]string{"/usr/lib/adamic-handed-zb9268t"},
			elsewhere,
			readEntry{Kind: "system directory", Path: "/usr/lib/adamic-handed-zb9268t/x"},
			true,
		},
		{
			"a system file under a root",
			[]string{"/usr/lib/adamic-handed-zb9268t"},
			elsewhere,
			readEntry{Kind: "system", Path: "/usr/lib/adamic-handed-zb9268t/x"},
			false,
		},
		{
			"a product under a root",
			[]string{"/var/cache/adamic-handed-zb9268t"},
			elsewhere,
			readEntry{Kind: "product", Path: "/var/cache/adamic-handed-zb9268t/0123456789ab"},
			false,
		},
		{
			"a tree entry spelled like a root",
			[]string{"source"},
			elsewhere,
			readEntry{Kind: "exists", Path: "source/a.c"},
			false,
		},
	} {
		test.Run(each.name, func(test *testing.T) {
			// Each row only reads the roots the parent made, so the rows run side by side.
			test.Parallel()
			entry := journalEntry{Handed: handedRoots(each.handed), Temporary: each.temporary}
			why := refusedHandedRead(entry, readSet{Entries: []readEntry{each.read}}, home)
			if refused := why != ""; refused != each.refused {
				test.Fatalf(
					"refusedHandedRead(%q under %q) = %q; want refused %v",
					each.read.Path,
					each.handed,
					why,
					each.refused,
				)
			}
		})
	}
}

// An upstream settled again in one tree with other bytes still values as its reader recorded (#xjqwsad, block 165's
// lint void): the set the reader found it by is pinned for the tree, so the union never folds it away, and a product
// entry is valued by the set, valid on this tree with its product here, whose product has the bytes the entry
// recorded, the newest only when none does. D reads U at its first build; U settles five times more, each with other
// bytes; D is still found, with U's first build as its upstream, in this cache and in a copy of it at another path, a
// runner's. Mutants that each fail it: the pin off; the match off.
// Not parallel: newRig, and it sets ADAMIC_BUILD_TRACE.
func TestAReaderStillFindsTheUpstreamBuildItRead(test *testing.T) {
	rig := newRig(test)
	built, reader := strings.Repeat("a", 64), strings.Repeat("d", 64)
	settle := func(nameKey string, entries []readEntry, content string) string {
		test.Helper()
		_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, nameKey[:1], readSet{
			Entries: entries,
		}, func(key string) string {
			directory := filepath.Join(rig.cache, key)
			write(test, directory, "out", content)
			return directory
		})
		if recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
		return evaluated.key
	}
	first := settle(built, []readEntry{{Kind: "content", Path: "source/a.c"}}, "first")
	read := settle(reader, []readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: built}}, "reader")
	for index, path := range []string{"source/b.c", "include/x.h", "notes.txt", "go.sum", "go.mod"} {
		settle(
			built,
			[]readEntry{{Kind: "content", Path: "source/a.c"}, {Kind: "content", Path: path}},
			fmt.Sprintf("build %d", index),
		)
	}
	// A lookup outside the trace, as a runner's or the next build's, holding nothing from the settlements.
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	readProducts.Clear()
	elsewhere := filepath.Join(test.TempDir(), "cache")
	if copyFileSystemError := os.CopyFS(elsewhere, os.DirFS(rig.cache)); copyFileSystemError != nil {
		test.Fatal(copyFileSystemError)
	}
	for _, cache := range []string{rig.cache, elsewhere} {
		found, productForError := productFor(rig.root, cache, reader, 0, nil)
		if productForError != nil || found.key != read {
			test.Fatalf(
				"in %s the reader is found under %q (%v, %s), want %s",
				cache,
				found.key,
				productForError,
				found.why,
				read,
			)
		}
		if !slices.ContainsFunc(
			found.upstreams,
			func(one upstream) bool { return one.directory == filepath.Join(cache, first) },
		) {
			test.Fatalf("in %s the reader's upstreams are %+v, want U's first build %s", cache, found.upstreams, first)
		}
	}
}

// Adam's shape (#xjqwsad, chg_08hty4at's tree on Adam, three times): within one tree's build, re-records of an upstream
// (rerecord's recordReads, a set that found its product under a key it didn't store) put each set first, so the cap's
// trim pushes out the oldest, and a re-record of the same entries replaces it outright: either way the very set a
// reader in the tree names leaves its file, and no seed check can catch that. The pin keeps it through both. D reads
// U's first build; U is re-recorded keptSets+1 times with other entries and once with the first's own entries under
// another key, then settled once more with other bytes, its product here; U's file still holds the first set, and D is
// still found with U's first build as its upstream, by the bytes it recorded, not the newest's. Mutants that each fail
// it: the trim ignoring pins (keptSetsOf evicting at the cap); recordReads replacing a pinned set of the same entries;
// entryProduct taking the newest always (Node's).
// Not parallel: newRig, and it sets ADAMIC_BUILD_TRACE.
func TestAReRecordInTheTreeKeepsTheSetAReaderNames(test *testing.T) {
	rig := newRig(test)
	built, reader := strings.Repeat("a", 64), strings.Repeat("d", 64)
	settle := func(nameKey string, entries []readEntry, content string) string {
		test.Helper()
		_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, nameKey[:1], readSet{
			Entries: entries,
		}, func(key string) string {
			directory := filepath.Join(rig.cache, key)
			write(test, directory, "out", content)
			return directory
		})
		if recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
		return evaluated.key
	}
	firstEntries := []readEntry{{Kind: "content", Path: "source/a.c"}}
	first := settle(built, firstEntries, "first")
	read := settle(reader, []readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: built}}, "reader")
	rerecords := [][]readEntry{}
	for _, path := range []string{"source/b.c", "include/x.h", "notes.txt", "go.sum", "go.mod"} {
		rerecords = append(rerecords, []readEntry{{Kind: "content", Path: "source/a.c"}, {Kind: "content", Path: path}})
	}
	rerecords = append(rerecords, []readEntry{{Kind: "content", Path: "source/a.c", Value: "another build's"}})
	for index, entries := range rerecords {
		if recordReadsError := recordReads(
			rig.cache,
			built,
			"a",
			readSet{Recorded: now(), Key: fmt.Sprintf("%064x", index+1), Entries: entries},
		); recordReadsError != nil {
			test.Fatal(recordReadsError)
		}
	}
	// And U settles once more in the tree with other bytes, its product here, so the newest set with a product present
	// is that later build's: only the match finds the first.
	if later := settle(
		built,
		[]readEntry{{Kind: "content", Path: "source/a.c"}, {Kind: "content", Path: "include/x.h"}},
		"later",
	); later == first {
		test.Fatalf("U's later build kept the first's key %s", first)
	}
	file, loadReadsError := loadReads(rig.cache, built)
	if loadReadsError != nil {
		test.Fatal(loadReadsError)
	}
	if len(rerecords)-1 <= keptSets ||
		!slices.ContainsFunc(file.Sets, func(set readSet) bool { return set.Key == first }) {
		test.Fatalf(
			"U's read set file holds %d sets without U's first build %s, after %d re-records",
			len(file.Sets),
			first,
			len(rerecords),
		)
	}
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	readProducts.Clear()
	found, productForError := productFor(rig.root, rig.cache, reader, 0, nil)
	if productForError != nil || found.key != read {
		test.Fatalf("the reader is found under %q (%v, %s), want %s", found.key, productForError, found.why, read)
	}
	if !slices.ContainsFunc(
		found.upstreams,
		func(one upstream) bool { return one.directory == filepath.Join(rig.cache, first) },
	) {
		test.Fatalf("the reader's upstreams are %+v, want U's first build %s", found.upstreams, first)
	}
}

// A reader is never valued through a set the lookup itself refuses (refusedSet, #xjqwsad): U's first build is keyed by
// the lean recipe and D reads it; U settles once more, whole, with other bytes. With lean keys on, the match finds D by
// U's first build. With them off, no lean key is matched, built or found, so D misses rather than being valued through
// the lean set. Mutant that fails it: entryProduct not asking refusedSet. A ring's set, refusedSet's other case, is
// held through lookupProduct by the ring tests.
// Not parallel: newRig, and it sets ADAMIC_BUILD_TRACE and ADAMIC_BUILD_LEAN.
func TestAReaderIsNeverValuedThroughASetTheLookupRefuses(test *testing.T) {
	rig := newRig(test)
	built, reader := strings.Repeat("a", 64), strings.Repeat("d", 64)
	settle := func(nameKey string, set readSet, content string) string {
		test.Helper()
		_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, nameKey[:1], set, func(
			key string,
		) string {
			directory := filepath.Join(rig.cache, key)
			write(test, directory, "out", content)
			return directory
		})
		if recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
		return evaluated.key
	}
	first := settle(built, readSet{Entries: []readEntry{{Kind: "content", Path: "source/a.c"}}, Lean: true}, "first")
	read := settle(
		reader,
		readSet{Entries: []readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: built}}},
		"reader",
	)
	if later := settle(
		built,
		readSet{Entries: []readEntry{{Kind: "content", Path: "source/a.c"}, {Kind: "content", Path: "include/x.h"}}},
		"later",
	); later == first {
		test.Fatalf("U's later build kept the first's key %s", first)
	}
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	readProducts.Clear()
	if found, productForError := productFor(
		rig.root,
		rig.cache,
		reader,
		0,
		nil,
	); productForError != nil || found.key != read {
		test.Fatalf(
			"with lean keys on the reader is found under %q (%v, %s), want %s by U's first build",
			found.key,
			productForError,
			found.why,
			read,
		)
	}
	test.Setenv("ADAMIC_BUILD_LEAN", "off")
	readProducts.Clear()
	if found, productForError := productFor(
		rig.root,
		rig.cache,
		reader,
		0,
		nil,
	); productForError != nil || found.key == read {
		test.Fatalf(
			"with lean keys off the reader is found under %q (%v), valued through U's lean set %s",
			found.key,
			productForError,
			first,
		)
	}
}

// An older set is taken at the key it evaluates to on this tree, never at the one it stored (#xjqwsad, Node's must on
// 82d6702c): U's first build reads source/a.c and D reads it; U settles once more, reading include/x.h alone, with
// other bytes. Then a.c changes. U's newest set still finds the later build, whose bytes aren't D's, and U's first set
// now evaluates to a key with no product under it, so D misses: its upstream changed. Taken at its stored key, the
// first set would hand D its old bytes. Mutant that fails it: entryProduct taking the set at set.Key.
// Not parallel: newRig, and it sets ADAMIC_BUILD_TRACE.
func TestAnOlderSetIsTakenAtTheKeyItEvaluatesToHere(test *testing.T) {
	rig := newRig(test)
	built, reader := strings.Repeat("a", 64), strings.Repeat("d", 64)
	settle := func(nameKey string, entries []readEntry, content string) string {
		test.Helper()
		_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, nameKey[:1], readSet{
			Entries: entries,
		}, func(key string) string {
			directory := filepath.Join(rig.cache, key)
			write(test, directory, "out", content)
			return directory
		})
		if recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
		return evaluated.key
	}
	first := settle(built, []readEntry{{Kind: "content", Path: "source/a.c"}}, "first")
	read := settle(reader, []readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: built}}, "reader")
	later := settle(built, []readEntry{{Kind: "content", Path: "include/x.h"}}, "later")
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	forgetHeldForLife()
	if found, productForError := productFor(
		rig.root,
		rig.cache,
		reader,
		0,
		nil,
	); productForError != nil || found.key != read {
		test.Fatalf(
			"before a.c changes the reader is found under %q (%v, %s), want %s by U's first build",
			found.key,
			productForError,
			found.why,
			read,
		)
	}
	write(test, rig.root, "source/a.c", "int a = 2;\n")
	gitIn(test, rig.root, "commit", "-q", "-am", "a.c changes")
	forgetTracked()
	forgetHeldForLife()
	if found, productForError := productFor(
		rig.root,
		rig.cache,
		built,
		0,
		nil,
	); productForError != nil || found.key != later {
		test.Fatalf(
			"after a.c changes U is found under %q (%v, %s), want its later build %s",
			found.key,
			productForError,
			found.why,
			later,
		)
	}
	if found, productForError := productFor(
		rig.root,
		rig.cache,
		reader,
		0,
		nil,
	); productForError != nil || found.key == read {
		test.Fatalf(
			"after a.c changes the reader is found under %q (%v), valued by U's first build %s at its stored key",
			found.key,
			productForError,
			first,
		)
	}
}

// pinnedChain settles a chain of products in `rig`'s cache, a cold tree's shape (fafa8955, #xjqwsad): each of depth+1
// levels L0..Ld settles first reading the level below it, at that one's first build, then a top reader T reads Ld's
// first build, and then every level settles once more, reading include/x.h alone, with other bytes. So every older set
// is pinned and every product entry above L0 takes the fallback. It returns T's name key and the key T is found under.
func pinnedChain(test *testing.T, rig *rig, depth int) (string, string) {
	test.Helper()
	settle := func(nameKey string, entries []readEntry, content string) string {
		test.Helper()
		_, evaluated, _, recordUnionError := recordUnion(rig.root, rig.cache, nameKey, nameKey[:1], readSet{
			Entries: entries,
		}, func(key string) string {
			directory := filepath.Join(rig.cache, key)
			write(test, directory, "out", content)
			return directory
		})
		if recordUnionError != nil {
			test.Fatal(recordUnionError)
		}
		return evaluated.key
	}
	level := func(index int) string { return fmt.Sprintf("%064x", index+1) }
	for index := 0; index <= depth; index++ {
		entries := []readEntry{{Kind: "content", Path: "source/a.c"}}
		if index > 0 {
			entries = append(entries, readEntry{Kind: "product", Path: level(index - 1)})
		}
		settle(level(index), entries, fmt.Sprintf("first %d", index))
	}
	top := strings.Repeat("e", 64)
	read := settle(top, []readEntry{{Kind: "content", Path: "go.mod"}, {Kind: "product", Path: level(depth)}}, "top")
	for index := 0; index <= depth; index++ {
		settle(level(index), []readEntry{{Kind: "content", Path: "include/x.h"}}, fmt.Sprintf("later %d", index))
	}
	return top, read
}

// A pass walks each upstream's sets once, however many readers ask (#xjqwsad, Node's must on fafa8955): tree fafa8955's
// settle held the cache's graph lock for minutes with 36 settlers behind it, since each level of a chain of pinned
// upstreams was walked twice, once by evaluate and again by setUpstreams, so 2^depth set evaluations. Here a chain ten
// deep is found under its own key by a lookup evaluating at most two sets a level. Mutant that fails it: entryProduct
// not holding its answer in the pass (the memo bypassed).
// Not parallel: newRig, and it sets ADAMIC_BUILD_TRACE.
func TestAPassWalksEachUpstreamsSetsOnce(test *testing.T) {
	rig := newRig(test)
	const depth = 10
	top, read := pinnedChain(test, rig, depth)
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	forgetHeldForLife()
	evaluatedBefore, walkedBefore := fallbackEvaluations.Load(), fallbacksWalked.Load()
	found, productForError := productFor(rig.root, rig.cache, top, 0, nil)
	if productForError != nil || found.key != read {
		test.Fatalf(
			"the top reader is found under %q (%v, %s), want %s by every level's first build",
			found.key,
			productForError,
			found.why,
			read,
		)
	}
	if walked := fallbacksWalked.Load() - walkedBefore; walked > depth+1 {
		test.Fatalf("one lookup made %d fallback walks over %d levels, want at most one a level", walked, depth+1)
	}
	if evaluated := fallbackEvaluations.Load() - evaluatedBefore; evaluated > 2*(depth+1) {
		test.Fatalf(
			"one lookup's fallbacks evaluated %d sets over %d levels, want at most %d, two a level",
			evaluated,
			depth+1,
			2*(depth+1),
		)
	}
}

// A pass's fallbacks evaluate at most fallbackBound sets, then every further one takes its upstream's newest, a miss
// and never another value (#xjqwsad, Node's ruling on fafa8955). Mutant that fails it: the bound never spent.
// Not parallel: newRig, it sets ADAMIC_BUILD_TRACE, and it lowers fallbackBound.
func TestAPassesFallbacksStopAtTheirBound(test *testing.T) {
	rig := newRig(test)
	top, read := pinnedChain(test, rig, 3)
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	original := fallbackBound
	fallbackBound = 2
	test.Cleanup(func() { fallbackBound = original })
	forgetHeldForLife()
	before := fallbackEvaluations.Load()
	found, productForError := productFor(rig.root, rig.cache, top, 0, nil)
	if productForError != nil || found.key == read {
		test.Fatalf(
			"with the bound spent the top reader is found under %q (%v), valued past the bound",
			found.key,
			productForError,
		)
	}
	if evaluated := fallbackEvaluations.Load() - before; evaluated > int64(fallbackBound) {
		test.Fatalf("one lookup's fallbacks evaluated %d sets, past their bound of %d", evaluated, fallbackBound)
	}
}

// Pins are capped (keptPinned): a cache that lives past one tree under one path, adamic's own default one on a
// developer's machine, keeps the newest keptPinned pinned sets past keptSets, never every pin a reader ever made. The
// oldest ones go first, and their readers miss and build again, failing closed. Mutant that fails it: the cap dropped.
func TestPinnedSetsAreCapped(test *testing.T) {
	test.Parallel()
	var sets []readSet
	for index := range keptSets + keptPinned + 3 {
		set := readSet{Key: fmt.Sprint(index)}
		if index >= keptSets {
			set.Pinned = "/trees/this/cache"
		}
		sets = append(sets, set)
	}
	kept := keptSetsOf(sets, "/trees/this/cache")
	if len(kept) != keptSets+keptPinned || kept[len(kept)-1].Key != fmt.Sprint(keptSets+keptPinned-1) {
		test.Fatalf(
			"kept %d sets, the oldest %q; want %d, the oldest %d",
			len(kept),
			kept[len(kept)-1].Key,
			keptSets+keptPinned,
			keptSets+keptPinned-1,
		)
	}
}

// A read set file keeps its newest keptSets sets and every older one pinned to its tree, and drops one pinned to
// another tree, a seed's carried in (#xjqwsad). Mutant that fails it: the pins ignored.
func TestAPinnedSetStaysInItsTreeAlone(test *testing.T) {
	test.Parallel()
	var sets []readSet
	for index := range keptSets + 3 {
		sets = append(sets, readSet{Key: fmt.Sprint(index)})
	}
	sets[keptSets].Pinned, sets[keptSets+1].Pinned = "/trees/this/cache", "/trees/other/cache"
	var kept []string
	for _, set := range keptSetsOf(sets, "/trees/this/cache") {
		kept = append(kept, set.Key)
	}
	if want := []string{"0", "1", "2", "3", fmt.Sprint(keptSets)}; !slices.Equal(kept, want) {
		test.Fatalf("kept %q, want %q", kept, want)
	}
}
