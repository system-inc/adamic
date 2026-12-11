package native

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/bounded_run"
)

// mapSetRuntimeRun runs one mode of testdata/map_set/runtime.c, a one-entry map's values() stepped by
// hand against the runtime with no compiler lowering. The build is sanitized and counted, as the
// generator harness's is, so a retain of what isn't a pointer stops under the sanitizers and a leak
// shows in the counts on every platform.
func mapSetRuntimeRun(test *testing.T, mode string) (exit int, stdout, stderr string) {
	test.Helper()
	files, flags, compiler, version, runtimeInputsError := native_runtime.RuntimeInputs(
		"",
		native_runtime.Options{Sanitize: true, Count: true},
		nil,
	)
	if runtimeInputsError != nil {
		test.Fatal(runtimeInputsError)
	}
	cache, cacheDirectoryError := native_runtime.CacheDirectory("map-set-runtime")
	if cacheDirectoryError != nil {
		test.Fatal(cacheDirectoryError)
	}
	source, readError := os.ReadFile("testdata/map_set/runtime.c")
	if readError != nil {
		test.Fatal(readError)
	}
	library, cachedRuntimeError := native_runtime.CachedRuntime(files, flags, compiler, version, cache, os.Stderr)
	if cachedRuntimeError != nil {
		test.Fatal(cachedRuntimeError)
	}
	binary := buildHarnessWithLibrary(test, string(source), flags, compiler, library)
	command, release := bounded_run.Command(5*time.Second, binary, mode)
	command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=0:halt_on_error=1")
	var output strings.Builder
	var diagnostics strings.Builder
	command.Stdout, command.Stderr = &output, &diagnostics
	runError := command.Run()
	release()
	// A stop is an exit code the caller reads; a harness that never ran or ran out of time is no answer at all.
	var exitError *exec.ExitError
	if runError != nil && !errors.As(runError, &exitError) {
		test.Fatalf("map and set harness %s: %v", mode, runError)
	}
	exit = -1
	if command.ProcessState != nil {
		exit = command.ProcessState.ExitCode()
	}
	return exit, output.String(), diagnostics.String()
}

// A counted element steps once through adamic_iterator_result, its result holding its own reference,
// and then the iterator is done, with nothing leaked. It's the control for the stop below: the same
// harness, with a representation a collection holds.
func TestCollectionIteratorStepsCountedElement(test *testing.T) {
	test.Parallel()
	exit, stdout, stderr := mapSetRuntimeRun(test, "string")
	if exit != 0 || stdout != "7\ndone\n" {
		test.Fatalf("exit %d, stdout %q\n%s", exit, stdout, stderr)
	}
	if leaked := generatorLeaked(stderr); leaked != "" {
		test.Fatalf("%s\n%s", leaked, stderr)
	}
}

// A collection's element is a number, a boolean, a maybe-number or counted, and any other
// representation stops as a compiler bug rather than be retained as the pointer it isn't (map_set.c's
// collection_reference, #ak92fcp). The lowering keeps every other one out of a collection, so only
// this harness hands the runtime a MaybeBoolean element. Mutant, run by hand on map_set.c:
// collection_reference's old body, which calls everything but Number, Boolean and MaybeNumber
// counted; the step then retains address 1 and the sanitizer stops it without these words
// (go/tests/oracle/testdata/iterator_result_builder/mutants.md).
func TestCollectionElementOfAnotherRepresentationStops(test *testing.T) {
	test.Parallel()
	exit, stdout, stderr := mapSetRuntimeRun(test, "maybe_boolean")
	want := "adamic: panic: compiler bug: a collection element of representation 9 is neither"
	if exit != 70 || stdout != "" || !strings.Contains(stderr, want) {
		test.Fatalf("exit %d, stdout %q, want %q on stderr\n%s", exit, stdout, want, stderr)
	}
}
