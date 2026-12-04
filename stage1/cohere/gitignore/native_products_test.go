package gitignore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/compiler_inputs"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// Every sanitized build TestEachGapStandsWhereGapsMdSaysItDoes and TestPathAnswersAsGosPathPackage run is a keyed
// product built ahead by a TestProduct_ of its own, so neither test compiles C (#tze35sy, Loom's build law): seventeen
// clang builds, ten closed gaps and the path sweep with each of its six mutants, were made inside the tests.

func TestProduct_GitignoreGapsSanitized(test *testing.T) {
	test.Parallel()
	for _, gap := range gaps {
		if !gap.open {
			requirePort(test, gapSanitized(test, gap.path))
		}
	}
}

func TestProduct_GitignorePathSweepsSanitized(test *testing.T) {
	test.Parallel()
	requirePort(test, pathSweepSanitized(test, pathMutant{}))
	for _, mutant := range pathMutants {
		requirePort(test, pathSweepSanitized(test, mutant))
	}
}

func requirePort(test *testing.T, directory string) {
	test.Helper()
	build_cache.RequireArtifacts(test, directory, build_cache.Artifact{Name: "port"})
}

// gapSanitized is the closed gap at path, relative to this package, lowered in this process and built by clang under
// the sanitizers, keyed by the compiler's paths, the gap's source and the native build.
func gapSanitized(test *testing.T, path string) string {
	test.Helper()
	inputs := sanitizedInputs("gitignore gap "+path+" native sanitized", "stage1/cohere/gitignore/"+path)
	return build_cache.Product(test, inputs, func(directory string) error {
		entry, absolutePathError := filepath.Abs(path)
		if absolutePathError != nil {
			return absolutePathError
		}
		return buildSanitized(entry, directory)
	})
}

// pathSweepSanitized is pathsweep.ts over path.ts with mutant applied (none when mutant.from is empty), lowered in
// this process and built by clang under the sanitizers, keyed by the compiler's paths, both sources, the mutation and
// the native build. A mutation that doesn't change exactly one place in path.ts is refused.
func pathSweepSanitized(test *testing.T, mutant pathMutant) string {
	test.Helper()
	name := "gitignore path sweep native sanitized"
	if mutant.from != "" {
		name = "gitignore path sweep mutant " + mutant.name + " native sanitized"
	}
	inputs := sanitizedInputs(name, "stage1/cohere/gitignore/path.ts", "stage1/cohere/gitignore/pathsweep.ts")
	inputs.Flags = append(inputs.Flags, fmt.Sprintf("mutation=path.ts:%q=>%q", mutant.from, mutant.to))
	return build_cache.Product(test, inputs, func(directory string) error {
		source := filepath.Join(directory, "source")
		if createDirectoryError := os.Mkdir(source, 0o755); createDirectoryError != nil {
			return createDirectoryError
		}
		for _, name := range []string{"path.ts", "pathsweep.ts"} {
			contents, readError := os.ReadFile(name)
			if readError != nil {
				return readError
			}
			text := string(contents)
			if mutant.from != "" && name == "path.ts" {
				if strings.Count(text, mutant.from) != 1 {
					return fmt.Errorf("the mutant must change exactly one place in path.ts: %q", mutant.from)
				}
				text = strings.Replace(text, mutant.from, mutant.to, 1)
			}
			if writeError := os.WriteFile(filepath.Join(source, name), []byte(text), 0o644); writeError != nil {
				return writeError
			}
		}
		return buildSanitized(filepath.Join(source, "pathsweep.ts"), directory)
	})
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
		Files:     append(files, "stage1/cohere/gitignore/native_products_test.go"),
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
