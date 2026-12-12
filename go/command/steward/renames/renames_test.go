package renames

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// isolatedEnvironment is the environment a test's git runs with: the `PATH` that finds git, a home of the test's own,
// no global or system configuration and no replace objects, and fixed names and dates, so nothing of the machine's
// git setup reaches what the test reads.
func isolatedEnvironment(test *testing.T) []string {
	test.Helper()
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + test.TempDir(),
		"LC_ALL=C",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_NO_REPLACE_OBJECTS=1",
		"GIT_AUTHOR_NAME=Example",
		"GIT_AUTHOR_EMAIL=example@example.com",
		"GIT_AUTHOR_DATE=2026-12-05T00:00:00Z",
		"GIT_COMMITTER_NAME=Example",
		"GIT_COMMITTER_EMAIL=example@example.com",
		"GIT_COMMITTER_DATE=2026-12-05T00:00:00Z",
	}
}

// repository is a bare git repository a test builds in a temporary directory of its own.
type repository struct {
	directory   string
	environment []string
}

func newRepository(test *testing.T) repository {
	test.Helper()
	built := repository{directory: test.TempDir(), environment: isolatedEnvironment(test)}
	runGit(test, built.git(), nil, "init", "--quiet", "--bare")
	return built
}

func (built repository) git() Git {
	return CommandGit(built.directory, built.environment)
}

// runGit runs git and answers its output without its trailing newline, failing the test when git fails.
func runGit(test *testing.T, git Git, input []byte, arguments ...string) string {
	test.Helper()
	output, gitError := git(input, arguments...)
	if gitError != nil {
		test.Fatal(gitError)
	}
	return strings.TrimSpace(string(output))
}

// commit writes files, path to content, as a commit's whole tree, through an index of its own and never a worktree,
// and answers the commit's name.
func (built repository) commit(test *testing.T, files map[string]string) string {
	test.Helper()
	indexed := CommandGit(
		built.directory,
		append(slices.Clone(built.environment), "GIT_INDEX_FILE="+filepath.Join(test.TempDir(), "index")),
	)
	for _, file := range slices.Sorted(maps.Keys(files)) {
		blob := runGit(test, indexed, []byte(files[file]), "hash-object", "-w", "--stdin")
		runGit(test, indexed, nil, "update-index", "--add", "--cacheinfo", "100644,"+blob+","+file)
	}
	tree := runGit(test, indexed, nil, "write-tree")
	return runGit(test, indexed, nil, "commit-tree", "-m", "commit", tree)
}

// listed builds a base and a candidate from their files and lists the candidate's hits.
func listed(test *testing.T, base map[string]string, candidate map[string]string) Listing {
	test.Helper()
	built := newRepository(test)
	baseCommit := built.commit(test, base)
	candidateCommit := built.commit(test, candidate)
	listing, listError := List(built.git(), baseCommit, candidateCommit)
	if listError != nil {
		test.Fatal(listError)
	}
	return listing
}

// fileText joins lines into a file's text, each ended by a newline.
func fileText(each ...string) string {
	return strings.Join(each, "\n") + "\n"
}

const goModule = "module example.com/project\n\ngo 1.27\n"

// guardSource is a Go file of package name.
func guardSource(name string) string {
	return fileText(
		"// Package "+name+" runs a child and reads its output to its end.",
		"package "+name,
		"",
		"// Run runs a command and waits for it.",
		"func Run() error {",
		"\treturn nil",
		"}",
		"",
		"// Capture runs a command and answers what it wrote.",
		"func Capture() ([]byte, error) {",
		"\treturn nil, nil",
		"}",
	)
}

// guardFolder is a Go package in folder, package name: its Go file, which a move that renames the package edits, and
// a note the move leaves byte for byte the same, the exact blob that says the folder moved.
func guardFolder(folder string, name string) map[string]string {
	return map[string]string{folder + "/childguard.go": guardSource(name), folder + "/notes.md": "notes\n"}
}

// merged is every file of each map in one tree.
func merged(trees ...map[string]string) map[string]string {
	files := map[string]string{}
	for _, each := range trees {
		maps.Copy(files, each)
	}
	return files
}

func TestFolderMoveListsEveryReader(test *testing.T) {
	test.Parallel()
	readers := map[string]string{
		"scripts/run.sh": fileText("#!/bin/sh", "go test ./internal/childguard/"),
		"docs/guide.md": fileText(
			"The guard lives in internal/childguard/childguard.go.",
			"Nothing here names internal/childguardian, nor internal/child_guard.",
		),
		"cloud/map.json": fileText(`{"example.com/project/internal/childguard": "guard"}`),
	}
	base := map[string]string{
		"go.mod": goModule,
		"cmd/tool/main.go": fileText(
			"package main",
			"",
			`import "example.com/project/internal/childguard"`,
			"",
			"func main() { _ = childguard.Run() }",
		),
	}
	candidate := map[string]string{
		"go.mod": goModule,
		"cmd/tool/main.go": fileText(
			"package main",
			"",
			`import "example.com/project/internal/child_guard"`,
			"",
			"func main() { _ = child_guard.Run() }",
		),
	}
	listing := listed(test,
		merged(base, readers, guardFolder("internal/childguard", "childguard")),
		merged(candidate, readers, guardFolder("internal/child_guard", "child_guard")),
	)

	wantMoves := []Move{{Old: "internal/childguard", New: "internal/child_guard", Folder: true, Pairing: PairingExact}}
	if !slices.Equal(listing.Moves, wantMoves) {
		test.Errorf("moves = %v, want %v", listing.Moves, wantMoves)
	}
	wantPackages := []PackageRename{{Folder: "internal/childguard", Old: "childguard", New: "child_guard"}}
	if !slices.Equal(listing.Packages, wantPackages) {
		test.Errorf("packages = %v, want %v", listing.Packages, wantPackages)
	}
	wantHits := []Hit{
		{
			File: "cloud/map.json",
			Line: 1,
			Old:  "example.com/project/internal/childguard",
			New:  "example.com/project/internal/child_guard",
			Kind: KindImportPath,
		},
		{File: "docs/guide.md", Line: 1, Old: "internal/childguard", New: "internal/child_guard", Kind: KindFolder},
		{File: "scripts/run.sh", Line: 2, Old: "internal/childguard", New: "internal/child_guard", Kind: KindFolder},
	}
	if !slices.Equal(listing.Hits, wantHits) {
		test.Errorf("hits =\n%v\nwant\n%v", listing.Hits, wantHits)
	}
}

func TestFileMovedOnItsOwnIsAPathHit(test *testing.T) {
	test.Parallel()
	makefile := fileText("run:", "\tpython3 tools/old-name.py", "\tpython3 tools/old-name.pyc")
	listing := listed(
		test,
		map[string]string{
			"tools/old-name.py": "print('hello')\n",
			"tools/keep.py":     "print('kept')\n",
			"Makefile":          makefile,
		},
		map[string]string{
			"tools/new-name.py": "print('hello')\n",
			"tools/keep.py":     "print('kept')\n",
			"Makefile":          makefile,
		},
	)
	wantMoves := []Move{{Old: "tools/old-name.py", New: "tools/new-name.py", Pairing: PairingExact}}
	if !slices.Equal(listing.Moves, wantMoves) {
		test.Errorf("moves = %v, want %v", listing.Moves, wantMoves)
	}
	wantHits := []Hit{{File: "Makefile", Line: 2, Old: "tools/old-name.py", New: "tools/new-name.py", Kind: KindPath}}
	if !slices.Equal(listing.Hits, wantHits) {
		test.Errorf("hits = %v, want %v", listing.Hits, wantHits)
	}
}

func TestMovesAreDerivedFromExactBlobs(test *testing.T) {
	test.Parallel()
	readme := fileText("go build ./cmd/lint", "go vet ./internal/lint/walk/...", "cat old/one/keep.txt")
	listing := listed(test,
		map[string]string{
			// A folder whose only file the move rewrote and renamed: no rule pairs it, so no move is seen.
			"cmd/lint/main.go": fileText("package main", "", `import "example.com/project/internal/lint/walk"`),
			// The parent folder holds no file of its own, and moves with its children.
			"internal/lint/walk/walk.go": fileText("package walk", "", "// Walk walks.", "func Walk() {}"),
			"internal/lint/parallel/parallel.go": fileText(
				"package parallel",
				"",
				"// Check checks.",
				"func Check() {}",
			),
			// One blob at two paths, each paired with the arrival that keeps its own trailing segments.
			"old/one/keep.txt": "same\n",
			"old/two/keep.txt": "same\n",
			"README.md":        readme,
		},
		map[string]string{
			"cmd/lint_tool/lint.go": fileText("package main", "", "func main() {}"),
			"internal/lint_rules/walk_files/walk.go": fileText(
				"package walk",
				"",
				"// Walk walks.",
				"func Walk() {}",
			),
			"internal/lint_rules/parallel/parallel.go": fileText(
				"package parallel",
				"",
				"// Check checks.",
				"func Check() {}",
			),
			"new/one/keep.txt": "same\n",
			"new/two/keep.txt": "same\n",
			"README.md":        readme,
		},
	)
	wantMoves := []Move{
		{Old: "internal/lint", New: "internal/lint_rules", Folder: true, Pairing: PairingExact},
		{Old: "internal/lint/walk", New: "internal/lint_rules/walk_files", Folder: true, Pairing: PairingExact},
		{Old: "old", New: "new", Folder: true, Pairing: PairingExact},
	}
	if !slices.Equal(listing.Moves, wantMoves) {
		test.Errorf("moves = %v, want %v", listing.Moves, wantMoves)
	}
	if len(listing.Packages) != 0 {
		test.Errorf("packages = %v, want none: no package clause changed", listing.Packages)
	}
	wantHits := []Hit{
		{
			File: "README.md",
			Line: 2,
			Old:  "internal/lint/walk",
			New:  "internal/lint_rules/walk_files",
			Kind: KindFolder,
		},
		{File: "README.md", Line: 3, Old: "old", New: "new", Kind: KindFolder},
	}
	if !slices.Equal(listing.Hits, wantHits) {
		test.Errorf("hits = %v, want %v", listing.Hits, wantHits)
	}
}

func TestAVanishedFolderMovesWhereEveryFileNameReappears(test *testing.T) {
	test.Parallel()
	readme := fileText("see pkg/oldname/a.go", "see tools/old/run.sh")
	listing := listed(test,
		map[string]string{
			// Every file rewritten past git's similarity, so only their names say where the folder went.
			"pkg/oldname/a.go": fileText("package oldname", "", "// A counts apples.", "var A = 1"),
			"pkg/oldname/b.go": fileText("package oldname", "", "// B counts bananas.", "var B = 2"),
			// Its one name reappears in two new folders: a tie, which pairs nothing.
			"tools/old/run.sh": fileText("echo old"),
			"README.md":        readme,
		},
		map[string]string{
			"pkg/new_name/a.go": fileText(
				"package new_name",
				"",
				"// Alpha says hello in another way entirely.",
				`func Alpha() string { return "hello" }`,
			),
			"pkg/new_name/b.go": fileText(
				"package new_name",
				"",
				"// Beta answers with a word of its own.",
				`func Beta() string { return "beta" }`,
			),
			"pkg/new_name/extra.go": fileText("package new_name"),
			"tools/first/run.sh":    fileText("printf 'first one here'"),
			"tools/second/run.sh":   fileText("printf 'second one'"),
			"README.md":             readme,
		},
	)
	wantMoves := []Move{{Old: "pkg/oldname", New: "pkg/new_name", Folder: true, Pairing: PairingFolder}}
	if !slices.Equal(listing.Moves, wantMoves) {
		test.Errorf("moves = %v, want %v", listing.Moves, wantMoves)
	}
	wantPackages := []PackageRename{{Folder: "pkg/oldname", Old: "oldname", New: "new_name"}}
	if !slices.Equal(listing.Packages, wantPackages) {
		test.Errorf("packages = %v, want %v", listing.Packages, wantPackages)
	}
	wantHits := []Hit{{File: "README.md", Line: 1, Old: "pkg/oldname", New: "pkg/new_name", Kind: KindFolder}}
	if !slices.Equal(listing.Hits, wantHits) {
		test.Errorf("hits = %v, want %v", listing.Hits, wantHits)
	}
}

func TestOnlyWholePathSegmentsAreHits(test *testing.T) {
	test.Parallel()
	spellings := []spelling{
		{oldText: "internal/childguard", newText: "internal/child_guard", kind: KindFolder},
		{oldText: "lane", newText: "lanes", kind: KindFolder},
		{oldText: "internal/nest", newText: "internal/nest/inner", kind: KindFolder},
	}
	for text, want := range map[string]string{
		"see internal/childguard/x.go": "internal/childguard",
		"see internal/childguard.":     "internal/childguard",
		"internal/childguard’s doc":    "internal/childguard",
		"cd $root/internal/childguard": "internal/childguard",
		"see internal/childguardian":   "",
		"see xinternal/childguard":     "",
		"see the.internal/childguard":  "",
		"see internal/child_guard":     "",
		"lane/x.go":                    "lane",
		"measure/typescript/lane/x.go": "",
		"lanes/x.go":                   "",
		"internal/nest/x.go":           "internal/nest",
		"internal/nest/inner/x.go":     "",
		// A path read at a commit names where it was then, which the move doesn't change.
		"git show 4d86c305:internal/childguard/x.go":                            "",
		"git show 4d86c305dda261768b35687d199c1b2188c7ab71:internal/childguard": "",
		"git show HEAD:internal/childguard/x.go":                                "internal/childguard",
		"git show 4d86c3:internal/childguard/x.go":                              "internal/childguard",
		"see x4d86c305:internal/childguard/x.go":                                "internal/childguard",
	} {
		hits := lineHits("notes.md", grepLine{number: 1, text: text}, spellings)
		var got string
		if len(hits) == 1 {
			got = hits[0].Old
		}
		if len(hits) > 1 || got != want {
			test.Errorf("%q: hits %v, want one naming %q", text, hits, want)
		}
	}
}

// A folder whose files went to several places is no folder move, though every pair that moved out of it agrees on
// where: internal/oracle went to go/tests/oracle and internal/flow to go/internal/flow, so internal's pairs agree on
// go/tests, and a text naming internal/ names files that went elsewhere. Each file's own move is listed instead.
// Mutant: landedWhole answers every agreed folder whole, and internal is listed as moved to go/tests, with the
// README's line 2 a hit.
func TestAFolderWhoseFilesWentToSeveralPlacesIsNoFolderMove(test *testing.T) {
	test.Parallel()
	readme := fileText("see internal/oracle/notes.md", "the internal/ folder holds the rest")
	oracle := fileText("package oracle", "", "// Oracle answers.", "var Oracle = 1")
	flow := fileText("package flow", "", "// Flow flows.", "var Flow = 2")
	listing := listed(test,
		map[string]string{
			"internal/oracle/oracle.go": oracle,
			"internal/oracle/notes.md":  "oracle notes\n",
			"internal/flow/flow.go":     flow,
			"README.md":                 readme,
		},
		map[string]string{
			"go/tests/oracle/oracle.go": oracle,
			"go/tests/oracle/notes.md":  "oracle notes\n",
			"go/internal/flow/flow.go":  flow,
			"README.md":                 readme,
		},
	)
	wantMoves := []Move{
		{Old: "internal/flow/flow.go", New: "go/internal/flow/flow.go", Pairing: PairingExact},
		{Old: "internal/oracle/notes.md", New: "go/tests/oracle/notes.md", Pairing: PairingExact},
		{Old: "internal/oracle/oracle.go", New: "go/tests/oracle/oracle.go", Pairing: PairingExact},
	}
	if !slices.Equal(listing.Moves, wantMoves) {
		test.Errorf("moves =\n%v\nwant\n%v", listing.Moves, wantMoves)
	}
	wantHits := []Hit{{
		File: "README.md",
		Line: 1,
		Old:  "internal/oracle/notes.md",
		New:  "go/tests/oracle/notes.md",
		Kind: KindPath,
	}}
	if !slices.Equal(listing.Hits, wantHits) {
		test.Errorf("hits =\n%v\nwant\n%v", listing.Hits, wantHits)
	}
}

// A one-segment folder's old name is a hit only as a path, with a slash after it; alone it is a word, which prose
// uses for its own meaning (the bench, internal state). Mutant: bareWord answers false, and the word alone is a hit.
func TestABareWordIsNoHit(test *testing.T) {
	test.Parallel()
	spellings := []spelling{{oldText: "bench", newText: "go/performance", kind: KindFolder}}
	for text, want := range map[string]string{
		"see bench/game.go":   "bench",
		"bench/":              "bench",
		"the bench is warm":   "",
		"cd bench":            "",
		"bench":               "",
		`{"folder": "bench"}`: "",
		"benches/x.go":        "",
	} {
		hits := lineHits("notes.md", grepLine{number: 1, text: text}, spellings)
		var got string
		if len(hits) == 1 {
			got = hits[0].Old
		}
		if len(hits) > 1 || got != want {
			test.Errorf("%q: hits %v, want one naming %q", text, hits, want)
		}
	}
}

// A spelling within a path that opens with ../ is read from its file's folder: from go/command/tool,
// ../../compiler/native is go's own go/compiler/native, no moved path, and from go/internal/split
// ../../tests/workers/... is go/tests/workers/..., while from docs ../compiler/native is the moved one. A ./ lead names
// a path from its file's folder or, as a command run at the root spells it, from the root. A climb out of the tree
// names nothing of it. Mutant: resolvedLead finds no lead, and go/command/tool's correct climb is a hit.
func TestARelativeSpellingIsReadFromItsFilesFolder(test *testing.T) {
	test.Parallel()
	spellings := []spelling{
		{oldText: "compiler/native", newText: "go/compiler/native", kind: KindFolder},
		{oldText: "bench", newText: "go/performance", kind: KindFolder},
		{oldText: "workers/compute/handler.a", newText: "go/tests/workers/compute/handler.a", kind: KindPath},
	}
	for _, example := range []struct {
		file string
		text string
		want string
	}{
		{file: "go/command/tool/tool_test.go", text: `filepath.Abs("../../compiler/native/x.go")`, want: ""},
		{file: "go/command/tool/run.sh", text: "cd ../compiler/native", want: ""},
		{file: "docs/guide.md", text: "see ../compiler/native/x.go", want: "compiler/native"},
		{file: "docs/guide.md", text: "see ../bench/game.go", want: "bench"},
		{file: "docs/guide.md", text: "see compiler/native/x.go", want: "compiler/native"},
		{file: "scripts/run.sh", text: "go test ./compiler/native/", want: "compiler/native"},
		{file: "README.md", text: "go test ./compiler/native/", want: "compiler/native"},
		{file: "README.md", text: "see ../compiler/native", want: ""},
		{file: "go/performance/run.go", text: `filepath.Join("..", "x", "../bench/x")`, want: ""},
		{file: "go/internal/split/x_test.go", text: `lowered(t, "../../tests/workers/compute/handler.a")`, want: ""},
		{file: "docs/guide.md", text: "see ../workers/compute/handler.a", want: "workers/compute/handler.a"},
	} {
		hits := lineHits(example.file, grepLine{number: 1, text: example.text}, spellings)
		var got string
		if len(hits) == 1 {
			got = hits[0].Old
		}
		if len(hits) > 1 || got != example.want {
			test.Errorf("%s: %q: hits %v, want one naming %q", example.file, example.text, hits, example.want)
		}
	}
}

// A one-segment folder's hit names the folder or a path the base held under it: bench/game.go and bench/ name the
// moved bench, and so does Go's ./bench/... pattern, while bench/trees, which the base never held, is another tree's (a
// benchmark's name in prose), as testing/fstest is Go's own. Mutant: namesHeld holds every path, and bench/trees is a
// hit.
func TestAFolderHitNamesAPathTheBaseHeld(test *testing.T) {
	test.Parallel()
	readme := fileText(
		"see bench/game.go",
		"a third of bench/trees' time",
		"bench/ holds the suite",
		"go vet ./bench/...",
	)
	game := fileText("package bench", "", "// Game times the game.", "var Game = 1")
	listing := listed(test,
		map[string]string{"bench/game.go": game, "bench/notes.md": "notes\n", "README.md": readme},
		map[string]string{"go/performance/game.go": game, "go/performance/notes.md": "notes\n", "README.md": readme},
	)
	wantMoves := []Move{{Old: "bench", New: "go/performance", Folder: true, Pairing: PairingExact}}
	if !slices.Equal(listing.Moves, wantMoves) {
		test.Errorf("moves = %v, want %v", listing.Moves, wantMoves)
	}
	var lines []int
	for _, hit := range listing.Hits {
		lines = append(lines, hit.Line)
	}
	if !slices.Equal(lines, []int{1, 3, 4}) {
		test.Errorf("hits on README.md's lines %v, want 1, 3 and 4\n%v", lines, listing.Hits)
	}
}

func TestTestAnchorsAreHitsInTestStringLiteralsOnly(test *testing.T) {
	test.Parallel()
	mutants := fileText(
		"package lower",
		"",
		"// childguard.Run in a comment is no anchor.",
		"var mutants = []string{",
		"\t\"\\t\\tchildguard.Capture(command)\\n\",",
		"\t`first line",
		"\tchildguard.Run(command)`,",
		"\t\"a sentence that ends in childguard.\",",
		"\t\"mychildguard.Run(command)\",",
		"}",
	)
	notATest := fileText("package lower", "", `var anchor = "childguard.Capture("`)
	readers := map[string]string{
		"go.mod":                         goModule,
		"internal/lower/mutants_test.go": mutants,
		"internal/lower/anchor.go":       notATest,
	}
	listing := listed(test,
		merged(readers, guardFolder("internal/childguard", "childguard")),
		merged(readers, guardFolder("internal/child_guard", "child_guard")),
	)
	wantHits := []Hit{
		{
			File: "internal/lower/mutants_test.go",
			Line: 5,
			Old:  "childguard.",
			New:  "child_guard.",
			Kind: KindTestAnchor,
		},
		{
			File: "internal/lower/mutants_test.go",
			Line: 7,
			Old:  "childguard.",
			New:  "child_guard.",
			Kind: KindTestAnchor,
		},
	}
	if !slices.Equal(listing.Hits, wantHits) {
		test.Errorf("hits =\n%v\nwant\n%v", listing.Hits, wantHits)
	}
}

func TestDatedRecordsAreSkipped(test *testing.T) {
	test.Parallel()
	naming := "go test ./internal/childguard/\n"
	readers := map[string]string{
		"notes/run.log":             naming,
		"stage3/evidence/proof.txt": naming,
		"measure/typescript/meter/runs/20261007T053859Z.fVzNrN/out.txt": naming,
		"review/compiler/notes.md":                                      naming,
		"internal/oracle/testdata/review/case.md":                       naming,
		"measure/typescript/meter/runs/summary.md":                      naming,
		"notes/borrow-chains/README.md":                                 naming,
		"stage3/area-stack/REPORT.md":                                   naming,
		"stage1/cohere/type_aware/validation-volume/a.txt":              naming,
		"oracles/testdata/auditcorpus/case.md.txt":                      naming,
		"verify/catalog/logs/00-whole-control.jsonl":                    naming,
	}
	listing := listed(test,
		merged(readers, guardFolder("internal/childguard", "childguard")),
		merged(readers, guardFolder("internal/child_guard", "child_guard")),
	)

	var hitFiles []string
	var recordFiles []string
	for _, hit := range listing.Hits {
		hitFiles = append(hitFiles, hit.File)
	}
	for _, hit := range listing.RecordHits {
		recordFiles = append(recordFiles, hit.File)
	}
	if want := []string{
		"internal/oracle/testdata/review/case.md",
		"measure/typescript/meter/runs/summary.md",
	}; !slices.Equal(
		hitFiles,
		want,
	) {
		test.Errorf("hits in %v, want %v", hitFiles, want)
	}
	wantRecords := []string{
		"measure/typescript/meter/runs/20261007T053859Z.fVzNrN/out.txt",
		"notes/borrow-chains/README.md",
		"notes/run.log",
		"oracles/testdata/auditcorpus/case.md.txt",
		"review/compiler/notes.md",
		"stage1/cohere/type_aware/validation-volume/a.txt",
		"stage3/area-stack/REPORT.md",
		"stage3/evidence/proof.txt",
		"verify/catalog/logs/00-whole-control.jsonl",
	}
	if !slices.Equal(recordFiles, wantRecords) {
		test.Errorf("record hits in %v, want %v", recordFiles, wantRecords)
	}
}

func TestNoReaderListsNothing(test *testing.T) {
	test.Parallel()
	listing := listed(test,
		merged(map[string]string{"README.md": "nothing\n"}, guardFolder("internal/childguard", "childguard")),
		merged(map[string]string{"README.md": "nothing\n"}, guardFolder("internal/child_guard", "child_guard")),
	)
	if len(listing.Hits) != 0 || len(listing.RecordHits) != 0 {
		test.Errorf("hits %v and record hits %v, want none", listing.Hits, listing.RecordHits)
	}
}
