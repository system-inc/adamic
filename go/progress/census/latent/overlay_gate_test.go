//go:build !census_overlay

package latent_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

const latentOverlayProduct = "latent-overlay.test"

// latentOverlayPackages are the packages the overlay's own tests join, by the package clause those tests are written
// with. Each is built over the one overlay into a test binary named for its folder.
var latentOverlayPackages = map[string]string{
	"latent_test": "go/progress/census/latent",
	"lower":       "go/compiler/lower",
	"main":        "go/progress/census/latent/tool",
}

// latentOverlayFlags are the go flags the tagged test binaries are built with, beside their overlay's.
func latentOverlayFlags() []string {
	return append(build_cache.ReproducibleGoFlags(), "-tags=census_overlay")
}

// latentCensusOverlayInputs are what the tagged test binaries are built from.
func latentCensusOverlayInputs(test *testing.T) build_cache.Inputs {
	test.Helper()
	// The unoverlaid compiler supplies the Go input closure, with the package the overlay's sources import beyond it.
	// go can't list the overlaid build itself, since a test unit keys this product and generates no overlay, so
	// TestTheOverlaysImportsAreInItsInputs holds the two to those sources. The measurements, tests and generator
	// inputs that are outside that closure are keyed below.
	// Reads: go/progress/census/module_format/*.go
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	// Reads: libraries/cohere
	inputs, goInputsError := build_cache.GoInputs(
		latentOverlayProduct,
		"./go/compiler/lower ./go/progress/census/module_format",
		latentOverlayFlags(),
		nil,
	)
	if goInputsError != nil {
		test.Fatal(goInputsError)
	}
	inputs.Toolchain = append(inputs.Toolchain, build_cache.Tool("python3", "--version"))
	// Its patterns list the folder and folders under it, so a file added or removed there moves the key.
	// Reads paths: go/progress/census/latent/*
	// Reads: go/progress/census/latent/declared/*.go
	// Reads: go/progress/census/latent/import_clean/*.go
	// Reads: go/progress/census/latent/refusal_rewrite/*.go
	// Reads: go/progress/census/latent/replay/main.go.txt
	// Reads: go/progress/census/latent/state_copy/*.go
	// Reads: go/progress/census/latent/statement_rewrite/*.go
	// Reads: go/progress/census/latent/timing/*.go
	for _, pattern := range []string{
		"*.go", "*.go.txt", "make_overlay.py", "declared.py", "declared/*.go", "import_clean/*.go",
		"refusal_rewrite/*.go", "refusal_rewrite/cmd/*.go", "replay/main.go.txt",
		"state_copy/*.go", "statement_rewrite/*.go", "timing/*.go",
	} {
		files, globError := filepath.Glob(pattern)
		if globError != nil || len(files) == 0 {
			test.Fatalf("overlay inputs %q: %v, found %d files", pattern, globError, len(files))
		}
		for _, file := range files {
			inputs.Files = append(
				inputs.Files,
				filepath.ToSlash(filepath.Join("go/progress/census/latent", file)),
			)
		}
	}
	return inputs
}

// Every package of this repository a source of the overlay imports has its files in the product's inputs, so an import
// added to one is red here until its package is named. Mutant: module_format left out, and main.go.txt's import of it
// is named.
func TestTheOverlaysImportsAreInItsInputs(test *testing.T) {
	test.Parallel()
	const module = "github.com/system-inc/adamic/"
	held := map[string]bool{}
	for _, file := range latentCensusOverlayInputs(test).Files {
		held[path.Dir(file)] = true
	}
	sources, globError := filepath.Glob("*.go.txt")
	if globError != nil {
		test.Fatal(globError)
	}
	imported := 0
	for _, source := range append(sources, filepath.Join("replay", "main.go.txt")) {
		file, parseError := parser.ParseFile(token.NewFileSet(), source, nil, parser.ImportsOnly)
		if parseError != nil {
			test.Fatal(parseError)
		}
		for _, each := range file.Imports {
			name, unquoteError := strconv.Unquote(each.Path.Value)
			if unquoteError != nil {
				test.Fatal(unquoteError)
			}
			directory, ours := strings.CutPrefix(name, module)
			if !ours {
				continue
			}
			imported++
			if !held[directory] {
				test.Errorf("%s imports %s, none of whose files the overlay's product declares", source, directory)
			}
		}
	}
	if imported == 0 {
		test.Error("no source of the overlay imports a package of this repository, so this reads the wrong files")
	}
}

// Mutant: module_format left out of the inputs, and an edit to it keeps the key.
func TestTheLatentOverlayIsKeyedByThePackageItsSourcesImport(test *testing.T) {
	test.Parallel()
	inputs := latentCensusOverlayInputs(test)
	const file = "go/progress/census/module_format/format.go"
	if checkKeyError := compiler_inputs.CheckKeyMovesWith(file, slices.Clone(inputs.Files), func(
		root string,
	) (string, error) {
		return build_cache.Key(root, inputs)
	}); checkKeyError != nil {
		test.Fatal(checkKeyError)
	}
}

// The tagged test binaries are a Loom product, made in one folder over one overlay. The test unit looks them up
// through the build cache and executes them without generating an overlay.
func latentCensusOverlayBinaries(test *testing.T) string {
	test.Helper()
	inputs := latentCensusOverlayInputs(test)
	scratch := test.TempDir()
	root, absolutePathError := filepath.Abs("../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		generate := toolchain.CommandContextIn(
			test.Context(),
			root,
			"python3",
			"go/progress/census/latent/make_overlay.py",
			root,
			scratch,
			// lower's own tests call entry points the overlay removes, so its binary holds only the overlay's.
			"--witness-tests",
		)
		if output, combinedOutputError := generate.CombinedOutput(); combinedOutputError != nil {
			return fmt.Errorf("generate census overlay: %w\n%s", combinedOutputError, output)
		}
		goArguments := append([]string{"test", "-c"}, latentOverlayFlags()...)
		goArguments = append(
			goArguments,
			"-overlay="+filepath.Join(scratch, "overlay.json"),
			"-o",
			directory+string(filepath.Separator),
		)
		for _, folder := range latentOverlayPackages {
			goArguments = append(goArguments, "./"+folder)
		}
		slices.Sort(goArguments[len(goArguments)-len(latentOverlayPackages):])
		compile := toolchain.CommandContextIn(test.Context(), root, "go", goArguments...)
		if output, combinedOutputError := compile.CombinedOutput(); combinedOutputError != nil {
			return fmt.Errorf("compile census overlay tests: %w\n%s", combinedOutputError, output)
		}
		return nil
	})
}

func TestProduct_LatentCensusOverlay(test *testing.T) {
	test.Parallel()
	latentCensusOverlayBinaries(test)
}

// latentOverlayTests are the tests the overlay's templates declare, by the package clause of the template.
func latentOverlayTests(test *testing.T) map[string][]string {
	test.Helper()
	templates, globError := filepath.Glob("*_test.go.txt")
	if globError != nil {
		test.Fatal(globError)
	}
	tests := map[string][]string{}
	for _, template := range templates {
		file, parseError := parser.ParseFile(token.NewFileSet(), template, nil, parser.SkipObjectResolution)
		if parseError != nil {
			test.Fatal(parseError)
		}
		for _, declaration := range file.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if isFunction && function.Recv == nil && strings.HasPrefix(function.Name.Name, "Test") {
				tests[file.Name.Name] = append(tests[file.Name.Name], function.Name.Name)
			}
		}
	}
	return tests
}

// The gate runs every test the overlay's templates declare, read from the templates, so one that no binary holds, or
// that nobody listed, is red here instead of never run (#s21g570). Each runs in a process of its own, since they share
// the census driver's run globals.
func TestLatentCensusOverlayGateHcxsh1k(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs("../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	binaries := latentCensusOverlayBinaries(test)
	tests := latentOverlayTests(test)
	for clause := range latentOverlayPackages {
		if len(tests[clause]) == 0 {
			test.Errorf("no template declares a test of package %s, so its binary is built for nothing", clause)
		}
	}
	// Reads: go/progress/census/latent/testdata/witness/snapshot/*.a
	for clause, names := range tests {
		folder, built := latentOverlayPackages[clause]
		if !built {
			test.Errorf("no binary holds package %s, whose tests are %v", clause, names)
			continue
		}
		for _, name := range names {
			run := exec.CommandContext(
				test.Context(),
				filepath.Join(binaries, path.Base(folder)+".test"),
				"-test.count=1",
				"-test.v",
				"-test.run=^"+name+"$",
			)
			run.Dir = filepath.Join(root, folder)
			output, combinedOutputError := run.CombinedOutput()
			if combinedOutputError != nil || !strings.Contains(string(output), "--- PASS: "+name+" (") {
				test.Errorf("%s in %s: %v\n%s", name, folder, combinedOutputError, output)
			}
		}
	}
}
