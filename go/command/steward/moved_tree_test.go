package main

import (
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/command/steward/plan"
)

// Plan on Loom's integrate road reads the run's work tree, and a tracked file a tool of an earlier step rewrote there
// fails the step, treeMoved, with a finding on it, before Plan reads a file of it (Adamic Loom's condition 1 on
// #rn5cz2q). The move stands between git naming the work tree's top and Plan's first read, where an earlier step's tool
// would have left it. Its git is the machine's, which only reads the test's own repository and writes the run's work
// tree. Mutant: no status read before Plan's reads (Plan judges a moved tree).
func TestPlanIsRedOnAWorkTreeAToolMoved(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{"go.mod": "module example.com/standin\n\ngo 1.24\n", "notes.txt": "a\n"})
	candidate := made.Commit(map[string]string{"stray.txt": "stray\n"})
	made.Git("checkout", "--quiet", base)
	moving := gate_fixture.MovingTree(steward.FromProcess().Tools, gate_fixture.Ran("git", "rev-parse"),
		"stray.txt")
	step := steward.Step{Name: planStep, Phase: report.PhasePreflight, Run: checkPlan, Description: plan.Description}
	road := gate_fixture.OnTheRoad(gate_fixture.GitVariables(), base, candidate)
	run := made.VerifyGiven([]steward.Step{step}, road, gate_fixture.Given{Tools: &moving})
	gate_fixture.FailedTreeMoved(test, run, "stray.txt")
}

// Generated on Loom's integrate road reads the run's work tree for its generators and directives, and a tracked file a
// tool of an earlier step rewrote there fails the step, treeMoved, with a finding on it, before the step reads a file
// of it. The file moved is one the step doesn't judge, so the candidate's undeclared directive is still there to be
// found by a step that reads the moved tree. Mutant: no status read before Generated's reads (its directive is found, a
// finding, before its later guard refuses).
func TestGeneratedIsRedOnAWorkTreeAToolMoved(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{
		"go.mod":        "module example.com/project\n",
		"tables/new.go": "package tables\n",
		"notes.txt":     "notes\n",
	})
	candidate := made.Commit(map[string]string{
		"tables/new.go": "package tables\n\n//go:generate go run ./generate_new_tables\n",
	})
	made.Git("checkout", "--quiet", base)
	moving := gate_fixture.MovingTree(steward.FromProcess().Tools, gate_fixture.Ran("git", "rev-parse"), "notes.txt")
	step := steward.Step{Name: "Generated", Phase: report.PhaseCheck, Run: checkGenerated,
		Description: checkGeneratedDescription}
	road := gate_fixture.OnTheRoad(gate_fixture.GitVariables(), base, candidate)
	run := made.VerifyGiven([]steward.Step{step}, road, gate_fixture.Given{Tools: &moving})
	gate_fixture.FailedTreeMoved(test, run, "notes.txt")
}
