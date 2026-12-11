package oracle

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Refused sources still run independently on Node. The frame ownership cycle is
// forbidden; thenable adoption remains a semantic gap.
func assertAsyncWitnessRefusal(test *testing.T, key, path string, diagnostic error) bool {
	test.Helper()
	var want string
	var output string
	cycle := false
	switch key {
	case "go/tests/oracle/testdata/async_refused/async_refuse_frame_capture_cycle.a":
		want, output, cycle = "async frame capture cycle", "seed3:held:7\n", true
	case "go/tests/oracle/testdata/async_refused/async_refuse_return_thenable.a",
		"go/tests/oracle/testdata/async_refused/async_refuse_arrow_thenable.a":
		want, output = "return of thenables", "7\n"
	default:
		return false
	}
	observed := onNode(test, path)
	if observed.exitCode != 0 || len(observed.stderr) != 0 || string(observed.stdout) != output {
		test.Fatalf("Node refusal witness: %+v", observed)
	}
	if diagnostic == nil || !strings.Contains(diagnostic.Error(), want) {
		test.Fatalf("want named refusal %q: %v", want, diagnostic)
	}
	var refused *lower.Refused
	var notYet *lower.NotYet
	if cycle {
		if !errors.As(diagnostic, &refused) {
			test.Fatalf("cycle must be Refused: %v", diagnostic)
		}
	} else if !errors.As(diagnostic, &notYet) {
		test.Fatalf("unproven semantics must be NotYet: %v", diagnostic)
	}
	test.Logf("Node stdout %q; compiler: %v", observed.stdout, diagnostic)
	return true
}

// An escaped closure keeps a captured cell alive after the async frame finishes.
// Ordinary suspension and callable argument tests have no such escaping reader.
func TestAsyncCapturedBindingSurvivesFinishMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/async_escaped_capture.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	control := native.C(program)
	code := control
	for _, function := range program.Functions {
		if function.Name != "make" {
			continue
		}
		for slot, local := range function.FrameEnvironment {
			if program.Locals[local].Name != "held" || !program.Locals[local].Captured {
				continue
			}
			start := strings.Index(control, "static void adamic_async_finish_fn_")
			marker := ""
			for start >= 0 {
				end := strings.Index(control[start:], " {\n")
				if end < 0 {
					break
				}
				line := control[start : start+end+3]
				if strings.Contains(line, "_make_") {
					marker = line
					break
				}
				next := strings.Index(control[start+1:], "static void adamic_async_finish_fn_")
				if next < 0 {
					break
				}
				start += next + 1
			}
			if marker == "" {
				test.Fatal("missing stable async finish marker")
			}
			detach := fmt.Sprintf(
				" void *adamic_test_captured = frame->cells[%d].value.reference; frame->cells[%d].value.reference = NULL; adamic_release(adamic_test_captured);\n",
				slot,
				slot,
			)
			code = strings.Replace(code, marker, marker+detach, 1)
		}
	}
	if code == control {
		test.Fatal("no escaped captured binding to clear")
	}
	binary := filepath.Join(test.TempDir(), "mutant")
	if buildError := native.Build(code, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	result := executeWith(test, []string{"ASAN_OPTIONS=detect_leaks=1"}, binary)
	if result.exitCode == 0 || (!strings.Contains(string(result.stderr), "runtime error:") &&
		!strings.Contains(string(result.stderr), "AddressSanitizer")) {
		test.Fatalf("cleared captured binding survived sanitizer: %+v", result)
	}
}
