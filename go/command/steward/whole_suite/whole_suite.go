// Package whole_suite is verify's Products and Tests steps: on Loom's integrate road they run Adamic's whole suite over
// the commit a run judges, in one job on one machine, as the sealed recipe runs it green (#rn5cz2q, the Tests step's
// design). Products copies the commit, sets its tree up and settles the products its tests read (suite.go), and
// Tests builds, vets and tests that tree, so a merge's report says what each took (#xb1p5dr).
//
// The tree it tests is its own. The runner lays only the paths steward's build reads, and the library's copy of the
// change has read-only files and holds no `.git`, so neither holds what the suite reads and writes. Products copies the
// judged commit out of the history the runner laid, STEWARD_GIT_REPOSITORY, into a scratch of its own, a repository
// borrowing the history's objects, and each submodule the same way at its pin from the repositories the runner lays
// beside it, <history>/modules/<name>, level by level (copyCommit). Every submodule is then a repository at its pin,
// which sandboxed_repositories keeps as it is, so the tree needs no runner's manifest.
//
// Products' bash sources the box's image (/opt/adamic-block/environment.sh) and the tree's own
// go/setup/sandboxed-job.sh and runs the recipe up to its products settled, and Tests' bash takes the first one's state
// and runs the rest, its last command `go test -json`, whose events say each test's end (suiteEvents). Both run with
// the gate's variables every other step lays over its tools (suiteVariables): the
// oracle's result caches off and the WebAssembly System Interface (WASI) and wasmtime lanes on, so the merge gate
// runs the whole suite, its lanes' tools the image's, which Box holds a box without. The commit judged is the change
// on an Integrate, Loom's merge, and on a Preview, a pull request's test merge, and the base itself on a Warm or a
// ReleaseCandidate, main's tip. Any other run skips it. An Integrate, a Preview, a Warm or a ReleaseCandidate with no
// history laid is refused, never skipped: its verdict is one someone acts on, and a skip would let a merge land on a
// run whose suite never ran.
//
// With the runner's verdicts cache laid, each package with tests is keyed by its unit key, and an Integrate or a
// Preview leaves out every package whose key holds a pass recorded on main, while a Warm or a ReleaseCandidate runs
// them all and records each pass, an Integrate that passes whole records the pass of each package it ran, and a run
// that reuses nothing, a fill or a cold Integrate, one whose replay is None, says a key too narrow for each package
// that failed under a key holding a pass (verdict_plan.go). With none laid the suite runs whole.
//
// Each test binary writes go's test log, and once the suite has ended Tests holds what each package's own process
// read to its unit key and says what a key leaves out (test_reads.go). It reports, and changes no verdict.
//
// Box (box.go) is verify's first step on the same runs: in seconds, it reads whether the box holds what the suite
// needs, and holds the run not now naming each fix when it doesn't, so a box's gap never costs a whole suite.
package whole_suite

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/command/steward/gate"
)

// TestsName is the step's name.
const TestsName = "Tests"

// TestsDescription says what the step checks.
const TestsDescription = "Adamic's whole suite, run over the commit an Integrate, a Preview, a Warm or a " +
	"ReleaseCandidate judges, copied from the runner's history with its submodules at their pins, in the box's " +
	"image; every other run skips it"

// Block is where a box Loom lays for Adamic holds its image: the toolchain, the module and npm caches and the pinned
// TypeScript source, with the environment.sh a sealed job sources.
const Block = "/opt/adamic-block"

// environmentScript is the file under the block a sealed job sources first.
const environmentScript = "environment.sh"

// scratchPrefix opens the name of the two steps' scratch in its scratch root (scratchRootOf), and treeName and
// temporaryName are the tree copied into it and the temporary directory the suite's tools write in, beside the tree.
const (
	scratchPrefix = "adamic-tests-"
	treeName      = "tree"
	temporaryName = "tmp"
)

// The exits the suite's scripts end with for a stage before the tests, each one go test never exits with:
// gapExit is sandboxed_repositories' own for a tree the runner's lay didn't lay, the box's gap; environmentExit a
// preamble or install from the image that failed; listExit, productsExit, buildExit and vetExit the candidate's own
// stages, a listing of its packages with tests, its products settled, its build and its vet; and settingsExit a setup
// that left Products' shell with a setting Tests' wouldn't have (settingsKept).
const (
	gapExit         = 3
	environmentExit = 90
	listExit        = 91
	productsExit    = 92
	buildExit       = 93
	vetExit         = 94
	settingsExit    = 95
)

// OracleWasmtimeVariable turns on the oracle's second WebAssembly engine, wasmtime, in the tests that read it, as
// Loom's runner set it on each unit whose key named wasmtime.
const OracleWasmtimeVariable = "ADAMIC_ORACLE_WASMTIME"

// lanesSaid are the variables the suite's setup says once the image and sandboxed-job.sh are read, as its go test
// reads them: the gate's lanes and its uncached oracle, the wasmtime oracle, the WebAssembly System Interface
// (WASI) sysroot the image names, and the go flags.
var lanesSaid = []string{
	"ADAMIC_GATE_UNCACHED",
	"ADAMIC_TEST_WASI",
	"ADAMIC_ORACLE_WASI",
	"ADAMIC_GATE_COHERE",
	OracleWasmtimeVariable,
	wasiSysrootVariable,
	"GOFLAGS",
}

// productsStage settles the products the packages' tests read.
var productsStage = fmt.Sprintf("sandboxed_products $packages || exit %d\n", productsExit)

// buildStages build and vet the whole tree, whatever packages the run tests.
var buildStages = fmt.Sprintf("go build ./... || exit %d\ngo vet ./... || exit %d\n", buildExit, vetExit)

// testStage becomes the go test whose events the step reads.
const testStage = `exec go test -exec "bash '$7' '$8' '$PWD'" -json -count=1 -timeout 0 $packages >&3 3>&-
`

// suiteScript is the suite's whole recipe in bash, handed the tree and the block as $1 and $2, and the runner's caches
// as $3 to $6 (runnerCaches' goCacheArguments, then its productCacheArguments), and the test logs' wrapper and folder
// as $7 and $8 (testLogs' arguments). It is setupStages, productsStage, buildStages and testStage end to end. The two
// steps run it cut in two, productsScript and testsScript, from those same stages, a contradicted package's second run
// runs it whole for that package (runAgainScript), and every package's key holds all three (keyedScripts).
//
// Every stage before the tests writes on standard error, so standard output holds go test's events alone, the file
// descriptor 3 it is moved to. Each stage that fails ends the script with its own exit, so the step tells the box's gap
// from the candidate's red (stageOutcome). Once the image and sandboxed-job.sh are read, the runner's caches are laid
// back over what they set (goCacheScript, productCacheScript), and it says the lanes the tests run with (lanesSaid), so
// a run shows them as its go test reads them. The packages with tests are named `./<path>` from the tree's root, as
// sandboxed_products takes them, since go list names each package's directory whole. The tests run with -count=1: a
// cache lends compiled packages and settled products, never a test's verdict; a pass recorded on main under a package's
// unit key is the one verdict reused, and only through reusedStage. Each test binary runs through the wrapper, which
// has it write its test log in the folder.
var suiteScript = suiteScriptWith("", "")

// suiteScriptWith is the suite's recipe with two stages of its own, "" for the recipe without one: laying, run before
// the image's TypeScript source is copied, and choosing, run once the packages with tests are listed and before
// anything is built for them.
func suiteScriptWith(laying string, choosing string) string {
	return setupStages(laying, choosing) + productsStage + buildStages + testStage
}

// setupStages are the recipe's first stages, up to the packages with tests listed in `packages`, with laying and
// choosing where suiteScriptWith says.
func setupStages(laying string, choosing string) string {
	return fmt.Sprintf(`exec 3>&1 1>&2
tree=$1 block=$2
cd -P "$tree" || exit %[1]d
. "$block/%[2]s" || exit %[1]d
. go/setup/sandboxed-job.sh || exit %[1]d
%[5]s%[6]secho "suite:%[4]s"
sandboxed_repositories || exit %[1]d
%[8]ssandboxed_typescript_source || exit %[1]d
sandboxed_npm adamic/language/api adamic/language/typescript || exit %[1]d
listed=$(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' ./...) || exit %[3]d
packages=
for directory in $listed; do
	case "$directory" in
		"$PWD"/*) packages="$packages ./${directory#"$PWD"/}" ;;
		*) echo "go list named $directory, outside the tree $PWD"; exit %[3]d ;;
	esac
done
[ -n "$packages" ] || exit %[3]d
%[7]s`, environmentExit, environmentScript, listExit, variablesSaid(lanesSaid), goCacheScript(3, "suite"),
		productCacheScript(5, "suite"), choosing, laying)
}

// reusedStage takes the packages handed as $9 out of the packages with tests once they are listed, each `./<path>` as
// the list names it, space-separated: each is a package whose pass a fill of main or a landed Integrate recorded under
// the key it has here (verdict_plan.go), so neither its products nor its tests run. Handed none, it takes out none.
const reusedStage = `reused=" $9 " running=
for package in $packages; do
	case "$reused" in
		*" $package "*) ;;
		*) running="$running $package" ;;
	esac
done
packages=$running
`

// productsScript is the suite's recipe up to its products settled, for Products: suiteScript's arguments, the reused
// packages as $9 (reusedStage), and as $10 the file it leaves its state in for testsScript. A tree whose every package
// with tests leaves has no product to settle. It says how long the setup took, as sandboxed_products says the rest.
//
// The state (stateLeft) is all the recipe's stages may leave the ones after them. Their functions run in no later
// stage, and settingsKept holds them to changing no other setting of the shell.
var productsScript = settingsRead + setupStages("", reusedStage) + fmt.Sprintf(`echo "suite: set up in $SECONDS s"
if [ -n "$packages" ]; then
	%[1]selse
	echo "suite: every package with tests reuses its pass, so no product had to be built"
fi
%[2]s%[3]s || exit %[4]d
`, productsStage, settingsKept, stateLeft, environmentExit)

// settingsRead reads what a shell hands the programs it starts beside its variables, or runs its own words by: the
// file mask, the limits, the shell options, both kinds, and the exported functions.
const settingsRead = `settings() { umask; ulimit -a; set +o; shopt -p; declare -Fx; }
started=$(settings)
`

// settingsKept ends the script when one of those settings isn't what it was before the setup, naming each line that
// came. The state holds none of them, so Tests would test in another shell than the products settled in.
var settingsKept = fmt.Sprintf(`ended=$(settings)
if [ "$ended" != "$started" ]; then
	while IFS= read -r setting; do
		case $'\n'"$started"$'\n' in
			*$'\n'"$setting"$'\n'*) ;;
			*) echo "suite: the setup left the shell with $setting" ;;
		esac
	done <<< "$ended"
	echo "suite: a shell setting the setup changed doesn't reach the tests"
	exit %d
fi
`, settingsExit)

// stateLeft writes the state for stateTaken: every exported variable as declare writes it, quoted to be read back, the
// packages the tests run, and last a line that says the state is whole, so a file cut short anywhere isn't taken for
// one.
const stateLeft = `{ declare -px && declare -p packages && echo whole=yes; } > "${10}"`

// stateTaken drops every variable the script was started with and reads the state from $9, so what the setup unset
// stays unset. It ends the script on a state without its last line. Without that line's test, one cut right after
// `packages=` reads as naming no package, which is what a run that reuses every pass leaves.
var stateTaken = fmt.Sprintf(`unset packages whole $(compgen -e)
. "$9"
if [ "${whole-}" != yes ]; then
	echo "suite: the state the products settled in can't be read whole from $9"
	exit %d
fi
`, environmentExit)

// testsScript is the rest of the suite's recipe, for Tests, handed suiteScript's arguments and as $9 the file
// productsScript left its state in. It takes that state (stateTaken), so go builds, vets and tests in the shell the
// products were settled in. Packages named as none are every one reused, which the step holds the plan to
// (untestedFailure): the tree still builds and vets, and its go test isn't run, since go test named no package tests
// the directory it runs in.
var testsScript = fmt.Sprintf(`exec 3>&1 1>&2
cd -P "$1" || exit %[1]d
%[2]s%[3]s[ -n "$packages" ] || exit 0
%[4]s`, environmentExit, stateTaken, buildStages, testStage)

// suiteScripts are the scripts a key holds: the whole recipe, which a contradicted package's second run runs, and the
// two Products and Tests cut it into. Each cut holds lines the whole one doesn't, those that hand the state the
// products settled in from one shell to the next, and an edit to one of those changes what every test sees.
type suiteScripts struct {
	Whole    string `json:"whole"`
	Products string `json:"products"`
	Tests    string `json:"tests"`
}

// keyedScripts are the scripts the steps run, as every key holds them.
var keyedScripts = suiteScripts{Whole: suiteScript, Products: productsScript, Tests: testsScript}

// suiteLinesSaid is how many of the last lines a step's stages said, all but go test's events, the step says on its own
// output as it ends, so a person reading a run that passed sees how its tree was set up and built.
const suiteLinesSaid = 20

// stageWords say what failed for each of the candidate's own stages, as a Failure's message opens.
var stageWords = map[int]string{
	listExit:     "its packages with tests couldn't be listed",
	productsExit: "its products didn't settle",
	buildExit:    "it doesn't build",
	vetExit:      "go vet found a problem in it",
	settingsExit: "its setup changed a setting of the shell its tests wouldn't have",
}

// judgedCommit is the commit the run's suite runs over, the change commit on an Integrate or a Preview, and the base
// on a Warm or a ReleaseCandidate, which judge the base itself, main's tip; and the history it is copied from as a
// whole path, one the runner named relative read from the checkout as the library reads it. Any other run reason
// answers the skip the step returns, and an Integrate, a Preview, a Warm or a ReleaseCandidate missing the commit it
// names, or the history to copy it from, is refused.
func judgedCommit(stepContext *steward.Context) (string, string, error) {
	commit := ""
	runReason := stepContext.RunReason()
	switch runReason {
	case report.RunReasonIntegrate, report.RunReasonPreview:
		change, named := stepContext.ChangeCommit()
		if !named {
			return "", "", steward.Refuse(fmt.Sprintf("this %s judges a change, and %s is unset and the checkout's "+
				"HEAD can't be read", runReason, steward.VariableChangeCommit))
		}
		commit = change
	case report.RunReasonWarm, report.RunReasonReleaseCandidate:
		base := stepContext.BaseCommit()
		if base == nil {
			return "", "", steward.Refuse(fmt.Sprintf("this %s judges main's tip, and %s is unset", runReason,
				steward.VariableBaseCommit))
		}
		commit = *base
	default:
		return "", "", steward.Skip(fmt.Sprintf("this run is %s, which judges no integration, and the suite runs "+
			"for an Integrate, a Preview, a Warm or a ReleaseCandidate", runReason))
	}
	history := stepContext.GitRepository()
	if history == nil {
		// Refused rather than skipped: a skip lets the run pass on its other steps, and a merge would land, or a pull
		// request read ready, with no test run. Refused rather than NotNow, since a runner that lays no history lays
		// none the next time either, and Loom puts a NotNow integrate job back in line.
		return "", "", steward.Refuse(fmt.Sprintf("this %s names %s and %s is unset, so there is no history to copy "+
			"it from and Adamic's suite can't run; Loom's integrate road must lay %s for it", runReason, commit,
			steward.VariableGitRepository, steward.VariableGitRepository))
	}
	if filepath.IsAbs(*history) {
		return commit, *history, nil
	}
	return commit, filepath.Join(stepContext.WorkingDirectory, *history), nil
}

// runSuite runs testsScript in one bash over tree, handed given, suiteScript's arguments, and state, the file Products'
// bash left its state in, so everything the suite writes outside the tree is in the scratch too, but for what goes in
// the runner's caches, and reads its outcome (outcomeOf), the skip census's rows read from history. With a layer plan
// writes to, the passes of a suite that exited 0 are written there once it has ended, an Integrate's only when it
// passed whole (writePasses); and with a shared view plan compares with, each package that failed is compared with it
// (sayContradicted). The step's counts are said once, by TestsEnded, and its own line says what they don't: the
// packages, the commit and the suite's exit, then each test or package that failed, by name, since a finding is in the
// report alone, and the key each keyed one failed under (sayFailedKeys); and a run that compares names each package a
// merge would have reused the pass of (sayLaid). Last of all, once a suite no signal stopped has ended and its outcome
// is said, it says what each package read outside its key, by its test log in logs, read as the package ended
// (takenLogs), and the tree's keys (sayTestReads), so a red run's reader meets the failure before any read.
func runSuite(
	stepContext *steward.Context,
	commit string,
	history string,
	tree string,
	temporary string,
	state string,
	given []string,
	plan verdictPlan,
	logs testLogs,
	keys func() (audit_reads.Keys, error),
) error {
	taken := takeLogs(logs.folder, tree)
	events := &suiteEvents{packageEnded: taken.packageEnded}
	ran, runError := stepContext.RunTool(suiteTool(testsScript, append(slices.Clone(given), state), temporary, events))
	events.flush()
	taken.finish()
	if runError != nil {
		if stepContext.Err() != nil {
			return runError
		}
		return steward.NotNow(fmt.Sprintf("bash couldn't run the suite on this box: %v", runError))
	}
	// No test is counted replayed: a package reused from a pass recorded on main leaves the run whole, and its tests,
	// which the pass line doesn't count, are counted nowhere.
	if countError := stepContext.TestsEnded(steward.TestsEnded{
		Passed:  events.passed,
		Failed:  events.failed,
		Skipped: events.skipped,
	}); countError != nil {
		return countError
	}
	// Ignored: a log that can't be written loses only what a person reads.
	fmt.Fprintf(stepContext.StandardOutput, "%s: %d packages ok and %d FAIL, at %s, the suite exited %d\n", TestsName,
		events.packagesPassed, events.packagesFailed, commit, ran.ExitCode)
	for _, failed := range events.failures {
		// Ignored: as above.
		fmt.Fprintf(stepContext.StandardOutput, "%s: failed: %s\n", TestsName, failed.place())
	}
	sayFailedKeys(stepContext, plan, events)
	sayLaid(stepContext, plan, events)
	lines := ran.Lines()
	for _, line := range lines[max(0, len(lines)-suiteLinesSaid):] {
		// Ignored: as above.
		fmt.Fprintf(stepContext.StandardOutput, "%s: %s\n", TestsName, line)
	}
	again := func(pass verdictPass) (secondRun, error) {
		return runAgain(stepContext, slices.Clone(given), temporary, plan.keys[pass.Package].directory,
			secondRunLimit(events.failedPackages[pass.Package]), pass)
	}
	outcome := outcomeOf(stepContext, commit, history, ran, events, plan, again)
	if outcome == nil && ran.ExitCode == 0 && plan.layer != "" {
		writePasses(stepContext, plan, events)
	}
	if ran.ExitCode != -1 {
		sayTestReads(stepContext, taken, events, keys)
	}
	return outcome
}

// suiteTool is one bash running script, suiteScript or one cut from it, over arguments, its $1 on, with the suite's
// variables, its standard output, go test's events, read by events, nil for a script that runs no go test for them.
func suiteTool(script string, arguments []string, temporary string, events io.Writer) steward.Tool {
	return steward.Tool{
		Name:      "bash",
		Arguments: slices.Concat([]string{"-c", script, "adamic-tests"}, arguments),
		Variables: suiteVariables(temporary),
		// sandboxed-job.sh puts its caches and its TypeScript copy in the runner's scratch when one is named, which
		// would outlive the step's; without it they go under `TMPDIR`, inside the step's scratch.
		Unset:          []string{jobScratchVariable},
		StandardOutput: events,
	}
}

// suiteVariables are what the suite runs with over the run's own variables: the gate's (gate.Variables), as every
// other step lays them over its tools, so the WASI lanes run and the oracle's result caches answer no test that never
// ran, with the gate's go flags; the wasmtime oracle on, since Box holds a box without the wasmtime the tree pins; and
// the temporary directories the scratch's own. The WASI sysroot is the image's own, which its environment.sh names and
// Box holds a box without.
func suiteVariables(temporary string) map[string]string {
	variables := gate.Variables("")
	variables[OracleWasmtimeVariable] = "1"
	variables["TMPDIR"] = temporary
	variables["GOTMPDIR"] = temporary
	return variables
}

// variablesSaid is a shell line's words naming each variable of names with its value, ` <name>=${<name>-}` each.
func variablesSaid(names []string) string {
	var said strings.Builder
	for _, name := range names {
		said.WriteString(" " + name + "=${" + name + "-}")
	}
	return said.String()
}

// stageOutcome reads how a script of the suite's ended before its go test: NotNow for the box's gap and for a signal,
// as a box out of memory sends; a refusal when the image couldn't install what the tree needs; and a Failure for a
// stage of the candidate's own that failed. It is nil for any other exit, 0 and go test's own among them.
func stageOutcome(stepContext *steward.Context, commit string, ran steward.ToolResult) error {
	switch ran.ExitCode {
	case -1:
		return steward.NotNow(fmt.Sprintf("a signal stopped the suite before it ended, as a box out of memory does: "+
			"%s", lastLine(ran.Lines())))
	case gapExit:
		return steward.NotNow(fmt.Sprintf("the box's lay of %s left a gap sandboxed_repositories can't prove: %s",
			commit, lastLine(ran.Lines())))
	case environmentExit:
		return steward.Refuse(fmt.Sprintf("the box's image at the block couldn't set up %s's tree, so the suite "+
			"judged nothing: %s", commit, lastLine(ran.Lines())))
	}
	if words, isStage := stageWords[ran.ExitCode]; isStage {
		return stepContext.Fail(report.Failure{
			Message: fmt.Sprintf("%s at %s, so no test ran", words, commit),
			Lines:   ran.Lines(),
		})
	}
	return nil
}

// outcomeOf reads how the suite ended, as stageOutcome says for a stage before the tests. Once go test has run, each
// test it skipped is held to the skip census, its rows read from history (censusSkips); then at exit 0 a pass, the
// census's Failure aside, unless a package with tests neither ran nor reuses a pass (untestedFailure); and for go
// test's own failure a Finding for each test that failed, then a Failure naming them all. A go test that failed under a
// plan comparing with a shared view, a fill's or a cold Integrate's, is compared with it between the two
// (sayContradicted), again running each package that contradicts a pass once more, so a run cut off there has named
// every test that failed. Those fail the step whatever the second run says, a flake's among them.
func outcomeOf(
	stepContext *steward.Context,
	commit string,
	history string,
	ran steward.ToolResult,
	events *suiteEvents,
	plan verdictPlan,
	again func(pass verdictPass) (secondRun, error),
) error {
	if stageError := stageOutcome(stepContext, commit, ran); stageError != nil {
		return stageError
	}
	if censusError := censusSkips(stepContext, commit, history, events); censusError != nil {
		return censusError
	}
	if ran.ExitCode == 0 {
		if untested := untestedFailure(commit, events, plan); untested != nil {
			return stepContext.Fail(*untested)
		}
		// A Failure the census recorded ends the step Failed though it returns nil.
		return nil
	}
	listed := []string{}
	for _, failed := range events.failures {
		if findingError := stepContext.Finding(failed.finding()); findingError != nil {
			return findingError
		}
		listed = append(listed, failed.place())
	}
	if plan.compared != "" {
		if compareError := sayContradicted(stepContext, plan, events, again); compareError != nil {
			return compareError
		}
	}
	if len(listed) == 0 {
		return stepContext.Fail(report.Failure{
			Message: fmt.Sprintf("go test exited %d at %s, and its events name no test or package that failed",
				ran.ExitCode, commit),
			Lines: append(ran.Lines(), events.said...),
		})
	}
	return stepContext.Fail(report.Failure{
		Message: fmt.Sprintf("%d of Adamic's tests failed at %s", len(listed), commit),
		Lines:   listed,
	})
}

// untestedFailure is the Failure of a suite that exited 0 with a package's tests not run, nil when each package with
// tests ended here or reuses its pass. A script that loses packages, or a state that names none, exits 0 all the same,
// so an exit of 0 alone passes nothing. A run whose plan lists no package, one with no verdicts cache, reuses nothing
// and is held to one package having ended.
func untestedFailure(commit string, events *suiteEvents, plan verdictPlan) *report.Failure {
	accounted := events.endedPackages()
	if len(plan.withTests) == 0 && len(accounted) > 0 {
		return nil
	}
	for _, reused := range plan.reused {
		accounted[reused.importPath] = true
	}
	untested := []string{}
	for _, importPath := range plan.withTests {
		if _, isAccounted := accounted[importPath]; !isAccounted {
			untested = append(untested, importPath)
		}
	}
	switch {
	case len(plan.withTests) == 0:
		return &report.Failure{
			Message: fmt.Sprintf("no test ran at %s, though the suite exited 0: no package ended", commit),
		}
	case len(untested) > 0:
		return &report.Failure{
			Message: fmt.Sprintf("%d of the %d packages with tests neither ran nor reuse a pass at %s, though the "+
				"suite exited 0", len(untested), len(plan.withTests), commit),
			Lines: untested,
		}
	}
	return nil
}

// removeScratch removes stepName's scratch whole, the tree and everything the suite or go list wrote in it: the very
// path os.MkdirTemp answered, and only when it is a directory directly in root, the scratch root it was made in
// (scratchRootOf), named with prefix, so a path that isn't the step's own is never removed. A directory the suite left
// without its write bit is given it back and the removal asked again, since os.RemoveAll can't empty one. One that
// stays is said on output, the step's, since a directory left in the scratch root changes no verdict.
func removeScratch(output io.Writer, stepName string, root string, prefix string, scratch string) {
	if filepath.Dir(scratch) != filepath.Clean(root) || !strings.HasPrefix(filepath.Base(scratch), prefix) {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(output, "%s: the scratch %s stays: it isn't a %s* directory in %s\n",
			stepName, scratch, prefix, root)
		return
	}
	if os.RemoveAll(scratch) == nil {
		return
	}
	// Ignored: a directory the walk can't give back is one the removal below names.
	_ = filepath.WalkDir(scratch, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError == nil && entry.IsDir() {
			// Ignored: as above.
			_ = os.Chmod(path, 0o700)
		}
		return nil
	})
	if removeError := os.RemoveAll(scratch); removeError != nil {
		// Ignored: a log that can't be written loses only what a person reads.
		fmt.Fprintf(output, "%s: the scratch %s stays: %v\n", stepName, scratch, removeError)
	}
}

// lastLine is the last of a tool's lines that holds anything, "nothing said" when none does.
func lastLine(lines []string) string {
	for index := len(lines) - 1; index >= 0; index-- {
		if line := strings.TrimSpace(lines[index]); line != "" {
			return line
		}
	}
	return "nothing said"
}

// unwrapped is an error without the path an os call wraps it in, for a message that names the path itself.
func unwrapped(failure error) error {
	var pathError *fs.PathError
	if errors.As(failure, &pathError) {
		return pathError.Err
	}
	return failure
}
