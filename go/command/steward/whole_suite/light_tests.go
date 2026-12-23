package whole_suite

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// LightTestsName is the LightTests step's name, as the report, explain and --step say it.
const LightTestsName = "LightTests"

// LightTestsDescription says what verify's LightTests step checks.
const LightTestsDescription = "the tests of every package that needs no product built ahead and ends within a minute " +
	"pass, so a change that breaks a package it doesn't touch is red before it takes a place in the queue; each " +
	"package left to a merge is named last, with why; runs on a Local run alone, since a merge's " + TestsName +
	" runs the same tests"

// leftOutPath is the file leftOut is in, from the root.
const leftOutPath = "go/command/steward/whole_suite/light_tests.go"

// leftOut is why the step leaves each package it names to a merge, by its directory from the root. Every other package
// with tests runs, a new one too: one that needs a product fails here on its first day, and is then added.
var leftOut = map[string]string{
	"go/command/adamic":                 "needs its runtime products",
	"go/command/adamic_admission_delta": "needs the admission compiler, a product",
	"go/command/adamic_test262":         "needs the RegExp runner's runtime products",
	"go/compiler/bridge/typescript_go":  "takes 115 s",
	"go/compiler/lower":                 "takes over 3 minutes",
	"go/compiler/native":                "needs its runtime products, and takes over 3 minutes",
	"go/internal/split":                 "needs the oracle's compiling fixtures, a product",
	"go/internal/unicode_properties":    "takes 80 s",
	"go/internal/worker":                "needs the Workers' products",
	"go/progress/adapted_tree":          "takes over 3 minutes",
	"go/progress/lane":                  "takes over 3 minutes",
	"go/tests/oracle":                   "takes over 3 minutes",
}

// lightTestsLimit bounds the step's go test whole, builds and all, so tests that hang can't hold a push. It takes 150
// to 190 s on 16 cores. A package that hangs is ended first, by lightPackageLimit, which names its test.
const lightTestsLimit = 10 * time.Minute

// lightPackageLimit bounds each package's tests, as go test's own -timeout, whose longest takes 45 s.
const lightPackageLimit = 4 * time.Minute

// lightPrefix opens the name of the step's scratch in its scratch root (scratchRootOf).
const lightPrefix = "adamic-light-tests-"

// goneRule is the rule of a Finding for a package leftOut names that the tree doesn't have.
const goneRule = "LeftOutAndGone"

// lightScript runs the tests in bash from the tree's root, handed the block, the whole run's limit and each package's
// in seconds, then the packages. What the tests need of the image is laid first, as the suite lays it, but for the
// products, and an npm install the tree already holds is left as it is. Standard output holds go test's events alone,
// the file descriptor 3 it is moved to. A product test (TestProduct_*) builds what a merge settles ahead, so none runs.
var lightScript = fmt.Sprintf(`exec 3>&1 1>&2
. "$1/%[2]s" || exit %[1]d
. go/setup/sandboxed-job.sh || exit %[1]d
sandboxed_typescript_source || exit %[1]d
sandboxed_gate_inputs || exit %[1]d
for project in adamic/language/api adamic/language/typescript; do
	[ -d "$project/node_modules" ] || sandboxed_npm "$project" || exit %[1]d
done
limit=$2 each=$3
shift 3
exec timeout --kill-after=30 "$limit" go test -json -count=1 -timeout "${each}s" -skip '^TestProduct_' "$@" >&3 3>&-
`, environmentExit, environmentScript)

// LightTests is verify's LightTests step, its image read from block (Block on a box Loom lays): the tests of every
// package of the tree but those leftOut names, in the checkout a Local run judges, with nothing settled first and a
// scratch of the step's own. Each test that failed is a Finding, as Tests names it. It keeps no key and writes no pass,
// and nothing is left out of a later run for what it said.
//
// It skips every other run, since a merge's Tests runs the same tests. It is held NotNow on a box with no image, and
// when the whole run passes its limit with no test failed, since the machine may only be slow. A run that names a
// change apart from the checkout is refused: tests write beside themselves and ask git, and the change's copy is
// read-only and has no repository.
func LightTests(block string) func(stepContext *steward.Context) error {
	return lightTests(block, os.LookupEnv, leftOut)
}

// lightTests is LightTests with the variable naming the job's scratch read through lookup and the packages left out
// given, so a test names its own.
func lightTests(
	block string,
	lookup func(name string) (string, bool),
	leaves map[string]string,
) func(stepContext *steward.Context) error {
	return func(stepContext *steward.Context) error {
		if runReason := stepContext.RunReason(); runReason != report.RunReasonLocal {
			return steward.Skip(fmt.Sprintf("this run is %s: a merge's %s runs every package's tests, these among them",
				runReason, TestsName))
		}
		root, rootError := gate.JudgedRoot(stepContext)
		if rootError != nil {
			return rootError
		}
		if filepath.Clean(root) != filepath.Clean(stepContext.WorkingDirectory) {
			return steward.Refuse("this run names a change apart from the checkout, and tests can't run in its copy, " +
				"which is read-only and no repository; check the change out and run the step there")
		}
		if _, statError := os.Stat(filepath.Join(block, environmentScript)); statError != nil {
			return steward.NotNow(fmt.Sprintf("this box holds no image at %s (%v), and the tests run in the image's "+
				"toolchain; a box Loom lays for Adamic holds it", block, unwrapped(statError)))
		}
		packages, gone, listError := lightPackages(stepContext, leaves)
		if listError != nil {
			return listError
		}
		defer sayLeftOut(stepContext, leaves, gone)
		return runLight(stepContext, block, lookup, packages, gone)
	}
}

// lightPackages are the import paths of the tree's packages with tests but those leaves names, in go list's order, and
// the directories leaves names that no such package has. A listing go can't give is a refusal.
func lightPackages(stepContext *steward.Context, leaves map[string]string) (packages, gone []string, failed error) {
	var listed bytes.Buffer
	ran, runError := stepContext.RunTool(steward.Tool{
		Name: "go",
		Arguments: []string{"list", "-f",
			"{{if or .TestGoFiles .XTestGoFiles}}{{.Module.Path}} {{.ImportPath}}{{end}}", "./..."},
		Variables:      gate.Variables(""),
		StandardOutput: &listed,
	})
	if runError != nil {
		if stepContext.Err() != nil {
			return nil, nil, runError
		}
		return nil, nil, steward.Refuse(fmt.Sprintf("go couldn't list the tree's packages: %v", runError))
	}
	if ran.Failed() {
		return nil, nil, steward.Refuse(fmt.Sprintf("go list exited %d, so no test ran: %s", ran.ExitCode,
			lastLine(ran.Lines())))
	}
	found := map[string]bool{}
	for line := range strings.Lines(listed.String()) {
		module, importPath, isPackage := strings.Cut(strings.TrimSpace(line), " ")
		if !isPackage {
			continue
		}
		directory := strings.TrimPrefix(importPath, module+"/")
		if _, isLeft := leaves[directory]; isLeft {
			found[directory] = true
			continue
		}
		packages = append(packages, importPath)
	}
	for _, directory := range slices.Sorted(maps.Keys(leaves)) {
		if !found[directory] {
			gone = append(gone, directory)
		}
	}
	if len(packages) == 0 {
		return nil, nil, steward.Refuse("the tree has no package with tests to run, so nothing was judged")
	}
	return packages, gone, nil
}

// runLight runs packages' tests in lightScript, in a scratch of the step's own that it removes, and ends the step by
// what they said and by gone, the packages left out that the tree doesn't have.
func runLight(
	stepContext *steward.Context,
	block string,
	lookup func(name string) (string, bool),
	packages []string,
	gone []string,
) error {
	root := scratchRoot(stepContext, LightTestsName, lookup)
	scratch, scratchError := os.MkdirTemp(root, lightPrefix)
	if scratchError != nil {
		return steward.NotNow(fmt.Sprintf("this box can't make a scratch directory for the tests: %v", scratchError))
	}
	defer removeScratch(stepContext, LightTestsName, root, lightPrefix, scratch)
	seconds := func(limit time.Duration) string { return fmt.Sprintf("%d", int(limit.Seconds())) }
	events := &suiteEvents{}
	ran, runError := stepContext.RunTool(steward.Tool{
		Name: "bash",
		Arguments: slices.Concat([]string{"-c", lightScript, "adamic-light-tests", block, seconds(lightTestsLimit),
			seconds(lightPackageLimit)}, packages),
		Variables: suiteVariables(scratch),
		// As the suite runs: what sandboxed-job.sh lays goes under `TMPDIR`, inside the step's scratch.
		Unset:          []string{jobScratchVariable},
		StandardOutput: events,
	})
	events.flush()
	if runError != nil {
		if stepContext.Err() != nil {
			return runError
		}
		return steward.NotNow(fmt.Sprintf("bash couldn't run the tests on this box: %v", runError))
	}
	if countError := stepContext.TestsEnded(steward.TestsEnded{
		Passed:  events.passed,
		Failed:  events.failed,
		Skipped: events.skipped,
	}); countError != nil {
		return countError
	}
	// Ignored: a log that can't be written loses only what a person reads.
	fmt.Fprintf(stepContext.StandardOutput, "%s: %d packages ok and %d FAIL of %d, go test exited %d\n", LightTestsName,
		events.packagesPassed, events.packagesFailed, len(packages), ran.ExitCode)
	return lightOutcome(stepContext, ran, events, packages, gone)
}

// lightOutcome is how the tests end the step: red for each test that failed and each package gone, whatever else went
// wrong; refused when the image couldn't lay what they need; and NotNow when they were cut off with none failed.
func lightOutcome(
	stepContext *steward.Context,
	ran steward.ToolResult,
	events *suiteEvents,
	packages []string,
	gone []string,
) error {
	lines := []string{}
	for _, failed := range events.failures {
		if findingError := stepContext.Finding(failed.finding()); findingError != nil {
			return findingError
		}
		lines = append(lines, failed.place())
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: failed: %s\n", LightTestsName, failed.place())
	}
	for _, directory := range gone {
		finding := report.Finding{
			File: new(leftOutPath),
			Rule: goneRule,
			Message: directory + " is left out of the light tests, and the tree has no such package with tests: " +
				"take it off the list",
		}
		if findingError := stepContext.Finding(finding); findingError != nil {
			return findingError
		}
		lines = append(lines, finding.Message)
	}
	switch {
	case len(lines) > 0:
		return stepContext.Fail(report.Failure{
			Message: fmt.Sprintf("%d of the light tests failed or are listed wrong. If one says it needs a product "+
				"built ahead, or its package takes over a minute, a merge runs it: add the package to leftOut in %s, "+
				"with why", len(lines), leftOutPath),
			Lines: lines,
			Rerun: new("go tool steward verify --step " + LightTestsName),
		})
	case ran.ExitCode == 0:
		return nil
	case ran.ExitCode == environmentExit:
		return steward.Refuse("the image couldn't lay what the tests need, so none ran: " + lastLine(ran.Lines()))
	case ran.ExitCode == -1 || ran.ExitCode == timedOutExit || ran.ExitCode == killedExit:
		ended := events.endedPackages()
		cutOff := slices.DeleteFunc(slices.Clone(packages), func(importPath string) bool {
			_, isEnded := ended[importPath]
			return isEnded
		})
		return steward.NotNow(fmt.Sprintf("the light tests were cut off, after %s at most, with none failed and %d of "+
			"%d packages not ended: %s", lightTestsLimit, len(cutOff), len(packages), strings.Join(cutOff, " ")))
	}
	return stepContext.Fail(report.Failure{
		Message: fmt.Sprintf("go test exited %d, and its events name no test or package that failed", ran.ExitCode),
		Lines:   append(ran.Lines(), events.said...),
	})
}

// sayLeftOut says each package the step leaves to a merge, with why, a line each, last of all the step says. The
// scripts that ask the step repeat these lines at their own end (go/setup/steps-before-tests.sh).
func sayLeftOut(stepContext *steward.Context, leaves map[string]string, gone []string) {
	for _, directory := range slices.Sorted(maps.Keys(leaves)) {
		if slices.Contains(gone, directory) {
			continue
		}
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(stepContext.StandardOutput, "%s: not run: %s, %s\n", LightTestsName, directory, leaves[directory])
	}
}
