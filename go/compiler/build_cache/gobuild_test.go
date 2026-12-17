package build_cache

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// forgetInputs drops the requests this process keyed, for a test that changes the tree or go's environment under the
// process, which a unit never does.
func forgetInputs() {
	computedInputs.Range(func(identity, _ any) bool { computedInputs.Delete(identity); return true })
}

// GoBuild's key names every file the build compiles in this repository, the modules the build reaches and a cgo
// header reached through -I, and the product runs.
// Not parallel: points the build cache (ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG) and the store at this test
// through test.Setenv.
func TestGoBuildKeysWhatTheBuildCompilesAndRuns(test *testing.T) {
	_, log := cached(test)
	inputs, goInputsError := GoInputs("withc", "./go/compiler/build_cache/testdata/withc", nil, nil)
	if goInputsError != nil {
		test.Fatal(goInputsError)
	}
	for _, want := range []string{
		"go/compiler/build_cache/testdata/withc/main.go",
		"go/compiler/build_cache/testdata/include",
	} {
		if !slices.Contains(inputs.Files, want) {
			test.Fatalf("%s isn't in the key's files: %v", want, inputs.Files)
		}
	}
	if slices.Contains(inputs.Files, "go/compiler/build_cache/testdata/hello/main.go") {
		test.Fatalf("a package the build doesn't compile is in its key: %v", inputs.Files)
	}
	// The modules the build reaches key it by their entries, never go.mod and go.sum whole (#xywf356), and the graph
	// they're valued in holds a module the main module replaces with a directory of the tree, though the build compiles
	// none of it (#c2chyab). Mutant: the graph read without the replacements. Holds where the cohere submodule is
	// checked out.
	if inputs.Modules == nil || slices.Contains(inputs.Files, "go.mod") || slices.Contains(inputs.Files, "go.sum") {
		test.Fatalf("the key holds go.mod and go.sum whole, not its modules: %v, %+v", inputs.Files, inputs.Modules)
	}
	if root, repositoryRootError := repositoryRoot(); repositoryRootError == nil &&
		len(existing(filepath.Join(root, "libraries/cohere/libraries/typescript_shim/ast"), "go.mod")) == 1 {
		graph, filesError := module_graph.Files(treeFiles(root), inputs.Modules.Work, inputs.Modules.Module)
		if filesError != nil || !slices.Contains(graph, "libraries/cohere/libraries/typescript_shim/ast/go.mod") {
			test.Fatalf("a locally replaced module's go.mod isn't in the key's module graph: %q, %v", graph, filesError)
		}
	}
	if !slices.ContainsFunc(inputs.Flags, func(flag string) bool { return strings.HasPrefix(flag, "CGO_CFLAGS=") }) ||
		!slices.ContainsFunc(
			inputs.Toolchain,
			func(tool string) bool { return strings.HasPrefix(tool, "go version: ") },
		) {
		test.Fatalf("flags %v, toolchain %v", inputs.Flags, inputs.Toolchain)
	}
	// withc reaches testdata/include, outside its own directory, so the key names the package and that directory, and
	// the build lays a header into withc that moves with it (outsideHeaderPlan).
	want := outsideHeaders +
		`{"package":"go/compiler/build_cache/testdata/withc","includes":["go/compiler/build_cache/testdata/include"]}`
	if !slices.Contains(inputs.Flags, want) {
		test.Fatalf("the key doesn't name withc's header outside it, %s: %v", want, inputs.Flags)
	}
	binary := GoBuild(test, "withc", "./go/compiler/build_cache/testdata/withc", nil)
	// GoBuild built it with the reproducible flags, as its recorded inputs say.
	if described, readError := os.ReadFile(
		filepath.Dir(binary) + ".inputs",
	); readError != nil || !strings.Contains(string(described), "flag arguments -trimpath -ldflags=-buildid=") {
		test.Fatalf("the product's inputs: %q, %v", described, readError)
	}
	output, outputError := exec.Command(binary).Output()
	if outputError != nil || strings.TrimSpace(string(output)) != "hello from a header" {
		test.Fatalf("the product printed %q, %v", output, outputError)
	}
	// Built once: the second call is a hit.
	GoBuild(test, "withc", "./go/compiler/build_cache/testdata/withc", nil)
	if lines, readError := os.ReadFile(
		log,
	); readError != nil || strings.Count(string(lines), " miss ") != 1 || strings.Count(string(lines), " hit ") != 1 {
		test.Fatalf("census: %q, %v", lines, readError)
	}
}

// The arguments and the environment change the key; an -overlay, which reads files outside the repository, is refused.
// Not parallel: points the build cache (ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG) and the store at this test
// through test.Setenv.
func TestGoBuildKeysArgumentsAndEnvironment(test *testing.T) {
	cached(test)
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatal(repositoryRootError)
	}
	keyOf := func(arguments []string, environment ...string) string {
		test.Helper()
		inputs, goInputsError := GoInputs("hello", "./go/compiler/build_cache/testdata/hello", arguments, environment)
		if goInputsError != nil {
			test.Fatal(goInputsError)
		}
		return key(test, root, inputs)
	}
	plain := keyOf(nil)
	for name, other := range map[string]string{
		"an argument":     keyOf([]string{"-trimpath"}),
		"the environment": keyOf(nil, "CGO_CFLAGS=-O1 -fsanitize=address"),
		"the compiler":    keyOf(nil, "CC=/usr/bin/no-such-cc"),
	} {
		if other == plain {
			test.Fatalf("%s left the key %s", name, plain)
		}
	}
	// An -overlay whose files are all inside the repository is keyed by its map and their content, not by where the
	// overlay file itself sits (@system_adamic, Oct 9 04:57Z); one reading a file outside the repository is refused.
	overlay := func(replacement string) string {
		test.Helper()
		path := filepath.Join(test.TempDir(), "overlay.json")
		declared, marshalError := json.Marshal(map[string]map[string]string{"Replace": {
			filepath.Join(root, "go/compiler/build_cache/testdata/hello/main.go"): replacement}})
		if marshalError != nil {
			test.Fatal(marshalError)
		}
		if writeError := os.WriteFile(path, declared, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		return path
	}
	one := filepath.Join(root, "go/compiler/build_cache/testdata/overlay/one.go.txt")
	two := filepath.Join(root, "go/compiler/build_cache/testdata/overlay/two.go.txt")
	first, again, other := keyOf(
		[]string{"-overlay=" + overlay(one)},
	), keyOf([]string{"-overlay", overlay(one)}), keyOf([]string{"-overlay=" + overlay(two)})
	if first != again {
		test.Fatalf("the same overlay at two temporary paths keyed %s and %s", first, again)
	}
	if first == other || first == plain {
		test.Fatalf("a replacement's content didn't move the key: %s, %s, plain %s", first, other, plain)
	}
	// The replacement is an input file, hashed by content like any other, not just a name in the map.
	inputs, goInputsError := GoInputs(
		"hello",
		"./go/compiler/build_cache/testdata/hello",
		[]string{"-overlay=" + overlay(one)},
		nil,
	)
	if goInputsError != nil || !slices.Contains(inputs.Files, "go/compiler/build_cache/testdata/overlay/one.go.txt") {
		test.Fatalf("the overlay's replacement isn't among the key's files: %v %v", inputs.Files, goInputsError)
	}
	outside := filepath.Join(test.TempDir(), "main.go")
	if writeError := os.WriteFile(outside, []byte("package main\n\nfunc main() {}\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if _, goInputsError := GoInputs(
		"hello",
		"./go/compiler/build_cache/testdata/hello",
		[]string{"-overlay=" + overlay(outside)},
		nil,
	); goInputsError == nil ||
		!strings.Contains(goInputsError.Error(), "outside the repository") {
		test.Fatalf("an overlay reading a file outside the repository was keyed: %v", goInputsError)
	}
}

// A runner asks for the product Workshop built (#t37sw0f): the same tree checked out at two absolute paths, built with
// two -p shares (the core count each machine computes into `GOFLAGS`, and one passed as an argument) and pointed at by
// three workspace files (found in the tree, named in the tree, and one outside it using the same directory), keys
// byte-identically, and its recorded inputs are byte-identical too, so the key's equality is the inputs' and not an
// accident. A source byte, a build tag and the Go release each move it.
// Not parallel: changes the working directory (test.Chdir) and the environment (test.Setenv).
func TestGoBuildKeysTheSameTreeTheSameFromAnyMachine(test *testing.T) {
	cached(test)
	tree := map[string]string{
		"go.mod":        "module github.com/system-inc/adamic\n\ngo 1.21\n",
		"go.work":       "go 1.21\n\nuse .\n",
		"app/main.go":   "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"hello\", tagged) }\n",
		"app/plain.go":  "//go:build !fancy\n\npackage main\n\nconst tagged = \"plain\"\n",
		"app/fancy.go":  "//go:build fancy\n\npackage main\n\nconst tagged = \"fancy\"\n",
		"unrelated.txt": "read by nothing\n",
	}
	base := test.TempDir()
	checkout := func(path string) string {
		directory := filepath.Join(base, path)
		for name, content := range tree {
			write(test, directory, name, content)
		}
		return directory
	}
	workshop, runner := checkout("home/ahra/work/adamic"), checkout("srv/runner/7/elsewhere/adamic")
	outside := filepath.Join(base, "loom", "go.work")
	write(test, base, "loom/go.work", "go 1.21\n\nuse "+runner+"\n")
	type machine struct{ directory, workspace, flags string }
	keyed := func(on machine, arguments ...string) (string, string) {
		test.Helper()
		inRepository(test, on.directory)
		test.Setenv("GOWORK", on.workspace)
		test.Setenv("GOFLAGS", on.flags)
		inputs, goInputsError := GoInputs("app", "./app", reproducible(arguments), nil)
		if goInputsError != nil {
			test.Fatal(goInputsError)
		}
		root, repositoryRootError := repositoryRoot()
		if repositoryRootError != nil {
			test.Fatal(repositoryRootError)
		}
		return key(test, root, inputs), describe(root, inputs)
	}
	reference, described := keyed(
		machine{workshop, filepath.Join(workshop, "go.work"), "-buildvcs=false -trimpath -p=12"},
	)
	for name, other := range map[string]machine{
		"another checkout, its go.work found, another -p share first": {runner, "", "-p=3 -buildvcs=false -trimpath"},
		"another checkout, a workspace file outside it using it": {
			runner,
			outside,
			"-buildvcs=false -p=7 -trimpath",
		},
	} {
		if key, description := keyed(other); key != reference || description != described {
			test.Errorf(
				"%s keyed %s, Workshop %s; inputs\n%s\nagainst Workshop's\n%s",
				name,
				key,
				reference,
				description,
				described,
			)
		}
	}
	plain := machine{runner, "", "-buildvcs=false -trimpath"}
	if key, _ := keyed(plain, "-p", "4"); key != reference {
		test.Errorf("a -p 4 argument moved the key to %s from %s", key, reference)
	}
	if strings.Contains(described, base) || strings.Contains(described, "-p=") {
		test.Errorf("the recorded inputs name a machine:\n%s", described)
	}

	// What changes the product moves the key: a build tag, a source byte, the Go release.
	if key, _ := keyed(plain, "-tags=fancy"); key == reference {
		test.Error("-tags=fancy left the key the same")
	}
	write(test, runner, "app/main.go", strings.Replace(tree["app/main.go"], "hello", "howdy", 1))
	if key, _ := keyed(plain); key == reference {
		test.Error("a changed source byte left the key the same")
	}
	write(test, runner, "app/main.go", tree["app/main.go"])
	if key, _ := keyed(plain); key != reference {
		test.Fatalf("the source put back keyed %s, not %s", key, reference)
	}
	// Another release, as a go that reports go1.99.0 and otherwise is this one (the release keys twice: Tool's go
	// version and `GOTOOLCHAIN`'s selection, which is go env's `GOVERSION`). The key runs the go toolchain.Path finds,
	// a tools directory's before `PATH`'s, so the fake stands in a tools directory of the test's own.
	real, pathError := toolchain.Path("go")
	if pathError != nil {
		test.Fatal(pathError)
	}
	standIn := filepath.Join(test.TempDir(), "bin")
	if createDirectoryError := os.MkdirAll(standIn, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	fake := filepath.Join(standIn, "go")
	script := "#!/bin/sh\ncase \"$1\" in\nversion) echo 'go version go1.99.0 fake/arch'; exit 0 ;;\n" +
		"env) " +
		real +
		" \"$@\" | sed -E 's/\"GOVERSION\": \"[^\"]*\"/\"GOVERSION\": \"go1.99.0\"/'; exit 0 ;;\nesac\nexec " +
		real +
		" \"$@\"\n"
	if writeError := os.WriteFile(fake, []byte(script), 0o755); writeError != nil {
		test.Fatal(writeError)
	}
	test.Setenv("ADAMIC_TOOLS", filepath.Dir(standIn))
	forget := func() { tools.Range(func(name, _ any) bool { tools.Delete(name); return true }) }
	forget()
	test.Cleanup(forget)
	if key, description := keyed(
		plain,
	); key == reference || !strings.Contains(description, "GOTOOLCHAIN selects go1.99.0") {
		test.Errorf("another Go release keyed %s against %s:\n%s", key, reference, description)
	}
}

// GoBuild builds the same bytes from any checkout path, so a product another machine published audits clean: the cgo
// package, copied into two module directories at different paths and built with GoBuild's flags, is byte-identical.
func TestGoBuildIsReproducibleAcrossCheckoutPathsAndCommits(test *testing.T) {
	test.Parallel()
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatal(repositoryRootError)
	}
	var products [][]byte
	for _, name := range []string{"one", "elsewhere/two"} {
		module := filepath.Join(test.TempDir(), name)
		for _, file := range []string{"withc/main.go", "include/greeting.h"} {
			content, readError := os.ReadFile(filepath.Join(root, "go/compiler/build_cache/testdata", file))
			if readError != nil {
				test.Fatal(readError)
			}
			if createDirectoryError := os.MkdirAll(
				filepath.Join(module, filepath.Dir(file)),
				0o755,
			); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			if writeError := os.WriteFile(filepath.Join(module, file), content, 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
		if writeError := os.WriteFile(
			filepath.Join(module, "go.mod"),
			[]byte("module example.com/reproducible\n\ngo 1.21\n"),
			0o644,
		); writeError != nil {
			test.Fatal(writeError)
		}
		// Each checkout is its own repository at its own commit, as two gate trees are: Go stamps a binary built in a
		// repository with the commit unless -buildvcs=false.
		for _, git := range [][]string{
			{"init", "-q"},
			{"add", "."},
			{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "commit " + name},
		} {
			if output, combinedOutputError := toolchain.GitCommand(
				append([]string{"-C", module}, git...)...,
			).CombinedOutput(); combinedOutputError != nil {
				test.Fatalf("git %v: %v\n%s", git, combinedOutputError, output)
			}
		}
		command := toolchain.CommandIn(
			module,
			"go",
			append(append([]string{"build"}, reproducible(nil)...), "-o", filepath.Join(module, "out"), "./withc")...,
		)
		command.Env = append(command.Env, "GOWORK=off", "GOFLAGS=")
		if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
			test.Fatalf("%v\n%s", combinedOutputError, output)
		}
		content, readError := os.ReadFile(filepath.Join(module, "out"))
		if readError != nil {
			test.Fatal(readError)
		}
		products = append(products, content)
	}
	// On macOS the system linker may write a different LC_UUID for the same objects (#cchsq45): identical accepts and
	// logs a difference confined to it and the code signature there, and nowhere else.
	if !identical(test, "two checkout paths at two commits", products[0], products[1]) {
		test.Fatalf(
			"two checkout paths at two commits built %x and %x",
			sha256.Sum256(products[0]),
			sha256.Sum256(products[1]),
		)
	}
	arguments := reproducible([]string{"-buildmode=c-archive"})
	if !slices.Equal(
		arguments,
		[]string{"-trimpath", "-ldflags=-buildid=", "-buildvcs=false", "-buildmode=c-archive"},
	) {
		test.Fatalf("arguments %v", arguments)
	}
	defer func() {
		if recover() == nil {
			test.Fatal("a caller's own -ldflags was accepted")
		}
	}()
	reproducible([]string{"-ldflags=-s"})
}

// A Go oracle a product test builds by hand, go test -c over a module with a harness its overlay lays in (css's
// css-printer-oracle), is the same bytes from any checkout path with ReproducibleGoFlags, and isn't without them, so
// the flags are what makes it so (#j8wf2w4: every hand-rolled oracle held its checkout's path). `GOENV=off` keeps a
// machine's own go env file, which may set -trimpath itself (Kirk's Mac does), out of both builds.
func TestAHandBuiltOracleIsTheSameFromAnyCheckoutPathOnlyWithTheReproducibleFlags(test *testing.T) {
	test.Parallel()
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatal(repositoryRootError)
	}
	build := func(flags []string) [][]byte {
		var products [][]byte
		for _, name := range []string{"one", "elsewhere/two"} {
			module := filepath.Join(test.TempDir(), name)
			for _, file := range []string{
				"module/go.mod",
				"module/greet/greet.go",
				"module/greet/greet_test.go",
				"module-side/side_test.go.txt",
			} {
				content, readError := os.ReadFile(filepath.Join(root, "go/compiler/build_cache/testdata", file))
				if readError != nil {
					test.Fatal(readError)
				}
				if createDirectoryError := os.MkdirAll(
					filepath.Join(module, filepath.Dir(file)),
					0o755,
				); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
				if writeError := os.WriteFile(filepath.Join(module, file), content, 0o644); writeError != nil {
					test.Fatal(writeError)
				}
			}
			overlay := filepath.Join(module, "overlay.json")
			declared, marshalError := json.Marshal(map[string]map[string]string{"Replace": {filepath.Join(
				module,
				"module/greet/adamic_side_test.go",
			): filepath.Join(module, "module-side/side_test.go.txt")}})
			if marshalError != nil {
				test.Fatal(marshalError)
			}
			if writeError := os.WriteFile(overlay, declared, 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			command := toolchain.CommandIn(filepath.Join(module, "module"), "go", append(append(
				append([]string{"test"}, flags...),
				"-c",
				"-overlay="+overlay,
				"-o",
				filepath.Join(module, "oracle"),
			), "./greet")...)
			command.Env = append(command.Env, "GOENV=off", "GOWORK=off", "GOFLAGS=")
			if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
				test.Fatalf("%v\n%s", combinedOutputError, output)
			}
			content, readError := os.ReadFile(filepath.Join(module, "oracle"))
			if readError != nil {
				test.Fatal(readError)
			}
			products = append(products, content)
		}
		return products
	}
	if products := build(
		ReproducibleGoFlags(),
	); !identical(test, "a hand-built oracle at two checkout paths", products[0], products[1]) {
		test.Fatalf(
			"a hand-built oracle at two checkout paths built %x and %x",
			sha256.Sum256(products[0]),
			sha256.Sum256(products[1]),
		)
	}
	if products := build(nil); bytes.Equal(products[0], products[1]) {
		test.Fatal(
			"without the reproducible flags, the oracle at two checkout paths was the same bytes: this test can't tell the flags did it",
		)
	}
}

// GoTest builds a module's test binary as a product, in the module's own directory, with a harness the overlay adds
// (as a port lays its Go oracle over cohere). Its key names the package's test files, the module's go.mod and the
// harness's content, never the harness's virtual path, which isn't on disk; the binary runs the harness; and a second
// ask is a hit.
// Not parallel: points the build cache (ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG) and the store at this test
// through test.Setenv.
func TestGoTestKeysAModulesTestBinary(test *testing.T) {
	_, log := cached(test)
	forgetInputs()
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatal(repositoryRootError)
	}
	module := "go/compiler/build_cache/testdata/module"
	virtual := filepath.Join(root, module, "greet/adamic_side_test.go")
	side := filepath.Join(root, "go/compiler/build_cache/testdata/module-side/side_test.go.txt")
	overlay := filepath.Join(test.TempDir(), "overlay.json")
	declared, marshalError := json.Marshal(map[string]map[string]string{"Replace": {virtual: side}})
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	if writeError := os.WriteFile(overlay, declared, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	request := goRequest{
		verb:        "test -c",
		module:      module,
		output:      "greet.test",
		packagePath: "./greet",
		arguments:   reproducible([]string{"-overlay=" + overlay}),
		environment: []string{"GOWORK=off"},
	}
	inputs, inputsError := request.inputs()
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	for _, want := range []string{
		module + "/greet/greet.go",
		module + "/greet/greet_test.go",
		"go/compiler/build_cache/testdata/module-side/side_test.go.txt",
	} {
		if !slices.Contains(inputs.Files, want) {
			test.Fatalf("%s isn't in the key's files: %v", want, inputs.Files)
		}
	}
	// Its modules are the module's own, by their entries (#xywf356): the graph of the module, under `GOWORK=off`,
	// whose entry the key hashes holds the module's go.mod, its module and go lines, so either moved moves the key, as
	// the go.mod among its files did.
	if inputs.Modules == nil || inputs.Modules.Work || inputs.Modules.Module != module {
		test.Fatalf("the test binary's modules are %+v, not the module's own graph", inputs.Modules)
	}
	entries, moduleEntriesError := moduleEntries(root, *inputs.Modules)
	if want := module + "/go.mod\n\tmodule example.com/buildcache/module\n\tgo 1.21"; moduleEntriesError != nil ||
		!strings.Contains(entries.Graph.Value, want) {
		test.Fatalf("the module graph's entry %q (%v) doesn't hold %q", entries.Graph.Value, moduleEntriesError, want)
	}
	if slices.Contains(inputs.Files, module+"/greet/adamic_side_test.go") {
		test.Fatalf("the harness's virtual path, which isn't on disk, is keyed as a file: %v", inputs.Files)
	}
	binary := GoTest(test, module, "greet.test", "./greet", []string{"-overlay=" + overlay}, "GOWORK=off")
	output, outputError := exec.Command(binary, "-test.run=^TestSide$", "-test.v").Output()
	if outputError != nil || !strings.Contains(string(output), "side says hello") {
		test.Fatalf("the test binary ran %q, %v", output, outputError)
	}
	GoTest(test, module, "greet.test", "./greet", []string{"-overlay=" + overlay}, "GOWORK=off")
	if lines, readError := os.ReadFile(
		log,
	); readError != nil || strings.Count(string(lines), " miss ") != 1 || strings.Count(string(lines), " hit ") != 1 {
		test.Fatalf("census: %q, %v", lines, readError)
	}
	// Without the harness it's another test binary.
	plain, inputsError := goRequest{
		verb:        "test -c",
		module:      module,
		output:      "greet.test",
		packagePath: "./greet",
		arguments:   reproducible(nil),
		environment: []string{"GOWORK=off"},
	}.inputs()
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	if key(test, root, plain) == key(test, root, inputs) {
		test.Fatal("the harness left the key as it was")
	}
}

// A go product's plan holds its request's -overlay as the map it declares, never the file (#mmpt615, Mentat's M1): the
// test writes the file before the build, in a directory of its own, and run writes its own overlay inside the window,
// so go reads no file of the test's there that the window would count as an input. Two plans of one request are the
// same, so the plan is a function of the request and what its key holds. Mutant: the request's -overlay kept among the
// plan's arguments.
func TestAGoRequestsOverlayIsItsPlansMap(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	overlay := filepath.Join(test.TempDir(), "overlay.json")
	replacement := filepath.Join(root, "go/compiler/build_cache/testdata/module/greet/greet.go")
	if writeError := os.WriteFile(
		overlay,
		[]byte(`{"Replace":{"greet/extra.go":"`+replacement+`"}}`),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	request := goRequest{
		verb:        "test -c",
		module:      "go/compiler/build_cache/testdata/module",
		output:      "greet.test",
		packagePath: "./greet",
	}
	for _, arguments := range [][]string{{"-overlay=" + overlay}, {"-trimpath", "-overlay", overlay}} {
		request.arguments = arguments
		parts, plannedError := request.planned(root, Inputs{})
		if plannedError != nil {
			test.Fatalf("arguments %q: %v", arguments, plannedError)
		}
		if slices.ContainsFunc(
			parts.command.Arguments,
			func(argument string) bool { return strings.HasPrefix(argument, "-overlay") || argument == overlay },
		) {
			test.Errorf(
				"arguments %q: the plan runs go with the test's overlay file: %q",
				arguments,
				parts.command.Arguments,
			)
		}
		if want := map[string]string{"greet/extra.go": replacement}; !maps.Equal(parts.replace, want) {
			test.Errorf("arguments %q: the plan's overlay is %q, want %q", arguments, parts.replace, want)
		}
		if again := request.plan(root, Inputs{}); !reflect.DeepEqual(request.plan(root, Inputs{}), again) {
			test.Errorf(
				"arguments %q: two plans of one request differ:\n%+v\n%+v",
				arguments,
				request.plan(root, Inputs{}),
				again,
			)
		}
	}
	request.arguments = []string{"-trimpath"}
	if parts, plannedError := request.planned(root, Inputs{}); plannedError != nil || parts.replace != nil {
		test.Errorf("a request without an overlay plans %q, %v", parts.replace, plannedError)
	}
}

// A process keys a request once, and a planner's index keys it with no go at all (#pc0jvv4): what a tree build records
// (ADAMIC_BUILD_INPUTS_RECORD) a unit reads (ADAMIC_BUILD_INPUTS), and with neither it keys with go as before.
// Not parallel: points the build cache and the store at this test, and `PATH` and ADAMIC_TOOLS, through test.Setenv.
func TestARequestIsKeyedOnceAndCanBeKeyedAhead(test *testing.T) {
	cached(test)
	forgetInputs()
	record := filepath.Join(test.TempDir(), "inputs.jsonl")
	test.Setenv("ADAMIC_BUILD_INPUTS_RECORD", record)
	first, goInputsError := GoInputs("hello", "./go/compiler/build_cache/testdata/hello", nil, nil)
	if goInputsError != nil {
		test.Fatal(goInputsError)
	}
	if again, goInputsError := GoInputs(
		"hello",
		"./go/compiler/build_cache/testdata/hello",
		nil,
		nil,
	); goInputsError != nil || !slices.Equal(again.Files, first.Files) {
		test.Fatalf("asked again: %v, %v", again, goInputsError)
	}
	if lines, readError := os.ReadFile(record); readError != nil || strings.Count(string(lines), "\n") != 1 {
		test.Fatalf(
			"a request keyed twice in one process was recorded %d times, %v",
			strings.Count(string(lines), "\n"),
			readError,
		)
	}
	test.Setenv("ADAMIC_BUILD_INPUTS_RECORD", "")
	forgetInputs()
	// No go anywhere toolchain.Path looks: no tools directory, and nothing on `PATH`.
	test.Setenv("ADAMIC_TOOLS", "")
	test.Setenv("PATH", test.TempDir())
	if _, goInputsError := GoInputs(
		"hello",
		"./go/compiler/build_cache/testdata/hello",
		nil,
		nil,
	); goInputsError == nil {
		test.Fatal("keyed with no go and no index")
	}
	test.Setenv("ADAMIC_BUILD_INPUTS", record)
	ahead, goInputsError := GoInputs("hello", "./go/compiler/build_cache/testdata/hello", nil, nil)
	if goInputsError != nil {
		test.Fatalf("the index didn't key the request: %v", goInputsError)
	}
	if !slices.Equal(ahead.Files, first.Files) || !slices.Equal(ahead.Flags, first.Flags) || ahead.Name != first.Name {
		test.Fatalf("the index keyed %+v, go keyed %+v", ahead, first)
	}
}

// A test binary keys the same from two checkouts of one tree at different paths, as GoBuild's do: the module, its
// test file and the harness laid over it, with the overlay file at another temporary path in each.
// Not parallel: changes the working directory (test.Chdir) and the environment (test.Setenv).
func TestGoTestKeysTheSameTreeTheSameFromAnyPath(test *testing.T) {
	cached(test)
	tree := map[string]string{
		"go.mod":                       "module github.com/system-inc/adamic\n\ngo 1.21\n",
		"cohere/go.mod":                "module example.com/cohere\n\ngo 1.21\n",
		"cohere/format/format.go":      "package format\n\nfunc Format(s string) string { return \"[\" + s + \"]\" }\n",
		"cohere/format/format_test.go": "package format\n\nimport \"testing\"\n\nfunc TestFormat(t *testing.T) { _ = Format(\"x\") }\n",
		"port/side_test.go.txt":        "package format\n\nimport \"testing\"\n\nfunc TestSide(t *testing.T) { t.Log(Format(\"side\")) }\n",
	}
	keyed := func(directory string) (string, Inputs) {
		test.Helper()
		for name, content := range tree {
			write(test, directory, name, content)
		}
		inRepository(test, directory)
		overlay := filepath.Join(test.TempDir(), "overlay.json")
		declared, marshalError := json.Marshal(map[string]map[string]string{"Replace": {
			filepath.Join(
				directory,
				"cohere/format/adamic_side_test.go",
			): filepath.Join(directory, "port/side_test.go.txt")}})
		if marshalError != nil {
			test.Fatal(marshalError)
		}
		if writeError := os.WriteFile(overlay, declared, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		inputs, inputsError := goRequest{
			verb:        "test -c",
			module:      "cohere",
			output:      "format.test",
			packagePath: "./format",
			arguments:   reproducible([]string{"-overlay=" + overlay}),
			environment: []string{"GOWORK=off"},
		}.inputs()
		if inputsError != nil {
			test.Fatal(inputsError)
		}
		return key(test, directory, inputs), inputs
	}
	base := test.TempDir()
	one, first := keyed(filepath.Join(base, "work", "adamic"))
	two, second := keyed(filepath.Join(base, "elsewhere", "srv", "7", "adamic"))
	if one != two {
		test.Fatalf("one tree at two paths keyed %s and %s:\n%+v\n%+v", one, two, first, second)
	}
	if !slices.Contains(first.Files, "cohere/format/format_test.go") ||
		!slices.Contains(first.Files, "port/side_test.go.txt") {
		test.Fatalf("the key's files: %v", first.Files)
	}
}

// GoBuildIn builds in a module of its own a main its overlay synthesizes, which isn't on disk: keyed through the
// overlay, it runs, and its name differs from a root build's.
// Not parallel: points the build cache (ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG) and the store at this test
// through test.Setenv.
func TestGoBuildInBuildsASynthesizedMainInAModule(test *testing.T) {
	cached(test)
	forgetInputs()
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatal(repositoryRootError)
	}
	module := "go/compiler/build_cache/testdata/module"
	virtual := filepath.Join(root, module, "cmd/greeter/main.go")
	overlay := filepath.Join(test.TempDir(), "overlay.json")
	declared, marshalError := json.Marshal(map[string]map[string]string{
		"Replace": {virtual: filepath.Join(root, "go/compiler/build_cache/testdata/module-side/main.go.txt")},
	})
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	if writeError := os.WriteFile(overlay, declared, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	binary := GoBuildIn(test, module, "greeter", virtual, []string{"-overlay=" + overlay}, "GOWORK=off")
	output, outputError := exec.Command(binary).Output()
	if outputError != nil || strings.TrimSpace(string(output)) != "synthesized hello" {
		test.Fatalf("the synthesized main printed %q, %v", output, outputError)
	}
	inputs, inputsError := goRequest{
		verb:        "build",
		module:      module,
		output:      "greeter",
		packagePath: virtual,
		arguments:   reproducible([]string{"-overlay=" + overlay}),
		environment: []string{"GOWORK=off"},
	}.inputs()
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	if !strings.HasPrefix(inputs.Name, "go build "+module+" ") ||
		!slices.Contains(inputs.Files, module+"/greet/greet.go") ||
		slices.Contains(inputs.Files, module+"/cmd/greeter/main.go") {
		test.Fatalf("name %q, files %v", inputs.Name, inputs.Files)
	}
}

// A mutation is planted into the product and keyed by what it plants (#ebc67r2): into a package's source or into an
// overlay's replacement, never into the tree. The binary runs the mutant, the unmutated product is another, a changed
// after-string is another again, the same mutation asked twice is a hit, and a mutation that would plant nothing or
// plant into a file the build doesn't read is refused.
// Not parallel: points the build cache (ADAMIC_BUILD_CACHE_DIR, ADAMIC_BUILD_LOG) and the store at this test
// through test.Setenv.
func TestGoTestMutatedPlantsAndKeysEachMutation(test *testing.T) {
	_, log := cached(test)
	forgetInputs()
	root, repositoryRootError := repositoryRoot()
	if repositoryRootError != nil {
		test.Fatal(repositoryRootError)
	}
	module := "go/compiler/build_cache/testdata/module"
	source := module + "/greet/greet.go"
	before, readError := os.ReadFile(filepath.Join(root, source))
	if readError != nil {
		test.Fatal(readError)
	}
	sideFile := "go/compiler/build_cache/testdata/module-side/side_test.go.txt"
	overlay := filepath.Join(test.TempDir(), "overlay.json")
	declared, marshalError := json.Marshal(map[string]map[string]string{
		"Replace": {filepath.Join(root, module, "greet/adamic_side_test.go"): filepath.Join(root, sideFile)},
	})
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	if writeError := os.WriteFile(overlay, declared, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	arguments := []string{"-overlay=" + overlay}
	run := func(binary, name string) string {
		output, combinedOutputError := exec.Command(binary, "-test.run=^"+name+"$", "-test.v").CombinedOutput()
		// A test that fails exits nonzero, which a mutant's does by design: only a binary that never ran is an error.
		var exit *exec.ExitError
		if combinedOutputError != nil && !errors.As(combinedOutputError, &exit) {
			test.Fatalf("running %s: %v", binary, combinedOutputError)
		}
		return string(output)
	}
	howdy := []Mutation{{File: source, Before: `return "hello"`, After: `return "howdy"`}}
	mutant := GoTestMutated(test, module, "greet.test", "./greet", arguments, howdy, "GOWORK=off")
	if output := run(mutant, "TestGreeting"); !strings.Contains(output, "FAIL") || !strings.Contains(output, "howdy") {
		test.Fatalf("the mutant's TestGreeting ran %q, want it failing on howdy", output)
	}
	if output := run(mutant, "TestSide"); !strings.Contains(output, "side says howdy") {
		test.Fatalf("the mutant's harness ran %q", output)
	}
	if after, readError := os.ReadFile(
		filepath.Join(root, source),
	); readError != nil || string(after) != string(before) {
		test.Fatalf("planting a mutation changed the tree: %v", readError)
	}
	if output := run(
		GoTest(test, module, "greet.test", "./greet", arguments, "GOWORK=off"),
		"TestGreeting",
	); !strings.Contains(output, "PASS") {
		test.Fatalf("the unmutated TestGreeting ran %q", output)
	}
	said := []Mutation{{File: sideFile, Before: `"side says"`, After: `"side said"`}}
	if output := run(
		GoTestMutated(test, module, "greet.test", "./greet", arguments, said, "GOWORK=off"),
		"TestSide",
	); !strings.Contains(output, "side said hello") {
		test.Fatalf("a mutated overlay replacement ran %q", output)
	}
	GoTestMutated(test, module, "greet.test", "./greet", arguments, howdy, "GOWORK=off")
	if lines, readError := os.ReadFile(
		log,
	); readError != nil || strings.Count(string(lines), " miss ") != 3 || strings.Count(string(lines), " hit ") != 1 {
		test.Fatalf("census: %q, %v", lines, readError)
	}

	keyed := func(mutations []Mutation) (Inputs, error) {
		return goRequest{
			verb:        "test -c",
			module:      module,
			output:      "greet.test",
			packagePath: "./greet",
			arguments:   reproducible(arguments),
			mutations:   mutations,
			environment: []string{"GOWORK=off"},
		}.inputs()
	}
	keyOf := func(mutations []Mutation) string {
		test.Helper()
		inputs, keyedError := keyed(mutations)
		if keyedError != nil {
			test.Fatal(keyedError)
		}
		return key(test, root, inputs)
	}
	hiya := []Mutation{{File: source, Before: `return "hello"`, After: `return "hiya"`}}
	if keyOf(howdy) == keyOf(hiya) {
		test.Fatal("a changed after-string left the key as it was")
	}
	if keyOf(howdy) == keyOf(nil) {
		test.Fatal("the mutation left the key as it was")
	}
	for _, refused := range [][]Mutation{
		{{File: source, Before: `return "goodbye"`, After: `return "x"`}},
		{{File: source, Before: "", After: "x"}},
		{{File: "go/compiler/build_cache/testdata/hello/main.go", Before: "hello", After: "x"}},
	} {
		if _, keyedError := keyed(refused); keyedError == nil {
			test.Errorf("%+v was keyed, want it refused", refused)
		}
	}
}

// GoExports' product is the same at every commit that changes nothing it compiles and from any Go cache. A main
// package's export data is stamped with the commit unless -buildvcs=false (landable-8, go/compiler/ir: 4 of 335 files
// moved at each commit under an unmoved key), and a test main's names the file go generated for it in its cache, which
// -trimpath doesn't rewrite (#dhm3wav: Workshop's and Adam's caches gave 4 archives two sizes), so a test main keeps no
// export data. Built uncached here at two commits a note apart, each with its own Go cache at a path of another
// length. Mutants: GoExports' go list without -buildvcs=false; a test main's export data kept.
// Not parallel: inRepository changes the working directory and repositoryRoot.
func TestGoExportsAreTheSameAtEveryCommitAndFromEveryGoCache(test *testing.T) {
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	write(test, root, "go.mod", "module github.com/system-inc/adamic\n\ngo 1.22\n")
	write(test, root, "tool/main.go", "package main\n\nfunc main() {}\n")
	write(test, root, "tool/main_test.go", "package main\n\nimport \"testing\"\n\nfunc TestNothing(t *testing.T) {}\n")
	write(test, root, "notes.txt", "one\n")
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "one")
	inRepository(test, root)
	cached(test)
	test.Setenv("ADAMIC_BUILD_CACHE", "off")
	// GoExports itself, whatever the environment a gate gives it.
	test.Setenv("GOFLAGS", "")
	caches := test.TempDir()
	product := func(goCache string) map[string][]byte {
		test.Helper()
		test.Setenv("GOCACHE", filepath.Join(caches, goCache))
		directory := GoExports(test, "./tool")
		files := map[string][]byte{}
		walkError := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, pathError error) error {
			if pathError != nil || entry.IsDir() {
				return pathError
			}
			content, readError := os.ReadFile(path)
			files[mustRelative(directory, path)] = content
			return readError
		})
		if walkError != nil {
			test.Fatal(walkError)
		}
		var listing []ListedPackage
		if decodeError := json.Unmarshal(files["listing.json"], &listing); decodeError != nil {
			test.Fatal(decodeError)
		}
		mains := 0
		for _, listed := range listing {
			if listed.ImportPath == "github.com/system-inc/adamic/tool" && listed.Export == "" {
				test.Fatalf("the listing holds no export data for the tool itself: %s", files["listing.json"])
			}
			if listed.ImportPath == "github.com/system-inc/adamic/tool.test" {
				mains++
				if listed.Export != "" {
					test.Fatalf("the test main keeps export data, %s", listed.Export)
				}
			}
		}
		if mains != 1 {
			test.Fatalf("the listing holds %d test mains, want 1: %s", mains, files["listing.json"])
		}
		return files
	}
	first := product("a")
	write(test, root, "notes.txt", "two\n")
	gitIn(test, root, "commit", "-q", "-am", "two")
	second := product("another-go-cache")
	if len(first) != len(second) {
		test.Fatalf("the product holds %d files at one commit and Go cache, %d at the other", len(first), len(second))
	}
	for name, content := range first {
		if !bytes.Equal(content, second[name]) {
			test.Errorf("%s differs between two commits and Go caches that change nothing it compiles", name)
		}
	}
}

// GoDirectExports keeps the named package, its tests and what they import directly, never the rest of -deps, while
// GoExports keeps all of it (#mtvmz1w), and the two never share a key. tool imports lib/b, whose signature returns
// lib/c's type, and tool's test imports lib/d; a commit then moves the test's import to lib/c, which the next product
// lists. Mutants that each fail it: GoDirectExports keeping all of -deps; a test file's import dropped;
// GoDirectExports' verb GoExports' own, so one product would answer both; its key reading no test variant, so the old
// product answers.
// Not parallel: inRepository changes the working directory and repositoryRoot.
func TestGoDirectExportsKeepOnlyWhatTheNamedPackagesImport(test *testing.T) {
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	write(test, root, "go.mod", "module github.com/system-inc/adamic\n\ngo 1.22\n")
	write(test, root, "lib/c/c.go", "package c\n\ntype T struct{ Field int }\n")
	write(
		test,
		root,
		"lib/b/b.go",
		"package b\n\nimport \"github.com/system-inc/adamic/lib/c\"\n\nfunc F() c.T { return c.T{} }\n",
	)
	write(test, root, "lib/d/d.go", "package d\n\nconst D = 1\n")
	write(
		test,
		root,
		"tool/main.go",
		"package main\n\nimport \"github.com/system-inc/adamic/lib/b\"\n\nfunc main() { _ = b.F().Field }\n",
	)
	write(
		test,
		root,
		"tool/main_test.go",
		"package main\n\nimport (\n\t\"testing\"\n\n\t\"github.com/system-inc/adamic/lib/d\"\n)\n\nfunc TestNothing(t *testing.T) { _ = d.D }\n",
	)
	gitIn(test, root, "init", "-q")
	gitIn(test, root, "add", ".")
	gitIn(test, root, "commit", "-q", "-m", "one")
	inRepository(test, root)
	cached(test)
	test.Setenv("GOFLAGS", "")
	listed := func(directory string) []string {
		test.Helper()
		content, readError := os.ReadFile(filepath.Join(directory, "listing.json"))
		if readError != nil {
			test.Fatal(readError)
		}
		var listing []ListedPackage
		if decodeError := json.Unmarshal(content, &listing); decodeError != nil {
			test.Fatal(decodeError)
		}
		paths := []string{}
		for _, one := range listing {
			paths = append(paths, strings.TrimPrefix(one.ImportPath, "github.com/system-inc/adamic/"))
		}
		return paths
	}
	direct, whole := GoDirectExports(test, "./tool"), GoExports(test, "./tool")
	if direct == whole {
		test.Fatalf("GoDirectExports and GoExports answered one product, %s", direct)
	}
	kept, all := listed(direct), listed(whole)
	if !slices.Contains(kept, "lib/b") || !slices.Contains(kept, "lib/d") || slices.Contains(kept, "lib/c") {
		test.Fatalf("GoDirectExports listed %v; want tool's direct imports lib/b and lib/d, never lib/c", kept)
	}
	if !slices.Contains(all, "lib/c") {
		test.Fatalf("GoExports listed %v; want all of -deps, lib/c included", all)
	}
	// A test file's import moves the direct product's key: tool's test now imports lib/c, which the product must list.
	write(
		test,
		root,
		"tool/main_test.go",
		"package main\n\nimport (\n\t\"testing\"\n\n\t\"github.com/system-inc/adamic/lib/c\"\n)\n\nfunc TestNothing(t *testing.T) { _ = c.T{} }\n",
	)
	gitIn(test, root, "commit", "-q", "-am", "two")
	if again := listed(
		GoDirectExports(test, "./tool"),
	); !slices.Contains(again, "lib/c") || slices.Contains(again, "lib/d") {
		test.Fatalf(
			"after tool's test changed its import to lib/c, GoDirectExports listed %v, its old product's",
			again,
		)
	}
}

// A tool written a moment ago is asked again while it is busy (`ETXTBSY`: a descriptor open for writing, as a process
// forked by a parallel test holds one until it execs), never named by the error and its path. The first attempt finds
// the tool busy, and the pause after it closes the writer, so the second attempt runs it whatever the load. Mutants:
// toolValue running the tool once; toolValue pausing without toolBusyPause.
// Not parallel: it sets toolBusyPause, which every Tool call in the package reads.
func TestABusyToolIsAskedAgain(test *testing.T) {
	if runtime.GOOS != "linux" {
		test.Skip("exec refuses a file open for writing on Linux; elsewhere a tool is never busy this way")
	}
	tool := filepath.Join(test.TempDir(), "busytool")
	writer, openError := os.OpenFile(tool, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if openError != nil {
		test.Fatal(openError)
	}
	if _, writeStringError := writer.WriteString("#!/bin/sh\necho 'busytool 1.0'\n"); writeStringError != nil {
		test.Fatal(writeStringError)
	}
	pauses := 0
	var closeError error
	defaultPause := toolBusyPause
	toolBusyPause = func() {
		pauses++
		if pauses == 1 {
			closeError = writer.Close()
		}
	}
	test.Cleanup(func() { toolBusyPause = defaultPause })
	if got := Tool(tool, "--version"); got != "busytool --version: busytool 1.0" {
		test.Fatalf("a tool busy for a moment reported %q after %d pauses", got, pauses)
	}
	if closeError != nil {
		test.Fatal(closeError)
	}
	if pauses == 0 {
		test.Fatal("a tool open for writing ran without a pause, so it was never busy and never asked again")
	}
}

// Every verb but build keys its packages' test files (Node's should on #mtvmz1w): a test binary, both export listings,
// and a verb no product asks for yet, so a new verb starts keyed complete; build alone keys only what it compiles.
// Mutant that fails it: -test asked for a list of verbs, a new one left off.
func TestEveryVerbButBuildKeysItsTests(test *testing.T) {
	test.Parallel()
	root := repositoryRootForTest(test)
	module := "go/compiler/build_cache/testdata/module"
	for _, verb := range []string{
		"build",
		"test -c",
		"list -export",
		"list -export direct",
		"a verb not yet asked for",
	} {
		inputs, keyInputsError := goRequest{
			verb:        verb,
			module:      module,
			output:      "greet",
			packagePath: "./greet",
			environment: []string{"GOWORK=off"},
		}.keyInputs(root, overlayKey{})
		if keyInputsError != nil {
			test.Fatalf("%s: %v", verb, keyInputsError)
		}
		if keyed := slices.Contains(inputs.Files, module+"/greet/greet_test.go"); keyed != (verb != "build") {
			test.Errorf("%s keys greet's test file: %v, want %v", verb, keyed, verb != "build")
		}
	}
}

// The package TestGoBuildKeysTheFilesABuildConstraintLeavesOut keys: main.go, the one file a build compiles, beside a
// Go file, a test file and an assembly file a build constraint leaves out. The test writes them into a module of its
// own, so the tree holds no Go file that no build compiles.
const constrainedMainSource = "// The one file of the package a build compiles.\npackage main\n\nfunc main() {}\n"

const constrainedNeverSource = "//go:build never\n\n" +
	"// Compiled only under a tag no build sets: its constraint is what an edit would change.\n" +
	"package main\n\nconst never = true\n"

const constrainedNeverTestSource = "//go:build never\n\n" +
	"// A test file under a tag no build sets.\n" +
	"package main\n\nimport \"testing\"\n\nfunc TestNever(t *testing.T) {}\n"

const constrainedNeverAssemblySource = "//go:build never\n\n" +
	"// Assembled only under a tag no build sets, as ignored_never.go is compiled: its constraint is what an edit\n" +
	"// would change (#ntrv3zb).\n"

// A file a build constraint leaves out is keyed, since editing the constraint compiles it in and moves no file the
// build lists (#kp7mx3z): a build of the package keys ignored_never.go, and never ignored_never_test.go, which no
// build compiles. go test -c of the package keys that test file too, though go lists no test variant of a package whose
// every test file is left out. The package is written into the test's own module and keyed there, by the keyInputs
// GoInputs runs. Mutants, each caught: IgnoredGoFiles left out of the key; a build keying an ignored _test.go; a test
// verb keeping an ignored _test.go only in a package whose import path names a test variant, as first written.
func TestGoBuildKeysTheFilesABuildConstraintLeavesOut(test *testing.T) {
	test.Parallel()
	root, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	directory := "ignored"
	for name, content := range map[string]string{
		"go.mod":                             "module example.com/ignored\n\ngo 1.21\n",
		directory + "/main.go":               constrainedMainSource,
		directory + "/ignored_never.go":      constrainedNeverSource,
		directory + "/ignored_never_test.go": constrainedNeverTestSource,
		directory + "/ignored_never.s":       constrainedNeverAssemblySource,
	} {
		write(test, root, name, content)
	}
	// The module is its own, so no workspace of the process's environment reaches it.
	environment := []string{"GOWORK=off"}
	built, builtError := goRequest{
		verb:        "build",
		output:      "ignored",
		packagePath: "./" + directory,
		environment: environment,
	}.keyInputs(root, overlayKey{})
	if builtError != nil {
		test.Fatal(builtError)
	}
	ignoredFile, ignoredTest := slices.Contains(
		built.Files,
		directory+"/ignored_never.go",
	), slices.Contains(built.Files, directory+"/ignored_never_test.go")
	if !ignoredFile || ignoredTest {
		test.Fatalf(
			"a build's key holds ignored_never.go %v, ignored_never_test.go %v, want the first alone: %v",
			ignoredFile,
			ignoredTest,
			built.Files,
		)
	}
	// An assembly file behind the same constraint is keyed too (IgnoredOtherFiles, #ntrv3zb).
	// Mutant: keyInputs without listed.IgnoredOtherFiles.
	if !slices.Contains(built.Files, directory+"/ignored_never.s") {
		test.Fatalf(
			"a build's key doesn't hold ignored_never.s, an assembly file a constraint leaves out: %v",
			built.Files,
		)
	}
	tested, keyInputsError := goRequest{
		verb:        "test -c",
		output:      "ignored.test",
		packagePath: "./" + directory,
		environment: environment,
	}.keyInputs(root, overlayKey{})
	if keyInputsError != nil {
		test.Fatal(keyInputsError)
	}
	if !slices.Contains(tested.Files, directory+"/ignored_never_test.go") {
		test.Fatalf("go test -c of the package doesn't key its ignored test file: %v", tested.Files)
	}
}
