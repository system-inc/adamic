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
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// fileSystemWatchFixtures are held to Node on native under the sanitizers and on the JavaScript backend
// here, and run in the ordinary native, JavaScript, gob and counted families too; `WASI` refuses their
// host entry by name (wasi_refusals_test.go). Each does its file system work before the loop runs, so
// both runtimes read the same inotify queue, and each hears from one watcher, since Node doesn't
// define the order across watchers in one turn. The rename row of Node's measured table is the C
// harness's (go/compiler/native/fswatch_test.go): no program can rename yet.
var fileSystemWatchFixtures = []string{
	"tsc_shape",
	"write",
	"create",
	"unlink",
	"mkdir",
	"self_delete",
	"self_close",
	"unref",
	"missing",
	"close_twice",
	"on_returns",
	"close_pending",
	"unwatch_file_pending",
}

func init() {
	for _, name := range fileSystemWatchFixtures {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{"go/tests/oracle/testdata/host_watch/" + name + ".a", true, false})
	}
}

// fileSystemWatchPrograms are the programs a product here compiles, by their folder. Every one of the products names
// it, so the build floor reads what it's built from.
func fileSystemWatchPrograms() []string {
	return []string{"go/tests/oracle/testdata/host_watch"}
}

func fileSystemWatchPath(test *testing.T, name string) string {
	test.Helper()
	program := listedProgram(test, fileSystemWatchPrograms(), "go/tests/oracle/testdata/host_watch/"+name+".a")
	path, absolutePathError := filepath.Abs(filepath.Join(repository, program))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return path
}

// A mutation's catch is its own deadline, a disagreement with Node, or, for a fixture that stops
// by name where Node would go on, a run that doesn't stop that way.
type fileSystemWatchMutation struct {
	name, fixture, file, before, after, catcher, stop string
	deadline                                          bool
}

const (
	fileSystemWatchOtherEventStop = "adamic: panic: NotYet: FSWatcher.on with an event other than 'error'\n"
	fileSystemWatchAfterCloseStop = "adamic: panic: NotYet: FSWatcher.on through a structural view after close\n"
)

// fileSystemWatchMutations are real edits to the runtime file each names, each turning its named pin red.
var fileSystemWatchMutations = []fileSystemWatchMutation{
	{
		"change-rename-swapped",
		"create",
		"node_fs_watch_impl.h",
		`!= 0 ? "rename" : "change";`,
		`!= 0 ? "change" : "rename";`,
		"TestFsWatchCreateMatchesNode",
		"",
		false,
	},
	{
		"self-basename-dropped",
		"write",
		"node_fs_watch_impl.h",
		"event->len != 0 ? event->name : watcher->base",
		`event->len != 0 ? event->name : ""`,
		"TestFsWatchWriteMatchesNode",
		"",
		false,
	},
	{
		"close-keeps-source",
		"self_close",
		"node_fs_watch_impl.h",
		"    if (fs_watchers == NULL) fs_watch_stop(); else fs_watch_reference();\n",
		"    /* mutant: the last close leaves the shared source registered */\n    if (fs_watchers != NULL) fs_watch_reference();\n",
		"TestFsWatchSelfCloseExitsMatchesNode",
		"",
		true,
	},
	{
		"view-name-check-dropped",
		"view_other_event",
		"node_fs_watch_impl.h",
		`    if (event == NULL || event->heap.kind != adamic_kind_string || event->length != 5 || memcmp(event->bytes, "error", 5) != 0) {`,
		"    if (event == NULL && false) {",
		"TestFsWatchViewOtherEventStopsByName",
		fileSystemWatchOtherEventStop,
		false,
	},
	// Pending closes (#7s8hgd5): close_pending keeps the shared descriptor open,
	// so its mutation drops the logical watcher close, not the source close.
	{
		"close-done-at-once",
		"close_pending",
		"sources_impl.h",
		"    source_pending_closes++;\n}\n/* A pending close counts only under the default wait,",
		"    /* mutant: the logical watcher close is done at once */\n}\n/* A pending close counts only under the default wait,",
		"TestFsWatchClosePendingMatchesNode",
		"",
		false,
	},
	{
		"pending-wait-default-timeout",
		"close_twice",
		"async_host_impl.h",
		"return source_closes_waiting() ? 0 : timer_wait_ms();",
		"(void)source_closes_waiting(); return timer_wait_ms(); /* mutant: the default timeout */",
		"TestFsWatchCloseTwiceMatchesNode",
		"",
		true,
	},
	{
		"unwatch-file-done-at-once",
		"unwatch_file_pending",
		"node_watch_file_impl.h",
		"    adamic_source_pending_close();\n",
		"    /* mutant: the poller's close is done at once */\n",
		"TestFsWatchUnwatchFilePendingMatchesNode",
		"",
		false,
	},
}

func fileSystemWatchProduct(test *testing.T, fixture, variant string) string {
	test.Helper()
	flags := append(
		native_runtime.Flags(native_runtime.Options{Sanitize: true}),
		"explicit-child-environment",
		"fs-watch-v1",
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
	inputs := build_cache.Inputs{Name: "oracle-fs-watch-" + fixture + "-" + variant, Files: slices.Concat(
		compiler_inputs.Lowering(),
		loweringCode,
		fileSystemWatchPrograms(),
		[]string{"go/tests/oracle/library_node_watch_test.go"},
	),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Flags:   flags,
		Toolchain: []string{
			runtime.Version(),
			runtime.GOOS + "/" + runtime.GOARCH,
			build_cache.CompilerReport("clang"),
			build_cache.Tool("ar", "--version"),
		}}
	features := []string{"ADAMIC_NODE_HOST", "ADAMIC_CLOSURE_DISCARDS"}
	inputs = holding(
		test,
		inputs,
		linkedArchive(test, native_runtime.Options{Sanitize: true}, features),
		linkedArchive(test, native_runtime.Options{Release: true}, features),
	)
	return build_cache.Product(test, inputs, func(directory string) error {
		program, loweredError := lowered(test, fileSystemWatchPath(test, fixture))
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
			if buildError := native.Build(
				source,
				filepath.Join(directory, "native-release"),
				native_runtime.Options{Release: true},
			); buildError != nil {
				return buildError
			}
			return native.Build(source, filepath.Join(directory, "native"), options)
		}
		var mutation *fileSystemWatchMutation
		for index := range fileSystemWatchMutations {
			if fileSystemWatchMutations[index].name == variant {
				mutation = &fileSystemWatchMutations[index]
			}
		}
		if mutation == nil {
			return fmt.Errorf("unknown fs.watch variant %s", variant)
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
		found := false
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
				found = true
			}
			if writeError := os.WriteFile(
				filepath.Join(runtimeDirectory, entry.Name()),
				data,
				0o600,
			); writeError != nil {
				return writeError
			}
		}
		if !found {
			return fmt.Errorf("mutant %s names no runtime file %s", variant, mutation.file)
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

func fileSystemWatchAgreement(test *testing.T, name string) {
	test.Helper()
	product := fileSystemWatchProduct(test, name, "control")
	truth := watchFileNode(test, fileSystemWatchPath(test, name))
	if truth.exitCode != 0 {
		test.Fatalf("Node watch fixture: %+v", truth)
	}
	for _, backend := range []string{"native", "native-release", "javascript"} {
		var got run
		var killed bool
		if backend != "javascript" {
			got, killed = watchFileRun(test, test_deadline.Context(test), filepath.Join(product, backend))
		} else {
			got = watchFileNode(test, filepath.Join(product, "program.mjs"))
		}
		if killed {
			test.Fatal("fs.watch was killed at the test's teardown")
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

func TestFileSystemWatchTscShapeMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "tsc_shape")
}
func TestFsWatchWriteMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "write")
}
func TestFsWatchCreateMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "create")
}
func TestFileSystemWatchUnlinkMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "unlink")
}
func TestFileSystemWatchMkdirMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "mkdir")
}
func TestFileSystemWatchSelfDeleteMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "self_delete")
}
func TestFsWatchSelfCloseExitsMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "self_close")
}
func TestFileSystemWatchUnrefExitsMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "unref")
}
func TestFileSystemWatchMissingThrowsMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "missing")
}

// Also the pending close's no-hang pin: a lone persistent watcher closed with nothing else armed
// exits, its close's one turn never blocking; one that hangs is killed at the test's teardown, which fails it.
func TestFsWatchCloseTwiceMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "close_twice")
}
func TestFileSystemWatchOnReturnsWatcherMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "on_returns")
}

// recursive: true stops by name on both backends, where Node would watch: tsc takes that arm only
// on win32 and darwin.
func TestFileSystemWatchRecursiveStopsByName(test *testing.T) {
	test.Parallel()
	fileSystemWatchStops(test, "recursive", "adamic: panic: NotYet: fs.watch with recursive: true\n")
}

// tsc's FsWatchWorkerWatcher view reaches on's slot, where lowering's literal "error" can't look: an
// event other than 'error', and an on after close, stop by name at run time on every leg.
func TestFsWatchViewOtherEventStopsByName(test *testing.T) {
	test.Parallel()
	fileSystemWatchStops(test, "view_other_event", fileSystemWatchOtherEventStop)
}
func TestFileSystemWatchViewAfterCloseStopsByName(test *testing.T) {
	test.Parallel()
	fileSystemWatchStops(test, "view_after_close", fileSystemWatchAfterCloseStop)
}

// fileSystemWatchStops holds a fixture Node would run on to one named stop on native, sanitized and in
// release, and on the JavaScript backend, before it prints anything.
func fileSystemWatchStops(test *testing.T, fixture, want string) {
	test.Helper()
	product := fileSystemWatchProduct(test, fixture, "control")
	for _, backend := range []string{"native", "native-release", "javascript"} {
		var got run
		var killed bool
		if backend != "javascript" {
			got, killed = watchFileRun(test, test_deadline.Context(test), filepath.Join(product, backend))
		} else {
			got = watchFileNode(test, filepath.Join(product, "program.mjs"))
		}
		if killed || got.exitCode != 70 || string(got.stderr) != want || len(got.stdout) != 0 {
			test.Fatalf("%s: %+v", backend, got)
		}
	}
}

func fileSystemWatchMutant(test *testing.T, name string) {
	test.Helper()
	var mutation *fileSystemWatchMutation
	for index := range fileSystemWatchMutations {
		if fileSystemWatchMutations[index].name == name {
			mutation = &fileSystemWatchMutations[index]
		}
	}
	if mutation == nil {
		test.Fatal(name)
	}
	// The product is asked for before the window opens: making it, or finding it on a busy box, can take longer than
	// the window, and the program would never start.
	binary := filepath.Join(fileSystemWatchProduct(test, mutation.fixture, name), "native")
	// A deadline mutation's catch is running past watchFileDeadline; every other mutant runs with no limit of its own.
	runContext := test_deadline.Context(test)
	if mutation.deadline {
		var cancel context.CancelFunc
		runContext, cancel = context.WithTimeout(runContext, watchFileDeadline)
		defer cancel()
	}
	got, ended := watchFileRun(test, runContext, binary)
	if mutation.deadline {
		if bytes.Contains(got.stderr, []byte("Sanitizer")) || bytes.Contains(got.stderr, []byte("runtime error:")) {
			test.Fatalf("deadline mutant must be sanitizer clean: %s", got.stderr)
		}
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
		if mutation.stop != "" {
			if got.exitCode == 70 && string(got.stderr) == mutation.stop {
				test.Fatalf("%s survived", name)
			}
		} else if difference := disagreement(
			watchFileNode(test, fileSystemWatchPath(test, mutation.fixture)),
			got,
		); difference == "" {
			test.Fatalf("%s survived", name)
		}
	}
	test.Logf("%s goes red with %s", mutation.catcher, name)
}
func TestFileSystemWatchMutantSwapsChangeAndRename(test *testing.T) {
	test.Parallel()
	fileSystemWatchMutant(test, "change-rename-swapped")
}
func TestFileSystemWatchMutantDropsSelfBasename(test *testing.T) {
	test.Parallel()
	fileSystemWatchMutant(test, "self-basename-dropped")
}
func TestFileSystemWatchMutantCloseKeepsSource(test *testing.T) {
	test.Parallel()
	fileSystemWatchMutant(test, "close-keeps-source")
}
func TestFileSystemWatchMutantViewSkipsTheNameCheck(test *testing.T) {
	test.Parallel()
	fileSystemWatchMutant(test, "view-name-check-dropped")
}

// two_events.a held each listener's microtask between two events in one read (Runtime's must on #j71fn59)
// through an async listener, and an async listener in fs.watch's void slot is :355's floating task,
// refused for good (#8j8ecw0). So it's the refusal pin now, Node's order still its witness. The per-event
// drain it held to Node, and the event-drain-dropped mutant, move to Memory's runtime unit test (#cbj1hpd),
// since no program that lowers can schedule a microtask from a listener yet.
// Ruling: Adamic.md#concurrency.hidden-promise.
func TestFileSystemWatchTwoEventsIsRefused(test *testing.T) {
	test.Parallel()
	path := fileSystemWatchPath(test, "two_events")
	if observed := onNode(test, path); observed.exitCode != 0 || string(observed.stdout) != "a\nmicro\nb\nmicro\n" {
		test.Fatalf("Node witness: %+v", observed)
	}
	_, loweredError := lowered(test, path)
	var refused *lower.Refused
	if !errors.As(loweredError, &refused) ||
		!strings.HasPrefix(refused.What, "an unawaited async task: a ") ||
		!strings.HasSuffix(refused.Where, "two_events.a:7:57") {
		test.Fatalf("want the promise-into-void refusal at two_events.a:7:57, got %v", loweredError)
	}
}

// Workers' program (#7s8hgd5): closing the only persistent watcher leaves a pending close, so the
// persistent: false watcher's queued events arrive in the one turn it keeps (Runtime's ruling on
// #j71fn59). One turn only is the readiness source's pin (go/compiler/native's
// TestSourcePendingCloseKeepsOneTurn): no program here can keep a file changing across that turn
// deterministically, since a listener's own write is read in the same dispatch, as libuv reads
// until `EAGAIN`.
func TestFsWatchClosePendingMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "close_pending")
}

// fs.unwatchFile pends its close the same way: its poller lives on the timer provider, not a source.
func TestFsWatchUnwatchFilePendingMatchesNode(test *testing.T) {
	test.Parallel()
	fileSystemWatchAgreement(test, "unwatch_file_pending")
}
func TestFileSystemWatchMutantCloseDoneAtOnce(test *testing.T) {
	test.Parallel()
	fileSystemWatchMutant(test, "close-done-at-once")
}
func TestFileSystemWatchMutantPendingWaitBlocks(test *testing.T) {
	test.Parallel()
	fileSystemWatchMutant(test, "pending-wait-default-timeout")
}
func TestFileSystemWatchMutantUnwatchFileDoneAtOnce(test *testing.T) {
	test.Parallel()
	fileSystemWatchMutant(test, "unwatch-file-done-at-once")
}

func TestProduct_FsWatchTscShape(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "tsc_shape", "control")
}
func TestProduct_FsWatchWrite(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "write", "control")
}
func TestProduct_FsWatchCreate(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "create", "control")
}
func TestProduct_FsWatchUnlink(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "unlink", "control")
}
func TestProduct_FsWatchMkdir(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "mkdir", "control")
}
func TestProduct_FsWatchSelfDelete(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "self_delete", "control")
}
func TestProduct_FsWatchSelfClose(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "self_close", "control")
}
func TestProduct_FsWatchUnref(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "unref", "control")
}
func TestProduct_FsWatchMissing(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "missing", "control")
}
func TestProduct_FsWatchCloseTwice(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "close_twice", "control")
}
func TestProduct_FsWatchOnReturns(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "on_returns", "control")
}
func TestProduct_FsWatchRecursive(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "recursive", "control")
}
func TestProduct_FsWatchMutantSwapped(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "create", "change-rename-swapped")
}
func TestProduct_FsWatchMutantBasename(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "write", "self-basename-dropped")
}
func TestProduct_FsWatchMutantCloseKeepsSource(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "self_close", "close-keeps-source")
}
func TestProduct_FsWatchViewOtherEvent(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "view_other_event", "control")
}
func TestProduct_FsWatchViewAfterClose(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "view_after_close", "control")
}
func TestProduct_FsWatchMutantViewNameCheck(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "view_other_event", "view-name-check-dropped")
}
func TestProduct_FsWatchClosePending(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "close_pending", "control")
}
func TestProduct_FsWatchUnwatchFilePending(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "unwatch_file_pending", "control")
}
func TestProduct_FsWatchMutantCloseDoneAtOnce(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "close_pending", "close-done-at-once")
}
func TestProduct_FsWatchMutantPendingWaitBlocks(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "close_twice", "pending-wait-default-timeout")
}
func TestProduct_FsWatchMutantUnwatchFileDoneAtOnce(test *testing.T) {
	test.Parallel()
	fileSystemWatchProduct(test, "unwatch_file_pending", "unwatch-file-done-at-once")
}

// The tree builds each product above ahead by its row in go/command/steward/policy/product-order.json, which
// fswatch-product-order.py writes from this file's and go/compiler/native/fswatch_test.go's
// TestProduct_ names. A product added without rerunning it reds this test.
func TestFileSystemWatchProductOrderIsCurrent(test *testing.T) {
	test.Parallel()
	// python3 runs the generator, which holds the order to what it would write from the product tests' names.
	// python3 looks for each module it imports in the script's own folder first, so it lists that folder, and a file
	// there can stand in for a module of the standard library.
	// Reads paths: go/command/steward/policy/*
	// Reads: go/command/steward/policy/*.py
	// Reads: go/command/steward/policy/product-order.json
	script, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/command/steward/policy/fswatch-product-order.py"),
	)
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
