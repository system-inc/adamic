package oracle

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func processExitOutput(test *testing.T, destination string, shared, backpressure bool, command ...string) run {
	test.Helper()
	arguments := []string{
		filepath.Join(repository, "go/tests/oracle/testdata/process_output.py"),
		destination,
		fmt.Sprint(shared),
		fmt.Sprint(backpressure),
	}
	result := execute(test, "python3", append(arguments, command...)...)
	if result.exitCode != 0 || len(result.stderr) != 0 {
		test.Fatalf("output driver: %s", result.stderr)
	}
	var observed struct {
		Stdout, Stderr         []byte
		ExitCode, PipeCapacity int
	}
	if decodeError := json.Unmarshal(result.stdout, &observed); decodeError != nil {
		test.Fatal(decodeError)
	}
	test.Logf(
		"%s shared=%t backpressure=%t: stdout=%d stderr=%d exit=%d pipe capacity=%d",
		filepath.Base(command[0]),
		shared,
		backpressure,
		len(observed.Stdout),
		len(observed.Stderr),
		observed.ExitCode,
		observed.PipeCapacity,
	)
	return run{stdout: observed.Stdout, stderr: observed.Stderr, exitCode: observed.ExitCode}
}

// Exercise queued output independently of the shared panic runtime's blocking defaults.
// Module imports run before these statements, so both the control and its exit mutant
// use ordinary asynchronous Node pipes while retaining the real generated exit helper.
func processAsyncScript(test *testing.T, script string) string {
	test.Helper()
	data, readError := os.ReadFile(script)
	if readError != nil {
		test.Fatal(readError)
	}
	path := filepath.Join(test.TempDir(), "async.mjs")
	prefix := "for (const stream of [process.stdout, process.stderr]) stream._handle?.setBlocking(false);\n"
	if writeError := os.WriteFile(path, append([]byte(prefix), data...), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path
}

// Runtime mutations are included in the generated translation unit with renamed public
// symbols. This exercises the real output buffer, without editing the checkout or its cache.
func processOutputProgram(test *testing.T, source, mutation string) (string, string, string) {
	return processOutputProgramWith(test, source, mutation, native_runtime.Options{Sanitize: true})
}

// processOutputSources prepares the shared source and JavaScript without building
// a native binary. JavaScript-only shards must not pay for an unused C build.
func processOutputSources(test *testing.T, source string) (*ir.Program, string, string) {
	test.Helper()
	directory := test.TempDir()
	path := filepath.Join(directory, "main.a")
	if writeError := os.WriteFile(path, []byte("import 'node:process';\n"+source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	script := filepath.Join(directory, "program.mjs")
	if writeError := os.WriteFile(script, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return program, path, script
}

func processOutputProgramWith(
	test *testing.T,
	source, mutation string,
	options native_runtime.Options,
) (string, string, string) {
	test.Helper()
	program, path, script := processOutputSources(test, source)
	code := native.C(program)
	if mutation != "" {
		data, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/adamic.c"))
		if readError != nil {
			test.Fatal(readError)
		}
		runtimeSource := string(data)
		before := "_Noreturn void adamic_process_exit_now(int code) {\n\tadamic_output_flush();"
		after := "_Noreturn void adamic_process_exit_now(int code) {"
		if mutation == "stderr" {
			before = "// Whatever stdout holds was written first, and stderr may be the same file.\n\t\tflush();"
			after = "// Mutant: stderr overtakes buffered stdout."
		}
		if strings.Count(runtimeSource, before) != 1 {
			test.Fatal("flush mutant anchor changed")
		}
		runtimeSource = strings.Replace(runtimeSource, before, after, 1)
		var declarations strings.Builder
		for _, name := range []string{
			"adamic_start",
			"adamic_write_line",
			"adamic_write_raw",
			"adamic_write_bytes",
			"adamic_output_flush",
			"adamic_panic",
			"adamic_first_link_trap",
			"adamic_invariant",
			"adamic_unreachable",
			"adamic_process_exit_now",
			"adamic_host_stdout_start",
			"adamic_host_stdout_is_tty",
			"adamic_host_stdout_columns",
			"adamic_host_stdout_wake_descriptor",
			"adamic_host_stdout_refresh_pending",
			"adamic_host_stdout_refresh",
			"adamic_timers_provider",
			"adamic_timer_start",
			"adamic_timer_cancel",
			"adamic_timer_unref",
		} {
			fmt.Fprintf(&declarations, "#define %s mutant_%s\n", name, name)
			runtimeSource = strings.ReplaceAll(runtimeSource, name, "mutant_"+name)
			code = strings.ReplaceAll(code, name, "mutant_"+name)
		}
		code = strings.ReplaceAll(code, "adamic_process_exit(", "mutant_exit(")
		code = declarations.String() +
			runtimeSource +
			"\nstatic void mutant_exit(adamic_maybe_number code) { adamic_process_set_exit_code(code); " +
			"mutant_adamic_process_exit_now(adamic_host_exit_status()); }\n" +
			code
	}
	binary := filepath.Join(filepath.Dir(path), "program")
	if buildError := native.Build(code, binary, options); buildError != nil {
		test.Fatal(buildError)
	}
	return path, binary, script
}

func TestProcessExitOutput_000(test *testing.T) { test.Parallel(); processExitOutputCase(test, 0) }
func TestProcessExitOutput_001(test *testing.T) { test.Parallel(); processExitOutputCase(test, 1) }
func TestProcessExitOutput_002(test *testing.T) { test.Parallel(); processExitOutputCase(test, 2) }
func TestProcessExitOutput_003(test *testing.T) { test.Parallel(); processExitOutputCase(test, 3) }
func TestProcessExitOutput_004(test *testing.T) { test.Parallel(); processExitOutputCase(test, 4) }

func processExitOutputCase(test *testing.T, shard int) {
	wasm := shard >= 5
	caseIndex := shard
	if wasm {
		caseIndex = shard - 5
		if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
			test.Skip("set ADAMIC_ORACLE_WASI=1")
		}
	}
	if runtime.GOOS != "linux" {
		test.Skip("Linux descriptor and Node pipe semantics")
	}
	large := "const line = 'x'.repeat(1023); for (let index = 0; index < 200; index += 1) { console.log(line); } process.exit(37);"
	for index, one := range []struct {
		name, source, destination, expected, mutant string
		shared                                      bool
	}{
		{
			"file immediate",
			"console.log('before chosen exit'); process.exit(37);",
			"file",
			"before chosen exit\n",
			"exit",
			false,
		},
		{
			"file normal",
			"process.exitCode = 37; console.log('before normal return');",
			"file",
			"before normal return\n",
			"",
			false,
		},
		{
			"merged pipe",
			"console.log('out 0'); console.error('err 0'); console.log('out 1'); console.error('err 1'); console.log('out last'); process.exit(37);",
			"pipe",
			"out 0\nerr 0\nout 1\nerr 1\nout last\n",
			"stderr",
			true,
		},
		{
			"merged file",
			"console.log('out 0'); console.error('err 0'); console.log('out 1'); console.error('err 1'); console.log('out last'); process.exit(37);",
			"file",
			"out 0\nerr 0\nout 1\nerr 1\nout last\n",
			"stderr",
			true,
		},
		{"large file", large, "file", strings.Repeat(strings.Repeat("x", 1023)+"\n", 200), "exit", false},
	} {
		if index != caseIndex {
			continue
		}
		test.Run(one.name, func(test *testing.T) {
			test.Parallel()
			options := native_runtime.Options{Sanitize: true}
			if wasm {
				options = native_runtime.Options{Target: "wasm32-wasi"}
			}
			path, binary, script := processOutputProgramWith(test, one.source, "", options)
			runner := filepath.Join(repository, "go/tests/oracle/node/node.mjs")
			truth := processExitOutput(
				test,
				one.destination,
				one.shared,
				false,
				"node",
				"--disable-warning=ExperimentalWarning",
				runner,
				path,
			)
			if truth.exitCode != 37 || string(truth.stdout) != one.expected || len(truth.stderr) != 0 {
				test.Fatal("Node did not exercise the expected output path")
			}
			if wasm {
				got := processExitOutput(
					test,
					one.destination,
					one.shared,
					false,
					"node",
					"--disable-warning=ExperimentalWarning",
					filepath.Join(repository, "go/tests/oracle/node/wasi.mjs"),
					binary,
				)
				if difference := disagreement(truth, got); difference != "" {
					test.Fatal(difference)
				}
				return
			}
			for _, command := range [][]string{
				{binary},
				{"node", "--disable-warning=ExperimentalWarning", runner, script},
			} {
				if difference := disagreement(
					truth,
					processExitOutput(test, one.destination, one.shared, false, command...),
				); difference != "" {
					test.Fatal(difference)
				}
			}
			if one.mutant != "" {
				mutationSource, destination, mutationTruth := one.source, one.destination, truth
				if destination == "file" {
					// Main writes regular files immediately. Keep that full control above,
					// and exercise the omitted flush where a buffer exists: a pipe.
					destination = "pipe"
					if one.mutant == "exit" {
						// Stay below pipe capacity so Node's immediate exit has no queued tail.
						mutationSource = "console.log('buffered exit witness'); process.exit(37);"
					}
					witness, control, _ := processOutputProgram(test, mutationSource, "")
					mutationTruth = processExitOutput(
						test,
						destination,
						one.shared,
						false,
						"node",
						"--disable-warning=ExperimentalWarning",
						runner,
						witness,
					)
					if difference := disagreement(
						mutationTruth,
						processExitOutput(test, destination, one.shared, false, control),
					); difference != "" {
						test.Fatalf("buffered flush control: %s", difference)
					}
				}
				_, mutant, _ := processOutputProgram(test, mutationSource, one.mutant)
				got := processExitOutput(test, destination, one.shared, false, mutant)
				if got.exitCode != 37 || len(got.stderr) != 0 {
					test.Fatal("mutant failed outside byte comparison")
				}
				if disagreement(mutationTruth, got) != "stdout differs" {
					test.Fatal("flush mutant survived")
				}
				if one.shared {
					test.Logf("Node order %q; mutant order %q", mutationTruth.stdout, got.stdout)
				}
				test.Log("mutant compiled and ran cleanly; only Node output bytes caught it")
			}
		})
	}
}

// Node may deliver all output or lose a suffix on immediate exit. Adamic must
// deliver every byte on both backends regardless of the host's pipe behavior.
func TestProcessLargePipeExitPreservesOutput_000(test *testing.T) {
	test.Parallel()
	processLargePipeExit(test, 0)
}
func TestProcessLargePipeExitPreservesOutput_001(test *testing.T) {
	test.Parallel()
	processLargePipeExit(test, 1)
}

func processLargePipeExit(test *testing.T, shard int) {
	if runtime.GOOS != "linux" {
		test.Skip("Linux backpressured pipe semantics")
	}
	expected := []byte(strings.Repeat(strings.Repeat("x", 1023)+"\n", 200))
	runner := filepath.Join(repository, "go/tests/oracle/node/node.mjs")
	for index, immediate := range []bool{true, false} {
		if index != shard {
			continue
		}
		test.Run(fmt.Sprintf("immediate=%t", immediate), func(test *testing.T) {
			test.Parallel()
			ending := "process.exitCode = 37;"
			if immediate {
				ending = "process.exit(37);"
			}
			path, binary, script := processOutputProgram(
				test,
				"const line = 'x'.repeat(1023); for (let index = 0; index < 200; index += 1) { console.log(line); } "+
					ending,
				"",
			)
			script = processAsyncScript(test, script)
			truth := processExitOutput(
				test,
				"pipe",
				false,
				true,
				"node",
				"--disable-warning=ExperimentalWarning",
				runner,
				processAsyncScript(test, path),
			)
			got := processExitOutput(test, "pipe", false, true, binary)
			backend := processExitOutput(
				test,
				"pipe",
				false,
				true,
				"node",
				"--disable-warning=ExperimentalWarning",
				runner,
				script,
			)
			if truth.exitCode != 37 ||
				got.exitCode != 37 ||
				len(truth.stderr) != 0 ||
				len(got.stderr) != 0 ||
				!bytes.Equal(got.stdout, expected) {
				test.Fatal("unexpected exit, sanitizer failure, or incomplete native output")
			}
			if !immediate {
				if disagreement(truth, got) != "" || disagreement(truth, backend) != "" {
					test.Fatal("normal return must drain output byte for byte")
				}
			} else {
				if !bytes.HasPrefix(expected, truth.stdout) {
					test.Fatal("raw Node output is not a prefix of the writes")
				}
				if difference := disagreement(got, backend); difference != "" {
					test.Fatalf("Adamic backends must preserve all output: %s", difference)
				}
				test.Logf(
					"Node delivered %d/%d bytes (full=%t); both Adamic backends preserve all bytes",
					len(truth.stdout),
					len(expected),
					bytes.Equal(truth.stdout, expected),
				)
				data, readError := os.ReadFile(script)
				if readError != nil {
					test.Fatal(readError)
				}
				if strings.Count(string(data), "adamicProcessExit(") != 1 {
					test.Fatal("JS exit mutant anchor changed")
				}
				mutant := filepath.Join(test.TempDir(), "mutant.mjs")
				if writeError := os.WriteFile(
					mutant,
					[]byte(strings.Replace(string(data), "adamicProcessExit(", "process.exit(", 1)),
					0o644,
				); writeError != nil {
					test.Fatal(writeError)
				}
				control := filepath.Join(test.TempDir(), "control.mjs")
				original, readError := os.ReadFile(path)
				if readError != nil {
					test.Fatal(readError)
				}
				if writeError := os.WriteFile(
					control,
					[]byte(strings.Replace(string(original), ending, "process.exitCode = 37;", 1)),
					0o600,
				); writeError != nil {
					test.Fatal(writeError)
				}
				drained := processExitOutput(
					test,
					"pipe",
					false,
					true,
					"node",
					"--disable-warning=ExperimentalWarning",
					runner,
					processAsyncScript(test, control),
				)
				if difference := disagreement(drained, got); difference != "" {
					test.Fatal("Node normal-exit drain control: " + difference)
				}
				bad := processExitOutput(
					test,
					"pipe",
					false,
					true,
					"node",
					"--disable-warning=ExperimentalWarning",
					runner,
					mutant,
				)
				if bad.exitCode != 37 || len(bad.stderr) != 0 || disagreement(drained, bad) != "stdout differs" {
					test.Fatal("JS immediate-exit drain mutant survived, or failed outside output comparison")
				}
				test.Log(
					"JS immediate-exit drain mutant runs cleanly with exit 37; only the Node normal-exit output comparison catches it",
				)
			}
		})
	}
}

func TestProcessExitDrainsStderr(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux backpressured pipe semantics")
	}
	expected := []byte(strings.Repeat(strings.Repeat("x", 1023)+"\n", 200))
	path, binary, script := processOutputProgram(
		test,
		"const line = 'x'.repeat(1023); for (let index = 0; index < 200; index += 1) { console.error(line); } process.exit(37);",
		"",
	)
	runner := filepath.Join(repository, "go/tests/oracle/node/node.mjs")
	truth := processExitOutput(
		test,
		"stderr-pipe",
		false,
		true,
		"node",
		"--disable-warning=ExperimentalWarning",
		runner,
		path,
	)
	if truth.exitCode != 37 || len(truth.stdout) != 0 || !bytes.HasPrefix(expected, truth.stderr) {
		test.Fatal("raw Node stderr must be a prefix with the requested exit status")
	}
	test.Logf(
		"Node delivered %d/%d stderr bytes (full=%t)",
		len(truth.stderr),
		len(expected),
		bytes.Equal(truth.stderr, expected),
	)
	for _, command := range [][]string{{binary}, {"node", "--disable-warning=ExperimentalWarning", runner, script}} {
		got := processExitOutput(test, "stderr-pipe", false, true, command...)
		if got.exitCode != 37 || len(got.stdout) != 0 || !bytes.Equal(got.stderr, expected) {
			test.Fatal("Adamic must drain stderr too")
		}
	}
}

func TestProcessExitDoesNotUnwind_000(test *testing.T) {
	test.Parallel()
	processExitDoesNotUnwind(test, false)
}
func TestProcessExitDoesNotUnwind_001(test *testing.T) {
	test.Parallel()
	processExitDoesNotUnwind(test, true)
}

func processExitDoesNotUnwind(test *testing.T, wasm bool) {
	options := native_runtime.Options{Sanitize: true}
	if wasm {
		if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
			test.Skip("set ADAMIC_ORACLE_WASI=1")
		}
		options = native_runtime.Options{Target: "wasm32-wasi"}
	}
	path, binary, script := processOutputProgramWith(
		test,
		"function end(): void { try { console.log('before'); process.exit(37); } catch { console.log('must not catch'); } finally { console.log('must not finally'); } console.log('must not continue'); } end(); console.log('must not return');",
		"",
		options,
	)
	runner := filepath.Join(repository, "go/tests/oracle/node/node.mjs")
	truth := processExitOutput(
		test,
		"file",
		false,
		false,
		"node",
		"--disable-warning=ExperimentalWarning",
		runner,
		path,
	)
	if truth.exitCode != 37 || string(truth.stdout) != "before\n" || len(truth.stderr) != 0 {
		test.Fatal("unexpected Node exit control flow")
	}
	if wasm {
		got := processExitOutput(
			test,
			"file",
			false,
			false,
			"node",
			"--disable-warning=ExperimentalWarning",
			filepath.Join(repository, "go/tests/oracle/node/wasi.mjs"),
			binary,
		)
		if difference := disagreement(truth, got); difference != "" {
			test.Fatal(difference)
		}
		return
	}
	for _, command := range [][]string{{binary}, {"node", "--disable-warning=ExperimentalWarning", runner, script}} {
		if difference := disagreement(
			truth,
			processExitOutput(test, "file", false, false, command...),
		); difference != "" {
			test.Fatal(difference)
		}
	}
	data, readError := os.ReadFile(script)
	if readError != nil {
		test.Fatal(readError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	instrumented := javascript.JavaScriptWith(program, javascript.Options{
		Enter: func(int) string { return "undefined" },
		Leave: func(int) string { return "console.log('must not leave')" },
	})
	observed := filepath.Join(test.TempDir(), "instrumented.mjs")
	if writeError := os.WriteFile(observed, []byte(instrumented), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if difference := disagreement(truth, processExitOutput(
		test,
		"file",
		false,
		false,
		"node",
		"--disable-warning=ExperimentalWarning",
		runner,
		observed,
	)); difference != "" {
		test.Fatal("exit must also skip instrumentation leave: " + difference)
	}
	for _, change := range []struct{ name, before, after, source string }{
		{"catch guard", "if (adamicProcessExiting()) throw ", "if (false) throw ", string(data)},
		{"finally guard", "if (!adamicProcessExiting() && !", "if (true && !", string(data)},
		{
			"leave guard",
			"if (!adamicProcessExiting()) { console.log('must not leave'); }",
			"if (true) { console.log('must not leave'); }",
			instrumented,
		},
	} {
		test.Run(change.name, func(test *testing.T) {
			test.Parallel()
			if strings.Count(change.source, change.before) != 1 {
				test.Fatal("exit control-flow mutant anchor changed")
			}
			mutant := filepath.Join(test.TempDir(), "mutant.mjs")
			if writeError := os.WriteFile(
				mutant,
				[]byte(strings.Replace(change.source, change.before, change.after, 1)),
				0o644,
			); writeError != nil {
				test.Fatal(writeError)
			}
			bad := processExitOutput(
				test,
				"file",
				false,
				false,
				"node",
				"--disable-warning=ExperimentalWarning",
				runner,
				mutant,
			)
			if bad.exitCode != 37 || len(bad.stderr) != 0 || disagreement(truth, bad) != "stdout differs" {
				test.Fatal("control-flow mutant must fail only stdout comparison")
			}
			test.Logf("caught clean JS mutant: %q instead of %q", bad.stdout, truth.stdout)
		})
	}
}

func TestProcessExitArguments_000(test *testing.T) { test.Parallel(); processExitArgument(test, 0) }
func TestProcessExitArguments_001(test *testing.T) { test.Parallel(); processExitArgument(test, 1) }
func TestProcessExitArguments_002(test *testing.T) { test.Parallel(); processExitArgument(test, 2) }
func TestProcessExitArguments_003(test *testing.T) { test.Parallel(); processExitArgument(test, 3) }
func TestProcessExitArguments_004(test *testing.T) { test.Parallel(); processExitArgument(test, 4) }
func TestProcessExitArguments_005(test *testing.T) { test.Parallel(); processExitArgument(test, 5) }
func TestProcessExitArguments_006(test *testing.T) { test.Parallel(); processExitArgument(test, 6) }
func TestProcessExitArguments_007(test *testing.T) { test.Parallel(); processExitArgument(test, 7) }
func TestProcessExitArguments_008(test *testing.T) { test.Parallel(); processExitArgument(test, 8) }
func TestProcessExitArguments_009(test *testing.T) { test.Parallel(); processExitArgument(test, 9) }
func TestProcessExitArguments_010(test *testing.T) { test.Parallel(); processExitArgument(test, 10) }
func TestProcessExitArguments_011(test *testing.T) { test.Parallel(); processExitArgument(test, 11) }
func TestProcessExitArguments_012(test *testing.T) { test.Parallel(); processExitArgument(test, 12) }
func TestProcessExitArguments_013(test *testing.T) { test.Parallel(); processExitArgument(test, 13) }
func TestProcessExitArguments_014(test *testing.T) { test.Parallel(); processExitArgument(test, 14) }
func TestProcessExitArguments_015(test *testing.T) { test.Parallel(); processExitArgument(test, 15) }
func TestProcessExitArguments_016(test *testing.T) { test.Parallel(); processExitArgument(test, 16) }
func TestProcessExitArguments_017(test *testing.T) { test.Parallel(); processExitArgument(test, 17) }
func TestProcessExitArguments_018(test *testing.T) { test.Parallel(); processExitArgument(test, 18) }
func TestProcessExitArguments_019(test *testing.T) { test.Parallel(); processExitArgument(test, 19) }
func TestProcessExitArguments_020(test *testing.T) { test.Parallel(); processExitArgument(test, 20) }
func TestProcessExitArguments_021(test *testing.T) { test.Parallel(); processExitArgument(test, 21) }
func TestProcessExitArguments_022(test *testing.T) { test.Parallel(); processExitArgument(test, 22) }
func TestProcessExitArguments_023(test *testing.T) { test.Parallel(); processExitArgument(test, 23) }

func processExitArgument(test *testing.T, shard int) {
	for index, argument := range []string{"", "undefined", "0", "-1", "256", "257", "4294967297", "9007199254740991"} {
		if index != shard/3 {
			continue
		}
		test.Run("argument="+argument, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "main.a")
			if writeError := os.WriteFile(path, []byte(
				"import 'node:process'; process.exitCode = 7; console.log('exit argument'); process.exit("+
					argument+
					");",
			), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			truth := onNodeWith(test, inputRun{}, path)
			var got run
			switch shard % 3 {
			case 0:
				got, _ = nativelyUncached(test, program)
			case 1:
				got = nodeProcessJavaScript(test, program)
			case 2:
				if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
					test.Skip("set ADAMIC_ORACLE_WASI=1")
				}
				got = onWasi(test, native.C(program))
			}
			if difference := disagreement(truth, got); difference != "" {
				test.Fatalf("%s: Node %d got %d", difference, truth.exitCode, got.exitCode)
			}
		})
	}
}

func TestProcessObjectsDoNotEscape(test *testing.T) {
	test.Parallel()
	for _, expression := range []string{"process", "process.env", "process.stdout", "process.stderr", "process.exit"} {
		test.Run(expression, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "main.a")
			if writeError := os.WriteFile(
				path,
				[]byte("import 'node:process'; const held = "+expression+";"),
				0o644,
			); writeError != nil {
				test.Fatal(writeError)
			}
			program, loweredError := lowered(test, path)
			if expression == "process.stdout" {
				// const held = process.stdout is stdout itself since #1trc7d3: it declares nothing and makes no
				// object, so nothing escapes. Its name is admitted only as the receiver of write, isTTY and
				// columns, and stdoutEscapes below holds the stop for any other use.
				if loweredError != nil {
					test.Fatalf("const held = process.stdout declares nothing and must lower: %v", loweredError)
				}
				for _, local := range program.Locals {
					if local.Name == "held" {
						test.Fatalf("const held = process.stdout made a local %+v; it must declare nothing", local)
					}
				}
				return
			}
			var notYet *lower.NotYet
			var refused *lower.Refused
			if !errors.As(loweredError, &notYet) && !errors.As(loweredError, &refused) {
				test.Fatalf("want explicit NotYet rather than an uninitialized object, got %v", loweredError)
			}
		})
	}
	// stdoutEscapes: the alias used as a value stops by name, so stdout never escapes as an object (#1trc7d3).
	test.Run("process.stdout escaping", func(test *testing.T) {
		test.Parallel()
		path := filepath.Join(test.TempDir(), "main.a")
		if writeError := os.WriteFile(
			path,
			[]byte("import 'node:process'; const held = process.stdout; const again = held;"),
			0o644,
		); writeError != nil {
			test.Fatal(writeError)
		}
		_, loweredError := lowered(test, path)
		var notYet *lower.NotYet
		if !errors.As(loweredError, &notYet) ||
			notYet.What != "node:process.Process.stdout, bound to held, used other than as the receiver of "+
				"write, isTTY or columns" {
			test.Fatalf("want the alias's use as a value stopped by name, got %v", loweredError)
		}
	})
}

// Every mutant builds cleanly and reaches the ordinary Node comparison, never a sanitizer failure.
func TestProcessMutants_000(test *testing.T) { test.Parallel(); processStatusMutant(test, 0) }
func TestProcessMutants_001(test *testing.T) { test.Parallel(); processStatusMutant(test, 1) }
func TestProcessMutants_002(test *testing.T) { test.Parallel(); processStatusMutant(test, 2) }

func processStatusMutant(test *testing.T, shard int) {
	for index, one := range []struct{ name, fixture, before, after, helper, difference string }{
		{
			"normal status",
			"process_exit_code.a",
			"return adamic_host_exit_status();",
			"return 0;",
			"",
			"exit codes differ",
		},
		{
			"immediate status",
			"process_exit.a",
			"adamic_process_exit(",
			"mutant_exit(",
			"static void mutant_exit(adamic_maybe_number code) { (void)code; adamic_process_exit((adamic_maybe_number){true, 0}); }",
			"exit codes differ",
		},
		{
			"range validation",
			"process_bad_code.a",
			"adamic_process_set_exit_code(",
			"mutant_set_code(",
			"static void mutant_set_code(adamic_maybe_number code) { if (!code.present || (isfinite(code.number) && trunc(code.number) == code.number)) adamic_process_set_exit_code(code); }",
			"stdout differs",
		},
	} {
		if index != shard {
			continue
		}
		test.Run(one.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata", one.fixture))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			original := native.C(program)
			mutant := strings.ReplaceAll(original, one.before, one.after)
			if mutant == original {
				test.Fatal("mutant changed nothing")
			}
			if one.helper != "" {
				mutant = "#include \"adamic.h\"\n" + one.helper + "\n" + mutant
			}
			binary := filepath.Join(test.TempDir(), "mutant")
			if buildError := native.Build(mutant, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
				test.Fatal(buildError)
			}
			// LeakSanitizer is Linux's: macOS's AddressSanitizer aborts when asked for it.
			var environment []string
			if runtime.GOOS == "linux" {
				environment = []string{"ASAN_OPTIONS=detect_leaks=1"}
			}
			got := executeWith(test, environment, binary)
			if bytes.Contains(got.stderr, []byte("Sanitizer")) || bytes.Contains(got.stderr, []byte("runtime error:")) {
				test.Fatalf("mutant failed outside comparison: %s", got.stderr)
			}
			if difference := disagreement(onNodeWith(test, inputRun{}, path), got); difference != one.difference {
				test.Fatalf(
					"caught by %q, want %q: exit %d stdout %q stderr %q",
					difference,
					one.difference,
					got.exitCode,
					got.stdout,
					got.stderr,
				)
			}
			test.Logf("compiled and ran cleanly; caught only by Node %s", one.difference)
		})
	}
}

func init() {
	for _, name := range []string{
		"process_bad_code",
		"process_exit",
		"process_exit_code",
		"process_exit_default",
		"process_exit_uncaught",
		"process_shadow",
	} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"go/tests/oracle/testdata/" + name + ".a", true, false})
	}
}

func TestProcessExitAssignmentResult_000(test *testing.T) {
	test.Parallel()
	processExitAssignmentResult(test, 0)
}
func TestProcessExitAssignmentResult_001(test *testing.T) {
	test.Parallel()
	processExitAssignmentResult(test, 1)
}
func TestProcessExitAssignmentResult_002(test *testing.T) {
	test.Parallel()
	processExitAssignmentResult(test, 2)
}
func processExitAssignmentResult(test *testing.T, shard int) {
	path := filepath.Join(test.TempDir(), "main.a")
	source := "import 'node:process'; const assigned=(process.exitCode=4294967297); console.log(String(assigned)); console.log(String(process.exitCode)); const cleared=(process.exitCode=undefined); console.log(String(cleared===undefined)); console.log(String(process.exitCode));"
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	nodeProcessRuntimeAgreement(test, program, onNodeWith(test, inputRun{}, path), shard)
}
func TestProcessExitNonnumericAbi(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		"process.exit('2');",
		"process.exitCode='2';",
		"process.exit(null);",
		"process.exitCode=null;",
		"process.exitCode=1; process.exitCode+=1;",
		"process.exit(...[2]);",
	} {
		test.Run(source, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "main.a")
			if writeError := os.WriteFile(path, []byte("import 'node:process'; "+source), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			_, loweredError := lowered(test, path)
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) {
				test.Fatalf("want explicit numeric exit ABI refusal, got %v", loweredError)
			}
		})
	}
}

func TestProcessExitOutput_005(test *testing.T) { test.Parallel(); processExitOutputCase(test, 5) }
func TestProcessExitOutput_006(test *testing.T) { test.Parallel(); processExitOutputCase(test, 6) }
func TestProcessExitOutput_007(test *testing.T) { test.Parallel(); processExitOutputCase(test, 7) }
func TestProcessExitOutput_008(test *testing.T) { test.Parallel(); processExitOutputCase(test, 8) }
func TestProcessExitOutput_009(test *testing.T) { test.Parallel(); processExitOutputCase(test, 9) }

func TestProcessExitWasiDrain_000(test *testing.T) {
	test.Parallel()
	processExitWasiDrain(test, "log", "pipe")
}
func TestProcessExitWasiDrain_001(test *testing.T) {
	test.Parallel()
	processExitWasiDrain(test, "error", "stderr-pipe")
}
func processExitWasiDrain(test *testing.T, method, destination string) {
	if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1")
	}
	source := "const line='x'.repeat(1023); for(let index=0;index<200;index+=1){console." +
		method +
		"(line);} process.exit(37);"
	path, binary, _ := processOutputProgramWith(test, source, "", native_runtime.Options{Target: "wasm32-wasi"})
	original, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	control := filepath.Join(test.TempDir(), "control.mjs")
	if writeError := os.WriteFile(
		control,
		[]byte(strings.Replace(string(original), "process.exit(37);", "process.exitCode=37;", 1)),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	truth := processExitOutput(
		test,
		destination,
		false,
		true,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
		processAsyncScript(test, control),
	)
	got := processExitOutput(
		test,
		destination,
		false,
		true,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go/tests/oracle/node/wasi.mjs"),
		binary,
	)
	if difference := disagreement(truth, got); difference != "" {
		test.Fatal("Node drain control: " + difference)
	}
}

func TestProcessExitNormalizationMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/process_exit_code.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	data, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/process.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	anchor := "adamic_bitwise_or(code.number, 0)"
	if strings.Count(string(data), anchor) != 1 {
		test.Fatal("normalization mutant anchor changed")
	}
	runtimeSource := strings.Replace(string(data), anchor, "fmod(code.number, 256)", 1)
	code := native.C(program)
	for _, name := range []string{
		"adamic_process_exit_code",
		"adamic_process_set_exit_code",
		"adamic_process_status",
		"adamic_process_exit",
		"adamic_process_is_tty",
		"adamic_process_environment",
	} {
		runtimeSource = strings.ReplaceAll(runtimeSource, name+"(", "mutant_"+name+"(")
		code = strings.ReplaceAll(code, name+"(", "mutant_"+name+"(")
	}
	binary := filepath.Join(test.TempDir(), "mutant")
	if buildError := native.Build(
		runtimeSource+"\n"+code,
		binary,
		native_runtime.Options{Sanitize: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	truth := onNodeWith(test, inputRun{}, path)
	bad := execute(test, binary)
	if bad.exitCode != truth.exitCode || len(bad.stderr) != 0 || disagreement(truth, bad) != "stdout differs" {
		test.Fatalf("normalization mutant failed outside Node stdout: %+v", bad)
	}
	test.Log("byte-normalized status ran cleanly; only Node stdout caught it")
}

func TestProcessExitValidationCode_000(test *testing.T) {
	test.Parallel()
	processExitValidationCode(test, 0)
}
func TestProcessExitValidationCode_001(test *testing.T) {
	test.Parallel()
	processExitValidationCode(test, 1)
}
func TestProcessExitValidationCode_002(test *testing.T) {
	test.Parallel()
	processExitValidationCode(test, 2)
}
func TestProcessExitValidationCode_003(test *testing.T) {
	test.Parallel()
	processExitValidationCode(test, 3)
}

// An explicit typed-IR runtime proof; the source cast is only the independent Node
// observation, not a claim that the frontend accepts arbitrary Error descriptors.
func processExitValidationCode(test *testing.T, shard int) {
	path := filepath.Join(test.TempDir(), "main.a")
	source := "try {process.exitCode=NaN;} catch(error) {console.log((error as {code:string}).code);}"
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	truth := onNodeWith(test, inputRun{}, path)
	if truth.exitCode != 0 || len(truth.stderr) != 0 || string(truth.stdout) != "ERR_OUT_OF_RANGE\n" {
		test.Fatalf("unexpected Node validation code: %+v", truth)
	}
	program := &ir.Program{
		Source: "process-exit-validation-code.a",
		Locals: []ir.Local{{Name: "error", Type: ir.Object, Function: -1}},
	}
	program.Main = []ir.Statement{
		ir.Try{HasCatch: true, CatchLocal: 0, Body: []ir.Statement{ir.Evaluate{Value: ir.ProcessCall{
			Operation: "setExitCode",
			Of:        ir.MaybeNumber,
			Arguments: []ir.Expression{ir.MaybeOf{Of: ir.MaybeNumber, Value: ir.NumberConstant{Value: math.NaN()}}},
		}}}, Catch: []ir.Statement{ir.WriteLine{
			Stream: ir.Stdout,
			Value:  ir.Property{Object: ir.Read{Local: 0, Of: ir.Object}, Name: "code", Of: ir.String},
		}}},
	}
	if shard < 3 {
		nodeProcessRuntimeAgreement(test, program, truth, shard)
		return
	}
	data, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/process.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	anchor := "ADAMIC_STRING(\"ERR_OUT_OF_RANGE\")"
	if strings.Count(string(data), anchor) != 1 {
		test.Fatal("validation code mutant anchor changed")
	}
	runtimeSource := strings.Replace(string(data), anchor, "ADAMIC_STRING(\"WRONG\")", 1)
	code := native.C(program)
	for _, name := range []string{
		"adamic_process_exit_code",
		"adamic_process_set_exit_code",
		"adamic_process_status",
		"adamic_process_exit",
		"adamic_process_is_tty",
		"adamic_process_environment",
	} {
		runtimeSource = strings.ReplaceAll(runtimeSource, name+"(", "mutant_"+name+"(")
		code = strings.ReplaceAll(code, name+"(", "mutant_"+name+"(")
	}
	binary := filepath.Join(test.TempDir(), "mutant")
	if buildError := native.Build(
		runtimeSource+"\n"+code,
		binary,
		native_runtime.Options{Sanitize: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	bad := execute(test, binary)
	if bad.exitCode != 0 || len(bad.stderr) != 0 || disagreement(truth, bad) != "stdout differs" {
		test.Fatalf("error-code mutant failed outside Node stdout: %+v", bad)
	}
	test.Log("wrong range error code ran cleanly; only Node stdout caught it")
}

func TestProcessExitClosedStdout_000(test *testing.T) {
	test.Parallel()
	processExitClosedStdout(test, 0)
}
func TestProcessExitClosedStdout_001(test *testing.T) {
	test.Parallel()
	processExitClosedStdout(test, 1)
}
func TestProcessExitClosedStdout_002(test *testing.T) {
	test.Parallel()
	processExitClosedStdout(test, 2)
}
func TestProcessExitClosedStdout_003(test *testing.T) {
	test.Parallel()
	processExitClosedStdout(test, 3)
}
func TestProcessExitClosedStdout_004(test *testing.T) {
	test.Parallel()
	processExitClosedStdout(test, 4)
}
func TestProcessExitClosedStdout_005(test *testing.T) {
	test.Parallel()
	processExitClosedStdout(test, 5)
}

func processExitClosedStdout(test *testing.T, shard int) {
	immediate := shard < 3
	ending := "process.exitCode=37;"
	if immediate {
		ending = "process.exit(37);"
	}
	options := native_runtime.Options{Sanitize: true}
	if shard%3 == 2 {
		if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
			test.Skip("set ADAMIC_ORACLE_WASI=1")
		}
		options = native_runtime.Options{Target: "wasm32-wasi"}
	}
	var path string
	var binary string
	var script string
	if shard%3 == 1 {
		_, path, script = processOutputSources(test, "console.log('dropped'); "+ending)
	} else {
		path, binary, script = processOutputProgramWith(test, "console.log('dropped'); "+ending, "", options)
	}
	ended := func(command ...string) run {
		test.Helper()
		reader, writer, pipeError := os.Pipe()
		if pipeError != nil {
			test.Fatal(pipeError)
		}
		// The reader goes before the command starts, so every write to stdout finds no reader.
		if closeError := reader.Close(); closeError != nil {
			test.Fatal(closeError)
		}
		// Ignored: nothing reads through this write end, which is closed only to free its descriptor.
		defer writer.Close()
		stderr, createError := os.Create(filepath.Join(test.TempDir(), "stderr"))
		if createError != nil {
			test.Fatal(createError)
		}
		// Ignored: the command writes stderr through its own descriptor, and it is read back by name before this
		// returns, so a close that fails loses nothing compared.
		defer stderr.Close()
		status := withStreams(test, writer, stderr, command[0], command[1:]...)
		said, readError := os.ReadFile(stderr.Name())
		if readError != nil {
			test.Fatal(readError)
		}
		return run{exitCode: status, stderr: said}
	}
	truth := ended(
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
		path,
	)
	expected := 70
	if immediate {
		expected = 37
	}
	if truth.exitCode != expected || len(truth.stderr) != 0 {
		test.Fatalf("unexpected Node closed-pipe observation: %+v", truth)
	}
	var got run
	switch shard % 3 {
	case 0:
		got = ended(binary)
	case 1:
		got = ended(
			"node",
			"--disable-warning=ExperimentalWarning",
			filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
			script,
		)
	case 2:
		got = ended(
			"node",
			"--disable-warning=ExperimentalWarning",
			filepath.Join(repository, "go/tests/oracle/node/wasi.mjs"),
			binary,
		)
	}
	if difference := disagreement(truth, got); difference != "" {
		test.Fatalf("closed stdout: %s; Node %+v got %+v", difference, truth, got)
	}
	if immediate && shard%3 == 1 {
		data, readError := os.ReadFile(filepath.Join(repository, "go/tests/oracle/node/adamic.mjs"))
		if readError != nil {
			test.Fatal(readError)
		}
		anchor := "stream.on('error', () => {\n        if(!exiting) process.exit(70);\n    });"
		if strings.Count(string(data), anchor) != 1 {
			test.Fatal("closed-stream mutant anchor changed")
		}
		runtimePath := filepath.Join(test.TempDir(), "runtime.mjs")
		if writeError := os.WriteFile(
			runtimePath,
			[]byte(strings.Replace(string(data), anchor, "stream.on('error', () => process.exit(70));", 1)),
			0o600,
		); writeError != nil {
			test.Fatal(writeError)
		}
		// Main's runtime re-exports JSON modules; keep the mutant's bundle complete
		// and bind their panic helper to this same runtime instance.
		for _, name := range []string{"json_encode.mjs", "json_decode.mjs"} {
			data, readError := os.ReadFile(filepath.Join(repository, "go", "tests", "oracle", "node", name))
			if readError != nil {
				test.Fatal(readError)
			}
			data = []byte(strings.ReplaceAll(string(data), "'./adamic.mjs'", "'./runtime.mjs'"))
			if writeError := os.WriteFile(
				filepath.Join(filepath.Dir(runtimePath), name),
				data,
				0o600,
			); writeError != nil {
				test.Fatal(writeError)
			}
		}
		code, readError := os.ReadFile(script)
		if readError != nil {
			test.Fatal(readError)
		}
		mutant := filepath.Join(test.TempDir(), "mutant.mjs")
		if writeError := os.WriteFile(
			mutant,
			[]byte(strings.ReplaceAll(string(code), "'adamic'", fmt.Sprintf("%q", runtimePath))),
			0o600,
		); writeError != nil {
			test.Fatal(writeError)
		}
		bad := ended("node", "--disable-warning=ExperimentalWarning", mutant)
		if len(bad.stderr) != 0 || disagreement(truth, bad) != "exit codes differ" {
			test.Fatalf("closed-pipe mutant failed outside Node exit comparison: %+v", bad)
		}
		test.Log("old closed-stream handler ran cleanly; only Node exit status caught it")
	}
}
