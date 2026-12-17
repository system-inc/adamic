package build_cache

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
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
