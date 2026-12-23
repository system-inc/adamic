package native

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/build_cache/location"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/listed_program"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Only witness tools map their disposable entry directory, through a keyed Go
// overlay. Shipped compilers and the ordinary command.test below keep the real
// directory, which TestDebugSourcePaths proves a debugger can open (#gd4csnt).
var debugWitnessMutations = []build_cache.Mutation{{
	File:   "go/compiler/native/native.go",
	Before: `return []string{"-fdebug-compilation-dir=" + options.DebugDirectory}`,
	After:  `return append([]string{"-fdebug-compilation-dir=" + options.DebugDirectory}, native_runtime.PrefixMaps(options.DebugDirectory, "/adamic-debug-witness")...)`,
}}

var debugBuildOptions = []native_runtime.Options{
	{Release: true},
	{Release: true, Debug: true},
	{Release: true, Debug: true, Sanitize: true},
}

// debugProductFlags are what a debug product built with options is flagged by: them, and each variable a build reads.
func debugProductFlags(options native_runtime.Options) []string {
	flags := append([]string{fmt.Sprintf("options=%+v", options)}, native_runtime.Flags(options)...)
	for _, variable := range []string{
		"ADAMIC_PROGRAM_REGION",
		"ADAMIC_NATIVE_SPLIT",
		"ADAMIC_NATIVE_JOBS",
		"CPATH",
		"C_INCLUDE_PATH",
		"SDKROOT",
		"MACOSX_DEPLOYMENT_TARGET",
	} {
		value, set := os.LookupEnv(variable)
		flags = append(flags, fmt.Sprintf("env:%s:set=%t:value=%s", variable, set, value))
	}
	return flags
}

// The compiler is linked into this test binary, so declare its inputs as values
// does. The fixtures and this recipe are under internal too. No assertion is
// cached: products hold executables only, and the consumer observes each run. A product that compiles a program of the
// tree takes debugReviewInputs, which names it.
func debugProductInputs(name string, options native_runtime.Options) build_cache.Inputs {
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	return build_cache.Inputs{
		Name:      name,
		Files:     append(compiler_inputs.Lowering(), "go/command/adamic"),
		Modules:   build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Flags:     debugProductFlags(options),
		Toolchain: []string{goruntime.Version(), build_cache.CompilerReport("clang")},
	}
}

// Toolchain commands deliberately drop ADAMIC_* variables. Pin both locations:
// Loom can hand a read-only cache and a separate writable output directory.
func debugCacheEnvironment(test *testing.T, environment []string) []string {
	test.Helper()
	if os.Getenv("ADAMIC_BUILD_CACHE_DIR") == "" {
		test.Fatal("debug products require the unit's ADAMIC_BUILD_CACHE_DIR; refusing the home cache (#phzhe68)")
	}
	cache, buildCacheError := location.BuildCache()
	if buildCacheError != nil {
		test.Fatal(buildCacheError)
	}
	output, outputError := location.Output()
	if outputError != nil {
		test.Fatal(outputError)
	}
	return append(environment, "ADAMIC_BUILD_CACHE_DIR="+cache, "ADAMIC_BUILD_OUTPUT_DIR="+output)
}

func debugProduct(test *testing.T, inputs build_cache.Inputs, build bool, recipe func(string) error) string {
	test.Helper()
	debugCacheEnvironment(test, nil)
	if build {
		return build_cache.Product(test, inputs, recipe)
	}
	directory, builtAheadError := build_cache.BuiltAhead(
		inputs,
		fmt.Errorf("debug product %s not built ahead; run TestProduct_Debug tests first", inputs.Name),
	)
	if builtAheadError != nil {
		test.Fatal(builtAheadError)
	}
	return directory
}

// debugReviewPrograms are the review programs a debug product is built from, by their folder. Every product of one
// names it, so the build floor reads what it's built from.
func debugReviewPrograms() []string {
	return []string{"go/tests/oracle/testdata/review/agree"}
}

// debugReviewInputs keys a review program's build as debugProductInputs does, and by the review programs too.
func debugReviewInputs(path string, mode int) build_cache.Inputs {
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	return build_cache.Inputs{
		Name:      fmt.Sprintf("debug-review-%d:%s", mode, filepath.ToSlash(path)),
		Files:     slices.Concat(compiler_inputs.Lowering(), debugReviewPrograms(), []string{"go/command/adamic"}),
		Modules:   build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Flags:     debugProductFlags(debugBuildOptions[mode]),
		Toolchain: []string{goruntime.Version(), build_cache.CompilerReport("clang")},
	}
}

// Mutant: the review programs not among the inputs' files, and an edit to the program keeps the key.
func TestADebugReviewProductIsKeyedByItsProgram(test *testing.T) {
	test.Parallel()
	const program = "go/tests/oracle/testdata/review/agree/cwd.a"
	inputs := debugReviewInputs("../../../"+program, 0)
	if checkKeyError := compiler_inputs.CheckKeyMovesWith(program, slices.Clone(inputs.Files), func(
		root string,
	) (string, error) {
		return build_cache.Key(root, inputs)
	}); checkKeyError != nil {
		test.Fatal(checkKeyError)
	}
}

func debugReviewProduct(test *testing.T, path string, mode int, build bool) string {
	test.Helper()
	options := debugBuildOptions[mode]
	if build {
		program := filepath.ToSlash(filepath.Join("go/compiler/native", path))
		listed_program.Checked(test, "../../..", debugReviewPrograms(), program)
	}
	return debugProduct(test, debugReviewInputs(path, mode), build, func(directory string) error {
		program, debugProgramError := debugProgram(test, path, options.Debug)
		if debugProgramError != nil {
			return debugProgramError
		}
		return Build(CWithOptions(program, EmitOptions{Options: options}), filepath.Join(directory, "program"), options)
	})
}

func runDebugReviewProducts(test *testing.T, shard, mode int) {
	for _, path := range debugFamilyPaths(reviewPrograms(test), shard, false) {
		if filepath.Dir(path) != "../../tests/oracle/testdata/review/agree" {
			continue
		}
		if _, statError := os.Stat(strings.TrimSuffix(path, filepath.Ext(path)) + ".pending"); statError == nil {
			continue
		}
		test.Run(filepath.Base(path), func(test *testing.T) {
			test.Parallel()
			directory := debugReviewProduct(test, path, mode, true)
			build_cache.RequireArtifacts(test, directory, build_cache.Artifact{Name: "program"})
		})
	}
}

// debugWitnessInputs are the inputs of a product named name whose build runs the witness compiler, compiler, holding
// that compiler's key in the tree at root: it's built from the command, which no compiler input names whole.
func debugWitnessInputs(root, name, compiler string) (build_cache.Inputs, error) {
	witness, witnessError := build_cache.GoBuildInInputs(
		"",
		compiler,
		"./go/command/adamic",
		nil,
		debugWitnessMutations,
	)
	if witnessError != nil {
		return build_cache.Inputs{}, witnessError
	}
	inputs := debugProductInputs(name, native_runtime.Options{Debug: true, Release: true})
	return build_cache.HoldingProducts(root, inputs, witness)
}

const (
	debugLinesCompiler   = "adamic-debug-lines"
	debugSharingCompiler = "adamic-debug-sharing"
)

// Mutant: the witness compiler not held, and no flag of either product names its key.
func TestAProductTheWitnessCompilerMakesHoldsItsKey(test *testing.T) {
	test.Parallel()
	root := build_cache.Absolute("<repository>")
	for _, compiler := range []string{debugLinesCompiler, debugSharingCompiler} {
		witness, witnessError := build_cache.GoBuildInInputs(
			"",
			compiler,
			"./go/command/adamic",
			nil,
			debugWitnessMutations,
		)
		if witnessError != nil {
			test.Fatal(witnessError)
		}
		key, keyError := build_cache.Key(root, witness)
		if keyError != nil {
			test.Fatal(keyError)
		}
		inputs, inputsError := debugWitnessInputs(root, "standin", compiler)
		if inputsError != nil {
			test.Fatal(inputsError)
		}
		if !slices.Contains(inputs.Flags, "product "+witness.Name+" "+key) {
			test.Errorf("a product %s makes doesn't hold its key", compiler)
		}
	}
}

func debugLineProduct(test *testing.T, build bool) string {
	test.Helper()
	inputs, inputsError := debugWitnessInputs(
		build_cache.Absolute("<repository>"),
		"debug-line-table",
		debugLinesCompiler,
	)
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	return debugProduct(test, inputs, build, func(directory string) error {
		compiler := build_cache.GoBuildInMutated(
			test,
			"",
			debugLinesCompiler,
			"./go/command/adamic",
			nil,
			debugWitnessMutations,
		)
		// Each copy builds a debug and a release program, so the witnesses below can
		// require both to match byte for byte across entry directories.
		for index, copy := range []string{"one", "two"} {
			entry := filepath.Join(directory, copy, "fixture.a")
			if createDirectoryError := os.MkdirAll(filepath.Dir(entry), 0o755); createDirectoryError != nil {
				return createDirectoryError
			}
			if writeError := os.WriteFile(entry, []byte(debugLineFixture), 0o644); writeError != nil {
				return writeError
			}
			for _, mode := range []struct {
				names []string
				flags []string
			}{
				{[]string{"program", "program-again"}, []string{"--debug"}},
				{[]string{"release", "release-again"}, nil},
			} {
				arguments := append(
					[]string{"build", entry, "-o", filepath.Join(directory, mode.names[index])},
					mode.flags...,
				)
				command := toolchain.CommandContextIn(test.Context(), "../../..", compiler, arguments...)
				command.Env = debugCacheEnvironment(test, command.Env)
				stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
				if captureError != nil {
					return fmt.Errorf("build %s: %w: %s%s", mode.names[index], captureError, stdout, stderr)
				}
			}
		}
		return nil
	})
}
func TestProduct_DebugLineTable(test *testing.T) { test.Parallel(); debugLineProduct(test, true) }

// Normalize only archive-irrelevant options. The program still receives its own
// absolute comp_dir, split setting and sanitizer fact unchanged.
func debugArchiveProduct(test *testing.T, options native_runtime.Options, build bool) string {
	test.Helper()
	options.DebugDirectory = ""
	options.Split, options.Jobs = false, 0
	if options.Sanitize || options.ThreadSanitize || options.Count {
		options.Release = false
	}
	request, runtimeRequestForError := native_runtime.RuntimeRequestFor(options)
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	inputs := debugProductInputs(fmt.Sprintf("debug-program-runtime:%+v", options), options)
	inputs.Flags = append(inputs.Flags, request.Portable...)
	directory := debugProduct(
		test,
		inputs,
		build,
		func(directory string) error { return request.Build(directory, 4, nil) },
	)
	return filepath.Join(directory, "runtime.a")
}
func TestProduct_DebugRuntimeRelease(test *testing.T) {
	test.Parallel()
	debugArchiveProduct(test, native_runtime.Options{Release: true}, true)
}
func TestProduct_DebugRuntimeSanitized(test *testing.T) {
	test.Parallel()
	debugArchiveProduct(test, native_runtime.Options{Sanitize: true}, true)
}
func TestProduct_DebugRuntimeDebug(test *testing.T) {
	test.Parallel()
	debugArchiveProduct(test, native_runtime.Options{Debug: true}, true)
}
func TestProduct_DebugRuntimeDebugSanitized(test *testing.T) {
	test.Parallel()
	debugArchiveProduct(test, native_runtime.Options{Debug: true, Sanitize: true}, true)
}

// debugCommandInputs are the debug build's and the command's two test binaries, by their products' keys in the tree at
// root: the build copies one and runs the other, and both link test helpers no compiler input names.
func debugCommandInputs(root string) (build_cache.Inputs, error) {
	const command = "./go/command/adamic"
	driver, driverError := build_cache.GoTestInputs("", "command.test", command, nil, nil)
	if driverError != nil {
		return build_cache.Inputs{}, driverError
	}
	witness, witnessError := build_cache.GoTestInputs("", "command-witness.test", command, nil, debugWitnessMutations)
	if witnessError != nil {
		return build_cache.Inputs{}, witnessError
	}
	inputs := debugProductInputs("debug-command-driver", native_runtime.Options{Debug: true})
	return build_cache.HoldingProducts(root, inputs, driver, witness)
}

// Mutant: neither test binary held, and an edit to a helper they link keeps the key.
func TestTheDebugCommandDriverIsKeyedByTheTestBinariesItCopies(test *testing.T) {
	test.Parallel()
	driver, driverError := build_cache.GoTestInputs("", "command.test", "./go/command/adamic", nil, nil)
	if driverError != nil {
		test.Fatal(driverError)
	}
	inputs := debugProductInputs("debug-command-driver", native_runtime.Options{Debug: true})
	const helper = "go/tests/helpers/child_guard/childguard.go"
	if checkKeyError := compiler_inputs.CheckKeyMovesWith(helper, slices.Concat(inputs.Files, driver.Files), func(
		root string,
	) (string, error) {
		held, inputsError := debugCommandInputs(root)
		if inputsError != nil {
			return "", inputsError
		}
		return build_cache.Key(root, held)
	}); checkKeyError != nil {
		test.Fatal(checkKeyError)
	}
}

func debugCommandProduct(test *testing.T, build bool) string {
	test.Helper()
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	inputs, inputsError := debugCommandInputs(root)
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	return debugProduct(test, inputs, build, func(directory string) error {
		driver := build_cache.GoTest(test, "", "command.test", "./go/command/adamic", nil)
		contents, readError := os.ReadFile(driver)
		if readError != nil {
			return readError
		}
		if writeError := child_guard.WriteProgram(
			filepath.Join(directory, "command.test"),
			contents,
		); writeError != nil {
			return writeError
		}
		// Read the runtime dependency in this build's window, so native's test units
		// fetch it as an upstream, rather than merely depending on producer order.
		witnessDriver := build_cache.GoTestMutated(
			test,
			"",
			"command-witness.test",
			"./go/command/adamic",
			nil,
			debugWitnessMutations,
		)
		for index, copy := range []string{"one", "two"} {
			entry := filepath.Join(directory, copy, "driver-witness.a")
			if createDirectoryError := os.MkdirAll(filepath.Dir(entry), 0o755); createDirectoryError != nil {
				return createDirectoryError
			}
			if writeError := os.WriteFile(entry, []byte("console.log('driver');\n"), 0o644); writeError != nil {
				return writeError
			}
			name := []string{"witness", "witness-again"}[index]
			command := exec.CommandContext(
				test.Context(),
				witnessDriver,
				"-test.run=^TestBuildDebugDriver$",
				"--",
				"build",
				entry,
				"-o",
				filepath.Join(directory, name),
				"--debug",
			)
			command.Dir = build_cache.Absolute("<repository>/go/command/adamic")
			command.Env = debugCacheEnvironment(test, append(os.Environ(), "ADAMIC_BUILD_DEBUG_DRIVER=1"))
			stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
			if captureError != nil {
				return fmt.Errorf("command driver: %w: %s%s", captureError, stdout, stderr)
			}
		}
		return nil
	})
}
func TestProduct_DebugCommandDriver(test *testing.T) {
	test.Parallel()
	debugCommandProduct(test, true)
}

// This proof intentionally starts with an empty raw runtime cache. Its expensive
// miss belongs to a built-ahead product; the unit rechecks the recorded log.
func debugSharingProduct(test *testing.T, build bool) string {
	test.Helper()
	inputs, inputsError := debugWitnessInputs(
		build_cache.Absolute("<repository>"),
		"debug-runtime-sharing",
		debugSharingCompiler,
	)
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	return debugProduct(test, inputs, build, func(directory string) (sharingError error) {
		compiler := build_cache.GoBuildInMutated(
			test,
			"",
			debugSharingCompiler,
			"./go/command/adamic",
			nil,
			debugWitnessMutations,
		)
		root := directory
		// The cold-cache witness stays under the unit's handed output, never `HOME`. It's the witness's scratch,
		// never the product's, so a cache that won't go fails the build rather than ship in it.
		cache := filepath.Join(directory, "raw-cache")
		defer func() {
			if removeError := os.RemoveAll(cache); removeError != nil {
				sharingError = errors.Join(sharingError, removeError)
			}
		}()
		for _, copy := range []string{"one", "two"} {
			entry := debugPathFixture(test, filepath.Join(root, copy))
			command := toolchain.CommandContextIn(
				test.Context(),
				"../../..",
				compiler,
				"build",
				entry,
				"-o",
				filepath.Join(filepath.Dir(entry), "program"),
				"--debug",
			)
			command.Env = append(
				command.Env,
				"ADAMIC_BUILD_CACHE_DIR="+cache,
				"ADAMIC_BUILD_OUTPUT_DIR="+cache,
				"ADAMIC_BUILD_LOG="+filepath.Join(directory, "build.log"),
				"ADAMIC_NATIVE_SPLIT=0",
			)
			stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
			if captureError != nil {
				return fmt.Errorf("runtime sharing build: %w: %s%s", captureError, stdout, stderr)
			}
		}
		// Keep the observed archive outcomes and keys, which the consumer checks,
		// without publishing wall-clock durations as part of this product's bytes.
		path := filepath.Join(directory, "build.log")
		contents, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		var outcomes strings.Builder
		for _, line := range strings.Split(string(contents), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 5 && fields[0] == "cArchive" {
				fmt.Fprintf(&outcomes, "%s 0.000\n", strings.Join(fields[:4], " "))
			}
		}
		return os.WriteFile(path, []byte(outcomes.String()), 0o644)
	})
}
func TestProduct_DebugRuntimeSharing(test *testing.T) {
	test.Parallel()
	debugSharingProduct(test, true)
}
