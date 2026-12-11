package main

import (
	"slices"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// Verify's steps are the phase steps alone. Loom's line runs Adamic's tests as units of its own, keyed and sharded
// across builders, and none of them is a step here; tests come to verify with the keys and the store as a module
// (#48eykew). So a merge or a proof verify judged has run no tests, and the Tests step, last, refuses it rather than
// letting it pass (Adamic Loom's ruling on #rn5cz2q): nothing lands, and no pull request reads ready, on a verdict that
// never ran a test. It refuses rather than ending NotNow, since Loom puts a NotNow integrate job back in line, and a
// run that can never run tests would come back forever. The line never runs it, since its runs are neither event and
// `units` lists it for no change.

// testsStep is the name of verify's Tests step.
const testsStep = "Tests"

// testsNotRunReason opens the step's own reason, then ": ". The library writes a step's refusal into the run's End as
// `refused by Tests: testsNotRun: ...`, so a reader of the report matches the token after that prefix, never as the
// reason's first word, as it matches darwin.MissingRecordReason after `refused by Darwin: `.
const testsNotRunReason = "testsNotRun"

// checkTestsDescription says what verify's Tests step checks.
const checkTestsDescription = "a merge or a proof verify judges is refused, " + testsNotRunReason + ", since Loom's " +
	"line runs Adamic's tests as units and none is a step of verify's; every other run skips it"

// testsHeldEvents are the events the Tests step refuses: a Land, Loom's merge, and a Proof, a pull request's test
// merge, each a verdict someone acts on.
var testsHeldEvents = []report.RunEvent{report.RunEventLand, report.RunEventProof}

// checkTests is verify's Tests step, refusing a run of an event among held and skipping any other.
func checkTests(held []report.RunEvent) func(stepContext *steward.Context) error {
	return func(stepContext *steward.Context) error {
		if slices.Contains(held, stepContext.Inputs.Event) {
			return steward.Refuse(testsNotRunReason + ": verify ran Adamic's phase steps and no test, which Loom's " +
				"line runs as units of its own, so a " + string(stepContext.Inputs.Event) + " can't pass on them " +
				"alone")
		}
		return steward.Skip("a " + string(stepContext.Inputs.Event) + " passes on the phase steps alone, and " +
			"Loom's line runs the tests")
	}
}

// testsUnit is the Tests step as the units listing reads it: it reads nothing, and no change asks it, since the line's
// runs are never a Land or a Proof.
var testsUnit = stepUnit{
	inputs: gate.Inputs{
		Packages: []string{},
		Paths:    []string{},
		Note:     "reads nothing: it refuses a merge or a proof that ran no tests, and the line never runs it",
	},
	asked: func(gate.Change, []gate.ChangedPath) (bool, error) { return false, nil },
}
