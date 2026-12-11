package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

func jsonRecordsRuntimeBinary(test *testing.T, mutant string) string {
	test.Helper()
	encoder, readError := os.ReadFile("../native_runtime/c/json_stringify.c")
	if readError != nil {
		test.Fatal(readError)
	}
	source := string(encoder)
	var old string
	var replacement string
	switch mutant {
	case "prepare":
		old = "adamic_json_result result = prepare(w, *slot, schema->element, key, &owned);"
		replacement = "owned = false; adamic_json_result result = {*slot, schema->element};"
	case "ownership":
		old = " || schema->kind == adamic_json_record"
	case "throw":
		old = "adamic_release(ordered); return false;"
		replacement = "return false;"
	case "cycle":
		old = " || s.kind == adamic_json_record"
	}
	if old != "" {
		if !strings.Contains(source, old) {
			test.Fatal("record runtime mutant anchor missing")
		}
		source = strings.Replace(source, old, replacement, 1)
	}
	for _, name := range []string{"adamic_json_stringify_runtime", "adamic_json_stringify"} {
		source = strings.ReplaceAll(source, name+"(", "probe_"+name+"(")
	}
	harness, readError := os.ReadFile("testdata/json-record-runtime/harness.c")
	if readError != nil {
		test.Fatal(readError)
	}
	probe := strings.ReplaceAll(
		string(harness),
		"adamic_json_stringify_runtime(",
		"probe_adamic_json_stringify_runtime(",
	)
	binary := filepath.Join(test.TempDir(), "records")
	if buildError := Build(
		source+"\n"+probe,
		binary,
		native_runtime.Options{Sanitize: true, Count: true},
	); buildError != nil {
		test.Fatal(buildError)
	}
	return binary
}

func jsonRecordsRuntimeCheck(test *testing.T, mutant string) {
	test.Helper()
	binary := jsonRecordsRuntimeBinary(test, mutant)
	path, absolutePathError := filepath.Abs("testdata/json-record-runtime/oracle.a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	want, nodeError, recordNodeRunError := recordNodeRun(
		"--disable-warning=ExperimentalWarning",
		"../../tests/oracle/node/node.mjs",
		path,
	)
	if recordNodeRunError != nil || nodeError != "" {
		test.Fatalf("source Node: %v\n%s", recordNodeRunError, nodeError)
	}
	got, stderr, recordRunError := recordRun(binary)
	if mutant == "ownership" || mutant == "throw" {
		counts := recordCounts.FindStringSubmatch(stderr)
		if got != want ||
			strings.Contains(stderr, "ERROR: AddressSanitizer:") ||
			strings.Contains(stderr, "runtime error:") ||
			(counts == nil || counts[1] == counts[2]) && !strings.Contains(stderr, "LeakSanitizer") {
			test.Fatalf(
				"ownership mutant must preserve Node output and fail counts or leaks: %v\n%s\n%s",
				recordRunError,
				got,
				stderr,
			)
		}
		test.Log("ownership mutant caught by allocation/free balance or LeakSanitizer")
		return
	}
	if recordRunError != nil {
		test.Fatalf("native: %v\n%s", recordRunError, stderr)
	}
	recordCheckCounts(test, stderr)
	if mutant == "prepare" {
		if got == want || !strings.Contains(got, `"nested":{}`) {
			test.Fatalf("Node must catch skipped preparation: native %q, Node %q", got, want)
		}
		test.Log("skipped preparation: clean sanitizers and counts; caught by source Node")
	} else if got != want {
		test.Fatalf("record runtime differs: native %q, Node %q", got, want)
	}
}

func TestJsonRecordsRuntimePreparedValues(test *testing.T) {
	test.Parallel()
	jsonRecordsRuntimeCheck(test, "")
}

func TestJsonRecordsRuntimePrepareMutant(test *testing.T) {
	test.Parallel()
	jsonRecordsRuntimeCheck(test, "prepare")
}

func TestJsonRecordsRuntimeOwnershipMutant(test *testing.T) {
	test.Parallel()
	jsonRecordsRuntimeCheck(test, "ownership")
}

func TestJsonRecordsRuntimeThrowCleanupMutant(test *testing.T) {
	test.Parallel()
	jsonRecordsRuntimeCheck(test, "throw")
}

func TestJsonRecordsRuntimeCycleGuard(test *testing.T) {
	test.Parallel()
	for _, mutant := range []string{"", "cycle"} {
		binary := jsonRecordsRuntimeBinary(test, mutant)
		command := exec.CommandContext(test.Context(), binary, "cycle")
		command.Env = append(
			os.Environ(),
			"ASAN_OPTIONS=detect_leaks=0:halt_on_error=1",
			"UBSAN_OPTIONS=halt_on_error=1",
		)
		// A run the teardown killed failed by its kill, not by the guard or a crash, so it says nothing about either.
		teardownContext := test_deadline.Context(test)
		stdout, stderr, captureError := child_guard.Capture(teardownContext, command)
		guarded := strings.Contains(string(stdout)+string(stderr), "NotYet: JSON.stringify cyclic container")
		if teardownContext.Err() != nil || captureError == nil || guarded != (mutant == "") {
			test.Fatalf(
				"cycle mutant=%q: want cycle guard only for control: %v\n%s%s",
				mutant,
				captureError,
				stdout,
				stderr,
			)
		}
	}
}
