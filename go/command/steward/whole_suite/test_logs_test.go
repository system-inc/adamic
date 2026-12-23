package whole_suite

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// binaryStandIn is a test binary's stand-in, which says its pid, the directory it runs in and its arguments, and exits
// with 7.
const binaryStandIn = "#!/bin/sh\necho \"$$ $PWD $*\"\nexit 7\n"

// laidWrapper lays the wrapper as the step does and holds its file to testLogWrapper. A test hands bash that text, with
// the file's name as its $0, in a call of its own rather than through a helper's parameters: the build floor reads a
// constant script and can't read a file's.
func laidWrapper(test *testing.T) testLogs {
	test.Helper()
	logs, layError := layTestLogs(test.TempDir())
	if layError != nil {
		test.Fatal(layError)
	}
	laid, readError := os.ReadFile(logs.wrapper)
	if readError != nil || string(laid) != testLogWrapper {
		test.Fatalf("the wrapper laid is %q (%v), want testLogWrapper", laid, readError)
	}
	return logs
}

// The wrapper becomes the test binary: the binary runs in its package's directory with its log's flag before the
// arguments go gave it, under the pid the wrapper was started with, and its exit is the wrapper's. A binary that can't
// be started yet, as one still held open for writing can't, is asked again until it can; here it isn't there until the
// wrapper has said it couldn't start it. Mutants: the wrapper running the binary as a child (the pids differ); the
// log's flag left out; one attempt alone (the binary never runs).
func TestTheTestLogWrapperBecomesTheTestBinary(test *testing.T) {
	test.Parallel()
	tree, resolveError := filepath.EvalSymlinks(test.TempDir())
	if resolveError != nil {
		test.Fatal(resolveError)
	}
	logs := laidWrapper(test)
	directory := filepath.Join(tree, "go", "library")
	if makeError := os.MkdirAll(directory, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	binary := filepath.Join(test.TempDir(), "library.test")
	ready := binary + ".ready"
	if writeError := child_guard.WriteProgram(ready, []byte(binaryStandIn)); writeError != nil {
		test.Fatal(writeError)
	}
	command := toolchain.Command("bash", "-c", testLogWrapper, logs.wrapper, logs.folder, tree, binary,
		"-test.paniconexit0", "-test.v")
	if command.Err != nil {
		test.Fatal(command.Err)
	}
	command.Dir = directory
	var said strings.Builder
	command.Stdout = &said
	refusals, pipeError := command.StderrPipe()
	if pipeError != nil {
		test.Fatal(pipeError)
	}
	if startError := command.Start(); startError != nil {
		test.Fatal(startError)
	}
	refusal := bufio.NewScanner(refusals)
	if !refusal.Scan() {
		test.Error("the wrapper said nothing of a binary that isn't there")
	}
	if renameError := os.Rename(ready, binary); renameError != nil {
		test.Error(renameError)
	}
	for refusal.Scan() {
		// Read to its end, so the wrapper never waits on a full pipe.
	}
	if refusalError := refusal.Err(); refusalError != nil {
		test.Error(refusalError)
	}
	// Ignored: the exit code is read below, and the stand-in's is never 0.
	_ = command.Wait()
	log := filepath.Join(logs.folder, "go", "library", audit_reads.TestLogName)
	want := fmt.Sprintf("%d %s -test.testlogfile=%s -test.paniconexit0 -test.v\n", command.Process.Pid, directory, log)
	if said.String() != want || command.ProcessState.ExitCode() != 7 {
		test.Errorf("the binary said %q and the wrapper exited %d, want %q and the binary's own 7", said.String(),
			command.ProcessState.ExitCode(), want)
	}
	if _, statError := os.Stat(filepath.Dir(log)); statError != nil {
		test.Errorf("the log's directory isn't there for the binary to write in: %v", statError)
	}
}

// A binary that never starts fails its package aloud: the wrapper asks ten times, says so and exits 126. One run
// outside the tree is refused at once, since its log would be no package's. Mutant: the wrapper ending 0 once its
// attempts run out.
func TestTheTestLogWrapperFailsAloud(test *testing.T) {
	test.Parallel()
	tree, resolveError := filepath.EvalSymlinks(test.TempDir())
	if resolveError != nil {
		test.Fatal(resolveError)
	}
	logs := laidWrapper(test)
	outside, outsideError := filepath.EvalSymlinks(test.TempDir())
	if outsideError != nil {
		test.Fatal(outsideError)
	}
	for _, row := range []struct {
		directory string
		exit      int
		says      string
	}{
		{tree, 126, "couldn't be started in 10 attempts, so its package didn't run"},
		{outside, 125, "outside the tree " + tree},
	} {
		command := toolchain.Command("bash", "-c", testLogWrapper, logs.wrapper, logs.folder, tree,
			filepath.Join(tree, "missing.test"))
		if command.Err != nil {
			test.Fatal(command.Err)
		}
		command.Dir = row.directory
		// Ignored: the exit code is read below, and is never 0.
		said, _ := command.CombinedOutput()
		if command.ProcessState.ExitCode() != row.exit || !strings.Contains(string(said), row.says) {
			test.Errorf("in %s the wrapper exited %s and said %q, want %d and %q", row.directory,
				strconv.Itoa(command.ProcessState.ExitCode()), said, row.exit, row.says)
		}
	}
}
