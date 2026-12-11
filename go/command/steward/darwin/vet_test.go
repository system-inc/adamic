package darwin

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// These tests run go over the fixture's tree through gate_fixture.EachRunner: replaying what the real go said over the
// same tree, recorded in testdata/tool_runs by J-htr7txs, and, with `ADAMIC_STEWARD_REAL_TOOLS=1`, the machine's
// own go, never its network: the fixture's packages import nothing, so vetting them compiles no standard library
// package, and every run hands go gate_fixture's GoVariables, so the one module a fixture requires is asked for with
// no module proxy.

// offlineStep is DarwinVet in the door's flavor, as verify --offline runs it.
var offlineStep = steward.Step{Name: VetName, Phase: report.PhaseCheck, Run: func(stepContext *steward.Context) error {
	return vet(stepContext, true)
}}

// witnessPath is the add69cbc59 case's file: a darwin-only test of the leg's that calls what no longer exists.
const witnessPath = "go/internal/apple/witness_test.go"

// undefinedCall is a darwin-only Go file of package name that calls a function nothing declares, on its line 5.
func undefinedCall(name string) string {
	return "//go:build darwin\n\npackage " + name + "\n\nfunc witness() { missingOptions() }\n"
}

// selfAssignment is a darwin-only Go file of package name that compiles and that vet's assign analyzer reports, on
// its line 5.
func selfAssignment(name string) string {
	return "//go:build darwin\n\npackage " + name + "\n\nfunc reassign() { kept := 1; kept = kept; _ = kept }\n"
}

// endedOf is how the named step ended in run, "" when it didn't.
func endedOf(run gate_fixture.Verified, name string) string {
	for _, ended := range run.StepsEnded {
		if ended.Name == name {
			return ended.Ended()
		}
	}
	return ""
}

// A `//go:build darwin` test of the leg calling a function that no longer exists is red with a finding at its line in
// either flavor, as add69cbc59's go/internal/apple/witness_test.go should have been, though no linux build compiles it.
// Mutants: `GOOS` left to the machine, and a linux box's vet never reads the file and passes; the vet: lines dropped
// from vetDiagnostics, and either flavor refuses where it should fail.
func TestADarwinOnlyTestCallingAnUndefinedFunctionIsRed(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools}
		made := darwinTree(test, map[string]string{witnessPath: undefinedCall("apple")})
		for _, step := range []steward.Step{vetStep, offlineStep} {
			run := made.VerifyGiven([]steward.Step{step}, gate_fixture.GoVariables(), given)
			if run.ExitCode != 1 {
				test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
			}
			want := []string{witnessPath + ":5 " + findingRule}
			if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
				test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
			}
			for _, words := range []string{"undefined: missingOptions", "GOOS=darwin GOARCH=arm64 CGO_ENABLED=0"} {
				if !strings.Contains(run.Findings[0].Message, words) {
					test.Errorf("the finding says %q, want it to say %q", run.Findings[0].Message, words)
				}
			}
			if len(run.Failures) != 1 ||
				!strings.Contains(run.Failures[0].Message, "found 1 problem in code no linux") {
				test.Errorf("the failures are %v, want one counting the problem\n%s", run.Failures, run.Said())
			}
		}
	})
}

// A darwin-only file outside the leg and its compilers is vetted too, at its own package, and an analyzer's finding
// there is red in either flavor, though go vet -json exits 0 with it. Mutants: the darwin-only files' directories
// dropped from the patterns, and go/performance/apple is never vetted; the JSON objects dropped from vetDiagnostics,
// and the finding passes.
func TestAnAnalyzersFindingInADarwinOnlyFileOutsideTheLegIsRed(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools}
		made := darwinTree(test, map[string]string{"go/performance/apple/run.go": selfAssignment("apple")})
		for _, step := range []steward.Step{vetStep, offlineStep} {
			run := made.VerifyGiven([]steward.Step{step}, gate_fixture.GoVariables(), given)
			if run.ExitCode != 1 {
				test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
			}
			want := []string{"go/performance/apple/run.go:5 " + findingRule}
			if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
				test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
			}
			if !strings.Contains(run.Findings[0].Message, "self-assignment of kept (assign)") {
				test.Errorf("the finding says %q, want the assign analyzer's words", run.Findings[0].Message)
			}
		}
	})
}

// A darwin build that vets clean passes, and a file only a linux build reads, however broken, is no business of the
// darwin vet's. The step says what it vetted, and in which build.
func TestADarwinBuildThatVetsCleanPasses(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools}
		made := darwinTree(test, map[string]string{
			"go/internal/apple/leaves_darwin_test.go": "package apple\n\nfunc leaves() int { return 3 }\n",
			"go/performance/apple/run.go":             "//go:build darwin\n\npackage apple\n",
			"go/internal/apple/linux_only.go": "//go:build linux\n\npackage apple\n\nfunc broken() { " +
				"missingOptions() }\n",
		})
		for _, step := range []steward.Step{vetStep, offlineStep} {
			run := made.VerifyGiven([]steward.Step{step}, gate_fixture.GoVariables(), given)
			if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
				test.Fatalf("verify exited %d with findings or failures, want 0 and none\n%s", run.ExitCode, run.Said())
			}
			if got := endedOf(run, VetName); got != VetName+" Passed" {
				test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
			}
			for _, words := range []string{
				"(GOOS=darwin GOARCH=arm64 CGO_ENABLED=0",
				"exit 0, over " + legPattern + " ./compiler/thing ./go/performance/apple\n",
			} {
				if !strings.Contains(run.StandardOutput, words) {
					test.Errorf("the step's output doesn't say %q\n%s", words, run.Said())
				}
			}
		}
	})
}

// moduleTree is a darwin tree whose compiler requires a module no module cache holds, its go.sum naming it so go
// needs nothing but the module itself.
func moduleTree(test *testing.T) gate_fixture.Repository {
	test.Helper()
	return darwinTree(test, map[string]string{
		"go.mod": standinModule + "\nrequire example.invalid/missing v1.0.0\n",
		"go.sum": "example.invalid/missing v1.0.0 h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\n" +
			"example.invalid/missing v1.0.0/go.mod h1:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=\n",
		"compiler/thing/thing.go": "package thing\n\nimport _ \"example.invalid/missing\"\n",
	})
}

// A module the cache doesn't hold is go's own setup failure: go vet exits naming no diagnostic, so it judged nothing,
// and either flavor refuses, exit 2, naming the build it ran, and never fails the change (Adamic Loom's ruling: a tool
// that won't judge is refused). Mutants: a failure with no diagnostic fails the step; `GOPROXY=off` left out of the
// door's flavor, and its refusal doesn't name it.
func TestAModuleTheCacheLacksIsRefusedInEitherFlavor(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		given := gate_fixture.Given{Tools: tools}
		made := moduleTree(test)
		for _, example := range []struct {
			step  steward.Step
			words string
		}{
			{step: vetStep, words: "(GOOS=darwin GOARCH=arm64 CGO_ENABLED=0)"},
			{step: offlineStep, words: "(GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 GOPROXY=off)"},
		} {
			run := made.VerifyGiven([]steward.Step{example.step}, gate_fixture.GoVariables(), given)
			if run.ExitCode != 2 || len(run.Failures) != 0 || len(run.Findings) != 0 {
				test.Errorf("%s: verify exited %d with failures or findings, want 2 and none\n%s", example.words,
					run.ExitCode, run.Said())
				continue
			}
			for _, words := range []string{
				example.words,
				"failed before it judged the change",
				"example.invalid/missing",
			} {
				if !strings.Contains(run.StandardError, words) {
					test.Errorf("%s: the refusal doesn't say %q\n%s", example.words, words, run.Said())
				}
			}
		}
	})
}

// verify's --offline switch is what selects the door's flavor, so a run given it vets with no module proxy and says
// so. Mutant: Vet ignores the switch, and the refusal names the phase's build, without `GOPROXY=off`.
func TestTheOfflineSwitchSelectsTheDoorsFlavor(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		run := moduleTree(test).VerifyGiven([]steward.Step{vetStep}, gate_fixture.GoVariables(), gate_fixture.Given{
			Tools:     tools,
			Flags:     []steward.Flag{OfflineFlag},
			Arguments: []string{"--" + OfflineFlag.Name},
		})
		if run.ExitCode != 2 || !strings.Contains(run.StandardError, "CGO_ENABLED=0 GOPROXY=off)") {
			test.Errorf("verify --%s exited %d, want 2 refused with no module proxy\n%s", OfflineFlag.Name,
				run.ExitCode, run.Said())
		}
	})
}

// DarwinVet runs go through the run's tools, as every step does, so a go that isn't on the path, or that can't be
// started, kept the step from judging anything: the run is Refused, exit 2, never Failed or Passed. Mutant: go run
// beside the run's tools, and the real go vets the tree and passes.
func TestADarwinVetWhoseGoWontRunIsRefused(test *testing.T) {
	test.Parallel()
	made := darwinTree(test, nil)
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
		run := made.VerifyGiven([]steward.Step{vetStep}, gate_fixture.GoVariables(), gate_fixture.Given{
			Tools: &example.tools,
		})
		if run.ExitCode != 2 || len(run.Failures) != 0 || len(run.Findings) != 0 {
			test.Errorf("%s: verify exited %d with failures or findings, want 2 and none\n%s", example.name,
				run.ExitCode, run.Said())
		}
	}
}
