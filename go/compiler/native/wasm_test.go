package native

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/wasitest"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Not parallel: this opt-in integration probe builds one complete runtime and runs a request
// benchmark. Native tests keep the native clang; every `WASI` build here runs wasiCompiler, the SDK's.
// Reads: go/compiler/load/testdata/0.1/compile/01_hello.ts
// Reads: go/compiler/load/testdata/0.1/compile/02_fizzbuzz.ts
// Reads: go/compiler/load/testdata/0.1/compile/03_shapes.ts
// Reads: go/compiler/load/testdata/0.1/compile/04_closures.ts
// Reads: go/compiler/load/testdata/0.1/compile/05_wordcount.ts
// Reads: go/compiler/load/testdata/0.1/compile/06_stack.ts
// Reads: go/compiler/load/testdata/0.1/compile/07_modules/geometry.ts
// Reads: go/compiler/load/testdata/0.1/compile/07_modules/main.ts
// Reads: go/compiler/load/testdata/0.1/compile/08_results.ts
// Reads: go/compiler/load/testdata/0.1/compile/09_tree.ts
// Reads: go/compiler/load/testdata/0.1/compile/10_unicode.ts
// Reads: go/tests/oracle/testdata/bitwise_sweep.a
// Reads: go/tests/oracle/testdata/closures_throw.a
// Reads: go/tests/oracle/testdata/functions.a
// Reads: go/tests/oracle/testdata/json_stringify_numbers.a
// Reads: go/tests/oracle/testdata/library_array_flat.a
// Reads: go/tests/oracle/testdata/library_object_keys.a
// Reads: go/tests/oracle/testdata/maps_and_text.a
// Reads: go/tests/oracle/testdata/normalize.a
// Reads: go/tests/oracle/testdata/numbers.a
// Reads: go/tests/oracle/testdata/panic.a
// Reads: go/tests/oracle/testdata/read_files.a
// Reads: go/tests/oracle/testdata/regexp_cycle_collections.a
// Reads: go/tests/oracle/testdata/regions.a
// Reads: go/tests/oracle/testdata/regions_throw.a
// Reads: go/tests/oracle/testdata/reuse_weak_after_reuse.a
// Reads: go/tests/oracle/testdata/reuse_weak_during_spread.a
// Reads: go/tests/oracle/testdata/stack_forever.a
// Reads: go/tests/oracle/testdata/stack_overflow.a
// Reads: go/tests/oracle/testdata/stack_tail_call.a
// Reads: go/tests/oracle/testdata/strings.a
// Reads: go/tests/oracle/testdata/weak_narrowed.a
// Reads: go/tests/oracle/testdata/weak_parent.a
// Reads: go/tests/oracle/testdata/write_stderr_order.a
// Reads: go/tests/oracle/testdata/write_stdout_order.a
var wasiFixtures = []string{
	"go/compiler/load/testdata/0.1/compile/01_hello.ts",
	"go/compiler/load/testdata/0.1/compile/02_fizzbuzz.ts",
	"go/compiler/load/testdata/0.1/compile/03_shapes.ts",
	"go/compiler/load/testdata/0.1/compile/04_closures.ts",
	"go/compiler/load/testdata/0.1/compile/05_wordcount.ts",
	"go/compiler/load/testdata/0.1/compile/06_stack.ts",
	"go/compiler/load/testdata/0.1/compile/07_modules/main.ts",
	"go/compiler/load/testdata/0.1/compile/08_results.ts",
	"go/compiler/load/testdata/0.1/compile/09_tree.ts",
	"go/compiler/load/testdata/0.1/compile/10_unicode.ts",
	"go/tests/oracle/testdata/strings.a", "go/tests/oracle/testdata/numbers.a",
	"go/tests/oracle/testdata/bitwise_sweep.a", "go/tests/oracle/testdata/functions.a",
	"go/tests/oracle/testdata/regions.a", "go/tests/oracle/testdata/regions_throw.a",
	"go/tests/oracle/testdata/weak_parent.a", "go/tests/oracle/testdata/weak_narrowed.a",
	"go/tests/oracle/testdata/reuse_weak_after_reuse.a", "go/tests/oracle/testdata/reuse_weak_during_spread.a",
	"go/tests/oracle/testdata/normalize.a", "go/tests/oracle/testdata/maps_and_text.a",
	"go/tests/oracle/testdata/stack_overflow.a", "go/tests/oracle/testdata/stack_forever.a",
	"go/tests/oracle/testdata/stack_tail_call.a", "go/tests/oracle/testdata/panic.a",
	"go/tests/oracle/testdata/json_stringify_numbers.a", "go/tests/oracle/testdata/regexp_cycle_collections.a",
	"go/tests/oracle/testdata/library_object_keys.a", "go/tests/oracle/testdata/library_array_flat.a",
	"go/tests/oracle/testdata/read_files.a", "go/compiler/native/wasm/io.a",
	"go/tests/oracle/testdata/closures_throw.a",
	"go/tests/oracle/testdata/write_stdout_order.a",
	"go/tests/oracle/testdata/write_stderr_order.a",
	"go/tests/oracle/testdata/read_binary_files.a",
}

// wasiCompiler is the clang every `WASI` build in this file runs and keys its products by: the `WASI` SDK's, beside
// WASI_SYSROOT (native_runtime.CompilerName), as the module emission and decode-ascii-wasi already were, never the
// box's tools/bin/clang that toolchain finds for "clang" (#jzc9yne). A path passes toolchain.Path unchanged.
func wasiCompiler() string {
	return native_runtime.CompilerName(native_runtime.Options{Target: "wasm32-wasi"})
}

// runWasiUnit runs unit's share of the `WASI` fixtures, opted in by ADAMIC_TEST_WASI=1. Opted in, anything it needs
// that's missing (WASI_SYSROOT, the `WASI` SDK's clang beside it, node, go, a probe that links, Node 24 with node:wasi)
// fails the unit, never skips it, so a run that asked for `WASI` can't pass on none (#p3rd3vn).
func runWasiUnit(test *testing.T, unit int) {
	test.Helper()
	sysroot := wasitest.Require(test, "ADAMIC_TEST_WASI")
	for _, tool := range []string{wasiCompiler(), "node", "go"} {
		if _, pathError := toolchain.Path(tool); pathError != nil {
			test.Fatalf("WASI toolchain missing: %s: %v", tool, pathError)
		}
	}
	// The toolchain is pinned: a clang other than wasi-sdk 27's fails here, by name, rather than skipping.
	if _, wasiClangError := native_runtime.WasiClang(); wasiClangError != nil {
		test.Fatal(wasiClangError)
	}
	phase := time.Now()
	directory := test.TempDir()
	repository, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	flags := wasiFlags(sysroot)
	probe := filepath.Join(directory, "probe.c")
	writeWasiFile(test, probe, "#include <stdlib.h>\nint main(void) { void *p = malloc(16); free(p); return 0; }\n")
	if output, combinedOutputError := toolchain.Command(
		wasiCompiler(),
		append(append([]string{}, flags...), probe, "-o", filepath.Join(directory, "probe.wasm"))...,
	).CombinedOutput(); combinedOutputError != nil {
		test.Fatalf(
			"WASI toolchain missing or unusable (sysroot, linker, builtins): %v\n%s",
			combinedOutputError,
			output,
		)
	}
	if output, combinedOutputError := toolchain.Command(
		"node",
		"--disable-warning=ExperimentalWarning",
		"--input-type=module",
		"-e",
		"import {WASI} from 'node:wasi'; import {registerHooks} from 'node:module'; new WASI({version:'preview1'}); if (!registerHooks || Number(process.versions.node.split('.')[0]) < 24) process.exit(1)",
	).CombinedOutput(); combinedOutputError != nil {
		test.Fatalf(
			"WASI toolchain missing: Node 24 with node:wasi and source oracle hooks required: %v\n%s",
			combinedOutputError,
			output,
		)
	}
	test.Logf("WASI toolchain probe phase %.3fs", time.Since(phase).Seconds())
	// The runtime's objects come from the strict-wasi-runtime product, built ahead; the counted variant is the
	// request benchmark's.
	runtimeVariant := func(test *testing.T, variant string) (string, []string) {
		test.Helper()
		started := time.Now()
		defer func() {
			test.Logf("WASI runtime fetch phase %s %.3fs", variant, time.Since(started).Seconds())
		}()
		return strictWasiRuntimeVariant(test, strictWasiRuntime(test), variant)
	}
	var objects []string
	directory, objects = runtimeVariant(test, "plain")
	test.Logf("strict C11 runtime: %d translation units compiled", len(objects))
	phase = time.Now()
	// The shared stage 0 product, built ahead by TestProduct_WasiCompiler: a runner never builds it (#5qykzj5).
	compiler := build_cache.Adamic(test)
	test.Logf("WASI compiler fetch phase %.3fs", time.Since(phase).Seconds())
	generate := func(test *testing.T, fixture string) string {
		test.Helper()
		started := time.Now()
		defer func() { test.Logf("WASI generate phase %.3fs", time.Since(started).Seconds()) }()
		return string(wasiCommand(test, repository, compiler, "c", fixture))
	}
	// Each module links with the driver's own wasm32 flags for its kind (native_runtime.WasiLinkFlags), so its stack is
	// the size and in the place a compiled program's is, never a copy that drifts from them.
	link := func(test *testing.T, options native_runtime.Options, source, output string, extra ...string) {
		test.Helper()
		started := time.Now()
		defer func() { test.Logf("WASI link phase %.3fs", time.Since(started).Seconds()) }()
		arguments := append(
			append([]string{}, flags...),
			"-Wno-unused-variable",
			"-Wno-unused-but-set-variable",
			"-Wno-unused-function",
			"-Wno-unused-parameter",
			"-Wno-self-assign",
			"-I",
			directory,
		)
		arguments = append(arguments, native_runtime.WasiLinkFlags(options)...)
		arguments = append(arguments, "-Wl,--export=__stack_low", "-o", output, source)
		arguments = append(arguments, extra...)
		arguments = append(arguments, objects...)
		arguments = append(arguments, "-lm")
		command := toolchain.CommandIn(repository, wasiCompiler(), arguments...)
		if data, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
			test.Fatalf("WASI link: %v\n%s", combinedOutputError, data)
		}
	}

	passed := 0
	shard := testShard{unit, 36}
	for index, fixture := range wasiFixtures {
		if !shard.owns(index) {
			continue
		}
		// Not parallel: each subtest counts into passed, which runWasiUnit logs once every subtest has run.
		test.Run(fixture, func(test *testing.T) {
			scratch := test.TempDir()
			source := filepath.Join(scratch, "main.c")
			writeWasiFile(test, source, generate(test, fixture))
			module := filepath.Join(scratch, "main.wasm")
			link(test, native_runtime.Options{Target: "wasm32-wasi"}, source, module)
			working := repository
			if strings.HasSuffix(fixture, "read_files.a") || strings.HasSuffix(fixture, "read_binary_files.a") {
				// Reads: go/tests/oracle/testdata/reading/*
				working = filepath.Join(repository, "go/tests/oracle/testdata")
			}
			if strings.HasSuffix(fixture, "wasm/io.a") {
				working = scratch
				if createDirectoryError := os.Mkdir(
					filepath.Join(scratch, "files"),
					0o755,
				); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
				writeWasiFile(test, filepath.Join(scratch, "files/input.txt"), "héllo 世界\n")
			}
			started := time.Now()
			// Reads: go/tests/oracle/node/node.mjs
			node := observeWasi(
				test,
				working,
				"node",
				"--disable-warning=ExperimentalWarning",
				filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
				filepath.Join(repository, fixture),
			)
			test.Logf("WASI source Node phase %.3fs", time.Since(started).Seconds())
			started = time.Now()
			wasm := observeWasi(
				test,
				working,
				"node",
				"--disable-warning=ExperimentalWarning",
				filepath.Join(repository, "go/compiler/native/wasm/run.mjs"),
				module,
			)
			test.Logf("WASI execution phase %.3fs", time.Since(started).Seconds())
			if !bytes.Equal(node.stdout, wasm.stdout) ||
				!bytes.Equal(node.stderr, wasm.stderr) ||
				node.exit != wasm.exit {
				test.Fatalf(
					"Node exit=%d stdout=%q stderr=%q; WASI exit=%d stdout=%q stderr=%q",
					node.exit,
					node.stdout,
					node.stderr,
					wasm.exit,
					wasm.stdout,
					wasm.stderr,
				)
			}
			passed++
		})
	}
	test.Logf("WASI oracle: %d/%d equivalent", passed, len(wasiFixtures))
	if !shard.owns(len(wasiFixtures)) {
		return
	}
	// Not parallel: it points directory and objects, which link reads, at the counted runtime.
	test.Run("requests", func(test *testing.T) {
		// Counters are for the memory probe only; oracle command stderr stays untouched.
		directory, objects = runtimeVariant(test, "counted")
		scratch := test.TempDir()
		code := generate(test, "go/compiler/native/wasm/request.a")
		if !strings.Contains(code, "adamic_region_end(") {
			test.Fatal("request fixture must actually use a statement region")
		}
		handler := wasiRequestHandler(code)
		if len(handler) != 2 {
			test.Fatal("cannot find the handler in the existing executable C backend")
		}
		writeWasiFile(test, filepath.Join(scratch, "program.c"), code)
		module := filepath.Join(scratch, "request.wasm")
		// A counted reactor's flags: the request exports, malloc, free and adamic_release among them, and the counted
		// probes.
		link(
			test,
			native_runtime.Options{Target: "wasm32-wasi", Request: true, Count: true},
			filepath.Join(repository, "go/compiler/native/wasm/request-abi.c"),
			module,
			"-I",
			scratch,
			"-DADAMIC_HANDLER="+handler[1],
		)
		output := wasiCommand(
			test,
			repository,
			"node",
			"--disable-warning=ExperimentalWarning",
			"go/compiler/native/wasm/request-host.mjs",
			module,
			"go/compiler/native/wasm/request.a",
		)
		test.Logf("request benchmark: %s", output)
		if destination := os.Getenv("ADAMIC_WASI_ARTIFACT"); destination != "" {
			contents, readError := os.ReadFile(module)
			if readError != nil {
				test.Fatal(readError)
			}
			if writeError := os.WriteFile(destination, contents, 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
	})
}

func writeWasiFile(test *testing.T, path, contents string) {
	test.Helper()
	if writeError := os.WriteFile(path, []byte(contents), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

func wasiCommand(test *testing.T, directory, name string, arguments ...string) []byte {
	test.Helper()
	command := programCommand(test.Context(), directory, name, arguments...)
	stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
	if captureError != nil {
		test.Fatalf("%s %v: %v\n%s%s", name, arguments, captureError, stdout, stderr)
	}
	// What the command said, both streams, as its callers have always read it.
	return append(stdout, stderr...)
}

type wasiObservation struct {
	stdout, stderr []byte
	exit           int
}

func observeWasi(test *testing.T, directory, name string, arguments ...string) wasiObservation {
	test.Helper()
	command := programCommand(test.Context(), directory, name, arguments...)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	teardownContext := test_deadline.Context(test)
	runError := child_guard.CaptureTo(teardownContext, command, &stdout, &stderr)
	exit := 0
	if runError != nil {
		var failed *exec.ExitError
		if !errors.As(runError, &failed) || teardownContext.Err() != nil {
			test.Fatalf("%s %v: %v", name, arguments, runError)
		}
		exit = failed.ExitCode()
	}
	return wasiObservation{stdout.Bytes(), stderr.Bytes(), exit}
}

// TestProduct_WasiCompiler builds the stage 0 compiler the `WASI` units run, so the tree build builds it ahead. It is
// the one product test that builds it (build_cache.AdamicOwner): every other package's finds it, so it has one key.
func TestProduct_WasiCompiler(test *testing.T) {
	test.Parallel()
	build_cache.Adamic(test)
}

// wasiFlags are what the `WASI` units compile the runtime and link every module with, without the generated-C unused
// warnings exemptions, which only a module's own C gets.
func wasiFlags(sysroot string) []string {
	return []string{
		"--target=wasm32-wasi",
		"--sysroot=" + sysroot,
		"-DADAMIC_TARGET_WASI=1",
		"-std=c11",
		"-Wall",
		"-Wextra",
		"-Werror",
		"-pedantic",
		"-O2",
		"-ffp-contract=off",
		"-fno-optimize-sibling-calls",
	}
}

// strictWasiRuntimeVariants are the strict runtime's two builds: plain, which every fixture's module links, and
// counted (-DADAMIC_COUNT), which only the request benchmark's memory probe links.
var strictWasiRuntimeVariants = map[string][]string{"plain": nil, "counted": {"-DADAMIC_COUNT"}}

// strictWasiRuntime is every translation unit of the runtime compiled with wasiFlags, plain and counted, a product
// built ahead by TestProduct_StrictWasiRuntime: a directory per variant holding the runtime's files beside their
// objects. Every unit used to compile it into a cache keyed by the test binary's hash, which no product declares, so a
// runner that reads products never found it.
func strictWasiRuntime(test *testing.T) string {
	test.Helper()
	sysroot := os.Getenv("WASI_SYSROOT")
	if sysroot == "" {
		test.Fatal("WASI_SYSROOT missing")
	}
	// The runtime compiles only with wasi-sdk 27's clang, refused by name otherwise, and its version keys the product.
	if _, wasiClangError := native_runtime.WasiClang(); wasiClangError != nil {
		test.Fatal(wasiClangError)
	}
	flags := wasiFlags(sysroot)
	variants := slices.Sorted(maps.Keys(strictWasiRuntimeVariants))
	inputs := build_cache.Inputs{
		Name: "strict-wasi-runtime",
		Files: []string{
			"go/compiler/native_runtime/c",
			"go/compiler/native/wasm_test.go",
			"go/compiler/native/split_units_test.go",
			"go/compiler/native/test_shard_test.go",
			"go/compiler/native_runtime/library.go",
			"go/compiler/native_runtime/runtime_request.go",
		},
		Flags:     slices.Clone(flags),
		Toolchain: []string{build_cache.Tool(wasiCompiler(), "--target=wasm32-wasi", "--version")},
	}
	for _, variant := range variants {
		inputs.Flags = append(
			inputs.Flags,
			fmt.Sprintf("variant %s %s", variant, strings.Join(strictWasiRuntimeVariants[variant], " ")),
		)
	}
	files, readRuntimeError := native_runtime.ReadRuntime(native_runtime.Sources, "c")
	if readRuntimeError != nil {
		test.Fatal(readRuntimeError)
	}
	// A planted runtime (ADAMIC_WASI_RUNTIME, for isolated mutants) lies outside the tree, so its content keys the
	// product. It is built for this machine alone.
	if alternate := os.Getenv("ADAMIC_WASI_RUNTIME"); alternate != "" {
		if files, readRuntimeError = native_runtime.ReadRuntime(os.DirFS(alternate), "."); readRuntimeError != nil {
			test.Fatal(readRuntimeError)
		}
		for _, file := range files {
			inputs.Flags = append(inputs.Flags, fmt.Sprintf("runtime %s %x", file.Name, sha256.Sum256(file.Contents)))
		}
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		for _, variant := range variants {
			destination := filepath.Join(directory, variant)
			if createDirectoryError := os.Mkdir(destination, 0o755); createDirectoryError != nil {
				return createDirectoryError
			}
			var sources []string
			for _, file := range files {
				if writeError := os.WriteFile(
					filepath.Join(destination, file.Name),
					file.Contents,
					0o644,
				); writeError != nil {
					return writeError
				}
				if strings.HasSuffix(file.Name, ".c") {
					sources = append(sources, file.Name)
				}
			}
			// Each unit compiles from inside the variant's directory, mapped, so no object names where it was built.
			compileFlags := append(
				append(slices.Clone(flags), strictWasiRuntimeVariants[variant]...),
				native_runtime.PrefixMaps(destination, "/adamic-runtime")...,
			)
			if eachInParallelError := eachInParallel(len(sources), func(index int) error {
				command := toolchain.CommandIn(
					destination,
					wasiCompiler(),
					append(slices.Clone(compileFlags), "-c", sources[index], "-o", sources[index]+".o")...,
				)
				if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
					return fmt.Errorf("compile %s %s: %w\n%s", variant, sources[index], combinedOutputError, output)
				}
				return nil
			}); eachInParallelError != nil {
				return eachInParallelError
			}
		}
		return nil
	})
}

// strictWasiRuntimeVariant is one variant of the strict runtime product: its directory, which holds the headers a
// module includes, and its objects in the runtime's order.
func strictWasiRuntimeVariant(test *testing.T, product, variant string) (string, []string) {
	test.Helper()
	if _, ok := strictWasiRuntimeVariants[variant]; !ok {
		test.Fatalf("no strict WASI runtime variant %q", variant)
	}
	directory := filepath.Join(product, variant)
	objects, globError := filepath.Glob(filepath.Join(directory, "*.c.o"))
	if globError != nil {
		test.Fatal(globError)
	}
	if len(objects) == 0 {
		test.Fatalf("strict WASI runtime %s holds no objects", variant)
	}
	return directory, objects
}

// TestProduct_StrictWasiRuntime builds the strict runtime the `WASI` units link, where they run, so the tree build
// builds it ahead. Opted in without WASI_SYSROOT, it fails rather than skipping (#p3rd3vn).
func TestProduct_StrictWasiRuntime(test *testing.T) {
	test.Parallel()
	wasitest.Require(test, "ADAMIC_TEST_WASI")
	strictWasiRuntime(test)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit00(test *testing.T) {
	runWasiUnit(test, 0)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit01(test *testing.T) {
	runWasiUnit(test, 1)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit02(test *testing.T) {
	runWasiUnit(test, 2)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit03(test *testing.T) {
	runWasiUnit(test, 3)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit04(test *testing.T) {
	runWasiUnit(test, 4)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit05(test *testing.T) {
	runWasiUnit(test, 5)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit06(test *testing.T) {
	runWasiUnit(test, 6)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit07(test *testing.T) {
	runWasiUnit(test, 7)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit08(test *testing.T) {
	runWasiUnit(test, 8)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit09(test *testing.T) {
	runWasiUnit(test, 9)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit10(test *testing.T) {
	runWasiUnit(test, 10)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit11(test *testing.T) {
	runWasiUnit(test, 11)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit12(test *testing.T) {
	runWasiUnit(test, 12)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit13(test *testing.T) {
	runWasiUnit(test, 13)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit14(test *testing.T) {
	runWasiUnit(test, 14)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit15(test *testing.T) {
	runWasiUnit(test, 15)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit16(test *testing.T) {
	runWasiUnit(test, 16)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit17(test *testing.T) {
	runWasiUnit(test, 17)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit18(test *testing.T) {
	runWasiUnit(test, 18)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit19(test *testing.T) {
	runWasiUnit(test, 19)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit20(test *testing.T) {
	runWasiUnit(test, 20)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit21(test *testing.T) {
	runWasiUnit(test, 21)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit22(test *testing.T) {
	runWasiUnit(test, 22)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit23(test *testing.T) {
	runWasiUnit(test, 23)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit24(test *testing.T) {
	runWasiUnit(test, 24)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit25(test *testing.T) {
	runWasiUnit(test, 25)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit26(test *testing.T) {
	runWasiUnit(test, 26)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit27(test *testing.T) {
	runWasiUnit(test, 27)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit28(test *testing.T) {
	runWasiUnit(test, 28)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit29(test *testing.T) {
	runWasiUnit(test, 29)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit30(test *testing.T) {
	runWasiUnit(test, 30)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit31(test *testing.T) {
	runWasiUnit(test, 31)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit32(test *testing.T) {
	runWasiUnit(test, 32)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit33(test *testing.T) {
	runWasiUnit(test, 33)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit34(test *testing.T) {
	runWasiUnit(test, 34)
}

// Not parallel: this unit changes process environment or uses the `WASI` toolchain.
func TestWasiUnit35(test *testing.T) {
	runWasiUnit(test, 35)
}

// Every `WASI` build in this file runs wasiCompiler: none names "clang", which toolchain resolves to the box's own
// clang rather than the SDK's beside WASI_SYSROOT, so a build of one and a key of the other could each work and
// disagree (#jzc9yne). Mutant: one site back to "clang".
func TestTheWasiBuildsNameNoBareClang(test *testing.T) {
	test.Parallel()
	files := token.NewFileSet()
	parsed, parseFileError := parser.ParseFile(files, "wasm_test.go", nil, parser.SkipObjectResolution)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	ast.Inspect(parsed, func(node ast.Node) bool {
		if literal, ok := node.(*ast.BasicLit); ok && literal.Kind == token.STRING && literal.Value == `"clang"` {
			test.Errorf("%s names bare clang: run wasiCompiler, the WASI SDK's", files.Position(literal.Pos()))
		}
		return true
	})
}

// The `ABI` adapter locates the source-qualified handler, independent of ordinals.
func wasiRequestHandler(code string) []string {
	return regexp.MustCompile(
		`static adamic_string \* (adamic_function_[A-Za-z0-9_]*handleRequest_[a-f0-9]{32})\(`,
	).FindStringSubmatch(code)
}
