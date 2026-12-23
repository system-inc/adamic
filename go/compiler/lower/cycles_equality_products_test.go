package lower

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/tests/helpers/listed_program"
)

// These scanner comparisons belong to the ahead-of-time product phase, not a
// 60-second unit. A failed comparison never publishes a successful record.
// Keep the existing opt-in Program stress policy: these products cover exactly
// the modes previously required by the equality shards, including both modes
// for objects-512 and objects-1024. Explicit stress audits still run directly.
// The parser witness and large Map fixtures also have products: their reference
// comparisons dominate loaded shard time even when each has its own shard.
var cycleEqualityProducts = map[string]string{
	"go/tests/oracle/testdata/program_region/parse.a":                        "ProgramRegionParse",
	"go/progress/drivers/parser/witness.a":                                   "ParserWitness",
	"go/tests/oracle/testdata/library_map_set.a":                             "LibraryMapSet",
	"go/tests/oracle/testdata/library_map_set_setops.a":                      "LibraryMapSetSetops",
	"go/compiler/lower/testdata/loom-implied-target/followup/objects-512.a":  "Objects512",
	"go/compiler/lower/testdata/loom-implied-target/followup/objects-1024.a": "Objects1024",
	"go/compiler/lower/testdata/loom-implied-target/followup/objects-2048.a": "Objects2048",
	"go/compiler/lower/testdata/loom-implied-target/objects.a":               "Objects",
	"go/compiler/lower/testdata/loom-implied-target/objects-sequential.a":    "ObjectsSequential",
	"go/tests/oracle/testdata/moves/accepted/objects.a":                      "MovesObjects",
}

// cycleEqualityPrograms are the programs of cycleEqualityProducts, by the folders that hold them and what they import,
// or by their own paths. Every product names them all, so the build floor reads what it's made from. Keep this separate
// from compiler_inputs: fixture imports must remain keyed even if the compiler's input list becomes narrower.
func cycleEqualityPrograms() []string {
	// Reads: go/progress/drivers/parser/*
	// Reads: go/tests/typescript/fixtures/cycles/*
	return []string{
		"go/compiler/lower/testdata/loom-implied-target",
		"go/progress/drivers/parser",
		"go/tests/oracle/testdata/library_map_set.a",
		"go/tests/oracle/testdata/library_map_set_setops.a",
		"go/tests/oracle/testdata/moves/accepted",
		"go/tests/oracle/testdata/program_region",
		"go/tests/typescript/fixtures/cycles",
	}
}

// cycleEqualityProduct records that the two pipelines agree on the program at path. The program is checked before the
// product is asked for: cycleCompareProgramModes passes over one that doesn't load, and that is no agreement to record.
func cycleEqualityProduct(test *testing.T, path string) string {
	test.Helper()
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work.sum
	name, ok := cycleEqualityProducts[path]
	if !ok {
		test.Fatalf("no cycle equality product for %s", path)
	}
	listed_program.Checked(test, "../../..", cycleEqualityPrograms(), path)
	modes := []bool{false, true}
	if cycleProgramStressInputs[path] {
		modes = []bool{false}
	}
	expected := fmt.Sprintf("%s: equal scanning/indexed outcomes in modes %v\n", path, modes)
	directory := build_cache.Product(test, build_cache.Inputs{
		Name:      "cycle-equality-" + name,
		Files:     append(compiler_inputs.Lowering(), cycleEqualityPrograms()...),
		Modules:   build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Toolchain: []string{runtime.Version()},
	}, func(directory string) error {
		cycleCompareProgramModes(test, path, modes...)
		return os.WriteFile(filepath.Join(directory, "outcome"), []byte(expected), 0o600)
	})
	data, readError := os.ReadFile(filepath.Join(directory, "outcome"))
	if readError != nil || string(data) != expected {
		test.Fatalf("cycle equality record for %s: %q, %v", path, data, readError)
	}
	return directory
}

func cycleCompareProgramRecorded(test *testing.T, path string) {
	test.Helper()
	if _, ok := cycleEqualityProducts[path]; ok {
		cycleEqualityProduct(test, path)
		if cycleProgramStressInputs[path] && os.Getenv("ADAMIC_CYCLE_PROGRAM_STRESS") == "1" {
			cycleCompareProgramModes(test, path, true)
		}
		return
	}
	cycleCompareProgram(test, path)
}

func TestProduct_CycleEqualityObjects512(test *testing.T) {
	test.Parallel()
	cycleEqualityProduct(test, "go/compiler/lower/testdata/loom-implied-target/followup/objects-512.a")
}

func TestProduct_CycleEqualityObjects1024(test *testing.T) {
	test.Parallel()
	cycleEqualityProduct(test, "go/compiler/lower/testdata/loom-implied-target/followup/objects-1024.a")
}

func TestProduct_CycleEqualityObjects2048(test *testing.T) {
	test.Parallel()
	cycleEqualityProduct(test, "go/compiler/lower/testdata/loom-implied-target/followup/objects-2048.a")
}

func TestProduct_CycleEqualityObjects(test *testing.T) {
	test.Parallel()
	cycleEqualityProduct(test, "go/compiler/lower/testdata/loom-implied-target/objects.a")
}

func TestProduct_CycleEqualityObjectsSequential(test *testing.T) {
	test.Parallel()
	cycleEqualityProduct(test, "go/compiler/lower/testdata/loom-implied-target/objects-sequential.a")
}

func TestProduct_CycleEqualityMovesObjects(test *testing.T) {
	test.Parallel()
	cycleEqualityProduct(test, "go/tests/oracle/testdata/moves/accepted/objects.a")
}

func TestProduct_CycleEqualityProgramRegionParse(test *testing.T) {
	test.Parallel()
	cycleEqualityProduct(test, "go/tests/oracle/testdata/program_region/parse.a")
}

func TestProduct_CycleEqualityParserWitness(test *testing.T) {
	test.Parallel()
	cycleEqualityProduct(test, "go/progress/drivers/parser/witness.a")
}

func TestProduct_CycleEqualityLibraryMapSet(test *testing.T) {
	test.Parallel()
	cycleEqualityProduct(test, "go/tests/oracle/testdata/library_map_set.a")
}

func TestProduct_CycleEqualityLibraryMapSetSetops(test *testing.T) {
	test.Parallel()
	cycleEqualityProduct(test, "go/tests/oracle/testdata/library_map_set_setops.a")
}
