package main

import (
	"runtime"
	"testing"
	"time"
)

// hangLimit ends a command that never ends on its own. Nothing measures a command against it: a machine running every
// package at once can take many seconds to start one that finishes in milliseconds.
const hangLimit = 5 * time.Minute

func TestRunProgramFractionalCpuBudget(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		test.Skip("CPU limits require Linux or macOS")
	}
	// Observe the child's inherited limit directly, without relying on wall time
	// or spending CPU to distinguish the one-second and two-second limits.
	got := runProgram(1500*time.Millisecond, nil, "/bin/sh", "-c", "ulimit -S -t")
	want := execution{Stdout: "2\n"}
	if got != want {
		test.Fatalf("1500ms CPU budget: got %+v, want %+v (round up to two seconds)", got, want)
	}
}

func TestRunCommandExactCaptureCapacity(test *testing.T) {
	test.Parallel()
	// Each command is written in its own call, which is how the build floor reads what a shell runs.
	for _, testCase := range []struct {
		name string
		run  func() execution
		want execution
	}{
		{
			"stdout",
			func() execution { return runCommandWithLimit(hangLimit, nil, 3, "/bin/sh", "-c", "printf abc") },
			execution{Stdout: "abc"},
		},
		{
			"stderr",
			func() execution { return runCommandWithLimit(hangLimit, nil, 3, "/bin/sh", "-c", "printf abc >&2") },
			execution{Stderr: "abc"},
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			if got := testCase.run(); got != testCase.want {
				test.Fatalf("exact capture capacity: got %+v, want %+v", got, testCase.want)
			}
		})
	}
}

func TestRunCommandCaptureLimit(test *testing.T) {
	test.Parallel()
	for _, one := range []struct {
		name string
		run  func() execution
		want execution
	}{
		{
			"stdout",
			func() execution { return runCommandWithLimit(hangLimit, nil, 3, "/bin/sh", "-c", "printf abcd") },
			execution{Stdout: "abc", Stderr: "command output exceeded capture limit\n", Exit: -1},
		},
		{
			"stderr",
			func() execution { return runCommandWithLimit(hangLimit, nil, 3, "/bin/sh", "-c", "printf abcd >&2") },
			execution{Stderr: "command output exceeded capture limit\n", Exit: -1},
		},
	} {
		test.Run(one.name, func(test *testing.T) {
			test.Parallel()
			if got := one.run(); got != one.want {
				test.Fatalf("capture overflow: got %+v, want %+v", got, one.want)
			}
		})
	}
}
