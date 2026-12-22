package whole_suite

import (
	"fmt"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"
)

// A package that failed fresh under a key holding a pass is run once more, alone, in the same job: failed again, its
// key missed an input its tests read, and passed, one of its tests is a flake, or reads what another package's tests
// leave behind. The second run changes no verdict. The package failed, so the run is red and stays red, and the package
// gets no pass from it: a red is never run again until it's green. Nor does it decide what becomes of the pass. Loom's
// server drops the pass and holds its key on each of the three rules, so no pass is laid under that key until it moves
// (Adamic Loom's and Keys' ruling on #q8sf9t5): the second run shares the first one's box, products and temporary
// directory, so its answer names a cause and is never what a merge's safety rests on. It runs for a contradicted pass
// alone, so any other red costs nothing more.

// FlakyPackageRule is the rule of the Finding a run that reuses nothing makes for a package that failed fresh under a
// key the shared view holds a pass for, and passed when it was run once more, alone. A flake passes most of the time,
// so a pass recorded under its key later is no better than the one it contradicted, and the key is held as a key too
// narrow is.
const FlakyPackageRule = "FlakyPackage"

// UnansweredPackageRule is the rule of the Finding a run that reuses nothing makes for a package that failed fresh
// under a key the shared view holds a pass for, and has no second verdict: one past secondRunCap, or one whose second
// run ended before its tests did. It isn't counted as a key too narrow, since a box that fails many packages at once
// makes many of these, and its key is held all the same, since any one of them may be one.
const UnansweredPackageRule = "UnansweredPackage"

// secondRunCap is the most packages one run runs again, in percent of those it keyed, and one at least: so many passes
// contradicted at once say something of the box or the change, and each second run takes as long as its package does.
const secondRunCap = 5

// runAgainScript is suiteScript with $9, one package as `./<path>`, in place of every package with tests, so the second
// run takes the suite's own road, its image, products, variables and wrapper, for that package alone. The first run's
// copy of the TypeScript source is still in `TMPDIR`, where sandboxed-job.sh lays it with no runner's scratch named,
// and sandboxed_typescript_source refuses a copy it finds there unless the variable names it, so the script names it
// first.
var runAgainScript = suiteScriptWith(`[ ! -e "$TMPDIR/typescript-source" ] ||
	export ADAMIC_TYPESCRIPT_SOURCE="$TMPDIR/typescript-source"
`, "packages=\" $9\"\n")

// secondOutcome is what a second run said of its package.
type secondOutcome string

const (
	secondFailed secondOutcome = "Failed"
	secondPassed secondOutcome = "Passed"
	// secondUnanswered is a package past secondRunCap, or one whose second run ended without a verdict of it.
	secondUnanswered secondOutcome = "Unanswered"
)

// secondRun is one contradicted pass's second run: its outcome and, when it has none, why.
type secondRun struct {
	outcome secondOutcome
	why     string
}

// contradictedFindings are the Findings for contradicted, the passes keyed packages failed under, in their order: again
// runs each package once more, up to secondRunCap percent of the keyed, and what it says decides each one's rule
// (contradictedFinding). An error of again's, the run cut off, ends it.
func contradictedFindings(
	contradicted []verdictPass,
	keyed int,
	again func(pass verdictPass) (secondRun, error),
) ([]report.Finding, error) {
	most := max(1, keyed*secondRunCap/100)
	findings := []report.Finding{}
	for index, pass := range contradicted {
		second := secondRun{outcome: secondUnanswered, why: fmt.Sprintf("a run runs at most %d again", most)}
		if index < most {
			ran, againError := again(pass)
			if againError != nil {
				return nil, againError
			}
			second = ran
		}
		findings = append(findings, contradictedFinding(pass, second))
	}
	return findings, nil
}

// contradictedFinding is the Finding for a package that failed fresh under the key pass was recorded under, by what its
// second run said: a KeyTooNarrowRule when it failed again, a FlakyPackageRule when it passed, and an
// UnansweredPackageRule, saying why, when it has no second verdict. Its lines are the pass's `ok` line, then the pass
// itself, a word and its value to a line: `key <64 lowercase hex>`, `package <import path>` and `commit <40 lowercase
// hex>`, the commit the pass names. Loom's server reads the rule's name and those three strictly, in this order, to
// drop the pass and hold its key, and a rule it doesn't know holds nothing, so a change to any of them is a change to
// Loom's reader first.
func contradictedFinding(pass verdictPass, second secondRun) report.Finding {
	rule := KeyTooNarrowRule
	says := "it failed again when it ran alone, so the key holds too little of what its tests read"
	switch second.outcome {
	case secondPassed:
		rule = FlakyPackageRule
		says = "it passed when it ran again alone, so one of its tests is a flake, or reads what another package's " +
			"tests leave behind"
	case secondUnanswered:
		rule = UnansweredPackageRule
		says = "it has no second verdict (" + second.why + "), so either the key holds too little of what its tests " +
			"read or one of its tests is a flake"
	}
	return report.Finding{
		Rule: rule,
		Message: fmt.Sprintf("%s failed fresh under the key %s, which holds its pass recorded at %s: %s", pass.Package,
			pass.Key, pass.Commit, says),
		Lines: []string{pass.PassLine, "key " + pass.Key, "package " + pass.Package, "commit " + pass.Commit},
	}
}

// runAgain runs the package pass names once more, alone, over the tree the suite ran over, with arguments, the suite's
// own before its packages, and says so and what came of it on the step's output. Its tests are counted nowhere, since
// the step's counts are the suite's. A second run that ends before its package does, stopped by a signal or in a stage
// before the tests, is secondUnanswered with why, and the error is the run cut off.
func runAgain(
	stepContext *steward.Context,
	arguments []string,
	temporary string,
	directory string,
	pass verdictPass,
) (secondRun, error) {
	verdictsSaid(stepContext, "%s failed under a key holding a pass, so it runs once more, alone, to tell a flake "+
		"from a key too narrow; this run stays red whatever that says", pass.Package)
	events := &suiteEvents{}
	ran, runError := stepContext.RunTool(suiteTool(runAgainScript, append(arguments, directory), temporary, events))
	events.flush()
	if runError != nil {
		if stepContext.Err() != nil {
			return secondRun{}, runError
		}
		return secondRun{outcome: secondUnanswered, why: fmt.Sprintf("bash couldn't run it: %v", runError)}, nil
	}
	verdictsSaid(stepContext, "%s ran again alone: %d packages ok and %d FAIL, exited %d", pass.Package,
		events.packagesPassed, events.packagesFailed, ran.ExitCode)
	passed, ended := events.endedPackages()[pass.Package]
	switch {
	case !ended:
		return secondRun{outcome: secondUnanswered, why: fmt.Sprintf("it exited %d before its tests ended: %s",
			ran.ExitCode, lastLine(ran.Lines()))}, nil
	case passed && ran.ExitCode == 0:
		return secondRun{outcome: secondPassed}, nil
	}
	return secondRun{outcome: secondFailed}, nil
}
