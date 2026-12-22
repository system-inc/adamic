package native_test

import (
	"bytes"
	"fmt"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/native"
)

func watchHooksProduct(test *testing.T, mutant bool) string {
	variant := "control"
	if mutant {
		variant = "admitted"
	}
	return watchProviderProduct(test, variant)
}
func watchProviderProduct(test *testing.T, variant string) string {
	test.Helper()
	options := native_runtime.Options{Release: true}
	if variant == "sanitized" {
		options = native_runtime.Options{Sanitize: true}
	}
	inputs := watchProviderInputs(variant, options)

	directory := build_cache.Product(test, inputs, func(directory string) error {
		code, readError := os.ReadFile("testdata/watchfile/hooks.c")
		if readError != nil {
			return readError
		}
		output := filepath.Join(directory, "probe")
		if variant == "control" || variant == "sanitized" {
			return native.Build(string(code), output, options)
		}
		var changed timerRuntime
		if variant == "interval-replaced" {
			changed = timerMutant(
				test,
				"node_watch_file_impl.h",
				"} else free(normal);",
				"} else { free(normal); poller->interval = interval < 1 ? 1 : (unsigned)interval; }",
			)
		} else if variant == "batch-early-jobs" {
			changed = timerMutant(
				test,
				"node_watch_file_impl.h",
				"(void)adamic_closure_call(batch[index], arguments, 2);",
				"(void)adamic_closure_call(batch[index], arguments, 2); adamic_async_run();",
			)
		} else {
			changed = timerMutant(test, "timers_impl.h", "if (host_wait_hook != host_default_wait)", "if (false)")
		}
		library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(
			changed.directory,
			string(code),
			options,
		)
		if runtimeLibraryForSourceError != nil {
			return runtimeLibraryForSourceError
		}
		return native.BuildWithRuntime(string(code), output, options, library)
	})
	build_cache.RequireArtifacts(test, directory, build_cache.Artifact{Name: "probe"})
	return filepath.Join(directory, "probe")
}
func TestWatchFileCustomHooksRefused(test *testing.T) {
	test.Parallel()
	got := timerRun(test, nil, watchHooksProduct(test, false))
	const want = "adamic: panic: NotYet: timers with custom host loop hooks\n"
	if got.ExitCode != 70 || string(got.Stderr) != want || len(got.Stdout) != 0 {
		test.Fatalf("watchFile must reach the provider's exact refusal: %+v", got)
	}
}

// With the timer refusal removed, watchFile is admitted under custom hooks, and its unwatchFile's
// pending close, which no custom wait would ever record, aborts loudly instead of hanging the loop.
func TestWatchFileMutantAdmitsCustomHooks(test *testing.T) {
	test.Parallel()
	got := timerRun(test, nil, watchHooksProduct(test, true))
	const want = "adamic: a pending close under custom host loop hooks: nothing would ever poll it\n"
	if got.ExitCode != -1 || string(got.Stdout) != "admitted\n" || string(got.Stderr) != want {
		test.Fatalf("mutant must admit watchFile, then abort at the pending close: %+v", got)
	}
	test.Log("TestWatchFileCustomHooksRefused goes red with the provider hook guard removed")
}
func TestProduct_WatchFileCustomHooks(test *testing.T) {
	test.Parallel()
	watchHooksProduct(test, false)
}
func TestProduct_WatchFileCustomHooksMutant(test *testing.T) {
	test.Parallel()
	watchHooksProduct(test, true)
}

func watchProviderRun(test *testing.T, name string, arguments ...string) leak_check.Run {
	test.Helper()
	command := exec.CommandContext(test.Context(), name, arguments...)
	command.Dir = test.TempDir()
	command.Env = []string{
		"TMPDIR=" + command.Dir,
		"ASAN_OPTIONS=detect_leaks=1:halt_on_error=1",
		"UBSAN_OPTIONS=halt_on_error=1",
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	teardownContext := test_deadline.Context(test)
	runError := child_guard.CaptureTo(teardownContext, command, &stdout, &stderr)
	if command.ProcessState == nil {
		test.Fatal(runError)
	}
	if teardownContext.Err() != nil {
		test.Fatalf("watchFile provider killed at the test's teardown: %v", runError)
	}
	return leak_check.Run{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: command.ProcessState.ExitCode()}
}
func watchBatchNode(test *testing.T) leak_check.Run { return watchProviderNode(test, "batch") }
func watchProviderNode(test *testing.T, mode string) leak_check.Run {
	test.Helper()
	node, lookPathError := exec.LookPath("node")
	if lookPathError != nil {
		test.Fatal(lookPathError)
	}
	script, absolutePathError := filepath.Abs("testdata/watchfile/oracle.a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return watchProviderRun(
		test,
		node,
		"--input-type=commonjs",
		"-e",
		`require('node:vm').runInThisContext(require('node:fs').readFileSync(process.argv[1],'utf8'))`,
		script,
		mode,
	)
}
func TestWatchFileListenerBatchBeforeJobsMatchesNode(test *testing.T) {
	test.Parallel()
	truth := watchBatchNode(test)
	if truth.ExitCode != 0 || string(truth.Stdout) != "first\nsecond\njob\n" || len(truth.Stderr) != 0 {
		test.Fatalf("Node: %+v", truth)
	}
	for _, variant := range []string{"control", "sanitized"} {
		got := watchProviderRun(test, watchProviderProduct(test, variant), "batch")
		if got.ExitCode != truth.ExitCode || !bytes.Equal(got.Stdout, truth.Stdout) || len(got.Stderr) != 0 {
			test.Fatalf("%s: %+v", variant, got)
		}
	}
}
func TestWatchFileMutantDrainsJobsInsideBatch(test *testing.T) {
	test.Parallel()
	got := watchProviderRun(test, watchProviderProduct(test, "batch-early-jobs"), "batch")
	if got.ExitCode != 0 || string(got.Stdout) != "first\njob\nsecond\n" || len(got.Stderr) != 0 {
		test.Fatalf("early-jobs mutant: %+v", got)
	}
	test.Log("TestWatchFileListenerBatchBeforeJobsMatchesNode goes red with an inner microtask checkpoint")
}
func TestProduct_WatchFileProviderSanitized(test *testing.T) {
	test.Parallel()
	watchProviderProduct(test, "sanitized")
}
func TestProduct_WatchFileBatchCheckpointMutant(test *testing.T) {
	test.Parallel()
	watchProviderProduct(test, "batch-early-jobs")
}

func watchProviderInputs(variant string, options native_runtime.Options) build_cache.Inputs {
	flags := append(native_runtime.Flags(options), "ADAMIC_NODE_HOST")
	for _, name := range []string{
		"ADAMIC_PROGRAM_REGION",
		"ADAMIC_NATIVE_SPLIT",
		"ADAMIC_NATIVE_JOBS",
		"CPATH",
		"C_INCLUDE_PATH",
		"SDKROOT",
		"MACOSX_DEPLOYMENT_TARGET",
	} {
		value, set := os.LookupEnv(name)
		flags = append(flags, fmt.Sprintf("env:%s:set=%t:value=%s", name, set, value))
	}
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	return build_cache.Inputs{Name: "native-watch-file-hooks-" + variant,
		Files: append(
			compiler_inputs.Lowering(),
			"go/compiler/native/watchfile_test.go",
			"go/compiler/native/testdata/watchfile/hooks.c",
		),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Flags:   flags,
		Toolchain: []string{
			goruntime.Version(),
			goruntime.GOOS + "/" + goruntime.GOARCH,
			build_cache.CompilerReport("clang"),
			build_cache.Tool("ar", "--version"),
		}}
}

// Not parallel: changing the build environment must change the product key.
func TestWatchFileProductKeyIncludesBuildEnvironment(test *testing.T) {
	root := test.TempDir()
	test.Setenv("CPATH", "/first/include")
	// Keyed on an empty tree, which holds no go.work for the build's modules to be valued in: only the flags differ.
	first := watchProviderInputs("control", native_runtime.Options{Release: true})
	first.Files, first.Modules = nil, nil
	before, keyError := build_cache.Key(root, first)
	if keyError != nil {
		test.Fatal(keyError)
	}
	test.Setenv("CPATH", "/second/include")
	second := watchProviderInputs("control", native_runtime.Options{Release: true})
	second.Files, second.Modules = nil, nil
	after, keyError := build_cache.Key(root, second)
	if keyError != nil {
		test.Fatal(keyError)
	}
	if before == after {
		test.Fatal("changed compiler include environment reused the old product key")
	}
}

func TestWatchFileProductKeyIncludesItsHarness(test *testing.T) {
	test.Parallel()
	inputs := watchProviderInputs("control", native_runtime.Options{Release: true})
	const harness = "go/compiler/native/testdata/watchfile/hooks.c"
	found := false
	for _, path := range inputs.Files {
		if path == harness {
			found = true
		}
	}
	if !found {
		test.Fatal("a harness edit must invalidate its compiled probe")
	}
	// Keyed on a tree that holds the harness alone, with no go.work for the build's modules to be valued in.
	inputs.Files, inputs.Modules = []string{harness}, nil
	root := test.TempDir()
	path := filepath.Join(root, harness)
	if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o700); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	code, readError := os.ReadFile("testdata/watchfile/hooks.c")
	if readError != nil {
		test.Fatal(readError)
	}
	if writeError := os.WriteFile(path, code, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	before, keyError := build_cache.Key(root, inputs)
	if keyError != nil {
		test.Fatal(keyError)
	}
	if writeError := os.WriteFile(
		path,
		append(code, []byte("\n/* changed harness */\n")...),
		0o600,
	); writeError != nil {
		test.Fatal(writeError)
	}
	after, keyError := build_cache.Key(root, inputs)
	if keyError != nil {
		test.Fatal(keyError)
	}
	if before == after {
		test.Fatal("changed harness reused the old product key")
	}
}

func TestWatchFileFirstIntervalWinsMatchesNode(test *testing.T) {
	test.Parallel()
	truth := watchProviderNode(test, "interval")
	if truth.ExitCode != 0 || string(truth.Stdout) != "interval true\n" || len(truth.Stderr) != 0 {
		test.Fatalf("Node interval: %+v", truth)
	}
	got := watchProviderRun(test, watchProviderProduct(test, "sanitized"), "interval")
	if got.ExitCode != truth.ExitCode || !bytes.Equal(got.Stdout, truth.Stdout) || len(got.Stderr) != 0 {
		test.Fatalf("native interval: %+v", got)
	}
}
func TestWatchFileMutantReplacesTheFirstInterval(test *testing.T) {
	test.Parallel()
	got := watchProviderRun(test, watchProviderProduct(test, "interval-replaced"), "interval")
	if got.ExitCode != 0 || string(got.Stdout) != "interval false\n" || len(got.Stderr) != 0 {
		test.Fatalf("interval mutant: %+v", got)
	}
	test.Log("TestWatchFileFirstIntervalWinsMatchesNode goes red if another listener replaces the first interval")
}
func TestWatchFileThrowEndsWithLiveRegistration(test *testing.T) {
	test.Parallel()
	truth := watchProviderNode(test, "throw")
	if truth.ExitCode != 1 || !strings.Contains(string(truth.Stderr), "Error: watch listener failed") {
		test.Fatalf("raw Node throw: %+v", truth)
	}
	for _, variant := range []string{"control", "sanitized"} {
		got := watchProviderRun(test, watchProviderProduct(test, variant), "throw")
		if got.ExitCode != 70 ||
			string(got.Stderr) != "adamic: panic: Error: watch listener failed\n" ||
			len(got.Stdout) != 0 {
			test.Fatalf("%s: %+v", variant, got)
		}
	}
}
func TestProduct_WatchFileSharedIntervalMutant(test *testing.T) {
	test.Parallel()
	watchProviderProduct(test, "interval-replaced")
}
