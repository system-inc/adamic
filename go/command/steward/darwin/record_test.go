package darwin

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/executors"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// The Darwin step's tests build their change on darwinTree with the base's policy beside it: executor rules giving
// the leg and examples/apple to darwin, and the pool Mac's tools. A test whose step computes darwinPaths runs go list
// through gate_fixture.EachRunner, replaying what the real go said over the same tree (testdata/tool_runs), and with
// `ADAMIC_STEWARD_REAL_TOOLS=1` the machine's own go, which lists the fixture's packages and the standard library's and
// fetches nothing. Each such test reads the digest the step printed from its first run, then lays records at it.

// standinRules is the base's executors.txt: the darwin leg's and its examples' rules, an exemption for .a files that
// aren't programs, and markdown inert.
const standinRules = "# The fixture's executor rules.\n" +
	"mode enforce\n" +
	"inert          *.md\n" +
	"darwin         go/internal/apple/*\n" +
	"darwin         examples/apple/*\n" +
	"a-check-exempt examples/apple/exempt/*.a\n" +
	"a-check        *.a\n"

// standinTools is the base's ToolsPath, the pool Mac's tools in the spellings a record carries.
const standinTools = `{"xcode": "Xcode 27.2 (27B52)", "sdk": "macOS 27.2 (26B118)", "go": "go1.27.1 darwin/arm64", ` +
	`"node": "v24.19.0"}` + "\n"

// appleEdit is a change to the leg's own package, a darwin path.
var appleEdit = map[string]string{"go/internal/apple/apple.go": "package apple\n\nconst moved = 1\n"}

// darwinStep is Darwin as verify holds it, in the Check phase.
var darwinStep = steward.Step{Name: DarwinName, Phase: report.PhaseCheck, Run: Darwin, Description: DarwinDescription}

// passes is a step after Darwin that judges and passes, so a run whose Darwin skipped still judged something and ends
// Passed, as verify's other steps do.
var passes = steward.Step{Name: "Passes", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}

// printedDigest is the line the step prints naming the darwinPaths it computed.
var printedDigest = regexp.MustCompile(`(?m)^Darwin: darwinPaths ([0-9a-f]{64}) at `)

// recordsBase is darwinTree with the base's policy laid over it, then files, and its base commit.
func recordsBase(test *testing.T, files map[string]string) (gate_fixture.Repository, string) {
	test.Helper()
	tree := map[string]string{reads_lines.ExecutorsPath: standinRules, ToolsPath: standinTools}
	maps.Copy(tree, files)
	made := darwinTree(test, tree)
	return made, made.Git("rev-parse", "HEAD")
}

// verifyDarwin runs Darwin, then passes, over the change from base to candidate in made's checkout, its tools run
// through tools and go handed gate_fixture's GoVariables, with records as its --darwin-records, none when it is "".
func verifyDarwin(
	made gate_fixture.Repository,
	base string,
	candidate string,
	tools *steward.ToolRunner,
	records string,
) gate_fixture.Verified {
	return verifyDarwinOn(made, base, candidate, tools, records, "")
}

// verifyDarwinOn is verifyDarwin on the run event given as `STEWARD_EVENT`, an Ask when it is "".
func verifyDarwinOn(
	made gate_fixture.Repository,
	base string,
	candidate string,
	tools *steward.ToolRunner,
	records string,
	event report.RunReason,
) gate_fixture.Verified {
	variables := gate_fixture.GoVariables()
	variables[steward.VariableBaseCommit] = base
	variables[steward.VariableChangeCommit] = candidate
	if event != "" {
		variables[steward.VariableRunReason] = string(event)
	}
	given := gate_fixture.Given{Tools: tools, Flags: []steward.Flag{RecordsFlag}}
	if records != "" {
		given.Arguments = []string{"--" + RecordsFlag.Name, records}
	}
	return made.VerifyGiven([]steward.Step{darwinStep, passes}, variables, given)
}

// digestOf is the darwinPaths run printed, failing the test when it printed none.
func digestOf(test *testing.T, run gate_fixture.Verified) string {
	test.Helper()
	printed := printedDigest.FindStringSubmatch(run.StandardOutput)
	if printed == nil {
		test.Fatalf("the step printed no darwinPaths\n%s", run.Said())
	}
	return printed[1]
}

// greenRecord is a record of a leg at tip whose darwinPaths is digest, green under standinTools, each field as written.
func greenRecord(tip string, digest string) map[string]json.RawMessage {
	return map[string]json.RawMessage{
		"tip":     json.RawMessage(`"` + tip + `"`),
		"host":    json.RawMessage(`"Shackler"`),
		"job":     json.RawMessage(`"J-standin"`),
		"log":     json.RawMessage(`{"sha256": "` + strings.Repeat("a", 64) + `"}`),
		"command": json.RawMessage(`"go test ./go/internal/apple/..."`),
		"tools": json.RawMessage(`{"xcode": "Xcode 27.2 (27B52)", "sdk": "macOS 27.2 (26B118)", ` +
			`"go": "go1.27.1 darwin/arm64", "node": "v24.19.0"}`),
		"counts":      json.RawMessage(`{"passed": 12, "failed": 0, "skipped": 1}`),
		"exit":        json.RawMessage(`0`),
		"darwinPaths": json.RawMessage(`"` + digest + `"`),
	}
}

// retooled is standinTools with the one tool named given another value, or taken out when value is "", as a record's
// tools field.
func retooled(test *testing.T, tool string, value string) json.RawMessage {
	test.Helper()
	tools := map[string]string{
		"xcode": "Xcode 27.2 (27B52)",
		"sdk":   "macOS 27.2 (26B118)",
		"go":    "go1.27.1 darwin/arm64",
		"node":  "v24.19.0",
	}
	tools[tool] = value
	if value == "" {
		delete(tools, tool)
	}
	encoded, encodeError := json.Marshal(tools)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	return encoded
}

// writeRecord writes record into directory as its tip's file, <tip>.json.
func writeRecord(test *testing.T, directory string, record map[string]json.RawMessage) {
	test.Helper()
	encoded, encodeError := json.Marshal(record)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	tip, isText := textOf(record["tip"])
	if !isText {
		test.Fatalf("the record's tip %s isn't a string", record["tip"])
	}
	if writeError := os.WriteFile(filepath.Join(directory, tip+".json"), encoded, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

// tipOf is a stand-in tip, 40 lowercase hex of the one digit given.
func tipOf(digit string) string {
	return strings.Repeat(digit, 40)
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

// missingEnd checks run ended for want of a record at digest: refused, its reason opened by MissingRecordReason and
// naming the digest it looked for, with no finding.
func missingEnd(test *testing.T, run gate_fixture.Verified, digest string, says string) {
	test.Helper()
	if run.ExitCode != 2 || len(run.Findings) != 0 || len(run.Failures) != 0 {
		test.Fatalf("verify exited %d with findings or failures, want 2 and none, the record missing\n%s", run.ExitCode,
			run.Said())
	}
	for _, words := range []string{
		"darwinRecordMissing: needs a darwin leg on a pool Mac (Shackler)",
		"at darwinPaths " + digest + ", for go/internal/apple/apple.go: " + says,
	} {
		if !strings.Contains(run.StandardError, words) {
			test.Errorf("the refusal doesn't say %q\n%s", words, run.Said())
		}
	}
}

// The record missing ends the step refused, its reason opened by the token Loom's judge matches as text before it reads
// exit 2 as a plain refusal, so the token's spelling is pinned here as Loom spells it. Mutant: the token respelled.
func TestDarwinsMissingRecordOpensWithTheTokenLoomMatches(test *testing.T) {
	test.Parallel()
	if MissingRecordReason != "darwinRecordMissing" {
		test.Errorf("MissingRecordReason is %q, and Loom's judge matches darwinRecordMissing", MissingRecordReason)
	}
	got := recordMissing(report.RunReasonLocal, "needs a record").Error()
	if got != "darwinRecordMissing: needs a record" {
		test.Errorf("the record missing says %q, want it opened by \"darwinRecordMissing: \"", got)
	}
}

// The record missing waits on the integrate road and is refused on every other run: an Integrate, a Preview or a Warm
// ends NotNow, exit 75, which the road asks again once a pool Mac has recorded the leg (#cbdpcte), while a Local, an
// Integrated and a ReleaseCandidate end Refused, exit 2. Each opens its reason with the token. Mutants: the run reason
// left unread, and the Integrate is refused; Warm left out of the road, and the Warm is refused.
func TestDarwinsMissingRecordWaitsOnlyOnTheIntegrateRoad(test *testing.T) {
	test.Parallel()
	made, base := recordsBase(test, nil)
	candidate := made.Commit(appleEdit)
	missing := steward.Step{
		Name:  DarwinName,
		Phase: report.PhaseCheck,
		Run: func(stepContext *steward.Context) error {
			return recordMissing(stepContext.RunReason(), "needs a record")
		},
	}
	for _, example := range []struct {
		event report.RunReason
		exit  int
	}{
		{event: report.RunReasonIntegrate, exit: 75},
		{event: report.RunReasonPreview, exit: 75},
		{event: report.RunReasonWarm, exit: 75},
		{event: report.RunReasonLocal, exit: 2},
		{event: report.RunReasonIntegrated, exit: 2},
		{event: report.RunReasonReleaseCandidate, exit: 2},
	} {
		variables := map[string]string{
			steward.VariableBaseCommit: base,
			steward.VariableRunReason:  string(example.event),
		}
		// A ReleaseCandidate judges the base alone, and names no change commit.
		if example.event != report.RunReasonReleaseCandidate {
			variables[steward.VariableChangeCommit] = candidate
		}
		run := made.VerifyGiven([]steward.Step{missing}, variables, gate_fixture.Given{Tools: noTools(test)})
		if run.ExitCode != example.exit || !strings.Contains(run.StandardError, "darwinRecordMissing: needs a record") {
			test.Errorf("%s: verify exited %d, want %d saying darwinRecordMissing: needs a record\n%s", example.event,
				run.ExitCode, example.exit, run.Said())
		}
	}
}

// On an Integrate and a Preview, a change touching the leg with no record at its darwinPaths, here none at all and then
// only one at another digest, waits, NotNow, exit 75, naming the digest, the darwin path and the records it was looked
// for in: never passed, never red and never refused, since the integrate road asks it again once a pool Mac records the
// leg (#cbdpcte). Mutants: the check removed, `return steward.NotNow(reason)` made `return nil`, and the Preview
// passes, exit 0, a darwin change let through with no leg; the run reason left unread, and both are refused, exit 2.
func TestDarwinWaitsOnTheIntegrateRoadForAMissingRecord(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := recordsBase(test, nil)
		candidate := made.Commit(appleEdit)
		records := test.TempDir()
		for index, event := range []report.RunReason{report.RunReasonIntegrate, report.RunReasonPreview} {
			if index == 1 {
				writeRecord(test, records, greenRecord(tipOf("e"), strings.Repeat("e", 64)))
			}
			run := verifyDarwinOn(made, base, candidate, tools, records, event)
			digest := digestOf(test, run)
			if run.ExitCode != 75 || len(run.Findings) != 0 || len(run.Failures) != 0 {
				test.Fatalf("%s: verify exited %d with findings or failures, want 75 and none, waiting for the leg\n%s",
					event, run.ExitCode, run.Said())
			}
			for _, words := range []string{
				"darwinRecordMissing: needs a darwin leg on a pool Mac (Shackler), recorded in " + records,
				"at darwinPaths " + digest + ", for go/internal/apple/apple.go: no darwin leg recorded for " +
					"darwinPaths " + digest,
			} {
				if !strings.Contains(run.StandardError, words) {
					test.Errorf("%s: the hold doesn't say %q\n%s", event, words, run.Said())
				}
			}
		}
	})
}

// A change touching the leg passes on the green record at its darwinPaths, and on no other: with no record, or only
// one at another digest, the record is missing, never red and never passed; a record that failed at the same digest
// doesn't stop a green one beside it, as run.py's darwinLegVerdict takes the first green in file name order. Mutants:
// the records read without matching the digest, and the record at another digest passes the change; the record
// missing ended NotNow, and the first run's exit is 75.
func TestDarwinPassesOnAGreenRecordAtTheChangesDarwinPaths(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := recordsBase(test, nil)
		candidate := made.Commit(appleEdit)
		records := test.TempDir()
		writeRecord(test, records, greenRecord(tipOf("e"), strings.Repeat("e", 64)))
		missing := verifyDarwin(made, base, candidate, tools, records)
		digest := digestOf(test, missing)
		missingEnd(test, missing, digest, "no darwin leg recorded for darwinPaths "+digest)
		failed := greenRecord(tipOf("1"), digest)
		failed["exit"] = json.RawMessage(`1`)
		writeRecord(test, records, failed)
		writeRecord(test, records, greenRecord(tipOf("b"), digest))
		run := verifyDarwin(made, base, candidate, tools, records)
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Fatalf("verify exited %d with findings or failures, want 0 and none\n%s", run.ExitCode, run.Said())
		}
		if got := endedOf(run, DarwinName); got != DarwinName+" Passed" {
			test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
		}
		words := "Darwin: passes on " + tipOf("b") + ".json, tip " + tipOf("b") + ", host Shackler, job J-standin"
		if !strings.Contains(run.StandardOutput, words) {
			test.Errorf("the step's output doesn't say %q\n%s", words, run.Said())
		}
	})
}

// A record at the change's darwinPaths that says its tests failed on the pool Mac is the change's red, a finding naming
// why, since the leg ran the change's own inputs (#ycqnr4b). Mutant: a failed record read as a missing one, and the
// run is refused, never red.
func TestDarwinFailsWhenTheRecordAtItsDarwinPathsSaysItsTestsFailed(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := recordsBase(test, nil)
		candidate := made.Commit(appleEdit)
		records := test.TempDir()
		digest := digestOf(test, verifyDarwin(made, base, candidate, tools, records))
		failed := greenRecord(tipOf("c"), digest)
		failed["counts"] = json.RawMessage(`{"passed": 11, "failed": 1, "skipped": 1}`)
		writeRecord(test, records, failed)
		run := verifyDarwin(made, base, candidate, tools, records)
		if run.ExitCode != 1 || len(run.Failures) != 1 {
			test.Fatalf("verify exited %d with %d failures, want 1 and one\n%s", run.ExitCode, len(run.Failures),
				run.Said())
		}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, []string{". " + legFindingRule}) {
			test.Fatalf("the findings are %v, want one %s\n%s", got, legFindingRule, run.Said())
		}
		for _, words := range []string{"says its tests failed", tipOf("c") + ".json isn't green: counts.failed is 1"} {
			if !strings.Contains(run.Findings[0].Message, words) {
				test.Errorf("the finding says %q, want it to say %q", run.Findings[0].Message, words)
			}
		}
	})
}

// A record at the change's darwinPaths run with another Xcode than the change declares vouches for that Mac, not the
// one declared, so the run is NotNow, exit 75, though the base declared that very Xcode: the Mac's tools are the
// change's to declare, and a change that re-tools the Mac is held by the review of darwin-legs/tools.json, a guarded
// path on Loom's integrate road. Mutants: the tools read at the base, and the record passes; the tools left
// unchecked, and the record passes.
func TestDarwinIsNotNowForARecordRunOnAnotherXcode(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		baseTools := strings.Replace(standinTools, "Xcode 27.2 (27B52)", "Xcode 28.0 (28A10)", 1)
		made, base := recordsBase(test, map[string]string{ToolsPath: baseTools})
		candidate := made.Commit(map[string]string{
			"go/internal/apple/apple.go": appleEdit["go/internal/apple/apple.go"],
			ToolsPath:                    standinTools,
		})
		records := test.TempDir()
		digest := digestOf(test, verifyDarwin(made, base, candidate, tools, records))
		record := greenRecord(tipOf("d"), digest)
		record["tools"] = retooled(test, "xcode", "Xcode 28.0 (28A10)")
		writeRecord(test, records, record)
		run := verifyDarwin(made, base, candidate, tools, records)
		if run.ExitCode != 75 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Fatalf("verify exited %d with findings or failures, want 75 and none\n%s", run.ExitCode, run.Said())
		}
		words := `tools.xcode is "Xcode 28.0 (28A10)", the change's ` + ToolsPath + ` declares "Xcode 27.2 (27B52)"`
		if !strings.Contains(run.StandardError, words) {
			test.Errorf("the hold doesn't say %q\n%s", words, run.Said())
		}
	})
}

// darwinPaths moves with the leg's inputs and with nothing else: a file moved between packages outside the leg's
// closure keeps it, as does an inert edit, while an edit to a compiler the leg's tests build moves it, and so does a
// darwin path outside any package. Mutants: the closure's directories left out of the digest, and the compiler's edit
// keeps it; the commit's whole tree digested in place of the closure, and the move outside it moves it.
func TestTheDarwinPathsDigestKeepsAMoveOutsideTheLegsClosure(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made, base := recordsBase(test, map[string]string{"tools/other/other.go": "package other\n"})
		records := test.TempDir()
		digestAt := func(candidate string) string {
			test.Helper()
			return digestOf(test, verifyDarwin(made, base, candidate, tools, records))
		}
		edited := digestAt(made.Commit(appleEdit))
		moved := digestAt(made.Commit(map[string]string{"tools/elsewhere/other.go": "package other\n"},
			"tools/other/other.go"))
		if moved != edited {
			test.Errorf("a move outside the leg's closure moved darwinPaths from %s to %s", edited, moved)
		}
		compiled := digestAt(made.Commit(map[string]string{
			"compiler/thing/thing.go": "package thing\n\nconst x = 1\n",
		}))
		if compiled == moved {
			test.Errorf("an edit to the compiler the leg's tests build kept darwinPaths %s", compiled)
		}
		example := digestAt(made.Commit(map[string]string{"examples/apple/window.a": "const window = 1;\n"}))
		if example == compiled {
			test.Errorf("a darwin path added outside any package kept darwinPaths %s", example)
		}
		inert := digestAt(made.Commit(map[string]string{"README.md": "words\n"}))
		if inert != example {
			test.Errorf("an inert edit moved darwinPaths from %s to %s", example, inert)
		}
	})
}

// A change with no darwin path gives the step no work, and it ends Skipped saying why, running nothing; so does a base
// with no executors.txt. DarwinAsked answers as the step does: a darwin path at either side of the change asks for it,
// and a change to executors.txt that moves no path in or out of darwin doesn't. Mutant: the base paths left out, and a
// deleted darwin path asks nothing.
func TestDarwinSkipsAChangeThatGivesItNoDarwinPath(test *testing.T) {
	test.Parallel()
	made, base := recordsBase(test, map[string]string{"examples/apple/old.a": "const old = 1;\n"})
	inert := made.Commit(map[string]string{"README.md": "words\n"})
	deleted := made.Commit(nil, "examples/apple/old.a")
	ruled := made.Commit(
		map[string]string{reads_lines.ExecutorsPath: standinRules + "inert          go/performance/*\n"},
	)
	records := test.TempDir()
	run := verifyDarwin(made, base, inert, noTools(test), records)
	skipped := DarwinName + " Skipped no darwin path in this change"
	if got := endedOf(run, DarwinName); run.ExitCode != 0 || got != skipped {
		test.Errorf("verify exited %d and the step ended %q, want 0 and Skipped\n%s", run.ExitCode, got, run.Said())
	}
	ruleless := gate_fixture.NewRepository(test)
	ruleBase := ruleless.Commit(map[string]string{"go.mod": standinModule, ToolsPath: standinTools})
	ruleCandidate := ruleless.Commit(appleEdit)
	run = verifyDarwin(ruleless, ruleBase, ruleCandidate, noTools(test), records)
	want := DarwinName + " Skipped the change holds no " + reads_lines.ExecutorsPath +
		", so no rule gives a path to darwin"
	if got := endedOf(run, DarwinName); run.ExitCode != 0 || got != want {
		test.Errorf("verify exited %d and the step ended %q, want 0 and %q\n%s", run.ExitCode, got, want, run.Said())
	}
	for _, example := range []struct {
		name      string
		base      string
		candidate string
		want      bool
	}{
		{name: "an inert edit", base: base, candidate: inert, want: false},
		{name: "a darwin path deleted", base: inert, candidate: deleted, want: true},
		{name: "the rules changed, keeping darwin's paths", base: deleted, candidate: ruled, want: false},
	} {
		change := gate.Change{Base: example.base, Candidate: example.candidate, Repository: made.Root}
		changes, changesError := gate.ReadChangedPaths(change.Git(), change.Base, change.Candidate)
		if changesError != nil {
			test.Fatal(changesError)
		}
		asked, askedError := DarwinAsked(change, changes)
		if askedError != nil || asked != example.want {
			test.Errorf("%s: DarwinAsked = %t, %v, want %t", example.name, asked, askedError, example.want)
		}
	}
}

// A change to executors.txt asks the step only when it changes what the darwin leg reads of it: a path of the
// candidate's tree that goes to darwin by one side's rules and not the other's, each side routing every path by its
// first matching rule, or an a-check-exempt line. reads lines and package rules that take no darwin path, and a rule
// below the darwin line that its paths reach first, ask nothing, and the step skips saying the rules kept darwin's
// paths; a rule above the darwin line that takes a darwin path from it, a new darwin rule, a changed exemption
// and a change to a darwin path are each asked, and with no records refused before anything is listed; the change's
// own rules route its paths, and rules that don't parse are its red. A change that deletes the base's rules is
// refused, exit 2, naming the deletion, never skipped as one no rule routes (gate.RefuseDeletedPolicy). Mutant: the
// refusal taken out of Darwin, and the deleting change ends Skipped, exit 0. DarwinAsked
// answers as the step does. Mutants: the two sides' darwin paths read as always equal, and the stealing rule and the
// new darwin rule skip; the candidate's paths routed by the base's rules, the same; only the darwin lines compared, and
// the stealing rule skips.
func TestDarwinIsAskedForTheRulesOnlyWhenTheyMoveADarwinPath(test *testing.T) {
	test.Parallel()
	darwinLine := "darwin         go/internal/apple/*\n"
	for _, example := range []struct {
		name    string
		files   map[string]string
		removed []string
		asked   bool
		refused string
	}{
		{
			name: "reads and package lines",
			files: map[string]string{reads_lines.ExecutorsPath: standinRules +
				"package:compiler/thing  docs/thing/*\nreads compiler/thing go.mod\n"},
		},
		{
			name: "a rule below the darwin line its paths reach first",
			files: map[string]string{reads_lines.ExecutorsPath: standinRules +
				"package:compiler/thing  go/internal/apple/*\n"},
		},
		{
			name: "a rule above the darwin line that takes a darwin path",
			files: map[string]string{reads_lines.ExecutorsPath: strings.Replace(standinRules, darwinLine,
				"package:compiler/thing  go/internal/apple/apple.go\n"+darwinLine, 1)},
			asked: true,
		},
		{
			name: "a new darwin rule over a new path",
			files: map[string]string{
				reads_lines.ExecutorsPath: standinRules + "darwin         go/performance/*\n",
				"go/performance/run.go":   "package performance\n",
			},
			asked: true,
		},
		{
			name: "a new exemption",
			files: map[string]string{reads_lines.ExecutorsPath: strings.Replace(standinRules, "a-check-exempt",
				"a-check-exempt examples/apple/other/*.a\na-check-exempt", 1)},
			asked: true,
		},
		{
			name:    "candidate rules deleted",
			removed: []string{reads_lines.ExecutorsPath},
			refused: "the change deletes " + reads_lines.ExecutorsPath,
		},
		{name: "a darwin path", files: appleEdit, asked: true},
	} {
		made, base := recordsBase(test, nil)
		candidate := made.Commit(example.files, example.removed...)
		run := verifyDarwin(made, base, candidate, noTools(test), "")
		change := gate.Change{Base: base, Candidate: candidate, Repository: made.Root}
		changes, changesError := gate.ReadChangedPaths(change.Git(), change.Base, change.Candidate)
		if changesError != nil {
			test.Fatal(changesError)
		}
		if example.refused != "" {
			if run.ExitCode != 2 || !strings.Contains(run.StandardError, example.refused) {
				test.Errorf("%s: verify exited %d, want 2 saying %q\n%s", example.name, run.ExitCode,
					example.refused, run.Said())
			}
			if _, askedError := DarwinAsked(change, changes); askedError == nil ||
				!strings.Contains(askedError.Error(), example.refused) {
				test.Errorf("%s: DarwinAsked answered %v, want a refusal saying %q", example.name, askedError,
					example.refused)
			}
			continue
		}
		if example.asked {
			says := "no --" + recordsFlagName + " names the darwin records"
			if run.ExitCode != 2 || !strings.Contains(run.StandardError, says) {
				test.Errorf("%s: verify exited %d, want 2 saying %q\n%s", example.name, run.ExitCode, says,
					run.Said())
			}
		} else {
			skipped := DarwinName + " Skipped no darwin path in this change, and its " + reads_lines.ExecutorsPath +
				" moves no path in or out of darwin and keeps the a-check-exempt lines"
			if got := endedOf(run, DarwinName); run.ExitCode != 0 || got != skipped {
				test.Errorf("%s: verify exited %d and the step ended %q, want 0 and %q\n%s", example.name,
					run.ExitCode, got, skipped, run.Said())
			}
		}
		if asked, askedError := DarwinAsked(change, changes); askedError != nil || asked != example.asked {
			test.Errorf("%s: DarwinAsked = %t, %v, want %t", example.name, asked, askedError, example.asked)
		}
	}
}

// The records are the runner's to lay outside the change's tree, so no --darwin-records, one naming no directory, and
// one inside the checkout each refuse the run, exit 2, before anything is listed: a record the change carries would
// vouch for the change. Mutant: a records directory inside the checkout read, and the run lists the closure.
func TestDarwinRefusesRecordsItCantTrust(test *testing.T) {
	test.Parallel()
	made, base := recordsBase(test, nil)
	candidate := made.Commit(appleEdit)
	inside := filepath.Join(made.Root, "darwin-legs")
	if makeError := os.Mkdir(inside, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	for _, example := range []struct {
		name    string
		records string
		says    string
	}{
		{name: "no flag", records: "", says: "no --" + recordsFlagName + " names the darwin records"},
		{
			name:    "no directory",
			records: filepath.Join(test.TempDir(), "absent"),
			says:    "which is no directory of records",
		},
		{name: "inside the checkout", records: inside, says: "inside the checkout"},
		{name: "inside the checkout, relative", records: "darwin-legs", says: "inside the checkout"},
	} {
		run := verifyDarwin(made, base, candidate, noTools(test), example.records)
		if run.ExitCode != 2 || !strings.Contains(run.StandardError, example.says) {
			test.Errorf("%s: verify exited %d, want 2 saying %q\n%s", example.name, run.ExitCode, example.says,
				run.Said())
		}
	}
}

// The pool Mac's tools are the change's to declare, since its own steward judges it: a change that deletes the base's
// ToolsPath is refused, exit 2, naming the deletion, and one whose ToolsPath doesn't parse is its own red, exit 1,
// each before anything is listed, even when the base declared them well. Mutant: the tools read at the base, and the
// run lists the closure.
func TestDarwinHoldsTheChangeToTheMacsToolsItDeclares(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name  string
		tools *string
		exit  int
		says  string
	}{
		{name: "deleted", exit: 2, says: "the change deletes " + ToolsPath},
		{name: "a key short", tools: new(`{"xcode": "x", "sdk": "s", "go": "g"}`), exit: 1, says: "doesn't parse"},
		{name: "not JSON", tools: new("{\n"), exit: 1, says: "doesn't parse"},
	} {
		made := darwinTree(test, map[string]string{reads_lines.ExecutorsPath: standinRules, ToolsPath: standinTools})
		base := made.Git("rev-parse", "HEAD")
		files := map[string]string{"go/internal/apple/apple.go": appleEdit["go/internal/apple/apple.go"]}
		var removed []string
		if example.tools != nil {
			files[ToolsPath] = *example.tools
		} else {
			removed = append(removed, ToolsPath)
		}
		candidate := made.Commit(files, removed...)
		run := verifyDarwin(made, base, candidate, noTools(test), test.TempDir())
		if run.ExitCode != example.exit || !strings.Contains(run.Said(), example.says) {
			test.Errorf("%s: verify exited %d, want %d saying %q\n%s", example.name, run.ExitCode, example.exit,
				example.says, run.Said())
		}
	}
}

// An executors.txt the change holds that doesn't parse, in any of the shapes executors.Parse refuses, is the change's
// own red, exit 1, saying Parse's own words, before anything is listed, since the change can fix it. Mutant: a rule
// line with a word past its glob read by its first two words, and the run lists the closure.
func TestDarwinFailsAnExecutorsFileThatDoesntParse(test *testing.T) {
	test.Parallel()
	for _, shape := range slices.Sorted(maps.Keys(gate_fixture.UnparsedExecutors)) {
		unparsed := standinRules + gate_fixture.UnparsedExecutors[shape]
		_, parseError := executors.Parse([]byte(unparsed))
		if parseError == nil {
			test.Fatalf("%s: executors.Parse read %q", shape, unparsed)
		}
		made, base := recordsBase(test, nil)
		candidate := made.Commit(map[string]string{
			"go/internal/apple/apple.go": appleEdit["go/internal/apple/apple.go"],
			reads_lines.ExecutorsPath:    unparsed,
		})
		run := verifyDarwin(made, base, candidate, noTools(test), test.TempDir())
		if run.ExitCode != 1 || !strings.Contains(run.Said(), "doesn't parse") ||
			!strings.Contains(run.Said(), parseError.Error()) {
			test.Errorf("%s: verify exited %d, want 1 saying %q\n%s", shape, run.ExitCode, parseError, run.Said())
		}
	}
}
