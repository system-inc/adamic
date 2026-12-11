package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

func TestCompilerWorkerMatchesSubprocess(test *testing.T) {
	test.Parallel()
	engine, prepareError := prepare(test, "testdata/mini", test.TempDir())
	if prepareError != nil {
		test.Fatal(prepareError)
	}
	worker := &compilerWorker{}
	defer worker.close()
	for _, body := range []string{
		"assertSameValue(Math.abs(-4), 4);",
		"var value = 1;",
		"const value: number = 'bad';",
		"throw new Error('fixture');",
	} {
		source := filepath.Join(test.TempDir(), "program.a")
		if writeError := os.WriteFile(source, []byte(program(body)), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		// The reference is our own compiler. Drain both streams completely, with bounded diagnostic capture, until it
		// exits or the test's teardown kills it.
		teardownContext := test_deadline.Context(test)
		command := exec.CommandContext(test.Context(), engine.adamic, "c", source)
		stdout, stderr := limitedBuffer{limit: 16 << 20}, limitedBuffer{limit: 16 << 20}
		captureToError := child_guard.CaptureTo(teardownContext, command, &stdout, &stderr)
		var exitError *exec.ExitError
		if captureToError != nil && !errors.As(captureToError, &exitError) {
			test.Fatalf("reference compiler failed: %v", captureToError)
		}
		if teardownContext.Err() != nil || stdout.exceeded || stderr.exceeded {
			test.Fatal("reference compiler killed at the test's teardown or past its output limit")
		}
		expected := execution{Stdout: stdout.String(), Stderr: stderr.String()}
		if exitError != nil {
			expected.Exit = exitError.ExitCode()
		}
		actual := worker.compile(source)
		expectedKind, expectedReason := compileClass(expected.Stderr, expected.Exit, expected.TimedOut)
		actualKind, actualReason := compileClass(actual.Stderr, actual.Exit, actual.TimedOut)
		if actual.Stdout != expected.Stdout ||
			actual.Exit != expected.Exit ||
			expectedKind != actualKind ||
			expectedReason != actualReason {
			test.Fatalf("compiler differs: actual=%+v expected=%+v", actual, expected)
		}
	}
}

func TestCompilerHangHelper(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_TEST262_HANG_HELPER") != "1" {
		return
	}
	time.Sleep(time.Hour)
	test.Fatal("the hang helper outlived its hour: the worker deadline that should have killed it never did")
}

func TestCompilerWorkerTimeout(test *testing.T) {
	test.Parallel()
	executable, executableError := os.Executable()
	if executableError != nil {
		test.Fatal(executableError)
	}
	command := exec.Command(executable, "-test.run=^TestCompilerHangHelper$")
	command.Env = append(os.Environ(), "ADAMIC_TEST262_HANG_HELPER=1")
	input, stdinPipeError := command.StdinPipe()
	if stdinPipeError != nil {
		test.Fatal(stdinPipeError)
	}
	output, stdoutPipeError := command.StdoutPipe()
	if stdoutPipeError != nil {
		test.Fatal(stdoutPipeError)
	}
	if startError := command.Start(); startError != nil {
		test.Fatal(startError)
	}
	worker := &compilerWorker{
		command: command,
		input:   input,
		output:  output,
		encoder: json.NewEncoder(input),
		decoder: json.NewDecoder(output),
		timeout: 20 * time.Millisecond,
	}
	defer worker.close()
	result := worker.compile("unused.a")
	if !result.TimedOut || result.Exit != -1 || worker.command != nil || command.ProcessState == nil {
		test.Fatalf("deadline failed to stop and reap compiler: %+v", result)
	}
}
