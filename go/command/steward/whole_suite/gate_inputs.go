package whole_suite

import (
	"fmt"
	"strings"

	"github.com/system-inc/steward-go/source/steward"
)

// gateInput is a checkout the image lays for a test of the suite that skips without it, as
// go/progress/block_report/environment.sh lays it: the variable environment.sh exports naming its directory, and the
// test that reads it.
type gateInput struct {
	variable string
	test     string
}

// gateInputs are the image's gate inputs the suite reads. A box whose image lacks one runs a suite whose test skips,
// and the skip census fails a skip no row classes, so the lack is the box's gap, never the change's red.
var gateInputs = []gateInput{
	{variable: "ADAMIC_CYCLE_LEDGER_ROOT", test: "go/compiler/lower/cycle_ledger's TestOriginalCycleLedger"},
	{variable: "ADAMIC_CSS_FIXTURES", test: "go/tests/helpers/corpus_files' TestProvisionedPrettierFixtures"},
}

// gateInputsScript is the part of lanesScript that reads the gate inputs in the image: `input <variable>=<value>` for
// each, empty for one environment.sh doesn't set, then `inputDirectory <variable>=yes` for each that names a
// directory.
var gateInputsScript = fmt.Sprintf(`for input in %s; do
	echo "input $input=${!input-}"
	if [ -n "${!input-}" ] && [ -d "${!input}" ]; then
		echo "inputDirectory $input=yes"
	fi
done
`, strings.Join(gateInputVariables(), " "))

// gateInputVariables are the variables of gateInputs, in their order.
func gateInputVariables() []string {
	variables := make([]string, 0, len(gateInputs))
	for _, input := range gateInputs {
		variables = append(variables, input.variable)
	}
	return variables
}

// gateInputGaps holds the image's gate inputs, as lines read them, to the directories the suite's tests read: each
// variable environment.sh doesn't set, or that names no directory, a gap naming the test it skips or fails and the fix.
// What each names is said on the step's output.
func gateInputGaps(stepContext *steward.Context, lines []string) []string {
	values := map[string]string{}
	directories := map[string]bool{}
	for _, line := range lines {
		if fact, isInput := strings.CutPrefix(line, "input "); isInput {
			variable, value, _ := strings.Cut(fact, "=")
			values[variable] = strings.TrimSpace(value)
		}
		if fact, isDirectory := strings.CutPrefix(line, "inputDirectory "); isDirectory {
			variable, _, _ := strings.Cut(fact, "=")
			directories[variable] = true
		}
	}
	gaps := []string{}
	said := []string{}
	for _, input := range gateInputs {
		switch {
		case values[input.variable] == "":
			gaps = append(gaps, fmt.Sprintf("the image's %s sets no %s, so %s would skip, and the skip census "+
				"fails a skip no row classes: lay it in the image, as go/progress/block_report/environment.sh does",
				environmentScript, input.variable, input.test))
		case !directories[input.variable]:
			gaps = append(gaps, fmt.Sprintf("the image's %s, %s, is no directory, so %s can't read it: lay it "+
				"there, as go/progress/block_report/environment.sh does", input.variable, values[input.variable],
				input.test))
		}
		said = append(said, fmt.Sprintf("%s %q", input.variable, values[input.variable]))
	}
	boxSaid(stepContext, "gate inputs: %s", strings.Join(said, ", "))
	return gaps
}
