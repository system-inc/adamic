package scan_all

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// The unoverlaid lower package supplies the complete transitive Go source closure,
// including the originals that generation copies. Generation is recipe work, never
// lookup work: no Go build or go run is needed to fetch a settled product.
func scanAllProduct(test *testing.T, instrumented bool) string {
	test.Helper()
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	// Reads: libraries/cohere
	inputs, goInputsError := build_cache.GoInputs(
		"scan-all-probe",
		"./go/compiler/lower",
		build_cache.ReproducibleGoFlags(),
		nil,
	)
	if goInputsError != nil {
		test.Fatal(goInputsError)
	}
	// make_overlay.py puts the latent census's folder first on python3's path and takes declared.py from it. python3
	// lists that folder for each module it imports, and a file there can stand in for one of the standard library.
	// Reads paths: go/progress/census/latent/*
	// Reads: go/progress/census/latent/*.py
	// The product is keyed by the whole folder, so any file edited, added or removed there moves its key.
	// Reads: go/progress/census/latent/refusal_rewrite/*
	inputs.Files = append(inputs.Files,
		"go/progress/census/scan-all/products_test.go",
		"go/progress/census/scan-all/make_overlay.py",
		"go/progress/census/latent/declared.py",
		"go/progress/census/scan-all/main.go.txt",
		"go/progress/census/scan-all/scout.go.txt",
		"go/progress/census/scan-all/production.go.txt",
		"go/progress/census/latent/refusal_rewrite")
	inputs.Name = "scan-all-production"
	if instrumented {
		inputs.Name = "scan-all-instrumented"
	}
	inputs.Toolchain = append(inputs.Toolchain, build_cache.Tool("python3", "--version"))
	directory := build_cache.Product(test, inputs, func(directory string) error {
		root, absolutePathError := filepath.Abs("../../../..")
		if absolutePathError != nil {
			return absolutePathError
		}
		scratch, temporaryDirectoryError := os.MkdirTemp("", "scan-all-build-")
		if temporaryDirectoryError != nil {
			return temporaryDirectoryError
		}
		defer func() {
			if removeError := os.RemoveAll(scratch); removeError != nil {
				test.Errorf("removing the build's scratch %s: %v", scratch, removeError)
			}
		}()
		run := func(name string, arguments ...string) error {
			command := toolchain.CommandIn(root, name, arguments...)
			output, combinedOutputError := command.CombinedOutput()
			if combinedOutputError != nil {
				return fmt.Errorf("%s %v: %w\n%s", name, arguments, combinedOutputError, output)
			}
			return nil
		}
		overlay := filepath.Join(scratch, "overlay.json")
		main := "go/progress/census/scan-all/production/main.go"
		if instrumented {
			if runError := run("python3", "go/progress/census/scan-all/make_overlay.py", scratch); runError != nil {
				return runError
			}
			main = "go/progress/census/scan-all/tool/main.go"
		} else {
			content, encodeError := json.Marshal(map[string]any{"Replace": map[string]string{
				filepath.Join(root, main): filepath.Join(root, "go/progress/census/scan-all/production.go.txt"),
			}})
			if encodeError != nil {
				return encodeError
			}
			if writeError := os.WriteFile(overlay, content, 0o600); writeError != nil {
				return writeError
			}
		}
		arguments := append([]string{"build"}, build_cache.ReproducibleGoFlags()...)
		arguments = append(arguments, "-overlay", overlay, "-o", filepath.Join(directory, "probe"), "./"+main)
		return run("go", arguments...)
	})
	build_cache.RequireArtifacts(test, directory, build_cache.Artifact{Name: "probe"})
	test.Logf("%s probe: %s", inputs.Name, filepath.Join(directory, "probe"))
	return filepath.Join(directory, "probe")
}

func TestProduct_ScanAllInstrumentedProbe(test *testing.T) {
	test.Parallel()
	scanAllProduct(test, true)
}
func TestProduct_ScanAllProductionProbe(test *testing.T) {
	test.Parallel()
	scanAllProduct(test, false)
}
