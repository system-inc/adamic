package wait_delay_test

import (
	"os"
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/system-inc/adamic/go/internal/adamic_lint/wait_delay"
)

// TestMain sets `GOPACKAGESDRIVER` off before any test loads, so go/packages loads the fixtures with go list alone,
// as this unit's key holds them. A driver named in the environment answers in its place, no key holds which, and
// one that answers with other packages can pass a fixture whose want nothing found.
func TestMain(suite *testing.M) {
	if setenvError := os.Setenv("GOPACKAGESDRIVER", "off"); setenvError != nil {
		panic(setenvError)
	}
	os.Exit(suite.Run())
}

// The fixtures under testdata/src carry a // want on every line the rule must flag, and analysistest fails on a
// finding no want expects as much as on a want nothing found, so the allowed shapes prove the rule stays quiet.
func TestWaitDelay(test *testing.T) {
	test.Parallel()
	analysistest.Run(errorsOnly{test}, analysistest.TestData(), wait_delay.Analyzer,
		"flagged", "allowed", "github.com/system-inc/adamic/childguardcalls",
		"github.com/system-inc/adamic/go/tests/helpers/child_guard")
}

// errorsOnly hands analysistest.Run a reporter that isn't a testing.TB. Given a testing.TB, Run first proves the go
// command works by building a throwaway program, and Loom refuses a test that builds anything no key covers. Loading
// the fixtures needs only go list, a read-only query.
type errorsOnly struct{ test *testing.T }

func (reporter errorsOnly) Errorf(format string, arguments ...any) {
	reporter.test.Helper()
	reporter.test.Errorf(format, arguments...)
}
