package oracle

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
)

const moveObjectsPath = "go/tests/oracle/testdata/moves/accepted/objects.a"

// objects.a has quadratic lowering and large native builds. Its dedicated products
// and TestMovesAgreesWithNode variants hold it to source and backend Node, wasm32
// included (TestMovesAgreesWithNodeWasm32); the determinism product compares two
// independent compiler processes. Keep it out of every generic fixture family,
// including native, `WASI`, counts and determinism.
func init() {
	fixtures = slices.DeleteFunc(fixtures, func(fixture struct {
		path    string
		lowers  bool
		checked bool
	}) bool {
		return fixture.path == moveObjectsPath
	})
}

// Each build is an independent unit; both thread modes use its one binary.
func TestMovesAgreesWithNodeAsan(test *testing.T) {
	test.Parallel()

	moveNativeVariant(test, "asan")
}

func TestMovesAgreesWithNodeRelease(test *testing.T) {
	test.Parallel()

	moveNativeVariant(test, "release")
}

func TestMovesAgreesWithNodeAsanSlabs(test *testing.T) {
	test.Parallel()

	moveNativeVariant(test, "asan_slabs")
}

func TestMovesAgreesWithNodeTsan(test *testing.T) {
	test.Parallel()

	if runtime.GOOS != "linux" {
		test.Skip("platform-specific allocator or sanitizer")
	}
	moveNativeVariant(test, "tsan")
}

// objects.a as a wasm32-wasi command, from the moves product's C, held to the same Node source,
// where parallelMap runs its single-thread path (go/compiler/native/wasm/README.md). Its run's 2,048 closed records
// go through constantRecords' table, so clang compiles it in seconds: as 2,048 inline allocations it
// took 104 s at -Oz for wasm32, and no unit could hold it (#j2qkavx).
func TestMovesAgreesWithNodeWasm32(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1")
	}
	path, absolutePathError := filepath.Abs(filepath.Join(repository, moveObjectsPath))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	source := onNode(test, path)
	if source.exitCode != 0 {
		test.Fatalf("Node: %+v", source)
	}
	started := time.Now()
	observed := onWasi(test, moveSourceFile(test, "program.c"))
	if difference := disagreement(source, observed); difference != "" {
		test.Fatalf("%s: exit %d stdout %q stderr %q", difference, observed.exitCode, observed.stdout, observed.stderr)
	}
	test.Logf("wasm32 build and run: %s", time.Since(started))
}

// Ruling: Adamic.md#concurrency.fork-join-and-async.
func TestMovesRefusals(test *testing.T) {
	test.Parallel()
	paths, globError := filepath.Glob(filepath.Join(repository, "go/tests/oracle/testdata/moves/refused/*.a"))
	if globError != nil || len(paths) < 30 {
		test.Fatalf("fixtures: %d %v", len(paths), globError)
	}
	for _, path := range paths {
		test.Run(filepath.Base(path), func(test *testing.T) {
			test.Parallel()
			want, readError := os.ReadFile(strings.TrimSuffix(path, ".a") + ".what")
			if readError != nil {
				test.Fatal(readError)
			}
			fix, readError := os.ReadFile(strings.TrimSuffix(path, ".a") + ".fix")
			if readError != nil {
				test.Fatal(readError)
			}
			absolute, absolutePathError := filepath.Abs(path)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, absolute)
			var refused *lower.Refused
			if !errors.As(loweredError, &refused) {
				test.Fatalf("want Refused %q, got %v", strings.TrimSpace(string(want)), loweredError)
			}
			if refused.Fix != "return it through the results" && refused.Fix != "don't use it after the parallelMap" {
				test.Fatalf("unapproved move fix: %q", refused.Fix)
			}
			if refused.What != strings.TrimSpace(string(want)) ||
				refused.Where == "" ||
				refused.Fix != strings.TrimSpace(string(fix)) {
				test.Fatalf("want %q; got %+v", strings.TrimSpace(string(want)), refused)
			}
		})
	}
}

// Ordinary retain totals cannot distinguish plain from atomic count traffic.
// Count actual graph headers at join, independently of the lowering's move flag.
func TestMovesPlainCounts_Control(test *testing.T) { test.Parallel(); movesPlainCounts(test, false) }
func TestMovesPlainCounts_SharingMutant(test *testing.T) {
	test.Parallel()
	movesPlainCounts(test, true)
}

func moveCountedBinary(test *testing.T, mutant bool) string {
	test.Helper()
	variant, abi := "control", "adamic_parallel_map_move"
	if mutant {
		variant, abi = "shared-mutant", "adamic_parallel_map"
	}
	inputs := moveSourceInputs()
	inputs.Name = "moves-counted-" + variant
	inputs.Flags = native_runtime.Flags(native_runtime.Options{Count: true})
	inputs.Toolchain = append(inputs.Toolchain, build_cache.CompilerReport("clang"))
	inputs = holding(
		test,
		inputs,
		moveSourceInputs(),
		linkedArchive(test, native_runtime.Options{Count: true}, nil),
	)
	directory := build_cache.Product(test, inputs, func(directory string) error {
		generated := moveSourceFile(test, "program.c")
		if !strings.Contains(generated, "adamic_parallel_map_move(") {
			return fmt.Errorf("no move ABI")
		}
		if featuresError := turnsOnNamed(generated, nil); featuresError != nil {
			return featuresError
		}
		source := fmt.Sprintf(`#include "adamic.h"
#include <stdio.h>
#include <stdlib.h>
adamic_array *%s(adamic_array *, adamic_closure *, enum adamic_ir_type);
adamic_array *moves_count_map(adamic_array *items, adamic_closure *work, enum adamic_ir_type element) {
 adamic_array *results = %s(items, work, element);
 if (results == NULL) { abort(); }
 size_t shared = adamic_is_shared(&items->heap) + adamic_is_shared(&results->heap);
 for (size_t index = 0; index < items->length; index++) {
  shared += adamic_is_shared(items->elements[index].reference);
 }
 fprintf(stderr, "move graph counts: plain %%zu shared %%zu\n", items->length + 2 - shared, shared);
 return results;
}
`, abi, abi) + strings.ReplaceAll(generated, "adamic_parallel_map_move(", "moves_count_map(")
		binary := filepath.Join(directory, "program")
		if buildError := native.Build(source, binary, native_runtime.Options{Count: true}); buildError != nil {
			return buildError
		}
		return nil
	})
	return filepath.Join(directory, "program")
}

func TestProduct_MovesCounted_Control(test *testing.T) {
	test.Parallel()
	moveCountedBinary(test, false)
}
func TestProduct_MovesCounted_SharingMutant(test *testing.T) {
	test.Parallel()
	moveCountedBinary(test, true)
}

func movesPlainCounts(test *testing.T, mutant bool) {
	test.Helper()
	binary := moveCountedBinary(test, mutant)
	want := "move graph counts: plain 2050 shared 0\n"
	if mutant {
		want = "move graph counts: plain 1 shared 2049\n"
	}
	for _, threads := range []string{"1", ""} {
		observed := executeParallel(test, threads, false, binary)
		if observed.exitCode != 0 || !strings.HasPrefix(string(observed.stderr), want) {
			test.Fatalf("want %q: exit %d stderr %s", want, observed.exitCode, observed.stderr)
		}
		test.Logf("threads=%q %s", threads, observed.stderr)
	}
}

// A small real allocation keeps the ownership cleanup mutant independent of compile time.
func TestMovesCleanupAgreesWithNode(test *testing.T) {
	test.Parallel()

	parallelFixtureUnit(test, "go/tests/oracle/testdata/moves/accepted/cleanup.a", "asan", "all", -1)
}

// moveSourceFiles are what the moves products are built from beside the compiler: the program and the test code that
// lowers it, builds it and emits it.
var moveSourceFiles = slices.Concat(loweringCode, []string{moveObjectsPath, "go/tests/oracle/moves_test.go"})

func moveSourceInputs() build_cache.Inputs {
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Its modules are the root's.
	// Reads: go.work
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work.sum
	// Reads: libraries/cohere
	return build_cache.Inputs{
		Name:      "moves-source",
		Files:     slices.Concat(compiler_inputs.Lowering(), moveSourceFiles),
		Modules:   build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Toolchain: []string{runtime.Version(), runtime.GOOS, runtime.GOARCH},
	}
}

// Generation and native compilation are separate independent units. Neither drops a program.
func moveSource(test *testing.T) string {
	test.Helper()
	return build_cache.Product(test, moveSourceInputs(), func(directory string) error {
		path, absolutePathError := filepath.Abs(filepath.Join(repository, moveObjectsPath))
		if absolutePathError != nil {
			return absolutePathError
		}
		program, loweredError := lowered(test, path)
		if loweredError != nil {
			return loweredError
		}
		if writeError := os.WriteFile(
			filepath.Join(directory, "program.c"),
			[]byte(native.C(program)),
			0o600,
		); writeError != nil {
			return writeError
		}
		return os.WriteFile(filepath.Join(directory, "program.mjs"), []byte(javascript.JavaScript(program)), 0o600)
	})
}

func moveSourceFile(test *testing.T, name string) string {
	test.Helper()
	bytes, readError := os.ReadFile(filepath.Join(moveSource(test), name))
	if readError != nil {
		test.Fatal(readError)
	}
	return string(bytes)
}

func TestProduct_MovesSource(test *testing.T) {
	test.Parallel()
	moveSource(test)
}

func TestMovesSourceKeyNamesCompiler(test *testing.T) {
	test.Parallel()
	if checkKeyError := compiler_inputs.CheckKey(slices.Clone(moveSourceFiles), func(root string) (string, error) {
		return build_cache.Key(root, moveSourceInputs())
	}); checkKeyError != nil {
		test.Fatal(checkKeyError)
	}
}

// Mutant: moves_test.go taken out of moveSourceFiles, and an edit to the recipe keeps every moves product's key.
func TestTheMovesProductsAreKeyedByTheCodeThatBuildsThem(test *testing.T) {
	test.Parallel()
	inputs := moveSourceInputs()
	for _, file := range []string{
		"go/tests/oracle/testdata/moves/accepted/objects.a",
		"go/tests/oracle/moves_test.go",
		"go/tests/oracle/oracle_test.go",
		"go/tests/oracle/cache_test.go",
	} {
		if checkKeyError := compiler_inputs.CheckKeyMovesWith(file, slices.Clone(inputs.Files), func(
			root string,
		) (string, error) {
			return build_cache.Key(root, inputs)
		}); checkKeyError != nil {
			test.Error(checkKeyError)
		}
	}
}

func moveBuildOptions(build string) (native_runtime.Options, string) {
	switch build {
	case "asan":
		return native_runtime.Options{Sanitize: true, Split: true, Jobs: 4}, ""
	case "asan_slabs":
		return native_runtime.Options{Sanitize: true}, "ADAMIC_SLABS"
	case "tsan":
		return native_runtime.Options{ThreadSanitize: true}, ""
	case "malloc":
		return native_runtime.Options{}, "ADAMIC_MALLOC"
	default:
		return native_runtime.Options{}, ""
	}
}

// Each native build is its own preparation unit, after the source product.
func moveBinary(test *testing.T, build string) string {
	test.Helper()
	options, allocator := moveBuildOptions(build)
	inputs := moveSourceInputs()
	inputs.Name = "moves-native-" + build
	inputs.Files = append(inputs.Files, "go/tests/oracle/parallel_test.go")
	inputs.Flags = append(native_runtime.Flags(options), "allocator="+allocator)
	if options.Split {
		inputs.Flags = append(inputs.Flags, fmt.Sprintf("split=true jobs=%d", options.Jobs))
	}
	inputs.Toolchain = append(inputs.Toolchain, build_cache.CompilerReport("clang"))
	inputs = holding(test, inputs, moveSourceInputs(), linkedArchive(test, options, nil))
	directory := build_cache.Product(test, inputs, func(directory string) error {
		code := moveSourceFile(test, "program.c")
		if featuresError := turnsOnNamed(code, nil); featuresError != nil {
			return featuresError
		}
		buildParallelProgram(
			test,
			code,
			filepath.Join(directory, "program"),
			options,
			allocator,
		)
		return nil
	})
	return filepath.Join(directory, "program")
}

func TestProduct_MovesNativeAsan(test *testing.T)    { test.Parallel(); moveBinary(test, "asan") }
func TestProduct_MovesNativeRelease(test *testing.T) { test.Parallel(); moveBinary(test, "release") }
func TestProduct_MovesNativeAsanSlabs(test *testing.T) {
	test.Parallel()
	moveBinary(test, "asan_slabs")
}
func TestProduct_MovesNativeTsan(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux TSan")
	}
	moveBinary(test, "tsan")
}
func moveNativeVariant(test *testing.T, build string) {
	test.Helper()
	directory := moveSource(test)
	path, absolutePathError := filepath.Abs(filepath.Join(repository, moveObjectsPath))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	source := onNode(test, path)
	if source.exitCode != 0 {
		test.Fatalf("Node: %+v", source)
	}
	if difference := disagreement(source, onNode(test, filepath.Join(directory, "program.mjs"))); difference != "" {
		test.Fatal(difference)
	}
	binary := moveBinary(test, build)
	options, _ := moveBuildOptions(build)
	for _, threads := range []string{"1", ""} {
		repeats := 1
		if options.ThreadSanitize {
			repeats = 3
		}
		for attempt := 0; attempt < repeats; attempt++ {
			observed := executeParallel(test, threads, false, binary)
			if difference := disagreement(source, observed); difference != "" {
				test.Fatalf("%s: exit %d stderr %s", difference, observed.exitCode, observed.stderr)
			}
		}
		if runtime.GOOS == "linux" && options.Sanitize {
			observed := executeParallel(test, threads, true, binary)
			if difference := disagreement(source, observed); difference != "" {
				test.Fatalf("leak check: %s: exit %d stderr %s", difference, observed.exitCode, observed.stderr)
			}
		}
		if runtime.GOOS == "darwin" && build == "malloc" {
			observed := executeParallel(test, threads, false, "leaks", "--atExit", "--", binary)
			if observed.exitCode != 0 {
				test.Fatalf("leaks: %s %s", observed.stdout, observed.stderr)
			}
		}
	}
}

// moveDeterminismInputs are the program's inputs and the stage 0 compiler that emits it, by that product's key in the
// tree at root: the build runs the compiler as built, whose package none of the program's inputs name.
func moveDeterminismInputs(root string) (build_cache.Inputs, error) {
	adamic, goBuildInInputsError := build_cache.GoBuildInInputs("", "adamic", "./go/command/adamic", nil, nil)
	if goBuildInInputsError != nil {
		return build_cache.Inputs{}, goBuildInInputsError
	}
	inputs := moveSourceInputs()
	inputs.Name = "moves-determinism"
	return build_cache.HoldingProducts(root, inputs, adamic)
}

// Mutant: the compiler not held, and an edit to its command keeps the key.
func TestMoveDeterminismIsKeyedByTheCompilerItRuns(test *testing.T) {
	test.Parallel()
	adamic, goBuildInInputsError := build_cache.GoBuildInInputs("", "adamic", "./go/command/adamic", nil, nil)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	files := slices.Concat(moveSourceInputs().Files, adamic.Files)
	if checkKeyError := compiler_inputs.CheckKeyMovesWith("go/command/adamic/main.go", files, func(
		root string,
	) (string, error) {
		inputs, inputsError := moveDeterminismInputs(root)
		if inputsError != nil {
			return "", inputsError
		}
		return build_cache.Key(root, inputs)
	}); checkKeyError != nil {
		test.Fatal(checkKeyError)
	}
}

func moveDeterminism(test *testing.T) string {
	test.Helper()
	inputs, inputsError := moveDeterminismInputs(repositoryRoot(test))
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		binary := build_cache.AdamicBuiltElsewhere(test)
		// Independent processes need no ordering. Run both on this product's CPU
		// share so two quadratic lowerings do not consume two leaf budgets.
		// The emissions are bounded by the test's own deadline, less test_deadline's teardown to report, never a
		// wall-clock minute: two quadratic lowerings of objects.a take about 40 s together untraced, so a traced or
		// loaded box can pass a minute without being wrong (#d0bzeyh).
		emissions := make(chan emitted, 2)
		killed := make(chan bool, 2)
		emissionContext := test_deadline.Context(test)
		for range 2 {
			go func() {
				result, deadline := emitWithin(emissionContext, binary, moveObjectsPath)
				emissions <- result
				killed <- deadline
			}()
		}
		first, second := <-emissions, <-emissions
		if firstKilled, secondKilled := <-killed, <-killed; firstKilled || secondKilled {
			return fmt.Errorf(
				"stage 0 was killed at the product's deadline before it finished emitting %s (exit %d and %d): a slow box, never a difference",
				moveObjectsPath,
				first.code,
				second.code,
			)
		}
		if first.code != 0 || second.code != 0 || !bytes.Equal(first.output, second.output) {
			return fmt.Errorf(
				"stage 0 emitted different C: exit %d and %d, first difference at line %d",
				first.code,
				second.code,
				firstDifferingLine(first.output, second.output),
			)
		}
		return os.WriteFile(filepath.Join(directory, "program.c"), first.output, 0o600)
	})
}

// emitWithin is emit under callerContext, and says whether its deadline killed the process group,
// so the caller reports a kill as a kill. child_guard.Capture runs it in a group of its own and
// kills the group when callerContext is done.
func emitWithin(callerContext context.Context, binary, path string) (emitted, bool) {
	command := exec.CommandContext(callerContext, binary, "c", path)
	command.Dir = repository
	output, _, captureError := child_guard.Capture(callerContext, command)
	if callerContext.Err() != nil {
		return emitted{code: -1}, true
	}
	var exit *exec.ExitError
	if captureError != nil && !errors.As(captureError, &exit) {
		return emitted{code: -1}, false
	}
	return emitted{code: command.ProcessState.ExitCode(), output: output}, false
}

func TestProduct_MovesDeterminism(test *testing.T)    { test.Parallel(); moveDeterminism(test) }
func TestMovesEmitsDeterministically(test *testing.T) { test.Parallel(); moveDeterminism(test) }

// A new generic family must not silently put the heavy lowering back in a leaf.
func TestMovesObjectsUseDedicatedProducts(test *testing.T) {
	test.Parallel()
	for _, keys := range [][]string{fixturePaths(), determinismKeys(), countKeys()} {
		if slices.Contains(keys, moveObjectsPath) {
			test.Fatal("objects.a must use its dedicated moves products")
		}
	}
}
