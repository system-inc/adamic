package build_cache

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Stage 0's key holds the modules its build reaches and no other (#xywf356, plan 5.3): keyed on a copy of what the
// key reads, it is the tree's own key; with steward-go, which stage 0 doesn't reach, planted at another version in the
// root go.mod and go.sum, it stays; with golang.org/x/sys's checksum planted otherwise in a go.sum, or its requirement
// raised where go would select the raise, it moves. Each planted version's go.mod is laid in a module cache over this
// machine's, so go can say what it selects offline. Mutant: keyInputs keying go.mod and go.sum whole again, red on the
// steward-go plant.
// Not parallel: points `GOMODCACHE` at the laid module cache.
// Reads: */go.mod
// Reads: */go.sum
// Reads: go.work.sum
func TestStageZerosKeyMovesWithTheModulesItReachesAlone(test *testing.T) {
	root := repositoryRootForTest(test)
	steward := "github.com/system-inc/steward-go "
	system := "golang.org/x/sys "
	// stewardVersion is the steward-go the root go.mod requires, so the plant follows the pin as it moves.
	rootGoMod, rootReadError := os.ReadFile(filepath.Join(root, "go.mod"))
	if rootReadError != nil {
		test.Fatal(rootReadError)
	}
	stewardRequirement := regexp.MustCompile(`(?m)^\s*github\.com/system-inc/steward-go (v\S+)$`)
	required := stewardRequirement.FindStringSubmatch(string(rootGoMod))
	if required == nil {
		test.Fatal("the root go.mod requires no steward-go on a line of its own")
	}
	stewardVersion := required[1]
	if stewardVersion == "v0.16.0" {
		test.Fatal("the root go.mod requires steward-go v0.16.0, the version this test plants, " +
			"so the plant moves nothing")
	}
	// Each planted version's go.mod is the one its version now has, so the tree's checksum of it holds for the plant.
	goModCacheOutput, goModCacheError := toolchain.Command("go", "env", "GOMODCACHE").Output()
	if goModCacheError != nil {
		test.Fatal(goModCacheError)
	}
	goModCache := strings.TrimSpace(string(goModCacheOutput))
	download := filepath.Join(goModCache, "cache", "download")
	stewardGoMod, stewardReadError := os.ReadFile(
		filepath.Join(download, "github.com", "system-inc", "steward-go", "@v", stewardVersion+".mod"),
	)
	systemGoMod, systemReadError := os.ReadFile(filepath.Join(download, "golang.org", "x", "sys", "@v", "v0.50.0.mod"))
	if stewardReadError != nil || systemReadError != nil {
		test.Fatalf("the module cache's go.mod files: %v, %v", stewardReadError, systemReadError)
	}
	laidModuleCache(test, goModCache, map[string]string{
		steward[:len(steward)-1] + "@v0.16.0": string(stewardGoMod),
		system[:len(system)-1] + "@v0.51.0":   string(systemGoMod),
	})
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
		// Reads: go.sum
		// Reads: go.work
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
				// Not WriteProgram: a copy of the tree for go to read, whose scripts nothing runs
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
	unreached := key(test, copied(func(planted string) {
		replaced(planted, "go.mod", steward+stewardVersion, steward+"v0.16.0")
		replaced(planted, "go.sum", steward+stewardVersion+" h1:", steward+"v0.16.0 h1:planted")
		replaced(planted, "go.sum", steward+stewardVersion+"/go.mod h1:", steward+"v0.16.0/go.mod h1:")
	}), inputs)
	if unreached != onTree {
		test.Errorf(
			"steward-go planted at v0.16.0, which stage 0 doesn't reach, moved its key from %s to %s",
			onTree,
			unreached,
		)
	}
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
		// go checks the raised go.mod against a checksum the workspace holds: its go.mod is v0.50.0's, so is the sum.
		sums, readError := os.ReadFile(filepath.Join(planted, "libraries", "cohere", "go.sum"))
		if readError != nil {
			test.Fatal(readError)
		}
		_, after, found := strings.Cut(string(sums), system+"v0.50.0/go.mod ")
		checksum, _, _ := strings.Cut(after, "\n")
		if !found || checksum == "" {
			test.Fatalf("libraries/cohere/go.sum holds no checksum of x/sys v0.50.0's go.mod")
		}
		workSums, readError := os.ReadFile(filepath.Join(planted, "go.work.sum"))
		if readError != nil && !errors.Is(readError, fs.ErrNotExist) {
			test.Fatal(readError)
		}
		write(test, planted, "go.work.sum", string(workSums)+system+"v0.51.0/go.mod "+checksum+"\n")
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
// a vendor/modules.txt; a `GOWORK` naming a go.work of the tree other than its root's, or one outside the tree that
// doesn't say what the root's says (not there, or differing by a replace line or a go line alone), while a copy
// outside the tree that says the same is the tree's workspace; and each refusal of module_graph.Value, here a module
// selected at a version no go.mod requires, and a go.mod that replaces a module with an absolute directory, which the
// graph never reads inside the tree. Mutants: each fallback dropped; an absolute replacement joined to its place; every
// go.work outside the tree taken as the tree's, red on the replacing one; the use lines alone compared, red on the
// replacing one; every go.work outside the tree falling back, red on the copy.
// Not parallel: points `GOMODCACHE` at a module cache holding the dependency's go.mod, so go says what it selects.
func TestAGoRequestsModulesFallBackWholeWhereTheTreeCantStandForThem(test *testing.T) {
	sums := laidModuleCache(test, "", map[string]string{
		"example.com/dependency@v1.0.0": "module example.com/dependency\n\ngo 1.27\n",
	})
	tree := map[string]string{
		"go.mod":                      "module example.com/main\n\ngo 1.27\n\nrequire example.com/dependency v1.0.0\n",
		"go.sum":                      "example.com/dependency v1.0.0 h1:dependency=\n" + sums,
		"go.work":                     "go 1.27\n\nuse .\n",
		"inner/go.work":               "go 1.27\n\nuse ..\n",
		"vendored/go.mod":             "module example.com/vendored\n\ngo 1.27\n",
		"vendored/vendor/modules.txt": "",
		"absolute/go.mod": "module example.com/absolute\n\ngo 1.27\n\nrequire example.com/dependency v1.0.0\n\n" +
			"replace example.com/dependency => /srv/dependency\n",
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
	// A go.work outside the tree saying what the root's does, its member by its absolute path as a runner's copy names
	// it, is the tree's workspace; one that differs by a replace line alone, or by its go line alone, isn't.
	copied, replacing := filepath.Join(test.TempDir(), "go.work"), filepath.Join(test.TempDir(), "go.work")
	older := filepath.Join(test.TempDir(), "go.work")
	write(test, filepath.Dir(copied), "go.work", "go 1.27\n\nuse "+root+"\n")
	write(test, filepath.Dir(older), "go.work", "go 1.26\n\nuse "+root+"\n")
	write(
		test,
		filepath.Dir(replacing),
		"go.work",
		"go 1.27\n\nuse "+root+"\n\nreplace example.com/dependency => example.com/fork v1.0.0\n",
	)
	if modules, whole := goModuleKeying(
		root,
		"",
		nil,
		map[string]string{"GOWORK": copied},
		closure,
	); modules == nil || !modules.Work {
		test.Fatalf("a copy of the root go.work outside the tree keys its modules whole: %s", whole)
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
			name:    "a go.mod replacing a module with an absolute directory",
			module:  "absolute",
			values:  map[string]string{"GOWORK": "off"},
			closure: []module_graph.Module{{Path: "example.com/absolute", Main: true}},
			want:    "/srv/dependency, outside the tree",
		},
		{
			name:   "a GOWORK naming another go.work of the tree",
			values: map[string]string{"GOWORK": filepath.Join(root, "inner", "go.work")},
			want:   "isn't the tree's root go.work",
		},
		{
			name:   "a GOWORK naming a go.work outside the tree that isn't there",
			values: map[string]string{"GOWORK": filepath.Join(test.TempDir(), "go.work")},
			want:   "outside the tree, which doesn't say what the tree's root go.work says",
		},
		{
			name:   "a GOWORK naming a go.work outside the tree that replaces a module the tree doesn't",
			values: map[string]string{"GOWORK": replacing},
			want:   "outside the tree, which doesn't say what the tree's root go.work says",
		},
		{
			name:   "a GOWORK naming a go.work outside the tree with another go line",
			values: map[string]string{"GOWORK": older},
			want:   "outside the tree, which doesn't say what the tree's root go.work says",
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
// Not parallel: points `GOMODCACHE` at a module cache holding the modules' go.mod files, so go says what it selects.
func TestALeanGoWindowIsNarrowedToItsModules(test *testing.T) {
	sums := laidModuleCache(test, "", map[string]string{
		"example.com/dep@v1.0.0":   "module example.com/dep\n\ngo 1.22\n",
		"example.com/Upper@v1.0.0": "module example.com/Upper\n\ngo 1.22\n",
	})
	root := test.TempDir()
	cache := test.TempDir()
	for name, content := range map[string]string{
		"go.mod": "module example.com/main\n\ngo 1.22\n\n" +
			"require (\n\texample.com/dep v1.0.0\n\texample.com/Upper v1.0.0\n)\n",
		"go.sum":              "example.com/dep v1.0.0 h1:dep=\nexample.com/Upper v1.0.0 h1:upper=\n" + sums,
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
// key's module entries hold what go selects (goSelection), so a selection raised by a go.mod outside the tree misses
// rather than hits, and a tree whose go.mod files stop pinning one would fall back to whole keys everywhere, which this
// holds against, by go itself, over everything the workspace builds. Its unit keys the go.mod and sum files whole, so
// it runs again at every edit of one.
// Reads: */go.mod
// Reads: */go.sum
// Reads: go.work.sum
// Reads: *.s
// Reads: go/command/adamic_stock_js/transpile.cjs
// Reads: go/command/steward/unit_key/build_floor/baseline.json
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
	entries, valueError := moduleEntries(root, ModuleInputs{Work: true, Closure: closure})
	if valueError != nil {
		test.Fatalf("the workspace's %d modules: %v", len(closure), valueError)
	}
	test.Logf("%d modules, %d of them keyed by their entries", len(closure), len(entries.Modules))
}

// laidModuleCache lays a module cache as go downloads one, holding each module's go.mod and info by path@version,
// points `GOMODCACHE` at it for the test, and returns the go.sum lines for each go.mod, sorted: what go list -m all
// reads offline. over is a module cache it lies over, each of whose files it holds through a link, or "" for none.
func laidModuleCache(test *testing.T, over string, goMods map[string]string) string {
	test.Helper()
	laid := test.TempDir()
	link := func(relative string) {
		test.Helper()
		if over == "" {
			return
		}
		entries, readDirectoryError := os.ReadDir(filepath.Join(over, relative))
		if errors.Is(readDirectoryError, fs.ErrNotExist) {
			return
		}
		if readDirectoryError != nil {
			test.Fatal(readDirectoryError)
		}
		for _, entry := range entries {
			if symlinkError := os.Symlink(
				filepath.Join(over, relative, entry.Name()),
				filepath.Join(laid, relative, entry.Name()),
			); symlinkError != nil {
				test.Fatal(symlinkError)
			}
		}
	}
	link(".")
	// opened makes the directory at relative one of the laid cache's own, each directory above it too, holding links to
	// what over's holds, in place of the link to over's. own holds those made, since a directory reached through a link
	// to over's is over's, whatever its last name says.
	own := map[string]bool{".": true}
	var opened func(relative string)
	opened = func(relative string) {
		test.Helper()
		if own[relative] {
			return
		}
		own[relative] = true
		opened(filepath.Dir(relative))
		full := filepath.Join(laid, relative)
		if info, statError := os.Lstat(full); statError == nil && info.Mode()&fs.ModeSymlink != 0 {
			if removeError := os.Remove(full); removeError != nil {
				test.Fatal(removeError)
			}
		}
		if createDirectoryError := os.Mkdir(full, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		link(relative)
	}
	var sums []string
	for moduleVersion, content := range goMods {
		modulePath, version, found := strings.Cut(moduleVersion, "@")
		if !found {
			test.Fatalf("%s names no version", moduleVersion)
		}
		directory := filepath.Join("cache", "download", filepath.FromSlash(escapedModulePath(modulePath)), "@v")
		opened(directory)
		// A version over already holds is a link in the opened directory to over's file, read-only in go's cache and
		// the image's (Cloud's /opt/adamic-block/gomodcache holds steward-go v0.16.0): the link goes, so the planted
		// file is the laid cache's own and writing it never reaches over.
		for _, name := range []string{version + ".mod", version + ".info"} {
			if removeError := os.Remove(filepath.Join(laid, directory, name)); removeError != nil &&
				!errors.Is(removeError, fs.ErrNotExist) {
				test.Fatal(removeError)
			}
		}
		write(test, filepath.Join(laid, directory), version+".mod", content)
		write(test, filepath.Join(laid, directory), version+".info", fmt.Sprintf("{\"Version\":%q}\n", version))
		sums = append(sums, modulePath+" "+version+"/go.mod "+goModSum(content))
	}
	test.Setenv("GOMODCACHE", laid)
	slices.Sort(sums)
	return strings.Join(sums, "\n") + "\n"
}

// goModSum is go.sum's checksum of a go.mod holding content, as go computes it: dirhash's h1 over the one file
// "go.mod".
func goModSum(content string) string {
	summary := sha256.Sum256(fmt.Appendf(nil, "%x  go.mod\n", sha256.Sum256([]byte(content))))
	return "h1:" + base64.StdEncoding.EncodeToString(summary[:])
}

// escapedModulePath is a module path as the module cache spells it: each upper-case letter as ! and its lower case.
func escapedModulePath(modulePath string) string {
	var escaped strings.Builder
	for _, character := range modulePath {
		if unicode.IsUpper(character) {
			escaped.WriteString("!" + string(unicode.ToLower(character)))
			continue
		}
		escaped.WriteRune(character)
	}
	return escaped.String()
}

// A module's entry holds what go selects of it, so a lookup misses where go selects another version and every line of
// the tree that names the module stays (#xywf356): a workspace's member bumps Z, which the build doesn't reach, to a
// version whose own go.mod, in the module cache and not the tree, requires a newer X, which it does. X's entry, valued
// on that tree, isn't the one recorded, and a bump of Z that leaves X's selection hits. A directory replacement pinned
// to X's old version, which the record-time selection guard skips, misses the same way once go selects a version it
// doesn't replace. Mutant: the selection left out of a module's value, red on the raise and on the replacement.
// Not parallel: points `GOMODCACHE` at a module cache of its own.
func TestALookupMissesWhereAModuleOutsideTheTreeRaisesItsSelection(test *testing.T) {
	goMod := func(modulePath, requires string) string { return "module " + modulePath + "\n\ngo 1.21\n" + requires }
	sums := laidModuleCache(test, "", map[string]string{
		"example.com/x@v1.0.0": goMod("example.com/x", ""),
		"example.com/x@v1.1.0": goMod("example.com/x", ""),
		"example.com/z@v1.0.0": goMod("example.com/z", ""),
		"example.com/z@v1.1.0": goMod("example.com/z", "\nrequire example.com/x v1.1.0\n"),
		"example.com/z@v1.2.0": goMod("example.com/z", "\nrequire example.com/x v1.0.0\n"),
	})
	test.Setenv("GOFLAGS", "")
	// tree is a workspace whose one member requires X at v1.0.0 and Z at z, with replace after its requires.
	tree := func(z, replace string) string {
		test.Helper()
		root := test.TempDir()
		write(test, root, "go.work", "go 1.21\n\nuse .\n")
		write(test, root, "go.mod", goMod(
			"example.com/app",
			"\nrequire (\n\texample.com/x v1.0.0\n\texample.com/z "+z+"\n)\n"+replace,
		))
		write(test, root, "go.sum", sums)
		write(test, root, "x/go.mod", goMod("example.com/x", ""))
		return root
	}
	const entry = "work example.com/x"
	for _, testCase := range []struct {
		name, replace string
		// replaced is whether a directory replaces X at the version the tree selects.
		replaced bool
	}{
		{name: "a module's own version"},
		{
			name:     "a directory replacement pinned to the old version",
			replace:  "\nreplace example.com/x v1.0.0 => ./x\n",
			replaced: true,
		},
	} {
		x := module_graph.Module{Path: "example.com/x", Version: "v1.0.0"}
		if testCase.replaced {
			x.Replace = &module_graph.Module{Path: "./x"}
		}
		recorded, moduleEntriesError := moduleEntries(tree("v1.0.0", testCase.replace), ModuleInputs{
			Work:    true,
			Closure: []module_graph.Module{{Path: "example.com/app", Main: true}, x},
		})
		if moduleEntriesError != nil || len(recorded.Modules) != 1 {
			test.Fatalf("%s: X's entry on the tree: %+v, %v", testCase.name, recorded, moduleEntriesError)
		}
		raised := tree("v1.1.0", testCase.replace)
		selection, goSelectionError := goSelection(raised, true, "")
		if goSelectionError != nil || selection["example.com/x"].Version != "v1.1.0" ||
			selection["example.com/x"].Replace != nil {
			test.Fatalf(
				"%s: go selects %+v of X with Z raised, not v1.1.0 unreplaced (%v)",
				testCase.name,
				selection["example.com/x"],
				goSelectionError,
			)
		}
		if looked := moduleTreeValue(raised, moduleEntryKind, entry); looked == recorded.Modules[0].Value {
			test.Errorf("%s: Z raising X left X's entry at %q, so the lookup hits", testCase.name, looked)
		}
		if looked := moduleTreeValue(
			tree("v1.2.0", testCase.replace),
			moduleEntryKind,
			entry,
		); looked != recorded.Modules[0].Value {
			test.Errorf(
				"%s: Z bumped without raising X moved X's entry from %q to %q",
				testCase.name,
				recorded.Modules[0].Value,
				looked,
			)
		}
	}
}

// A key over a graph holding a file git doesn't track keys the graph's files whole, since go reads the file and the
// source a runner unpacks doesn't hold it: Key over a checkout whose go.sum is untracked moves when the go.sum does,
// and the build log says why, once. Mutant: treeFiles reading an untracked file as absent, red on the go.sum's edit.
// Not parallel: sets `ADAMIC_BUILD_LOG`.
func TestAKeyOverAnUntrackedGraphFileKeysTheGraphWhole(test *testing.T) {
	root := test.TempDir()
	write(test, root, "go.work", "go 1.21\n\nuse .\n")
	write(test, root, "go.mod", "module example.com/app\n\ngo 1.21\n")
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", "go.work", "go.mod")
	gitIn(test, root, "commit", "-q", "-m", "graph")
	forgetTracked()
	test.Cleanup(forgetTracked)
	log := filepath.Join(test.TempDir(), "build.log")
	test.Setenv("ADAMIC_BUILD_LOG", log)
	const name = "untracked graph probe"
	// keyedWhole says a reason once a process, so this test's name leaves it as it found it.
	test.Cleanup(func() {
		keyedWhole.Range(func(said, _ any) bool {
			if text, isText := said.(string); isText && strings.HasPrefix(text, name+"\x00") {
				keyedWhole.Delete(said)
			}
			return true
		})
	})
	inputs := Inputs{Name: name, Modules: DeclaredModules(nil)}
	byEntries := key(test, root, inputs)
	write(test, root, "go.sum", "example.com/none v1.0.0/go.mod h1:none=\n")
	first := key(test, root, inputs)
	write(test, root, "go.sum", "example.com/none v1.0.0/go.mod h1:other=\n")
	second := key(test, root, inputs)
	if first == second || first == byEntries {
		test.Fatalf("the untracked go.sum's edit left the key at %s (by entries %s)", second, byEntries)
	}
	content, readError := os.ReadFile(log)
	want := "build untracked_graph_probe keys go.mod and go.sum whole: " +
		"go.sum is in the tree and git doesn't track it, and go reads it\n"
	if readError != nil || string(content) != want {
		test.Fatalf("the build log reads %q (%v), want %q", content, readError, want)
	}
}
