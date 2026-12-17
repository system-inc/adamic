package main

import (
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/command/steward/plan"
	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// Plan as the line runs it, over a change every check finds something in (plan's TestPlanListsEveryCheckInOneRun),
// says what it said before the steps ran their tools as the thing under test: its report is held to the one it wrote
// then (#rn5cz2q).
func TestPlanReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{
		"go.mod": "module example.com/standin\n\ngo 1.24\n",
		"imports/imports.go": "package imports\n\n" +
			"const compiler = \"github.com/system-inc/adamic/go/compiler/lower\"\n",
		"clean/clean.go":                 "package clean\n",
		compiler_census.DeclarationsPath: "{\"version\": 1, \"edges\": {}, \"launchers\": {}}\n",
	})
	candidate := made.Commit(map[string]string{
		"imports/unformatted.go":                  "package imports\n\nfunc   Unformatted() {\n}\n",
		compiler_census.MapPath:                   "{\"version\": 1, \"packages\": {}, \"launchers\": {}}\n",
		"clean/clean_test.go":                     "package clean\n\n// Reads: gone/*.txt\n",
		"go/command/steward/policy/executors.txt": "reads clean gone/*.txt\n",
		"stray.txt":                               "stray\n",
	})
	step := steward.Step{Name: planStep, Phase: report.PhasePreflight, Run: checkPlan, Description: plan.Description}
	run := made.Verify([]steward.Step{step}, gate_fixture.AsTheLineRuns(nil, base))
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	gate_fixture.HoldsReport(test, run, planStep, base, candidate)
}

// Renames as the line runs it, over a change that moves a folder two texts still name, says what it said before the
// steps ran their tools as the thing under test: its report is held to the one it wrote then (#rn5cz2q).
func TestRenamesReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	repository, base, candidate := movedChange(test)
	step := steward.Step{Name: renamesStep, Phase: report.PhasePreflight, Run: checkRenames,
		Description: checkRenamesDescription}
	run := gate_fixture.RepositoryAt(test, repository.directory).Verify([]steward.Step{step},
		gate_fixture.AsTheLineRuns(nil, base))
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	gate_fixture.HoldsReport(test, run, renamesStep, base, candidate)
}

// Records as the line runs it, over a change adding files the push hook would refuse, says what it said before the
// steps ran their tools as the thing under test: its report is held to the one it wrote then (#rn5cz2q).
func TestRecordsReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	repository, base, candidate := movedChange(test)
	step := steward.Step{Name: recordsStep, Phase: report.PhasePreflight, Run: checkRecords,
		Description: checkRecordsDescription}
	run := gate_fixture.RepositoryAt(test, repository.directory).Verify([]steward.Step{step},
		gate_fixture.AsTheLineRuns(nil, base))
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	gate_fixture.HoldsReport(test, run, recordsStep, base, candidate)
}

// Generated as the line runs it, over a tree holding a //go:generate line no generator runs, says what it said before
// the steps ran their tools as the thing under test: its report is held to the one it wrote then (#rn5cz2q). Its four
// generators' checks are go tests, the tree's own, which the line never runs, so they replay what go said. The
// fixture's tree holds none of the packages the generators judge, and the line hands a step's tools no `HOME`, so each
// generator fails with no build cache: the golden pins every word the step said, its generators' failures with its
// findings, so a change to where its tools run that moves any of them is red. The golden was written again when the
// compiler inputs generator's check became its package's test, run as the other three's are, in place of the
// compiler_inputs.Generate steward linked.
func TestGeneratedReportsAsItDidWithNoCandidate(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		head := made.Commit(map[string]string{
			"go.mod":        "module example.com/project\n",
			"tables/new.go": "package tables\n\n//go:generate go run ./generate_new_tables\n",
		})
		step := steward.Step{Name: "Generated", Phase: report.PhaseCheck, Run: checkGenerated,
			Description: checkGeneratedDescription}
		run := made.VerifyGiven([]steward.Step{step}, gate_fixture.AsTheLineRuns(nil, head),
			gate_fixture.Given{Tools: tools})
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		gate_fixture.HoldsReport(test, run, "Generated", head)
	})
}
