//go:build darwin

// Command apple times what a call into AppKit costs from Adamic, beside the same loops in Swift and
// Objective-C, and what a frame of SwiftUI costs beside Swift: go run ./go/performance/apple [-rounds 5].
// Each loop is timed as the wall time of the process at N iterations less its time at 0, so starting
// up and making the window cancel out; the runs are interleaved, and each cell is the best of the
// rounds. A counted build gives Adamic's retains, releases and allocations per iteration. State the
// machine's load with the numbers.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func main() {
	rounds := flag.Int("rounds", 5, "how many times to run each loop, keeping the best")
	flag.Parse()
	platform, resolveError := native_runtime.ResolveTarget(native_runtime.Options{})
	if resolveError != nil {
		fail(resolveError)
	}
	directory, makeDirectoryError := os.MkdirTemp("", "adamic-bench-apple-")
	if makeDirectoryError != nil {
		fail(makeDirectoryError)
	}
	defer removeDirectory(directory)

	// Each program's binaries, by implementation; counted is Adamic's counted build.
	binaries := map[string]map[string]string{}
	for _, name := range []string{"crossing", "frame"} {
		binaries[name] = map[string]string{
			"adamic":  filepath.Join(directory, name+"-adamic"),
			"counted": filepath.Join(directory, name+"-counted"),
			"swift":   filepath.Join(directory, name+"-swift"),
		}
		program, loadError := load.Load([]string{"go/performance/apple/testdata/" + name + ".a"})
		if loadError != nil {
			fail(loadError)
		}
		lowered, lowerError := lower.Lower(context.Background(), program)
		if lowerError != nil {
			fail(lowerError)
		}
		if buildAppleError := native.BuildApple(
			native.C(lowered),
			binaries[name]["adamic"],
			native_runtime.Options{},
		); buildAppleError != nil {
			fail(buildAppleError)
		}
		if buildAppleError := native.BuildApple(
			native.C(lowered),
			binaries[name]["counted"],
			native_runtime.Options{Count: true},
		); buildAppleError != nil {
			fail(buildAppleError)
		}
		command("xcrun", "swiftc", "-O", "go/performance/apple/testdata/"+name+".swift", "-o", binaries[name]["swift"])
	}
	binaries["crossing"]["objc"] = filepath.Join(directory, "crossing-objc")
	command(
		"clang",
		"--target="+platform.Target,
		"-fobjc-arc",
		"-O2",
		"go/performance/apple/testdata/crossing.m",
		"-framework",
		"AppKit",
		"-o",
		binaries["crossing"]["objc"],
	)

	// A frame's loop takes its count as its only argument; a crossing's names the loop first.
	type loop struct {
		program, name   string
		times           int
		implementations []string
	}
	loops := []loop{
		{"crossing", "scalar", 2_000_000, []string{"adamic", "swift", "objc"}},
		{"crossing", "object", 2_000_000, []string{"adamic", "swift", "objc"}},
		{"crossing", "string", 200_000, []string{"adamic", "swift", "objc"}},
		{"frame", "frame", 300, []string{"adamic", "swift"}},
	}
	arguments := func(entry loop, times int) []string {
		if entry.program == "frame" {
			return []string{fmt.Sprint(times)}
		}
		return []string{entry.name, fmt.Sprint(times)}
	}
	best := map[string]time.Duration{}
	for round := 0; round < *rounds; round++ {
		for _, entry := range loops {
			for _, implementation := range entry.implementations {
				for _, times := range []int{0, entry.times} {
					key := fmt.Sprintf("%s %s %d", implementation, entry.name, times)
					start := time.Now()
					command(binaries[entry.program][implementation], arguments(entry, times)...)
					if elapsed := time.Since(start); best[key] == 0 || elapsed < best[key] {
						best[key] = elapsed
					}
				}
			}
		}
	}
	printReport("nanoseconds per iteration (a frame's in microseconds), best of %d, interleaved\n", *rounds)
	for _, entry := range loops {
		printReport("%-7s", entry.name)
		unit := 1.0
		if entry.program == "frame" {
			unit = 1000
		}
		for _, implementation := range entry.implementations {
			full := best[fmt.Sprintf("%s %s %d", implementation, entry.name, entry.times)]
			empty := best[fmt.Sprintf("%s %s 0", implementation, entry.name)]
			printReport("  %s %9.1f", implementation, float64(full-empty)/float64(entry.times)/unit)
		}
		printReport("\n")
	}
	printReport("Adamic's counts per iteration (counted build, N less 0)\n")
	for _, entry := range loops {
		full := counts(binaries[entry.program]["counted"], arguments(entry, entry.times))
		empty := counts(binaries[entry.program]["counted"], arguments(entry, 0))
		per := func(index int) float64 { return float64(full[index]-empty[index]) / float64(entry.times) }
		printReport("%-7s  allocations %6.2f  retains %6.2f  releases %6.2f\n", entry.name, per(0), per(2), per(3))
	}
}

// counts runs a counted build and returns its allocations, frees, retains and releases.
func counts(binary string, arguments []string) [4]int {
	output, combinedOutputError := exec.Command(binary, arguments...).CombinedOutput()
	if combinedOutputError != nil {
		fail(fmt.Errorf("%s: %w\n%s", binary, combinedOutputError, output))
	}
	text := string(output)
	if at := strings.LastIndex(text, "adamic: counts:"); at >= 0 {
		text = text[at:]
	}
	var result [4]int
	var peak int
	var regions int
	if _, scanError := fmt.Sscanf(
		text,
		"adamic: counts: allocations %d frees %d retains %d releases %d peak %d regions %d",
		&result[0],
		&result[1],
		&result[2],
		&result[3],
		&peak,
		&regions,
	); scanError != nil {
		fail(fmt.Errorf("%s: no counts: %w\n%s", binary, scanError, output))
	}
	return result
}

func command(name string, arguments ...string) {
	if output, combinedOutputError := exec.Command(name, arguments...).CombinedOutput(); combinedOutputError != nil {
		fail(fmt.Errorf("%s: %w\n%s", name, combinedOutputError, output))
	}
}

// printReport writes to standard output, where the table goes, and fails the run when the write doesn't
// land: a table that never printed measured nothing anyone can read.
func printReport(format string, arguments ...any) {
	if _, printError := fmt.Printf(format, arguments...); printError != nil {
		fail(fmt.Errorf("writing the report: %w", printError))
	}
}

// removeDirectory removes the build directory once every number is printed, and says so on standard
// error when it can't: what's left then is only disk to reclaim by hand.
func removeDirectory(directory string) {
	if removeError := os.RemoveAll(directory); removeError != nil {
		if _, printError := fmt.Fprintf(
			os.Stderr,
			"go/performance/apple: removing %s: %v; remove it by hand\n",
			directory,
			removeError,
		); printError != nil {
			fail(fmt.Errorf("writing that %s was not removed: %w", directory, printError))
		}
	}
}

func fail(sourceError error) {
	// Ignored: a failed write leaves nowhere to say why, and the exit status below already says the run failed.
	fmt.Fprintln(os.Stderr, "go/performance/apple:", sourceError)
	os.Exit(1)
}
