package go_checks

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Each test builds a module of a few lines in a repository of its own (gate_fixture) and runs Build or Vet over its
// checkout through gate_fixture.EachRunner: replaying what the real go said over the same module, recorded in
// testdata/tool_runs by J-htr7txs, and, with `ADAMIC_STEWARD_REAL_TOOLS=1`, with the real go, handed
// gate_fixture's GoVariables, which builds it from itself and the standard library alone and fetches nothing.

// goModule is the fixture's go.mod. Its name is a stand-in, as gate_fixture's project's is, so the package reads to
// the compiler census as no consumer of the compiler.
const goModule = "module standin\n\ngo 1.22\n"

// thingPath is the fixture's one package's file.
const thingPath = "thing/thing.go"

// thingClean is a file that builds and vets clean. Its line 5 is the sum's return.
const thingClean = "package thing\n" +
	"\n" +
	"// Sum is the sum of its two arguments.\n" +
	"func Sum(left int, right int) int {\n" +
	"\treturn left + right\n" +
	"}\n"

// thingUndefined is thingClean with line 5 naming a variable nothing declares, a compile error.
var thingUndefined = strings.Replace(thingClean, "left + right", "left + missing", 1)

// sayPath is a second file of the package, which prints.
const sayPath = "thing/say.go"

// sayWrongVerb prints a string with %d, which compiles and which go vet's printf check names at line 7.
const sayWrongVerb = "package thing\n" +
	"\n" +
	"import \"fmt\"\n" +
	"\n" +
	"// Say prints a number.\n" +
	"func Say() {\n" +
	"\tfmt.Printf(\"%d\", \"x\")\n" +
	"}\n"

// sayRightVerb is sayWrongVerb with the verb its argument wants.
var sayRightVerb = strings.Replace(sayWrongVerb, "%d", "%s", 1)

// thingTestPath is the package's test file.
const thingTestPath = "thing/thing_test.go"

// thingTestUndefined is a test whose line 6 names a variable nothing declares, so it doesn't compile.
const thingTestUndefined = "package thing\n" +
	"\n" +
	"import \"testing\"\n" +
	"\n" +
	"func TestSum(test *testing.T) {\n" +
	"\tif Sum(1, 2) != missing {\n" +
	"\t\ttest.Error(\"wrong sum\")\n" +
	"\t}\n" +
	"}\n"

// brokenPath is a file built only under the tag broken, and which doesn't compile when it is.
const brokenPath = "thing/broken.go"

// brokenTagged is brokenPath's content.
const brokenTagged = "//go:build broken\n" +
	"\n" +
	"package thing\n" +
	"\n" +
	"var broken int = \"not a number\"\n"

// checkoutPath is a file of the package that names the checkout it was made in.
const checkoutPath = "thing/checkout.go"

// newModule is a repository holding the fixture's module, thingClean and files, committed, and that commit's name.
// Its package holds checkoutPath, so its content is this checkout's alone: under the gate's -trimpath go keys a
// package's vet by its content and never its directory, so without it a run over the same files in another checkout
// answers this one from go's cache, its diagnostics naming that checkout's paths in place of this one's.
func newModule(test *testing.T, files map[string]string) (gate_fixture.Repository, string) {
	test.Helper()
	made := gate_fixture.NewRepository(test)
	tree := map[string]string{
		"go.mod":     goModule,
		thingPath:    thingClean,
		checkoutPath: "package thing\n\n// This checkout is " + made.Root + ".\n",
	}
	maps.Copy(tree, files)
	return made, made.Commit(tree)
}

// buildStep and vetStep are Build and Vet as verify holds them.
var (
	buildStep = steward.Step{Name: BuildName, Phase: report.PhaseBuild, Run: Build, Description: BuildDescription}
	vetStep   = steward.Step{Name: VetName, Phase: report.PhaseCheck, Run: Vet, Description: VetDescription}
)

// withChange is a copy of variables with the runner's base and candidate set to the change from base to candidate.
func withChange(variables map[string]string, base string, candidate string) map[string]string {
	changed := maps.Clone(variables)
	changed[steward.VariableBaseCommit] = base
	changed[steward.VariableChangeCommit] = candidate
	return changed
}

// endings are how each step of run ended, in the report's order.
func endings(run gate_fixture.Verified) []string {
	ended := make([]string, 0, len(run.StepsEnded))
	for _, stepEnded := range run.StepsEnded {
		ended = append(ended, stepEnded.Ended())
	}
	return ended
}

// A compile error in a package's file is Build's red: one finding at the file and line go names, and a failure
// naming the module, exit 1. With the error fixed the same step passes. Mutant: Build returns nil without running go,
// and the error passes.
func TestBuildFailsACompileErrorAtItsLine(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools}
		made, base := newModule(test, nil)
		broken := made.Commit(map[string]string{thingPath: thingUndefined})
		run := made.VerifyGiven([]steward.Step{buildStep}, withChange(gate_fixture.GoVariables(), base, broken), given)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d over a compile error, want 1\n%s", run.ExitCode, run.Said())
		}
		if got, want := gate_fixture.Places(run.Findings), []string{thingPath + ":5 Build"}; !slices.Equal(got, want) {
			test.Errorf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
		if len(run.Failures) != 1 || !strings.HasPrefix(run.Failures[0].Message, "go build -o ") ||
			!strings.Contains(run.Failures[0].Message, "./... failed at 1 place in the tree") {
			test.Errorf("the failures are %v, want one saying go build failed at one place\n%s", run.Failures,
				run.Said())
		}
		if got, want := endings(run), []string{BuildName + " Failed"}; !slices.Equal(got, want) {
			test.Errorf("the steps ended %v, want %v", got, want)
		}
		fixed := made.Commit(map[string]string{thingPath: thingClean})
		run = made.VerifyGiven([]steward.Step{buildStep}, withChange(gate_fixture.GoVariables(), broken, fixed), given)
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Errorf("verify exited %d with findings or failures over the fixed file, want 0 and none\n%s",
				run.ExitCode, run.Said())
		}
	})
}

// A wrong printf verb in a changed file compiles, so Build passes, and is Vet's red: one finding at its line, exit 1.
// With the verb right both pass. Mutant: Vet runs go build in place of go vet, and the verb passes.
func TestVetFailsAWrongPrintfVerbAtItsLine(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools}
		made, base := newModule(test, nil)
		wrong := made.Commit(map[string]string{sayPath: sayWrongVerb})
		steps := []steward.Step{buildStep, vetStep}
		run := made.VerifyGiven(steps, withChange(gate_fixture.GoVariables(), base, wrong), given)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d over a wrong printf verb, want 1\n%s", run.ExitCode, run.Said())
		}
		if got, want := gate_fixture.Places(run.Findings), []string{sayPath + ":7 Vet"}; !slices.Equal(got, want) {
			test.Errorf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
		if got, want := endings(run), []string{BuildName + " Passed", VetName + " Failed"}; !slices.Equal(got, want) {
			test.Errorf("the steps ended %v, want %v\n%s", got, want, run.Said())
		}
		right := made.Commit(map[string]string{sayPath: sayRightVerb})
		run = made.VerifyGiven(steps, withChange(gate_fixture.GoVariables(), wrong, right), given)
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Errorf("verify exited %d with findings or failures over the right verb, want 0 and none\n%s",
				run.ExitCode, run.Said())
		}
	})
}

// A test file is no part of the build, so one that doesn't compile passes Build and is Vet's red at its line, since go
// vet compiles each package's tests and names the error after its own `vet: `. Mutants: Vet runs go build in place of
// go vet, and the test file passes; the `vet: ` lines read as no place, and Vet refuses where it should fail.
func TestATestFileThatDoesntCompilePassesBuildAndFailsVet(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools}
		made, base := newModule(test, nil)
		broken := made.Commit(map[string]string{thingTestPath: thingTestUndefined})
		variables := withChange(gate_fixture.GoVariables(), base, broken)
		run := made.VerifyGiven([]steward.Step{buildStep, vetStep}, variables, given)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d over a test file that doesn't compile, want 1\n%s", run.ExitCode, run.Said())
		}
		if got, want := endings(run), []string{BuildName + " Passed", VetName + " Failed"}; !slices.Equal(got, want) {
			test.Errorf("the steps ended %v, want %v\n%s", got, want, run.Said())
		}
		want := []string{thingTestPath + ":6 Vet"}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Errorf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
	})
}

// The gate's go flags replace the run's own, as run.py's gateEnvironment replaces the box's: a run whose `GOFLAGS`
// asks for the tag broken would compile a file that doesn't, and both steps pass. With no `STEWARD_BASE_COMMIT` they
// still judge the checkout, and pass, rather than skip. Mutant: the plan carries no variables, and the run's
// -tags=broken fails Build at the broken file.
func TestTheGatesGoFlagsReplaceTheRunsOwn(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools}
		made, _ := newModule(test, map[string]string{brokenPath: brokenTagged})
		variables := gate_fixture.GoVariables("GOFLAGS=-tags=broken")
		run := made.VerifyGiven([]steward.Step{buildStep, vetStep}, variables, given)
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Errorf("verify exited %d with findings or failures under the run's -tags=broken, want 0 and none\n%s",
				run.ExitCode, run.Said())
		}
		if got, want := endings(run), []string{BuildName + " Passed", VetName + " Passed"}; !slices.Equal(got, want) {
			test.Errorf("the steps ended %v, want %v\n%s", got, want, run.Said())
		}
	})
}

// Build and Vet each declare, for a listing to key them on, exactly the packages they hand go and no path beside
// them, so the closure a listing keys is the one the step compiles, and a change to no file of it (a document) leaves
// the key. Each runs with a go that notes the packages it was handed, every argument naming one from the root, and
// passes. Mutants: Build's declaration drops a package (`./go/command/...` in place of `./...`); Vet's is keyed on the
// whole tree again (paths `.`); go is handed a package Build's declaration doesn't name.
func TestBuildAndVetDeclareThePackagesTheyHandGo(test *testing.T) {
	test.Parallel()
	made, _ := newModule(test, nil)
	for _, example := range []struct {
		step   steward.Step
		inputs gate.Inputs
	}{
		{step: buildStep, inputs: BuildInputs},
		{step: vetStep, inputs: VetInputs},
	} {
		handed := []string{}
		tools := steward.ToolRunner{
			Find: func(name string) (string, error) { return filepath.Join("/standin", name), nil },
			Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
				for _, argument := range command.Arguments {
					if strings.HasPrefix(argument, "./") {
						handed = append(handed, argument)
					}
				}
				return steward.ToolExit{Code: 0}, nil
			},
		}
		run := made.VerifyGiven([]steward.Step{example.step}, gate_fixture.GoVariables(), gate_fixture.Given{
			Tools: &tools,
		})
		if run.ExitCode != 0 {
			test.Fatalf("%s: verify exited %d under a go that passes, want 0\n%s", example.step.Name, run.ExitCode,
				run.Said())
		}
		if declared := slices.Sorted(slices.Values(example.inputs.Packages)); len(handed) == 0 ||
			!slices.Equal(slices.Sorted(slices.Values(handed)), declared) {
			test.Errorf("%s handed go the packages %v and declares %v, want the same packages", example.step.Name,
				handed, declared)
		}
		if len(example.inputs.Paths) != 0 || example.inputs.ReadsBase || example.inputs.Note != "" {
			test.Errorf("%s declares %+v, want its packages alone: no path, no base, and nothing left wide to say",
				example.step.Name, example.inputs)
		}
	}
}

// A go that isn't on the path, or that can't be started, kept the step from judging anything, so the run is Refused,
// exit 2, with no failure, and never Failed: the box's to fix, never the change's. Mutant: judged answers the error
// as it came, and a go that can't be started fails the run, exit 1.
func TestABuildOrVetWhoseGoWontRunIsRefused(test *testing.T) {
	test.Parallel()
	made, _ := newModule(test, nil)
	for _, example := range []struct {
		name  string
		tools steward.ToolRunner
	}{
		{
			name: "go isn't on the path",
			tools: steward.ToolRunner{
				Find: func(name string) (string, error) { return "", errors.New(name + " isn't on the path") },
				Run: func(context.Context, steward.ToolCommand) (steward.ToolExit, error) {
					return steward.ToolExit{Code: -1}, errors.New("nothing should have run")
				},
			},
		},
		{
			name: "go can't be started",
			tools: steward.ToolRunner{
				Find: func(name string) (string, error) { return filepath.Join("/absent", name), nil },
				Run: func(context.Context, steward.ToolCommand) (steward.ToolExit, error) {
					return steward.ToolExit{Code: -1}, errors.New("the program can't be started")
				},
			},
		},
	} {
		for _, step := range []steward.Step{buildStep, vetStep} {
			run := made.VerifyGiven([]steward.Step{step}, gate_fixture.GoVariables(), gate_fixture.Given{
				Tools: &example.tools,
			})
			if run.ExitCode != 2 || len(run.Failures) != 0 || len(run.Findings) != 0 {
				test.Errorf("%s, %s: verify exited %d with failures or findings, want 2 and none\n%s", example.name,
					step.Name, run.ExitCode, run.Said())
			}
			if !strings.Contains(run.StandardError, "refused by "+step.Name) {
				test.Errorf("%s, %s: the run doesn't say %s refused it\n%s", example.name, step.Name, step.Name,
					run.Said())
			}
		}
	}
}

// moduleRequiring is a go.mod that requires a module no module cache holds, and a go.sum naming it, so go needs nothing
// but the module itself.
const moduleRequiring = goModule + "\nrequire example.invalid/missing v1.0.0\n"

// missingSums are moduleRequiring's go.sum lines.
const missingSums = "example.invalid/missing v1.0.0 h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\n" +
	"example.invalid/missing v1.0.0/go.mod h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\n"

// A module this machine's cache doesn't hold, with no module proxy to fetch it, is go failing before it judged the
// change: it names the import's place, but only to say it couldn't have the module, so the place is no red of the
// change's, and each step is Refused, exit 2, with no finding and no failure, never Failed (Adamic Loom's ruling).
// Mutants: a failure naming no place fails the step; a module go couldn't have read as a place, and both fail at the
// import.
func TestAModuleTheCacheLacksIsRefused(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools}
		made, _ := newModule(test, map[string]string{
			"go.mod":  moduleRequiring,
			"go.sum":  missingSums,
			thingPath: "package thing\n\nimport _ \"example.invalid/missing\"\n",
		})
		for _, step := range []steward.Step{buildStep, vetStep} {
			run := made.VerifyGiven([]steward.Step{step}, gate_fixture.GoVariables(), given)
			if run.ExitCode != 2 || len(run.Failures) != 0 || len(run.Findings) != 0 {
				test.Errorf("%s: verify exited %d with failures or findings, want 2 and none\n%s", step.Name,
					run.ExitCode, run.Said())
				continue
			}
			for _, words := range []string{"refused by " + step.Name, "failed before it judged the change",
				"example.invalid/missing"} {
				if !strings.Contains(run.StandardError, words) {
					test.Errorf("%s: the refusal doesn't say %q\n%s", step.Name, words, run.Said())
				}
			}
		}
	})
}
