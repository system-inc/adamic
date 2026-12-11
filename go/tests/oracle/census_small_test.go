package oracle

import (
	"errors"
	"github.com/system-inc/adamic/go/compiler/lower"
	"path/filepath"
	"strings"
	"testing"
)

func init() {
	fixtures = append(fixtures, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/census_small_rest.a", true, false}, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/census_small_boolean.a", true, false}, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/census_small_overload.a", true, false}, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/census_small_stopped/census_small_optional_stopped.a", false, false}, struct {
		path    string
		lowers  bool
		checked bool
	}{"go/tests/oracle/testdata/census_small_default.a", true, false})
}

// Stopped families still have an independent oracle for the untouched source bodies.
// These programs are not asserted to compile natively.
func TestCensusSmallStoppedSourceOnNode(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ file, stdout string }{
		{"census_small_optional_stopped.a", "receiver\nundefined\n"},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/census_small_stopped", probe.file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			result := onNode(test, path)
			if result.exitCode != 0 || string(result.stdout) != probe.stdout || len(result.stderr) != 0 {
				test.Fatalf("original source on Node: %+v; want stdout %q", result, probe.stdout)
			}
		})
	}
}

// This witness must stop at its registered construct, with the same reason.
func TestCensusSmallDynamicReceiverRefusalPin(test *testing.T) {
	test.Parallel()
	path := "go/tests/oracle/testdata/census_small_stopped/census_small_optional_stopped.a"
	absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	_, loweredError := lowered(test, absolute)
	const reason = "a function expression with a this parameter (dynamic receivers are not implemented)"
	const location = "census_small_optional_stopped.a:14:"
	var notYet *lower.NotYet
	if !errors.As(loweredError, &notYet) ||
		!strings.Contains(loweredError.Error(), reason) ||
		!strings.Contains(notYet.Where, location) {
		test.Fatalf("want located refusal %q at %s: %v", reason, location, loweredError)
	}
	test.Logf("%v", loweredError)
}
