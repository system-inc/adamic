package admission_delta

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Each test builds a tree in a repository of its own (gate_fixture): a module whose ./go/command/adamic_admission_delta
// is a stand-in of a few lines that checks the manifest it is handed is the head's and prints a delta's JSON the test
// chooses, with the exit the real delta gives it, and whose go/tests/admission/manifest.py is a stand-in that
// prints a manifest naming the head. A test whose step runs them runs through gate_fixture.EachRunner: replaying what
// the real go and python3 said, recorded in testdata/tool_runs, and, with `ADAMIC_STEWARD_REAL_TOOLS=1`, running the
// machine's own, handed gate_fixture's GoVariables, so go builds the stand-in from the module alone and fetches
// nothing. A test whose step should run no tool hands a runner that runs none.

// manifestStandIn is the corpus manifest generator's stand-in: the head's sha, read from git, and no corpus.
const manifestStandIn = "import argparse, json, subprocess, sys\n" +
	"\n" +
	"parser = argparse.ArgumentParser()\n" +
	"parser.add_argument(\"--sha\", required=True)\n" +
	"parser.add_argument(\"--repository\", required=True)\n" +
	"arguments = parser.parse_args()\n" +
	"sha = subprocess.run([\"git\", \"-C\", arguments.repository, \"rev-parse\", arguments.sha], check=True,\n" +
	"                     capture_output=True, text=True).stdout.strip()\n" +
	"json.dump({\"sha\": sha, \"generator\": \"go/tests/admission/manifest.py\", \"corpora\": []}, sys.stdout)\n" +
	"print(\"corpora: none\", file=sys.stderr)\n"

// failingManifest is a generator stand-in that fails before it writes a manifest.
const failingManifest = "import sys\n" +
	"\n" +
	"sys.exit(\"manifest: the tree's corpora can't be listed\")\n"

// deltaStandIn is the delta's stand-in, which prints output and exits with exitCode once the manifest it is handed
// names the head it is asked about, and says so and exits 1 when it doesn't.
func deltaStandIn(output string, exitCode int) string {
	return "package main\n" +
		"\n" +
		"import (\n" +
		"\t\"encoding/json\"\n" +
		"\t\"flag\"\n" +
		"\t\"fmt\"\n" +
		"\t\"os\"\n" +
		")\n" +
		"\n" +
		"func main() {\n" +
		"\tmanifestPath := flag.String(\"manifest\", \"\", \"\")\n" +
		"\thead := flag.String(\"head\", \"\", \"\")\n" +
		"\tflag.String(\"base\", \"\", \"\")\n" +
		"\tflag.String(\"manifest-generator\", \"\", \"\")\n" +
		"\tflag.String(\"manifest-generator-revision\", \"\", \"\")\n" +
		"\tflag.Bool(\"json\", false, \"\")\n" +
		"\tflag.Parse()\n" +
		"\tvar manifest struct {\n" +
		"\t\tSha string `json:\"sha\"`\n" +
		"\t}\n" +
		"\tcontent, readError := os.ReadFile(*manifestPath)\n" +
		"\tif readError != nil || json.Unmarshal(content, &manifest) != nil || manifest.Sha != *head {\n" +
		"\t\tfmt.Fprintln(os.Stderr, \"delta: the manifest isn't the head's\")\n" +
		"\t\tos.Exit(1)\n" +
		"\t}\n" +
		"\tfmt.Fprintln(os.Stderr, \"delta: the corpus classified\")\n" +
		"\tfmt.Print(" + strconv.Quote(output) + ")\n" +
		"\tos.Exit(" + strconv.Itoa(exitCode) + ")\n" +
		"}\n"
}

// passingDelta is a delta that passes: two programs newly admitted, each agreeing with Node, one newly stopped, and
// one accepted by both.
const passingDelta = `{"verdict":"pass","void":false,"admitted":2,"diff_count":1,"crash_fixed_paths":[],` +
	`"stale_runtime_stops":[],"programs":[` +
	`{"path":"programs/b.ts","corpus":"fixtures","class":"newly-accepted","sampled":true,"agree":true},` +
	`{"path":"programs/a.ts","corpus":"diff","class":"newly-accepted","sampled":true,"agree":true},` +
	`{"path":"programs/c.ts","corpus":"fixtures","class":"newly-refused","sampled":false,"agree":null},` +
	`{"path":"programs/d.ts","corpus":"fixtures","class":"accepted-by-both","sampled":false,"agree":null}]}` + "\n"

// failingDelta is a delta that fails: one program newly admitted that agrees, one that disagrees with Node, one a
// compiler crashed on, and a listed run-time stop whose program changed.
const failingDelta = `{"verdict":"fail","void":false,"admitted":2,"diff_count":2,"crash_fixed_paths":[],` +
	`"stale_runtime_stops":["programs/g.ts"],"programs":[` +
	`{"path":"programs/a.ts","corpus":"diff","class":"newly-accepted","sampled":true,"agree":true},` +
	`{"path":"programs/e.ts","corpus":"diff","class":"newly-accepted","sampled":true,"agree":false},` +
	`{"path":"programs/f.ts","corpus":"fixtures","class":"compiler-crash","sampled":false,"agree":null}]}` + "\n"

// voidDelta is a delta that proved nothing about the change, the native toolchain missing.
const voidDelta = `{"verdict":"void","void":true,"void_reason":"native toolchain missing: clang not found",` +
	`"admitted":1,"diff_count":1,"crash_fixed_paths":[],"stale_runtime_stops":[],"programs":[` +
	`{"path":"programs/a.ts","corpus":"diff","class":"newly-accepted","sampled":false,"agree":null}]}` + "\n"

// fixtureTree is a base's files: the module, the two stand-ins, and a compiler file a change can touch.
func fixtureTree(manifest string, delta string) map[string]string {
	return map[string]string{
		"go.mod":       "module standin\n\ngo 1.22\n",
		manifestScript: manifest,
		"go/command/adamic_admission_delta/main.go": delta,
		"go/compiler/lower/lower.go":                "package lower\n\n// Lower lowers.\nfunc Lower() {}\n",
		"README.md":                                 "the stand-in compiler\n",
	}
}

// compilerChange is a change to the compiler's production code, which asks for the delta.
var compilerChange = map[string]string{
	"go/compiler/lower/lower.go": "package lower\n\n// Lower lowers, again.\nfunc Lower() {}\n",
}

// passes is a step after AdmissionDelta that judges and passes, so a run whose AdmissionDelta skipped still judged
// something and ends Passed, as verify's other steps do.
var passes = steward.Step{Name: "Passes", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}

// admissionDeltaStep is AdmissionDelta as verify holds it.
var admissionDeltaStep = steward.Step{
	Name:        AdmissionDeltaName,
	Phase:       report.PhaseTest,
	Run:         AdmissionDelta,
	Description: AdmissionDeltaDescription,
}

// verifyAdmissionDelta runs AdmissionDelta, then passes, over the change from base to candidate in made's checkout,
// with its events declared and its tools run through tools, go reading no go env file, using only the local
// toolchain and reaching no proxy (gate_fixture.GoVariables). An empty base runs it with none.
func verifyAdmissionDelta(
	made gate_fixture.Repository,
	base string,
	candidate string,
	tools *steward.ToolRunner,
) gate_fixture.Verified {
	variables := gate_fixture.GoVariables()
	if base != "" {
		variables[steward.VariableBaseCommit] = base
	}
	variables[steward.VariableChangeCommit] = candidate
	return made.VerifyGiven(
		[]steward.Step{admissionDeltaStep, passes},
		variables,
		gate_fixture.Given{Tools: tools, Events: AdmissionDeltaEvents},
	)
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

// noTools is a runner that runs nothing and fails the test when a step asks it to.
func noTools(test *testing.T) *steward.ToolRunner {
	return &steward.ToolRunner{
		Find: func(name string) (string, error) {
			test.Errorf("the step looked for %s, and should run no tool", name)
			return "", errors.New("no tool runs here")
		},
		Run: func(context.Context, steward.ToolCommand) (steward.ToolExit, error) {
			test.Error("the step ran a tool, and should run none")
			return steward.ToolExit{Code: -1}, errors.New("no tool runs here")
		},
	}
}

// textField is the event's text field named name, failing the test when it holds no text.
func textField(test *testing.T, event gate_fixture.Reported, name string) string {
	test.Helper()
	var text string
	if decodeError := json.Unmarshal(event.Fields[name], &text); decodeError != nil {
		test.Errorf("the %s event's %s is %s, not text: %v", event.Name, name, event.Fields[name], decodeError)
	}
	return text
}

// numberField is the event's number field named name, failing the test when it holds no number.
func numberField(test *testing.T, event gate_fixture.Reported, name string) float64 {
	test.Helper()
	var number float64
	if decodeError := json.Unmarshal(event.Fields[name], &number); decodeError != nil {
		test.Errorf("the %s event's %s is %s, not a number: %v", event.Name, name, event.Fields[name], decodeError)
	}
	return number
}

// sha256Text is a sha256 as an event says it.
var sha256Text = regexp.MustCompile(`^[0-9a-f]{64}$`)

// A delta that passes passes the step, which says both counts on one line, records them in a summary event with the
// JSON's bytes and sha256, and records each program newly admitted or newly stopped, in path order, with how it was
// judged. Mutants: the newly stopped left uncounted, and the line and the event say 0; the program events left out.
func TestAdmissionDeltaPassesAndCountsWhatItAdmitsAndStops(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(manifestStandIn, deltaStandIn(passingDelta, 0)))
		candidate := made.Commit(compilerChange)
		run := verifyAdmissionDelta(made, base, candidate, tools)
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Fatalf("verify exited %d with findings or failures, want 0 and none\n%s", run.ExitCode, run.Said())
		}
		if got := endedOf(run, AdmissionDeltaName); got != AdmissionDeltaName+" Passed" {
			test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
		}
		if !strings.Contains(run.StandardOutput, "AdmissionDelta: admitted 2, newly stopped 1, verdict pass\n") {
			test.Errorf("the step didn't say both counts\n%s", run.Said())
		}
		if !strings.Contains(run.StandardError, "delta: the corpus classified") {
			test.Errorf("the delta's log isn't the step's\n%s", run.Said())
		}
		if len(run.Events) != 4 {
			test.Fatalf("the report holds %d events, want 4: %+v", len(run.Events), run.Events)
		}
		summary := run.Events[0]
		if got := textField(test, summary, "verdict"); got != "pass" {
			test.Errorf("the summary event's verdict is %q, want pass", got)
		}
		for name, want := range map[string]float64{
			"admitted": 2, "newlyStopped": 1, "crashesFixed": 0, "changedPrograms": 1,
			"deltaBytes": float64(len(passingDelta)),
		} {
			if got := numberField(test, summary, name); got != want {
				test.Errorf("the summary event's %s is %v, want %v", name, got, want)
			}
		}
		if digest := textField(test, summary, "deltaSha256"); !sha256Text.MatchString(digest) {
			test.Errorf("the summary event's deltaSha256 is %q, want a sha256", digest)
		}
		var programs []string
		for _, event := range run.Events[1:] {
			programs = append(programs, strings.Join([]string{event.Name, textField(test, event, "path"),
				textField(test, event, "corpus"), textField(test, event, "class"), textField(test, event, "judgment")},
				" "))
		}
		want := []string{
			"AdmissionDeltaProgram programs/a.ts diff newly-accepted agrees with Node",
			"AdmissionDeltaProgram programs/b.ts fixtures newly-accepted agrees with Node",
			"AdmissionDeltaProgram programs/c.ts fixtures newly-refused newly stopped",
		}
		if !slices.Equal(programs, want) {
			test.Errorf("the program events are\n%v\nwant\n%v", programs, want)
		}
	})
}

// A delta that fails is a red: a Finding on the newly admitted program that disagrees with Node, on the program a
// compiler crashed on, and on the listed run-time stop whose program changed, never on the program that agrees, and
// the JSON is written to the log. Mutants: the delta's fail read as a pass, and the run is green; a program read as
// disagreeing whatever Node said, and programs/a.ts is red too.
func TestAdmissionDeltaFailsAnAdmittedProgramThatDisagreesWithNode(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(manifestStandIn, deltaStandIn(failingDelta, 1)))
		candidate := made.Commit(compilerChange)
		run := verifyAdmissionDelta(made, base, candidate, tools)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		want := []string{
			"programs/e.ts AdmissionDisagreesWithNode",
			"programs/f.ts AdmissionCompilerFailure",
			"programs/g.ts AdmissionStaleRuntimeStop",
		}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
		if !strings.Contains(run.Findings[0].Message, "disagrees with Node") {
			test.Errorf("the finding on programs/e.ts says %q, want it to say it disagrees with Node",
				run.Findings[0].Message)
		}
		for _, words := range []string{
			"AdmissionDelta: admitted 2, newly stopped 0, verdict fail\n",
			"AdmissionDelta: the delta's JSON, " + strconv.Itoa(len(failingDelta)) + " bytes:\n" +
				strings.TrimSpace(failingDelta),
		} {
			if !strings.Contains(run.StandardOutput, words) {
				test.Errorf("the step didn't say %q\n%s", words, run.Said())
			}
		}
		if len(run.Failures) != 1 || !strings.Contains(run.Failures[0].Message, "the admission delta against "+base) {
			test.Errorf("the failures are %v, want one naming the base\n%s", run.Failures, run.Said())
		}
	})
}

// A void delta, the native toolchain missing, proved nothing about the change, so the run is NotNow, exit 75, saying
// why, and is never a red. Mutant: the void read as a fail, and the run exits 1.
func TestAdmissionDeltaIsNotNowForAVoidRun(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(manifestStandIn, deltaStandIn(voidDelta, 3)))
		candidate := made.Commit(compilerChange)
		run := verifyAdmissionDelta(made, base, candidate, tools)
		if got := endedOf(run, AdmissionDeltaName); run.ExitCode != 75 || got != AdmissionDeltaName+" Skipped" ||
			len(run.Findings) != 0 {
			test.Fatalf("verify exited %d, the step ended %q, with %d findings; want 75, Skipped and none\n%s",
				run.ExitCode, got, len(run.Findings), run.Said())
		}
		if !strings.Contains(run.StandardError, "not now, said AdmissionDelta: the admission delta was void") ||
			!strings.Contains(run.StandardError, "native toolchain missing") {
			test.Errorf("the run doesn't say the delta was void, and why\n%s", run.Said())
		}
	})
}

// A delta that fails with no verdict to read, and a manifest that can't be written, judged nothing, so each is a
// refusal, exit 2, saying the tool's last words. Mutant: a delta with no verdict read as a fail, and the run exits 1.
func TestAdmissionDeltaRefusesARunWithNoVerdict(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		for _, example := range []struct {
			name     string
			manifest string
			delta    string
			want     string
		}{
			{name: "a delta that printed no JSON", manifest: manifestStandIn, delta: deltaStandIn("", 1),
				want: "the admission delta exited 1 with no verdict to read"},
			{name: "a manifest that failed", manifest: failingManifest, delta: deltaStandIn(passingDelta, 0),
				want: "manifest: the tree's corpora can't be listed"},
		} {
			made := gate_fixture.NewRepository(test)
			base := made.Commit(fixtureTree(example.manifest, example.delta))
			candidate := made.Commit(compilerChange)
			run := verifyAdmissionDelta(made, base, candidate, tools)
			if run.ExitCode != 2 || len(run.Findings) != 0 {
				test.Errorf("%s: verify exited %d with %d findings, want 2 and none\n%s", example.name, run.ExitCode,
					len(run.Findings), run.Said())
			}
			if !strings.Contains(run.StandardError, example.want) {
				test.Errorf("%s: the run doesn't say %q\n%s", example.name, example.want, run.Said())
			}
		}
	})
}

// A change that gives the step no work ends it Skipped saying so, and the command goes on: one touching the
// compiler's tests, the runtime, another command and the prose alone, and one with no base. Mutant: every change read
// as asking, and the step asks for a tool.
func TestAdmissionDeltaSkipsAChangeThatAsksNoDelta(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree(manifestStandIn, deltaStandIn(passingDelta, 0)))
	candidate := made.Commit(map[string]string{
		"go/compiler/lower/lower_test.go":        "package lower\n",
		"go/compiler/native_runtime/runtime.go":  "package native_runtime\n",
		"go/command/adamic_admission_delta/x.go": "package main\n\nvar refused = 1\n",
		"README.md":                              "the stand-in compiler, read again\n",
		"go/tests/oracle/oracle.go":              "package oracle\n\n// The oracle refuses nothing new.\n",
	})
	for _, example := range []struct {
		name string
		base string
		want string
	}{
		{name: "no compiler change", base: base,
			want: "no production Go file of the compiler and no added refusal in this change"},
		{name: "no base", base: "", want: steward.VariableBaseCommit + " is unset, so there is no change to read"},
	} {
		run := verifyAdmissionDelta(made, example.base, candidate, noTools(test))
		if run.ExitCode != 0 {
			test.Errorf("%s: verify exited %d, want 0\n%s", example.name, run.ExitCode, run.Said())
		}
		if got := endedOf(run, AdmissionDeltaName); got != AdmissionDeltaName+" Skipped "+example.want {
			test.Errorf("%s: the step ended %q, want it Skipped saying %q", example.name, got, example.want)
		}
	}
}

// askedExample is one change a trigger test makes on its base: the files it writes, the files it takes away, and
// whether it asks for the delta.
type askedExample struct {
	name    string
	files   map[string]string
	removed []string
	want    bool
}

// checkAsked commits each example on base in made, one at a time and each from base, and holds what
// AdmissionDeltaAsked answers for it to what it wants.
func checkAsked(test *testing.T, made gate_fixture.Repository, base string, examples []askedExample) {
	test.Helper()
	for _, example := range examples {
		made.Git("checkout", "--quiet", "--detach", base)
		candidate := made.Commit(example.files, example.removed...)
		change := gate.Change{Base: base, Candidate: candidate, Repository: made.Root}
		changes, changesError := gate.ReadChangedPaths(change.Git(), base, candidate)
		if changesError != nil {
			test.Fatal(changesError)
		}
		asked, askedError := AdmissionDeltaAsked(change, changes)
		if askedError != nil || asked != example.want {
			test.Errorf("%s: asked %t (%v), want %t", example.name, asked, askedError, example.want)
		}
	}
}

// The compiler-change rule: a change asks for the delta when it adds, edits, deletes or moves a production Go file in
// one of the compiler's directories, at either side, and not for the compiler's tests, the runtime, or a command whose
// name only begins as the compiler's does. Mutants: a deleted file's base path left unread, and deleting
// go/compiler/ir's file asks nothing; the tests read as production, and the edited lower_test.go asks.
func TestAdmissionDeltaAsksForAChangeToTheCompilersCode(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{
		"go/compiler/ir/ir.go":                  "package ir\n",
		"go/compiler/lower/lower_test.go":       "package lower\n",
		"go/compiler/native_runtime/runtime.go": "package native_runtime\n",
		"go/command/adamic_lint/lint.go":        "package main\n",
		"go/internal/flow/flow.go":              "package flow\n",
	})
	checkAsked(test, made, base, []askedExample{
		{
			name:  "a compiler file added",
			files: map[string]string{"go/compiler/javascript/emit.go": "package javascript\n"},
			want:  true,
		},
		{name: "a compiler file edited", files: map[string]string{
			"go/internal/flow/flow.go": "package flow\n\nvar x = 1\n",
		}, want: true},
		{name: "a compiler file deleted", removed: []string{"go/compiler/ir/ir.go"}, want: true},
		{name: "the command's file added", files: map[string]string{"go/command/adamic/main.go": "package main\n"},
			want: true},
		{name: "a compiler test edited", files: map[string]string{
			"go/compiler/lower/lower_test.go": "package lower\n\nvar y = 1\n",
		}},
		{name: "the runtime edited", files: map[string]string{
			"go/compiler/native_runtime/runtime.go": "package native_runtime\n\nvar z = 1\n",
		}},
		{name: "another command edited", files: map[string]string{
			"go/command/adamic_lint/lint.go": "package main\n\nvar w = 1\n",
		}},
	})
}

// The refusal-added rule: a change asks for the delta when it adds a line holding `&Refused{`, `.notYet(` or
// `refused(` to a production Go file under go/compiler/, go/internal/, go/tests/oracle/ or go/tests/helpers/, and not
// when it takes a refusal away, writes one in a test, or writes the word in a comment. Mutants: the added lines read
// with the removed ones, and taking a refusal away asks; a test file read as production, and the refusal written in a
// test asks.
func TestAdmissionDeltaAsksForAnAddedRefusal(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(map[string]string{
		"go/tests/oracle/oracle.go":           "package oracle\n\nfunc refuse() error { return refused(\"old\") }\n",
		"go/tests/helpers/harness/harness.go": "package harness\n",
		"go/tests/oracle/oracle_test.go":      "package oracle\n",
		"go/compiler/build_cache/cache.go":    "package build_cache\n",
	})
	checkAsked(test, made, base, []askedExample{
		{name: "a refusal added to the oracle", files: map[string]string{
			"go/tests/oracle/oracle.go": "package oracle\n\nfunc refuse() error { return refused(\"old\") }\n" +
				"\nfunc refuseMore() error { return &Refused{} }\n",
		}, want: true},
		{name: "a refusal added to a harness", files: map[string]string{
			"go/tests/helpers/harness/harness.go": "package harness\n\nfunc stop(at site) { at.notYet(\"x\") }\n",
		}, want: true},
		{name: "a refusal added under go/compiler/, outside its code", files: map[string]string{
			"go/compiler/build_cache/cache.go": "package build_cache\n\nfunc stop() error { return refused(\"y\") }\n",
		}, want: true},
		{name: "a refusal taken away", files: map[string]string{
			"go/tests/oracle/oracle.go": "package oracle\n\nfunc refuse() error { return nil }\n",
		}},
		{name: "a refusal written in a test", files: map[string]string{
			"go/tests/oracle/oracle_test.go": "package oracle\n\nvar wanted = &Refused{}\n",
		}},
		{name: "a comment", files: map[string]string{
			"go/tests/oracle/oracle.go": "package oracle\n\n// Nothing new is refused here.\n" +
				"func refuse() error { return refused(\"old\") }\n",
		}},
	})
}

// assumedOtherOwner is git's own seam for its ownership check: set, git treats every repository as another account's,
// as a job's account meets the history Loom's runner lays root's, so a test box whose account owns every repository it
// makes can show the refusal.
const assumedOtherOwner = "GIT_TEST_ASSUME_DIFFERENT_OWNER=1"

// foreignGit is the environment a stand-in's git runs with: variables, then no configuration file of the machine's, and
// git told every repository is another account's.
func foreignGit(variables []string) []string {
	return append(slices.Clone(variables), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", assumedOtherOwner)
}

// argumentAfter is the argument that follows flag in arguments, "" when none does.
func argumentAfter(arguments []string, flag string) string {
	if index := slices.Index(arguments, flag); index >= 0 && index+1 < len(arguments) {
		return arguments[index+1]
	}
	return ""
}

// foreignHistoryTools is a runner standing in for the step's two tools on Loom's integrate road, where the history is
// another account's. The manifest's stand-in runs what go/tests/admission/manifest.py runs first, `git -C <repository>
// rev-parse <sha>`, with the machine's git under the variables the step hands python3 (foreignGit), and fails with
// git's words as manifest.py does, or prints a manifest naming what git read. The delta's stand-in answers
// passingDelta once the manifest it is handed names the head, and says so and exits 1 when it doesn't.
func foreignHistoryTools(test *testing.T) *steward.ToolRunner {
	return &steward.ToolRunner{
		Find: func(name string) (string, error) {
			return filepath.Join(string(filepath.Separator), "standin", name), nil
		},
		Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			switch filepath.Base(command.Path) {
			case "python3":
				read := exec.Command("git", "-C", argumentAfter(command.Arguments, "--repository"), "rev-parse",
					argumentAfter(command.Arguments, "--sha"))
				read.Env = foreignGit(command.Variables)
				var sha bytes.Buffer
				read.Stdout = &sha
				read.Stderr = command.StandardError
				if readError := read.Run(); readError != nil {
					// Ignored: the step's writers don't fail a write.
					fmt.Fprintf(command.StandardError, "manifest: git rev-parse: %v\n", readError)
					return steward.ToolExit{Code: 1}, nil
				}
				// Ignored: as above.
				fmt.Fprintf(command.StandardOutput, "{\"sha\": %q, \"generator\": %q, \"corpora\": []}",
					strings.TrimSpace(sha.String()), manifestScript)
				return steward.ToolExit{Code: 0}, nil
			case "go":
				var manifest struct {
					Sha string `json:"sha"`
				}
				content, readError := os.ReadFile(argumentAfter(command.Arguments, "--manifest"))
				if readError != nil || json.Unmarshal(content, &manifest) != nil ||
					manifest.Sha != argumentAfter(command.Arguments, "--head") {
					// Ignored: as above.
					fmt.Fprintln(command.StandardError, "delta: the manifest isn't the head's")
					return steward.ToolExit{Code: 1}, nil
				}
				// Ignored: as above.
				fmt.Fprint(command.StandardOutput, passingDelta)
				return steward.ToolExit{Code: 0}, nil
			}
			test.Errorf("the step ran %s, which it doesn't run", command.Path)
			return steward.ToolExit{Code: -1}, errors.New("no such tool runs here")
		},
	}
}

// On Loom's integrate road the history is another account's, root's, and manifest.py reads the candidate from it with
// git, which refuses it as of dubious ownership unless safe.directory names it (J-872kc17). The step names it in
// manifest.py's environment, so with git told every repository is another account's, the manifest reads the
// candidate from a bare history beside the checkout and the step passes; the same read without the name is refused,
// which holds the seam to what it stands for. Mutant: the variables left off writeManifest's run, and the step
// refuses with git's words.
func TestAdmissionDeltaReadsAHistoryAnotherAccountOwns(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree(manifestStandIn, deltaStandIn(passingDelta, 0)))
	candidate := made.Commit(compilerChange)
	history := filepath.Join(test.TempDir(), "adamic.git")
	made.Git("clone", "--quiet", "--bare", made.Root, history)
	unnamed := exec.Command("git", "-C", history, "rev-parse", candidate)
	unnamed.Env = foreignGit([]string{"PATH=" + os.Getenv("PATH")})
	if output, unnamedError := unnamed.CombinedOutput(); unnamedError == nil ||
		!strings.Contains(string(output), "dubious ownership") {
		test.Fatalf("git read %s with no safe.directory and %s (%v: %s), want it refused as of dubious ownership, "+
			"or the seam doesn't stand for another account's repository", history, assumedOtherOwner, unnamedError,
			output)
	}
	variables := gate_fixture.GoVariables()
	variables[steward.VariableBaseCommit] = base
	variables[steward.VariableChangeCommit] = candidate
	variables[steward.VariableGitRepository] = history
	run := made.VerifyGiven(
		[]steward.Step{admissionDeltaStep, passes},
		variables,
		gate_fixture.Given{Tools: foreignHistoryTools(test), Events: AdmissionDeltaEvents},
	)
	if got := endedOf(run, AdmissionDeltaName); run.ExitCode != 0 || got != AdmissionDeltaName+" Passed" {
		test.Fatalf("verify exited %d and the step ended %q, want 0 and it Passed, the history read\n%s",
			run.ExitCode, got, run.Said())
	}
}

// machineGit is the environment a stand-in's git runs with: the test's `PATH`, no configuration file of the
// machine's, then variables.
func machineGit(variables ...string) []string {
	return append([]string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"},
		variables...)
}

// historyObjectsTools is a runner standing in for the step's two tools where the candidate is only in the history.
// The manifest's stand-in names the candidate. The delta's stand-in runs what the delta runs first on the head, `git
// rev-parse <head>^{commit}` in the checkout, as the delta's git runs it: with the --objects it is handed as
// GIT_ALTERNATE_OBJECT_DIRECTORIES, and nothing more when it is handed none. It fails with git's words and exit 1 as
// the delta does, or answers passingDelta.
func historyObjectsTools(test *testing.T) *steward.ToolRunner {
	return &steward.ToolRunner{
		Find: func(name string) (string, error) {
			return filepath.Join(string(filepath.Separator), "standin", name), nil
		},
		Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			switch filepath.Base(command.Path) {
			case "python3":
				// Ignored: the step's writers don't fail a write.
				fmt.Fprintf(command.StandardOutput, "{\"sha\": %q, \"generator\": %q, \"corpora\": []}",
					argumentAfter(command.Arguments, "--sha"), manifestScript)
				return steward.ToolExit{Code: 0}, nil
			case "go":
				read := exec.Command("git", "-C", command.Directory, "rev-parse", "--verify",
					argumentAfter(command.Arguments, "--head")+"^{commit}")
				read.Env = machineGit()
				if objects := argumentAfter(command.Arguments, "--objects"); objects != "" {
					read.Env = machineGit("GIT_ALTERNATE_OBJECT_DIRECTORIES=" + objects)
				}
				read.Stderr = command.StandardError
				if readError := read.Run(); readError != nil {
					// Ignored: as above.
					fmt.Fprintf(command.StandardError, "delta: git rev-parse: %v\n", readError)
					return steward.ToolExit{Code: 1}, nil
				}
				// Ignored: as above.
				fmt.Fprint(command.StandardOutput, passingDelta)
				return steward.ToolExit{Code: 0}, nil
			}
			test.Errorf("the step ran %s, which it doesn't run", command.Path)
			return steward.ToolExit{Code: -1}, errors.New("no such tool runs here")
		},
	}
}

// On Loom's integrate road the checkout's repository holds the base and the candidate is only in the history the
// runner lays, so the delta, which reads git in the checkout, found no head (J-90be8m0: unknown revision). The step
// hands the delta the history's objects directory as --objects, so here, with a checkout that holds the base alone
// and a bare history that holds both, the delta's stand-in resolves the head and the step passes; the same read with
// no --objects fails, which holds the checkout to lacking the candidate. Mutant: --objects left off the delta's
// arguments, and the step refuses with git's words.
func TestAdmissionDeltaHandsTheDeltaTheHistorysObjects(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree(manifestStandIn, deltaStandIn(passingDelta, 0)))
	made.Git("branch", "base-only", base)
	candidate := made.Commit(compilerChange)
	history := filepath.Join(test.TempDir(), "adamic.git")
	made.Git("clone", "--quiet", "--bare", made.Root, history)
	checkout := gate_fixture.NewRepository(test)
	checkout.Git("fetch", "--quiet", made.Root, "base-only")
	checkout.Git("checkout", "--quiet", "--detach", "FETCH_HEAD")
	lacking := exec.Command("git", "-C", checkout.Root, "rev-parse", "--verify", candidate+"^{commit}")
	lacking.Env = machineGit()
	if output, lackingError := lacking.CombinedOutput(); lackingError == nil {
		test.Fatalf("the checkout's repository holds %s (%s), so the delta would find it without the history",
			candidate, output)
	}
	variables := gate_fixture.GoVariables()
	variables[steward.VariableBaseCommit] = base
	variables[steward.VariableChangeCommit] = candidate
	variables[steward.VariableGitRepository] = history
	run := checkout.VerifyGiven(
		[]steward.Step{admissionDeltaStep, passes},
		variables,
		gate_fixture.Given{Tools: historyObjectsTools(test), Events: AdmissionDeltaEvents},
	)
	if got := endedOf(run, AdmissionDeltaName); run.ExitCode != 0 || got != AdmissionDeltaName+" Passed" {
		test.Fatalf("verify exited %d and the step ended %q, want 0 and it Passed, the head read from the "+
			"history's objects\n%s", run.ExitCode, got, run.Said())
	}
}

// historyModulesTools is a runner standing in for the step's two tools where the candidate's submodules are only in
// the history's modules. The manifest's stand-in names the candidate. The delta's stand-in reads the cohere repository
// the runner lays under the --modules it is handed, its objects directory, where the delta reads a pin the change
// moves, and fails with exit 1 as the delta does when it finds none there, or answers passingDelta.
func historyModulesTools(test *testing.T) *steward.ToolRunner {
	return &steward.ToolRunner{
		Find: func(name string) (string, error) {
			return filepath.Join(string(filepath.Separator), "standin", name), nil
		},
		Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			switch filepath.Base(command.Path) {
			case "python3":
				// Ignored: the step's writers don't fail a write.
				fmt.Fprintf(command.StandardOutput, "{\"sha\": %q, \"generator\": %q, \"corpora\": []}",
					argumentAfter(command.Arguments, "--sha"), manifestScript)
				return steward.ToolExit{Code: 0}, nil
			case "go":
				modules := argumentAfter(command.Arguments, "--modules")
				if information, statError := os.Stat(filepath.Join(modules, "cohere", "objects")); modules == "" ||
					statError != nil || !information.IsDir() {
					// Ignored: as above.
					fmt.Fprintf(command.StandardError, "delta: cohere is in no repository this box holds (--modules "+
						"%q: %v)\n", modules, statError)
					return steward.ToolExit{Code: 1}, nil
				}
				// Ignored: as above.
				fmt.Fprint(command.StandardOutput, passingDelta)
				return steward.ToolExit{Code: 0}, nil
			}
			test.Errorf("the step ran %s, which it doesn't run", command.Path)
			return steward.ToolExit{Code: -1}, errors.New("no such tool runs here")
		},
	}
}

// On Loom's integrate road the checkout's submodules are files laid at the base's pins with no repository of their
// own, and the runner lays each submodule's repository at the candidate's pin under the history's modules/, so the
// delta found a pin nowhere the box held one (J-bqszs07: cohere in no repository this box holds). The step hands the
// delta the history's modules directory as --modules, so here, with a bare history holding modules/cohere, the delta's
// stand-in finds cohere's repository there and the step passes. Mutant: --modules left off the delta's arguments, and
// the step refuses with the delta's words.
func TestAdmissionDeltaHandsTheDeltaTheHistorysModules(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree(manifestStandIn, deltaStandIn(passingDelta, 0)))
	candidate := made.Commit(compilerChange)
	history := filepath.Join(test.TempDir(), "adamic.git")
	made.Git("clone", "--quiet", "--bare", made.Root, history)
	made.Git("clone", "--quiet", "--bare", made.Root, filepath.Join(history, "modules", "cohere"))
	variables := gate_fixture.GoVariables()
	variables[steward.VariableBaseCommit] = base
	variables[steward.VariableChangeCommit] = candidate
	variables[steward.VariableGitRepository] = history
	run := made.VerifyGiven(
		[]steward.Step{admissionDeltaStep, passes},
		variables,
		gate_fixture.Given{Tools: historyModulesTools(test), Events: AdmissionDeltaEvents},
	)
	if got := endedOf(run, AdmissionDeltaName); run.ExitCode != 0 || got != AdmissionDeltaName+" Passed" {
		test.Fatalf("verify exited %d and the step ended %q, want 0 and it Passed, cohere read from the history's "+
			"modules\n%s", run.ExitCode, got, run.Said())
	}
}
