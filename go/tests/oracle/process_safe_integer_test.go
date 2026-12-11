package oracle

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func TestProcessExitSafeInteger_000(test *testing.T) {
	test.Parallel()
	processExitSafeInteger(test, 0)
}
func TestProcessExitSafeInteger_001(test *testing.T) {
	test.Parallel()
	processExitSafeInteger(test, 1)
}
func TestProcessExitSafeInteger_002(test *testing.T) {
	test.Parallel()
	processExitSafeInteger(test, 2)
}
func TestProcessExitSafeIntegerRangeMutant(test *testing.T) {
	test.Parallel()
	processExitSafeInteger(test, 3)
}
func TestProcessExitSafeIntegerFormatMutant(test *testing.T) {
	test.Parallel()
	processExitSafeInteger(test, 4)
}
func TestProcessExitSafeIntegerScientificMutant(test *testing.T) {
	test.Parallel()
	processExitSafeInteger(test, 5)
}

func processExitSafeInteger(test *testing.T, shard int) {
	test.Helper()
	values := []float64{math.Pow(2, 53), -math.Pow(2, 53), 1e21, -1e21, 1.2e21, 1e100, -1e100, math.MaxFloat64}
	if shard >= 3 {
		values = values[:1]
	}
	if shard == 5 {
		values = []float64{1e100}
	}
	for _, value := range values {
		source := fmt.Sprintf(
			"process.exitCode=7;try{process.exitCode=%g;}catch(error){console.log(error.code);console.log(error.message);}process.exitCode=0;",
			value,
		)
		path := filepath.Join(test.TempDir(), "main.a")
		if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		truth := onNodeWith(test, inputRun{}, path)
		if truth.exitCode != 0 ||
			len(truth.stderr) != 0 ||
			!strings.HasPrefix(string(truth.stdout), "ERR_OUT_OF_RANGE\n") {
			test.Fatalf("unexpected Node safe-integer contract: %+v", truth)
		}
		setter := func(number float64) ir.Statement {
			return ir.Evaluate{Value: ir.ProcessCall{
				Operation: "setExitCode",
				Of:        ir.MaybeNumber,
				Arguments: []ir.Expression{ir.MaybeOf{Of: ir.MaybeNumber, Value: ir.NumberConstant{Value: number}}},
			}}
		}
		program := &ir.Program{
			Source: "process-exit-safe-integer.a",
			Locals: []ir.Local{{Name: "error", Type: ir.Object, Function: -1}},
		}
		program.Main = []ir.Statement{
			setter(7),
			ir.Try{HasCatch: true, CatchLocal: 0, Body: []ir.Statement{setter(value)}, Catch: []ir.Statement{
				ir.WriteLine{
					Stream: ir.Stdout,
					Value:  ir.Property{Object: ir.Read{Local: 0, Of: ir.Object}, Name: "code", Of: ir.String},
				},
				ir.WriteLine{
					Stream: ir.Stdout,
					Value:  ir.Property{Object: ir.Read{Local: 0, Of: ir.Object}, Name: "message", Of: ir.String},
				},
			}},
			setter(0),
		}
		if shard < 3 {
			processExitSafeIntegerAgreement(test, program, truth, shard, value)
			continue
		}
		data, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/process.c"))
		if readError != nil {
			test.Fatal(readError)
		}
		implementation := string(data)
		if shard == 5 {
			implementation = processExitSafeIntegerGroupingMutant(test, implementation)
		} else {
			before, after := "bool range = integer && fabs(code.number) > 9007199254740991.0;", "bool range = false;"
			if shard == 4 {
				before, after = "exit_code_text(code.number, range)", "exit_code_text(code.number, false)"
			}
			if strings.Count(implementation, before) != 1 {
				test.Fatal("safe-integer mutation anchor changed")
			}
			implementation = strings.Replace(implementation, before, after, 1)
		}
		code := native.C(program)
		for _, name := range []string{
			"adamic_process_exit_code",
			"adamic_process_set_exit_code",
			"adamic_process_exit",
			"adamic_process_is_tty",
			"adamic_process_environment",
		} {
			implementation = strings.ReplaceAll(implementation, name+"(", "safe_mutant_"+name+"(")
			code = strings.ReplaceAll(code, name+"(", "safe_mutant_"+name+"(")
		}
		binary := filepath.Join(test.TempDir(), "mutant")
		if buildError := native.Build(
			implementation+"\n"+code,
			binary,
			native_runtime.Options{Sanitize: true},
		); buildError != nil {
			test.Fatal(buildError)
		}
		got := execute(test, binary)
		if got.exitCode != 0 || len(got.stderr) != 0 || disagreement(truth, got) != "stdout differs" {
			test.Fatalf("safe-integer mutant failed outside Node stdout: %+v", got)
		}
		test.Log("mutant compiled and ran cleanly; only Node stdout caught it")
	}
}

// processExitSafeIntegerGroupingMutant is process.c with number.c's adamic_number_received, the grouping it shares
// with node_buffer.c and node_fs_file.c, copied in ahead of exit_code_text as a static of its own name that leaves
// exponent notation ungrouped, so the mutant reaches process.c's text alone.
func processExitSafeIntegerGroupingMutant(test *testing.T, process string) string {
	test.Helper()
	data, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/number.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	number := string(data)
	const definition = "\nsize_t adamic_number_received("
	const caller = "static adamic_string *exit_code_text("
	before := "fabs(value) > 4294967296.0;"
	after := before +
		"\n\tfor (size_t index = 0; index < length; index++) { if (number[index] == 'e') { grouped = false; } }"
	start := strings.Index(number, definition)
	end := -1
	if start >= 0 {
		if at := strings.Index(number[start:], "\n}\n"); at >= 0 {
			end = start + at + len("\n}\n")
		}
	}
	if strings.Count(number, definition) != 1 || end < 0 || strings.Count(number[start:end], before) != 1 ||
		strings.Count(process, "adamic_number_received(") != 1 || strings.Count(process, caller) != 1 {
		test.Fatal("safe-integer mutation anchor changed")
	}
	helper := strings.Replace(number[start+1:end], before, after, 1)
	helper = strings.Replace(
		helper,
		"size_t adamic_number_received(",
		"static size_t safe_mutant_adamic_number_received(",
		1,
	)
	renamed := strings.Replace(process, "adamic_number_received(", "safe_mutant_adamic_number_received(", 1)
	return strings.Replace(renamed, caller, helper+"\n"+caller, 1)
}

func processExitSafeIntegerAgreement(test *testing.T, program *ir.Program, truth run, shard int, value float64) {
	test.Helper()
	check := func(backend string, got run) {
		test.Helper()
		if difference := disagreement(truth, got); difference != "" {
			test.Fatalf(
				"%g %s: %s; Node stdout=%q stderr=%q status=%d; Adamic stdout=%q stderr=%q status=%d",
				value,
				backend,
				difference,
				truth.stdout,
				truth.stderr,
				truth.exitCode,
				got.stdout,
				got.stderr,
				got.exitCode,
			)
		}
	}
	switch shard {
	case 0:
		got, binary := nativelyUncached(test, program)
		check("native", got)
		check("JavaScript", nodeProcessJavaScript(test, program))
		if report := leaksUncached(test, program, binary); report != "" {
			test.Fatal(report)
		}
	case 1:
		check("release", releasedUncached(test, program))
	case 2:
		if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
			test.Skip("set ADAMIC_ORACLE_WASI=1")
		}
		check("wasm32", onWasi(test, native.C(program)))
	default:
		test.Fatalf("unknown safe-integer shard %d", shard)
	}
}
