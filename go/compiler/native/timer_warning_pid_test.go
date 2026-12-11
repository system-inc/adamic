package native

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// A timer warning names the process that printed it, as Node's does: (node:<pid>) is the running
// program's own id. The oracle's timeoutWarningLine rule makes those digits a token (#zhgmbwz), so no
// family checks them; this reads them against the id of the process that ran (Correctness's should,
// #7h02qb7). Mutant: timer_warn prints a fixed 1 in adamic_node_pid's place, and this goes red while
// the timers_source families stay green.
func TestTimerWarningNamesItsOwnProcess(test *testing.T) {
	test.Parallel()
	const source = "import 'node:timers';\nconsole.log('before');\nsetTimeout(() => { console.log('fired'); }, Number('not a number'));\nconsole.log('scheduled');\n"
	directory := test.TempDir()
	path := filepath.Join(directory, "delay_nan.a")
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerError := lower.Lower(context.Background(), loaded)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	binary := filepath.Join(directory, "delay_nan")
	if buildError := Build(C(program), binary, native_runtime.Options{}); buildError != nil {
		test.Fatal(buildError)
	}
	command := programCommand(test.Context(), directory, binary)
	stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
	if captureError != nil {
		test.Fatalf("%v\n%s", captureError, stderr)
	}
	if string(stdout) != "before\nscheduled\nfired\n" {
		test.Fatalf("stdout %q", stdout)
	}
	match := regexp.MustCompile(`^\(node:([0-9]+)\) TimeoutNaNWarning: NaN is not a number\.\n`).FindSubmatch(stderr)
	if match == nil {
		test.Fatalf("no warning line first on stderr: %q", stderr)
	}
	if printed, parseError := strconv.Atoi(string(match[1])); parseError != nil || printed != command.Process.Pid {
		test.Fatalf("the warning names process %s, the program ran as %d", match[1], command.Process.Pid)
	}
}
