package build_cache

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Stage 0's key holds the modules its build reaches and no other (#xywf356, plan 5.3): keyed on a copy of what the
// key reads, it is the tree's own key; with steward-go, which stage 0 doesn't reach, planted at another version in the
// root go.mod and go.sum, it stays; with golang.org/x/sys's checksum planted otherwise in a go.sum, or its requirement
// raised where go would select the raise, it moves. Mutant: keyInputs keying go.mod and go.sum whole again, red on the
// steward-go plant.
// Reads: */go.mod
// Reads: */go.sum
// Reads: go.work.sum
func TestStageZerosKeyMovesWithTheModulesItReachesAlone(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	inputs, inputsError := goRequest{
		verb:        "build",
		output:      "adamic",
		packagePath: "./go/command/adamic",
		arguments:   reproducible(nil),
	}.inputs()
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	if inputs.Modules == nil {
		test.Fatalf("stage 0's key holds go.mod and go.sum whole: %v", inputs.Files)
	}
	graph, filesError := module_graph.Files(treeFiles(root), inputs.Modules.Work, inputs.Modules.Module)
	if filesError != nil {
		test.Fatal(filesError)
	}
	// copied is a tree holding every file the key reads, its declared Files and its module graph's files, as the tree
	// carries them, with plant made to it.
	copied := func(plant func(planted string)) string {
		test.Helper()
		planted := test.TempDir()
		for _, name := range slices.Concat(inputs.Files, graph) {
			start := filepath.Join(root, filepath.FromSlash(name))
			walkError := filepath.WalkDir(start, func(path string, entry fs.DirEntry, pathError error) error {
				switch {
				case pathError != nil && path == start && errors.Is(pathError, fs.ErrNotExist):
					return nil
				case pathError != nil:
					return pathError
				case entry.Name() == ".git":
					if entry.IsDir() {
						return filepath.SkipDir
					}
					return nil
				case !Tracked(root, path, entry.IsDir()):
					if entry.IsDir() {
						return filepath.SkipDir
					}
					return nil
				case entry.IsDir():
					return os.MkdirAll(filepath.Join(planted, mustRelative(root, path)), 0o755)
				}
				target := filepath.Join(planted, mustRelative(root, path))
				if createDirectoryError := os.MkdirAll(filepath.Dir(target), 0o755); createDirectoryError != nil {
					return createDirectoryError
				}
				if entry.Type()&fs.ModeSymlink != 0 {
					link, readLinkError := os.Readlink(path)
					if readLinkError != nil {
						return readLinkError
					}
					return os.Symlink(link, target)
				}
				info, infoError := entry.Info()
				if infoError != nil {
					return infoError
				}
				content, readError := os.ReadFile(path)
				if readError != nil {
					return readError
				}
				return os.WriteFile(target, content, info.Mode().Perm())
			})
			if walkError != nil {
				test.Fatal(walkError)
			}
		}
		if plant != nil {
			plant(planted)
		}
		return planted
	}
	replaced := func(planted, name, before, after string) {
		test.Helper()
		path := filepath.Join(planted, filepath.FromSlash(name))
		content, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		if count := strings.Count(string(content), before); count != 1 {
			test.Fatalf("%s holds %q %d times, not once", name, before, count)
		}
		if writeError := os.WriteFile(
			path,
			[]byte(strings.Replace(string(content), before, after, 1)),
			0o644,
		); writeError != nil {
			test.Fatal(writeError)
		}
	}
	// moved names the module entries whose values differ between the tree and planted, for a failure to say.
	moved := func(planted string, modules ModuleInputs) string {
		test.Helper()
		before, beforeError := moduleEntries(root, *inputs.Modules)
		after, afterError := moduleEntries(planted, modules)
		if beforeError != nil || afterError != nil {
			return fmt.Sprintf("the entries: %v, %v", beforeError, afterError)
		}
		differ := []string{}
		for index, entry := range append([]module_graph.Entry{before.Graph}, before.Modules...) {
			other := after.Graph
			if index > 0 && index <= len(after.Modules) {
				other = after.Modules[index-1]
			}
			if entry != other {
				differ = append(differ, entry.Name)
			}
		}
		return fmt.Sprintf("%d module entries, %q of them moved", len(before.Modules)+1, differ)
	}
	onTree := key(test, root, inputs)
	if again := key(test, copied(nil), inputs); again != onTree {
		test.Fatalf("stage 0 keys %s on a copy of what its key reads, %s on the tree", again, onTree)
	}
	steward := "github.com/system-inc/steward-go "
	unreached := key(test, copied(func(planted string) {
		replaced(planted, "go.mod", steward+"v0.15.0", steward+"v0.16.0")
		replaced(planted, "go.sum", steward+"v0.15.0 h1:", steward+"v0.16.0 h1:planted")
		replaced(planted, "go.sum", steward+"v0.15.0/go.mod h1:", steward+"v0.16.0/go.mod h1:planted")
	}), inputs)
	if unreached != onTree {
		test.Errorf(
			"steward-go planted at v0.16.0, which stage 0 doesn't reach, moved its key from %s to %s",
			onTree,
			unreached,
		)
	}
	system := "golang.org/x/sys "
	checksumTree := copied(func(planted string) {
		replaced(planted, "libraries/cohere/go.sum", system+"v0.50.0 h1:", system+"v0.50.0 h1:planted")
	})
	if checksum := key(test, checksumTree, inputs); checksum == onTree {
		test.Errorf(
			"golang.org/x/sys's checksum planted otherwise left stage 0's key at %s: %s",
			onTree,
			moved(checksumTree, *inputs.Modules),
		)
	}
	raised := inputs
	raisedModules := *inputs.Modules
	raisedModules.Closure = slices.Clone(inputs.Modules.Closure)
	for index, each := range raisedModules.Closure {
		if each.Path == "golang.org/x/sys" {
			raisedModules.Closure[index].Version = "v0.51.0"
		}
	}
	raised.Modules = &raisedModules
	requirementTree := copied(func(planted string) {
		for _, name := range []string{
			"libraries/cohere/go.mod",
			"libraries/cohere/libraries/typescript_go/tsc/go.mod",
		} {
			replaced(planted, name, system+"v0.50.0", system+"v0.51.0")
		}
	})
	if requirement := key(test, requirementTree, raised); requirement == onTree {
		test.Errorf(
			"golang.org/x/sys's requirement raised left stage 0's key at %s: %s",
			onTree,
			moved(requirementTree, raisedModules),
		)
	}
}

// A go request's modules fall back to go.mod and go.sum whole wherever the tree's files can't stand for what go builds
// with (#xywf356, plan 5.7): -modfile, as an argument or in `GOFLAGS`; -mod=mod; -mod=vendor, spelled with = or apart;
// a vendor/modules.txt; a `GOWORK` naming a go.work of the tree other than its root's; and each refusal of
// module_graph.Value, here a module selected at a version no go.mod requires. Mutants: each fallback dropped.
func TestAGoRequestsModulesFallBackWholeWhereTheTreeCantStandForThem(test *testing.T) {
	test.Parallel()
	tree := map[string]string{
		"go.mod":                      "module example.com/main\n\ngo 1.27\n\nrequire example.com/dependency v1.0.0\n",
		"go.sum":                      "example.com/dependency v1.0.0 h1:dependency=\n",
		"go.work":                     "go 1.27\n\nuse .\n",
		"inner/go.work":               "go 1.27\n\nuse ..\n",
		"vendored/go.mod":             "module example.com/vendored\n\ngo 1.27\n",
		"vendored/vendor/modules.txt": "",
	}
	root := test.TempDir()
	for name, content := range tree {
		write(test, root, name, content)
	}
	closure := []module_graph.Module{
		{Path: "example.com/main", Main: true},
		{Path: "example.com/dependency", Version: "v1.0.0"},
	}
	workspace := map[string]string{"GOWORK": filepath.Join(root, "go.work")}
	if modules, whole := goModuleKeying(root, "", nil, workspace, closure); modules == nil || !modules.Work {
		test.Fatalf("the plain workspace keys its modules whole: %s", whole)
	}
	if modules, whole := goModuleKeying(
		root,
		"",
		nil,
		map[string]string{"GOWORK": "off"},
		closure,
	); modules == nil || modules.Work || modules.Module != "." {
		test.Fatalf("the plain module keys its modules whole: %s, %+v", whole, modules)
	}
	for _, testCase := range []struct {
		name      string
		module    string
		arguments []string
		values    map[string]string
		closure   []module_graph.Module
		want      string
	}{
		{name: "-modfile as an argument", arguments: []string{"-modfile=other.mod"}, want: "-modfile"},
		{
			name:   "-modfile in GOFLAGS",
			values: map[string]string{"GOFLAGS": "-trimpath -modfile=other.mod"},
			want:   "-modfile",
		},
		{name: "-mod=mod", values: map[string]string{"GOFLAGS": "-mod=mod"}, want: "-mod=mod"},
		{name: "-mod=vendor", arguments: []string{"-mod=vendor"}, want: "-mod=vendor"},
		{name: "-mod vendor, apart", arguments: []string{"-mod", "vendor"}, want: "-mod=vendor"},
		{
			name:    "a vendor/modules.txt",
			module:  "vendored",
			values:  map[string]string{"GOWORK": "off"},
			closure: []module_graph.Module{{Path: "example.com/vendored", Main: true}},
			want:    "vendor/modules.txt",
		},
		{
			name:   "a GOWORK naming another go.work of the tree",
			values: map[string]string{"GOWORK": filepath.Join(root, "inner", "go.work")},
			want:   "isn't the tree's root go.work",
		},
		{
			name: "a module no go.mod requires",
			closure: append(
				slices.Clone(closure),
				module_graph.Module{Path: "example.com/stray", Version: "v1.0.0"},
			),
			want: "example.com/stray is selected at v1.0.0, and no go.mod of the module graph requires it",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			values := testCase.values
			if values == nil {
				values = workspace
			}
			built := testCase.closure
			if built == nil {
				built = closure
			}
			modules, whole := goModuleKeying(root, testCase.module, testCase.arguments, values, built)
			if modules != nil || !strings.Contains(whole, testCase.want) {
				test.Fatalf("modules %+v, keyed whole for %q, want whole for %q", modules, whole, testCase.want)
			}
		})
	}
}

// A request that falls back keys go.mod and go.sum whole, as every request did, and no module: GoInputs of a build
// whose arguments name -modfile holds go.mod and go.sum as Files and Modules nil, and one without it the reverse.
// Mutant: the fallback's files left out.
// Not parallel: points repositoryRoot at a module of its own (inRepository) and sets `GOWORK` and `GOFLAGS`.
func TestARequestThatFallsBackKeysGoModAndGoSumWhole(test *testing.T) {
	goModule(test, map[string]string{
		"go.mod":      "module github.com/system-inc/adamic\n\ngo 1.21\n",
		"go.sum":      "",
		"other.mod":   "module github.com/system-inc/adamic\n\ngo 1.21\n",
		"app/main.go": "package main\n\nfunc main() {}\n",
	})
	plain, plainError := GoInputs("app", "./app", nil, nil)
	if plainError != nil {
		test.Fatal(plainError)
	}
	if plain.Modules == nil || slices.Contains(plain.Files, "go.mod") {
		test.Fatalf("a plain build keys %v whole, modules %+v", plain.Files, plain.Modules)
	}
	modfile, modfileError := GoInputs("app", "./app", []string{"-modfile=other.mod"}, nil)
	if modfileError != nil {
		test.Fatal(modfileError)
	}
	if modfile.Modules != nil ||
		!slices.Contains(modfile.Files, "go.mod") ||
		!slices.Contains(modfile.Files, "go.sum") {
		test.Fatalf(
			"a -modfile build keys %v, modules %+v, not go.mod and go.sum whole",
			modfile.Files,
			modfile.Modules,
		)
	}
}

// A product's own listing that falls back says so in the build log, once, by the product's name and with the reason,
// as a go request's does, and one that keys its modules by their entries says nothing: ListedModules under -mod=mod is
// nil and noted, and under the module's own settings isn't. Mutant: ListedModules' note dropped.
// Not parallel: points repositoryRoot at a module of its own (inRepository) and sets `GOWORK`, `GOFLAGS` and
// `ADAMIC_BUILD_LOG`.
func TestAListingThatFallsBackSaysSoInTheBuildLog(test *testing.T) {
	root := goModule(test, map[string]string{
		"go.mod":      "module github.com/system-inc/adamic\n\ngo 1.21\n",
		"go.sum":      "",
		"app/main.go": "package main\n\nfunc main() {}\n",
	})
	log := filepath.Join(test.TempDir(), "build.log")
	test.Setenv("ADAMIC_BUILD_LOG", log)
	const fallback = "-mod=mod lets go change the requirements it builds with"
	// keyedWhole says a reason once a process, so this test's name leaves it as it found it.
	test.Cleanup(func() { keyedWhole.Delete("listed fallback probe\x00" + fallback) })
	closure := []module_graph.Module{{Path: "github.com/system-inc/adamic", Main: true}}
	for range 2 {
		modules, listedModulesError := ListedModules("listed fallback probe", root, closure, "GOFLAGS=-mod=mod")
		if listedModulesError != nil || modules != nil {
			test.Fatalf(
				"a -mod=mod listing keys modules %+v, %v, not go.mod and go.sum whole",
				modules,
				listedModulesError,
			)
		}
	}
	modules, listedModulesError := ListedModules("listed entries probe", root, closure)
	if listedModulesError != nil || modules == nil {
		test.Fatalf("a plain listing keys modules %+v, %v, not by their entries", modules, listedModulesError)
	}
	content, readError := os.ReadFile(log)
	if readError != nil && !errors.Is(readError, fs.ErrNotExist) {
		test.Fatal(readError)
	}
	want := "build listed_fallback_probe keys go.mod and go.sum whole: " + fallback + "\n"
	if string(content) != want {
		test.Fatalf("the build log reads %q, want %q", content, want)
	}
}

// A recipe keys the modules its binary's packages reach by their entries, never their go.mod and go.sum (#xywf356,
// plan 5.4): a module's binary linking a package of a module it replaces with a directory has no content entry for
// either go.mod or go.sum, and one module entry for the replaced module beside its graph's, each valued on the tree.
// Mutant: the module go.mod files added back as content.
// Not parallel: go list runs in the module, and test.Setenv takes the trace and read modes away.
func TestARecipeKeysItsModulesByTheirEntries(test *testing.T) {
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	for name, content := range map[string]string{
		"go.mod": "module example.com/recipe\n\ngo 1.22\n\nrequire example.com/lib v0.0.0\n\n" +
			"replace example.com/lib => ./lib\n",
		"go.sum":        "",
		"lib/go.mod":    "module example.com/lib\n\ngo 1.22\n",
		"lib/lib.go":    "package lib\n\nfunc L() int { return 1 }\n",
		"cmd/b/main.go": "package main\n\nimport \"example.com/lib\"\n\nfunc main() { _ = lib.L() }\n",
	} {
		write(test, root, name, content)
	}
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "module")
	forgetTracked()
	test.Setenv("GOWORK", "off")
	test.Setenv("ADAMIC_BUILD_TRACE", "")
	test.Setenv("ADAMIC_BUILD_CACHE", "")
	binary := recipeOf(root, journalEntry{Package: "example.com/recipe/cmd/b"})
	if binary.reason != "" {
		test.Fatal(binary.reason)
	}
	var modules []readEntry
	for _, entry := range binary.entries {
		switch {
		case entry.Kind == moduleEntryKind || entry.Kind == moduleGraphEntryKind:
			modules = append(modules, entry)
			value, treeEntryValueError := treeEntryValue(root, "", entry)
			if treeEntryValueError != nil || value == "" || strings.HasPrefix(value, "unreadable") {
				test.Errorf("%s %s values %q, %v on the tree", entry.Kind, entry.Path, value, treeEntryValueError)
			}
		case filepath.Base(entry.Path) == "go.mod" || filepath.Base(entry.Path) == "go.sum":
			test.Errorf("the recipe keys %s %s, not the modules' entries", entry.Kind, entry.Path)
		}
	}
	want := []readEntry{
		{Kind: moduleEntryKind, Path: "module . example.com/lib"},
		{Kind: moduleGraphEntryKind, Path: "module ."},
	}
	slices.SortFunc(modules, func(left, right readEntry) int { return strings.Compare(left.Kind, right.Kind) })
	if !slices.Equal(modules, want) {
		test.Fatalf("the recipe's module entries are %+v, want %+v", modules, want)
	}
}

// A lean go request's own window is narrowed to its modules (#xywf356, plan 5.5): its reads of the module graph's
// go.mod and go.sum stand as the module entries, and a source read in go's module cache is kept only when it is a
// closure module's at its keyed version, an upper-case letter spelled as the cache spells it, and so is a zip or a
// ziphash in cache/download, a module's content too; one outside the closure, or at another version, is refused, and
// so is any other read under cache/ but a go.mod, an info file or a version list, which graph loading reads. A window
// that isn't a lean build's own keeps every read as content, and a go.mod that isn't the graph's (testdata's) stays
// content in a narrowed one. A caller's lean build that declares its modules holds their entries and keeps its reads.
// Mutants: the narrowing dropped; the closure check dropped; the narrowing applied to every window; a testdata go.mod
// narrowed; a caller's lean build narrowed; every read under cache/ passed again.
func TestALeanGoWindowIsNarrowedToItsModules(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	cache := test.TempDir()
	for name, content := range map[string]string{
		"go.mod": "module example.com/main\n\ngo 1.22\n\n" +
			"require (\n\texample.com/dep v1.0.0\n\texample.com/Upper v1.0.0\n)\n",
		"go.sum":              "example.com/dep v1.0.0 h1:dep=\nexample.com/Upper v1.0.0 h1:upper=\n",
		"main.go":             "package main\n",
		"testdata/mod/go.mod": "module example.com/testdata\n\ngo 1.22\n",
	} {
		write(test, root, name, content)
	}
	entry := journalEntry{Name: "app", NameKey: strings.Repeat("a", 64), Modules: &ModuleInputs{
		Module: ".",
		Closure: []module_graph.Module{
			{Path: "example.com/main", Main: true},
			{Path: "example.com/dep", Version: "v1.0.0"},
			{Path: "example.com/Upper", Version: "v1.0.0"},
		},
	}}
	measure := func(entry journalEntry, windowed bool, read ...string) (readSet, string) {
		test.Helper()
		state := newTraceState(&traceFacts{
			root:        root,
			roots:       []string{root},
			goModules:   cache,
			ran:         map[string]bool{},
			opened:      map[string]bool{},
			executables: map[string]bool{},
			searched:    map[string]bool{},
		})
		reads, last := map[string]int{}, map[string]int{}
		for _, name := range read {
			reads[name] = readContent
		}
		return state.measured(entry, reads, last, map[string]string{}, map[string]int{}, windowed)
	}
	inTree := func(name string) string { return filepath.Join(root, name) }
	cached := func(name string) string { return filepath.Join(cache, name) }
	has := func(set readSet, kind, path string) bool {
		return slices.Contains(set.Entries, readEntry{Kind: kind, Path: path})
	}
	window := []string{
		inTree("go.mod"),
		inTree("go.sum"),
		inTree("main.go"),
		inTree("testdata/mod/go.mod"),
		cached("example.com/dep@v1.0.0/dep.go"),
		cached("example.com/!upper@v1.0.0/upper.go"),
		cached("cache/download/example.com/other/@v/v1.2.0.mod"),
		cached("cache/download/example.com/other/@v/v1.2.0.info"),
		cached("cache/download/example.com/other/@v/list"),
		cached("cache/download/example.com/dep/@v/v1.0.0.zip"),
		cached("cache/download/example.com/!upper/@v/v1.0.0.ziphash"),
	}
	narrowed, why := measure(entry, true, window...)
	if why != "" {
		test.Fatalf("the lean window is refused: %s", why)
	}
	for _, want := range []readEntry{
		{Kind: moduleGraphEntryKind, Path: "module ."},
		{Kind: moduleEntryKind, Path: "module . example.com/dep"},
		{Kind: moduleEntryKind, Path: "module . example.com/Upper"},
		{Kind: "content", Path: "main.go"},
		{Kind: "content", Path: "testdata/mod/go.mod"},
	} {
		if !has(narrowed, want.Kind, want.Path) {
			test.Errorf("the lean window lacks %s %s: %+v", want.Kind, want.Path, narrowed.Entries)
		}
	}
	if has(narrowed, "content", "go.mod") || has(narrowed, "content", "go.sum") {
		test.Errorf("the lean window keeps the graph's go.mod or go.sum as content: %+v", narrowed.Entries)
	}
	for _, outside := range []string{
		cached("example.com/other@v1.2.0/other.go"),
		cached("example.com/dep@v1.1.0/dep.go"),
		cached("cache/download/example.com/other/@v/v1.2.0.zip"),
		cached("cache/download/example.com/dep/@v/v1.1.0.zip"),
		cached("cache/download/example.com/dep/@v/v1.1.0.ziphash"),
		cached("cache/download/example.com/dep/@v/v1.0.0.partial"),
		cached("cache/lock"),
	} {
		if _, why := measure(entry, true, append(slices.Clone(window), outside)...); !strings.Contains(
			why,
			"a module outside its build's closure: "+outside,
		) {
			test.Errorf("a source read of %s, outside the closure, isn't refused: %q", outside, why)
		}
	}
	whole, why := measure(entry, false, inTree("go.mod"), inTree("go.sum"), inTree("main.go"))
	if why != "" {
		test.Fatalf("the window that isn't lean is refused: %s", why)
	}
	if !has(whole, "content", "go.mod") ||
		!has(whole, "content", "go.sum") ||
		has(whole, moduleGraphEntryKind, "module .") {
		test.Errorf("the window that isn't lean is narrowed: %+v", whole.Entries)
	}
	// A caller's own lean build declaring its modules holds their entries beside what it read, and is narrowed to
	// nothing: only a go request's plan runs go alone, so another process's read of go.mod stays its content.
	caller := journalEntry{
		Name:       "lowered",
		NameKey:    strings.Repeat("b", 64),
		LeanCaller: "example.com/caller",
		Modules:    &ModuleInputs{Module: ".", Declared: []string{"example.com/dep"}},
	}
	declared, why := measure(caller, true, inTree("go.mod"), inTree("main.go"))
	if why != "" {
		test.Fatalf("the caller's lean window is refused: %s", why)
	}
	if !has(declared, "content", "go.mod") || !has(declared, moduleEntryKind, "module . example.com/dep") {
		test.Errorf(
			"the caller's lean window doesn't hold its read go.mod and its declared module: %+v",
			declared.Entries,
		)
	}
}

// Every module the workspace's packages and their tests reach is selected at the highest version the tree's go.mod
// files require, replaced as the tree states, with the workspace's members its main modules (#xywf356, plan 3.1): a
// key valued on a later tree can't ask go what it selects, so a tree whose go.mod files stop pinning a selection (a
// module raised by a go.mod outside the tree) is held here, by go itself, over everything the workspace builds. Its
// unit keys the go.mod and sum files whole, so it runs again at every edit of one.
// Reads: */go.mod
// Reads: */go.sum
// Reads: go.work.sum
// Reads paths: go/internal/host_configuration/configurations.json
// Reads paths: go/tests/oracle/testdata/backend_divergences.json
func TestEveryModuleTheWorkspaceSelectsIsOneItsGoModsRequire(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	// all holds every main module's package and test and what they import; -test would add the tests of every
	// dependency outside the tree too, which no build of the tree compiles (github.com/zeebo/xxh3's
	// github.com/zeebo/assert, which no go.mod of the tree requires).
	output, outputError := toolchain.CommandIn(root, "go", "list", "-deps", "-json", "all").Output()
	if outputError != nil {
		test.Fatalf("go list -deps all: %v", outputError)
	}
	var closure []module_graph.Module
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var listed struct{ Module *module_graph.Module }
		if decodeError := decoder.Decode(&listed); decodeError == io.EOF {
			break
		} else if decodeError != nil {
			test.Fatal(decodeError)
		}
		if listed.Module == nil {
			continue
		}
		if !slices.ContainsFunc(
			closure,
			func(each module_graph.Module) bool { return each.Path == listed.Module.Path },
		) {
			closure = append(closure, *listed.Module)
		}
	}
	entries, valueError := module_graph.Value(treeFiles(root), true, "", closure)
	if valueError != nil {
		test.Fatalf("the workspace's %d modules: %v", len(closure), valueError)
	}
	test.Logf("%d modules, %d of them keyed by their entries", len(closure), len(entries.Modules))
}
