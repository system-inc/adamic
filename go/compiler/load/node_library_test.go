package load

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// givenNode reports whether a program was built with Node's declarations: whether it holds the Node prelude, which Load
// roots in the standalone console's place exactly when it rebuilds with the Node root.
func givenNode(program *Program) bool {
	for _, file := range program.compiler.GetSourceFiles() {
		if file.FileName() == preludeNodePath {
			return true
		}
	}
	return false
}

func nodeSource(test *testing.T, source string) (*Program, error) {
	test.Helper()
	file := filepath.Join(test.TempDir(), "main.a")
	if writeError := os.WriteFile(file, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	return Load([]string{file})
}

func TestNodeLibraryUsesPinnedDeclarations(test *testing.T) {
	test.Parallel()
	program, nodeSourceError := nodeSource(
		test,
		`import {readFileSync,statSync} from 'node:fs'; import type {Stats} from 'node:fs'; const bytes:Buffer=readFileSync('x'); const text:string=readFileSync('x','utf8'); const stat:Stats|undefined=statSync('x',{throwIfNoEntry:false}); console.log('checked');`,
	)
	if nodeSourceError != nil {
		test.Fatal(nodeSourceError)
	}
	found := false
	for _, file := range program.compiler.GetSourceFiles() {
		if IsNodeLibrary(file) {
			found = true
		}
	}
	if !found {
		test.Fatal("no pinned Node declaration source was loaded")
	}
	_, nodeSourceError = nodeSource(test, `import {existsSync} from 'node:fs'; const wrong:number=existsSync('x');`)
	if nodeSourceError == nil || !strings.Contains(nodeSourceError.Error(), "TS2322") {
		test.Fatalf("want genuine boolean signature rejection, got %v", nodeSourceError)
	}
}

// Not parallel: checking from a foreign working directory is the contract.
func TestNodeLibraryIgnoresCallerPackage(test *testing.T) {
	directory := test.TempDir()
	archive := filepath.Join("testdata", "node_types", "node-24.0.0.tgz")
	files := publishedNodeTypeFiles(
		test,
		archive,
		"sha512-yZQa2zm87aRVcqDyH5+4Hv9KYgSdgwX1rFnGvpbzMaC7YAljmhBET93TPiTd3ObwTL+gSpIzPKg5BqVxdCvxKg==",
	)
	for name, data := range files {
		path := filepath.Join(directory, "node_modules", "@types", "node", filepath.FromSlash(name))
		if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o700); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(path, data, 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	test.Chdir(directory)
	program, nodeSourceError := nodeSource(
		test,
		`import {existsSync} from 'node:fs'; const exists:boolean=existsSync('missing'); console.log('pinned');`,
	)
	if nodeSourceError != nil {
		test.Fatal(nodeSourceError)
	}
	found := false
	for _, file := range program.compiler.GetSourceFiles() {
		if callerNodeTypes(file.FileName().AsString()) {
			test.Fatalf("loaded caller Node declarations: %s", file.FileName())
		}
		found = found || IsNodeLibrary(file)
	}
	if !found {
		test.Fatal("embedded Node declarations were not loaded")
	}
}

// Not parallel: the binary must load Node imports with no checkout or npm nearby.
func TestNodeLibraryOutsideCheckout(test *testing.T) {
	test.Chdir(test.TempDir())
	if _, nodeSourceError := nodeSource(
		test,
		`import {join} from 'node:path'; const path:string=join('a','b'); console.log(path);`,
	); nodeSourceError != nil {
		test.Fatal(nodeSourceError)
	}
}

func TestNodeLibraryDamagedBundleError(test *testing.T) {
	test.Parallel()
	for _, files := range []fstest.MapFS{
		{},
		{"node_types/node_modules/@types/node/package.json": &fstest.MapFile{
			Data: []byte(`{"name":"@types/node","version":"24.0.0"}`),
		}},
		{"node_types/node_modules/@types/node/package.json": &fstest.MapFile{
			Data: []byte(`{"name":"@types/node","version":"25.3.3"}`),
		}},
	} {
		_, nodeTypesIndexFromFileSystemError := nodeTypesIndexFromFileSystem(files)
		if nodeTypesIndexFromFileSystemError == nil ||
			!strings.Contains(nodeTypesIndexFromFileSystemError.Error(), "reinstall Adamic") ||
			strings.Contains(nodeTypesIndexFromFileSystemError.Error(), "adamic/language/") ||
			strings.Contains(nodeTypesIndexFromFileSystemError.Error(), "node_types/") {
			test.Fatalf("want a user-facing bundled declaration error, got %v", nodeTypesIndexFromFileSystemError)
		}
	}
}

func TestNodeLibraryKeepsOfficialConsoleSignatures(test *testing.T) {
	test.Parallel()
	if _, nodeSourceError := nodeSource(
		test,
		`import type {Stats} from 'node:fs'; console.log(true); console.log(undefined); console.log('a','b');`,
	); nodeSourceError != nil {
		test.Fatal(nodeSourceError)
	}
}

func TestNodeLibraryLazyRequire(test *testing.T) {
	test.Parallel()
	program, loadError := Load([]string{"testdata/node_activation/require.a"})
	if loadError != nil {
		test.Fatal(loadError)
	}
	if !givenNode(program) {
		test.Fatal("builtin require did not rebuild with the Node root")
	}
}

func TestNodeLibraryImportTypes(test *testing.T) {
	test.Parallel()
	// Exercise type-only activation independently of require, then the combined program.
	source := `type Inspector = typeof import("inspector"); type Stats = import("fs").Stats; type Prefixed = import("node:fs").Stats;`
	program, nodeSourceError := nodeSource(test, source)
	if nodeSourceError != nil {
		test.Fatal(nodeSourceError)
	}
	if !givenNode(program) {
		test.Fatal("import types did not rebuild with the Node root")
	}
	if _, loadError := Load(
		[]string{"testdata/node_activation/require.a", "testdata/node_activation/import_type.a"},
	); loadError != nil {
		test.Fatal(loadError)
	}
}

func TestNodeLibraryActivationStaysNarrow(test *testing.T) {
	test.Parallel()
	program, loadError := Load([]string{"testdata/node_activation/plain.a"})
	if loadError != nil {
		test.Fatal(loadError)
	}
	assertNoNode := func(program *Program) {
		test.Helper()
		if givenNode(program) {
			test.Fatal("rebuilt a non-Node program with the Node root")
		}
		for _, file := range program.compiler.GetSourceFiles() {
			if IsNodeLibrary(file) {
				test.Fatalf("non-Node program loaded %s", file.FileName())
			}
		}
	}
	assertNoNode(program)
	program, nodeSourceError := nodeSource(
		test,
		`declare function require(name: string): unknown; const user = require("some-user-package"); const relative = require("./fs"); const unknownNode = require("node:not-a-builtin"); const thirdParty = require("undici-types"); const dynamic = require("f" + "s"); const host = {require}; host.require("fs");`,
	)
	if nodeSourceError != nil {
		test.Fatal(nodeSourceError)
	}
	assertNoNode(program)
}

func TestNodeLibraryBuiltinSpecifiers(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"fs", "node:fs", "path", "node:path", "inspector", "fs/promises", "node:test"} {
		program, nodeSourceError := nodeSource(test, `function lazy() { return require("`+name+`"); }`)
		if nodeSourceError != nil {
			test.Fatalf("%s: %v", name, nodeSourceError)
		}
		if !givenNode(program) {
			test.Fatalf("%s did not activate Node", name)
		}
	}
}

func TestProduct_NodeLibraryRequireMutant(test *testing.T) {
	test.Parallel()
	nodeLibraryRequireMutant(test)
}

func nodeLibraryRequireMutant(test testing.TB) string {
	test.Helper()
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	return build_cache.GoTestMutated(
		test,
		"",
		"node-library-require.test",
		"./go/compiler/load",
		nil,
		[]build_cache.Mutation{{
			File:   "go/compiler/load/node_library.go",
			Before: "case ast.KindCallExpression:",
			After:  "case ast.KindUnknown:",
		}},
	)
}

func TestNodeLibraryRequireMutant(test *testing.T) {
	test.Parallel()
	// Run the declared product with its require branch disabled. The independent
	// checker fixture must fail with TS2591.
	binary := nodeLibraryRequireMutant(test)
	command := exec.CommandContext(
		test.Context(),
		binary,
		append(
			[]string{"-test.run=^TestNodeLibraryLazyRequire$", "-test.count=1", "-test.v"},
			test_deadline.ChildTimeout(test)...,
		)...,
	)
	teardownContext := test_deadline.Context(test)
	stdout, stderr, captureError := child_guard.Capture(teardownContext, command)
	output := append(stdout, stderr...)
	// A child the teardown killed caught nothing, whatever it wrote before.
	if teardownContext.Err() != nil ||
		captureError == nil ||
		!strings.Contains(string(output), "TS2591") ||
		!strings.Contains(string(output), "FAIL: TestNodeLibraryLazyRequire") {
		test.Fatalf("require mutant must fail the real checker with TS2591: %v\n%s", captureError, output)
	}
}

// recordreplay's declaration (#b7phwab) rides only the Node prelude: a program with no Node types still can't name
// NodeJS (TS2503, the promise of go/progress/drivers/parser/native-nodejs-process-type.a), and a Node program reads
// process.recordreplay typed unknown. Mutants: prelude_node.d.ts's namespace moved into prelude.d.ts, and the plain
// row loads; the namespace dropped from prelude_node.d.ts, and the Node row fails with TS2339.
func TestNodeProcessAugmentationRidesOnlyTheNodePrelude(test *testing.T) {
	test.Parallel()
	for name, text := range map[string]string{"prelude.d.ts": prelude, "prelude_console.d.ts": preludeConsole} {
		if strings.Contains(text, "namespace NodeJS") {
			test.Fatalf("%s declares NodeJS, so a program without Node types can name NodeJS.Process", name)
		}
	}
	if !strings.Contains(preludeNode, "namespace NodeJS") || !strings.Contains(preludeNode, "recordreplay?: unknown;") {
		test.Fatalf("the Node prelude doesn't carry recordreplay's declaration: %q", preludeNode)
	}
	_, nodeSourceError := nodeSource(
		test,
		"declare const process: NodeJS.Process | undefined;\nconsole.log(\"loaded\");\n",
	)
	if nodeSourceError == nil || !strings.Contains(nodeSourceError.Error(), "TS2503") {
		test.Fatalf("a program without Node types named NodeJS.Process: want TS2503, got %v", nodeSourceError)
	}
	if _, nodeSourceError := nodeSource(
		test,
		"import 'node:process';\nconst value: unknown = process.recordreplay;\nconsole.log(typeof value);\n",
	); nodeSourceError != nil {
		test.Fatalf("a Node program can't read process.recordreplay: %v", nodeSourceError)
	}
}

// A Node program has Node's console and never the standalone one, whatever the standalone one's signatures: here they
// take string | null | undefined, and Node's console.log(true) and console.error('a', 'b') still check. Mutant: Load
// rooting the standalone console beside the Node one, and the two consoles collide (TS2451).
// Not parallel: replaces the package's standalone console, which loader calls read.
func TestNodeLibraryNullablePrelude(test *testing.T) {
	original := preludeConsole
	test.Cleanup(func() { preludeConsole = original })
	preludeConsole = strings.ReplaceAll(preludeConsole, "message: string", "message: string | null | undefined")
	if preludeConsole == original {
		test.Fatal("the standalone console has no message: string signature to widen")
	}
	if _, nodeSourceError := nodeSource(
		test,
		`import 'node:process'; console.log(true); console.log(undefined); console.error('a','b');`,
	); nodeSourceError != nil {
		test.Fatal(nodeSourceError)
	}
}
