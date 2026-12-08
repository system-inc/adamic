package go_checks

import (
	"github.com/system-inc/steward-go/source/steward"
)

// VetName is the Vet step's name, as the report, explain and --step say it.
const VetName = "Vet"

// VetDescription says what verify's Vet step checks.
const VetDescription = "every package of the tree and its tests pass go vet (go vet ./... with the gate's go " +
	"flags), each problem a finding at its file and line; runs on every change, and without " + steward.VariableBase

// VetInputs are what Vet reads, for a listing to key it on.
var VetInputs = treeInputs("reads every package of ./... with its test imports and the files they compile or " +
	"embed, at the candidate; keyed on the whole tree until a listing derives their go list -deps -test closure")

// Vet is verify's Vet step, run.py's vet phase: `go vet ./...` from the root (runGo). Each problem go vet names is a
// Finding at its file and line, and the step fails with go vet's last lines. It vets each package's tests too, so a
// test file that doesn't compile is a red here, where Build passes it. A go that failed naming no place in the tree,
// or couldn't be run, judged nothing, and the step is refused.
func Vet(stepContext *steward.Context) error {
	return runGo(stepContext, VetName, "vet")
}
