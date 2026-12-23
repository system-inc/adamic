package oracle

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

// programHostInputs are what the host binary is built from in the tree at root: the compiler, the program, the test
// code that builds it and archive, the runtime it links.
func programHostInputs(root string, enabled bool, archive build_cache.Inputs) (build_cache.Inputs, error) {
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
		Name: fmt.Sprint("program-host-counted-", enabled),
		Files: append(
			compiler_inputs.Lowering(),
			"go/tests/oracle/program_region_measure_test.go",
			"go/tests/oracle/program_region_products_test.go",
			"go/tests/oracle/program_region_test.go",
			"go/tests/typescript/fixtures/host/14_getCurrentDirectory.ts",
		),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
	}, archive)
}

func programHostMeasuredBuild(test *testing.T, enabled bool) string {
	test.Helper()
	options := native_runtime.Options{ProgramRegion: enabled, Count: true}
	features := []string{"ADAMIC_NODE_HOST"}
	inputs, inputsError := programHostInputs(
		repositoryRoot(test),
		enabled,
		programRegionArchive(test, options, features),
	)
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		absolute, absolutePathError := filepath.Abs("../typescript/fixtures/host/14_getCurrentDirectory.ts")
		if absolutePathError != nil {
			return absolutePathError
		}
		code := native.C(programRegionLowered(test, absolute, enabled))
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
		return programRegionBuild(test, code, filepath.Join(directory, "host"), options)
	})
}
func TestProduct_ProgramHostOn(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux RSS witness")
	}
	programHostMeasuredBuild(test, true)
}
func TestProduct_ProgramHostOff(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux RSS witness")
	}
	programHostMeasuredBuild(test, false)
}
func programHostMeasurement(test *testing.T, sample int) {
	test.Helper()
	if runtime.GOOS != "linux" {
		test.Skip("Linux getrusage measurement")
	}
	absolute, absolutePathError := filepath.Abs("../typescript/fixtures/host/14_getCurrentDirectory.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, absolute)
	for _, enabled := range []bool{false, true} {
		binary := filepath.Join(programHostMeasuredBuild(test, enabled), "host")
		name, arguments := pinnedStack("/bin/sh", "-c", `"$@" & child=$!; wait "$child"`, "rss", binary)
		started := time.Now()
		result := execute(test, name, arguments...)
		seconds := time.Since(started).Seconds()
		match := countsLine.FindSubmatch(result.stderr)
		rss := graphRss.FindSubmatch(result.stdout)
		if result.exitCode != truth.exitCode ||
			match == nil ||
			rss == nil ||
			string(graphRss.ReplaceAll(result.stdout, nil)) != string(truth.stdout) {
			test.Fatalf("host measurement disagrees with Node: %d %s %s", result.exitCode, result.stdout, result.stderr)
		}
		if report := leak_check.Unbalanced(leakRun(result)); report != "" {
			test.Fatal(report)
		}
		test.Logf(
			"sample=%d Program=%t retains=%s releases=%s peak-live=%s peak-RSS-KiB=%s seconds=%.6f",
			sample,
			enabled,
			match[3],
			match[4],
			match[5],
			rss[1],
			seconds,
		)
	}
}
func TestProgramRegionHostMeasurement0(test *testing.T) {
	test.Parallel()
	programHostMeasurement(test, 0)
}
func TestProgramRegionHostMeasurement1(test *testing.T) {
	test.Parallel()
	programHostMeasurement(test, 1)
}
func TestProgramRegionHostMeasurement2(test *testing.T) {
	test.Parallel()
	programHostMeasurement(test, 2)
}
func TestProgramRegionHostMeasurement3(test *testing.T) {
	test.Parallel()
	programHostMeasurement(test, 3)
}
func TestProgramRegionHostMeasurement4(test *testing.T) {
	test.Parallel()
	programHostMeasurement(test, 4)
}
