package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// copyPathsFixtureMain is the fixture's steward, importing a package of its own module, one served from a directory
// replace and one of a workspace module, and the standard library, which is never listed.
const copyPathsFixtureMain = "package main\n\nimport (\n\t\"fmt\"\n\n" +
	"\t_ \"example.invalid/kept/piece\"\n" +
	"\t_ \"example.invalid/standin/internal/shared\"\n" +
	"\t_ \"example.invalid/worker/job\"\n" +
	")\n\nfunc main() { fmt.Println() }\n"

// copyPathsFixture are the files of a tree shaped as adamic's is for copy-paths, each module a stand-in's so nothing
// is fetched: a workspace of the root and modules/worker, whose go.sum is copied beside its go.mod; a root go.mod that
// requires one module served from a directory, vendored/kept, and names another directory replace nothing requires,
// vendored/unused, whose go.mod is copied all the same; and a go/command/steward whose files import a package on one
// platform or setting each: linux alone, darwin alone, linux on arm64 alone, and cgo on alone.
// internal/shared/inner is inside internal/shared, copied whole, and internal/unused is imported by nothing. The tree
// has no go.work.sum, so none is listed.
var copyPathsFixture = map[string]string{
	"go.mod": "module example.invalid/standin\n\ngo 1.22\n\nrequire example.invalid/kept v0.0.0\n\n" +
		"replace (\n\texample.invalid/kept => ./vendored/kept\n\texample.invalid/unused => ./vendored/unused\n)\n",
	"go.sum":                          "",
	"go.work":                         "go 1.22\n\nuse (\n\t.\n\t./modules/worker\n)\n",
	"go/command/steward/main.go":      copyPathsFixtureMain,
	"go/command/steward/linux.go":     copyPathsFixtureImport("linux", "onlylinux"),
	"go/command/steward/darwin.go":    copyPathsFixtureImport("darwin", "onlydarwin"),
	"go/command/steward/linuxarm.go":  copyPathsFixtureImport("linux && arm64", "linuxarm"),
	"go/command/steward/withcgo.go":   copyPathsFixtureImport("cgo", "withcgo"),
	"internal/shared/shared.go":       "package shared\n\nimport _ \"example.invalid/standin/internal/shared/inner\"\n",
	"internal/shared/inner/inner.go":  "package inner\n",
	"internal/onlylinux/onlylinux.go": "package onlylinux\n",
	"internal/onlydarwin/darwin.go":   "package onlydarwin\n",
	"internal/linuxarm/linuxarm.go":   "package linuxarm\n",
	"internal/withcgo/withcgo.go":     "package withcgo\n",
	"internal/unused/unused.go":       "package unused\n",
	"vendored/kept/go.mod":            "module example.invalid/kept\n\ngo 1.22\n",
	"vendored/kept/piece/piece.go":    "package piece\n",
	"vendored/unused/go.mod":          "module example.invalid/unused\n\ngo 1.22\n",
	"modules/worker/go.mod":           "module example.invalid/worker\n\ngo 1.22\n",
	"modules/worker/go.sum":           "",
	"modules/worker/job/job.go":       "package job\n",
}

// copyPathsFixtureImport is a file of the fixture's steward built under constraint alone, importing the fixture's
// internal package named.
func copyPathsFixtureImport(constraint string, named string) string {
	return "//go:build " + constraint + "\n\npackage main\n\nimport _ \"example.invalid/standin/internal/" + named +
		"\"\n"
}

// treeOf is a new temporary directory of the test's holding files (writeTree).
func treeOf(test *testing.T, files map[string]string) string {
	test.Helper()
	root := test.TempDir()
	writeTree(test, root, files)
	return root
}

// copyPathsFixtureWant is what copy-paths lists for copyPathsFixture.
var copyPathsFixtureWant = []string{
	"go.mod",
	"go.sum",
	"go.work",
	"go/command/steward",
	"internal/linuxarm",
	"internal/onlydarwin",
	"internal/onlylinux",
	"internal/shared",
	"internal/withcgo",
	"modules/worker/go.mod",
	"modules/worker/go.sum",
	"modules/worker/job",
	"vendored/kept/go.mod",
	"vendored/kept/piece",
	"vendored/unused/go.mod",
}

// copy-paths lists the root's module files the tree holds, every workspace module's and every directory replace's
// go.mod with the go.sum beside it, and the directory of each package steward imports on any platform its units run on
// with cgo off and on, a package inside a listed one left out; then it says what the tree's facts file leaves out and
// holds beyond. go is the real one's answers over the fixture, recorded (J-tyyp95q), or the real go with
// `ADAMIC_STEWARD_REAL_TOOLS=1`. Mutants: one platform listed alone (internal/onlydarwin or internal/linuxarm is
// missing); cgo off alone (internal/withcgo is missing); the replaces unread (vendored/kept/go.mod and
// vendored/unused/go.mod are missing); the workspace's uses unread (modules/worker/go.mod is missing).
func TestCopyPathsCommandListsEveryPlatformsPackagesAndEveryModulesFiles(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		files := map[string]string{
			integrateFactsPath: "// The fixture's facts.\n{\n    \"version\": 1,\n    \"copyPaths\": [\n" +
				"        \"go\",\n        \"go.mod\",\n        \"go.sum\",\n        \"go.work\",\n" +
				"        \"internal\",\n        \"modules/worker/go.mod\",\n        \"modules/worker/job\",\n" +
				"        \"vendored\",\n        \"retired\",\n    ],\n}\n",
		}
		for name, content := range copyPathsFixture {
			files[name] = content
		}
		root := treeOf(test, files)
		var standardOutput bytes.Buffer
		var standardError bytes.Buffer
		exitCode, isProjectCommand := runProjectCommand([]string{copyPathsCommand}, steward.Environment{
			StandardOutput:   &standardOutput,
			StandardError:    &standardError,
			Variables:        gate_fixture.GoVariables("GOWORK="),
			WorkingDirectory: root,
			Tools:            *tools,
		}, realProjectCommandTools)
		if !isProjectCommand || exitCode != 0 {
			test.Fatalf("copy-paths: project command %t, exit %d, want true and 0\n%s", isProjectCommand, exitCode,
				standardError.String())
		}
		want := "[\n    \"" + strings.Join(copyPathsFixtureWant, "\",\n    \"") + "\"\n]\n"
		if standardOutput.String() != want {
			test.Errorf("copy-paths printed\n%s\nwant\n%s", standardOutput.String(), want)
		}
		wantSaid := "steward copy-paths: " + integrateFactsPath + " leaves out modules/worker/go.sum, which " +
			"steward's build reads: add it in a change of its own, ahead of the change that needs it\n" +
			"steward copy-paths: " + integrateFactsPath + " holds retired, which nothing generates now: trim it " +
			"once no open change needs it\n"
		if standardError.String() != wantSaid {
			test.Errorf("copy-paths said\n%s\nwant\n%s", standardError.String(), wantSaid)
		}
	})
}

// copy-paths takes no argument, and refuses one with nothing printed, as every listing command does; and a tree whose
// facts file doesn't read is refused before go runs, with nothing printed.
func TestCopyPathsCommandRefusesAnArgumentAndAFactsFileThatDoesntRead(test *testing.T) {
	test.Parallel()
	ran := runCommand(test.TempDir(), map[string]string{}, realProjectCommandTools, copyPathsCommand, "--tree", ".")
	if !ran.isProjectCommand || ran.exitCode != 2 || ran.standardOutput != "" {
		test.Errorf("copy-paths with an argument: project command %t, exit %d, printed %q, want true, 2 and nothing",
			ran.isProjectCommand, ran.exitCode, ran.standardOutput)
	}
	root := treeOf(test, map[string]string{integrateFactsPath: "{\"version\": 2}\n", "go.mod": "module x\n"})
	ran = runCommand(root, map[string]string{}, realProjectCommandTools, copyPathsCommand)
	if ran.exitCode != 2 || ran.standardOutput != "" || !strings.Contains(ran.standardError, "version") {
		test.Errorf("copy-paths over a facts file of version 2 exited %d, printed %q and said %q, want 2, nothing "+
			"and its version", ran.exitCode, ran.standardOutput, ran.standardError)
	}
}

// A module go reads from outside the tree, or with no go.mod, can't be copied, and a list naming the tree's top would
// copy it whole: each is refused in words rather than listed. A tree with no go.work reads its root module's replaces
// alone. Mutant: a replace outside the tree taken as copyable (the first row lists ../outside).
func TestCopyPathsRefuseAModuleNoRunnerCanCopy(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name  string
		files map[string]string
		says  string
	}{
		{"a replace outside the tree", map[string]string{
			"go.mod": "module example.invalid/top\n\nreplace example.invalid/outside => ../outside\n",
		}, "outside the tree"},
		{"a workspace module without its go.mod", map[string]string{
			"go.mod":  "module example.invalid/top\n",
			"go.work": "go 1.22\n\nuse (\n\t.\n\t./modules/missing\n)\n",
		}, "modules/missing"},
		{"a replace without its go.mod", map[string]string{
			"go.mod":          "module example.invalid/top\n\nreplace example.invalid/empty => ./empty\n",
			"empty/notes.txt": "no module here\n",
		}, "holds no go.mod"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			root := treeOf(test, row.files)
			_, pathsError := generatedCopyPaths(root, steward.ToolRunner{}, nil)
			if pathsError == nil || !strings.Contains(pathsError.Error(), row.says) {
				test.Errorf("the list's error is %v, want one saying %q", pathsError, row.says)
			}
		})
	}
	modules, modulesError := copyPathModules(treeOf(test, map[string]string{
		"go.mod": "module example.invalid/top\n\nreplace (\n\texample.invalid/kept => ./kept\n" +
			"\texample.invalid/served v1.0.0 => example.invalid/fork v1.0.1\n)\n",
	}))
	if modulesError != nil || !slices.Equal(modules, []string{"kept"}) {
		test.Errorf("a tree with no go.work reads modules %v (%v), want its one directory replace, kept", modules,
			modulesError)
	}
}

// A path inside a listed directory is copied with it and left out, the list is sorted with no repeat, and the list is
// held to the runner's grammar. Mutant: the collapse dropped (internal/format/css is listed beside internal/format).
func TestCopyPathsCollapseAndHoldTheRunnersGrammar(test *testing.T) {
	test.Parallel()
	collapsed := copyPathsCollapsed([]string{"internal/format/css", "go.mod", "internal/format", "go.mod",
		"internal/formatter"})
	if want := []string{"go.mod", "internal/format", "internal/formatter"}; !slices.Equal(collapsed, want) {
		test.Errorf("collapsed %v, want %v", collapsed, want)
	}
	for _, row := range []struct {
		name  string
		paths []string
		takes bool
	}{
		{"plain paths", []string{".gitmodules", "internal/format", "go.work.sum"}, true},
		{"the tree's top", []string{""}, false},
		{"a path twice", []string{"go.mod", "go.mod"}, false},
		{"a part with a space", []string{"internal/a b"}, false},
		{"a parent part", []string{"internal/../x"}, false},
		{"thirteen parts", []string{strings.Repeat("a/", 12) + "a"}, false},
		{"a path past 128 bytes", []string{strings.Repeat("a", 60) + "/" + strings.Repeat("b", 60) + "/abcdefgh"},
			false},
		{"no path", nil, false},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			if refusal := copyPathsRefusal(row.paths); (refusal == nil) != row.takes {
				test.Errorf("the refusal of %q is %v, want taken %t", row.paths, refusal, row.takes)
			}
		})
	}
}

// A facts list covers a generated list when every generated path is copied, itself or by a directory holding it; a
// path it holds that copies nothing generated is unneeded, and a path that only begins like a generated one copies
// nothing. Mutant: a directory holding a generated path not taken as covering it (the third row is uncovered).
func TestAFactsListCoversWhatItCopiesWhole(test *testing.T) {
	test.Parallel()
	generated := []string{"go/command/steward", "go.mod", "internal/format/css"}
	for _, row := range []struct {
		name       string
		factsPaths []string
		uncovered  []string
		unneeded   []string
	}{
		{"the generated list itself", generated, nil, nil},
		{"one path more, ahead of the change that needs it", append(slices.Clone(generated), "internal/next"), nil,
			[]string{"internal/next"}},
		{"a directory holding a generated one", []string{"go/command/steward", "go.mod", "internal/format"}, nil, nil},
		{"a generated path left out", []string{"go/command/steward", "go.mod"}, []string{"internal/format/css"}, nil},
		{"a directory inside a generated one", []string{"go/command/steward", "go.mod", "internal/format/css/parse"},
			[]string{"internal/format/css"}, []string{"internal/format/css/parse"}},
		{"a name that only begins like a generated one", []string{"go/command/steward", "go.mod", "internal/format/cs"},
			[]string{"internal/format/css"}, []string{"internal/format/cs"}},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			if uncovered := copyPathsUncovered(row.factsPaths, generated); !slices.Equal(uncovered, row.uncovered) {
				test.Errorf("left out %q, want %q", uncovered, row.uncovered)
			}
			if unneeded := copyPathsUnneeded(row.factsPaths, generated); !slices.Equal(unneeded, row.unneeded) {
				test.Errorf("unneeded %q, want %q", unneeded, row.unneeded)
			}
		})
	}
}

// The facts file reads as Loom reads it: comments and trailing commas taken, no key twice, its version the number 1,
// and copyPaths a list; a tree without the file is no file, never an error. Mutant: a key said twice read as its last
// (the duplicate row passes).
func TestTheFactsFilesCopyPathsReadAsLoomReadsThem(test *testing.T) {
	test.Parallel()
	read := func(contents string) ([]string, bool, error) {
		test.Helper()
		files := map[string]string{}
		if contents != "" {
			files[integrateFactsPath] = contents
		}
		return factsCopyPaths(treeOf(test, files))
	}
	paths, found, readError := read("// Facts.\n{\n    \"version\": 1,\n    // The list.\n    \"copyPaths\": [\n" +
		"        \"go.mod\",\n        \"go/command/steward\",\n    ],\n}\n")
	if readError != nil || !found || !slices.Equal(paths, []string{"go.mod", "go/command/steward"}) {
		test.Errorf("a file with comments and trailing commas reads %v, found %t (%v), want its two paths", paths,
			found, readError)
	}
	if paths, found, readError := read(""); readError != nil || found || paths != nil {
		test.Errorf("a tree with no facts file reads %v, found %t (%v), want nothing and no error", paths, found,
			readError)
	}
	if paths, found, readError := read("{\"version\": 1}\n"); readError != nil || !found || paths != nil {
		test.Errorf("a file naming no copyPaths reads %v, found %t (%v), want none and no error", paths, found,
			readError)
	}
	for _, refused := range []string{
		"{\"version\": 1, \"copyPaths\": [\"go.mod\"], \"copyPaths\": [\"go.sum\"]}\n",
		"{\"version\": 2, \"copyPaths\": [\"go.mod\"]}\n",
		"{\"copyPaths\": [\"go.mod\"]}\n",
		"{\"version\": 1, \"copyPaths\": \"go.mod\"}\n",
		"{\"version\": 1, \"copyPaths\": null}\n",
		"[\"go.mod\"]\n",
	} {
		if paths, _, readError := read(refused); readError == nil {
			test.Errorf("%q reads as %v, want it refused", refused, paths)
		}
	}
}

// The tree's own facts file copies every path steward's build reads, as copy-paths generates the list over the tree:
// Loom copies the list the base's file holds, so a change that makes steward import a package outside it can't build
// steward on its own integration. go's listing of the tree is replayed from its recording (J-tyyp95q), so the
// line starts no go; the module files are read from the tree itself, so a replace or a workspace module added since
// is caught here, while a package newly imported is caught once the listing is recorded again, and by the real go
// with `ADAMIC_STEWARD_REAL_TOOLS=1`. A path the file holds that nothing generates now is logged, to be trimmed on
// purpose. Mutant: a path taken out of the file (red, naming it).
func TestIntegrateFactsCopyEverythingStewardsBuildReads(test *testing.T) {
	test.Parallel()
	// Reads: .loom/workflows/Integrate.jsonc
	// Reads: go.mod
	// Reads: go.work
	// Reads: libraries/cohere
	root, absoluteError := filepath.Abs(filepath.Join("..", "..", ".."))
	if absoluteError != nil {
		test.Fatal(absoluteError)
	}
	factsPaths, found, factsError := factsCopyPaths(root)
	if factsError != nil {
		test.Fatal(factsError)
	}
	if !found || len(factsPaths) == 0 {
		test.Fatalf("%s names no copyPaths, and an integrate job's runner then copies the whole tree",
			integrateFactsPath)
	}
	if refusal := copyPathsRefusal(factsPaths); refusal != nil {
		test.Fatalf("%s's copyPaths is no list the runner takes: %v", integrateFactsPath, refusal)
	}
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		// go is asked through a link to the tree in the test's temporary directory, so it names every directory
		// below the link and the recording holds them as the test's, the same on any machine that replays it.
		top := filepath.Join(test.TempDir(), "tree")
		if linkError := os.Symlink(root, top); linkError != nil {
			test.Fatal(linkError)
		}
		generated, generatedError := generatedCopyPaths(top, *tools, gate_fixture.GoVariables("GOWORK="))
		if generatedError != nil {
			test.Fatal(generatedError)
		}
		if uncovered := copyPathsUncovered(factsPaths, generated); len(uncovered) > 0 {
			test.Fatalf("%s's copyPaths leaves out %q, which steward's build reads, so this change can't build "+
				"steward on its own integration, which copies the base's list. Add the paths to the file in a "+
				"change of its own, and land this one after it", integrateFactsPath, uncovered)
		}
		if unneeded := copyPathsUnneeded(factsPaths, generated); len(unneeded) > 0 {
			test.Logf("%s's copyPaths holds %q, which nothing generates now: trim it once no open change needs it",
				integrateFactsPath, unneeded)
		}
	})
}
