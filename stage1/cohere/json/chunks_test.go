package json

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

type nativeChunk struct {
	start, end int
}
type chunkResult struct {
	result       run
	executeError error
}

// Opt-in calibration isolates every case under ASan, including startup. The
// observed maximum is a conservative per-case stall estimate for this box.
func calibrateNativeCases(test *testing.T, binary string, cases []textCase, answers []answer) {
	test.Helper()
	directory := test.TempDir()
	durations := make([]time.Duration, len(cases))
	failures := make([]error, len(cases))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for worker := 0; worker < min(runtime.GOMAXPROCS(0), 8); worker++ {
		workers.Add(1)
		go func(worker int) {
			defer workers.Done()
			path := filepath.Join(directory, fmt.Sprintf("single-%d.txt", worker))
			for index := range jobs {
				input, expected := protocol(cases[index:index+1], answers[index:index+1])
				if writeError := os.WriteFile(path, []byte(input), 0o644); writeError != nil {
					failures[index] = writeError
					continue
				}
				started := time.Now()
				result, executeError := executeResult([]string{"ASAN_OPTIONS=detect_leaks=0"}, binary, "--cases", path)
				durations[index] = time.Since(started)
				if executeError != nil {
					failures[index] = executeError
					continue
				}
				failures[index] = comparisonError("isolated ASan calibration", result, expected, cases[index:index+1])
			}
		}(worker)
	}
	for index := range cases {
		jobs <- index
	}
	close(jobs)
	workers.Wait()
	slowest := 0
	for index, duration := range durations {
		if failures[index] != nil {
			test.Fatalf("calibration case %d %s: %v", index, cases[index].Name, failures[index])
		}
		if duration > durations[slowest] {
			slowest = index
		}
	}
	test.Logf(
		"ASan slowest isolated case %d %s: %.3fs over %d cases; stall %.0fs gives %.1fx headroom",
		slowest,
		cases[slowest].Name,
		durations[slowest].Seconds(),
		len(cases),
		jsonGuard.Stall.Seconds(),
		jsonGuard.Stall.Seconds()/durations[slowest].Seconds(),
	)
}
