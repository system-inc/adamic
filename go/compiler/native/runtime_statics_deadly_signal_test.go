package native

import (
	"os"
	"os/exec"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// A protection mutant takes out a lock, and the racing threads can fault on what the lock guarded
// before ThreadSanitizer reports the race. staticsMutantDeadlySignal counts that fault as the plant
// caught only when ThreadSanitizer's summary places it in the mutated file.
func TestStaticsMutantDeadlySignalPlacesTheFault(test *testing.T) {
	test.Parallel()
	weakFault := strings.Join([]string{
		"ThreadSanitizer:DEADLYSIGNAL",
		"==4242==ERROR: ThreadSanitizer: SEGV on unknown address 0x000000000038 (pc 0x55d1 bp 0x7f00 sp 0x7f00 T4243)",
		"==4242==The signal is caused by a READ memory access.",
		"    #0 find /run/loom-scratch/statics/weak.c:64:21 (heap_weak+0xe1d2a)",
		"    #1 handle_of /run/loom-scratch/statics/weak.c:140:30 (heap_weak+0xe1f00)",
		"SUMMARY: ThreadSanitizer: SEGV /run/loom-scratch/statics/weak.c:64:21 in find",
		"==4242==ABORTING",
	}, "\n")
	for _, check := range []struct {
		name, output, mutated string
		caught                bool
	}{
		{"fault in the mutated file", weakFault, "weak.c", true},
		{"relative location", "SUMMARY: ThreadSanitizer: SEGV weak.c:64:21 in find", "weak.c", true},
		{"bus error in the mutated file", "SUMMARY: ThreadSanitizer: BUS /tmp/weak.c:9:1 in find", "weak.c", true},
		{"fault in another runtime file", weakFault, "heap.c", false},
		{
			"a file whose name ends in the mutated one",
			"SUMMARY: ThreadSanitizer: SEGV /tmp/heap_weak.c:12:3 in main",
			"weak.c",
			false,
		},
		{"unsymbolized fault", "SUMMARY: ThreadSanitizer: SEGV (heap_weak+0xe1d2a)", "weak.c", false},
		{"the fixture's own abort", "SUMMARY: ThreadSanitizer: ABRT /tmp/weak.c:64:21 in find", "weak.c", false},
		{
			"no summary",
			"==4242==ERROR: ThreadSanitizer: SEGV on unknown address 0x38\n    #0 find /tmp/weak.c:64:21",
			"weak.c",
			false,
		},
	} {
		if got := staticsMutantDeadlySignal(check.output, check.mutated); got != check.caught {
			test.Errorf("%s: staticsMutantDeadlySignal = %t, want %t", check.name, got, check.caught)
		}
	}
}

// The crash path forced: weak.c's find faults on every call with its lock still taken, so the run
// stops on a deadly signal inside weak.c and on no race. ThreadSanitizer's own summary of that real
// fault must read as caught for weak.c and as not caught for any other file, and staticsRaceRun must
// accept it as weak.c's mutant caught.
func TestStaticsMutantDeadlySignalForcedFault(test *testing.T) {
	test.Parallel()
	if goruntime.GOOS != "linux" {
		test.Skip("runtime static race proofs require Linux ThreadSanitizer")
	}
	library, root := staticsRaceLibrary(
		test,
		"weak.c",
		"static uintptr_t *find(const void *target) {\n\tif (table_capacity == 0) {",
		"static uintptr_t *find(const void *target) {\n"+
			"\tif (*(volatile const size_t *)0x38 == 0) {\n\t\treturn NULL;\n\t}\n"+
			"\tif (table_capacity == 0) {",
	)
	binary := staticsRaceFixture(test, root, library, "heap_weak")
	command := exec.CommandContext(test.Context(), binary)
	command.Env = append(os.Environ(), "ADAMIC_THREADS=4", "TSAN_OPTIONS=halt_on_error=1")
	teardownContext := test_deadline.Context(test)
	stdout, stderr, captureError := child_guard.Capture(teardownContext, command)
	output := string(stdout) + string(stderr)
	if teardownContext.Err() != nil || captureError == nil {
		test.Fatalf("the forced fault didn't stop the run: %v\n%s", captureError, output)
	}
	if strings.Contains(output, "WARNING: ThreadSanitizer: data race") {
		test.Fatalf("the forced fault ran with its lock, yet reported a race:\n%s", output)
	}
	if !staticsMutantDeadlySignal(output, "weak.c") {
		test.Fatalf("the forced fault in weak.c's find wasn't read as inside weak.c:\n%s", output)
	}
	if staticsMutantDeadlySignal(output, "heap.c") {
		test.Fatalf("the forced fault in weak.c's find was read as inside heap.c:\n%s", output)
	}
	staticsRaceRun(test, binary, "weak.c")
}
