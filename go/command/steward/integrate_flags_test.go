package main

import (
	"maps"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// The two commits the flags' table names, whole and lowercase, as the library reads a commit.
const (
	integrateMerge = "1111111111111111111111111111111111111111"
	integrateBase  = "2222222222222222222222222222222222222222"
)

// Each integrate flag lays the variable the library reads for it over the runner's, the event and the candidate for
// --merge, --proof and --fill, with the base as a fill's candidate, and the task for --task, `#` dropped; a variable
// already saying the same is no disagreement; and arguments that don't run verify, or ask for help, change nothing.
// Mutants: --fill's candidate left unset (the fill row has no candidate); --help not passed over (the help row
// refuses).
func TestIntegrateFlagsLayTheVariablesTheLibraryReads(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name      string
		arguments []string
		held      map[string]string
		want      map[string]string
	}{
		{"a merge", []string{"verify", "--merge", integrateMerge, "--task", "rn5cz2q"}, nil, map[string]string{
			steward.VariableEvent: "Land", steward.VariableCandidate: integrateMerge, steward.VariableTask: "rn5cz2q",
		}},
		{"a proof given joined", []string{"verify", "--proof=" + integrateMerge, "--task=#rn5cz2q"}, nil,
			map[string]string{steward.VariableEvent: "Proof", steward.VariableCandidate: integrateMerge,
				steward.VariableTask: "rn5cz2q"}},
		{"a fill", []string{"verify", "--fill"}, map[string]string{steward.VariableBase: integrateBase},
			map[string]string{steward.VariableBase: integrateBase, steward.VariableEvent: "Fill",
				steward.VariableCandidate: integrateBase}},
		{"the runner's own words beside the flag's", []string{"verify", "--merge", integrateMerge, "--task", "x"},
			map[string]string{steward.VariableEvent: "Land", steward.VariableCandidate: integrateMerge,
				steward.VariableTask: "#x"},
			map[string]string{steward.VariableEvent: "Land", steward.VariableCandidate: integrateMerge,
				steward.VariableTask: "x"}},
		{"a step and a report beside them", []string{"verify", "--step", "Plan", "--report", "Log", "--merge",
			integrateMerge}, nil, map[string]string{steward.VariableEvent: "Land",
			steward.VariableCandidate: integrateMerge}},
		{"no flag of the four", []string{"verify", "--step", "Plan"}, map[string]string{steward.VariableBase: "b"},
			map[string]string{steward.VariableBase: "b"}},
		{"another command", []string{"units", "--merge", "x"}, nil, map[string]string{}},
		{"help", []string{"verify", "--merge", "x", "--help"}, nil, map[string]string{}},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			held := maps.Clone(row.held)
			got, refusal := integrateVariables(row.arguments, held)
			if refusal != nil {
				test.Fatalf("%q was refused: %v", row.arguments, refusal)
			}
			if got == nil {
				got = map[string]string{}
			}
			if !maps.Equal(got, row.want) {
				test.Errorf("%q over %v lays %v, want %v", row.arguments, row.held, got, row.want)
			}
			if !maps.Equal(held, row.held) {
				test.Errorf("the runner's variables were changed to %v", held)
			}
		})
	}
}

// A flag the runner's variables contradict, two runs at once, a sha that isn't one, a fill with no base and a task of
// nothing are each refused in words naming what disagrees. Mutants: a variable overwritten rather than held to the
// flag (the event and the candidate rows pass); --fill's base not asked for (the no base row passes).
func TestIntegrateFlagsRefuseWhatDisagreesWithTheRunner(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name      string
		arguments []string
		held      map[string]string
		says      string
	}{
		{"two runs", []string{"verify", "--merge", integrateMerge, "--fill"}, nil, "--merge and --fill"},
		{"a short sha", []string{"verify", "--proof", "abc123"}, nil, "40 lowercase hex"},
		{"another event", []string{"verify", "--merge", integrateMerge},
			map[string]string{steward.VariableEvent: "Proof"}, steward.VariableEvent},
		{"another candidate", []string{"verify", "--merge", integrateMerge},
			map[string]string{steward.VariableCandidate: integrateBase}, steward.VariableCandidate},
		{"another task", []string{"verify", "--task", "abc"}, map[string]string{steward.VariableTask: "xyz"},
			steward.VariableTask},
		{"a fill with no base", []string{"verify", "--fill"}, nil, steward.VariableBase},
		{"a fill of another candidate", []string{"verify", "--fill"},
			map[string]string{steward.VariableBase: integrateBase, steward.VariableCandidate: integrateMerge},
			steward.VariableCandidate},
		{"a task of nothing", []string{"verify", "--task", "#"}, nil, "no task"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			got, refusal := integrateVariables(row.arguments, row.held)
			if refusal == nil || !strings.Contains(refusal.Error(), row.says) {
				test.Errorf("%q over %v lays %v (%v), want a refusal naming %s", row.arguments, row.held, got,
					refusal, row.says)
			}
		})
	}
}

// verifyIntegrate runs verify with steps over repository as main runs it: the integrate flags among arguments laid over
// variables, then the library's run with verify's flags declared.
func verifyIntegrate(
	test *testing.T,
	repository gate_fixture.Repository,
	steps []steward.Step,
	variables map[string]string,
	arguments ...string,
) gate_fixture.Verified {
	test.Helper()
	laid, refusal := integrateVariables(append([]string{"verify"}, arguments...), variables)
	if refusal != nil {
		test.Fatalf("%q was refused: %v", arguments, refusal)
	}
	return repository.VerifyGiven(steps, laid, gate_fixture.Given{Flags: integrateFlags, Arguments: arguments})
}

// A merge or a proof verify judges is refused, its step's reason opening with testsNotRun after the library's
// `refused by Tests: `, since no test ran; a fill, and a run of the line's that names no run, skip the Tests step and
// pass on the steps before it. Mutants: no event held (the merge passes); the step ending NotNow (the merge exits 75).
func TestAMergeOrAProofThatRanNoTestsIsRefused(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	base := repository.Commit(map[string]string{"README.md": "base\n"})
	merge := repository.Commit(map[string]string{"README.md": "merge\n"})
	// A step that judges and passes stands for the phase steps, since the library refuses a Land or a Proof in which
	// none did.
	steps := []steward.Step{
		{Name: "Judged", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }},
		{Name: testsStep, Phase: report.PhaseTest, Run: checkTests(testsHeldEvents)},
	}
	for _, row := range []struct {
		name      string
		arguments []string
		exitCode  int
	}{
		{"a merge", []string{"--merge", merge, "--task", "rn5cz2q"}, refusedExitCode},
		{"a proof", []string{"--proof", merge, "--task", "rn5cz2q"}, refusedExitCode},
		{"a fill", []string{"--fill", "--task", "rn5cz2q"}, 0},
		{"the line's run", nil, 0},
	} {
		ran := verifyIntegrate(test, repository, steps, map[string]string{steward.VariableBase: base},
			row.arguments...)
		if ran.ExitCode != row.exitCode {
			test.Errorf("%s exited %d, want %d\n%s", row.name, ran.ExitCode, row.exitCode, ran.Said())
			continue
		}
		said := "refused by " + testsStep + ": " + testsNotRunReason + ": "
		if row.exitCode == refusedExitCode && !strings.Contains(ran.StandardError, said) {
			test.Errorf("%s was refused without saying %q\n%s", row.name, said, ran.Said())
		}
	}
}
