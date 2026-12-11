// Commands handed to child_guard. This package sits under adamic's path so it may import go/tests/helpers/child_guard.
package childguardcalls

import (
	"context"
	"os"
	"os/exec"
	"time"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	elsewhere "lookalike/child_guard"
)

// child_guard.Run wraps every output in a writer of its own, so exec copies through pipes whatever the outputs are.
func handedToRun() {
	command := exec.Command("sh")
	command.WaitDelay = time.Second // want `exec\.Cmd\.WaitDelay with buffered output`
	command.Stdout = os.Stdout
	_ = child_guard.Run(command, child_guard.Options{})
}

// child_guard.CombinedOutput gives the command a bytes.Buffer: the stage 1 oracles' shape.
func handedToCombinedOutput(ctx context.Context) ([]byte, error) {
	command := exec.CommandContext(ctx, "sh")
	command.WaitDelay = time.Second // want `exec\.Cmd\.WaitDelay with buffered output`
	return child_guard.CombinedOutput(command, child_guard.Options{Unbounded: true})
}

func literalHandedToRun() {
	_ = child_guard.Run(&exec.Cmd{Path: "/bin/true", WaitDelay: time.Second}, child_guard.Options{}) // want `exec\.Cmd\.WaitDelay with buffered output`
}

// child_guard.Capture gives the command *os.File pipes, so exec copies nothing and WaitDelay only bounds the wait.
func handedToCapture(ctx context.Context) ([]byte, []byte, error) {
	command := exec.CommandContext(ctx, "sh")
	command.WaitDelay = time.Second
	return child_guard.Capture(ctx, command)
}

// The rule knows child_guard by its package path, not by the name a call is spelled with.
func handedToALookalike() {
	command := exec.Command("sh")
	command.WaitDelay = time.Second
	command.Stdout = os.Stdout
	_ = elsewhere.Run(command, elsewhere.Options{})
	_, _ = elsewhere.CombinedOutput(command, elsewhere.Options{})
}

// A command without WaitDelay handed to child_guard is fine.
func withoutWaitDelay() {
	_ = child_guard.Run(exec.Command("sh"), child_guard.Options{})
}
