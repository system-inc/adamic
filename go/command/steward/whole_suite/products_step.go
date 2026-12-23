package whole_suite

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"
)

// ProductsName is the step's name, which Loom's clock on merges reads.
const ProductsName = "Products"

// ProductsDescription says what the step does.
const ProductsDescription = "Copies the commit the Tests step judges, sets its tree up in the box's image and " +
	"settles the products its tests read, saying how long the setup, the find pass and each wave took; a run Tests " +
	"skips skips it too"

// settle runs productsScript in one bash over settled's tree, handed the packages the plan reuses, and says what it
// took (sayProducts). It answers nil only when the script ended with 0, its products settled and its state left for
// Tests; each stage that fails ends the step as it says (stageOutcome).
func settle(stepContext *steward.Context, settled settledSuite, block string) error {
	arguments := append(settled.arguments(block), settled.plan.reusedDirectories(), settled.state)
	ran, runError := stepContext.RunTool(suiteTool(productsScript, arguments, settled.temporary, nil))
	if runError != nil {
		if stepContext.Err() != nil {
			return runError
		}
		return steward.NotNow(fmt.Sprintf("bash couldn't settle the suite's products on this box: %v", runError))
	}
	sayProducts(stepContext, ran)
	if stageError := stageOutcome(stepContext, settled.commit, ran); stageError != nil {
		return stageError
	}
	if ran.ExitCode != 0 {
		return stepContext.Fail(report.Failure{
			Message: fmt.Sprintf("the products' script exited %d at %s, which none of its stages ends with, so no "+
				"test ran", ran.ExitCode, settled.commit),
			Lines: ran.Lines(),
		})
	}
	return nil
}

// productsTook is a line productsScript or sandboxed_products says how long a stage took with: the setup, the find
// pass, or why there was none, and each wave.
var productsTook = regexp.MustCompile(`^(suite: set up in |suite: every package with tests reuses its pass|` +
	`sandboxed-job: products: (the find pass over |no find pass|wave [0-9]+ of [0-9]+ settled in ))`)

// sayProducts says on the step's output how long the setup, the find pass and each wave took, in the words the script
// said them (productsTook), read from all RunTool kept, since each package's own output comes between them; then the
// last lines it said that aren't among those, so a person reading a run that passed sees how its tree was set up.
func sayProducts(stepContext *steward.Context, ran steward.ToolResult) {
	took := []string{}
	for line := range strings.Lines(string(ran.Output)) {
		if line = strings.TrimRight(line, "\r\n"); productsTook.MatchString(line) {
			took = append(took, line)
		}
	}
	lines := slices.DeleteFunc(ran.Lines(), func(line string) bool { return slices.Contains(took, line) })
	for _, line := range slices.Concat(took, lines[max(0, len(lines)-suiteLinesSaid):]) {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: %s\n", ProductsName, line)
	}
}
