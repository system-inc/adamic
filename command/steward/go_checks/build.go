package go_checks

import (
	"os"

	"github.com/system-inc/steward-go/source/steward"
)

// BuildName is the Build step's name, as the report, explain and --step say it.
const BuildName = "Build"

// BuildDescription says what verify's Build step checks.
const BuildDescription = "every package of the tree compiles (go build ./... with the gate's go flags), each " +
	"compile error a finding at its file and line; runs on every change, and without " + steward.VariableBase

// BuildInputs are what Build reads, for a listing to key it on.
var BuildInputs = treeInputs("reads every package of ./... and the files they compile or embed, at the candidate; " +
	"keyed on the whole tree until a listing derives their go list -deps closure")

// buildArguments are go build's own arguments: `-o` naming the null device, which go reads as building every package
// named and writing no result at all, so a tree whose `./...` holds a single main package never has its executable
// written into the checkout.
var buildArguments = []string{"build", "-o", os.DevNull}

// Build is verify's Build step, run.py's build phase: `go build ./...` from the root (runGo), which writes no product.
// A compile error is a red, one Finding at each place go names and a Failure with go's last lines; a test file is no
// part of the build, so its errors are Vet's. A go that failed naming no place in the tree, or couldn't be run, judged
// nothing, and the step is refused.
func Build(stepContext *steward.Context) error {
	return runGo(stepContext, BuildName, buildArguments...)
}
