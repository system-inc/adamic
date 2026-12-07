package cloud

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/compiler/toolchain"
)

// agreement-daily's diff_test.py, run here so a gate runs it, as meter-daily's outcome_test.py is (#wfnmhe9). It holds
// diff.py's read of a day out of its shards' job logs, round trip and refusals, and its compare of two days: each
// section, a void that never moves, and the exit that opens a task. It needs nothing but python3: temporary logs and
// reports, no network.
func TestAgreementDailyDiff(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "agreement-daily-diff.txt")
	output, createError := os.Create(path)
	if createError != nil {
		test.Fatal(createError)
	}
	// -B writes no bytecode, and -X pycache_prefix reads it only under an empty directory of the test's own, never a
	// __pycache__ in the tree, which no key holds; -s leaves the user site, and a usercustomize there, off sys.path.
	command := toolchain.Command(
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
	command.Dir = "agreement-daily"
	command.Stdout = output
	command.Stderr = output
	runError := command.Run()
	if closeError := output.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	data, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	if runError != nil {
		test.Fatalf("agreement-daily diff tests: %v\n%s", runError, data)
	}
	test.Logf("agreement-daily diff tests passed:\n%s", data)
}
