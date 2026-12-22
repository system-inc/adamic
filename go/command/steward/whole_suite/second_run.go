package whole_suite

import (
	"errors"
	"fmt"
	"time"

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
//
// A finding is what drops a wrong pass, so none waits on a second run it isn't about: the tests that failed are named
// before any second run starts, each pass's Finding is written as its own second run ends, and a run cut off, or a
// second run out of time (secondRunLimit), leaves the rest named as unanswered. What a box killed outright hadn't yet
// written is still lost.

// FlakyPackageRule is the rule of the Finding a run that reuses nothing makes for a package that failed fresh under a
// key the shared view holds a pass for, and passed when it was run once more, alone. A flake passes most of the time,
// so a pass recorded under its key later is no better than the one it contradicted, and the key is held as a key too
// narrow is.
const FlakyPackageRule = "FlakyPackage"

// UnansweredPackageRule is the rule of the Finding a run that reuses nothing makes for a package that failed fresh
// under a key the shared view holds a pass for, and has no second verdict: one past secondRunCap, one whose second
// run ended before its tests did or ran out of time, or one a run was cut off before answering. It isn't counted as
// a key too narrow, since a box that fails many packages at once makes many of these, and its key is held all the
// same, since any one of them may be one.
const UnansweredPackageRule = "UnansweredPackage"

// secondRunCap is the most packages one run runs again, in percent of those it keyed, and one at least: so many passes
// contradicted at once say something of the box or the change, and each second run takes as long as its package does.
const secondRunCap = 5

// A second run has the time to lay the tree and settle, build and vet it, secondRunSetup, and secondRunTimes what its
// package took the first time, beside every other: past that it hangs, or its box is too slow to say anything. Each
// one's limit is known before any starts, so all of a run's together, secondRunCap of them at most, are bounded too.
const (
	secondRunSetup = 10 * time.Minute
	secondRunTimes = 3
	// secondRunGrace is how long a second run told to stop has to end before it's killed.
	secondRunGrace = 30 * time.Second
)

// secondRunLimit is how long the second run of a package that took first the first time has.
func secondRunLimit(first time.Duration) time.Duration {
	return (secondRunSetup + secondRunTimes*first).Round(time.Second)
}

// What timeout exits with when its command ran past its limit: timedOutExit once it stopped, and killedExit when it had
// to be killed, which is also what it exits with when the box killed the command for its memory.
const (
	timedOutExit = 124
	killedExit   = 137
)

// limited is tool run by timeout, the image's coreutils', which stops it and every process it started at limit.
func limited(tool steward.Tool, limit time.Duration) steward.Tool {
	seconds := func(duration time.Duration) string { return fmt.Sprintf("%d", int(duration.Seconds())) }
	tool.Arguments = append(
		[]string{"--kill-after=" + seconds(secondRunGrace), seconds(limit), tool.Name},
		tool.Arguments...,
	)
	tool.Name = "timeout"
	return tool
}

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
	// secondUnanswered is a package past secondRunCap, or one whose second run ended without a verdict of it, or was
	// cut off before it could.
	secondUnanswered secondOutcome = "Unanswered"
)

// secondRun is one contradicted pass's second run: its outcome and, when it has none, why.
type secondRun struct {
	outcome secondOutcome
	why     string
}

// findContradicted hands write the Finding for each of contradicted, the passes keyed packages failed under, in their
// order, each as soon as its own is known: again runs each package once more, up to secondRunCap percent of the keyed,
// and what it says decides that one's rule (contradictedFinding). An error of again's is the run cut off: that pass and
// each after it is written as unanswered, saying so, and the error is answered then. An error of write's ends it.
func findContradicted(
	contradicted []verdictPass,
	keyed int,
	again func(pass verdictPass) (secondRun, error),
	write func(finding report.Finding) error,
) error {
	most := max(1, keyed*secondRunCap/100)
	var cutOff error
	for index, pass := range contradicted {
		second := secondRun{outcome: secondUnanswered, why: fmt.Sprintf("a run runs at most %d again", most)}
		if index < most && cutOff == nil {
			second, cutOff = again(pass)
		}
		if cutOff != nil {
			second = secondRun{outcome: secondUnanswered, why: fmt.Sprintf("the run was cut off first: %v", cutOff)}
		}
		if writeError := write(contradictedFinding(pass, second)); writeError != nil {
			return errors.Join(cutOff, writeError)
		}
	}
	return cutOff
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
// own before its packages, for limit at most, and says so and what came of it on the step's output. Its tests are
// counted nowhere, since the step's counts are the suite's. A second run that ends before its package does, at its
// limit, stopped by a signal or in a stage before the tests, is secondUnanswered with why, and the error is the run cut
// off.
func runAgain(
	stepContext *steward.Context,
	arguments []string,
	temporary string,
	directory string,
	limit time.Duration,
	pass verdictPass,
) (secondRun, error) {
	verdictsSaid(stepContext, "%s failed under a key holding a pass, so it runs once more, alone, for %s at most, to "+
		"tell a flake from a key too narrow; this run stays red whatever that says", pass.Package, limit)
	events := &suiteEvents{}
	tool := limited(suiteTool(runAgainScript, append(arguments, directory), temporary, events), limit)
	ran, runError := stepContext.RunTool(tool)
	events.flush()
	if runError != nil {
		if stepContext.Err() != nil {
			return secondRun{}, runError
		}
		return secondRun{outcome: secondUnanswered, why: fmt.Sprintf("timeout couldn't run it: %v", runError)}, nil
	}
	verdictsSaid(stepContext, "%s ran again alone: %d packages ok and %d FAIL, exited %d", pass.Package,
		events.packagesPassed, events.packagesFailed, ran.ExitCode)
	return secondRunOf(pass, events, ran.ExitCode, lastLine(ran.Lines()), limit), nil
}

// secondRunOf is what a second run of pass's package came to: its own end when its events hold it, and unanswered with
// why otherwise, the time it ran out of or how it exited and the last line said.
func secondRunOf(pass verdictPass, events *suiteEvents, exitCode int, last string, limit time.Duration) secondRun {
	passed, ended := events.endedPackages()[pass.Package]
	switch {
	case !ended && exitCode == timedOutExit:
		return secondRun{outcome: secondUnanswered, why: fmt.Sprintf("it ran out of time, %s", limit)}
	case !ended && exitCode == killedExit:
		return secondRun{outcome: secondUnanswered, why: fmt.Sprintf("it was killed, out of its %s or of memory",
			limit)}
	case !ended:
		return secondRun{outcome: secondUnanswered, why: fmt.Sprintf("it exited %d before its tests ended: %s",
			exitCode, last)}
	case passed && exitCode == 0:
		return secondRun{outcome: secondPassed}
	}
	return secondRun{outcome: secondFailed}
}
