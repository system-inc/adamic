package whole_suite

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/system-inc/steward-go/source/report"
)

// The rules of a failing test's Finding, and of a package's that failed outside any test, its build or its process.
const (
	TestFailedRule    = "TestFailed"
	PackageFailedRule = "PackageFailed"
)

// testKey is one test of one package, the package's own output when test is empty.
type testKey struct {
	packagePath string
	test        string
}

// testFailure is one test that failed with none of its subtests failing, or one package that failed outside any test,
// with the last lines it said.
type testFailure struct {
	testKey
	lines []string
}

// place is the failure as one line: its package, then its test when it has one.
func (failure testFailure) place() string {
	if failure.test == "" {
		return failure.packagePath
	}
	return failure.packagePath + " " + failure.test
}

// finding is the failure as its Finding: about no file, since go names a package by its import path, its message
// saying the package, the test and the command that runs it alone.
func (failure testFailure) finding() report.Finding {
	if failure.test == "" {
		return report.Finding{
			Rule: PackageFailedRule,
			Message: fmt.Sprintf("%s failed outside any test, in its build or its process; go test %s says why",
				failure.packagePath, failure.packagePath),
			Lines: failure.lines,
		}
	}
	return report.Finding{
		Rule: TestFailedRule,
		Message: fmt.Sprintf("%s failed in %s; run it alone with go test -run '%s' %s", failure.test,
			failure.packagePath, runPattern(failure.test), failure.packagePath),
		Lines: failure.lines,
	}
}

// runPattern is the -run pattern that matches test alone, each level of a subtest anchored on its own.
func runPattern(test string) string {
	levels := strings.Split(test, "/")
	for index, level := range levels {
		levels[index] = "^" + regexp.QuoteMeta(level) + "$"
	}
	return strings.Join(levels, "/")
}
