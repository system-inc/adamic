package oracle

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
)

func programRegionLowered(test *testing.T, path string, enabled bool) *ir.Program {
	test.Helper()
	source, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerWithOptionsError := lower.LowerWithOptions(
		context.Background(),
		source,
		lower.Options{ProgramRegion: enabled},
	)
	var refused *lower.Refused
	if errors.As(lowerWithOptionsError, &refused) &&
		filepath.Base(path) == "optional.a" &&
		filepath.Base(filepath.Dir(path)) == "program_region" &&
		refused.What == "delete" {
		test.Skip("pending delete on optional fields: program_region/optional.a")
	}

	if lowerWithOptionsError != nil {
		test.Fatal(lowerWithOptionsError)
	}
	return program
}

func checkProgramRegion(test *testing.T, program *ir.Program, path string) []int {
	test.Helper()
	return checkProgramRegionMode(test, program, path, true)
}

func checkProgramRegionMode(test *testing.T, program *ir.Program, path string, enabled bool) []int {
	test.Helper()
	code := native.C(program)
	binary := filepath.Join(test.TempDir(), "program")
	if programRegionBuildError := programRegionBuild(
		test,
		code,
		binary,
		native_runtime.Options{ProgramRegion: enabled, Sanitize: true},
	); programRegionBuildError != nil {
		test.Fatal(programRegionBuildError)
	}
	oracle := onNode(test, path)
	if diff := disagreement(oracle, onJavaScriptBackend(test, program)); diff != "" {
		test.Fatalf("JavaScript backend: %s", diff)
	}
	plain := filepath.Join(test.TempDir(), "plain")
	if programRegionBuildError := programRegionBuild(
		test,
		code,
		plain,
		native_runtime.Options{ProgramRegion: enabled},
	); programRegionBuildError != nil {
		test.Fatal(programRegionBuildError)
	}
	if diff := disagreement(oracle, execute(test, plain)); diff != "" {
		test.Fatalf("native plain: %s", diff)
	}
	result := executeWith(test, []string{"ASAN_OPTIONS=detect_leaks=1"}, binary)
	if difference := disagreement(oracle, result); difference != "" {
		test.Fatalf("Program region: %s: %s", difference, result.stderr)
	}
	report, checkError := leak_check.Check(leak_check.Program{
		C: code, Sanitized: binary, Counted: filepath.Join(test.TempDir(), "counted"),
		BuildCounted: func(code, output string) error {
			return programRegionBuild(test, code, output, native_runtime.Options{ProgramRegion: enabled, Count: true})
		},
		Execute: func(environment []string, name string, arguments ...string) leak_check.Run {
			return leakRun(executeWith(test, environment, name, arguments...))
		},
	})
	if checkError != nil {
		test.Fatal(checkError)
	}
	if report != "" {
		test.Fatal(report)
	}
	countedBinary := filepath.Join(test.TempDir(), "counts")
	if programRegionBuildError := programRegionBuild(
		test,
		code,
		countedBinary,
		native_runtime.Options{ProgramRegion: enabled, Count: true},
	); programRegionBuildError != nil {
		test.Fatal(programRegionBuildError)
	}
	name, arguments := pinnedStack(countedBinary)
	counted := execute(test, name, arguments...)
	match := countsLine.FindSubmatch(counted.stderr)
	if counted.exitCode != 0 || match == nil {
		test.Fatalf("counts %d %s", counted.exitCode, counted.stderr)
	}
	counts := []int{}
	for _, field := range match[1:] {
		value, parseError := strconv.Atoi(string(field))
		if parseError != nil {
			test.Fatal(parseError)
		}
		counts = append(counts, value)
	}
	if counts[0] != counts[1]+counts[5] {
		test.Fatalf("not every member accounted: %s", counted.stderr)
	}
	test.Logf("%s", counted.stderr)
	return counts
}

func programRegionFixture(test *testing.T, name string) []int {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/program_region", name))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return checkProgramRegion(test, programRegionLowered(test, path, true), path)
}
func TestProgramRegionGraphParent(test *testing.T) {
	test.Parallel()
	programRegionFixture(test, "cycles_graph_parent.a")
}
func TestProgramRegionGraphRelations(test *testing.T) {
	test.Parallel()
	programRegionFixture(test, "cycles_graph_relations.a")
}
func TestProgramRegionGraphSymbols(test *testing.T) {
	test.Parallel()
	programRegionFixture(test, "cycles_graph_symbols.a")
}
func TestProgramRegionWeakParent(test *testing.T) {
	test.Parallel()
	programRegionFixture(test, "cycles_weak_parent.a")
}
func TestProgramRegionWeakRelations(test *testing.T) {
	test.Parallel()
	programRegionFixture(test, "cycles_weak_relations.a")
}
func TestProgramRegionWeakSymbols(test *testing.T) {
	test.Parallel()
	programRegionFixture(test, "cycles_weak_symbols.a")
}
func TestProgramRegionMillion(test *testing.T) {
	test.Parallel()
	programRegionFixture(test, "million.a")
}
func TestProgramRegionOptionalStorage(test *testing.T) {
	test.Parallel()
	programRegionPending(test, "testdata/program_region/optional.a", "delete")
}
func TestProgramRegionConstructor(test *testing.T) {
	test.Parallel()
	programRegionFixture(test, "constructor.a")
}
func TestProgramRegionOwnership(test *testing.T) {
	test.Parallel()
	counts := programRegionFixture(test, "program_region_ownership.a")
	if counts[5] != 2 {
		test.Fatalf("membership census: regions %d, want 2", counts[5])
	}
}
func TestProgramRegionCapturedCell(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "capture.a")
	source := `function make(): () => string {let current:(()=>string)|undefined=undefined;const result=()=>current===undefined?'empty':'set';current=result;return result;}console.log(make()());`
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	counts := checkProgramRegion(test, programRegionLowered(test, path, true), path)
	if counts[5] < 2 {
		test.Fatalf("closure and cell membership missing: %v", counts)
	}
}
