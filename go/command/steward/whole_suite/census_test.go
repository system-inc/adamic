package whole_suite

import (
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/internal/skip_census"
)

// skippingTests is a test file whose one test skips, saying why on line 6.
const skippingTests = "package shape\n\nimport \"testing\"\n\n" +
	"func TestCorpusAgrees(test *testing.T) {\n\ttest.Skip(\"no corpus on this box\")\n}\n"

// skippingRow is a skip census classing skippingTests' skip, as the fixture's module names its package.
const skippingRow = `[
    {
        "file": "standin/library/skipping_test.go",
        "test": "TestCorpusAgrees",
        "id": "TestCorpusAgrees:corpus",
        "line": 6,
        "condition": "true",
        "reads": [],
        "callers": ["TestCorpusAgrees"],
        "message": "\"no corpus on this box\"",
        "class": "measurement",
        "provides": "the corpus lane runs it"
    }
]
`

// go test's events hand the census every skip with what its test said before it, a pass after a skip covering it,
// while a package's own skip and the other tests' output are no skip. Mutant: the census handed no events, and it
// reads no skip.
func TestWholeSuiteEventsHandTheCensusEachSkip(test *testing.T) {
	test.Parallel()
	stream := strings.Join([]string{
		`{"Action":"output","Package":"s/held","Test":"TestCorpus","Output":"=== RUN   TestCorpus\n"}`,
		`{"Action":"output","Package":"s/held","Test":"TestCorpus","Output":"    held_test.go:6: no corpus\n"}`,
		`{"Action":"skip","Package":"s/held","Test":"TestCorpus"}`,
		`{"Action":"output","Package":"s/held","Test":"TestFlaky","Output":"    held_test.go:9: retry\n"}`,
		`{"Action":"skip","Package":"s/held","Test":"TestFlaky"}`,
		`{"Action":"pass","Package":"s/held","Test":"TestFlaky"}`,
		`{"Action":"output","Package":"s/held","Test":"TestPasses","Output":"    held_test.go:12: fine\n"}`,
		`{"Action":"pass","Package":"s/held","Test":"TestPasses"}`,
		`{"Action":"skip","Package":"s/empty"}`,
	}, "\n") + "\n"
	events := &suiteEvents{}
	// Ignored: suiteEvents' Write never fails.
	_, _ = events.Write([]byte(stream))
	events.flush()
	verdicts := events.census.Verdicts(nil, nil, "linux")
	if events.census.Skips() != 2 || len(verdicts) != 2 {
		test.Fatalf("the census read %d skips (%+v), want TestCorpus and TestFlaky", events.census.Skips(), verdicts)
	}
	if verdicts[0].Test != "TestCorpus" || verdicts[0].Class != skip_census.VerdictUnknown ||
		!strings.Contains(verdicts[0].Output, "held_test.go:6: no corpus") {
		test.Errorf("TestCorpus read %+v, want unknown with its reason", verdicts[0])
	}
	if verdicts[1].Test != "TestFlaky" || verdicts[1].Class != skip_census.VerdictCovered || verdicts[1].Fails {
		test.Errorf("TestFlaky read %+v, want covered by its later pass", verdicts[1])
	}
}

// A merge whose suite skips a test no row of the base's skip census classes fails, naming the skip with what it said,
// though every test that ran passed and the merge classes its own skip: the rows are read at the base. Mutants: the
// census left out of an exit 0 (the step passes); the rows read at the candidate (the merge's own row classes it).
func TestWholeSuiteFailsASkipNoRowOfTheBasesCensusClasses(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{
			"library/skipping_test.go": skippingTests,
			SkipCensusPath:             skippingRow,
		})
		run := verifySuite(fixture, fixture.block, report.RunEventLand, merge, tools)
		if run.ExitCode != 1 || endedOf(run) != TestsName+" Failed" {
			test.Fatalf("verify exited %d with %q, want 1 and Tests Failed\n%s", run.ExitCode, endedOf(run),
				run.Said())
		}
		if len(run.Findings) != 1 || run.Findings[0].Rule != SkipUnclassedRule ||
			!strings.HasPrefix(run.Findings[0].Message, "TestCorpusAgrees skipped in standin/library, unknown") ||
			!slices.ContainsFunc(run.Findings[0].Lines, func(line string) bool {
				return strings.Contains(line, "skipping_test.go:6: no corpus on this box")
			}) {
			test.Errorf("the findings are %+v, want one %s naming the skip and its reason\n%s", run.Findings,
				SkipUnclassedRule, run.Said())
		}
		if len(run.Failures) != 1 || !strings.HasPrefix(run.Failures[0].Message, "1 of the tests Adamic's suite "+
			"skipped") || !strings.Contains(run.Failures[0].Message, "the base holds no "+SkipCensusPath) {
			test.Errorf("the failures are %+v, want the census's naming the base\n%s", run.Failures, run.Said())
		}
	})
}

// A merge whose suite skips a test a row of the base's skip census classes passes, the census's summary said. Mutant:
// the rows left unread, and the skip is unknown.
func TestWholeSuitePassesASkipARowOfTheBasesCensusClasses(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		fixture.base = fixture.made.Commit(map[string]string{SkipCensusPath: skippingRow})
		merge := fixture.made.Commit(map[string]string{"library/skipping_test.go": skippingTests})
		run := verifySuite(fixture, fixture.block, report.RunEventLand, merge, tools)
		if run.ExitCode != 0 || endedOf(run) != TestsName+" Passed" || len(run.Findings) != 0 {
			test.Fatalf("verify exited %d with %q, want 0 and Tests Passed\n%s", run.ExitCode, endedOf(run),
				run.Said())
		}
		if !strings.Contains(run.Said(), "Tests: the skip census, by the base's "+SkipCensusPath+": skips=1 "+
			"required-input=0 unknown=0 pending=0 covered=0") {
			test.Errorf("the run doesn't say the census classed its one skip\n%s", run.Said())
		}
	})
}
