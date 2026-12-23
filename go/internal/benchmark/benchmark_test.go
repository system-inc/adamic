package benchmark

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// hangLimit ends a program that never ends. No measurement here is judged against it: a machine running every package
// at once can take many seconds to start one that finishes in milliseconds.
const hangLimit = 5 * time.Minute

// megabytes is a peak as the tests' messages print it.
func megabytes(bytes int64) string {
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
}

// On Linux, exec folds the starting process's high-water resident set into the program's peak, so a program started
// directly read at least the measuring process's own (J-wme5jp2). Through the reaper, a program that only prints reads
// its own few megabytes while this process holds 256 MB. Started directly, the same program reads the 256 MB, which
// pins the fold itself: if the kernel ever stops it, this says so, and the reaper can go.
// Not parallel: what it reads depends on what this process holds.
func TestPeakIsTheProgramsOwn(test *testing.T) {
	if runtime.GOOS != "linux" {
		test.Skip(
			"the reaper is built and run on Linux only, where exec carries the starting process's peak into the program",
		)
	}
	if _, lookPathError := exec.LookPath("clang"); lookPathError != nil {
		test.Skip("no clang on PATH to build go/internal/benchmark/reaper/reaper.c")
	}
	built, buildReaperError := BuildReaper(test.TempDir())
	if buildReaperError != nil {
		test.Fatal(buildReaperError)
	}
	held := make([]byte, 256<<20)
	for index := 0; index < len(held); index += 4096 {
		held[index] = 1
	}
	// Not parallel: each run's peak is read against the 256 MB this process holds in held until the test's last line,
	// which a parallel subtest would run after.
	test.Run("ThroughTheReaper", func(test *testing.T) {
		result := Run(built, []string{"/bin/echo", "hi"}, "", hangLimit, Environment())
		if result.Failure != "" {
			test.Fatalf("/bin/echo through the reaper: %s", result.Failure)
		}
		if result.Peak >= 10<<20 {
			test.Fatalf(
				"through the reaper, /bin/echo's peak read %s while this process held 256 MB; want under 10 MB, its own",
				megabytes(result.Peak),
			)
		}
		test.Logf("through the reaper, /bin/echo's peak read %s while this process held 256 MB", megabytes(result.Peak))
	})
	// Not parallel: each run's peak is read against the 256 MB this process holds in held until the test's last line,
	// which a parallel subtest would run after.
	test.Run("Directly", func(test *testing.T) {
		result := Run("", []string{"/bin/echo", "hi"}, "", hangLimit, Environment())
		if result.Failure != "" {
			test.Fatalf("/bin/echo started directly: %s", result.Failure)
		}
		if result.Peak <= 200<<20 {
			test.Fatalf(
				"started directly, /bin/echo's peak read %s while this process held 256 MB; want over 200 MB. Linux's exec no longer carries the starting process's peak into the program, so go/internal/benchmark/reaper/reaper.c cures nothing and can go",
				megabytes(result.Peak),
			)
		}
		test.Logf(
			"started directly, /bin/echo's peak read %s while this process held 256 MB, the fold the reaper cures",
			megabytes(result.Peak),
		)
	})
	runtime.KeepAlive(held)
}

// The reaper's line reads as the program's user and system time and its peak in bytes; a line missing, cut short, with
// a word or a negative in it, or without its newline is an error, never a zero. Mutants: the peak left in kilobytes;
// the system time dropped, or read from the user field; the newline not required, so a line the reaper never finished
// reads as numbers.
func TestReapedReadsTheReapersLine(test *testing.T) {
	test.Parallel()
	user, system, peak, reapedError := reaped("1250000 30000 2048\n")
	if reapedError != nil || user != 1250*time.Millisecond || system != 30*time.Millisecond || peak != 2048*1024 {
		test.Fatalf("read user %s, system %s, peak %d, %v; want 1.25s, 30ms and 2 MiB", user, system, peak, reapedError)
	}
	for _, malformed := range []string{
		"",
		"1250000 30000\n",
		"1250000 30000 2048",
		"1250000 soon 2048\n",
		"1250000 30000 -1\n",
		"1 2 3 4\n",
	} {
		if _, _, _, reapedError := reaped(malformed); reapedError == nil {
			test.Errorf("%q read without an error", malformed)
		}
	}
}

// A large output is kept as its first line, its length and its sha256, so two runs that printed the same bytes still
// compare equal, one byte apart compares unequal, and nothing near the output's size is held per run.
func TestALargeOutputIsKeptAsItsDigest(test *testing.T) {
	test.Parallel()
	large := []byte("first line\n" + strings.Repeat("x", outputKeptWhole))
	other := slices.Clone(large)
	other[len(other)-1] = 'y'
	if keptOutput(large) != keptOutput(slices.Clone(large)) {
		test.Fatal("the same large output kept two different ways")
	}
	if keptOutput(large) == keptOutput(other) {
		test.Fatal("two large outputs one byte apart kept the same way")
	}
	if kept := keptOutput(large); len(kept) > 200 || firstLine(kept) != "first line" {
		test.Fatalf(
			"a large output kept as %d bytes with first line %q; want a short digest under its own first line",
			len(kept),
			firstLine(kept),
		)
	}
	if small := "42\n"; keptOutput([]byte(small)) != small {
		test.Fatalf("a small output kept as %q; want it whole", keptOutput([]byte(small)))
	}
}

// A run with an input reads that file on its standard input, as the Benchmarks Game hands a program its input, and one
// whose input isn't there is a failure naming it, never a run reading nothing. Mutants: the input left off standard
// input, and cat prints nothing; a missing input started anyway.
func TestARunReadsItsInputOnStandardInput(test *testing.T) {
	test.Parallel()
	input := filepath.Join(test.TempDir(), "input.txt")
	if writeError := os.WriteFile(input, []byte(">ONE Homo sapiens alu\nGGCCGGGCGCGG\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	result := Run("", []string{"/bin/cat"}, input, hangLimit, Environment())
	if result.Failure != "" || result.Stdout != ">ONE Homo sapiens alu\nGGCCGGGCGCGG\n" {
		test.Fatalf("cat with an input printed %q, failure %q; want the input back", result.Stdout, result.Failure)
	}
	missing := Run(
		"",
		[]string{"/bin/cat"},
		filepath.Join(test.TempDir(), "missing.txt"),
		hangLimit,
		Environment(),
	)
	if !strings.HasPrefix(missing.Failure, "its input can't be opened: ") {
		test.Fatalf("cat with a missing input read as %+v; want its input named as the failure", missing)
	}
}
