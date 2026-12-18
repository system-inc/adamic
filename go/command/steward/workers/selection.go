package workers

import (
	"maps"
	"slices"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/executors"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// The executors whose paths ask for the step, as executors.txt names them.
const (
	// workersExecutor is Platforms' Cloudflare Workers: their scripts, run with a freshly built adamic.
	workersExecutor = "workers"
	// benchWorkersExecutor is the measurement harnesses that need workerd, checked for syntax alone.
	benchWorkersExecutor = "bench-workers"
)

// transportPaths are the workers' transport, whose change asks for verify-url.mjs beside the suite.
var transportPaths = []string{"go/tests/workers/replay.mjs", verifyUrlScript}

// selection is what the change asks of the Workers step, read from its paths and the change's executor rules, as
// run.py's cover sorts the changed paths for its workers phase.
type selection struct {
	// suite asks for adamic built and the workers' scripts run: a path the change touches whose first rule is
	// workers, or executors.txt itself while its rules name workers, since a change to the rules runs every
	// executor they name, so the rules can't quietly lose a path.
	suite bool
	// verifyUrl asks for verify-url.mjs after the suite: a workers path the change touches is the transport.
	verifyUrl bool
	// syntaxChecked are the paths the change touches whose first rule is bench-workers and which the candidate holds,
	// sorted, each for node --check.
	syntaxChecked []string
}

// selectWork reads what the change asks of the step: each path it touches, at the base and at the candidate, sorted
// to its first rule.
func selectWork(policy executors.Policy, changes []gate.ChangedPath) selection {
	touched := map[string]bool{}
	held := map[string]bool{}
	for _, changed := range changes {
		if changed.BasePath != "" {
			touched[changed.BasePath] = true
		}
		if changed.CandidatePath != "" {
			touched[changed.CandidatePath] = true
			held[changed.CandidatePath] = true
		}
	}
	var work selection
	for _, touchedPath := range slices.Sorted(maps.Keys(touched)) {
		switch policy.FirstExecutor(touchedPath) {
		case workersExecutor:
			work.suite = true
			work.verifyUrl = work.verifyUrl || slices.Contains(transportPaths, touchedPath)
		case benchWorkersExecutor:
			if held[touchedPath] {
				work.syntaxChecked = append(work.syntaxChecked, touchedPath)
			}
		}
	}
	if touched[reads_lines.ExecutorsPath] && policy.Names(workersExecutor) {
		work.suite = true
	}
	return work
}

// empty says the change asks nothing of the step.
func (work selection) empty() bool {
	return !work.suite && len(work.syntaxChecked) == 0
}
