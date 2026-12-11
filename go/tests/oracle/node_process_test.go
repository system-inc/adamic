package oracle

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

func init() {
	const terminal = "go/tests/oracle/testdata/node_process_terminal.a"
	additionalFixtureCounts = append(
		additionalFixtureCounts,
		countCase{terminal, func(test *testing.T) (string, func() string) {
			return counted(test, terminal, false, nil, false, false)
		}},
	)
	for _, name := range []string{"host", "performance", "performance_core"} {
		var arguments []string
		if name == "host" {
			arguments = []string{"plain", "", "with space", "héllo 🌍", "--prof", "bad\xff"}
		}
		inputFixtures = append(inputFixtures, struct {
			path       string
			arguments  []string
			unreadable bool
			writes     bool
			plainNames bool
		}{"go/tests/oracle/testdata/node_process_" + name + ".a", arguments, false, false, false})
	}
}

func nodeProcessTerminal(test *testing.T, destination string, command ...string) run {
	test.Helper()
	result := execute(test, "python3", append(
		[]string{filepath.Join(repository, "go/tests/oracle/testdata/node_process_terminal.py"), destination},
		command...,
	)...)
	if result.exitCode != 0 {
		test.Fatalf("terminal driver: %s", result.stderr)
	}
	var observed struct {
		Stdout, Stderr []byte
		ExitCode       int
	}
	if decodeError := json.Unmarshal(result.stdout, &observed); decodeError != nil {
		test.Fatal(decodeError)
	}
	return run{stdout: observed.Stdout, stderr: observed.Stderr, exitCode: observed.ExitCode}
}

func TestNodeProcessTerminal(test *testing.T) {
	test.Parallel()
	path, binary, script := sanitized(test, "go/tests/oracle/testdata/node_process_terminal.a")
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	if !strings.Contains(native.C(program), "adamic_node_stdout_handle()") {
		test.Fatal("sys.ts optional initializer must emit adamic_node_stdout_handle()")
	}
	runner := filepath.Join(repository, "go/tests/oracle/node/node.mjs")
	for _, destination := range []string{"file", "pipe", "tty"} {
		truth := nodeProcessTerminal(test, destination, "node", "--disable-warning=ExperimentalWarning", runner, path)
		for _, backend := range []struct {
			name    string
			command []string
		}{
			{"native", []string{binary}},
			{"javascript", []string{"node", "--disable-warning=ExperimentalWarning", runner, script}},
		} {
			got := nodeProcessTerminal(test, destination, backend.command...)
			// #qa1g5f3's JavaScript guard-and-call agrees with Node on every destination: sys.ts's guarded
			// handle.setBlocking(true) is a narrowed method call, which keeps its object (#6na4x1b).
			want := truth
			if difference := disagreement(want, got); difference != "" {
				test.Fatalf(
					"%s %s: %s\nwant %d %q %q\ngot %d %q %q",
					destination,
					backend.name,
					difference,
					want.exitCode,
					want.stdout,
					want.stderr,
					got.exitCode,
					got.stdout,
					got.stderr,
				)
			}
		}
		test.Logf("%s: Node %q", destination, truth.stdout)
	}
}

// Each fixture is held to Node on a file, where Node has no handle, a pipe and a terminal, natively
// sanitized and released and on the JavaScript backend (#qa1g5f3). node_process_handle_view.a is tsc's
// sys.ts guard with a plain dot where sys.ts has ?.: setBlocking is a function-typed field, narrowed
// and then called. It reached adamicCall without the method call's adamicCallee, where the JavaScript
// backend's handle once held Node's bare function and panicked with closure.code is not a function;
// since #0bxc4jh the narrowed call keeps its object, so it pins the call off the handle that blocks.
// node_process_handle_identity.a reads the handle twice: Node's is one object for the process, where
// both backends once made a new one on each read and printed same false. The detached fixtures read
// setBlocking off the handle through a let, a parameter, another object's field, a call's result and
// a computed key, roads #5abf5v8's origin walk doesn't follow, and call it bare, and the copy calls it
// off another object: Node's checks its receiver and throws TypeError: Illegal invocation, where both
// backends' closure ignored its receiver and blocked (#0bxc4jh). node_process_handle_method.a calls it
// off the handle, unguarded, and blocks, and node_process_handle_asserted.ts calls it off a let-held
// handle through a non-null assertion, handle.setBlocking!(true), which keeps its object and blocks
// where the plain road reached the throwing closure. node_process_handle_optional.a calls it off the
// handle through ?., which the JavaScript backend's optional call reaches without adamicCallee, and
// blocks.
func TestNodeProcessHandleView(test *testing.T) {
	test.Parallel()
	for _, fixture := range []struct {
		name          string
		file, present string
	}{
		{"node_process_handle_view.a", "set blocking\n", "set blocking\n"},
		{"node_process_handle_identity.a", "handle false\nsame true\n", "handle true\nsame true\n"},
		{"node_process_handle_detached_let.a", "no handle\n", "TypeError Illegal invocation\n"},
		{"node_process_handle_detached_parameter.a", "no handle\n", "TypeError Illegal invocation\n"},
		{"node_process_handle_detached_field.a", "no handle\n", "TypeError Illegal invocation\n"},
		{"node_process_handle_detached_result.a", "no handle\n", "TypeError Illegal invocation\n"},
		{"node_process_handle_detached_key.a", "no handle\n", "TypeError Illegal invocation\n"},
		{"node_process_handle_detached_copy.a", "no handle\n", "TypeError Illegal invocation\n"},
		{"node_process_handle_method.a", "no handle\n", "blocked\n"},
		{"node_process_handle_optional.a", "no handle\n", "blocked\n"},
		{"node_process_handle_asserted.ts", "no handle\n", "blocked\n"},
	} {
		test.Run(fixture.name, func(test *testing.T) {
			test.Parallel()
			path, binary, script := sanitized(test, "go/tests/oracle/testdata/"+fixture.name)
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			release := filepath.Join(test.TempDir(), "release")
			if buildError := native.Build(
				native.C(program),
				release,
				native_runtime.Options{Release: true},
			); buildError != nil {
				test.Fatal(buildError)
			}
			runner := filepath.Join(repository, "go/tests/oracle/node/node.mjs")
			for _, destination := range []string{"file", "pipe", "tty"} {
				expected := fixture.present
				if destination == "file" {
					expected = fixture.file
				}
				truth := nodeProcessTerminal(
					test,
					destination,
					"node",
					"--disable-warning=ExperimentalWarning",
					runner,
					path,
				)
				if truth.exitCode != 0 || string(truth.stdout) != expected || len(truth.stderr) != 0 {
					test.Fatalf(
						"%s: unexpected Node result %d %q %q",
						destination,
						truth.exitCode,
						truth.stdout,
						truth.stderr,
					)
				}
				for _, command := range [][]string{
					{binary},
					{release},
					{"node", "--disable-warning=ExperimentalWarning", runner, script},
				} {
					got := nodeProcessTerminal(test, destination, command...)
					if difference := disagreement(truth, got); difference != "" {
						test.Fatalf(
							"%s %s: %s\nNode %q\ngot %q %q",
							destination,
							filepath.Base(command[len(command)-1]),
							difference,
							truth.stdout,
							got.stdout,
							got.stderr,
						)
					}
				}
			}
		})
	}
}

// node_process_handle_detached.a reads setBlocking off stdout's handle into a const and calls it bare.
// Node's is Pipe.prototype's, which needs the handle as its receiver, so on a pipe it throws
// TypeError: Illegal invocation. Both backends' handle held a closure that ignored its receiver, and
// printed after (#5abf5v8); it throws now, as Node's does (#0bxc4jh), and the read still stops
// before either backend, by name, where it's made. The fixture keeps a directory of its own, since
// flow's and fresh's corpora lower every program at the top of testdata.
func TestNodeProcessHandleDetachedStops(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(
		repository,
		"go/tests/oracle/testdata/node_process_handle_refused/node_process_handle_detached.a",
	))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := nodeProcessTerminal(
		test,
		"pipe",
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
		path,
	)
	if truth.exitCode == 0 || len(truth.stdout) != 0 || !strings.Contains(string(truth.stderr), "Illegal invocation") {
		test.Fatalf("unexpected Node result %d %q %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	_, loweredError := lowered(test, path)
	var missing *lower.NotYet
	if !errors.As(loweredError, &missing) ||
		!strings.Contains(missing.Where, "node_process_handle_detached.a:3:13") ||
		!strings.Contains(missing.What, "process.stdout._handle's setBlocking as a value") {
		test.Fatalf("want a stop at the read of setBlocking, got %v", loweredError)
	}
	test.Logf("Node on a pipe exits %d with %q; stop: %v", truth.exitCode, truth.stderr, loweredError)
}

// The calls that would reach the handle's setBlocking without its object, through a computed key or a
// bind, stop by name in a program that reads the handle, wherever the object came from: off a
// parameter and off a call's result, roads stdoutHandleOrigin doesn't follow. Node calls each with the
// handle as this and blocks, where the closure would throw Illegal invocation (Runtime's must 2 on
// #0bxc4jh, Lower's ruling (b); #17pfbkk lifts the computed key's stop). A program that doesn't read
// the handle keeps o['setBlocking']() as it was. A key whose type is a union naming setBlocking, or a
// type parameter constrained to it, stops too (Runtime's must A), and so does a program that reads the
// handle only as process.stdout['_handle'] (must B), or one whose handle read sits in a module it
// imports, never in its root (Lower's must). Mutants: the computed key's arm dropped, and the
// computed fixtures lower; the bind's arm dropped, and the bind fixture lowers; readsStdoutHandle
// answering false, and every fixture lowers; the union arm dropped, and only the union fixture lowers;
// the constraint arm dropped, and only the generic one stops elsewhere; readsStdoutHandle's element arm
// dropped, and only the element-read fixture lowers; load's Files() scanned in moduleOrder's place, and
// only the two-module fixture lowers.
func TestNodeProcessHandleUnheldCallsStop(test *testing.T) {
	test.Parallel()
	for _, fixture := range []struct{ name, where, what string }{
		{"node_process_handle_computed_literal.a", ":7:", "a call through a computed key naming setBlocking"},
		{"node_process_handle_computed_key.a", ":10:", "a call through a computed key naming setBlocking"},
		{"node_process_handle_bind.a", ":7:", "a bind of a field named setBlocking"},
		{"node_process_handle_computed_union.a", ":11:", "a call through a computed key naming setBlocking"},
		{"node_process_handle_computed_generic.a", ":7:", "a call through a computed key naming setBlocking"},
		{"node_process_handle_element_read.a", ":7:", "a call through a computed key naming setBlocking"},
		{"node_process_handle_module.a", ":7:", "a call through a computed key naming setBlocking"},
	} {
		test.Run(fixture.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/node_process_handle_refused", fixture.name),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := nodeProcessTerminal(
				test,
				"pipe",
				"node",
				"--disable-warning=ExperimentalWarning",
				filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
				path,
			)
			if truth.exitCode != 0 || string(truth.stdout) != "blocked\n" {
				test.Fatalf("unexpected Node result %d %q %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			_, loweredError := lowered(test, path)
			var missing *lower.NotYet
			if !errors.As(loweredError, &missing) ||
				!strings.Contains(missing.Where, fixture.name+fixture.where) ||
				!strings.Contains(missing.What, fixture.what) {
				test.Fatalf("want a stop at the call, got %v", loweredError)
			}
		})
	}
	test.Run("no handle", func(test *testing.T) {
		test.Parallel()
		path := filepath.Join(test.TempDir(), "no_handle.a")
		source := "const o = { setBlocking: (value: boolean): void => { console.log(String(value)); } };\no['setBlocking'](true);\n"
		if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		_, loweredError := lowered(test, path)
		var missing *lower.NotYet
		if errors.As(loweredError, &missing) && strings.Contains(missing.What, "naming setBlocking") {
			test.Fatalf("a program that doesn't read the handle stopped: %v", loweredError)
		}
	})
}

func TestNodeProcessMissingMark(test *testing.T) {
	test.Parallel()
	path, binary, script := sanitized(test, "go/tests/oracle/testdata/node_process_missing_mark.a")
	truth := onNode(test, path)
	if truth.exitCode != 70 || !strings.Contains(string(truth.stderr), `The "drop" performance mark has not been set`) {
		test.Fatalf("unexpected Node result %d %s", truth.exitCode, truth.stderr)
	}
	for _, got := range []run{execute(test, binary), onNode(test, script)} {
		if difference := disagreement(truth, got); difference != "" {
			test.Fatalf("%s: %s", difference, got.stderr)
		}
	}
}

// The cwd bootstrap and node:path's functions belong to the shared runtime, not this copied process
// unit: node_process.c's __dirname calls node_path.c's adamic_node_path_dirname, which no copy defines.
func nodeProcessMutantNames(source, prefix string) string {
	renamed := strings.ReplaceAll(source, "adamic_node_", prefix)
	renamed = strings.ReplaceAll(renamed, prefix+"path_", "adamic_node_path_")
	return strings.ReplaceAll(renamed, prefix+"wasi_cwd", "adamic_node_wasi_cwd")
}

// Renaming the unit's exported symbols makes a second runtime in this translation unit.
// Each mutant compiles and runs under sanitizers; only its Node comparison may reject it.
func nodeProcessMutant(test *testing.T, fixture, before, after string) (string, string) {
	test.Helper()
	path := filepath.Join(repository, "go/tests/oracle/testdata", fixture)
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	data, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/node_process.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	source := string(data)
	if strings.Count(source, before) != 1 {
		test.Fatalf("mutant anchor %q occurs %d times", before, strings.Count(source, before))
	}
	source = strings.Replace(source, before, after, 1)
	source = nodeProcessMutantNames(source, "mutant_node_")
	code := nodeProcessMutantNames(native.C(program), "mutant_node_")
	if before == "return adamic_write_raw(adamic_stdout, text);" {
		// Main lowers raw output directly; keep this mutant on that emitted route.
		code = strings.ReplaceAll(code, "adamic_write_raw(adamic_stdout, ", "mutant_node_stdout_write(")
	}
	code = strings.Replace(
		code,
		"adamic_start(argc, argv);",
		"adamic_start(argc, argv); mutant_node_process_start(argc, argv);",
		1,
	)
	binary := filepath.Join(test.TempDir(), "mutant")
	if buildError := native.Build(source+"\n"+code, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	return path, binary
}

func TestNodeProcessMutants(test *testing.T) {
	test.Parallel()
	for _, mutant := range []struct{ name, fixture, before, after string }{
		{
			"cwd",
			"node_process_host.a",
			"current_directory = result;\n    return adamic_retain(result);",
			"adamic_release(result);\n    return adamic_node_platform();",
		},
		{"platform", "node_process_host.a", `ADAMIC_STRING("linux")`, `ADAMIC_STRING("wrong")`},
		{
			"EOL",
			"node_process_host.a",
			"return adamic_host_eol();",
			"static adamic_string newline = ADAMIC_STRING(\"\\r\\n\"); return &newline;",
		},
		{
			"nextTick feature",
			"node_process_host.a",
			"bool adamic_node_next_tick_feature(void) { return true; }",
			"bool adamic_node_next_tick_feature(void) { return false; }",
		},
		{"pid range", "node_process_host.a", "return (double)getpid();", "return 0;"},
		{"argv", "node_process_host.a", "arguments = adamic_host_argv();", "arguments = adamic_host_exec_argv();"},
		{
			"execArgv",
			"node_process_host.a",
			"execution_arguments = adamic_host_exec_argv();",
			"execution_arguments = adamic_host_exec_argv(); static adamic_string flag = ADAMIC_STRING(\"--prof\"); adamic_array_push(execution_arguments, (adamic_value){.reference = &flag});",
		},
		{"handle feature", "node_process_terminal.a", " || S_ISREG(info.st_mode)", " || !S_ISREG(info.st_mode)"},
		{
			"write",
			"node_process_host.a",
			"return adamic_write_raw(adamic_stdout, text);",
			"adamic_write_line(adamic_stdout, text); return true;",
		},
		{
			"memory range",
			"node_process_host.a",
			"result->slots[0].number = observations.heapUsed;",
			"result->slots[0].number = observations.heapUsed - observations.heapUsed - 1;",
		},
		{
			"monotonic now",
			"node_process_performance.a",
			"return adamic_host_performance_now();",
			"return -adamic_host_performance_now();",
		},
		{
			"time origin range",
			"node_process_performance.a",
			"return adamic_host_time_origin();",
			"return -adamic_host_time_origin();",
		},
		{
			"performance hooks",
			"node_process_performance_core.a",
			"performance_object->slots[0].number = adamic_host_time_origin();",
			"performance_object->slots[0].number = 0;",
		},
		{
			"mark",
			"node_process_performance.a",
			"return entry(name, false, now, 0);",
			"return entry(name, false, now, 1);",
		},
		{"measure", "node_process_performance.a", "finish - begin", "begin - finish"},
		{
			"clear all marks",
			"node_process_cleared_marks.a",
			"name == NULL || (record->length",
			"name != NULL && (record->length",
		},
		{
			"clear named marks",
			"node_process_missing_mark.a",
			"void adamic_node_clear_marks(const adamic_string *name) { clear_marks(name); }",
			"void adamic_node_clear_marks(const adamic_string *name) { (void)name; }",
		},
		{
			"clear measures",
			"node_process_performance.a",
			"void adamic_node_clear_measures(const adamic_string *name) { (void)name; }",
			"void adamic_node_clear_measures(const adamic_string *name) { clear_marks(name); }",
		},
		{
			"stack trace limit",
			"node_error_stack_trace_limit.a",
			"return atomic_load_explicit(&stack_trace_limit, memory_order_relaxed);",
			"return 10;",
		},
	} {
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			if mutant.name == "platform" && runtime.GOOS == "darwin" {
				mutant.before = `ADAMIC_STRING("darwin")`
			}
			path, binary := nodeProcessMutant(test, mutant.fixture, mutant.before, mutant.after)
			if mutant.fixture == "node_process_terminal.a" {
				truth := nodeProcessTerminal(
					test,
					"tty",
					"node",
					"--disable-warning=ExperimentalWarning",
					filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
					path,
				)
				bad := nodeProcessTerminal(test, "tty", binary)
				if bad.exitCode != truth.exitCode ||
					string(bad.stderr) != string(truth.stderr) ||
					disagreement(truth, bad) != "stdout differs" {
					test.Fatalf("mutant not caught only by stdout: %d %q %q", bad.exitCode, bad.stdout, bad.stderr)
				}
			} else {
				absolute, absolutePathError := filepath.Abs(path)
				if absolutePathError != nil {
					test.Fatal(absolutePathError)
				}
				how := inputRun{
					directory: filepath.Dir(absolute),
					arguments: []string{"plain", "", "with space", "héllo 🌍", "--prof", "bad\xff"},
				}
				truth := onNodeWith(test, how, absolute)
				bad := executeInput(test, how, []string{"ASAN_OPTIONS=detect_leaks=0"}, binary, how.arguments...)
				difference := disagreement(truth, bad)
				expected := "stdout differs"
				if mutant.fixture == "node_process_missing_mark.a" {
					expected = "stderr differs"
				}
				if mutant.name == "clear measures" || mutant.name == "clear all marks" {
					expected = "exit codes differ"
				}
				if difference != expected || strings.Contains(string(bad.stderr), "Sanitizer") {
					test.Fatalf(
						"mutant not caught only by Node bytes: %s, exit %d vs %d\nNode %q %q\nbad %q %q",
						difference,
						bad.exitCode,
						truth.exitCode,
						truth.stdout,
						truth.stderr,
						bad.stdout,
						bad.stderr,
					)
				}
			}
			test.Log("mutant compiled and ran without sanitizer errors; Node comparison caught it")
		})
	}
}

func TestNodeProcessUnicodeDirectory(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/node_process_host.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	shared := sharedDirectory(test)
	directory := filepath.Join(shared, "héllo 🌍")
	if createDirectoryError := os.Mkdir(directory, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	how := inputRun{directory: directory, arguments: []string{"real directory", "bad\xff"}}
	truth := onNodeWith(test, how, path)
	backend := inputBackend(test, how, program, shared)
	got, binary := inputNatively(test, how, program, shared)
	for _, result := range []run{backend, got} {
		if difference := disagreement(truth, result); difference != "" {
			test.Fatal(difference)
		}
	}
	if report := inputLeaks(test, func() inputRun { return how }, program, binary); report != "" {
		test.Fatal(report)
	}
}

func TestNodeProcessBlocking(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux F_SETPIPE_SZ and inherited nonblocking pipe semantics")
	}
	path, binary, script := sanitized(test, "go/tests/oracle/testdata/node_process_blocking.a")
	runner := filepath.Join(repository, "go/tests/oracle/node/node.mjs")
	truth := nodeProcessTerminal(test, "backpressure", "node", "--disable-warning=ExperimentalWarning", runner, path)
	if truth.exitCode != 0 || len(truth.stdout) != 200000 || len(truth.stderr) != 0 {
		test.Fatalf("unexpected Node blocking result %d %d %s", truth.exitCode, len(truth.stdout), truth.stderr)
	}
	for _, command := range [][]string{{binary}, {"node", "--disable-warning=ExperimentalWarning", runner, script}} {
		if difference := disagreement(truth, nodeProcessTerminal(test, "backpressure", command...)); difference != "" {
			test.Fatal(difference)
		}
	}
	// Main retries `EAGAIN`, so both blocking and nonblocking descriptors can drain
	// every byte. Observe the descriptor itself so retrying cannot mask a no-op.
	flagsSource := `const fs = await import('node:fs');
function flags() {
 const line = fs.readFileSync('/proc/self/fdinfo/1','utf8').split('\n').find(line => line.startsWith('flags:'));
 if (line === undefined) throw Error('missing descriptor flags');
 return Number.parseInt(line.slice(6).trim(), 8);
}
const before = (flags() & 2048) !== 0;
process.stdout._handle.setBlocking(true);
console.log(before + ' ' + ((flags() & 2048) !== 0));`
	flagsTruth := nodeProcessTerminal(test, "backpressure", "node", "--input-type=module", "-e", flagsSource)
	if flagsTruth.exitCode != 0 || len(flagsTruth.stderr) != 0 || string(flagsTruth.stdout) != "true false\n" {
		test.Fatalf("Node must clear an inherited nonblocking flag: %+v", flagsTruth)
	}
	code := `#include "adamic.h"
#include <fcntl.h>
int main(void) {
 adamic_start(0, NULL);
 if ((fcntl(1, F_GETFL) & O_NONBLOCK) == 0) return 2;
 adamic_object *handle = adamic_node_stdout_handle();
 if (handle == NULL) return 3;
 adamic_closure *method = handle->slots[0].reference;
 adamic_value arguments[] = {{.boolean = true}};
 (void)method->code(method, arguments);
 if (adamic_thrown == NULL) return 5;
 adamic_release(adamic_thrown);
 adamic_thrown = NULL;
 if ((fcntl(1, F_GETFL) & O_NONBLOCK) == 0) return 6;
 (void)adamic_node_stdout_handle_call(method, handle, arguments);
 int flags = fcntl(1, F_GETFL);
 adamic_release(handle);
 if (flags < 0) return 4;
 static adamic_string blocked = ADAMIC_STRING("true false"), unchanged = ADAMIC_STRING("true true");
 adamic_write_line(adamic_stdout, (flags & O_NONBLOCK) != 0 ? &unchanged : &blocked);
 return 0;
}`
	for _, mutant := range []bool{false, true} {
		implementation := code + "\n"
		if mutant {
			data, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/node_process.c"))
			if readError != nil {
				test.Fatal(readError)
			}
			anchor := "(void)fcntl(STDOUT_FILENO, F_SETFL, flags);"
			if strings.Count(string(data), anchor) != 1 {
				test.Fatal("blocking mutation anchor changed")
			}
			changed := strings.Replace(string(data), anchor, "(void)flags;", 1)
			implementation = nodeProcessMutantNames(changed+"\n"+code+"\n", "blocking_probe_node_")
		}
		probe := filepath.Join(test.TempDir(), "flags")
		if buildError := native.Build(
			implementation,
			probe,
			native_runtime.Options{Sanitize: true},
		); buildError != nil {
			test.Fatal(buildError)
		}
		got := nodeProcessTerminal(test, "backpressure", probe)
		if got.exitCode != 0 || len(got.stderr) != 0 {
			test.Fatalf("descriptor probe must run cleanly: %+v", got)
		}
		difference := disagreement(flagsTruth, got)
		if !mutant && difference != "" {
			test.Fatalf("blocking descriptor control: %s", difference)
		}
		if mutant && difference != "stdout differs" {
			test.Fatalf("Node alone must catch unchanged descriptor flags: %q", difference)
		}
	}
	test.Log(
		"setBlocking no-op ran cleanly under ASan/UBSan; only Node's descriptor flags caught it; the slot's closure called bare threw and left the flags; the 200 KB controls still drain completely",
	)

}

func TestNodeProcessCachedDirectory(test *testing.T) {
	test.Parallel()
	path, binary, script := sanitized(test, "go/tests/oracle/testdata/node_process_cached_cwd.a")
	_, mutant := nodeProcessMutant(
		test,
		"node_process_cached_cwd.a",
		"if (current_directory != NULL) { return adamic_retain(current_directory); }",
		"if (false) { return adamic_retain(current_directory); }",
	)
	runner, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/node/node.mjs"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	driver, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/node_process_cached_cwd.py"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	observe := func(command ...string) run {
		result := execute(test, "python3", append([]string{driver}, command...)...)
		if result.exitCode != 0 {
			test.Fatalf("cwd driver: %s", result.stderr)
		}
		var observed struct {
			Stdout, Stderr []byte
			ExitCode       int
		}
		if decodeError := json.Unmarshal(result.stdout, &observed); decodeError != nil {
			test.Fatal(decodeError)
		}
		return run{stdout: observed.Stdout, stderr: observed.Stderr, exitCode: observed.ExitCode}
	}
	truth := observe("node", "--disable-warning=ExperimentalWarning", runner, path)
	if truth.exitCode != 0 || string(truth.stdout) != "ready\ncached true\n" {
		test.Fatalf("unexpected Node cached cwd: %d %q %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	for _, command := range [][]string{{binary}, {"node", "--disable-warning=ExperimentalWarning", runner, script}} {
		if difference := disagreement(truth, observe(command...)); difference != "" {
			test.Fatal(difference)
		}
	}
	bad := observe(mutant)
	if bad.exitCode != 70 ||
		!strings.Contains(string(bad.stderr), "ENOENT") ||
		strings.Contains(string(bad.stderr), "Sanitizer") {
		test.Fatal("uncached cwd mutant did not fail only Node comparison")
	}
	test.Log(
		"uncached cwd mutant compiled and ran without sanitizer errors; Node keeps its cached path, mutant panics with ENOENT",
	)
}

func TestNodeProcessUnsupportedOperationsStayLoud(test *testing.T) {
	test.Parallel()
	for name, source := range map[string]string{
		"performance entries": "import { performance } from 'node:perf_hooks'; performance.getEntries();",
		"measure options":     "import { performance } from 'node:perf_hooks'; performance.measure('x', {start: 0});",
		"write backpressure":  "import 'node:process'; const accepted = process.stdout.write('x'); console.log(String(accepted));",
		"nextTick callback":   "import 'node:process'; process.nextTick(() => { console.log('tick'); });",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "node_process_unsupported.a")
			if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			_, loweredError := lowered(test, path)
			var missing *lower.NotYet
			if !errors.As(loweredError, &missing) {
				test.Fatalf("must fail before C generation with NotYet, got %v", loweredError)
			}
			test.Log(missing)
		})
	}
}

// A raw write must not put a regular file into pipe-buffer mode. fstat reads
// the real descriptor without invoking an Adamic operation that would flush it.
func TestNodeProcessRawWriteFileModeMutant(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "main.a")
	source := `import fs from 'node:fs'; process.stdout.write('raw|'); console.log('line'); console.log(String(fs.fstatSync(1).size));`
	if writeError := os.WriteFile(path, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	observe := func(name string, arguments ...string) run {
		file, createError := os.Create(filepath.Join(test.TempDir(), "stdout"))
		if createError != nil {
			test.Fatal(createError)
		}
		// Ignored: every write to the file is unbuffered and lands before it is read back by name, so a close that
		// fails loses nothing this observation reads.
		defer file.Close()
		// CaptureTo drains pipes; redirect inside the child so descriptor 1 is a real file.
		redirect := []string{
			"-c",
			`raw_output=$1; shift; exec "$@" > "$raw_output"`,
			"raw-file-probe",
			file.Name(),
			name,
		}
		timeoutContext, command := bounded(test, "/bin/sh", append(redirect, arguments...)...)
		var stderr bytes.Buffer
		command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
		if captureToError := child_guard.CaptureTo(timeoutContext, command, file, &stderr); captureToError != nil {
			test.Fatalf("file observation must finish cleanly: %v\n%s", captureToError, stderr.Bytes())
		}
		if stderr.Len() != 0 {
			test.Fatalf("file observation must have clean stderr: %s", stderr.Bytes())
		}
		data, readError := os.ReadFile(file.Name())
		if readError != nil {
			test.Fatal(readError)
		}
		return run{stdout: data, stderr: stderr.Bytes()}
	}
	truth := observe(
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
		path,
	)
	if string(truth.stdout) != "raw|line\n9\n" || len(truth.stderr) != 0 {
		test.Fatalf("unexpected Node file observation: %+v", truth)
	}
	data, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/adamic.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	runtimeSource := string(data)
	prefix := ""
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
		prefix += "#define " + name + " raw_file_probe_" + name + "\n"
	}
	harness := `
int main(void) {
 adamic_start(0, NULL);
 static adamic_string raw = ADAMIC_STRING("raw|"), line = ADAMIC_STRING("line");
 (void)adamic_write_raw(adamic_stdout, &raw);
 adamic_write_line(adamic_stdout, &line);
 struct stat information;
 if (fstat(1, &information) != 0) return 1;
 adamic_string *size = adamic_string_from_number((double)information.st_size);
 adamic_write_line(adamic_stdout, size);
 adamic_release(size);
 return 0;
}
`
	for _, mutant := range []bool{false, true} {
		implementation := runtimeSource
		if mutant {
			start := strings.Index(implementation, "static void output_start(")
			before := "output_mode = isatty(adamic_stdout) || regular_file ? 2 : 1;"
			if start < 0 || strings.Count(implementation[start:], before) != 1 {
				test.Fatal("raw file-mode mutation anchor changed")
			}
			implementation = implementation[:start] + strings.Replace(
				implementation[start:],
				before,
				"output_mode = isatty(adamic_stdout) ? 2 : 1; (void)regular_file;",
				1,
			)
		}
		binary := filepath.Join(test.TempDir(), "probe")
		if buildError := native.Build(
			prefix+implementation+harness,
			binary,
			native_runtime.Options{Sanitize: true},
		); buildError != nil {
			test.Fatal(buildError)
		}
		got := observe(binary)
		difference := disagreement(truth, got)
		if !mutant && difference != "" {
			test.Fatalf("raw file control: %s", difference)
		}
		if mutant && difference != "stdout differs" {
			test.Fatalf("Node alone must catch raw pipe mode: %q", difference)
		}
	}
	test.Log(
		"raw file-mode mutant exited 0 with clean sanitizers and leaks; only Node's descriptor-size observation caught it",
	)
}
