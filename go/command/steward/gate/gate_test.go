package gate

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// The change's paths carry their status, a rename its two paths, and a file the change edits as well as moves still
// pairs as a rename, as Plan's coverage reads a moved package.
func TestReadChangedPathsCarriesEachStatusAndPairsRenames(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	moved := "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\n"
	base := made.Commit(map[string]string{
		"kept.txt":    "kept\n",
		"changed.txt": "before\n",
		"deleted.txt": "deleted\n",
		"old/name.go": moved,
	})
	candidate := made.Commit(map[string]string{
		"changed.txt": "after\n",
		"added.txt":   "added\n",
		"new/name.go": moved + "nine\n",
	}, "deleted.txt", "old/name.go")
	changes, readError := ReadChangedPaths(Change{Repository: made.Root}.Git(), base, candidate)
	if readError != nil {
		test.Fatal(readError)
	}
	var got []string
	for _, changed := range changes {
		got = append(got, string(changed.Status)+" "+changed.BasePath+" > "+changed.CandidatePath)
	}
	want := []string{
		"Added  > added.txt",
		"Modified changed.txt > changed.txt",
		"Deleted deleted.txt > ",
		"Renamed old/name.go > new/name.go",
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		test.Errorf("the changed paths are %q, want %q", got, want)
	}
	for _, changed := range changes {
		if changed.Deleted() != (changed.Status == StatusDeleted || changed.Status == StatusRenamed) {
			test.Errorf("%s says deleted is %t", changed.Status, changed.Deleted())
		}
	}
}

// A revision that would read as an option is refused before git sees it.
func TestReadChangedPathsRefusesARevisionThatReadsAsAnOption(test *testing.T) {
	test.Parallel()
	_, readError := ReadChangedPaths(func([]byte, ...string) ([]byte, error) {
		return nil, errors.New("git ran")
	}, "--output=/tmp/x", "HEAD")
	if readError == nil || !strings.Contains(readError.Error(), "would read as an option") {
		test.Errorf("ReadChangedPaths answered %v, want a refusal of the option", readError)
	}
}

// policyPath is the policy file the policy tests read.
const policyPath = "policy/forbidden.json"

// forbiddenPolicy is the policy the tests' step judges by: the paths no change may touch.
type forbiddenPolicy struct {
	Forbidden []string `json:"forbidden"`
}

// parseForbidden reads a forbiddenPolicy strictly, as a gate reads its policy: a field it doesn't know is an error.
func parseForbidden(content []byte) (forbiddenPolicy, error) {
	decoder := json.NewDecoder(strings.NewReader(string(content)))
	decoder.DisallowUnknownFields()
	var policy forbiddenPolicy
	decodeError := decoder.Decode(&policy)
	return policy, decodeError
}

// forbiddenStep fails each path the change touches that the base's policy forbids, and passes with no policy.
var forbiddenStep = forbiddenStepAt(policyPath)

// forbiddenStepAt is forbiddenStep reading the policy at the path given.
func forbiddenStepAt(policyPath string) steward.Step {
	return steward.Step{Name: "Forbidden", Phase: report.PhasePreflight, Run: func(
		stepContext *steward.Context,
	) error {
		return forbidden(stepContext, policyPath)
	}}
}

// forbidden is forbiddenStep's run over the policy at policyPath.
func forbidden(stepContext *steward.Context, policyPath string) error {
	change, changeError := ReadChange(stepContext)
	if changeError != nil {
		return changeError
	}
	policy, found, policyError := ReadPolicy(change, policyPath, parseForbidden)
	if policyError != nil || !found {
		return policyError
	}
	changes, changesError := ReadChangedPaths(change.Git(), change.Base, change.Candidate)
	if changesError != nil {
		return steward.Refuse(changesError.Error())
	}
	for _, changed := range changes {
		if slices.Contains(policy.Forbidden, changed.CandidatePath) {
			return stepContext.Fail(report.Failure{Message: "touches " + changed.CandidatePath})
		}
	}
	return nil
}

// A policy is read at the base and never at the candidate: a base policy that doesn't parse ends the run Refused,
// exit 2, even when the candidate fixes it, since the policy a change is judged by is the gate's to fix and never the
// change's; a base policy that parses judges the change, whatever the candidate writes over it; a base that holds no
// policy leaves the step to say what none means; and a policy recorded as a directory is refused as no file. Mutant:
// ReadPolicy reads the candidate, and the broken base reads as the candidate's fixed policy, exit 1.
func TestABasePolicyThatDoesntParseIsRefusedNotFailed(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name          string
		basePolicy    map[string]string
		wantExitCode  int
		wantRefusedBy string
	}{
		{
			name:          "the base's policy doesn't parse",
			basePolicy:    map[string]string{policyPath: "{\"forbidden\": [\"secret.txt\"\n"},
			wantExitCode:  2,
			wantRefusedBy: "doesn't parse",
		},
		{
			name:          "the base's policy names a field the gate doesn't know",
			basePolicy:    map[string]string{policyPath: "{\"forbiden\": [\"secret.txt\"]}\n"},
			wantExitCode:  2,
			wantRefusedBy: "doesn't parse",
		},
		{
			name:          "the base records the policy as a directory",
			basePolicy:    map[string]string{policyPath + "/inside.json": "{}\n"},
			wantExitCode:  2,
			wantRefusedBy: "as a Directory, not a file",
		},
		{
			name:         "the base's policy forbids what the change touches",
			basePolicy:   map[string]string{policyPath: "{\"forbidden\": [\"secret.txt\"]}\n"},
			wantExitCode: 1,
		},
		{
			name:         "the base holds no policy",
			basePolicy:   map[string]string{"unrelated.txt": "unrelated\n"},
			wantExitCode: 0,
		},
	} {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(example.basePolicy)
		// The candidate writes a policy that parses and forbids nothing, and touches what the base's forbids, so only
		// the base's policy can refuse or fail it.
		candidateFiles := map[string]string{"secret.txt": "secret\n"}
		var removed []string
		if _, isFile := example.basePolicy[policyPath]; isFile {
			candidateFiles[policyPath] = "{\"forbidden\": []}\n"
		}
		if _, isDirectory := example.basePolicy[policyPath+"/inside.json"]; isDirectory {
			removed = append(removed, policyPath+"/inside.json")
		}
		candidate := made.Commit(candidateFiles, removed...)
		run := made.Verify([]steward.Step{forbiddenStep}, map[string]string{
			steward.VariableBase:      base,
			steward.VariableCandidate: candidate,
		})
		if run.ExitCode != example.wantExitCode {
			test.Errorf("%s: verify exited %d, want %d\n%s", example.name, run.ExitCode, example.wantExitCode,
				run.Said())
			continue
		}
		if example.wantRefusedBy != "" && !strings.Contains(run.StandardError, example.wantRefusedBy) {
			test.Errorf("%s: the refusal doesn't say %q\n%s", example.name, example.wantRefusedBy, run.Said())
		}
	}
}

// The gate's go flags are added after a step's own and never doubled: a `GOFLAGS` already holding -trimpath keeps one,
// as run.py's withGateGoFlags merges them. Mutant: the gate's flags appended whole, and -trimpath appears twice.
func TestGoFlagsAreAddedOnceAfterAStepsOwn(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		goFlags string
		want    string
	}{
		{goFlags: "", want: "-buildvcs=false -trimpath"},
		{goFlags: "-trimpath", want: "-trimpath -buildvcs=false"},
		{goFlags: "  -mod=mod   -trimpath ", want: "-mod=mod -trimpath -buildvcs=false"},
		{goFlags: "-buildvcs=false -trimpath", want: "-buildvcs=false -trimpath"},
	} {
		if got := GoFlags(example.goFlags); got != example.want {
			test.Errorf("GoFlags(%q) = %q, want %q", example.goFlags, got, example.want)
		}
	}
}

// An environment for a command the gate runs sets each name once: the inherited entries the gate doesn't set kept,
// every lane variable "1" over an inherited value, a step's own entries over those, and `GOFLAGS` the step's own merged
// with the gate's, an inherited `GOFLAGS` given way to them as run.py's gateEnvironment replaces the box's.
func TestEnvironmentLaysTheGatesVariablesAndTheStepsOwnOnce(test *testing.T) {
	test.Parallel()
	inherited := []string{"PATH=/bin", "GOFLAGS=-race", "ADAMIC_TEST_WASI=0", "HOME=/home/test"}
	got := Environment(inherited, "GOFLAGS=-trimpath -v", "ADAMIC_ORACLE_WASI=0", "CGO_ENABLED=0")
	want := []string{
		"PATH=/bin",
		"HOME=/home/test",
		"ADAMIC_GATE_COHERE=1",
		"ADAMIC_GATE_UNCACHED=1",
		"ADAMIC_ORACLE_WASI=0",
		"ADAMIC_TEST_WASI=1",
		"CGO_ENABLED=0",
		"GOFLAGS=-trimpath -v -buildvcs=false",
	}
	if !slices.Equal(got, want) {
		test.Errorf("Environment = %q, want %q", got, want)
	}
	if inherited[1] != "GOFLAGS=-race" {
		test.Errorf("Environment changed the inherited slice: %q", inherited)
	}
	variables := Variables("-trimpath")
	if variables["GOFLAGS"] != "-trimpath -buildvcs=false" || variables["ADAMIC_GATE_UNCACHED"] != "1" ||
		len(variables) != 5 {
		test.Errorf("Variables(\"-trimpath\") = %v", variables)
	}
}
