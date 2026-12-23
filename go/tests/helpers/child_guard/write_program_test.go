package child_guard

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// A program WriteProgram wrote runs at once while the rest of the process starts children without a stop. The program
// is a megabyte, nearly all of it a comment the shell never reaches, so the write is long enough for many children to
// be started during it. Mutant: the lock not taken, and a run finds its program busy.
func TestAWrittenProgramRunsWhileChildrenStart(test *testing.T) {
	test.Parallel()
	// The children are this test binary with no test selected, so they need no host tool.
	self, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	startContext, cancel := context.WithCancel(test_deadline.Context(test))
	var starters sync.WaitGroup
	failures := make(chan error, 8)
	for range cap(failures) {
		starters.Go(func() {
			for startContext.Err() == nil {
				if runError := exec.CommandContext(startContext, self, "-test.run=^$").Run(); runError != nil &&
					startContext.Err() == nil {
					failures <- runError
					return
				}
			}
		})
	}
	defer func() { cancel(); starters.Wait() }()
	program := append([]byte("#!/bin/sh\necho ran\nexit\n#"), bytes.Repeat([]byte("x"), 1<<20)...)
	directory := test.TempDir()
	for index := range 200 {
		path := filepath.Join(directory, "program")
		if writeError := WriteProgram(path, program); writeError != nil {
			test.Fatal(writeError)
		}
		output, runError := exec.CommandContext(startContext, path).Output()
		if runError != nil || string(output) != "ran\n" {
			test.Fatalf("program %d, run as soon as it was written, printed %q: %v", index, output, runError)
		}
	}
	cancel()
	starters.Wait()
	close(failures)
	for startError := range failures {
		test.Errorf("a child started beside the writes failed: %v", startError)
	}
}
