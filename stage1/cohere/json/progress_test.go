package json

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/child_guard"
)

// jsonGuard is json's one policy for every child it runs: child_guard's 30-minute first output and
// 60-minute ceiling, and a 5-minute stall, json's proven policy before child_guard. The slowest isolated
// ASan case takes about 24 s on an idle 5-core box and about 4x that under load, so the 2-minute
// default would leave 1.25x headroom on a loaded gate box.
var jsonGuard = child_guard.Options{Stall: 5 * time.Minute}

func TestProgressGuard(test *testing.T) {
	test.Parallel()
	// Each case leaves only the window it tests able to fire (the others an hour), and a talking child's
	// gaps are a small fraction of its windows, so load can't decide a verdict: at load 827 on Cloud a
	// 200 ms stall window killed the talking child (Oct 8, 293f6c9d).
	never := time.Hour
	for _, fixture := range []struct {
		name, source, message string
		policy                child_guard.Options
	}{
		{
			"never prints",
			"exec sleep 600",
			"stalled: no first output",
			child_guard.Options{FirstOutput: 5 * time.Second, Stall: never, Ceiling: never},
		},
		{
			"never returns",
			"printf ready; exec sleep 600",
			"stalled: no output",
			child_guard.Options{FirstOutput: never, Stall: 5 * time.Second, Ceiling: never},
		},
	} {
		test.Run(fixture.name, func(test *testing.T) {
			test.Parallel()
			command := exec.Command("sh", "-c", fixture.source)
			_, combinedOutputError := child_guard.CombinedOutput(command, fixture.policy)
			if combinedOutputError == nil ||
				!strings.Contains(combinedOutputError.Error(), fixture.message) ||
				!strings.Contains(combinedOutputError.Error(), "sh") {
				test.Fatalf("guard failed by name: %v", combinedOutputError)
			}
			test.Logf("caught %s: %v", fixture.name, combinedOutputError)
		})
	}
	// Talking for 4 s against a 3 s first-output window and a 60 s stall window: the first-output window
	// must stop counting once the child talks.
	talking := child_guard.Options{FirstOutput: 3 * time.Second, Stall: time.Minute, Ceiling: never}
	test.Run("progress outlasts startup", func(test *testing.T) {
		test.Parallel()
		command := exec.Command("sh", "-c", "for i in 1 2 3 4 5 6 7 8; do printf x; sleep 0.5; done")
		output, combinedOutputError := child_guard.CombinedOutput(command, talking)
		if combinedOutputError != nil || string(output) != "xxxxxxxx" {
			test.Fatalf("progress was killed: %q %v", output, combinedOutputError)
		}
	})
	test.Run("stderr is progress", func(test *testing.T) {
		test.Parallel()
		command := exec.Command("sh", "-c", "for i in 1 2 3 4 5 6 7 8; do printf x >&2; sleep 0.5; done")
		output, combinedOutputError := child_guard.CombinedOutput(command, talking)
		if combinedOutputError != nil || string(output) != "xxxxxxxx" {
			test.Fatalf("stderr progress was killed: %q %v", output, combinedOutputError)
		}
	})
	test.Run("overall backstop", func(test *testing.T) {
		test.Parallel()
		command := exec.Command("sh", "-c", "while :; do printf x; sleep 0.05; done")
		_, combinedOutputError := child_guard.CombinedOutput(
			command,
			child_guard.Options{FirstOutput: never, Stall: never, Ceiling: time.Second},
		)
		if combinedOutputError == nil || !strings.Contains(combinedOutputError.Error(), "ceiling:") {
			test.Fatalf("backstop survived: %v", combinedOutputError)
		}
	})
}
