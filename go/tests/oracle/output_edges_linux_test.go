//go:build linux

package oracle

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// Linux-specific descriptor, resource-limit and signal observations. Python's POSIX helpers
// change only children, never the parallel Go test process's umask, limits or dispositions.
func TestOutputEdges(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ mode, fixture string }{
		{"ignored", "killed_after_output.a"},
	} {
		test.Run(probe.mode, func(test *testing.T) {
			test.Parallel()
			path, binary, script := sanitized(test, "go/tests/oracle/testdata/"+probe.fixture)
			runner, runnerPathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/node/node.mjs"))
			if runnerPathError != nil {
				test.Fatal(runnerPathError)
			}
			commands := [][]string{
				{"node", "--disable-warning=ExperimentalWarning", runner, path},
				{binary},
				{"node", "--disable-warning=ExperimentalWarning", runner, script},
			}
			data, marshalError := json.Marshal(commands)
			if marshalError != nil {
				test.Fatal(marshalError)
			}
			result := execute(test, "python3", "-I", "testdata/output_edges/probe.py", probe.mode, string(data))
			test.Logf("%s", result.stdout)
			if result.exitCode != 0 {
				test.Fatalf("edge probe: exit %d\n%s", result.exitCode, result.stderr)
			}
		})
	}
}

// This driver calls the same runtime line writer as emitted C, ten times, and after each line reads
// a byte from stdin, which the probe sends only once that line has reached the terminal: a writer
// that holds a line waits until the test's teardown. The read is a raw descriptor read, so the
// runtime can't flush on input and hide a held line. Node's driver uses its own console.log and
// readSync on the same targets.
func TestOutputLinesArriveWhileRunning(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	binary := filepath.Join(directory, "timed")
	source := `
#define _POSIX_C_SOURCE 200809L
#include "adamic.h"
#include <unistd.h>
int main(int argc, char **argv) {
 adamic_start(argc, argv);
 adamic_string text = ADAMIC_STRING("line");
 for (int index = 0; index < 10; index++) {
  adamic_write_line(adamic_stdout, &text);
  char acknowledged;
  if (read(0, &acknowledged, 1) != 1) {
   return 3;
  }
 }
 return 0;
}
`
	if buildError := native.Build(source, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	commands := [][]string{{
		"node",
		"--input-type=module",
		"-e",
		`import {readSync} from 'node:fs';for(let i=0;i<10;i++){console.log('line');if(readSync(0,Buffer.alloc(1))!==1)process.exit(3);}`,
	}, {binary}}
	data, marshalError := json.Marshal(commands)
	if marshalError != nil {
		test.Fatal(marshalError)
	}
	for _, mode := range []string{"terminal"} {
		test.Run(mode, func(test *testing.T) {
			test.Parallel()
			result := execute(test, "python3", "-I", "testdata/output_edges/probe.py", mode, string(data))
			test.Logf("%s", result.stdout)
			if result.exitCode != 0 {
				test.Fatalf("timed probe: exit %d\n%s", result.exitCode, result.stderr)
			}
		})
	}
}

// UBSan's null-store check would exit before the hardware fault. Disable that check only in
// crash, leaving ASan enabled, so this tests the sanitizer's `SIGSEGV` handler after startup.
func TestStartupPreservesSanitizerSegvReport(test *testing.T) {
	test.Parallel()
	binary := filepath.Join(test.TempDir(), "fault")
	source := `
#include "adamic.h"
__attribute__((no_sanitize("undefined"), noinline))
static void crash(volatile int *pointer) {
 *pointer = 1;
}
int main(int argc, char **argv) {
 adamic_start(argc, argv);
 crash(NULL);
 return 0;
}
`
	if buildError := native.Build(source, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	report := executeWith(test, []string{"ASAN_OPTIONS=detect_leaks=0:handle_segv=1"}, binary)
	if report.exitCode == 0 || !bytes.Contains(report.stderr, []byte("ERROR: AddressSanitizer: SEGV")) ||
		!bytes.Contains(report.stderr, []byte("#0")) || !bytes.Contains(report.stderr, []byte("crash")) {
		test.Fatalf(
			"want sanitizer SEGV report with crash stack after adamic_start: exit %d, stderr %s",
			report.exitCode,
			report.stderr,
		)
	}
	test.Logf("sanitizer report: exit %d\n%s", report.exitCode, report.stderr)
}
