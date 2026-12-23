package native_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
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

// fs.watch's programs are held to Node in go/tests/oracle (library_node_watch_test.go). This harness
// pins what no program reaches: a rename, against Node running the same operations, and the error
// path, which Node takes only when libuv fails reading its descriptor and so has no Node answer: a
// pipe whose writer is gone stands in for the inotify descriptor, and the next wait sees `POLLHUP`.
func fileSystemWatchHarness(test *testing.T) string {
	test.Helper()
	source, readError := os.ReadFile("testdata/fswatch/harness.c")
	if readError != nil {
		test.Fatal(readError)
	}
	return string(source)
}

const (
	fileSystemWatchErrorLine   = "Error: watch: the inotify descriptor hung up or became invalid\n"
	fileSystemWatchUncaught    = "adamic: panic: Error: watch: the inotify descriptor hung up or became invalid\n"
	fileSystemWatchCustomHooks = "adamic: panic: NotYet: readiness sources with custom host loop hooks\n"
	// fileSystemWatchMutantWindow is the limit of the three mutants that never end. The 3 s is the catch window: such
	// a mutant never ends, and load only lengthens it. Every other run is waited on until it exits.
	fileSystemWatchMutantWindow = 3 * time.Second
	// shared.c returns this after verifying `EMFILE` at watch and releasing its values.
	fileSystemWatchCapFailureStatus     = 17
	fileSystemWatchRefnessFailureStatus = 18
)

var fileSystemWatchSanitizers = []string{"ASAN_OPTIONS=detect_leaks=1:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"}

// fileSystemWatchVariants are the builds a finishing mode runs in: release, then under the sanitizers with
// its value counts balanced.
var fileSystemWatchVariants = []struct {
	name    string
	options native_runtime.Options
	env     []string
}{
	{"release", native_runtime.Options{Release: true}, nil},
	{"sanitized", native_runtime.Options{Sanitize: true, Count: true}, fileSystemWatchSanitizers},
}

// fileSystemWatchRun runs mode in a fresh `TMPDIR` until it exits. One that never exits is red at the test's teardown.
func fileSystemWatchRun(test *testing.T, environment []string, binary, mode string) leak_check.Run {
	test.Helper()
	return timerRun(test, append([]string{"TMPDIR=" + test.TempDir()}, environment...), binary, mode)
}

// fileSystemWatchMutantRun is fileSystemWatchRun for a mutant that never ends, killed at fileSystemWatchMutantWindow,
// and whether it was.
func fileSystemWatchMutantRun(test *testing.T, environment []string, binary, mode string) (leak_check.Run, bool) {
	test.Helper()
	return timerRunWithin(
		test,
		fileSystemWatchMutantWindow,
		append([]string{"TMPDIR=" + test.TempDir()}, environment...),
		binary,
		mode,
	)
}

// The rename row of Node's measured table: a file renamed in a watched directory is a rename of
// its old name, then of its new one.
func TestFileSystemWatchRenameMatchesNode(test *testing.T) {
	test.Parallel()
	node, lookPathError := exec.LookPath("node")
	if lookPathError != nil {
		test.Fatal(lookPathError)
	}
	script, absolutePathError := filepath.Abs("testdata/fswatch/oracle.a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := timerRun(
		test,
		[]string{"TMPDIR=" + test.TempDir()},
		node,
		"--input-type=commonjs",
		"-e",
		`require('node:vm').runInThisContext(require('node:fs').readFileSync(process.argv[1],'utf8'))`,
		script,
	)
	if truth.ExitCode != 0 || string(truth.Stdout) != "rename b.txt\nrename c.txt\nrename end\ndone\n" {
		test.Fatalf("Node: %+v", truth)
	}
	for _, variant := range fileSystemWatchVariants {
		got := fileSystemWatchRun(
			test,
			variant.env,
			fileSystemWatchProduct(test, variant.name, variant.options),
			"rename",
		)
		if got.ExitCode != 0 || string(got.Stdout) != string(truth.Stdout) {
			test.Fatalf("%s: %+v", variant.name, got)
		}
		if variant.name == "sanitized" {
			if report := leak_check.Unbalanced(got); report != "" {
				test.Fatal(report)
			}
		}
	}
}

// The error bit calls the 'error' listeners with a real Error, after closing the watcher, so the
// loop ends rather than dispatching a hung-up descriptor every turn (Runtime's should on #j71fn59).
func TestFsWatchErrorClosesTheWatcher(test *testing.T) {
	test.Parallel()
	for _, variant := range fileSystemWatchVariants {
		got := fileSystemWatchRun(
			test,
			variant.env,
			fileSystemWatchProduct(test, variant.name, variant.options),
			"error",
		)
		if got.ExitCode != 0 || string(got.Stdout) != fileSystemWatchErrorLine+"done\n" {
			test.Fatalf("%s: %+v", variant.name, got)
		}
		if variant.name == "sanitized" {
			if report := leak_check.Unbalanced(got); report != "" {
				test.Fatal(report)
			}
		}
	}
}

// Node takes a microtask checkpoint after each event's listener, so a job one listener queues runs
// before the next event's listener, though the three events came in one read (#cbj1hpd). This is the
// drain's witness: no program can queue a job from a listener, since an async listener in a void slot is
// refused for good (#8j8ecw0), so two_events.a pins that refusal and holds no drain. Both orders mean
// what they say only if the three events are one read, so the harness first prints the bytes waiting on
// the descriptor: 96 is all three, and a split names itself.
const (
	fileSystemWatchDrainPending = "pending 96\n"
	fileSystemWatchDrained      = fileSystemWatchDrainPending + "rename a\njob\nrename b\njob\nrename end\ndone\n"
)

// Ruling: Adamic.md#concurrency.hidden-promise.
func TestFsWatchDrainsJobsPerEvent(test *testing.T) {
	test.Parallel()
	for _, variant := range fileSystemWatchVariants {
		got := fileSystemWatchRun(
			test,
			variant.env,
			fileSystemWatchProduct(test, variant.name, variant.options),
			"drain",
		)
		if got.ExitCode != 0 || string(got.Stdout) != fileSystemWatchDrained {
			test.Fatalf("%s: %+v", variant.name, got)
		}
		if variant.name == "sanitized" {
			if report := leak_check.Unbalanced(got); report != "" {
				test.Fatal(report)
			}
		}
	}
}

// With one checkpoint for the whole read, the loop's own after the source phase, every listener runs
// before either job.
// Ruling: Adamic.md#concurrency.hidden-promise.
func TestFileSystemWatchMutantDrainDropped(test *testing.T) {
	test.Parallel()
	got := fileSystemWatchRun(
		test,
		nil,
		fileSystemWatchProduct(test, "mutant-drain-dropped", native_runtime.Options{Release: true}),
		"drain",
	)
	if got.ExitCode != 0 ||
		string(got.Stdout) != fileSystemWatchDrainPending+"rename a\nrename b\nrename end\njob\njob\ndone\n" {
		test.Fatalf("the mutant must run both jobs after every listener: %+v", got)
	}
	test.Log("TestFsWatchDrainsJobsPerEvent goes red with the per-event job drain dropped")
}

// An 'error' nobody listens for is thrown, as EventEmitter's emit throws it, and nothing catches it.
func TestFileSystemWatchErrorWithoutListenerIsUncaught(test *testing.T) {
	test.Parallel()
	got := fileSystemWatchRun(
		test,
		nil,
		fileSystemWatchProduct(test, "release", native_runtime.Options{Release: true}),
		"error-uncaught",
	)
	if got.ExitCode != 70 || len(got.Stdout) != 0 || string(got.Stderr) != fileSystemWatchUncaught {
		test.Fatalf("uncaught error: %+v", got)
	}
}

// Under custom host loop hooks the readiness source's own refusal applies.
func TestFileSystemWatchCustomHooksRefused(test *testing.T) {
	test.Parallel()
	got := fileSystemWatchRun(
		test,
		nil,
		fileSystemWatchProduct(test, "release", native_runtime.Options{Release: true}),
		"custom-hooks",
	)
	if got.ExitCode != 70 || string(got.Stderr) != fileSystemWatchCustomHooks {
		test.Fatalf("custom hooks must refuse in the source's words: %+v", got)
	}
}

// The error path that calls its listeners but leaves the watcher open: the error bit comes back every
// turn, and the loop spins past its catch window, where the pin, waiting until it exits, is red at its teardown.
func TestFileSystemWatchMutantErrorKeepsSource(test *testing.T) {
	test.Parallel()
	got, expired := fileSystemWatchMutantRun(
		test,
		nil,
		fileSystemWatchProduct(test, "mutant-error-keeps-source", native_runtime.Options{Release: true}),
		"error",
	)
	if !expired {
		test.Fatalf("the mutant must spin past its catch window: %+v", got)
	}
	if !strings.HasPrefix(string(got.Stdout), fileSystemWatchErrorLine+fileSystemWatchErrorLine) {
		test.Fatalf("the mutant must call the listener every turn: %q", got.Stdout)
	}
	test.Log("TestFsWatchErrorClosesTheWatcher goes red with the error path leaving its watcher open")
}

// fs.watch('adamic-fswatch-missing', {persistent: true}, ...) on Node v24.14.1 on Linux throws an Error
// whose own keys after message are errno, syscall, code, path and filename, in that order, with these
// values. The first line is the shape's keys in its order, name and message first as every native
// error's; the rest are each key read by name.
const fileSystemWatchAddErrorKeys = "keys name message errno syscall code path filename\n" +
	"name Error\n" +
	"message ENOENT: no such file or directory, watch 'adamic-fswatch-missing'\n" +
	"errno -2\n" +
	"syscall watch\n" +
	"code ENOENT\n" +
	"path adamic-fswatch-missing\n" +
	"filename adamic-fswatch-missing\n"

// A watch that can't start throws Node's keys in Node's order, each read by its name.
func TestFsWatchAddErrorCarriesNodeKeys(test *testing.T) {
	test.Parallel()
	for _, variant := range fileSystemWatchVariants {
		got := fileSystemWatchRun(
			test,
			variant.env,
			fileSystemWatchProduct(test, variant.name, variant.options),
			"add-error",
		)
		if got.ExitCode != 0 || string(got.Stdout) != fileSystemWatchAddErrorKeys {
			test.Fatalf("%s: %+v", variant.name, got)
		}
		if variant.name == "sanitized" {
			if report := leak_check.Unbalanced(got); report != "" {
				test.Fatal(report)
			}
		}
	}
}

// The shape with syscall dropped: the keys line loses it, and its read by name stops the run as a
// field the checker proved is there and isn't.
func TestFileSystemWatchMutantAddErrorDropsSyscall(test *testing.T) {
	test.Parallel()
	got := fileSystemWatchRun(
		test,
		nil,
		fileSystemWatchProduct(test, "mutant-add-error-drops-syscall", native_runtime.Options{Release: true}),
		"add-error",
	)
	const stdout = "keys name message errno code path filename\n" +
		"name Error\n" +
		"message ENOENT: no such file or directory, watch 'adamic-fswatch-missing'\n" +
		"errno -2\n"
	const stderr = "adamic: panic: NotYet: a field missing from this object, where a narrowing kept across a call that rewrote the property said it is there (#8nj5pn4)\n"
	if got.ExitCode != 70 || string(got.Stdout) != stdout || string(got.Stderr) != stderr {
		test.Fatalf("the mutant's error must lack syscall: %+v", got)
	}
	test.Log("TestFsWatchAddErrorCarriesNodeKeys goes red with syscall dropped from the add-time error's shape")
}

const (
	fileSystemWatchDrain       = "                // Node takes a microtask checkpoint after each event's callback.\n                adamic_source_drain_jobs();\n"
	fileSystemWatchDrainMutant = "                /* mutant: no checkpoint per event, only the loop's after the source phase */\n"
	fileSystemWatchErrorClose  = "    adamic_object *object = adamic_retain(watcher->object);\n    fs_watcher_close(watcher);\n"
	fileSystemWatchErrorMutant = "    adamic_object *object = adamic_retain(watcher->object);\n    /* mutant: the watcher stays open */\n"
	// watch_error_shape's four tables, then the same with syscall's name, reference and kind dropped and
	// the count one less, so the mutant compiles.
	fileSystemWatchAddErrorShape = "    static const char *const watch_error_names[] = {\"name\", " +
		"\"message\", \"errno\", \"syscall\", \"code\", \"path\", \"filename\"};\n" +
		"    static const bool watch_error_references[] = {true, true, false, true, true, true, true};\n" +
		"    static const adamic_field_kind watch_error_kinds[] = {adamic_field_reference, adamic_field_reference, " +
		"adamic_field_number, adamic_field_reference, adamic_field_reference, adamic_field_reference, " +
		"adamic_field_reference};\n" +
		"    static const adamic_shape watch_error_shape = {7, watch_error_names, watch_error_references, &adamic_error_methods, watch_error_kinds};\n"
	fileSystemWatchAddErrorMutant = "    static const char *const watch_error_names[] = {\"name\", " +
		"\"message\", \"errno\", \"code\", \"path\", \"filename\"};\n" +
		"    static const bool watch_error_references[] = {true, true, false, true, true, true};\n" +
		"    static const adamic_field_kind watch_error_kinds[] = {adamic_field_reference, adamic_field_reference, " +
		"adamic_field_number, adamic_field_reference, adamic_field_reference, adamic_field_reference};\n" +
		"    static const adamic_shape watch_error_shape = {6, watch_error_names, watch_error_references, &adamic_error_methods, watch_error_kinds};\n"
)

// Products hold compiled probes only; every run and comparison happens in the tests above. A
// mutant's runtime is a private copy, linked as the timers' mutants are (timerMutant).
func fileSystemWatchProduct(test *testing.T, variant string, options native_runtime.Options) string {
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
	inputs := build_cache.Inputs{Name: "native-fs-watch-" + variant,
		Files: append(
			compiler_inputs.Lowering(),
			"go/compiler/native/fswatch_test.go",
			"go/compiler/native/testdata/fswatch/harness.c",
			"go/compiler/native/testdata/fswatch/shared.c",
			"go/compiler/native/testdata/fswatch/shared-node.cjs",
		),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Flags:   flags,
		Toolchain: []string{
			goruntime.Version(),
			goruntime.GOOS + "/" + goruntime.GOARCH,
			build_cache.CompilerReport("clang"),
			build_cache.Tool("ar", "--version"),
		}}
	directory := build_cache.Product(test, inputs, func(directory string) error {
		code := fileSystemWatchHarness(test)
		output := filepath.Join(directory, "probe")
		switch variant {
		case "release", "sanitized":
			return native.Build(code, output, options)
		case "mutant-error-keeps-source":
			changed := timerMutant(test, "node_fs_watch_impl.h", fileSystemWatchErrorClose, fileSystemWatchErrorMutant)
			header := filepath.Join(changed.directory, "node_fs_watch_impl.h")
			data, readError := os.ReadFile(header)
			if readError != nil {
				return readError
			}
			data = []byte(strings.Replace(
				string(data),
				"    fs_watch_stop();\n    size_t count = 0;",
				"    /* mutant: keep the failed descriptor */\n    size_t count = 0;",
				1,
			))
			if writeError := os.WriteFile(header, data, 0o600); writeError != nil {
				return writeError
			}
			library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(
				changed.directory,
				code,
				options,
			)
			if runtimeLibraryForSourceError != nil {
				return runtimeLibraryForSourceError
			}
			return native.BuildWithRuntime(code, output, options, library)
		case "mutant-drain-dropped":
			changed := timerMutant(test, "node_fs_watch_impl.h", fileSystemWatchDrain, fileSystemWatchDrainMutant)
			library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(
				changed.directory,
				code,
				options,
			)
			if runtimeLibraryForSourceError != nil {
				return runtimeLibraryForSourceError
			}
			return native.BuildWithRuntime(code, output, options, library)
		case "mutant-add-error-drops-syscall":
			changed := timerMutant(
				test,
				"node_fs_watch_impl.h",
				fileSystemWatchAddErrorShape,
				fileSystemWatchAddErrorMutant,
			)
			library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(
				changed.directory,
				code,
				options,
			)
			if runtimeLibraryForSourceError != nil {
				return runtimeLibraryForSourceError
			}
			return native.BuildWithRuntime(code, output, options, library)
		}
		if strings.HasPrefix(variant, "shared") {
			data, readError := os.ReadFile("testdata/fswatch/shared.c")
			if readError != nil {
				return readError
			}
			code = string(data)
			changed := timerMutant(
				test,
				"adamic.h",
				"#define ADAMIC_H\n",
				"#define ADAMIC_H\n#define ADAMIC_FS_WATCH_TEST 1\n",
			)
			header := filepath.Join(changed.directory, "node_fs_watch_impl.h")
			data, readError = os.ReadFile(header)
			if readError != nil {
				return readError
			}
			switch variant {
			case "shared-mutant-instances":
				anchor := "    if (fs_watch_descriptor == -1) {\n"
				if strings.Count(string(data), anchor) != 1 {
					return fmt.Errorf("instances mutant needs exactly one shared descriptor open anchor")
				}
				before := "    /* mutant: an inotify instance per watcher, as head 2 opened, held to process exit */\n    if (inotify_init1(IN_NONBLOCK | IN_CLOEXEC) == -1) { system_error(errno, \"watch\", name); free(name); return NULL; }\n"
				data = []byte(strings.Replace(string(data), anchor, before+anchor, 1))
			case "shared-mutant-persistent-count":
				anchor := "    if (watcher->persistent) fs_watch_persistent_count--;\n"
				if strings.Count(string(data), anchor) != 1 {
					return fmt.Errorf("persistent-count mutant needs exactly one close decrement")
				}
				data = []byte(strings.Replace(
					string(data),
					anchor,
					"    /* mutant: the closed persistent watcher still counts */\n",
					1,
				))
			case "shared-mutant-refness":
				before := "    } else if (referenced) {\n        (void)adamic_source_ref(fs_watch_source);\n    } else {\n        (void)adamic_source_unref(fs_watch_source);\n    }"
				after := "    } else {\n        (void)adamic_source_close(fs_watch_source);\n        fs_watch_source = adamic_source_register(fs_watch_descriptor, fs_watcher_dispatch,\n            (void *)fs_watch_generation, referenced);\n    }"
				if strings.Count(string(data), before) != 1 {
					return fmt.Errorf("refness mutant needs exactly one flip body")
				}
				data = []byte(strings.Replace(string(data), before, after, 1))
			case "shared-mutant-remove":
				data = []byte(
					strings.Replace(string(data), "entry != NULL && entry->watchers == NULL", "entry != NULL", 1),
				)
			case "shared-mutant-identity":
				text := string(data)
				text = strings.Replace(
					text,
					"uintptr_t *batch = malloc((count == 0 ? 1 : count) * sizeof *batch);",
					"uintptr_t *batch = malloc((count == 0 ? 1 : count) * sizeof *batch);\n    fs_watcher **stale = malloc((count == 0 ? 1 : count) * sizeof *stale);\n    if (stale == NULL) abort();",
					1,
				)
				text = strings.Replace(
					text,
					"batch[--index] = watcher->identity;",
					"batch[--index] = watcher->identity; stale[index] = watcher;",
					1,
				)
				text = strings.Replace(
					text,
					"fs_watcher *watcher = fs_watcher_open(batch[index]);",
					"fs_watcher *watcher = stale[index];",
					1,
				)
				text = strings.Replace(text, "    free(batch);\n}", "    free(stale); free(batch);\n}", 1)
				data = []byte(text)
			}
			if writeError := os.WriteFile(header, data, 0o600); writeError != nil {
				return writeError
			}
			library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(
				changed.directory,
				code,
				options,
			)
			if runtimeLibraryForSourceError != nil {
				return runtimeLibraryForSourceError
			}
			return native.BuildWithRuntime(code, output, options, library)
		}
		return fmt.Errorf("unknown fs.watch product %s", variant)
	})
	build_cache.RequireArtifacts(test, directory, build_cache.Artifact{Name: "probe"})
	return filepath.Join(directory, "probe")
}

func TestProduct_FsWatchHarnessRelease(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "release", native_runtime.Options{Release: true})
}
func TestProduct_FsWatchHarnessSanitized(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "sanitized", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_FsWatchHarnessMutantErrorKeepsSource(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "mutant-error-keeps-source", native_runtime.Options{Release: true})
}
func TestProduct_FsWatchHarnessMutantAddErrorDropsSyscall(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "mutant-add-error-drops-syscall", native_runtime.Options{Release: true})
}
func TestProduct_FsWatchHarnessMutantDrainDropped(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "mutant-drain-dropped", native_runtime.Options{Release: true})
}

// The tree builds each product above ahead by its row in go/command/steward/policy/product-order.json, which
// fswatch-product-order.py writes. A product added without rerunning it reds this test.
func TestFileSystemWatchHarnessProductOrderIsCurrent(test *testing.T) {
	test.Parallel()
	// python3 runs the generator, which holds the order to what it would write from the product tests' names.
	// python3 looks for each module it imports in the script's own folder first, so it lists that folder, and a file
	// there can stand in for a module of the standard library.
	// Reads paths: go/command/steward/policy/*
	// Reads: go/command/steward/policy/*.py
	// Reads: go/command/steward/policy/product-order.json
	script, absolutePathError := filepath.Abs("../../command/steward/policy/fswatch-product-order.py")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	stdout, stderr, captureError := child_guard.Capture(
		test_deadline.Context(test),
		exec.CommandContext(test.Context(), "python3", script, "--check"),
	)
	if captureError != nil {
		test.Fatalf("fs.watch product generator: %v\n%s%s", captureError, stdout, stderr)
	}
}

// The child starts below a 64-descriptor limit; no machine-wide inotify settings change.
func fileSystemWatchSharedNode(test *testing.T, mode string) leak_check.Run {
	test.Helper()
	script, absolutePathError := filepath.Abs("testdata/fswatch/shared-node.cjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	node, lookPathError := exec.LookPath("node")
	if lookPathError != nil {
		test.Fatal(lookPathError)
	}
	arguments := []string{node, script, mode}
	if mode == "cap" || mode == "cap-failure" {
		arguments = append([]string{"prlimit", "--nofile=64:64", "--"}, arguments...)
	}
	got := timerRun(test, []string{"TMPDIR=" + test.TempDir()}, arguments[0], arguments[1:]...)
	if got.ExitCode != 0 || len(got.Stderr) != 0 {
		test.Fatalf("Node %s: %+v", mode, got)
	}
	return got
}
func fileSystemWatchSharedAgreement(test *testing.T, mode string) {
	test.Helper()
	truth := fileSystemWatchSharedNode(test, mode)
	got := fileSystemWatchRun(
		test,
		fileSystemWatchSanitizers,
		fileSystemWatchProduct(test, "shared", native_runtime.Options{Sanitize: true, Count: true}),
		mode,
	)
	if got.ExitCode != truth.ExitCode || string(got.Stdout) != string(truth.Stdout) {
		test.Fatalf("%s: native=%+v Node=%+v", mode, got, truth)
	}
	if report := leak_check.Unbalanced(got); report != "" {
		test.Fatal(report)
	}
}
func TestFsWatchSharedDescriptorCapMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchSharedAgreement(test, "cap")
}
func TestFsWatchSamePathSurvivesCloseMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchSharedAgreement(test, "same")
}
func TestFsWatchSharedSourceUnrefMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchSharedAgreement(test, "unref")
}
func TestFsWatchFailureListenerReplacesWatcher(test *testing.T) {
	test.Parallel()
	got := fileSystemWatchRun(
		test,
		fileSystemWatchSanitizers,
		fileSystemWatchProduct(test, "shared", native_runtime.Options{Sanitize: true, Count: true}),
		"failure",
	)
	if got.ExitCode != 0 || string(got.Stdout) != "first error\nthird change\n" {
		test.Fatalf("failure listener: %+v", got)
	}
	if report := leak_check.Unbalanced(got); report != "" {
		test.Fatal(report)
	}
}
func TestFileSystemWatchMutantPerWatcherDescriptorHitsCap(test *testing.T) {
	test.Parallel()
	truth := fileSystemWatchSharedNode(test, "cap-failure")
	if string(
		truth.Stdout,
	) != "watch failure code=EMFILE message=EMFILE: too many open files, watch '<fixture-path>'\n" {
		test.Fatalf("Node watch failure: %+v", truth)
	}
	got := fileSystemWatchRun(
		test,
		fileSystemWatchSanitizers,
		fileSystemWatchProduct(test, "shared-mutant-instances", native_runtime.Options{Sanitize: true, Count: true}),
		"cap",
	)
	if got.ExitCode != fileSystemWatchCapFailureStatus || string(got.Stdout) != string(truth.Stdout) {
		test.Fatalf("per-watcher cap mutant: %+v", got)
	}
	if string(leak_check.CountsLine.Find(got.Stderr)) != string(got.Stderr) {
		test.Fatalf("cap fixture must report only its final counts: %q", got.Stderr)
	}
	// The exact chosen status and `EMFILE` line were checked above. Unbalanced
	// expects a zero status; normalize only its copy so it still checks every count.
	counted := got
	counted.ExitCode = 0
	if report := leak_check.Unbalanced(counted); report != "" {
		test.Fatal(report)
	}
	test.Logf(
		"TestFsWatchSharedDescriptorCapMatchesNode goes red with head 2's per-watcher descriptors: %s",
		strings.TrimSpace(string(got.Stdout)),
	)
}
func TestFileSystemWatchMutantRemovesSharedWatchTooSoon(test *testing.T) {
	test.Parallel()
	got, expired := fileSystemWatchMutantRun(
		test,
		fileSystemWatchSanitizers,
		fileSystemWatchProduct(test, "shared-mutant-remove", native_runtime.Options{Sanitize: true, Count: true}),
		"same",
	)
	if !expired {
		test.Fatalf("shared remove mutant must spin past its catch window: %+v", got)
	}
	test.Logf(
		"TestFsWatchSamePathSurvivesCloseMatchesNode goes red when every close removes the kernel watch: deadline exceeded; stdout=%q",
		got.Stdout,
	)
}
func TestFileSystemWatchMutantFailureUsesFreedRecord(test *testing.T) {
	test.Parallel()
	got := fileSystemWatchRun(
		test,
		fileSystemWatchSanitizers,
		fileSystemWatchProduct(test, "shared-mutant-identity", native_runtime.Options{Sanitize: true, Count: true}),
		"failure",
	)
	if !strings.Contains(string(got.Stderr), "AddressSanitizer: heap-use-after-free") {
		test.Fatalf("failure identity mutant: %+v", got)
	}
	test.Log(
		"TestFsWatchFailureListenerReplacesWatcher goes red without identity re-lookup: AddressSanitizer: heap-use-after-free",
	)
}
func TestProduct_FsWatchSharedHarness(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "shared", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_FsWatchSharedMutantInstances(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "shared-mutant-instances", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_FsWatchSharedMutantRemove(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "shared-mutant-remove", native_runtime.Options{Sanitize: true, Count: true})
}
func TestProduct_FsWatchSharedMutantIdentity(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "shared-mutant-identity", native_runtime.Options{Sanitize: true, Count: true})
}

// This pin observes a refness flip before any logical watcher or source closes.
func TestFsWatchRefnessFlipKeepsSourceAndNoPendingClose(test *testing.T) {
	test.Parallel()
	got := fileSystemWatchRun(
		test,
		fileSystemWatchSanitizers,
		fileSystemWatchProduct(test, "shared", native_runtime.Options{Sanitize: true, Count: true}),
		"refness",
	)
	if got.ExitCode != 0 || string(got.Stdout) != "refness source unchanged pending=0\n" {
		test.Fatalf("refness flip: %+v", got)
	}
	if report := leak_check.Unbalanced(got); report != "" {
		test.Fatal(report)
	}
}
func TestFileSystemWatchMutantRefnessClosesAndReregisters(test *testing.T) {
	test.Parallel()
	got := fileSystemWatchRun(
		test,
		fileSystemWatchSanitizers,
		fileSystemWatchProduct(test, "shared-mutant-refness", native_runtime.Options{Sanitize: true, Count: true}),
		"refness",
	)
	if got.ExitCode != fileSystemWatchRefnessFailureStatus ||
		string(got.Stdout) != "refness source changed pending=1\n" {
		test.Fatalf("refness mutant: %+v", got)
	}
	if string(leak_check.CountsLine.Find(got.Stderr)) != string(got.Stderr) {
		test.Fatalf("refness mutant must report only final counts: %q", got.Stderr)
	}
	counted := got
	counted.ExitCode = 0
	if report := leak_check.Unbalanced(counted); report != "" {
		test.Fatal(report)
	}
	test.Log(
		"TestFsWatchRefnessFlipKeepsSourceAndNoPendingClose goes red with close/re-register: refness source changed pending=1",
	)
}
func TestProduct_FsWatchSharedMutantRefness(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "shared-mutant-refness", native_runtime.Options{Sanitize: true, Count: true})
}

func TestFileSystemWatchMutantPersistentCountKeepsSource(test *testing.T) {
	test.Parallel()
	truth := fileSystemWatchSharedNode(test, "unref")
	if string(truth.Stdout) != "unref exits\n" {
		test.Fatalf("Node unref: %+v", truth)
	}
	got, expired := fileSystemWatchMutantRun(
		test,
		fileSystemWatchSanitizers,
		fileSystemWatchProduct(
			test,
			"shared-mutant-persistent-count",
			native_runtime.Options{Sanitize: true, Count: true},
		),
		"unref",
	)
	if !expired || len(got.Stdout) != 0 || len(got.Stderr) != 0 {
		test.Fatalf(
			"persistent-count mutant must keep the source referenced past its catch window: expired=%t %+v",
			expired,
			got,
		)
	}
	test.Logf(
		"TestFsWatchSharedSourceUnrefMatchesNode goes red without the persistent-count decrement: deadline exceeded; stdout=%q",
		got.Stdout,
	)
}
func TestProduct_FsWatchSharedMutantPersistentCount(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "shared-mutant-persistent-count", native_runtime.Options{Sanitize: true, Count: true})
}
