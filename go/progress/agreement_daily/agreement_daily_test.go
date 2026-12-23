package agreement_daily

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// agreement-daily's diff_test.py, run here so a gate runs it, as meter-daily's outcome_test.py is (#wfnmhe9). It holds
// diff.py's read of a day out of its shards' job logs, round trip and refusals, and its compare of two days: each
// section, a void that never moves, and the exit that opens a task. It needs nothing but python3: temporary logs and
// reports, no network.
func TestAgreementDailyDiff(test *testing.T) {
	test.Parallel()
	// The suite and the diff.py runs it makes go until they exit, with no time limit of their own: the runner's budget
	// for the unit bounds a suite that hangs (#vrtg2dq). Their process group is killed when the test ends or
	// test_deadline's teardown comes before go test's alarm, so a hung suite leaves nothing behind.
	// -B writes no bytecode, and -X pycache_prefix reads it only under an empty directory of the test's own, never a
	// __pycache__ in the tree, which no key holds; -s leaves the user site, and a usercustomize there, off sys.path.
	// python3 lists this folder for each module it imports.
	// Reads paths: go/progress/agreement_daily/*
	command := toolchain.CommandContextIn(
		test.Context(),
		"",
		"python3",
		"-B",
		"-s",
		"-X",
		"pycache_prefix="+test.TempDir(),
		"-m",
		"unittest",
		"-v",
		"diff_test",
	)
	stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
	if captureError != nil {
		test.Fatalf("agreement-daily diff tests: %v\n%s%s", captureError, stdout, stderr)
	}
	test.Logf("agreement-daily diff tests passed:\n%s%s", stdout, stderr)
}
