package load

import (
	"context"
	"errors"
	"github.com/system-inc/adamic/go/internal/platform"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs"
)

// An apple/ module written in Adamic is found wherever the resolver looks for it, and every place
// it's found is one real path, so two directories importing it import one module.
func TestAppleImplementationsAreOneModuleWhereverTheyreFound(test *testing.T) {
	test.Parallel()
	fs := &appleFileSystem{FS: osvfs.FS()}
	near := tspath.RootedFilePathFromAbsolute("/work/app/node_modules/apple/swiftui/state.ts")
	far := tspath.RootedFilePathFromAbsolute("/node_modules/apple/swiftui/state.ts")
	for _, path := range []tspath.RootedFilePath{near, far} {
		if !fs.FileExists(path) {
			test.Fatalf("%s isn't found", path)
		}
		if source, found := fs.ReadFile(path); !found || source == "" {
			test.Fatalf("%s has no source", path)
		}
	}
	if fs.Realpath(near.AsPath()) != fs.Realpath(far.AsPath()) {
		test.Fatalf("one module, two real paths: %s and %s", fs.Realpath(near.AsPath()), fs.Realpath(far.AsPath()))
	}
	if fs.FileExists("/work/app/node_modules/apple/swiftui/missing.ts") {
		test.Fatal("a module with no embedded source is found")
	}
	if fs.FileExists("/work/app/node_modules/apple/appkit/window.ts") {
		test.Fatal("a binding file (declarations) is served as an implementation")
	}
}

// A program imports State from two directories and gets the one class: it loads, and the checker
// sees one declaration of State.
func TestAProgramImportsAnAppleImplementation(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	if createDirectoryError := os.MkdirAll(filepath.Join(directory, "deeper"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	files := map[string]string{
		"deeper/other.a": "import { State } from 'apple/swiftui/state';\nexport const shared = new State<string>('far');\n",
		"main.a":         "import { State } from 'apple/swiftui/state';\nimport { shared } from './deeper/other.a';\nconst local: State<string> = shared;\nlocal.set('near');\nconsole.log(local.value);\n",
	}
	for name, source := range files {
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	program, loadError := Load([]string{filepath.Join(directory, "main.a")})
	if loadError != nil {
		test.Fatal(loadError)
	}
	states := 0
	for _, sourceFile := range program.compiler.GetSourceFiles() {
		if filepath.Base(sourceFile.FileName().AsString()) == "state.ts" {
			states++
		}
	}
	if states != 1 {
		test.Fatalf("State's module was loaded %d times", states)
	}
}

// A module of a generated framework may have an embedded addition beside it, merged into it:
// Data's utf8Text, a convenience the generator can't write, on the Data the generator wrote.
// Not parallel: it sets ADAMIC_APPLE_BINDINGS, which the loader reads on every call.
func TestAGeneratedModuleTakesItsEmbeddedAddition(test *testing.T) {
	directory := test.TempDir()
	if createDirectoryError := os.MkdirAll(
		filepath.Join(directory, "bindings", "foundation"),
		0o755,
	); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	generated := "declare module 'apple/foundation/data' {\n\t/**\n\t * NSData\n\t * @objc class NSData\n\t */\n\texport class Data {\n\t\tprivate constructor();\n\t}\n}\n"
	if writeError := os.WriteFile(
		filepath.Join(directory, "bindings", "foundation", "data.d.ts"),
		[]byte(generated),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	test.Setenv(AppleBindingsVariable, filepath.Join(directory, "bindings"))
	source := "import type { Data } from 'apple/foundation/data';\nexport function text(data: Data): string {\n\treturn data.utf8Text() ?? 'not UTF-8';\n}\n"
	if writeError := os.WriteFile(filepath.Join(directory, "main.a"), []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := Load([]string{filepath.Join(directory, "main.a")})
	if loadError != nil {
		test.Fatal(loadError)
	}
	if diagnostics := program.diagnostics(context.Background()); len(diagnostics) != 0 {
		test.Fatalf("the addition didn't merge into the generated module:\n%s", strings.Join(diagnostics, "\n"))
	}
	served := []string{}
	for _, sourceFile := range program.compiler.GetSourceFiles() {
		if IsApple(sourceFile) {
			served = append(served, sourceFile.FileName().AsString())
		}
	}
	sort.Strings(served)
	if strings.Join(served, " ") != "/adamic-apple/foundation/data.addition.d.ts /adamic-apple/foundation/data.d.ts" {
		test.Fatalf("served %v", served)
	}
}

// Not parallel: Process environment is serial: this exercises the real generated-binding path.
func TestAppleMissingPlatformSurvivesLoad(test *testing.T) {
	if runtime.GOOS == "darwin" {
		test.Skip("Linux missing-platform control")
	}
	test.Setenv(AppleBindingsVariable, "")
	source := filepath.Join(test.TempDir(), "apple.a")
	if writeError := os.WriteFile(source, []byte("import 'apple/foundation';\n"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	_, loadError := Load([]string{source})
	var missing *platform.Missing
	if !errors.As(loadError, &missing) || missing.Platform != "darwin" {
		test.Fatalf("Load: expected PlatformMissing, got %v", loadError)
	}
}
