//go:build !census_overlay

package latent_test

import (
	"fmt"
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

const latentOverlayBinary = "latent-overlay.test"

// latentOverlayFlags are the go flags the tagged test binary is built with, beside its overlay's.
func latentOverlayFlags() []string {
	return append(build_cache.ReproducibleGoFlags(), "-tags=census_overlay")
}

// latentCensusOverlayInputs are what the tagged test binary is built from.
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
		latentOverlayBinary,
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

// The tagged test binary is a Loom product. The test unit looks it up
// through the build cache and executes it without generating an overlay.
func latentCensusOverlayBinary(test *testing.T) string {
	test.Helper()
	inputs := latentCensusOverlayInputs(test)
	scratch := test.TempDir()
	root, absolutePathError := filepath.Abs("../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	directory := build_cache.Product(test, inputs, func(directory string) error {
		generate := toolchain.CommandContextIn(
			test.Context(),
			root,
			"python3",
			"go/progress/census/latent/make_overlay.py",
			root,
			scratch,
		)
		if output, combinedOutputError := generate.CombinedOutput(); combinedOutputError != nil {
			return fmt.Errorf("generate census overlay: %w\n%s", combinedOutputError, output)
		}
		goArguments := append([]string{"test", "-c"}, latentOverlayFlags()...)
		goArguments = append(
			goArguments,
			"-overlay="+filepath.Join(scratch, "overlay.json"),
			"-o",
			filepath.Join(directory, latentOverlayBinary),
			"./go/progress/census/latent",
		)
		compile := toolchain.CommandContextIn(test.Context(), root, "go", goArguments...)
		if output, combinedOutputError := compile.CombinedOutput(); combinedOutputError != nil {
			return fmt.Errorf("compile census overlay tests: %w\n%s", combinedOutputError, output)
		}
		return nil
	})
	return filepath.Join(directory, latentOverlayBinary)
}

func TestProduct_LatentCensusOverlay(test *testing.T) {
	test.Parallel()
	latentCensusOverlayBinary(test)
}

func TestLatentCensusOverlayGateHcxsh1k(test *testing.T) {
	test.Parallel()
	binary := latentCensusOverlayBinary(test)

	tests := []string{
		"TestLatentWrittenAnyDeferredCensusStopsZb0q0zd",
		"TestLatentScopedTailEntryFindingLoom03dg",
		"TestLatentOptionalCastTakesScannedRelationView",
	}
	// The tagged in-process fixtures share the census driver’s run globals.
	run := exec.CommandContext(
		test.Context(),
		binary,
		"-test.parallel=1",
		"-test.count=1",
		"-test.v",
		"-test.run=^("+strings.Join(tests, "|")+")$",
	)
	output, combinedOutputError := run.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("census overlay tests: %v\n%s", combinedOutputError, output)
	}
	for _, testCase := range tests {
		if !strings.Contains(string(output), "--- PASS: "+testCase+" (") {
			test.Fatalf("missing pass for %s\n%s", testCase, output)
		}
	}
}
