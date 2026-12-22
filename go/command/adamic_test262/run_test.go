package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Not parallel: changes `runtime.GOMAXPROCS` and saturates all CPUs in the saturated subtest.
func TestProgramCpuDeadline(test *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		test.Skip("CPU limits require Linux or macOS")
	}
	// clock() measures this child's CPU time, independent of scheduling delays.
	directory := test.TempDir()
	source := filepath.Join(directory, "cpu.c")
	binary := filepath.Join(directory, "cpu")
	if writeError := os.WriteFile(source, []byte(`#include <stdio.h>
#include <time.h>
int main(int argc, char **argv) {
    clock_t start = clock();
    for (;;) {
        if (argc > 1 && clock() - start >= CLOCKS_PER_SEC) {
            puts("completed");
            return 0;
        }
    }
}
`), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	// For the build's triple, as every native compile names it (#5xsd2ha).
	target, resolveTargetError := native_runtime.ResolveTarget(native_runtime.Options{})
	if resolveTargetError != nil {
		test.Fatal(resolveTargetError)
	}
	if output, combinedOutputError := toolchain.Command(
		"clang",
		"--target="+target.Target,
		"-O2",
		"-o",
		binary,
		source,
	).CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("build CPU helper: %v\n%s", combinedOutputError, output)
	}
	test.Run("spin", func(test *testing.T) {
		test.Parallel()
		// CpuLimited is the claim: the one CPU second limit, not runCommand's two-minute wall backstop, ended the
		// child, however long a loaded box took to give it that second. A child starved to the backstop is past the
		// unit's 60 s budget first.
		result := runProgram(time.Second, nil, binary)
		if !result.TimedOut || !result.CpuLimited || result.Exit != -1 || result.Signal != "" {
			test.Fatalf("spinning child: %+v, want the CPU limit to end it: TimedOut and CpuLimited, Exit -1", result)
		}
	})
	// Not parallel: changes `runtime.GOMAXPROCS` and saturates all the unit's CPUs (`GOMAXPROCS`, never the host's
	// cores, so a runner's unit saturates its own share and not 128 threads' worth of a 64-core box).
	test.Run("saturated", func(test *testing.T) {
		processors := runtime.GOMAXPROCS(0)
		previous := runtime.GOMAXPROCS(2 * processors)
		defer runtime.GOMAXPROCS(previous)
		var stop atomic.Bool
		var ready sync.WaitGroup
		var workers sync.WaitGroup
		for range 2 * processors {
			ready.Add(1)
			workers.Go(func() {
				ready.Done()
				for !stop.Load() {
				}
			})
		}
		defer func() { stop.Store(true); workers.Wait() }()
		ready.Wait()
		const budget = 2 * time.Second
		start := time.Now()
		result := runProgram(budget, nil, binary, "one-second")
		elapsed := time.Since(start)
		if result.TimedOut || result.Exit != 0 || result.Stdout != "completed\n" {
			test.Fatalf("1 CPU second under load: %+v after %s; want successful completion", result, elapsed)
		}
		// Whether the load stretched wall time past the budget depends on the box (about 1 run in 10
		// it doesn't), so it's reported, not asserted: the assertion is that CPU, not wall time,
		// decided the verdict, which holds either way.
		test.Logf(
			"1 CPU second completed in %s with a %s CPU budget (wall past the budget: %t)",
			elapsed,
			budget,
			elapsed > budget,
		)
	})
}

func TestRunFilterAttemptLimit(test *testing.T) {
	test.Parallel()
	// This lists the whole folder, so a file added or removed there moves the key.
	// Reads paths: go/command/adamic_test262/testdata/mini/test/*
	// Reads: go/compiler/lower/*.go
	engine, prepareModeError := prepareMode("../../..", "testdata/mini", test.TempDir(), nil, nil, true)
	if prepareModeError != nil {
		test.Fatal(prepareModeError)
	}
	engine.cache = &resultCache{directory: test.TempDir()}
	engine.log = io.Discard
	for _, jobs := range []int{1, 4} {
		engine.jobs = jobs
		report, runFilterError := engine.runFilter("", 1, false)
		if runFilterError != nil {
			test.Fatal(runFilterError)
		}
		attempted := report.Pass + report.Fail + report.Refused + report.Crashed
		if report.Total != 5 || report.Skipped != 1 || report.Unrun != 3 || attempted != 1 {
			test.Fatalf("jobs=%d: total=%d skipped=%d unrun=%d attempted=%d; want 5, 1, 3, 1",
				jobs, report.Total, report.Skipped, report.Unrun, attempted)
		}
	}
}
