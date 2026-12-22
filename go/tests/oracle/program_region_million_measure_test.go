package oracle

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// programMillionInputs are what a million binary is built from in the tree at root: the compiler, the program, the test
// code that builds it and archive, the runtime it links.
func programMillionInputs(
	root string,
	enabled, sanitized bool,
	archive build_cache.Inputs,
) (build_cache.Inputs, error) {
	// Reads: go/compiler/lower/*
	// Reads: go/compiler/native/*
	// Reads: go/compiler/native_runtime/*
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	return build_cache.HoldingProducts(root, build_cache.Inputs{
		Name: fmt.Sprint("program-million-measured-", enabled, "-", sanitized),
		Files: append(
			compiler_inputs.Lowering(),
			"go/tests/oracle/program_region_million_measure_test.go",
			"go/tests/oracle/program_region_products_test.go",
			"go/tests/oracle/program_region_test.go",
			"go/tests/oracle/testdata/program_region/million.a",
		),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
	}, archive)
}

func programMillionMeasured(test *testing.T, enabled, sanitized bool) string {
	test.Helper()
	options := native_runtime.Options{Count: !sanitized, Sanitize: sanitized, ProgramRegion: enabled}
	var features []string
	inputs, inputsError := programMillionInputs(
		repositoryRoot(test),
		enabled,
		sanitized,
		programRegionArchive(test, options, features),
	)
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		path, absolutePathError := filepath.Abs("testdata/program_region/million.a")
		if absolutePathError != nil {
			return absolutePathError
		}
		code := native.C(programRegionLowered(test, path, enabled))
		at := strings.LastIndex(code, "\treturn adamic_host_exit_status();")
		if at < 0 {
			return fmt.Errorf("main return missing")
		}
		code = "#include <sys/resource.h>\n#include <stdio.h>\n" +
			code[:at] +
			"\tstruct rusage graph_usage; getrusage(RUSAGE_SELF, &graph_usage); printf(\"graph_peak_rss_kib " +
			"%ld\\n\", graph_usage.ru_maxrss);\n" +
			code[at:]
		if featuresError := programRegionFeatures(code, features); featuresError != nil {
			return featuresError
		}
		return programRegionBuild(test, code, filepath.Join(directory, "million"), options)
	})
}

func programMillionMeasurement(test *testing.T, enabled, sanitized bool) {
	test.Helper()
	if runtime.GOOS != "linux" {
		test.Skip("Linux RSS witness")
	}
	path, absolutePathError := filepath.Abs("testdata/program_region/million.a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := execute(
		test,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
		path,
	)
	binary := filepath.Join(programMillionMeasured(test, enabled, sanitized), "million")
	result := executeWith(test, []string{"ASAN_OPTIONS=detect_leaks=1"}, binary)
	rss := graphRss.FindSubmatch(result.stdout)
	if rss == nil {
		test.Fatalf("missing peak RSS: %s", result.stdout)
	}
	actual := result
	actual.stdout = graphRss.ReplaceAll(actual.stdout, nil)
	actual.stderr = regexp.MustCompile(`(?m)^adamic: (counts|graph region|graph counts):[^\n]*\n`).ReplaceAll(
		actual.stderr,
		nil,
	)
	if difference := disagreement(truth, actual); difference != "" {
		test.Fatalf("Program=%t sanitized=%t: %s: %s", enabled, sanitized, difference, result.stderr)
	}
	if !sanitized {
		if report := leak_check.Unbalanced(leakRun(result)); report != "" {
			test.Fatal(report)
		}
	}
	test.Logf("Program=%t sanitized=%t peak-RSS-KiB=%s %s", enabled, sanitized, rss[1], result.stderr)
}
func TestProduct_ProgramMillionMeasuredOff(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux RSS witness")
	}
	programMillionMeasured(test, false, false)
}
func TestProgramRegionMillionMeasurementsOff(test *testing.T) {
	test.Parallel()
	programMillionMeasurement(test, false, false)
}
func TestProduct_ProgramMillionMeasuredSanitizedOff(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux RSS witness")
	}
	programMillionMeasured(test, false, true)
}
func TestProgramRegionMillionMeasurementsSanitizedOff(test *testing.T) {
	test.Parallel()
	programMillionMeasurement(test, false, true)
}
func TestProduct_ProgramMillionMeasuredOn(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux RSS witness")
	}
	programMillionMeasured(test, true, false)
}
func TestProgramRegionMillionMeasurementsOn(test *testing.T) {
	test.Parallel()
	programMillionMeasurement(test, true, false)
}
func TestProduct_ProgramMillionMeasuredSanitizedOn(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux RSS witness")
	}
	programMillionMeasured(test, true, true)
}
func TestProgramRegionMillionMeasurementsSanitizedOn(test *testing.T) {
	test.Parallel()
	programMillionMeasurement(test, true, true)
}
