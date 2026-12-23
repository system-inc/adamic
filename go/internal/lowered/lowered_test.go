package lowered

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/bundled"
	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/build_cache/location"
	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// corpus is a handful of the oracle's lowering corpus, by repository path, each program's entry first and then the
// files its imports read: a -0 constant (enums.a), async frames, Node's declarations, and two programs of two modules.
var corpus = [][]string{
	{"go/tests/oracle/testdata/enums.a"},
	{"go/tests/oracle/testdata/async_closures.a"},
	{"go/tests/oracle/testdata/node_options_widening.a"},
	{"go/tests/oracle/testdata/enums_modules/main.a", "go/tests/oracle/testdata/enums_modules/values.a"},
	{
		"go/tests/oracle/testdata/namespaces_debug_modules/main.a",
		"go/tests/oracle/testdata/namespaces_debug_modules/values.a",
	},
}

// fromHere is repository paths as this package's tests name them, from its directory.
func fromHere(paths []string) []string {
	here := make([]string, len(paths))
	for index, path := range paths {
		here[index] = filepath.Join("..", "..", "..", filepath.FromSlash(path))
	}
	return here
}

// privateCache gives the test a build cache of its own, as build_cache's tests take one: nothing built here reaches the
// machine's cache, a runner's read-only one never refuses it, and no store or trace sees it.
func privateCache(test *testing.T) {
	test.Helper()
	test.Setenv("ADAMIC_BUILD_CACHE_DIR", test.TempDir())
	test.Setenv("ADAMIC_BUILD_CACHE", "")
	test.Setenv(location.OutputDirectoryVariable, "")
	test.Setenv("ADAMIC_BUILD_STORE", "off")
	test.Setenv("ADAMIC_BUILD_TRACE", "")
}

// counted is build, counting each run in builds.
func counted(builds *atomic.Int32) func(string, sources, Options) error {
	return func(directory string, read sources, options Options) error {
		builds.Add(1)
		return build(directory, read, options)
	}
}

// freshC is the C of the program at entry, a repository path, loaded where it sits and lowered with options in this
// process, as a caller lowers without the cache.
func freshC(test *testing.T, entry string, options Options) string {
	test.Helper()
	program, loadError := load.Load(fromHere([]string{entry}))
	if loadError != nil {
		test.Fatal(loadError)
	}
	if options.TsGo {
		program.EnableTsGo()
	}
	lowering, lowerWithOptionsError := lower.LowerWithOptions(context.Background(), program, options.Lower)
	if lowerWithOptionsError != nil {
		test.Fatal(lowerWithOptionsError)
	}
	return native.CWithOptions(
		lowering,
		native.EmitOptions{Options: native_runtime.Options{Debug: options.Lower.Debug}},
	)
}

// sameC fails t when got isn't want, naming the first line they differ at.
func sameC(test *testing.T, what, want, got string) {
	test.Helper()
	if got == want {
		return
	}
	wantLines, gotLines := strings.Split(want, "\n"), strings.Split(got, "\n")
	for index := range max(len(wantLines), len(gotLines)) {
		var wanted string
		var had string
		if index < len(wantLines) {
			wanted = wantLines[index]
		}
		if index < len(gotLines) {
			had = gotLines[index]
		}
		if wanted != had {
			test.Fatalf(
				"%s emits other C than a fresh lowering, from line %d:\nfresh:  %s\n%s: %s",
				what,
				index+1,
				wanted,
				what,
				had,
			)
		}
	}
}

// keyOf is the key inputs address, on this tree.
func keyOf(test *testing.T, inputs build_cache.Inputs) string {
	test.Helper()
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatal(repositoryRootError)
	}
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	// Reads: libraries/cohere
	key, keyError := build_cache.Key(root, inputs)
	if keyError != nil {
		test.Fatal(keyError)
	}
	return key
}

// The same sources and options under the same environment key the same, and each input the lowering reads moves the
// key alone: a byte of a source, each of lower's options and TsGo, each keyed variable, and the working directory.
func TestTheKeyMovesWithEachInputTheLoweringReads(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	entry := filepath.Join(directory, "enums.a")
	original, readError := os.ReadFile(filepath.Join("..", "..", "tests", "oracle", "testdata", "enums.a"))
	if readError != nil {
		test.Fatal(readError)
	}
	if writeError := os.WriteFile(entry, original, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	quiet := environment{getenv: func(string) string { return "" }, workingDirectory: directory}
	before := keyOf(test, inputsOf(test, sourcesOf(test, []string{entry}), Options{}, quiet))
	if again := keyOf(test, inputsOf(test, sourcesOf(test, []string{entry}), Options{}, quiet)); again != before {
		test.Fatalf("one program, one set of options, two keys: %s and %s", before[:12], again[:12])
	}
	setting := func(variable string) environment {
		return environment{getenv: func(name string) string {
			if name == variable {
				return "1"
			}
			return ""
		}, workingDirectory: directory}
	}
	for _, moved := range []struct {
		what        string
		options     Options
		environment environment
	}{
		{"Debug", Options{Lower: lower.Options{Debug: true}}, quiet},
		{"ProgramRegion", Options{Lower: lower.Options{ProgramRegion: true}}, quiet},
		{"OwnershipQuery", Options{Lower: lower.Options{OwnershipQuery: true}}, quiet},
		{"ModuleFormat", Options{Lower: lower.Options{ModuleFormat: lower.ModuleFormatCommonJsBundle}}, quiet},
		{"TsGo", Options{TsGo: true}, quiet},
		{"ADAMIC_PROGRAM_REGION", Options{}, setting("ADAMIC_PROGRAM_REGION")},
		{"ADAMIC_OWNERSHIP_QUERY", Options{}, setting("ADAMIC_OWNERSHIP_QUERY")},
		{"GOFLAGS", Options{}, setting("GOFLAGS")},
		{
			"the working directory",
			Options{},
			environment{getenv: quiet.getenv, workingDirectory: filepath.Dir(directory)},
		},
	} {
		if keyOf(test, inputsOf(test, sourcesOf(test, []string{entry}), moved.options, moved.environment)) == before {
			test.Errorf("a change to %s kept the key", moved.what)
		}
	}
	edited := slices.Clone(original)
	edited[len(edited)-2] ^= 1
	if writeError := os.WriteFile(entry, edited, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if keyOf(test, inputsOf(test, sourcesOf(test, []string{entry}), Options{}, quiet)) == before {
		test.Error("a change to a byte of the source kept the key")
	}
}

// A change confined to go/compiler/native or go/compiler/javascript keeps stage 1's key: neither is in the closure go
// list computes, and no file under either is among the key's. The closure holds what it must, so the absence isn't of
// everything: the loader, lowering, the IR, the prelude, the checker's libraries and this package's own build. Mutant:
// go/compiler/native among the lowering's packages.
func TestTheKeyLeavesOutNativeAndJavaScript(test *testing.T) {
	test.Parallel()
	lowering, loweringClosureError := loweringClosure()
	if loweringClosureError != nil {
		test.Fatal(loweringClosureError)
	}
	inputs := inputsOf(
		test,
		sources{entry: "main.ts", files: map[string][]byte{"main.ts": nil}},
		Options{},
		environment{getenv: os.Getenv},
	)
	if !slices.Equal(inputs.Files, lowering.files) {
		test.Fatalf("the key's files are not the closure's: %d and %d", len(inputs.Files), len(lowering.files))
	}
	for _, excluded := range []string{"go/compiler/native", "go/compiler/native_runtime", "go/compiler/javascript"} {
		for _, file := range inputs.Files {
			if file == excluded || strings.HasPrefix(file, excluded+"/") {
				test.Errorf("the key names %s, under %s", file, excluded)
			}
		}
		for _, item := range lowering.packages {
			if item.ImportPath == modulePath+"/"+excluded ||
				strings.HasPrefix(item.ImportPath, modulePath+"/"+excluded+"/") {
				test.Errorf("the lowering's closure holds %s", item.ImportPath)
			}
		}
	}
	// The modules the closure reaches key it by their entries in the workspace's graph, never go.mod and go.sum whole
	// (#xywf356), and the checker's shim, which the loader compiles, is one of them.
	if inputs.Modules == nil || !inputs.Modules.Work ||
		slices.Contains(inputs.Files, "go.mod") || slices.Contains(inputs.Files, "go.sum") {
		test.Fatalf("the key holds go.mod and go.sum whole, not its modules: %+v", inputs.Modules)
	}
	if !slices.ContainsFunc(inputs.Modules.Closure, func(module module_graph.Module) bool {
		return !module.Main && module.Path == "github.com/microsoft/TypeScript/tsc/shim/checker"
	}) {
		test.Errorf("the key's modules don't hold the checker's shim: %+v", inputs.Modules.Closure)
	}
	for _, want := range []string{
		"go.work",
		"go/compiler/load/load.go",
		"go/compiler/lower/lower.go",
		"go/compiler/ir/gob.go",
		"go/compiler/load/prelude.d.ts",
		"libraries/cohere/libraries/typescript_go/tsc/internal/bundled/libs/lib.es2024.d.ts",
		"go/internal/lowered/lowered.go",
	} {
		if !slices.Contains(inputs.Files, want) {
			test.Errorf("the key doesn't name %s", want)
		}
	}
	if slices.Contains(inputs.Files, "go/internal/lowered/lowered_test.go") {
		test.Error("the key names this package's tests, which build nothing it holds")
	}
	test.Logf(
		"%d packages, %d files in the tree and %d outside it",
		len(lowering.packages),
		len(lowering.files),
		len(lowering.external),
	)
}

// A stored IR read back emits the C a fresh lowering emits, byte for byte, the build's own decode and a hit's alike,
// and the second read is a hit: the program built once.
func hitEmitsFreshC(test *testing.T, debug bool) {
	test.Helper()
	privateCache(test)
	options := Options{Lower: lower.Options{Debug: debug}}
	for _, paths := range corpus {
		// Not parallel: privateCache set the build cache's variables for the process through test.Setenv, and a
		// subtest under them can't run in parallel.
		test.Run(paths[0], func(test *testing.T) {
			var builds atomic.Int32
			read := sourcesOf(test, fromHere(paths))
			missed, missedInputs, first := stored(test, read, options, counted(&builds))
			hit, hitInputs, second := stored(test, read, options, counted(&builds))
			if builds.Load() != 1 || first != second {
				test.Fatalf("two reads built %d times, from %s and %s", builds.Load(), first, second)
			}
			if keyOf(test, missedInputs) != keyOf(test, hitInputs) {
				test.Fatal("two reads of one program keyed it apart")
			}
			if missed == hit {
				test.Fatal("two reads served one decode: each emit needs its own")
			}
			want := freshC(test, paths[0], options)
			sameC(
				test,
				"the build's decode",
				want,
				native.CWithOptions(missed, native.EmitOptions{Options: native_runtime.Options{Debug: debug}}),
			)
			sameC(
				test,
				"a hit",
				want,
				native.CWithOptions(hit, native.EmitOptions{Options: native_runtime.Options{Debug: debug}}),
			)
		})
	}
}

// Not parallel: privateCache sets the build cache's variables for the process.
func TestAHitEmitsTheCOfAFreshLoweringRelease(test *testing.T) {
	hitEmitsFreshC(test, false)
}

// Not parallel: privateCache sets the build cache's variables for the process.
func TestAHitEmitsTheCOfAFreshLoweringDebug(test *testing.T) {
	hitEmitsFreshC(test, true)
}

// tornProgram is the program the miss tests store and then tear: it prints 'outside', a string gob writes as it is.
var tornProgram = corpus[4]

// replaced stores data, then stored's next read of the program: a miss, so it built again into another directory, and
// the IR it serves emits the C a fresh lowering does; a read after that finds the rebuilt product.
func replaced(test *testing.T, first string, read sources, builds *atomic.Int32, data, sum []byte) {
	test.Helper()
	if writeError := os.WriteFile(filepath.Join(first, gobFile), data, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if writeError := os.WriteFile(filepath.Join(first, sumFile), sum, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if _, readStoredError := readStored(first); readStoredError == nil {
		test.Fatal("the stored IR reads back")
	} else {
		test.Logf("the stored IR doesn't read back: %v", readStoredError)
	}
	program, _, second := stored(test, read, Options{}, counted(builds))
	if second == first || builds.Load() != 2 {
		test.Fatalf("served from %s, built %d times: the stored IR was served", second, builds.Load())
	}
	sameC(test, "the rebuilt IR", freshC(test, tornProgram[0], Options{}), native.C(program))
	if _, _, third := stored(test, read, Options{}, counted(builds)); third != second || builds.Load() != 2 {
		test.Fatalf("a read after the rebuild built again (%d builds), from %s", builds.Load(), third)
	}
}

// A stored IR whose bytes aren't the ones its sum names is a miss and rebuilt, never served, though gob would decode
// it: one of its strings changed, the same length. Mutant: the sum check dropped.
//
// Not parallel: privateCache sets the build cache's variables for the process.
func TestATornStoredIrisAMissAndRebuilt(test *testing.T) {
	privateCache(test)
	read := sourcesOf(test, fromHere(tornProgram))
	var builds atomic.Int32
	_, _, first := stored(test, read, Options{}, counted(&builds))
	data, readError := os.ReadFile(filepath.Join(first, gobFile))
	if readError != nil {
		test.Fatal(readError)
	}
	sum, readError := os.ReadFile(filepath.Join(first, sumFile))
	if readError != nil {
		test.Fatal(readError)
	}
	at := bytes.Index(data, []byte("outside"))
	if at < 0 {
		test.Fatalf("%s holds no 'outside' to tear", tornProgram[0])
	}
	torn := slices.Clone(data)
	copy(torn[at:], "OUTSIDE")
	replaced(test, first, read, &builds, torn, sum)
}

// A stored IR gob can't decode is a miss and rebuilt, its sum right for the bytes it holds.
//
// Not parallel: privateCache sets the build cache's variables for the process.
func TestAnUndecodableStoredIrisAMissAndRebuilt(test *testing.T) {
	privateCache(test)
	read := sourcesOf(test, fromHere(tornProgram))
	var builds atomic.Int32
	_, _, first := stored(test, read, Options{}, counted(&builds))
	garbage := []byte("not a gob")
	replaced(test, first, read, &builds, garbage, fmt.Appendf(nil, "%x\n", sha256.Sum256(garbage)))
}

// An environment read is a variable some file of the closure reads, and where.
type environmentRead struct{ variable, where string }

// environmentReads is every os.Getenv, os.LookupEnv and os.Environ (and syscall's) in file: by the variable it names,
// or "" for a read whose name isn't a string literal, or os.Environ, which reads them all.
func environmentReads(test *testing.T, file string) []environmentRead {
	test.Helper()
	positions := token.NewFileSet()
	parsed, parseFileError := parser.ParseFile(positions, file, nil, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	packages := map[string]bool{}
	for _, spec := range parsed.Imports {
		path, unquoteError := strconv.Unquote(spec.Path.Value)
		if unquoteError != nil || (path != "os" && path != "syscall") {
			continue
		}
		local := path
		if spec.Name != nil {
			local = spec.Name.Name
		}
		packages[local] = true
	}
	reading := func(node ast.Node) (*ast.SelectorExpr, bool) {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return nil, false
		}
		identifier, ok := selector.X.(*ast.Ident)
		return selector, ok &&
			packages[identifier.Name] &&
			slices.Contains([]string{"Getenv", "LookupEnv", "Environ"}, selector.Sel.Name)
	}
	var reads []environmentRead
	called := map[*ast.SelectorExpr]bool{}
	ast.Inspect(parsed, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			if selector, ok := reading(call.Fun); ok {
				called[selector] = true
				variable := ""
				if len(call.Args) > 0 && selector.Sel.Name != "Environ" {
					if literal, ok := call.Args[0].(*ast.BasicLit); ok && literal.Kind == token.STRING {
						unquoted, unquoteError := strconv.Unquote(literal.Value)
						if unquoteError != nil {
							// Invariant: go/parser gives a string literal only as quoted Go source, which unquotes.
							test.Fatalf(
								"%s: a string literal %s that doesn't unquote: %v",
								file,
								literal.Value,
								unquoteError,
							)
						}
						variable = unquoted
					}
				}
				reads = append(reads, environmentRead{variable, positions.Position(call.Pos()).String()})
			}
		}
		if selector, ok := reading(node); ok && !called[selector] {
			// A read taken as a value, or os.Environ called: no name the key could hold.
			reads = append(reads, environmentRead{"", positions.Position(selector.Pos()).String()})
		}
		return true
	})
	return reads
}

// Every environment variable the lowering's closure reads, in each package of this module go list -deps
// ./go/compiler/load ./go/compiler/lower names, as Linux and macOS build it, is keyed by its value or said to shape
// nothing the IR holds, so a new read can't leave the key silently short; a read by a name no source spells fails, and
// so does a listed variable nothing reads. Today's reads: ADAMIC_PROGRAM_REGION and ADAMIC_OWNERSHIP_QUERY
// (lower.Lower), keyed, ADAMIC_APPLE_BINDINGS and its file contents (load.appleBindingsDirectory), keyed,
// and ADAMIC_BUILD_LOG (build_log.Phase), not. Mutant: an os.Getenv planted in go/compiler/lower with no key line.
func TestEveryEnvironmentReadOfTheLoweringIsKeyed(test *testing.T) {
	test.Parallel()
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatal(repositoryRootError)
	}
	files := map[string]bool{}
	for _, system := range []string{"linux", "darwin"} {
		packages, listedError := listed(root, []string{"GOOS=" + system, "CGO_ENABLED=1"}, true, loweringEntry...)
		if listedError != nil {
			test.Fatal(listedError)
		}
		for _, item := range packages {
			if item.Module == nil || item.Module.Path != modulePath {
				continue
			}
			for _, file := range append(slices.Clone(item.GoFiles), item.CgoFiles...) {
				files[filepath.Join(item.Directory, file)] = true
			}
		}
	}
	read := map[string][]string{}
	for file := range files {
		for _, found := range environmentReads(test, file) {
			relative, relativePathError := filepath.Rel(root, found.where)
			if relativePathError != nil {
				relative = found.where
			}
			if found.variable == "" {
				test.Errorf(
					"%s reads the environment by a name its source doesn't spell, which no key can hold",
					relative,
				)
				continue
			}
			read[found.variable] = append(read[found.variable], filepath.ToSlash(relative))
		}
	}
	bindings := test.TempDir()
	value := func(variable string) string {
		if variable == "ADAMIC_APPLE_BINDINGS" {
			return bindings
		}
		return "set-" + variable
	}
	keyed := inputsOf(
		test,
		sources{entry: "main.ts", files: map[string][]byte{"main.ts": nil}},
		Options{},
		environment{getenv: value},
	)
	for variable, where := range read {
		_, explained := unkeyedEnvironment[variable]
		switch {
		case slices.Contains(keyedEnvironment, variable):
			if !slices.Contains(keyed.Flags, variable+"="+value(variable)) {
				test.Errorf("%s is listed as keyed and the key holds no line of its value", variable)
			}
		case !explained:
			test.Errorf(
				"%s reads %s, which the key doesn't hold: key it (keyedEnvironment) or say why it shapes nothing the IR holds (unkeyedEnvironment)",
				strings.Join(where, ", "),
				variable,
			)
		}
	}
	listedVariables := slices.Clone(keyedEnvironment)
	for variable := range unkeyedEnvironment {
		listedVariables = append(listedVariables, variable)
	}
	for _, variable := range listedVariables {
		if len(read[variable]) == 0 {
			test.Errorf("%s is listed, and nothing in the closure reads it", variable)
		}
	}
	variables := make([]string, 0, len(read))
	for variable, where := range read {
		variables = append(variables, variable+" ("+strings.Join(where, ", ")+")")
	}
	sort.Strings(variables)
	test.Logf("%d files read %s", len(files), strings.Join(variables, ", "))
}

// The checker's libraries, Node's declarations and the prelude are in the binary, never read from disk while a program
// loads: the checker is built embedding its libraries, every file a program loads that isn't one of its sources is at a
// bundled path or is the prelude, and the files they're embedded from are among the key's.
func TestTheLibrariesAndThePreludeAreInTheBinary(test *testing.T) {
	test.Parallel()
	if !bundled.Embedded {
		test.Fatal(
			"the checker reads its libraries from beside the executable (a noembed build): their bytes would need a place in the key",
		)
	}
	for _, paths := range [][]string{corpus[0], corpus[2]} {
		read := sourcesOf(test, fromHere(paths))
		directory := test.TempDir()
		program, loadedError := loaded(directory, read, Options{})
		if loadedError != nil {
			test.Fatal(loadedError)
		}
		counts := map[string]int{}
		for _, file := range program.CompilerProgram().GetSourceFiles() {
			path := file.FileName().AsString()
			switch {
			case load.IsPrelude(file):
				counts["prelude"]++
			case load.IsLibrary(file):
				counts["library"]++
				if !strings.HasPrefix(path, bundledScheme) {
					test.Errorf("%s: the library %s is on disk", paths[0], path)
				}
			case strings.HasPrefix(path, bundledScheme+"node/"):
				counts["node"]++
			case strings.Contains(path, "/source/"):
				counts["source"]++
			default:
				test.Errorf("%s loads %s from disk", paths[0], path)
			}
		}
		// The prelude is two files in a program: prelude.d.ts and its console, the standalone one or Node's.
		if counts["prelude"] != 2 || counts["library"] == 0 || counts["source"] != len(paths) {
			test.Errorf(
				"%s loads %v: want the prelude's two files, the libraries and its own %d",
				paths[0],
				counts,
				len(paths),
			)
		}
		if paths[0] == corpus[2][0] && counts["node"] == 0 {
			test.Errorf("%s, which imports node:fs, loads none of Node's declarations", paths[0])
		}
		test.Logf("%s loads %v", paths[0], counts)
	}
	lowering, loweringClosureError := loweringClosure()
	if loweringClosureError != nil {
		test.Fatal(loweringClosureError)
	}
	for _, embedded := range []string{
		"go/compiler/load/prelude.d.ts",
		"go/compiler/load/prelude_console.d.ts",
		"go/compiler/load/prelude_node.d.ts",
		"go/compiler/load/host_axioms.json",
		"go/compiler/load/node_types/node_modules/@types/node/index.d.ts",
		"libraries/cohere/libraries/typescript_go/tsc/internal/bundled/libs/lib.es2024.d.ts",
	} {
		if !slices.Contains(lowering.files, embedded) {
			test.Errorf("%s, embedded in the lowering, isn't among the key's files", embedded)
		}
	}
}

// A program that reads a file from disk that isn't among its sources is refused, never stored under a key that
// doesn't name the file.
func TestAProgramReadingAFileBesideItsSourcesIsRefused(test *testing.T) {
	test.Parallel()
	elsewhere := filepath.Join(test.TempDir(), "values.ts")
	if writeError := os.WriteFile(elsewhere, []byte("export const value = 'beside';\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	entry := filepath.Join(test.TempDir(), "main.ts")
	if writeError := os.WriteFile(
		entry,
		fmt.Appendf(nil, "import { value } from %q;\nconsole.log(value);\n", elsewhere),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	if _, loadedError := loaded(
		test.TempDir(),
		sourcesOf(test, []string{entry}),
		Options{},
	); loadedError == nil || !strings.Contains(loadedError.Error(), "isn't one of its sources") {
		test.Fatalf("got %v, want the read of %s refused", loadedError, elsewhere)
	}
}

// Replacing the generated bindings at the same path changes the IR's key: the
// environment value alone cannot name the declarations the loader reads. Editing
// them behind a link does too, since the loader reads through one.
func TestAppleBindingsContentsAtTheSamePathMoveTheKey(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	bindings := filepath.Join(directory, "bindings")
	write := func(root, text string) {
		test.Helper()
		if createDirectoryError := os.MkdirAll(filepath.Join(root, "a"), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		// Tree traversal visits a/ first; relative-path byte order puts a.d.ts first.
		if writeError := os.WriteFile(filepath.Join(root, "a", "item.d.ts"), []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		if writeError := os.WriteFile(filepath.Join(root, "a.d.ts"), []byte("export {};\n"), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	write(bindings, "export const value: number;\n")
	under := environment{getenv: func(name string) string {
		if name == "ADAMIC_APPLE_BINDINGS" {
			return bindings
		}
		return ""
	}, workingDirectory: directory}
	read := sources{entry: "main.ts", files: map[string][]byte{"main.ts": []byte("export {};\n")}}
	before := inputsOf(test, read, Options{}, under)
	key := keyOf(test, before)
	var flags []string
	for _, flag := range before.Flags {
		if strings.HasPrefix(flag, "apple-binding ") {
			flags = append(flags, flag)
		}
	}
	want := []string{
		fmt.Sprintf("apple-binding a.d.ts=%x", sha256.Sum256([]byte("export {};\n"))),
		fmt.Sprintf("apple-binding a/item.d.ts=%x", sha256.Sum256([]byte("export const value: number;\n"))),
	}
	replacement := filepath.Join(directory, "replacement")
	write(replacement, "export const value: string;\n")
	if removeError := os.RemoveAll(bindings); removeError != nil {
		test.Fatal(removeError)
	}
	if renameError := os.Rename(replacement, bindings); renameError != nil {
		test.Fatal(renameError)
	}
	if keyOf(test, inputsOf(test, read, Options{}, under)) == key {
		test.Fatal("different binding contents at the same path kept the lowering key")
	}
	if !slices.Equal(flags, want) {
		test.Fatalf("binding file flags: got %v, want %v", flags, want)
	}
	linked := filepath.Join(directory, "linked")
	write(linked, "export const value: number;\n")
	bindings = filepath.Join(directory, "link")
	if linkError := os.Symlink(linked, bindings); linkError != nil {
		test.Fatal(linkError)
	}
	behind := keyOf(test, inputsOf(test, read, Options{}, under))
	write(linked, "export const value: string;\n")
	if keyOf(test, inputsOf(test, read, Options{}, under)) == behind {
		test.Fatal("different binding contents behind the same link kept the lowering key")
	}
}
