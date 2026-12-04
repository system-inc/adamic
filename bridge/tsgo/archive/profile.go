package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"time"
)

// Optional process-wide profiling starts after load and stops at the last release.
// It never changes fact bytes. CPU samples include native leaf PCs and Go GC.
var profile struct {
	file           *os.File
	before         runtime.MemStats
	inspect, parts time.Duration
}

// startProfile returns why the profile named by ADAMIC_TSGO_PROFILE could not start, which the checker's create
// reports as its failure.
func startProfile() error {
	path := os.Getenv("ADAMIC_TSGO_PROFILE")
	if path == "" || profile.file != nil {
		return nil
	}
	file, createError := os.Create(path)
	if createError != nil {
		return createError
	}
	runtime.ReadMemStats(&profile.before)
	if startCpuProfileError := pprof.StartCPUProfile(file); startCpuProfileError != nil {
		return errors.Join(startCpuProfileError, file.Close())
	}
	profile.file = file
	return nil
}
func queryStarted() time.Time {
	if profile.file == nil {
		return time.Time{}
	}
	return time.Now()
}
func queryFinished(start time.Time, parts bool) {
	if start.IsZero() {
		return
	}
	if parts {
		profile.parts += time.Since(start)
	} else {
		profile.inspect += time.Since(start)
	}
}
func stopProfile() {
	if profile.file == nil {
		return
	}
	pprof.StopCPUProfile()
	closeError := profile.file.Close()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if closeError != nil {
		// Ignored: the profile is a diagnostic the checker's answers never read, and stderr is the only place left
		// to say its file did not close whole.
		fmt.Fprintf(os.Stderr, "tsgo_go_profile: closing %s: %v\n", profile.file.Name(), closeError)
	}
	// Ignored: the line is a diagnostic the checker's answers never read, and stderr is the only place it goes.
	fmt.Fprintf(
		os.Stderr,
		"tsgo_go_profile: inspect_ns=%d parts_ns=%d allocated_bytes=%d allocated_objects=%d collections=%d\n",
		profile.inspect.Nanoseconds(),
		profile.parts.Nanoseconds(),
		after.TotalAlloc-profile.before.TotalAlloc,
		after.Mallocs-profile.before.Mallocs,
		after.NumGC-profile.before.NumGC,
	)
	profile.file = nil
	profile.inspect = 0
	profile.parts = 0
}
