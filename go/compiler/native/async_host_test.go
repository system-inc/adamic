package native

import (
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"testing"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Each subprocess builds its controls and mutants in a private temporary directory. check.py runs until it exits,
// its process group, python with every clang, control and mutant it starts, killed when the test ends or
// test_deadline's teardown comes before go test's alarm.
func asyncHostPromises(test *testing.T, sanitizer string) {
	if goruntime.GOOS != "linux" {
		test.Skip("host promise sanitizer evidence currently requires Linux LeakSanitizer")
	}
	logPath := filepath.Join(test.TempDir(), "host-promises.log")
	log, createError := os.Create(logPath)
	if createError != nil {
		test.Fatal(createError)
	}
	command := exec.CommandContext(test.Context(), "python3", "testdata/async_host/check.py", "--sanitizer", sanitizer)
	teardownContext := test_deadline.Context(test)
	runError := child_guard.CaptureCombined(teardownContext, command, log)
	if closeError := log.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	output, readError := os.ReadFile(logPath)
	if readError != nil {
		test.Fatal(readError)
	}
	if teardownContext.Err() != nil {
		test.Fatalf("host bridge checks killed at the test's teardown: %v\n%s", runError, output)
	}
	if runError != nil {
		test.Fatalf("host bridge checks: %v\n%s", runError, output)
	}
	test.Logf("%s", output)
}

func TestAsyncHostPromisesAddress(test *testing.T) {
	test.Parallel()
	asyncHostPromises(test, "address,undefined")
}

func TestAsyncHostPromisesThread(test *testing.T) {
	test.Parallel()
	asyncHostPromises(test, "thread")
}
