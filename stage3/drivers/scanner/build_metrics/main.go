// Run this command with go run ./stage3/drivers/scanner/build_metrics inside the integrated compiler checkout.
// It measures the public native.Build API after emission and runtime preparation.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/system-inc/adamic/internal/ccjobserver"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: build_metrics GENERATED_C NEW_OUTPUT_DIRECTORY JOBS")
		os.Exit(2)
	}
	var jobs int
	if _, scanError := fmt.Sscan(os.Args[3], &jobs); scanError != nil || jobs < 1 {
		fmt.Fprintln(os.Stderr, "jobs must be positive")
		os.Exit(2)
	}
	source, readError := os.ReadFile(os.Args[1])
	if readError != nil || len(source) == 0 {
		fmt.Fprintln(os.Stderr, "generated C must exist and be nonempty:", readError)
		os.Exit(1)
	}
	out, absolutePathError := filepath.Abs(os.Args[2])
	if absolutePathError != nil {
		panic(absolutePathError)
	}
	if createDirectoryError := os.Mkdir(out, 0o755); createDirectoryError != nil {
		panic(createDirectoryError) // Never replace earlier measurements or their cache.
	}
	if setenvError := os.Setenv("XDG_CACHE_HOME", filepath.Join(out, "cache")); setenvError != nil {
		panic(setenvError)
	}
	os.Unsetenv("ADAMIC_NATIVE_SPLIT")
	os.Unsetenv("ADAMIC_GATE_UNCACHED")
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
		panic(runtimeLibraryError)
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
		panic(encodeError)
	}
	data = append(data, '\n')
	if writeError := os.WriteFile(filepath.Join(out, "report.json"), data, 0o644); writeError != nil {
		panic(writeError)
	}
	fmt.Print(string(data))
	if failed {
		os.Exit(1)
	}
}
