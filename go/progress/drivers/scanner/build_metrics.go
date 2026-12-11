// Run this command with go run ./go/progress/drivers/scanner inside the integrated compiler checkout.
// It measures the public native.Build API after emission and runtime preparation.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/system-inc/adamic/go/compiler/compiler_job_server"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// errorUsage is a command line the measurement can't run with, which exits 2 where every other failure exits 1.
var errorUsage = errors.New("usage")

func main() {
	failed, runError := run(os.Args[1:])
	if runError != nil {
		exitCode := 1
		if errors.Is(runError, errorUsage) {
			exitCode = 2
		}
		// Ignored: the exit code already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, runError)
		os.Exit(exitCode)
	}
	if failed {
		os.Exit(1)
	}
}

// run measures native.Build on the generated C arguments name, writes the report into a new output directory and
// prints it. It answers whether a build failed, which the report records, and an error when it couldn't measure.
func run(arguments []string) (bool, error) {
	if len(arguments) != 3 {
		return false, fmt.Errorf("%w: build_metrics GENERATED_C NEW_OUTPUT_DIRECTORY JOBS", errorUsage)
	}
	var jobs int
	if _, scanError := fmt.Sscan(arguments[2], &jobs); scanError != nil || jobs < 1 {
		return false, fmt.Errorf("%w: jobs must be positive", errorUsage)
	}
	source, readError := os.ReadFile(arguments[0])
	if readError != nil {
		return false, fmt.Errorf("generated C must exist and be nonempty: %w", readError)
	}
	if len(source) == 0 {
		return false, fmt.Errorf("generated C must exist and be nonempty: %s is empty", arguments[0])
	}
	out, absolutePathError := filepath.Abs(arguments[1])
	if absolutePathError != nil {
		return false, absolutePathError
	}
	// A directory that already exists is refused, so a run never replaces earlier measurements or their cache.
	if createDirectoryError := os.Mkdir(out, 0o755); createDirectoryError != nil {
		return false, createDirectoryError
	}
	if setenvError := os.Setenv("XDG_CACHE_HOME", filepath.Join(out, "cache")); setenvError != nil {
		return false, setenvError
	}
	for _, name := range []string{"ADAMIC_NATIVE_SPLIT", "ADAMIC_GATE_UNCACHED"} {
		if unsetenvError := os.Unsetenv(name); unsetenvError != nil {
			return false, unsetenvError
		}
	}
	report := map[string]any{
		"generated_c_bytes": len(source), "generated_c_lines": strings.Count(string(source), "\n"),
		"jobs": jobs, "flags": native_runtime.Flags(native_runtime.Options{}),
		"timing_scope": "native.Build wall time, runtime prewarmed; includes splitting, preprocessing, cache checks, compilation and linking; excludes C emission and Go startup",
	}
	start := time.Now()
	if _, runtimeLibraryError := native_runtime.RuntimeLibrary(
		"",
		native_runtime.Options{},
	); runtimeLibraryError != nil {
		return false, runtimeLibraryError
	}
	report["runtime_preparation_seconds"] = time.Since(start).Seconds()
	failed := false
	for _, mode := range []string{"unsplit", "split-cold", "split-warm"} {
		binary := filepath.Join(out, mode)
		options := native_runtime.Options{Split: mode != "unsplit", Jobs: jobs}
		start := time.Now()
		buildError := native.Build(string(source), binary, options)
		row := map[string]any{"build_wall_seconds": time.Since(start).Seconds(), "binary": binary}
		if buildError != nil {
			row["error"] = buildError.Error()
			failed = true
		} else if info, statError := os.Stat(binary); statError == nil {
			row["binary_bytes"] = info.Size()
		}
		report[mode] = row
		if failed {
			break // A failed cold compile has no warm-cache measurement.
		}
	}
	data, encodeError := json.MarshalIndent(report, "", "  ")
	if encodeError != nil {
		return false, encodeError
	}
	data = append(data, '\n')
	if writeError := os.WriteFile(filepath.Join(out, "report.json"), data, 0o644); writeError != nil {
		return false, writeError
	}
	if _, printError := os.Stdout.Write(data); printError != nil {
		return false, printError
	}
	return failed, nil
}
