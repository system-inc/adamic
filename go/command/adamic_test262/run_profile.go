package main

import (
	"encoding/json"
	"os"
	"sort"
	"sync"
	"time"
)

// Profiling is opt in and written separately from verdicts and ordered progress.
// Offsets share a monotonic origin, so overlapping workers can be inspected directly.
type runProfile struct {
	origin  time.Time
	mutex   sync.Mutex
	Tests   []*testProfile `json:"tests"`
	Prepare []phaseProfile `json:"prepare"`
}

func (profile *runProfile) offset() float64 { return time.Since(profile.origin).Seconds() }

func (profile *runProfile) preparing(stage string) func() {
	if profile == nil {
		return func() {
			// Profiling is off, so no phase began and there is none to record.
		}
	}
	start := profile.offset()
	return func() {
		profile.Prepare = append(profile.Prepare, phaseProfile{Stage: stage, Start: start, End: profile.offset()})
	}
}

func (profile *runProfile) begin(path string, worker int) *testProfile {
	if profile == nil {
		return nil
	}
	return &testProfile{Path: path, Worker: worker, Start: profile.offset(), owner: profile}
}

func (profile *runProfile) write(path string) error {
	sort.Slice(
		profile.Tests,
		func(left, right int) bool { return profile.Tests[left].Path < profile.Tests[right].Path },
	)
	data, encodeError := json.MarshalIndent(profile, "", "  ")
	if encodeError != nil {
		return encodeError
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}
