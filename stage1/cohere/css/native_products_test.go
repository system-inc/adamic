package css

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/compiler_inputs"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// Every sanitized build the closed gaps' tests, TestTheCanonicalRangeChecksCanFail and TestCssPrinterByteSlicesMatchGo
// run is a keyed product built ahead by a TestProduct_ of its own, so none of them compiles C (#tze35sy, Loom's build
// law): seven clang builds, four closed gaps, the raw and composed range guards and the byte slices, were made inside
// the tests.

func TestProduct_CssGapsSanitized(test *testing.T) {
	test.Parallel()
	for _, path := range []string{
		"gaps/1_regex_and_value_tree.ts",
		"gaps/3_optional_boolean_condition.ts",
		"gaps/4_empty_array_union.ts",
		"gaps/6_printer_regex_tree.ts",
	} {
		requirePort(test, programSanitized(test, path))
	}
}

func TestProduct_CssRangeGuardsSanitized(test *testing.T) {
	test.Parallel()
	for _, path := range []string{"testdata/range_guard.ts", "testdata/composition_range_guard.ts"} {
		requirePort(test, programSanitized(test, path))
	}
}

func TestProduct_CssByteSlicesSanitized(test *testing.T) {
	test.Parallel()
	requirePort(test, programSanitized(test, "testdata/byte_slices.ts"))
}

func requirePort(test *testing.T, directory string) {
	test.Helper()
	build_cache.RequireArtifacts(test, directory, build_cache.Artifact{Name: "port"})
}

// programSanitized is the program at path, relative to this package, lowered in this process and built by clang under
// the sanitizers, keyed by the compiler's paths, the program's import closure and the native build.
func programSanitized(test *testing.T, path string) string {
	test.Helper()
	inputs := sanitizedInputs("css "+path+" native sanitized", importClosure(test, path)...)
	return build_cache.Product(test, inputs, func(directory string) error {
		entry, absolutePathError := filepath.Abs(path)
		if absolutePathError != nil {
			return absolutePathError
		}
		return buildSanitized(entry, directory)
	})
}

// relativeImport is a relative specifier a source imports or re-exports from.
var relativeImport = regexp.MustCompile(`(?:from|import)\s+['"](\.[^'"]*)['"]`)

// importClosure is the program at path, relative to this package, and every source it imports, followed import by
// import, relative to the repository root and sorted: the sources its lowering reads beyond the compiler. It is read
// from the tree each time it keys, so a source that gains an import moves the key.
func importClosure(test *testing.T, path string) []string {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	entry, absolutePathError := filepath.Abs(path)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	seen := map[string]bool{}
	pending := []string{entry}
	for len(pending) > 0 {
		source := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[source] {
			continue
		}
		seen[source] = true
		contents, readError := os.ReadFile(source)
		if readError != nil {
			test.Fatal(readError)
		}
		for _, match := range relativeImport.FindAllStringSubmatch(string(contents), -1) {
			pending = append(pending, filepath.Join(filepath.Dir(source), match[1]))
		}
	}
	var sources []string
	for source := range seen {
		relative, relativePathError := filepath.Rel(root, source)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		sources = append(sources, filepath.ToSlash(relative))
	}
	sort.Strings(sources)
	return sources
}

// sanitizedInputs keys a sanitized build lowered in this process: the compiler is linked into this test binary, where
// no trace sees it read, so its paths are named (compiler_inputs.Lowering) beside the sources and this file, with the
// native options and flags, the environment native.Build and clang read, and clang's version.
func sanitizedInputs(name string, sources ...string) build_cache.Inputs {
	options := native_runtime.Options{Sanitize: true}
	flags := append(
		[]string{"load.Load", "lower.Lower", "native.C", fmt.Sprintf("options=%+v", options)},
		native_runtime.Flags(options)...,
	)
	for _, variable := range []string{
		"ADAMIC_NATIVE_SPLIT",
		"CPATH",
		"C_INCLUDE_PATH",
		"LIBRARY_PATH",
		"SDKROOT",
		"MACOSX_DEPLOYMENT_TARGET",
	} {
		value, set := os.LookupEnv(variable)
		flags = append(flags, fmt.Sprintf("env:%s:set=%t:value=%s", variable, set, value))
	}
	files := append(compiler_inputs.Lowering(), sources...)
	return build_cache.Inputs{
		Name:      name,
		Files:     append(files, "stage1/cohere/css/native_products_test.go"),
		Flags:     flags,
		Toolchain: []string{runtime.Version(), build_cache.CompilerReport("clang")},
	}
}

// buildSanitized lowers the program at entry and builds it under the sanitizers as directory/port.
func buildSanitized(entry, directory string) error {
	program, loadError := load.Load([]string{entry})
	if loadError != nil {
		return fmt.Errorf("Load: %w", loadError)
	}
	lowered, lowerError := lower.Lower(context.Background(), program)
	if lowerError != nil {
		return fmt.Errorf("Lower: %w", lowerError)
	}
	return native.Build(native.C(lowered), filepath.Join(directory, "port"), native_runtime.Options{Sanitize: true})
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
