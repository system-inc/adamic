package oracle

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

func programParseBuild(test *testing.T, enabled bool) string {
	return programParseBuildKind(test, enabled, false)
}

// programParseBuildInputs are what a parse binary is built from: all its C is made from (programParseSourceInputs),
// since the binary's key says nothing of the product it reads that C out of, the test code that builds it, and archive,
// the runtime it links, by its key in the tree at root.
func programParseBuildInputs(
	root string,
	enabled, sanitized bool,
	archive build_cache.Inputs,
) (build_cache.Inputs, error) {
	inputs := programParseSourceInputs(enabled)
	inputs.Name = fmt.Sprint("program-parse-", enabled, "-", sanitized)
	inputs.Files = append(inputs.Files, "go/tests/oracle/program_region_products_test.go")
	return build_cache.HoldingProducts(root, inputs, programParseSourceInputs(enabled), archive)
}

// An edit to a tsc package the compiler links can move the C a parse binary is compiled from, so it moves the binary's
// key too. Mutant: go/compiler and go/internal alone in place of the C's inputs, and that edit keeps the key.
func TestAParseBinaryIsKeyedByWhatMakesItsSource(test *testing.T) {
	test.Parallel()
	own := []string{
		"go/tests/oracle/program_region_parse_test.go",
		"go/tests/oracle/program_region_products_test.go",
		"go/tests/oracle/testdata/program_region",
	}
	if checkKeyError := compiler_inputs.CheckKey(own, func(root string) (string, error) {
		inputs, inputsError := programParseBuildInputs(root, true, false, build_cache.Inputs{Name: "archive"})
		if inputsError != nil {
			return "", inputsError
		}
		return build_cache.Key(root, inputs)
	}); checkKeyError != nil {
		test.Fatal(checkKeyError)
	}
}

func programParseBuildKind(test *testing.T, enabled, sanitized bool) string {
	test.Helper()
	options := native_runtime.Options{ProgramRegion: enabled, Sanitize: sanitized, Count: !sanitized}
	features := []string{"ADAMIC_CLOSURE_CONVENTION", "ADAMIC_CLOSURE_DISCARDS"}
	inputs, inputsError := programParseBuildInputs(
		repositoryRoot(test),
		enabled,
		sanitized,
		linkedArchive(test, options, features),
	)
	if inputsError != nil {
		test.Fatal(inputsError)
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		data, readError := os.ReadFile(filepath.Join(programParseLower(test, enabled), "code.c"))
		if readError != nil {
			return readError
		}
		code := string(data)
		at := strings.LastIndex(code, "\treturn adamic_host_exit_status();")
		if at < 0 {
			return fmt.Errorf("main return missing")
		}
		code = "#include <sys/resource.h>\n#include <stdio.h>\n" +
			code[:at] +
			"\tstruct rusage graph_usage; getrusage(RUSAGE_SELF, &graph_usage); printf(\"graph_peak_rss_kib " +
			"%ld\\n\", graph_usage.ru_maxrss);\n" +
			code[at:]
		if featuresError := turnsOnNamed(code, features); featuresError != nil {
			return featuresError
		}
		return programRegionBuild(test, code, filepath.Join(directory, "parse"), options)
	})
}
func TestProduct_ProgramParseOn(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux RSS witness")
	}
	programParseBuild(test, true)
}
func TestProduct_ProgramParseOff(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux RSS witness")
	}
	programParseBuild(test, false)
}

func programParseArguments(test *testing.T) []string {
	test.Helper()
	source := programRegionSource(test)
	var manifest struct{ Files []struct{ Path string } }
	data, readError := os.ReadFile("testdata/program_region/parse_manifest.json")
	if readError != nil {
		test.Fatal(readError)
	}
	if decodeError := json.Unmarshal(data, &manifest); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(manifest.Files) != 77 {
		test.Fatal("parse input inventory changed")
	}
	lines := []string{}
	for _, file := range manifest.Files {
		lines = append(lines, filepath.Join(source, strings.TrimPrefix(file.Path, "typescript/")))
	}
	path := filepath.Join(test.TempDir(), "manifest")
	if writeError := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	return []string{"--manifest", path, "--count"}
}
func programParseMeasurement(test *testing.T, sample int) {
	test.Helper()
	if runtime.GOOS != "linux" {
		test.Skip("Linux getrusage measurement")
	}
	parseArguments := programParseArguments(test)
	absolute, absolutePathError := filepath.Abs("testdata/program_region/parse.a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := execute(
		test,
		"node",
		append(
			[]string{"--disable-warning=ExperimentalWarning", "node/node.mjs", absolute},
			parseArguments...,
		)...,
	)
	if truth.exitCode != 0 {
		test.Fatalf("source Node parse: %d %s", truth.exitCode, truth.stderr)
	}
	for _, enabled := range []bool{false, true} {
		binary := filepath.Join(programParseBuild(test, enabled), "parse")
		name, argv := pinnedStack("/bin/sh", "-c", `"$@" & child=$!; wait "$child"`, "rss", binary)
		started := time.Now()
		result := execute(test, name, append(argv, parseArguments...)...)
		seconds := time.Since(started).Seconds()
		match := countsLine.FindSubmatch(result.stderr)
		rss := graphRss.FindSubmatch(result.stdout)
		if result.exitCode != 0 || match == nil || rss == nil {
			test.Fatalf("parse measurement: %d %s %s", result.exitCode, result.stdout, result.stderr)
		}
		if string(graphRss.ReplaceAll(result.stdout, nil)) != string(truth.stdout) {
			test.Fatalf("parse disagrees: %s", result.stdout)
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
func TestProgramRegionParseMeasurement0(test *testing.T) {
	test.Parallel()
	programParseMeasurement(test, 0)
}
func TestProgramRegionParseMeasurement1(test *testing.T) {
	test.Parallel()
	programParseMeasurement(test, 1)
}
func TestProgramRegionParseMeasurement2(test *testing.T) {
	test.Parallel()
	programParseMeasurement(test, 2)
}
func TestProgramRegionParseMeasurement3(test *testing.T) {
	test.Parallel()
	programParseMeasurement(test, 3)
}
func TestProgramRegionParseMeasurement4(test *testing.T) {
	test.Parallel()
	programParseMeasurement(test, 4)
}

func TestProduct_ProgramParseSanitizedOn(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux RSS witness")
	}
	programParseBuildKind(test, true, true)
}
func TestProduct_ProgramParseSanitizedOff(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux RSS witness")
	}
	programParseBuildKind(test, false, true)
}

// programParseSourceInputs are what the parse program's C and JavaScript are made from.
func programParseSourceInputs(enabled bool) build_cache.Inputs {
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	return build_cache.Inputs{
		Name: fmt.Sprint("program-parse-source-", enabled),
		Files: append(
			compiler_inputs.Lowering(),
			"go/tests/oracle/program_region_parse_test.go",
			"go/tests/oracle/testdata/program_region",
		),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
	}
}

func programParseLower(test *testing.T, enabled bool) string {
	test.Helper()
	return build_cache.Product(test, programParseSourceInputs(enabled), func(directory string) error {
		source, loadError := load.Load([]string{"testdata/program_region/parse.a"})
		if loadError != nil {
			return loadError
		}
		program, lowerWithOptionsError := lower.LowerWithOptions(
			context.Background(),
			source,
			lower.Options{ProgramRegion: enabled},
		)
		if lowerWithOptionsError != nil {
			return lowerWithOptionsError
		}
		if len(program.ProgramTypes) != 0 {
			return fmt.Errorf("acyclic parser selected members")
		}
		if writeError := os.WriteFile(
			filepath.Join(directory, "code.c"),
			[]byte(native.C(program)),
			0o600,
		); writeError != nil {
			return writeError
		}
		return os.WriteFile(filepath.Join(directory, "program.mjs"), []byte(javascript.JavaScript(program)), 0o600)
	})
}
func TestProduct_ProgramParseLowerOn(test *testing.T) { test.Parallel(); programParseLower(test, true) }
func TestProduct_ProgramParseLowerOff(test *testing.T) {
	test.Parallel()
	programParseLower(test, false)
}
