package json

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/compiler_inputs"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// Every native build json's ordinary tests run is a keyed product built ahead by a TestProduct_ of its own, so no
// ordinary test compiles C (#tze35sy, Loom's build law). Built inside the tests they were most of json#1/23's time:
// TestCachedWidthMutantIsCaught 33 to 40 s, TestAdditionalJsonBoundaries 20 to 22 s, TestClosedEmptyFallbackGap 9 to
// 10 s (Loom's uploaded test logs, Cloud and Home, Oct 18). The unmutated port's builds are portMatchesProduct's.

// cachedWidthMutant is TestCachedWidthMutantIsCaught's mutant, which it runs as a release build.
var cachedWidthMutant = printerMutation{"zero cached width", "doc.ts", "width: stringWidth(text)", "width: 0"}

// formatterMutants are TestThreePortMutantsAreCaught's mutants, which it runs as sanitized builds.
var formatterMutants = []printerMutation{
	{
		"missing final newline",
		"formatter.ts",
		"printer.docs.concat([document, printer.docs.line(false, true)])",
		"document",
	},
	{"missing colon space", "formatter.ts", "documents.text(': ')", "documents.text(':')"},
	{"wrong filename parser", "formatter.ts", "base === 'package.json'", "base === 'other-package.json'"},
}

// Not parallel: native.Build writes the shared user cache directory adamic/runtime (and adamic/units when split builds
// are enabled).
func TestProduct_JsonCachedWidthMutantRelease(test *testing.T) {
	requireNativePort(test, mutantPortProduct(test, cachedWidthMutant, native_runtime.Options{}))
}

// Not parallel: native.Build writes the shared user cache directory adamic/runtime (and adamic/units when split builds
// are enabled).
func TestProduct_JsonFormatterMutantSanitized_0(test *testing.T) {
	requireNativePort(test, mutantPortProduct(test, formatterMutants[0], native_runtime.Options{Sanitize: true}))
}

// Not parallel: native.Build writes the shared user cache directory adamic/runtime (and adamic/units when split builds
// are enabled).
func TestProduct_JsonFormatterMutantSanitized_1(test *testing.T) {
	requireNativePort(test, mutantPortProduct(test, formatterMutants[1], native_runtime.Options{Sanitize: true}))
}

// Not parallel: native.Build writes the shared user cache directory adamic/runtime (and adamic/units when split builds
// are enabled).
func TestProduct_JsonFormatterMutantSanitized_2(test *testing.T) {
	requireNativePort(test, mutantPortProduct(test, formatterMutants[2], native_runtime.Options{Sanitize: true}))
}

// Not parallel: native.Build writes the shared user cache directory adamic/runtime (and adamic/units when split builds
// are enabled).
func TestProduct_JsonEmptyFallbackGapSanitized(test *testing.T) {
	requireNativePort(test, gapPortProduct(test, "emptyFallback.ts", native_runtime.Options{Sanitize: true}))
}

// Not parallel: native.Build writes the shared user cache directory adamic/runtime (and adamic/units when split builds
// are enabled).
func TestProduct_JsonMultiplePushGapSanitized(test *testing.T) {
	requireNativePort(test, gapPortProduct(test, "multiplePush.ts", native_runtime.Options{Sanitize: true}))
}

func requireNativePort(test *testing.T, directory string) {
	test.Helper()
	build_cache.RequireArtifacts(test, directory, build_cache.Artifact{Name: "port"})
}

// mutantPortProduct is the port with mutation applied, lowered in this process and built by clang with options: keyed,
// as json's lowered port is, by the compiler and the port's sources, with this file, the mutation and the native build.
// buildJSONLoweredPortMutation refuses a mutation that doesn't change exactly one place.
func mutantPortProduct(test *testing.T, mutation printerMutation, options native_runtime.Options) string {
	test.Helper()
	inputs := jsonLoweredPortInputs()
	inputs.Name = fmt.Sprintf("json %s mutant native %s", mutation.name, nativeBuildName(options))
	inputs.Files = append(inputs.Files, "stage1/cohere/json/native_products_test.go")
	inputs.Flags = append(inputs.Flags, fmt.Sprintf("mutation=%s:%q=>%q", mutation.file, mutation.from, mutation.to))
	inputs.Flags = append(inputs.Flags, nativeBuildFlags(options)...)
	inputs.Toolchain = append(inputs.Toolchain, build_cache.CompilerReport("clang"))
	return build_cache.Product(test, inputs, func(directory string) error {
		source := filepath.Join(directory, "source")
		if createDirectoryError := os.Mkdir(source, 0o755); createDirectoryError != nil {
			return createDirectoryError
		}
		// The build reads the mutation through a pointer to its own copy, so mutation stays what the caller passed.
		appliedMutation := mutation
		if buildJsonLoweredPortMutationError := buildJsonLoweredPortMutation(
			source,
			&appliedMutation,
		); buildJsonLoweredPortMutationError != nil {
			return buildJsonLoweredPortMutationError
		}
		content, readError := os.ReadFile(filepath.Join(source, "main.c"))
		if readError != nil {
			return readError
		}
		return native.Build(string(content), filepath.Join(directory, "port"), options)
	})
}

// gapPortProduct is gaps/<file> lowered in this process and built by clang with options, keyed by the compiler, the
// gap's source and the native build.
func gapPortProduct(test *testing.T, file string, options native_runtime.Options) string {
	test.Helper()
	inputs := build_cache.Inputs{
		Name: fmt.Sprintf("json gap %s native %s", file, nativeBuildName(options)),
		Files: append(
			compiler_inputs.Lowering(),
			"stage1/cohere/json/gaps/"+file,
			"stage1/cohere/json/native_products_test.go",
		),
		Flags:     append([]string{"load.Load", "lower.Lower", "native.C"}, nativeBuildFlags(options)...),
		Toolchain: []string{runtime.Version(), build_cache.CompilerReport("clang")},
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		path, absolutePathError := filepath.Abs(filepath.Join("gaps", file))
		if absolutePathError != nil {
			return absolutePathError
		}
		program, loadError := load.Load([]string{path})
		if loadError != nil {
			return fmt.Errorf("Load: %w", loadError)
		}
		lowered, lowerError := lower.Lower(context.Background(), program)
		if lowerError != nil {
			return fmt.Errorf("Lower: %w", lowerError)
		}
		return native.Build(native.C(lowered), filepath.Join(directory, "port"), options)
	})
}

func nativeBuildName(options native_runtime.Options) string {
	if options.Sanitize {
		return "sanitized"
	}
	return "release"
}

// nativeBuildFlags are what a native build's output depends on beyond its C: the options, clang's flags, and the
// environment native.Build and clang read.
func nativeBuildFlags(options native_runtime.Options) []string {
	flags := append([]string{fmt.Sprintf("options=%+v", options)}, native_runtime.Flags(options)...)
	return append(flags, jsonBuildEnvironment(
		"ADAMIC_NATIVE_SPLIT",
		"CPATH",
		"C_INCLUDE_PATH",
		"LIBRARY_PATH",
		"SDKROOT",
		"MACOSX_DEPLOYMENT_TARGET",
	)...)
}

// sanitizedRun runs a sanitized build with leak detection off, as the oracle does; leaks is its own run.
func sanitizedRun(test *testing.T, binary string, arguments ...string) run {
	test.Helper()
	var environment []string
	if runtime.GOOS == "linux" {
		environment = []string{"ASAN_OPTIONS=detect_leaks=0"}
	}
	return execute(test, environment, binary, arguments...)
}
