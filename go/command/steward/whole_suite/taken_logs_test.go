package whole_suite

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
)

// A package's log is read and deleted because go test says the package ended, passed or failed: library's and other's
// are, and the log of one that hasn't ended stays. Mutant: the events telling no package's end (both logs stay).
func TestAPackagesLogIsTakenAsThePackageEnds(test *testing.T) {
	test.Parallel()
	tree, folder := test.TempDir(), test.TempDir()
	if writeError := os.WriteFile(filepath.Join(tree, "go.mod"), []byte("module standin\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	layLogs(test, folder, map[string]string{
		"library": "# test log\nopen own.txt\n",
		"other":   "# test log\n",
		"running": "# test log\n",
	})
	taken := takeLogs(folder, tree)
	events := &suiteEvents{packageEnded: taken.packageEnded}
	for _, event := range []string{
		`{"Action":"pass","Package":"standin/library","Test":"TestShape"}`,
		`{"Action":"pass","Package":"standin/library"}`,
		`{"Action":"fail","Package":"standin/other"}`,
	} {
		if _, writeError := events.Write([]byte(event + "\n")); writeError != nil {
			test.Fatal(writeError)
		}
	}
	taken.finish()
	for directory, isKept := range map[string]bool{"library": false, "other": false, "running": true} {
		_, statError := os.Stat(filepath.Join(folder, directory, audit_reads.TestLogName))
		if (statError == nil) != isKept || statError != nil && !os.IsNotExist(statError) {
			test.Errorf("%s's log is there %t (%v), want %t", directory, statError == nil, statError, isKept)
		}
	}
	programs := []string{}
	for _, run := range taken.logs.Trace().Runs {
		programs = append(programs, run.Program)
	}
	if taken.failed != nil || !slices.Equal(programs, []string{"library.test", "other.test"}) {
		test.Errorf("the logs taken are of %q (%v), want library's and other's", programs, taken.failed)
	}
}
