package whole_suite

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// lightFixture is a checkout with a library, a package whose test needs a product nobody built, and the image's block.
type lightFixture struct {
	made  gate_fixture.Repository
	block string
}

// newLightFixture commits the fixture, its library's tests as given.
func newLightFixture(test *testing.T, libraryTests string) lightFixture {
	test.Helper()
	made := gate_fixture.NewRepository(test)
	tree := baseTree()
	tree["library/shape_test.go"] = libraryTests
	tree["heavy/heavy_test.go"] = "package heavy\n\nimport \"testing\"\n\n" +
		"func TestTheProduct(test *testing.T) { test.Fatal(\"the runtime is not built ahead\") }\n\n" +
		"func TestProduct_Runtime(test *testing.T) { test.Fatal(\"a product test ran\") }\n"
	made.Commit(tree)
	block := filepath.Join(test.TempDir(), "block")
	if makeError := os.Mkdir(block, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	layLaneTools(test, block, laneTools{
		sdk:      "27.0",
		wasmtime: "38.0.3",
		node:     "v24.19.0",
		inputs:   gateInputVariables(),
	})
	return lightFixture{made: made, block: block}
}

// verify runs LightTests, then passes, over the fixture's checkout for runReason, leaving out leaves.
func (fixture lightFixture) verify(
	runReason report.RunReason,
	leaves map[string]string,
	tools *steward.ToolRunner,
) gate_fixture.Verified {
	step := steward.Step{
		Name:  LightTestsName,
		Phase: report.PhaseTest,
		Run:   lightTests(fixture.block, noJobScratch, leaves),
	}
	variables := gate_fixture.GoVariables()
	variables[steward.VariableRunReason] = string(runReason)
	return fixture.made.VerifyGiven([]steward.Step{step, passes}, variables, gate_fixture.Given{Tools: tools})
}

// heavyIsLeft leaves the fixture's heavy package out.
var heavyIsLeft = map[string]string{"heavy": "needs a product"}

// Every package but those left out runs, each test that failed is a finding by its package and its name, and the step
// ends by naming what it left out and why. A package left out that the tree doesn't have is a finding too. Mutants: a
// failed test passed over; the packages left out unsaid; one that's gone passed over.
func TestLightTestsNamesWhatFailedAndWhatItLeftOut(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		run := newLightFixture(test, failingTests).verify(report.RunReasonLocal,
			map[string]string{"heavy": "needs a product", "moved/away": "slow"}, tools)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		said := []string{}
		for _, finding := range run.Findings {
			words, _, _ := strings.Cut(finding.Message, ";")
			said = append(said, finding.Rule+" "+words)
		}
		want := []string{
			"TestFailed TestSidesAreFive failed in standin/library",
			"TestFailed TestEachCorner/second failed in standin/library",
			"LeftOutAndGone moved/away is left out of the light tests, and the tree has no such package with tests: " +
				"take it off the list",
		}
		if !slices.Equal(said, want) {
			test.Errorf("the findings are %q, want %q\n%s", said, want, run.Said())
		}
		lines := strings.Split(run.StandardOutput, "\n")
		last := slices.IndexFunc(lines, func(line string) bool {
			return line == "LightTests: not run: heavy, needs a product"
		})
		if failed := slices.Index(lines, "LightTests: failed: standin/library TestSidesAreFive"); last < 0 ||
			failed < 0 || failed > last {
			test.Errorf("the step doesn't say the failed test and, after it, what it left out\n%s", run.Said())
		}
	})
}

// A package whose test needs a product built ahead, and that nobody left out, is red, and the failure says where it's
// listed. Mutant: such a failure passed over, and a package no quick check has run reads as passed.
func TestLightTestsIsRedForAPackageThatNeedsAProductAndIsntLeftOut(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		run := newLightFixture(test, passingTests).verify(report.RunReasonLocal, nil, tools)
		if run.ExitCode != 1 || len(run.Findings) != 1 || len(run.Failures) != 1 {
			test.Fatalf("verify exited %d with %d findings, want 1 with one\n%s", run.ExitCode, len(run.Findings),
				run.Said())
		}
		if !strings.HasPrefix(run.Findings[0].Message, "TestTheProduct failed in standin/heavy") ||
			!strings.Contains(run.Failures[0].Message, "add the package to "+leftOutPath) {
			test.Errorf("the run doesn't name the test and the list\n%s", run.Said())
		}
	})
}

// A tree whose light tests pass passes, with no product test run. Mutant: the product tests run, and one is red.
func TestLightTestsPassesAndRunsNoProductTest(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newLightFixture(test, passingTests)
		fixture.made.Commit(map[string]string{"library/product_test.go": "package shape\n\nimport \"testing\"\n\n" +
			"func TestProduct_Shape(test *testing.T) { test.Fatal(\"a product test ran\") }\n"})
		run := fixture.verify(report.RunReasonLocal, heavyIsLeft, tools)
		if run.ExitCode != 0 || stepEndedOf(run, LightTestsName) != LightTestsName+" Passed" ||
			!strings.Contains(run.StandardOutput, "LightTests: 1 packages ok and 0 FAIL of 1, go test exited 0") {
			test.Errorf("verify exited %d with %q, want 0 and Passed\n%s", run.ExitCode,
				stepEndedOf(run, LightTestsName), run.Said())
		}
	})
}

// A merge skips the step, saying its Tests runs the same tests, and so does every run but a person's or a push's.
// Mutant: the run's reason unread, and a merge runs the tests twice.
func TestLightTestsIsSkippedInAMerge(test *testing.T) {
	test.Parallel()
	fixture := newLightFixture(test, passingTests)
	for _, runReason := range []report.RunReason{report.RunReasonIntegrate, report.RunReasonPreview,
		report.RunReasonIntegrated} {
		run := fixture.verify(runReason, heavyIsLeft, noTools(test))
		want := LightTestsName + " Skipped this run is " + string(runReason) + ": a merge's Tests runs every " +
			"package's tests, these among them"
		if got := stepEndedOf(run, LightTestsName); run.ExitCode != 0 || got != want {
			test.Errorf("%s: verify exited %d with %q, want 0 and %q\n%s", runReason, run.ExitCode, got, want,
				run.Said())
		}
	}
}

// Tests cut off by the whole run's limit are no verdict: the step is held, naming the packages that hadn't ended,
// unless a test had failed by then, which stays red. Mutant: the limit's exit read as a pass.
func TestLightTestsCutOffIsNoPass(test *testing.T) {
	test.Parallel()
	passed := `{"Action":"pass","Package":"standin/library","Elapsed":1}` + "\n"
	failed := `{"Action":"fail","Package":"standin/library","Test":"TestSidesAreFour","Elapsed":1}` + "\n"
	for name, held := range map[string]struct {
		said     string
		exitCode int
		says     string
	}{
		"none failed": {said: passed, exitCode: 75, says: "1 of 2 packages not ended: standin/slow"},
		"one failed":  {said: failed, exitCode: 1, says: "TestSidesAreFour failed in standin/library"},
	} {
		tools := steward.ToolRunner{
			Find: func(name string) (string, error) { return "/stand-in/" + name, nil },
			Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
				says, code := held.said, timedOutExit
				if filepath.Base(command.Path) == "go" {
					says, code = "standin standin/library\nstandin standin/slow\n", 0
				}
				// Ignored: the words reach the step's own reader, which doesn't fail a write.
				_, _ = io.WriteString(command.StandardOutput, says)
				return steward.ToolExit{Code: code}, nil
			},
		}
		run := newLightFixture(test, passingTests).verify(report.RunReasonLocal, nil, &tools)
		if run.ExitCode != held.exitCode || !strings.Contains(run.Said(), held.says) {
			test.Errorf("%s: verify exited %d, want %d saying %q\n%s", name, run.ExitCode, held.exitCode, held.says,
				run.Said())
		}
	}
}

// Each package left to a merge says why, by a path from the root as the listing spells it.
func TestLightTestsSaysWhyEachPackageIsLeftOut(test *testing.T) {
	test.Parallel()
	leaves := leftOutOf(leftOutList)
	if len(leaves) == 0 {
		test.Fatal("the list names no package, so this test holds nothing")
	}
	for directory, why := range leaves {
		if strings.TrimSpace(why) == "" || !strings.HasPrefix(directory, "go/") ||
			filepath.Clean(directory) != directory {
			test.Errorf("%q is left out because %q", directory, why)
		}
	}
}
