package native_test

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// The readiness source has no Adamic-program caller yet, so a C harness pins it, as the timer provider was pinned:
// a non-blocking pipe is each source, written before the loop or left empty. There is no Node oracle for a raw
// descriptor, so each finishing mode's whole stdout is written here.
func sourceHarness(test *testing.T) string {
	test.Helper()
	source, readError := os.ReadFile("testdata/sources/harness.c")
	if readError != nil {
		test.Fatal(readError)
	}
	return string(source)
}

// sourceOutputs is each mode that finishes, with its whole stdout.
var sourceOutputs = map[string]string{
	"self-close":  "prefix\nsource\n",
	"unref":       "prefix\n",
	"unref-live":  "prefix\nsource\ntimer\n",
	"fairness":    "prefix\ninterval 1\ninterval 2\ninterval 3\nsource repeated\n",
	"close-other": "prefix\nfirst\n",
	"checkpoint":  "prefix\nfirst\njob\nsecond\n",
	"error":       "prefix\nerror\n",
	// A closed source's pending close keeps the loop one non-blocking turn (#7s8hgd5).
	"pending-close":             "prefix\nsibling\n",
	"pending-close-once":        "prefix\nsibling 1\n",
	"pending-close-unref-timer": "prefix\n",
	"ref-flip":                  "prefix\n",
	"ref-stale":                 "prefix\nclosed\n",
}

// sourceDeadline is TestSourceMutants' limit for the mutants it catches by "deadline". The 3 s is the catch window:
// a loop that spins or waits on nothing it counts never ends, and load only lengthens it. A pin runs with no limit, so
// a correct run is waited on until it exits, and a pin whose loop never ends is red at the test's teardown.
const sourceDeadline = 3 * time.Second

var sourceSanitizers = []string{"ASAN_OPTIONS=detect_leaks=0:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"}

// sourceFinishes runs mode on binary, a release build, and says how it failed to finish with its whole stdout, or
// "" when it did. A pin and the mutant it catches read the same answer; only the limit differs. A limit of 0 is none:
// the run is waited on until it exits.
func sourceFinishes(test *testing.T, binary, mode string, limit time.Duration) string {
	test.Helper()
	var run leak_check.Run
	if limit == 0 {
		run = timerRun(test, nil, binary, mode)
	} else {
		var expired bool
		run, expired = timerRunWithin(test, limit, nil, binary, mode)
		if expired {
			return fmt.Sprintf("deadline: unfinished after %s with stdout %q", limit, run.Stdout)
		}
	}
	if run.ExitCode != 0 || len(run.Stderr) != 0 {
		return fmt.Sprintf("exit: %+v", run)
	}
	if string(run.Stdout) != sourceOutputs[mode] {
		return fmt.Sprintf("stdout: %q, want %q", run.Stdout, sourceOutputs[mode])
	}
	return ""
}

func sourcePin(test *testing.T, mode string) {
	test.Helper()
	if failure := sourceFinishes(
		test,
		sourceProduct(test, "release", native_runtime.Options{Release: true}),
		mode,
		0,
	); failure != "" {
		test.Fatal(failure)
	}
}

// A lone source that closes itself from its dispatch ends the loop. The wait's old predicate saw no request and no
// timer, returned without polling, and the loop spun on a source it never read.
func TestSourceSelfCloseExits(test *testing.T) {
	test.Parallel()
	sourcePin(test, "self-close")
}

// A lone unreferenced source keeps nothing alive: the loop ends before any wait.
func TestSourceUnrefExits(test *testing.T) {
	test.Parallel()
	sourcePin(test, "unref")
}

// A source its dispatch never drains is dispatched once a turn, from the wait's record, so the interval beside it
// still fires.
func TestSourceNeverDrainedYieldsToInterval(test *testing.T) {
	test.Parallel()
	sourcePin(test, "fairness")
}

// Each dispatch is a macrotask: the first source's job runs before the second source's dispatch.
func TestSourceDispatchIsAMacrotask(test *testing.T) {
	test.Parallel()
	sourcePin(test, "checkpoint")
}

// Every finishing mode under the sanitizers, its counts balanced and its leaks checked, then again in release.
func TestReadinessSourceModesFinish(test *testing.T) {
	test.Parallel()
	code := sourceHarness(test)
	binary := sourceProduct(test, "sanitized", native_runtime.Options{Sanitize: true, Count: true})
	released := sourceProduct(test, "release", native_runtime.Options{Release: true})
	for _, mode := range slices.Sorted(maps.Keys(sourceOutputs)) {
		test.Run(mode, func(test *testing.T) {
			test.Parallel()
			run := timerRun(test, sourceSanitizers, binary, mode)
			if run.ExitCode != 0 || string(run.Stdout) != sourceOutputs[mode] {
				test.Fatalf("native: %+v", run)
			}
			if report := leak_check.Unbalanced(run); report != "" {
				test.Fatal(report)
			}
			if failure := sourceFinishes(test, released, mode, 0); failure != "" {
				test.Fatalf("release: %s", failure)
			}
			report, checkError := leak_check.Check(
				leak_check.Program{C: code, Sanitized: binary, Counted: filepath.Join(test.TempDir(), "counted"),
					Arguments: func() []string { return []string{mode} },
					Execute: func(environment []string, name string, arguments ...string) leak_check.Run {
						return timerRun(test, environment, name, arguments...)
					},
					BuildCounted: func(_ string, output string) error {
						return copyTimerProduct(
							sourceProduct(test, "counted", native_runtime.Options{Count: true}),
							output,
						)
					}},
			)
			if checkError != nil || report != "" {
				test.Fatalf("leak_check: %v %s", checkError, report)
			}
		})
	}
}

// A closed source leaves a pending close, as a handle closed through uv_close does (Runtime's ruling on #j71fn59): the
// loop takes one more turn, so an unreferenced sibling's ready byte is still dispatched.
func TestSourcePendingCloseDispatchesUnrefSibling(test *testing.T) {
	test.Parallel()
	sourcePin(test, "pending-close")
}

// The pending close keeps exactly one turn. The sibling makes itself readable again from its dispatch, twice, so a
// second turn, or a loop kept until no source is ready, prints it again.
func TestSourcePendingCloseKeepsOneTurn(test *testing.T) {
	test.Parallel()
	sourcePin(test, "pending-close-once")
}

// The pending close's turn never blocks, whatever else is armed: an unreferenced 10 s timer beside it can't hold the
// wait.
func TestSourcePendingCloseWaitNeverBlocks(test *testing.T) {
	test.Parallel()
	sourcePin(test, "pending-close-unref-timer")
}

// adamic_source_ref is unref's mirror, as uv_ref is uv_unref's, and a flip either way is no close: a source unref'd,
// ref'd and unref'd again keeps no pending close, so the loop ends before any wait, as Node's does, and the
// unreferenced sibling's byte is never read.
func TestSourceRefFlipKeepsNoPendingClose(test *testing.T) {
	test.Parallel()
	sourcePin(test, "ref-flip")
}

// A ref after close is stale: it answers false and leaves liveness as the close left it, one turn.
func TestSourceRefAfterCloseIsStale(test *testing.T) {
	test.Parallel()
	sourcePin(test, "ref-stale")
}

const sourceThrowMessage = "adamic: panic: Error: source dispatch failed\n"

// A dispatch that leaves adamic_thrown reaches adamic_uncaught, as a timer callback's does.
func TestSourceThrowIsUncaught(test *testing.T) {
	test.Parallel()
	released := timerRun(test, nil, sourceProduct(test, "release", native_runtime.Options{Release: true}), "throw")
	if released.ExitCode != 70 ||
		string(released.Stdout) != "prefix\n" ||
		string(released.Stderr) != sourceThrowMessage {
		test.Fatalf("uncaught dispatch: %+v", released)
	}
	checked := timerRun(
		test,
		sourceSanitizers,
		sourceProduct(test, "sanitized", native_runtime.Options{Sanitize: true, Count: true}),
		"throw",
	)
	if checked.ExitCode != 70 ||
		!strings.HasPrefix(string(checked.Stderr), sourceThrowMessage) ||
		strings.Contains(string(checked.Stderr), "Sanitizer") ||
		strings.Contains(string(checked.Stderr), "runtime error:") {
		test.Fatalf("sanitized uncaught dispatch: %+v", checked)
	}
}

const sourceCustomHooksMessage = "adamic: panic: NotYet: readiness sources with custom host loop hooks\n"

func TestSourceCustomHooksRefused(test *testing.T) {
	test.Parallel()
	run := timerRun(test, nil, sourceProduct(test, "release", native_runtime.Options{Release: true}), "custom-hooks")
	if run.ExitCode != 70 || string(run.Stderr) != sourceCustomHooksMessage {
		test.Fatalf("custom hooks must refuse with the exact provider NotYet: %+v", run)
	}
}

// A blocking descriptor would stall the loop in its own dispatch, so registration stops loudly.
func TestSourceBlockingDescriptorRefused(test *testing.T) {
	test.Parallel()
	run := timerRun(test, nil, sourceProduct(test, "release", native_runtime.Options{Release: true}), "blocking")
	if run.ExitCode == 0 ||
		string(run.Stdout) != "prefix\n" ||
		!strings.HasPrefix(string(run.Stderr), "adamic: readiness source descriptor must be non-blocking\n") {
		test.Fatalf("a blocking descriptor must stop registration: %+v", run)
	}
}

// sourceMutation is a real production edit, the pin that must catch it, and how sourceFinishes reports the catch.
type sourceMutation struct{ name, pin, mode, file, before, after, caught string }

var sourceMutations = []sourceMutation{
	{"predicate-ignores-sources", "TestSourceSelfCloseExits", "self-close", "async_host_impl.h",
		"timeout < 0 && source_total == 0);", "timeout < 0);", "deadline"},
	{"liveness-counts-unref", "TestSourceUnrefExits", "unref", "sources_impl.h",
		"if (entry->referenced) return true;", "if (entry->active) return true;", "deadline"},
	{
		"readiness-read-live",
		"TestSourceNeverDrainedYieldsToInterval",
		"fairness",
		"sources_impl.h",
		"    chosen->ready = 0; /* At most once a turn: only the next wait records it again. */",
		"    struct pollfd live = {.fd = chosen->descriptor, .events = POLLIN};\n    chosen->ready = poll(&live, 1, 0) == 1 ? ready : 0; /* mutant: readiness read live, never a snapshot */",
		"deadline",
	},
	{"dispatch-checkpoint-omitted", "TestSourceDispatchIsAMacrotask", "checkpoint", "async.c",
		"while (source_dispatch()) drain_jobs();", "while (source_dispatch()) {}", "stdout"},
	{"close-done-at-once", "TestSourcePendingCloseDispatchesUnrefSibling", "pending-close", "sources_impl.h",
		"    if (!entry->firing) free(entry);\n    source_pending_closes++;\n",
		"    if (!entry->firing) free(entry);\n    /* mutant: the close is done at once */\n", "stdout"},
	{
		"pending-wait-default-timeout",
		"TestSourcePendingCloseWaitNeverBlocks",
		"pending-close-unref-timer",
		"async_host_impl.h",
		"return source_closes_waiting() ? 0 : timer_wait_ms();",
		"(void)source_closes_waiting(); return timer_wait_ms(); /* mutant: the default timeout */",
		"deadline",
	},
	{
		"pending-until-quiet",
		"TestSourcePendingCloseKeepsOneTurn",
		"pending-close-once",
		"sources_impl.h",
		"    source_polled_closes = source_pending_closes;\n    source_pending_closes = 0;\n",
		"    bool quiet = true; /* mutant: pending until a wait finds no source ready */\n    for (source_entry *entry = sources; entry != NULL; entry = entry->next) if (entry->ready != 0) quiet = false;\n    if (quiet) { source_polled_closes = source_pending_closes; source_pending_closes = 0; }\n",
		"stdout",
	},
	{
		"ref-pends-close",
		"TestSourceRefFlipKeepsNoPendingClose",
		"ref-flip",
		"sources_impl.h",
		"    entry->referenced = true;\n",
		"    entry->referenced = true;\n    source_pending_closes++; /* mutant: a refness flip pends a close */\n",
		"stdout",
	},
	{
		"ref-stale-admitted",
		"TestSourceRefAfterCloseIsStale",
		"ref-stale",
		"sources_impl.h",
		"    if (entry == NULL) return false;\n    entry->referenced = true;\n",
		"    if (entry == NULL) return true; /* mutant: a stale ref answers true */\n    entry->referenced = true;\n",
		"exit",
	},
}

func TestSourceMutants(test *testing.T) {
	test.Parallel()
	for _, mutant := range sourceMutations {
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			// Only a mutant caught by "deadline" never ends, so only it runs under the catch window.
			var limit time.Duration
			if mutant.caught == "deadline" {
				limit = sourceDeadline
			}
			failure := sourceFinishes(
				test,
				sourceProduct(test, "mutant-"+mutant.name, native_runtime.Options{Release: true}),
				mutant.mode,
				limit,
			)
			if failure == "" {
				test.Fatalf("%s did not catch the mutant", mutant.pin)
			}
			if !strings.HasPrefix(failure, mutant.caught+":") {
				test.Fatalf("%s must catch it by %s: %s", mutant.pin, mutant.caught, failure)
			}
			test.Logf("caught by %s's %s check: %s", mutant.pin, mutant.caught, failure)
		})
	}
}

// Products contain compiled probes only. Every run, comparison and mutant assertion still executes in the ordinary
// test on the runner. A mutant runtime is the timers' (timerMutant), linked through clangIn.
func sourceProduct(test *testing.T, variant string, options native_runtime.Options) string {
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
	inputs := build_cache.Inputs{Name: "native-sources-" + variant, Files: compiler_inputs.Lowering(),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()), Flags: flags,
		Toolchain: []string{
			goruntime.Version(),
			goruntime.GOOS + "/" + goruntime.GOARCH,
			build_cache.CompilerReport("clang"),
			build_cache.Tool("ar", "--version"),
		}}
	directory := build_cache.Product(test, inputs, func(directory string) error {
		code := sourceHarness(test)
		output := filepath.Join(directory, "probe")
		for _, mutation := range sourceMutations {
			if variant == "mutant-"+mutation.name {
				runtime := timerMutant(test, mutation.file, mutation.before, mutation.after)
				return runtime.build(code, output, options)
			}
		}
		if variant != "sanitized" && variant != "release" && variant != "counted" {
			return fmt.Errorf("unknown source product %s", variant)
		}
		return native.Build(code, output, options)
	})
	build_cache.RequireArtifacts(test, directory, build_cache.Artifact{Name: "probe"})
	return filepath.Join(directory, "probe")
}

// The tree builds each product above ahead by its row in go/command/steward/policy/product-order.json, which
// sources-product-order.py writes from this file's TestProduct_ names. A product added here without rerunning it
// reds this test.
func TestSourceProductOrderIsCurrent(test *testing.T) {
	test.Parallel()
	// python3 runs the generator, which holds the order to what it would write from the product tests' names.
	// python3 looks for each module it imports in the script's own folder first, so it lists that folder, and a file
	// there can stand in for a module of the standard library.
	// Reads paths: go/command/steward/policy/*
	// Reads: go/command/steward/policy/*.py
	// Reads: go/command/steward/policy/product-order.json
	script, absolutePathError := filepath.Abs("../../command/steward/policy/sources-product-order.py")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	stdout, stderr, captureError := child_guard.Capture(
		test_deadline.Context(test),
		exec.CommandContext(test.Context(), "python3", script, "--check"),
	)
	if captureError != nil {
		test.Fatalf("readiness-source product generator: %v\n%s%s", captureError, stdout, stderr)
	}
}
func TestProduct_SourcesSanitized(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "sanitized", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_SourcesRelease(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "release", native_runtime.Options{Release: true})
}
func TestProduct_SourcesCounted(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "counted", native_runtime.Options{Count: true})
}
func TestProduct_SourceMutantPredicate(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "mutant-predicate-ignores-sources", native_runtime.Options{Release: true})
}
func TestProduct_SourceMutantLiveness(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "mutant-liveness-counts-unref", native_runtime.Options{Release: true})
}
func TestProduct_SourceMutantReadinessLive(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "mutant-readiness-read-live", native_runtime.Options{Release: true})
}
func TestProduct_SourceMutantCheckpoint(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "mutant-dispatch-checkpoint-omitted", native_runtime.Options{Release: true})
}
func TestProduct_SourceMutantCloseDoneAtOnce(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "mutant-close-done-at-once", native_runtime.Options{Release: true})
}
func TestProduct_SourceMutantPendingWaitTimeout(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "mutant-pending-wait-default-timeout", native_runtime.Options{Release: true})
}
func TestProduct_SourceMutantPendingUntilQuiet(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "mutant-pending-until-quiet", native_runtime.Options{Release: true})
}
func TestProduct_SourceMutantRefPendsClose(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "mutant-ref-pends-close", native_runtime.Options{Release: true})
}
func TestProduct_SourceMutantRefStaleAdmitted(test *testing.T) {
	test.Parallel()
	sourceProduct(test, "mutant-ref-stale-admitted", native_runtime.Options{Release: true})
}
