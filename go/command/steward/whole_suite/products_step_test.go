package whole_suite

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// askedScripts are steps and tools with each script a step hands bash kept beside the name of the step running then, in
// order, for the test to ask once the run has ended.
func askedScripts(steps []steward.Step, tools *steward.ToolRunner) (
	[]steward.Step,
	*steward.ToolRunner,
	func() []string,
) {
	running := ""
	scripts := []string{}
	named := slices.Clone(steps)
	for index, step := range steps {
		named[index].Run = func(stepContext *steward.Context) error {
			running = step.Name
			return step.Run(stepContext)
		}
	}
	asking := *tools
	asking.Run = func(cancel context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
		if filepath.Base(command.Path) == "bash" && len(command.Arguments) >= 2 {
			scripts = append(scripts, running+" "+command.Arguments[1])
		}
		return tools.Run(cancel, command)
	}
	return named, &asking, func() []string { return scripts }
}

// endingBash is a runner whose every bash says said on standard error and ends with exitCode, running nothing, with
// the trees it was handed kept, for a test of what a step makes of an end and of its scratch.
func endingBash(exitCode int, said string) (*steward.ToolRunner, func() []string) {
	trees := []string{}
	tools := &steward.ToolRunner{
		Find: func(name string) (string, error) { return filepath.Join("/stand-in", name), nil },
		Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			if len(command.Arguments) >= 5 {
				trees = append(trees, command.Arguments[3])
			}
			// Ignored: the words reach RunTool's own writer, which doesn't fail a write.
			_, _ = io.WriteString(command.StandardError, said)
			return steward.ToolExit{Code: exitCode}, nil
		},
	}
	return tools, func() []string { return trees }
}

// scratchGone fails the test unless bash was handed count trees, each in a scratch that is gone.
func scratchGone(test *testing.T, name string, trees []string, count int) {
	test.Helper()
	if len(trees) != count {
		test.Errorf("%s: bash was handed the trees %q, want %d", name, trees, count)
	}
	for _, tree := range trees {
		if _, statError := os.Lstat(filepath.Dir(tree)); !errors.Is(statError, fs.ErrNotExist) {
			test.Errorf("%s: the scratch %s is still there (%v)", name, filepath.Dir(tree), statError)
		}
	}
}

// planned is the suite of block with plan as its plan, whatever the run asks, so it keys no tree.
func planned(block string, lookup func(name string) (string, bool), plan verdictPlan) *Suite {
	suite := newSuite(block, lookup, noKeys)
	suite.planOf = func(
		*steward.Context, string, string, string, string, string, runnerCaches,
		func(name string) (string, bool),
	) verdictPlan {
		return plan
	}
	return suite
}

// everyPackageReused is the plan of a merge whose one package with tests, the fixture's library, reuses its pass.
var everyPackageReused = verdictPlan{
	withTests: []string{libraryPackage},
	reused:    []reusedPackage{{importPath: libraryPackage, directory: "./library"}},
}

// settledIn are lines the state test's go/setup/sandboxed-job.sh runs as it is sourced and as its products settle: a
// variable the run was started with unset, and one no quoting may lose, a quote, a dollar, a newline and a backslash in
// it, set only once the products settle.
const settledIn = sandboxedJobStandIn + `unset SUITE_STALE
sandboxed_products() {
	export SUITE_SETTLED=$'a "quoted" $HOME\nand a back\\slash'
	echo "sandboxed-job: products settled for $*"
}
`

// readsTheState is a test of the library's that holds the state its products settled in: the variable they set, whole,
// and the one the setup unset still unset.
const readsTheState = "package shape\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n" +
	"func TestStateIsTheProducts(test *testing.T) {\n" +
	"\tif settled := os.Getenv(\"SUITE_SETTLED\"); settled != \"a \\\"quoted\\\" $HOME\\nand a back\\\\slash\" {\n" +
	"\t\ttest.Errorf(\"the products settled with %q\", settled)\n\t}\n" +
	"\tif stale, set := os.LookupEnv(\"SUITE_STALE\"); set {\n" +
	"\t\ttest.Errorf(\"the setup unset SUITE_STALE, and the test reads %q\", stale)\n\t}\n}\n"

// A merge's products settle in Products and its tests run in Tests, each step ending with its own seconds in the
// report: the first bash runs productsScript and says the products settled, once in the whole run, and the second runs
// testsScript, in the very state the first left, what the products set and what the setup unset. Mutants: the products
// settled by Tests (its step runs productsScript); Tests' script taking the packages from the state and no variable
// (what the products set is missing, and the stale one is read).
func TestTheTestsRunInTheStateTheirProductsSettledIn(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{
			"go/setup/sandboxed-job.sh": settledIn,
			"library/state_test.go":     readsTheState,
		})
		steps, asking, asked := askedScripts(suiteSteps(newSuite(fixture.block, noJobScratch, noKeys)), tools)
		run := verifyOnTheRoadWith(fixture, steps, report.RunReasonIntegrate, merge, asking,
			map[string]string{"SUITE_STALE": "stale"})
		if run.ExitCode != 0 || stepEndedOf(run, ProductsName) != ProductsName+" Passed" ||
			endedOf(run) != TestsName+" Passed" || !countsSaid(run.Said(), 2, 0, 0, 1, 0) {
			test.Fatalf("verify exited %d with %q and %q, want 0, both Passed and two tests passed\n%s",
				run.ExitCode, stepEndedOf(run, ProductsName), endedOf(run), run.Said())
		}
		want := []string{ProductsName + " " + productsScript, TestsName + " " + testsScript}
		if !slices.Equal(asked(), want) {
			test.Errorf("the steps ran the scripts\n%q\nwant\n%q", asked(), want)
		}
		settles := "sandboxed-job: products settled for ./library\n"
		if strings.Count(run.StandardError, settles) != 1 ||
			!strings.Contains(run.StandardOutput, "Products: "+settles) ||
			!strings.Contains(run.StandardOutput, "Products: suite: set up in ") {
			test.Errorf("the products didn't settle once, in Products, with the setup's time\n%s", run.Said())
		}
	})
}

// However Products ends but passed, the run doesn't pass, nothing runs after it, Tests is Skipped and the run says why,
// and the scratch is gone: products that didn't settle and packages that didn't list are the candidate's Failure, the
// box's gap and a signal hold the run not now, an image that can't set the tree up refuses it, and an exit no stage
// ends with fails it. Under --all, which goes on past a failure, Tests refuses for want of anything settled, and no
// test runs. Mutants: a stage's failure answered as a pass (Tests runs over products that never settled); a signal's
// end left out of stageOutcome (the run fails where it should be held); the scratch left when Products doesn't pass.
func TestNoRunPassesWhoseProductsDidntSettle(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	failed := TestsName + " Skipped after the run failed at " + ProductsName
	for _, row := range []struct {
		name     string
		bash     int
		exitCode int
		products string
		tests    string
		says     string
	}{
		{"products that didn't settle", productsExit, 1, " Failed", failed, "its products didn't settle at " + merge},
		{"packages that didn't list", listExit, 1, " Failed", failed, "couldn't be listed at " + merge},
		{"an exit of no stage", 7, 1, " Failed", failed, "the products' script exited 7 at " + merge},
		{"the box's gap", gapExit, 75, " Skipped", TestsName + " Skipped", "not now, said " + ProductsName + ": "},
		{"a signal", -1, 75, " Skipped", TestsName + " Skipped", "not now, said " + ProductsName + ": a signal"},
		{"the image", environmentExit, 2, " Skipped", TestsName + " Skipped", "refused by " + ProductsName + ": "},
	} {
		tools, trees := endingBash(row.bash, "the last words\n")
		run := verifySuite(fixture, fixture.block, report.RunReasonIntegrate, merge, tools)
		if run.ExitCode != row.exitCode || stepEndedOf(run, ProductsName) != ProductsName+row.products ||
			endedOf(run) != row.tests || !strings.Contains(string(run.Report), row.says) {
			test.Errorf("%s: verify exited %d with %q and %q, want %d with %q and %q, its report saying %q\n%s",
				row.name, run.ExitCode, stepEndedOf(run, ProductsName), endedOf(run), row.exitCode,
				ProductsName+row.products, row.tests, row.says, run.Said())
		}
		scratchGone(test, row.name, trees(), 1)
	}
	tools, trees := endingBash(productsExit, "the last words\n")
	variables := gate_fixture.Integrating(gate_fixture.GoVariables(), fixture.base, merge)
	variables[steward.VariableRunReason] = string(report.RunReasonIntegrate)
	variables[steward.VariableGitRepository] = filepath.Join(fixture.made.Root, ".git")
	run := fixture.made.VerifyGiven(append(suiteSteps(newSuite(fixture.block, noJobScratch, noKeys)), passes),
		variables, gate_fixture.Given{Tools: tools, Arguments: []string{"--all"}})
	if run.ExitCode != 1 || endedOf(run) != TestsName+" Skipped" ||
		!strings.Contains(run.Said(), "no test ran, since Products settled nothing for Tests to run on") {
		test.Errorf("under --all verify exited %d with %q, want 1 and Tests refused for want of products\n%s",
			run.ExitCode, endedOf(run), run.Said())
	}
	scratchGone(test, "--all", trees(), 1)
}

// A run whose Products settled and whose Tests never started doesn't pass: End turns its 0 into a refusal, says no test
// ran, and removes the scratch Tests would have. A run that failed elsewhere keeps its own exit, and one whose Tests
// ran is left as it is. A run asked for Tests alone is refused, and runs nothing. Mutants: End answering the exit it
// was given (the run passes); End leaving the scratch; Tests skipping where it has nothing settled (the run passes).
func TestARunWhoseTestsNeverStartDoesntPass(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	for _, row := range []struct {
		name  string
		steps int
		given int
		want  int
		says  string
		trees int
	}{
		{"Products alone", 1, 0, unstartedExit, "steward: refused: Products settled for " + merge +
			" and Tests never started, so no test ran\n", 1},
		{"Products alone, failed elsewhere", 1, 1, 1, "", 1},
		{"both", 2, 0, 0, "", 2},
	} {
		suite := planned(fixture.block, noJobScratch, everyPackageReused)
		tools, trees := endingBash(0, "")
		run := verifyOnTheRoad(fixture, suiteSteps(suite)[:row.steps], report.RunReasonIntegrate, merge, tools)
		if run.ExitCode != 0 {
			test.Errorf("%s: the library's run exited %d, want 0\n%s", row.name, run.ExitCode, run.Said())
		}
		var said strings.Builder
		if ended := suite.End(row.given, &said); ended != row.want || !strings.Contains(said.String(), row.says) {
			test.Errorf("%s: End answered %d for %d saying %q, want %d and %q", row.name, ended, row.given,
				said.String(), row.want, row.says)
		}
		scratchGone(test, row.name, trees(), row.trees)
	}
	suite := newSuite(fixture.block, noJobScratch, noKeys)
	run := verifyOnTheRoad(fixture, suiteSteps(suite)[1:], report.RunReasonIntegrate, merge, noTools(test))
	if run.ExitCode != 2 || !strings.Contains(string(run.Report), "refused by Tests: no test ran, since Products") {
		test.Errorf("a run asked for Tests alone exited %d, want 2 saying no test ran\n%s", run.ExitCode, run.Said())
	}
}

// Products says how long the setup, the find pass and each wave took, in order and whole, however much the packages'
// own output says between them, and each once. Mutant: the times read from the last lines a Failure keeps, and the
// setup's and the find pass's are gone.
func TestProductsSayWhatEachStageTook(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	took := []string{
		"suite: set up in 41 s",
		"sandboxed-job: products: the find pass over 121 packages in 230 s: 700 found, 40 missing, each named in x",
		"sandboxed-job: products: wave 1 of 2 settled in 310 s, 25 packages",
		"sandboxed-job: products: wave 2 of 2 settled in 95 s, 7 packages",
	}
	chatter := strings.Repeat("a package's own line\n", 100)
	tools, _ := endingBash(0, strings.Join(took, "\n"+chatter)+"\n"+chatter)
	suite := planned(fixture.block, noJobScratch, everyPackageReused)
	run := verifyOnTheRoad(fixture, suiteSteps(suite), report.RunReasonIntegrate, merge, tools)
	want := "Products: " + strings.Join(took, "\nProducts: ") + "\nProducts: a package's own line\n"
	if run.ExitCode != 0 || strings.Count(run.StandardOutput, want) != 1 {
		test.Errorf("verify exited %d, want 0 with its output saying once\n%s\n%s", run.ExitCode, want, run.Said())
	}
	if !strings.Contains(run.StandardOutput, "Products: the tree copied and its packages keyed in ") {
		test.Errorf("Products doesn't say what copying and keying the tree took\n%s", run.Said())
	}
}

// brokenPackage is a package with no tests that doesn't build, so no key's pass can stand for it.
var brokenPackage = map[string]string{
	"broken/broken.go": "package broken\n\n// Broken is no number.\nfunc Broken() int { return \"one\" }\n",
}

// A merge whose every package reuses its pass settles no product, and Products says so, and its tree still builds and
// vets, with no test run: one that builds passes, and one with a package that doesn't build fails in Tests. The plan is
// the test's own, every package with tests reused, so the run keys no tree: which passes a merge reuses is
// TestWholeSuiteMergeReusesThePassMainsFillWrote's. Mutants: Products silent when it had nothing to settle; Tests
// ending before the build when no package runs (the broken merge passes).
func TestAMergeThatReusesEveryPackageStillBuildsAndVets(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		broken := maps.Clone(brokenPackage)
		broken[judgedPath] = "broken\n"
		for _, row := range []struct {
			name     string
			files    map[string]string
			exitCode int
			tests    string
		}{
			{"a merge that builds", map[string]string{judgedPath: "merge\n"}, 0, TestsName + " Passed"},
			{"a merge that doesn't", broken, 1, TestsName + " Failed"},
		} {
			merge := fixture.made.Commit(row.files)
			suite := planned(fixture.block, noJobScratch, everyPackageReused)
			run := verifyOnTheRoad(fixture, suiteSteps(suite), report.RunReasonIntegrate, merge, tools)
			if run.ExitCode != row.exitCode || stepEndedOf(run, ProductsName) != ProductsName+" Passed" ||
				endedOf(run) != row.tests || !countsSaid(run.StandardOutput, 0, 0, 0, 0, 0) {
				test.Errorf("%s exited %d with %q and %q, want %d with Products Passed, %q and no test run\n%s",
					row.name, run.ExitCode, stepEndedOf(run, ProductsName), endedOf(run), row.exitCode, row.tests,
					run.Said())
			}
			nothing := "Products: suite: every package with tests reuses its pass, so no product had to be built\n"
			if !strings.Contains(run.StandardOutput, nothing) ||
				strings.Contains(run.StandardError, "products settled for") {
				test.Errorf("%s settled products, or doesn't say %q\n%s", row.name, nothing, run.Said())
			}
			if row.exitCode == 1 && (len(run.Failures) != 1 ||
				!strings.HasPrefix(run.Failures[0].Message, "it doesn't build at "+merge)) {
				test.Errorf("%s failed with %v, want the one saying it doesn't build\n%s", row.name, run.Failures,
					run.Said())
			}
			// The next merge is made on this one, so it is the base's next as a merge must be.
			fixture.base = merge
		}
	})
}

// A suite that exits 0 passes only when each package with tests ended here or reuses its pass: one that ended none
// under a plan that reuses some fails naming the rest, and so does one that lost a package while others ended. With no
// verdicts cache no package is reused, so one that ended none fails. Mutants: the check dropped (all but the first row
// pass); a run held only to some package having ended (the lost package passes).
func TestASuiteThatLeavesAPackageUntestedDoesntPass(test *testing.T) {
	test.Parallel()
	const other = "standin/other"
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	someReused := verdictPlan{withTests: []string{libraryPackage, other}, reused: everyPackageReused.reused}
	untested := "1 of the 2 packages with tests neither ran nor reuse a pass at " + merge +
		", though the suite exited 0"
	for _, row := range []struct {
		name     string
		plan     verdictPlan
		exitCode int
		says     string
	}{
		{"every package reused", everyPackageReused, 0, ""},
		{"some reused and none ended", someReused, 1, untested},
		{"no verdicts cache and none ended", verdictPlan{}, 1, "no test ran at " + merge},
	} {
		tools, _ := endingBash(0, "")
		suite := planned(fixture.block, noJobScratch, row.plan)
		run := verifyOnTheRoad(fixture, suiteSteps(suite), report.RunReasonIntegrate, merge, tools)
		said := ""
		if len(run.Failures) == 1 {
			said = run.Failures[0].Message
		}
		if run.ExitCode != row.exitCode || !strings.HasPrefix(said, row.says) || (row.says == "") != (said == "") {
			test.Errorf("%s: verify exited %d failing with %q, want %d and %q\n%s", row.name, run.ExitCode, said,
				row.exitCode, row.says, run.Said())
		}
	}
	ended := &suiteEvents{passedPackages: map[string]string{other: "ok  \t" + other + "\t0.1s"}}
	if failure := untestedFailure(merge, ended, someReused); failure != nil {
		test.Errorf("a package reused and the other ended is the failure %+v, want none", *failure)
	}
	nothingReused := verdictPlan{withTests: someReused.withTests}
	failure := untestedFailure(merge, ended, nothingReused)
	if failure == nil || failure.Message != untested || !slices.Equal(failure.Lines, []string{libraryPackage}) {
		test.Errorf("a package lost while another ended is the failure %+v, want %q naming %s", failure, untested,
			libraryPackage)
	}
}

// sweepScript leaves a state as Products does (stateLeft) over one variable and two packages, then takes the file cut
// at every byte as Tests does (stateTaken), each in a shell of its own, and says how short each cut it took was, with
// the packages it named, and how many it refused. It is handed a directory of the test's own.
var sweepScript = `exec 2> /dev/null
unset $(compgen -e)
export SUITE_QUOTED=$'a "quoted" $HOME\nand a back\\slash'
packages=" ./library ./other"
set -- 1 2 3 4 5 6 7 8 "$1/cut" "$1/state"
` + stateLeft + ` || exit 1
IFS= read -r -d '' state < "${10}"
refused=0
for ((length = 0; length <= ${#state}; length++)); do
	printf %s "${state:0:length}" > "$9" || exit 1
	if ! (
		exec 3>&1 > /dev/null
		` + stateTaken + `		echo "taken $((${#state} - length)) short:$packages" >&3
	); then
		refused=$((refused + 1))
	fi
done
echo "refused $refused of $((${#state} + 1))"
`

// A state cut short anywhere is refused, right after `packages=` too, where it reads as naming no package: only the
// whole file is taken, and the file without its last newline, which says all the whole one does. Mutant: the state
// taken by whether it names packages, and not by its last line (the cut after `packages=` is taken).
func TestAStateCutShortIsRefused(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
		directory := test.TempDir()
		said := ""
		sweep := steward.Step{Name: TestsName, Phase: report.PhaseTest, Run: func(stepContext *steward.Context) error {
			ran, runError := stepContext.RunTool(steward.Tool{
				Name:      "bash",
				Arguments: []string{"-c", sweepScript, "sweep", directory},
			})
			said = string(ran.Output)
			return runError
		}}
		run := verifyOnTheRoad(fixture, []steward.Step{sweep}, report.RunReasonIntegrate, merge, tools)
		taken, last, _ := strings.Cut(said, "refused ")
		refused, cuts := 0, 0
		_, scanError := fmt.Sscanf(last, "%d of %d\n", &refused, &cuts)
		if run.ExitCode != 0 || taken != "taken 1 short: ./library ./other\ntaken 0 short: ./library ./other\n" ||
			scanError != nil || cuts < 100 || refused != cuts-2 {
			test.Errorf("the sweep exited %d saying\n%s\nwant the whole state and the one without its newline taken, "+
				"and every other cut refused (%v)\n%s", run.ExitCode, said, scanError, run.Said())
		}
	})
}

// A setup that changes a setting the state doesn't hold fails the run in Products, naming the setting, and no test
// runs: the file mask, a limit, a shell option of either kind and an exported function, set as the setup is sourced or
// as the products settle. Mutant: the settings never compared (each run passes, its tests in another shell than its
// products).
func TestASetupMayChangeNoSettingTheTestsWouldntHave(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		for _, row := range []struct {
			name  string
			lines string
			says  string
		}{
			{"the file mask", "umask 077\n", "0077"},
			{"a limit", "ulimit -S -n 256\n", "(-n) 256"},
			{"an option of set", "set -f\n", "set -o noglob"},
			{"an option of shopt", "shopt -s nullglob\n", "shopt -s nullglob"},
			{"an exported function", "helper() { :; }\nexport -f helper\n", "declare -fx helper"},
			{"the file mask as the products settle", "sandboxed_products() { umask 077; }\n", "0077"},
		} {
			merge := fixture.made.Commit(map[string]string{
				"go/setup/sandboxed-job.sh": sandboxedJobStandIn + row.lines,
			})
			run := verifySuite(fixture, fixture.block, report.RunReasonIntegrate, merge, tools)
			named := false
			for line := range strings.Lines(run.StandardError) {
				named = named || strings.HasPrefix(line, "suite: the setup left the shell with ") &&
					strings.HasSuffix(line, row.says+"\n")
			}
			if run.ExitCode != 1 || stepEndedOf(run, ProductsName) != ProductsName+" Failed" || !named ||
				endedOf(run) != TestsName+" Skipped after the run failed at "+ProductsName ||
				len(run.Failures) != 1 || !strings.HasPrefix(run.Failures[0].Message, stageWords[settingsExit]) {
				test.Errorf("%s: verify exited %d with %q and %q, failing with %v, want 1 with Products Failed "+
					"naming %q\n%s", row.name, run.ExitCode, stepEndedOf(run, ProductsName), endedOf(run),
					run.Failures, row.says, run.Said())
			}
			// The next merge is made on this one, so it is the base's next as a merge must be.
			fixture.base = merge
		}
	})
}

// Every key holds the scripts the steps run, the whole recipe and the two it is cut into, each on its own: an edit to
// any one of them moves the gate inputs, so no pass made by the old one is reused. Mutants: the script Products runs
// left out of the key; the script Tests runs left out of it.
func TestAnEditToEitherStepsScriptMovesEveryKey(test *testing.T) {
	test.Parallel()
	if want := (suiteScripts{Whole: suiteScript, Products: productsScript, Tests: testsScript}); keyedScripts != want {
		test.Fatalf("the keys hold the scripts\n%q\nwant the ones the steps run\n%q", keyedScripts, want)
	}
	fixture := newSuiteFixture(test)
	change := gate.Change{Base: fixture.base, Candidate: fixture.base,
		Repository: filepath.Join(fixture.made.Root, ".git")}
	held := map[string]string{}
	const edit = "# edited\n"
	for _, row := range []struct {
		name  string
		edits suiteScripts
	}{
		{"nothing", suiteScripts{}},
		{"the whole recipe", suiteScripts{Whole: edit}},
		{"Products' script", suiteScripts{Products: edit}},
		{"Tests' script", suiteScripts{Tests: edit}},
	} {
		scripts := suiteScripts{
			Whole:    keyedScripts.Whole + row.edits.Whole,
			Products: keyedScripts.Products + row.edits.Products,
			Tests:    keyedScripts.Tests + row.edits.Tests,
		}
		inputs, inputsError := gateInputsOf(change, scripts)
		if inputsError != nil {
			test.Fatal(inputsError)
		}
		if other, same := held[inputs]; same {
			test.Errorf("the gate inputs are the same with %s edited as with %s edited", row.name, other)
		}
		held[inputs] = row.name
	}
}
