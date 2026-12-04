//go:build stage3_split_metrics

// Build already emitted C, timing native.Build separately from checking and lowering.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	_ "github.com/system-inc/adamic/internal/compiler_job_server"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

func main() {
	built, metricsError := metrics(os.Args)
	if metricsError != nil {
		// Ignored: exit 2 already reports the failure, as the panic it replaces did, and stderr is the only place
		// left to say why.
		fmt.Fprintln(os.Stderr, "build-metrics: "+metricsError.Error())
		os.Exit(2)
	}
	if !built {
		os.Exit(1)
	}
}

// metrics builds the C at arguments[1] into arguments[2] and writes the build's report to arguments[5], saying whether
// the build succeeded. arguments is the command line as os.Args holds it, its program name first.
func metrics(arguments []string) (bool, error) {
	if len(arguments) != 6 {
		return false, fmt.Errorf("usage: build-metrics C OUTPUT MODE JOBS REPORT")
	}
	source, readError := os.ReadFile(arguments[1])
	if readError != nil {
		return false, fmt.Errorf("reading %s: %w", arguments[1], readError)
	}
	jobs, parseError := strconv.Atoi(arguments[4])
	if parseError != nil {
		return false, fmt.Errorf("reading the job count: %w", parseError)
	}
	options := native_runtime.Options{Split: arguments[3] != "unsplit", Jobs: jobs}
	started := time.Now()
	buildError := native.Build(string(source), arguments[2], options)
	result := map[string]any{
		"mode":                      arguments[3],
		"jobs":                      jobs,
		"native_build_wall_seconds": time.Since(started).Seconds(),
		"timing_scope":              "native.Build only: runtime preparation, splitting, preprocessing, object cache, clang compilation and linking; excludes checking, lowering and C emission",
		"flags":                     native_runtime.Flags(options),
	}
	if buildError != nil {
		result["error"] = buildError.Error()
	} else {
		stat, statError := os.Stat(arguments[2])
		if statError != nil {
			return false, fmt.Errorf("reading the built binary: %w", statError)
		}
		result["binary_bytes"] = stat.Size()
	}
	data, marshalError := json.MarshalIndent(result, "", "  ")
	if marshalError != nil {
		return false, fmt.Errorf("encoding the report: %w", marshalError)
	}
	if writeError := os.WriteFile(arguments[5], append(data, '\n'), 0o644); writeError != nil {
		return false, fmt.Errorf("writing %s: %w", arguments[5], writeError)
	}
	return buildError == nil, nil
}
