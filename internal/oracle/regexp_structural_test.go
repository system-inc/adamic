package oracle

import (
	"path/filepath"
	"strings"
	"testing"
)

var regexpStructuralFixtures = []struct{ name, path, stdout string }{
	{"method", "internal/oracle/testdata/review/agree/fxspptb_8e67677_structural_method.a", "true\n"},
	{"optional", "internal/oracle/testdata/review/agree/fxspptb_8e67677_structural_optional.a", "has test\nno test\n"},
	{
		"optional_calls",
		"internal/oracle/testdata/regexp_structural/optional_calls.a",
		"true\ntrue\nundefined\ntrue\ntrue\n",
	},
}

func init() {
	for _, fixture := range regexpStructuralFixtures {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{fixture.path, true, false})
	}
}

// Emptying the served table reds method and optional at their view relation. Calls retain
// the allocation as their receiver; value reads are held separately by TestRegExpServedValueRoads.
func TestRegExpStructuralMethods(test *testing.T) {
	test.Parallel()
	for _, fixture := range regexpStructuralFixtures {
		test.Run(fixture.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, fixture.path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			truth := onNode(test, path)
			want := run{stdout: []byte(fixture.stdout)}
			if difference := disagreement(want, truth); difference != "" {
				test.Fatalf("Node: %s: %+v", difference, truth)
			}
			native, binary := nativelyUncached(test, program)
			for name, got := range map[string]run{
				"sanitized":  native,
				"release":    released(test, program),
				"javascript": onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(truth, got); difference != "" {
					test.Errorf(
						"%s: %s: exit %d stdout %q stderr %q",
						name,
						difference,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
			if report := leaks(test, program, binary); report != "" {
				test.Error(report)
			}
		})
	}
}

func TestRegExpStructuralInKeepsHostStop(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "internal/oracle/testdata/regexp_structural/in.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	truth := onNode(test, path)
	if difference := disagreement(run{stdout: []byte("true\nfalse\n")}, truth); difference != "" {
		test.Fatalf("Node: %s: %+v", difference, truth)
	}
	want := run{stderr: []byte(
		"adamic: panic: this runtime value's properties aren't read by a run-time key yet (reading 'test')\n",
	), exitCode: 70}
	native, _ := nativelyUncached(test, program)
	for name, got := range map[string]run{
		"sanitized":  native,
		"release":    released(test, program),
		"javascript": onJavaScriptBackend(test, program),
	} {
		if difference := disagreement(want, got); difference != "" {
			test.Errorf("%s: %s: %+v", name, difference, got)
		}
	}
}

func TestRegExpStructuralRequiredDetachIsRefused(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "internal/oracle/testdata/regexp_structural/required_detached.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	_, loweredError := lowered(test, path)
	want := ":5:11: Adamic 0.1 refuses a method read as a value (test would lose its object, and this with it); call it in an arrow that keeps the object: (text) => t.test(text) (unbound-method)"
	if loweredError == nil || !strings.HasSuffix(loweredError.Error(), want) {
		test.Fatalf("want %q, got %v", want, loweredError)
	}
}
