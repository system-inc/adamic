package oracle

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

var watchFileFixtures = []string{
	"missing",
	"appearance",
	"mtime",
	"cancel_one",
	"cancel_all",
	"duplicate",
	"batch",
	"unref",
	"listener_throw",
	"tsc_close",
	"interval_undefined",
	"interval_undefined_uncaught",
}

func init() {
	for _, name := range watchFileFixtures {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{"go/tests/oracle/testdata/host_watch_file/" + name + ".a", true, false})
	}
}

// watchFileDeadline is the catch window for the mutations marked deadline: each never ends, so running past it is how
// it is caught, and the box's load only lengthens a run that never ends. Every other run has no limit of its own.
const watchFileDeadline = 5 * time.Second

// watchFileRun runs name until it exits or runContext ends, which kills its process group, and says whether
// runContext ended it. Both the oracle and both backends get a fresh cwd and a deliberately explicit
// environment, never the box's environment. The same fixtures also run in the
// ordinary native, JS, gob and counted families. `WASI` refuses their host entry.
func watchFileRun(test *testing.T, runContext context.Context, name string, arguments ...string) (run, bool) {
	test.Helper()
	path, pathError := toolchain.Path(name)
	if pathError != nil {
		test.Fatal(pathError)
	}
	command := exec.CommandContext(runContext, path, arguments...)
	command.Dir = test.TempDir()
	command.Env = []string{
		"TMPDIR=" + command.Dir,
		"ASAN_OPTIONS=detect_leaks=1:halt_on_error=1",
		"UBSAN_OPTIONS=halt_on_error=1",
	}
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
	stdout, stderr, captureError := child_guard.Capture(runContext, command)
	expired := runContext.Err() != nil
	var exited *exec.ExitError
	if captureError != nil && !expired && !errors.As(captureError, &exited) {
		test.Fatal(captureError)
	}
	if command.ProcessState == nil {
		test.Fatal("watch fixture did not start")
	}
	return run{stdout: stdout, stderr: stderr, exitCode: command.ProcessState.ExitCode()}, expired
}

// watchFilePrograms are the programs a product here compiles, by their folder. Every one of the products names it,
// so the build floor reads what it's built from.
func watchFilePrograms() []string {
	return []string{"go/tests/oracle/testdata/host_watch_file"}
}

func watchFilePath(test *testing.T, name string) string {
	test.Helper()
	program := listedProgram(test, watchFilePrograms(), "go/tests/oracle/testdata/host_watch_file/"+name+".a")
	path, absolutePathError := filepath.Abs(filepath.Join(repository, program))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return path
}
func watchFileNode(test *testing.T, path string) run {
	test.Helper()
	loader, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/node/node.mjs"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	result, killed := watchFileRun(
		test,
		test_deadline.Context(test),
		"node",
		"--disable-warning=ExperimentalWarning",
		loader,
		path,
	)
	if killed {
		test.Fatal("Node watch fixture was killed at the test's teardown")
	}
	return result
}

type watchFileMutation struct {
	name, fixture, file, before, after, catcher string
	deadline                                    bool
}

var watchFileMutations = []watchFileMutation{
	{
		"size-only",
		"mtime",
		"node_watch_file_impl.h",
		"if (old->size != current->size) return true;",
		"return old->size != current->size;",
		"TestWatchFileSameSizeMtimeMatchesNode",
		true,
	},
	{
		"initial-missing-suppressed",
		"missing",
		"node_watch_file_impl.h",
		"status != 0 ? poller->status != status :",
		"status != 0 ? poller->status != 0 && poller->status != status :",
		"TestWatchFileInitialMissingMatchesNode",
		true,
	},
	{
		"unref-ignored",
		"unref",
		"node_watch_file_impl.h",
		"if (!initial && !poller->persistent)",
		"if (false)",
		"TestWatchFileUnrefInitialStatMatchesNode",
		true,
	},
	{
		"listener-identity-ignored",
		"cancel_one",
		"node_watch_file_impl.h",
		"if ((*at)->callback == callback) match = at;",
		"if ((*at)->callback != callback) match = at;",
		"TestWatchFileCancelOneMatchesNode",
		false,
	},
	{
		"throw-ignored",
		"listener_throw",
		"timers_impl.h",
		"if (adamic_thrown != NULL) adamic_uncaught();",
		"/* mutant: ignore the thrown listener */",
		"TestWatchFileThrowingListenerMatchesNode",
		false,
	},
}

func watchFileProduct(test *testing.T, fixture, variant string) string {
	test.Helper()
	flags := append(
		native_runtime.Flags(native_runtime.Options{Sanitize: true}),
		"explicit-child-environment",
		"watch-file-v1",
	)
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
	inputs := build_cache.Inputs{Name: "oracle-watch-file-" + fixture + "-" + variant, Files: slices.Concat(
		compiler_inputs.Lowering(),
		loweringCode,
		watchFilePrograms(),
		[]string{"go/tests/oracle/library_node_watch_file_test.go"},
	),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Flags:   flags,
		Toolchain: []string{
			runtime.Version(),
			runtime.GOOS + "/" + runtime.GOARCH,
			build_cache.CompilerReport("clang"),
			build_cache.Tool("ar", "--version"),
		}}
	features := []string{"ADAMIC_NODE_HOST"}
	if fixture == "tsc_close" {
		features = []string{"ADAMIC_CANONICAL_CLOSURES", "ADAMIC_NODE_HOST"}
	}
	inputs = holding(test, inputs, linkedArchive(test, native_runtime.Options{Sanitize: true}, features))
	return build_cache.Product(test, inputs, func(directory string) error {
		program, loweredError := lowered(test, watchFilePath(test, fixture))
		if loweredError != nil {
			return loweredError
		}
		source := native.C(program)
		if featuresError := turnsOnNamed(source, features); featuresError != nil {
			return featuresError
		}
		if writeError := os.WriteFile(
			filepath.Join(directory, "program.mjs"),
			[]byte(javascript.JavaScript(program)),
			0o600,
		); writeError != nil {
			return writeError
		}
		options := native_runtime.Options{Sanitize: true}
		if variant == "control" {
			return native.Build(source, filepath.Join(directory, "native"), options)
		}
		var mutation *watchFileMutation
		for index := range watchFileMutations {
			if watchFileMutations[index].name == variant {
				mutation = &watchFileMutations[index]
			}
		}
		if mutation == nil {
			return fmt.Errorf("unknown watchFile variant %s", variant)
		}
		runtimeDirectory := filepath.Join(directory, "runtime-mutant")
		if createDirectoryError := os.Mkdir(runtimeDirectory, 0o700); createDirectoryError != nil {
			return createDirectoryError
		}
		// Reads: go/compiler/native_runtime/c/*
		entries, readDirectoryError := os.ReadDir("../../compiler/native_runtime/c")
		if readDirectoryError != nil {
			return readDirectoryError
		}
		matched := false
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			data, readError := os.ReadFile(filepath.Join("../../compiler/native_runtime/c", entry.Name()))
			if readError != nil {
				return readError
			}
			if entry.Name() == mutation.file {
				if strings.Count(string(data), mutation.before) != 1 {
					return fmt.Errorf("mutant %s must match once", variant)
				}
				data = []byte(strings.Replace(string(data), mutation.before, mutation.after, 1))
				matched = true
			}
			if writeError := os.WriteFile(
				filepath.Join(runtimeDirectory, entry.Name()),
				data,
				0o600,
			); writeError != nil {
				return writeError
			}
		}
		if !matched {
			return fmt.Errorf("mutant file not found")
		}
		library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(
			runtimeDirectory,
			source,
			options,
		)
		if runtimeLibraryForSourceError != nil {
			return runtimeLibraryForSourceError
		}
		return native.BuildWithRuntime(source, filepath.Join(directory, "native"), options, library)
	})
}
func watchFileAgreement(test *testing.T, name string) {
	test.Helper()
	product := watchFileProduct(test, name, "control")
	truth := watchFileNode(test, watchFilePath(test, name))
	wantExit := 0
	if name == "listener_throw" {
		wantExit = 70
	}
	if truth.exitCode != wantExit {
		test.Fatalf("Node watch fixture: %+v", truth)
	}
	for _, backend := range []string{"native", "javascript"} {
		var got run
		var killed bool
		if backend == "native" {
			got, killed = watchFileRun(test, test_deadline.Context(test), filepath.Join(product, "native"))
		} else {
			got = watchFileNode(test, filepath.Join(product, "program.mjs"))
		}
		if killed {
			test.Fatal("watchFile was killed at the test's teardown")
		}
		if difference := disagreement(truth, got); difference != "" {
			test.Fatalf(
				"%s: %s; stdout=%q stderr=%q exit=%d, Node stdout=%q stderr=%q exit=%d",
				backend,
				difference,
				got.stdout,
				got.stderr,
				got.exitCode,
				truth.stdout,
				truth.stderr,
				truth.exitCode,
			)
		}
	}
}
func TestWatchFileInitialMissingMatchesNode(test *testing.T) {
	test.Parallel()
	watchFileAgreement(test, "missing")
}
func TestWatchFileAppearanceAndDeletionMatchNode(test *testing.T) {
	test.Parallel()
	watchFileAgreement(test, "appearance")
}
func TestWatchFileSameSizeMtimeMatchesNode(test *testing.T) {
	test.Parallel()
	watchFileAgreement(test, "mtime")
}
func TestWatchFileCancelOneMatchesNode(test *testing.T) {
	test.Parallel()
	watchFileAgreement(test, "cancel_one")
}
func TestWatchFileCancelAllMatchesNode(test *testing.T) {
	test.Parallel()
	watchFileAgreement(test, "cancel_all")
}
func TestWatchFileDuplicateListenerMatchesNode(test *testing.T) {
	test.Parallel()
	watchFileAgreement(test, "duplicate")
}
func TestWatchFileListenerBatchMatchesNode(test *testing.T) {
	test.Parallel()
	watchFileAgreement(test, "batch")
}
func TestWatchFileUnrefInitialStatMatchesNode(test *testing.T) {
	test.Parallel()
	watchFileAgreement(test, "unref")
}
func TestWatchFileThrowingListenerMatchesNode(test *testing.T) {
	test.Parallel()
	watchFileAgreement(test, "listener_throw")
}

func watchFileMutant(test *testing.T, name string) {
	test.Helper()
	var mutation *watchFileMutation
	for index := range watchFileMutations {
		if watchFileMutations[index].name == name {
			mutation = &watchFileMutations[index]
		}
	}
	if mutation == nil {
		test.Fatal(name)
	}
	binary := filepath.Join(watchFileProduct(test, mutation.fixture, name), "native")
	runContext := test_deadline.Context(test)
	if mutation.deadline {
		var cancel context.CancelFunc
		runContext, cancel = context.WithTimeout(runContext, watchFileDeadline)
		defer cancel()
	}
	got, ended := watchFileRun(test, runContext, binary)
	truth := watchFileNode(test, watchFilePath(test, mutation.fixture))
	if mutation.deadline {
		if !ended {
			test.Fatalf("%s must miss its own deadline: %+v", name, got)
		}
	} else {
		if ended {
			test.Fatal("mutant must complete, not be killed at the test's teardown")
		}
		if bytes.Contains(got.stderr, []byte("Sanitizer")) || bytes.Contains(got.stderr, []byte("runtime error:")) {
			test.Fatalf("mutant must be sanitizer clean: %+v", got)
		}
		if difference := disagreement(truth, got); difference == "" {
			test.Fatalf("%s survived", name)
		}
	}
	test.Logf("%s goes red with %s", mutation.catcher, name)
}
func TestWatchFileMutantIgnoresSameSizeMtime(test *testing.T) {
	test.Parallel()
	watchFileMutant(test, "size-only")
}
func TestWatchFileMutantSuppressesInitialMissing(test *testing.T) {
	test.Parallel()
	watchFileMutant(test, "initial-missing-suppressed")
}
func TestWatchFileMutantKeepsUnrefAlive(test *testing.T) {
	test.Parallel()
	watchFileMutant(test, "unref-ignored")
}
func TestWatchFileMutantIgnoresListenerIdentity(test *testing.T) {
	test.Parallel()
	watchFileMutant(test, "listener-identity-ignored")
}
func TestWatchFileMutantIgnoresThrownListener(test *testing.T) {
	test.Parallel()
	watchFileMutant(test, "throw-ignored")
}

func TestProduct_WatchFileInitialMissing(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "missing", "control")
}
func TestProduct_WatchFileAppearance(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "appearance", "control")
}
func TestProduct_WatchFileSameSizeMtime(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "mtime", "control")
}
func TestProduct_WatchFileCancelOne(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "cancel_one", "control")
}
func TestProduct_WatchFileCancelAll(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "cancel_all", "control")
}
func TestProduct_WatchFileDuplicateListener(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "duplicate", "control")
}
func TestProduct_WatchFileListenerBatch(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "batch", "control")
}
func TestProduct_WatchFileUnref(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "unref", "control")
}
func TestProduct_WatchFileThrowingListener(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "listener_throw", "control")
}
func TestProduct_WatchFileMutantSizeOnly(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "mtime", "size-only")
}
func TestProduct_WatchFileMutantInitialMissing(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "missing", "initial-missing-suppressed")
}
func TestProduct_WatchFileMutantUnref(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "unref", "unref-ignored")
}
func TestProduct_WatchFileMutantListenerIdentity(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "cancel_one", "listener-identity-ignored")
}
func TestProduct_WatchFileMutantThrowingListener(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "listener_throw", "throw-ignored")
}

func TestWatchFileTscCloseShapeMatchesNode(test *testing.T) {
	test.Parallel()
	watchFileAgreement(test, "tsc_close")
}
func TestProduct_WatchFileTscCloseShape(test *testing.T) {
	test.Parallel()
	watchFileProduct(test, "tsc_close", "control")
}

func TestWatchFileProductOrderIsCurrent(test *testing.T) {
	test.Parallel()
	// python3 runs the generator, which holds the order to what it would write from the product tests' names.
	// python3 looks for each module it imports in the script's own folder first, so it lists that folder, and a file
	// there can stand in for a module of the standard library.
	// Reads paths: go/command/steward/policy/*
	// Reads: go/command/steward/policy/*.py
	// Reads: go/command/steward/policy/product-order.json
	script, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/command/steward/policy/watchfile-product-order.py"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	stdout, stderr, captureError := child_guard.Capture(
		test_deadline.Context(test),
		exec.CommandContext(test.Context(), "python3", script, "--check"),
	)
	if captureError != nil {
		test.Fatalf("watchFile product generator: %v\n%s%s", captureError, stdout, stderr)
	}
}

// Explicit undefined throws ERR_INVALID_ARG_TYPE as Node does, before any listener or poller is
// retained. The caught rows pass a present number and hold argument order and the release of an
// owned path into the catch. Skipping the native raise reds interval_undefined; the uncaught row
// holds the runner's exact stderr and exit.
func TestWatchFileUndefinedIntervalMatchesNode(test *testing.T) {
	test.Parallel()
	const message = "The \"interval\" argument must be of type number. Received undefined"
	const coded = "TypeError [ERR_INVALID_ARG_TYPE]: " + message
	const caught = "TypeError\nERR_INVALID_ARG_TYPE\n" + message + "\n" + coded + "\n"
	for _, name := range []string{"interval_undefined", "interval_undefined_uncaught"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path := watchFilePath(test, name)
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			truth := watchFileNode(test, path)
			want := run{stdout: []byte(caught + "accepted\npath\npersistent\n" + caught)}
			if name == "interval_undefined_uncaught" {
				want = run{stdout: []byte("before\n"), stderr: []byte("adamic: panic: " + coded + "\n"), exitCode: 70}
			}
			if difference := disagreement(want, truth); difference != "" {
				test.Fatalf(
					"Node: %s; stdout=%q stderr=%q exit=%d",
					difference,
					truth.stdout,
					truth.stderr,
					truth.exitCode,
				)
			}
			sanitized, leaked, comparable := nativelyCheckingLeaks(test, program, truth.exitCode == 0)
			if leaked != "" {
				test.Error(leaked)
			}
			if !comparable {
				return
			}
			for backend, got := range map[string]run{
				"native":     sanitized,
				"release":    released(test, program),
				"javascript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(truth, got); difference != "" {
					test.Errorf(
						"%s: %s; stdout=%q stderr=%q exit=%d",
						backend,
						difference,
						got.stdout,
						got.stderr,
						got.exitCode,
					)
				}
			}
		})
	}
}
