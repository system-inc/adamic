package native_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/internal/leak_check"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

func timerHarness(test *testing.T) string {
	test.Helper()
	source, readError := os.ReadFile("testdata/timers/harness.c")
	if readError != nil {
		test.Fatal(readError)
	}
	return string(source)
}

// timerRun runs name until it exits, its process group killed when the test ends or test_deadline's teardown comes
// before go test's alarm. A run the teardown killed fails the test, so a hang never reads as an exit status.
func timerRun(test *testing.T, environment []string, name string, arguments ...string) leak_check.Run {
	test.Helper()
	teardownContext := test_deadline.Context(test)
	run, runError := timerCapture(test, teardownContext, environment, name, arguments...)
	if teardownContext.Err() != nil {
		test.Fatalf("%s killed at the test's teardown: %v", name, runError)
	}
	var exited *exec.ExitError
	if runError != nil && !errors.As(runError, &exited) {
		test.Fatalf("%s didn't run to its exit: %v", name, runError)
	}
	return run
}

// timerRunWithin is timerRun for a mutant that never ends, with limit its catch window: the run is killed at the
// limit, and expired says it was. Load only lengthens a loop that never ends, so the window never fails a correct
// run, which runs under timerRun with no limit.
func timerRunWithin(
	test *testing.T,
	limit time.Duration,
	environment []string,
	name string,
	arguments ...string,
) (leak_check.Run, bool) {
	test.Helper()
	teardownContext := test_deadline.Context(test)
	windowContext, cancel := context.WithTimeout(teardownContext, limit)
	defer cancel()
	run, runError := timerCapture(test, windowContext, environment, name, arguments...)
	if teardownContext.Err() != nil {
		test.Fatalf("%s killed at the test's teardown before its %s window: %v", name, limit, runError)
	}
	return run, windowContext.Err() == context.DeadlineExceeded
}

// timerCapture runs name in its own process group, killed when captureContext ends, and gives its exit as the run's:
// 0 for success, the status it exited with, or -1 for a signal.
func timerCapture(
	test *testing.T,
	captureContext context.Context,
	environment []string,
	name string,
	arguments ...string,
) (leak_check.Run, error) {
	test.Helper()
	command := exec.CommandContext(test.Context(), name, arguments...)
	command.Env = append(os.Environ(), environment...)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	runError := child_guard.CaptureTo(captureContext, command, &stdout, &stderr)
	exit := 0
	if runError != nil {
		exit = -1
		if command.ProcessState != nil {
			exit = command.ProcessState.ExitCode()
		}
	}
	return leak_check.Run{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: exit}, runError
}
func timerNode(test *testing.T, mode string) []byte {
	test.Helper()
	// .a is deliberate: no new TypeScript source files in an Adamic unit.
	run := timerNodeRun(test, mode, false)
	if run.ExitCode != 0 || len(run.Stderr) != 0 {
		test.Fatalf("Node: %+v", run)
	}
	return run.Stdout
}

func timerNodeRun(test *testing.T, mode string, formatted bool) leak_check.Run {
	test.Helper()
	nodeArguments := []string{}
	if formatted {
		// The unchanged house oracle reports uncaught errors exactly as
		// adamic_uncaught: one panic line and exit 70 (raw Node exits 1). adamic.mjs re-exports json_encode.mjs and
		// json_decode.mjs.
		// Reads: go/tests/oracle/node/adamic.mjs
		// Reads: go/tests/oracle/node/json_decode.mjs
		// Reads: go/tests/oracle/node/json_encode.mjs
		runtime, absolutePathError := filepath.Abs("../../tests/oracle/node/adamic.mjs")
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		nodeArguments = append(nodeArguments, "--import", runtime)
	}
	nodeArguments = append(nodeArguments, "--input-type=commonjs", "-e",
		`require('node:vm').runInThisContext(require('node:fs').readFileSync(process.argv[1], 'utf8'))`,
		"testdata/timers/oracle.a", mode)
	return timerRun(test, nil, "node", nodeArguments...)
}

// timerMutantWindow is TestTimerMutants' limit for its mutants that never end. The 3 s is the catch window: such a
// mutant never ends, and load only lengthens it. Every correct run is waited on until it exits.
const timerMutantWindow = 3 * time.Second

// A timer phase that starves the pending host completion never ends, red at the test's teardown; TestTimerMutants'
// turn-phase-never-yields catches that mutant in its 3 s window.
func TestTimerTurnPhaseYieldsToHostCompletion(test *testing.T) {
	test.Parallel()
	run := timerRun(test, nil, timerProduct(test, "release", native_runtime.Options{Release: true}), "turn-phase")
	if run.ExitCode != 0 || len(run.Stderr) != 0 || !bytes.Equal(run.Stdout, timerNode(test, "turn-phase")) {
		test.Fatalf("timer phase must yield to Node's pending completion: %+v", run)
	}
}

func timerThrowOracle(test *testing.T) leak_check.Run {
	test.Helper()
	run := timerNodeRun(test, "throw", true)
	if run.ExitCode != 70 || string(run.Stderr) != "adamic: panic: Error: timer callback failed\n" {
		test.Fatalf("house Node uncaught format: %+v", run)
	}
	return run
}
func TestTimerCallbackThrowMatchesNode(test *testing.T) {
	test.Parallel()
	raw := timerNodeRun(test, "throw", false)
	found := false
	for _, line := range strings.Split(string(raw.Stderr), "\n") {
		found = found || line == "Error: timer callback failed"
	}
	if raw.ExitCode != 1 || !found {
		test.Fatalf("raw Node must throw: %+v", raw)
	}
	oracle := timerThrowOracle(test)
	released := timerRun(test, nil, timerProduct(test, "release", native_runtime.Options{Release: true}), "throw")
	if released.ExitCode != oracle.ExitCode ||
		!bytes.Equal(released.Stdout, oracle.Stdout) ||
		!bytes.Equal(released.Stderr, oracle.Stderr) {
		test.Fatalf("uncaught callback differs from Node's house format: native %+v Node %+v", released, oracle)
	}
	checked := timerRun(
		test,
		[]string{"ASAN_OPTIONS=detect_leaks=0:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"},
		timerProduct(test, "sanitized", native_runtime.Options{Sanitize: true, Count: true}),
		"throw",
	)
	if checked.ExitCode != oracle.ExitCode ||
		!bytes.Equal(checked.Stdout, oracle.Stdout) ||
		!bytes.HasPrefix(checked.Stderr, oracle.Stderr) ||
		bytes.Contains(checked.Stderr, []byte("Sanitizer")) ||
		bytes.Contains(checked.Stderr, []byte("runtime error:")) {
		test.Fatalf("sanitized uncaught callback: %+v", checked)
	}
}

const timerCustomHooksMessage = "adamic: panic: NotYet: timers with custom host loop hooks\n"

func timerCustomHooksRefused(run leak_check.Run) bool {
	return run.ExitCode == 70 && bytes.HasPrefix(run.Stderr, []byte(timerCustomHooksMessage))
}

func TestTimerCustomHooksRefused(test *testing.T) {
	test.Parallel()
	run := timerRun(test, nil, timerProduct(test, "release", native_runtime.Options{Release: true}), "custom-hooks")
	if !timerCustomHooksRefused(run) || string(run.Stderr) != timerCustomHooksMessage {
		test.Fatalf("custom hooks must refuse with the exact provider NotYet: %+v", run)
	}
}

func TestTimersAgainstNode(test *testing.T) {
	test.Parallel()
	code := timerHarness(test)
	binary := timerProduct(test, "sanitized", native_runtime.Options{Sanitize: true, Count: true})
	released := timerProduct(test, "release", native_runtime.Options{Release: true})
	for _, mode := range []string{
		"turn-phase",
		"order",
		"interval",
		"cancel",
		"cancel-self",
		"foreign",
		"unref",
		"unref-live",
		"deadlines",
		"graph",
		"arity",
		"host",
	} {
		test.Run(mode, func(test *testing.T) {
			test.Parallel()
			run := timerRun(
				test,
				[]string{"ASAN_OPTIONS=detect_leaks=0:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"},
				binary,
				mode,
			)
			if run.ExitCode != 0 {
				test.Fatalf("native: %+v", run)
			}
			if report := leak_check.Unbalanced(run); report != "" {
				test.Fatal(report)
			}
			release := timerRun(test, nil, released, mode)
			if release.ExitCode != 0 || len(release.Stderr) != 0 || !bytes.Equal(release.Stdout, run.Stdout) {
				test.Fatalf("release differs: %+v", release)
			}
			if !bytes.Equal(run.Stdout, timerNode(test, mode)) {
				test.Fatalf("Node mismatch: native %q Node %q", run.Stdout, timerNode(test, mode))
			}
			report, checkError := leak_check.Check(
				leak_check.Program{C: code, Sanitized: binary, Counted: filepath.Join(test.TempDir(), "counted"),
					Arguments: func() []string { return []string{mode} },
					Execute: func(environment []string, name string, arguments ...string) leak_check.Run {
						return timerRun(test, environment, name, arguments...)
					},
					BuildCounted: func(_ string, output string) error {
						return copyTimerProduct(
							timerProduct(test, "counted", native_runtime.Options{Count: true}),
							output,
						)
					}},
			)
			if checkError != nil || report != "" {
				test.Fatalf("leak_check: %v %s", checkError, report)
			}
			test.Log(strings.TrimSpace(string(run.Stderr)))
		})
	}
}

type timerRuntime struct{ directory string }

// build links code against this mutant runtime the way native.Build links a product: through clangIn, with the build
// directory and the runtime's directory mapped out of everything the compile records of a path. A bare clang here put
// the product's random staging directory into __FILE__ and the debug info, so no two builds of one mutant matched, even
// on one box (Loom's Builder, #landing90, Nov 2). TestTimerMutantProductIsReproducible pins it, and
// TestTimerMutantProductPinCatchesBareClang shows the pin goes red with the old bare clang.
func (runtime timerRuntime) build(code, output string, options native_runtime.Options) error {
	library, runtimeLibraryError := native_runtime.RuntimeLibrary(runtime.directory, options)
	if runtimeLibraryError != nil {
		return runtimeLibraryError
	}
	if buildWithRuntimeError := native.BuildWithRuntime(code, output, options, library); buildWithRuntimeError != nil {
		return fmt.Errorf("mutant must compile: %w", buildWithRuntimeError)
	}
	return nil
}

// timerBuildBare is the probe build this file used before #landing90: the source written beside the output and compiled
// by a bare clang. It stays only as the pin's mutant.
func timerBuildBare(code, output string, options native_runtime.Options, library string) error {
	source := output + ".c"
	if writeError := os.WriteFile(source, []byte(code), 0o600); writeError != nil {
		return writeError
	}
	arguments := append(native.LinkFlags(options), "-I", filepath.Dir(library), "-o", output, source)
	arguments = append(arguments, native_runtime.RuntimeLinkFlags(library)...)
	arguments = append(arguments, "-lm")
	result, combinedOutputError := exec.Command("clang", arguments...).CombinedOutput()
	if combinedOutputError != nil {
		return fmt.Errorf("mutant must compile: %w\n%s", combinedOutputError, result)
	}
	return nil
}

type timerMutation struct{ name, mode, file, before, after, caught string }

var timerMutations = []timerMutation{
	{
		"turn-phase-never-yields",
		"turn-phase",
		"async.c",
		"timer_dispatch(turn_time)",
		"timer_dispatch(timer_now())",
		"deadline",
	},
	{
		"callback-uncaught-omitted",
		"throw",
		"timers_impl.h",
		"    if (adamic_thrown != NULL) adamic_uncaught();",
		"    /* mutant: ignore the callback's pending exception */",
		"throw",
	},
	{
		"custom-hooks-admitted",
		"custom-hooks",
		"timers_impl.h",
		"if (host_wait_hook != host_default_wait) {",
		"if (false) {",
		"custom-hooks",
	},
	{
		"released-before-last-fire",
		"interval",
		"timers_impl.h",
		"chosen->firing = false;",
		"if (chosen->active) adamic_release(chosen->callback);\n    chosen->firing = false;",
		"heap-use-after-free",
	},
	{
		"foreign-cancellation",
		"foreign",
		"timers_impl.h",
		"if (handle.provider != &timer_provider) return NULL;",
		"(void)handle.provider;",
		"Assertion",
	},
	{"unref-ignored", "unref", "timers_impl.h", "entry->referenced = false;", "entry->referenced = true;", "Node"},
	{
		"cancel-leaks-registration",
		"cancel",
		"timers_impl.h",
		"if (!entry->firing) timer_drop(entry);",
		"if (!entry->firing) { /* deliberately leak */ }",
		"leak",
	},
	{
		"cancel-frees-running-callback",
		"cancel-self",
		"timers_impl.h",
		"if (!entry->firing) timer_drop(entry);",
		"timer_drop(entry);",
		"heap-use-after-free",
	},
	{
		"promise-checkpoint-omitted",
		"order",
		"async.c",
		"timer_dispatch(turn_time)) drain_jobs();",
		"timer_dispatch(turn_time)) {}",
		"Node",
	},
	// A live timer missing from the identity table: clearTimeout misses it, so cancel's assertion fails.
	{
		"known-insert-dropped",
		"cancel",
		"timers_impl.h",
		"timer_known_insert(entry);",
		"/* mutant: the timer never joins the identity table */",
		"Assertion",
	},
	// A retired timer keeps its ref: the count never reaches zero, so the loop outlives its last timer.
	{
		"ref-count-kept-at-retire",
		"deadlines",
		"timers_impl.h",
		"timer_ref_leave(entry);\n    entry->previous = NULL;",
		"/* mutant: a retired timer keeps its ref */\n    entry->previous = NULL;",
		"live",
	},
}

// timerMutantTwice builds one mutant runtime, then links its sanitized probe into two output directories.
// RuntimeLibrary already maps the runtime directory; the pin varies the probe's build and output directories.
func timerMutantTwice(test *testing.T, bare bool) ([]byte, []byte) {
	test.Helper()
	mutation := timerMutations[5]
	if mutation.name != "unref-ignored" {
		test.Fatalf("timerMutations[5] is %s, want unref-ignored", mutation.name)
	}
	options := native_runtime.Options{Sanitize: true, Count: true}
	runtime := timerMutant(test, mutation.file, mutation.before, mutation.after)
	library, runtimeLibraryError := native_runtime.RuntimeLibrary(runtime.directory, options)
	if runtimeLibraryError != nil {
		test.Fatal(runtimeLibraryError)
	}
	build := native.BuildWithRuntime
	if bare {
		build = timerBuildBare
	}
	code := timerHarness(test)
	var built [2][]byte
	for index := range built {
		output := filepath.Join(test.TempDir(), "probe")
		if buildError := build(code, output, options, library); buildError != nil {
			test.Fatal(buildError)
		}
		data, readError := os.ReadFile(output)
		if readError != nil {
			test.Fatal(readError)
		}
		built[index] = data
	}
	return built[0], built[1]
}

func TestTimerMutantProductIsReproducible(test *testing.T) {
	test.Parallel()
	first, second := timerMutantTwice(test, false)
	if !bytes.Equal(first, second) {
		test.Fatalf(
			"one mutant built in two directories differs (%d and %d bytes): a path reached the binary",
			len(first),
			len(second),
		)
	}
}

func TestTimerMutantProductPinCatchesBareClang(test *testing.T) {
	test.Parallel()
	first, second := timerMutantTwice(test, true)
	if bytes.Equal(first, second) {
		test.Fatal("the bare-clang build matched across directories, so the reproducibility pin proves nothing")
	}
}

func timerMutant(test *testing.T, file, before, after string) timerRuntime {
	test.Helper()
	runtime := timerRuntime{test.TempDir()}
	// Reads: go/compiler/native_runtime/c/*
	entries, readDirectoryError := os.ReadDir("../native_runtime/c")
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	found := false
	for _, entry := range entries {
		if entry.IsDir() || (filepath.Ext(entry.Name()) != ".h" && filepath.Ext(entry.Name()) != ".c") {
			continue
		}
		data, readError := os.ReadFile(filepath.Join("../native_runtime/c", entry.Name()))
		if readError != nil {
			test.Fatal(readError)
		}
		if entry.Name() == file {
			if strings.Count(string(data), before) != 1 {
				test.Fatalf("mutation must name one site: %s %q", file, before)
			}
			data = []byte(strings.Replace(string(data), before, after, 1))
			found = true
		}
		if writeError := os.WriteFile(filepath.Join(runtime.directory, entry.Name()), data, 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	if !found {
		test.Fatalf("missing mutation file %s", file)
	}
	return runtime
}

func TestTimerMutants(test *testing.T) {
	test.Parallel()
	for _, mutant := range timerMutations {
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			binary := timerProduct(test, "mutant-"+mutant.name, native_runtime.Options{Sanitize: true, Count: true})
			if mutant.caught == "deadline" {
				run, expired := timerRunWithin(
					test,
					timerMutantWindow,
					[]string{"ASAN_OPTIONS=detect_leaks=0:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"},
					binary,
					mutant.mode,
				)
				if !expired ||
					bytes.Count(run.Stdout, []byte("interval\n")) < 2 ||
					bytes.Contains(run.Stdout, []byte("host\n")) ||
					len(run.Stderr) != 0 {
					test.Fatalf(
						"phase mutant must loop on the interval until its catch window ends: expired=%t %+v",
						expired,
						run,
					)
				}
				test.Log(
					"caught by its 3 s catch window; TestTimerTurnPhaseYieldsToHostCompletion meets it as a hang, red at the test's teardown",
				)
				return
			}
			if mutant.caught == "live" {
				// Killed at the window's end, the probe's buffered stdout past its flushed prefix is lost.
				run, expired := timerRunWithin(
					test,
					timerMutantWindow,
					[]string{"ASAN_OPTIONS=detect_leaks=0:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"},
					binary,
					mutant.mode,
				)
				if !expired || !bytes.HasPrefix(run.Stdout, []byte("prefix\n")) || len(run.Stderr) != 0 {
					test.Fatalf(
						"count mutant must keep the loop alive past its last timer until its catch window ends: expired=%t %+v",
						expired,
						run,
					)
				}
				test.Log("caught by its 3 s catch window: Node's loop ends once its last referenced timer runs")
				return
			}
			if mutant.caught == "throw" {
				run := timerRun(
					test,
					[]string{"ASAN_OPTIONS=detect_leaks=0:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"},
					binary,
					mutant.mode,
				)
				oracle := timerThrowOracle(test)
				if run.ExitCode == oracle.ExitCode && bytes.HasPrefix(run.Stderr, oracle.Stderr) {
					test.Fatal("uncaught callback mutant survived Node comparison")
				}
				if run.ExitCode != 0 {
					test.Fatalf("dropped uncaught must finish silently: %+v", run)
				}
				test.Log("caught by TestTimerCallbackThrowMatchesNode's exit and error-line comparison")
				return
			}
			code := timerHarness(test)
			if mutant.caught == "leak" {
				report, checkError := leak_check.Check(
					leak_check.Program{C: code, Sanitized: binary, Counted: filepath.Join(test.TempDir(), "counted"),
						BuildCounted: func(code, output string) error {
							return copyTimerProduct(
								timerProduct(test, "counted-"+mutant.name, native_runtime.Options{Count: true}),
								output,
							)
						},
						Arguments: func() []string { return []string{mutant.mode} },
						Execute: func(environment []string, name string, arguments ...string) leak_check.Run {
							return timerRun(test, environment, name, arguments...)
						}},
				)
				if checkError != nil || (!strings.Contains(report, "LeakSanitizer: detected memory leaks") &&
					!strings.Contains(report, "heap values leaked:")) {
					test.Fatalf("leak mutant must fail specifically the leak check: %v %q", checkError, report)
				}
				test.Log("caught by shared leak_check")
				return
			}
			run := timerRun(
				test,
				[]string{"ASAN_OPTIONS=detect_leaks=0:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"},
				binary,
				mutant.mode,
			)
			if mutant.caught == "custom-hooks" {
				if timerCustomHooksRefused(run) {
					test.Fatal("custom-hooks refusal pin did not catch mutant")
				}
				if run.ExitCode != 0 {
					test.Fatalf("admitted mutant must reach the harness return: %+v", run)
				}
			} else if mutant.caught == "Node" {
				if run.ExitCode != 0 {
					test.Fatalf("behavior mutant must finish: %+v", run)
				}
				if bytes.Equal(run.Stdout, timerNode(test, mutant.mode)) {
					test.Fatal("Node did not catch mutant")
				}
			} else if run.ExitCode == 0 || !strings.Contains(string(run.Stderr), mutant.caught) {
				test.Fatalf("want %s: %+v", mutant.caught, run)
			}
			test.Logf("caught by %s", mutant.caught)
		})
	}
}

// Products contain compiled probes only. Every comparison, sanitizer run and
// mutant assertion still executes in the ordinary test on the runner.
func timerProduct(test *testing.T, variant string, options native_runtime.Options) string {
	test.Helper()
	flags := append([]string{fmt.Sprintf("options=%+v", options)}, native_runtime.Flags(options)...)
	for _, variable := range []string{
		"ADAMIC_PROGRAM_REGION",
		"ADAMIC_NATIVE_SPLIT",
		"ADAMIC_NATIVE_JOBS",
		"CPATH",
		"C_INCLUDE_PATH",
		"SDKROOT",
		"MACOSX_DEPLOYMENT_TARGET",
	} {
		value, set := os.LookupEnv(variable)
		flags = append(flags, fmt.Sprintf("env:%s:set=%t:value=%s", variable, set, value))
	}
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	inputs := build_cache.Inputs{Name: "native-timers-" + variant, Files: compiler_inputs.Lowering(),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()), Flags: flags,
		Toolchain: []string{
			goruntime.Version(),
			goruntime.GOOS + "/" + goruntime.GOARCH,
			build_cache.CompilerReport("clang"),
			build_cache.Tool("ar", "--version"),
		}}
	directory := build_cache.Product(test, inputs, func(directory string) error {
		code := timerHarness(test)
		output := filepath.Join(directory, "probe")
		for _, mutation := range timerMutations {
			if variant == "mutant-"+mutation.name || variant == "counted-"+mutation.name {
				runtime := timerMutant(test, mutation.file, mutation.before, mutation.after)
				return runtime.build(code, output, options)
			}
		}
		if variant != "sanitized" && variant != "release" && variant != "counted" {
			return fmt.Errorf("unknown timer product %s", variant)
		}
		return native.Build(code, output, options)
	})
	build_cache.RequireArtifacts(test, directory, build_cache.Artifact{Name: "probe"})
	return filepath.Join(directory, "probe")
}
func copyTimerProduct(source, destination string) error {
	data, readError := os.ReadFile(source)
	if readError != nil {
		return readError
	}
	return child_guard.WriteProgram(destination, data)
}
func TestProduct_TimersSanitized(test *testing.T) {
	test.Parallel()
	timerProduct(test, "sanitized", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_TimersRelease(test *testing.T) {
	test.Parallel()
	timerProduct(test, "release", native_runtime.Options{Release: true})
}
func TestProduct_TimersCounted(test *testing.T) {
	test.Parallel()
	timerProduct(test, "counted", native_runtime.Options{Count: true})
}
func TestProduct_TimerMutantReleasedBeforeLastFire(test *testing.T) {
	test.Parallel()
	timerProduct(test, "mutant-released-before-last-fire", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_TimerMutantForeignCancellation(test *testing.T) {
	test.Parallel()
	timerProduct(test, "mutant-foreign-cancellation", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_TimerMutantUnrefIgnored(test *testing.T) {
	test.Parallel()
	timerProduct(test, "mutant-unref-ignored", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_TimerMutantCancelLeaksRegistration(test *testing.T) {
	test.Parallel()
	timerProduct(test, "mutant-cancel-leaks-registration", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_TimerMutantCancelLeaksCounted(test *testing.T) {
	test.Parallel()
	timerProduct(test, "counted-cancel-leaks-registration", native_runtime.Options{Count: true})
}
func TestProduct_TimerMutantCancelFreesCallback(test *testing.T) {
	test.Parallel()
	timerProduct(test, "mutant-cancel-frees-running-callback", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_TimerMutantPromiseCheckpoint(test *testing.T) {
	test.Parallel()
	timerProduct(test, "mutant-promise-checkpoint-omitted", native_runtime.Options{Sanitize: true, Count: true})
}

func TestProduct_TimerMutantCustomHooks(test *testing.T) {
	test.Parallel()
	timerProduct(test, "mutant-custom-hooks-admitted", native_runtime.Options{Sanitize: true, Count: true})
}

func TestProduct_TimerMutantTurnPhase(test *testing.T) {
	test.Parallel()
	timerProduct(test, "mutant-turn-phase-never-yields", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_TimerMutantCallbackUncaught(test *testing.T) {
	test.Parallel()
	timerProduct(test, "mutant-callback-uncaught-omitted", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_TimerMutantKnownInsertDropped(test *testing.T) {
	test.Parallel()
	timerProduct(test, "mutant-known-insert-dropped", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_TimerMutantRefCountKeptAtRetire(test *testing.T) {
	test.Parallel()
	timerProduct(test, "mutant-ref-count-kept-at-retire", native_runtime.Options{Sanitize: true, Count: true})
}
