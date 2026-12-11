package test_guard

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

func TestPrepareCpuWithChildGuard(test *testing.T) {
	test.Parallel()
	command := exec.CommandContext(test.Context(), "/bin/sh", "-c", "ulimit -t")
	var output bytes.Buffer
	if prepareCpuError := PrepareCpu(command, 7*time.Second); prepareCpuError != nil {
		test.Fatal(prepareCpuError)
	}
	// The child runs until it exits, its group killed when the test ends or test_deadline's teardown comes before go
	// test's alarm.
	if runError := child_guard.CaptureTo(test_deadline.Context(test), command, &output, nil); runError != nil {
		test.Fatal(runError)
	}
	if got := strings.TrimSpace(output.String()); got != "7" {
		test.Fatalf("CPU limit = %q, want 7 seconds", got)
	}
}
