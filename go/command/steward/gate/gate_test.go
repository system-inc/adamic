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

// forbiddenStep fails each path the change touches that the change's policy forbids, and passes with no policy.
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

// A policy is read as the change records it, since the change's own steward judges it: a change whose policy doesn't
// parse, or records the policy as a directory, fails, exit 1, its own red to fix; a policy that parses judges the
// change, whatever the base held; and a change that holds no policy leaves the step to say what none means. Mutant:
// ReadPolicy reads the base, and the base's forbidding policy fails a change that forbids nothing, exit 1 where 0 is
// wanted.
func TestAPolicyIsReadAsTheChangeRecordsIt(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name            string
		candidatePolicy map[string]string
		wantExitCode    int
		wantFailedBy    string
	}{
		{
			name:            "the change's policy doesn't parse",
			candidatePolicy: map[string]string{policyPath: "{\"forbidden\": [\"secret.txt\"\n"},
			wantExitCode:    1,
			wantFailedBy:    "doesn't parse",
		},
		{
			name:            "the change's policy names a field the gate doesn't know",
			candidatePolicy: map[string]string{policyPath: "{\"forbiden\": [\"secret.txt\"]}\n"},
			wantExitCode:    1,
			wantFailedBy:    "doesn't parse",
		},
		{
			name:            "the change records the policy as a directory",
			candidatePolicy: map[string]string{policyPath + "/inside.json": "{}\n"},
			wantExitCode:    1,
			wantFailedBy:    "as a Directory, not a file",
		},
		{
			name:            "the change's policy forbids what the change touches",
			candidatePolicy: map[string]string{policyPath: "{\"forbidden\": [\"secret.txt\"]}\n"},
			wantExitCode:    1,
			wantFailedBy:    "touches secret.txt",
		},
		{
			name:            "the change's policy forbids nothing it touches",
			candidatePolicy: map[string]string{policyPath: "{\"forbidden\": []}\n"},
			wantExitCode:    0,
		},
		{
			name:            "the change holds no policy",
			candidatePolicy: map[string]string{"unrelated.txt": "unrelated\n"},
			wantExitCode:    0,
		},
	} {
		made := gate_fixture.NewRepository(test)
		// The base forbids what the change touches, so a run that read the base would fail every example.
		base := made.Commit(map[string]string{policyPath: "{\"forbidden\": [\"secret.txt\"]}\n"})
		candidateFiles := map[string]string{"secret.txt": "secret\n"}
		for name, content := range example.candidatePolicy {
			candidateFiles[name] = content
		}
		// A commit between them takes the base's policy file away first, so the change can write what it records
		// there, a directory among them, as a change of several commits does.
		if _, isFile := example.candidatePolicy[policyPath]; !isFile {
			made.Commit(nil, policyPath)
		}
		candidate := made.Commit(candidateFiles)
		run := made.Verify([]steward.Step{forbiddenStep}, map[string]string{
			steward.VariableBaseCommit:   base,
			steward.VariableChangeCommit: candidate,
		})
		if run.ExitCode != example.wantExitCode {
			test.Errorf("%s: verify exited %d, want %d\n%s", example.name, run.ExitCode, example.wantExitCode,
				run.Said())
			continue
		}
		if example.wantFailedBy != "" && !strings.Contains(run.Said(), example.wantFailedBy) {
			test.Errorf("%s: the failure doesn't say %q\n%s", example.name, example.wantFailedBy, run.Said())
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
