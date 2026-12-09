package adaptation

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/command/steward/gate/gate_fixture"
)

// Each test builds a tree of adapters in a repository of its own (gate_fixture) and runs the step over a change to
// it. The step reads only git, so every test hands it a runner that fails the test when a tool is asked for.

// The fixture's adapters: a type-only one with its plants declared, a JavaScript-changing one with its plants and its
// output test, and one whose ledger says nothing of its class and that holds neither.
const (
	typedAdapter    = "stage3/adapt/10-typed"
	scriptedAdapter = "stage3/adapt/20-scripted"
	bareAdapter     = "stage3/adapt/30-bare"
)

// fixtureTree is a base's files: the three adapters, and a file directly in stage3/adapt that is no adapter's.
func fixtureTree() map[string]string {
	return map[string]string{
		typedAdapter + "/adapt.cjs":            "module.exports = { edits: ['types.ts'] };\n",
		typedAdapter + "/LEDGER.md":            "- **Type-only narrowing:** types.ts reads its node by kind.\n",
		typedAdapter + "/plants.mutants.md":    "| Mutant | Patch | Red | Run |\n",
		scriptedAdapter + "/adapt.cjs":         "module.exports = { edits: ['emit.ts'] };\n",
		scriptedAdapter + "/LEDGER.md":         "- **JavaScript-changing emit:** emit.ts writes once.\n",
		scriptedAdapter + "/test.cjs":          "require('node:assert');\n",
		scriptedAdapter + "/output.mutants.md": "| Mutant | Patch | Red | Run |\n",
		bareAdapter + "/adapt.cjs":             "module.exports = {};\n",
		bareAdapter + "/LEDGER.md":             "none: no upstream note was recorded.\n",
		bareAdapter + "/README.md":             "the bare adapter\n",
		"stage3/adapt/checker-evidence.json":   "{}\n",
		"stage3/README.md":                     "stage 3\n",
	}
}

// passes is a step after Adaptation that judges and passes, so a run whose Adaptation skipped still judged something
// and ends Passed, as verify's other steps do.
var passes = steward.Step{Name: "Passes", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}

// adaptationStep is Adaptation as verify holds it.
var adaptationStep = steward.Step{
	Name:        AdaptationName,
	Phase:       report.PhaseTest,
	Run:         Adaptation,
	Description: AdaptationDescription,
}

// verifyAdaptation runs Adaptation, then passes, over the change from base to candidate in made's checkout, with a
// runner that runs no tool. An empty base runs it with none.
func verifyAdaptation(
	test *testing.T,
	made gate_fixture.Repository,
	base string,
	candidate string,
) gate_fixture.Verified {
	test.Helper()
	variables := map[string]string{steward.VariableCandidate: candidate}
	if base != "" {
		variables[steward.VariableBase] = base
	}
	return made.VerifyGiven([]steward.Step{adaptationStep, passes}, variables, gate_fixture.Given{Tools: noTools(test)})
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

// endedOf is how the named step ended in run, "" when it didn't.
func endedOf(run gate_fixture.Verified, name string) string {
	for _, ended := range run.StepsEnded {
		if ended.Name == name {
			return ended.Ended()
		}
	}
	return ""
}

// redsOf fails the test unless verify exited 1 with exactly the findings want, sorted, and answers them.
func redsOf(test *testing.T, run gate_fixture.Verified, want []string) []gate_fixture.Reported {
	test.Helper()
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
		test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
	}
	return run.Findings
}

// A change whose every adapter owes nothing passes: a type-only adapter and a JavaScript-changing one edited with
// their ledgers, each holding its plants and the second its output test, an adapter removed whole, and a file
// directly in stage3/adapt edited. Mutant: an adapter removed whole judged, and 30-bare owes its ledger.
func TestAdaptationPassesAChangeWhoseAdaptersOweNothing(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree())
	candidate := made.Commit(map[string]string{
		typedAdapter + "/adapt.cjs":          "module.exports = { edits: ['types.ts', 'more.ts'] };\n",
		typedAdapter + "/LEDGER.md":          "- **Type-only narrowing:** types.ts and more.ts read their nodes.\n",
		scriptedAdapter + "/adapt.cjs":       "module.exports = { edits: ['emit.ts', 'write.ts'] };\n",
		scriptedAdapter + "/LEDGER.md":       "- **JavaScript-changing emit:** emit.ts and write.ts write once.\n",
		"stage3/adapt/checker-evidence.json": "{\"read\": true}\n",
	}, bareAdapter+"/adapt.cjs", bareAdapter+"/LEDGER.md", bareAdapter+"/README.md")
	run := verifyAdaptation(test, made, base, candidate)
	if run.ExitCode != 0 || len(run.Findings) != 0 {
		test.Fatalf("verify exited %d with findings, want 0 and none\n%s", run.ExitCode, run.Said())
	}
	if got := endedOf(run, AdaptationName); got != AdaptationName+" Passed" {
		test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
	}
	if !strings.Contains(run.StandardOutput, "Adaptation: 2 adapters (10-typed, 20-scripted), 2 changed code files") {
		test.Errorf("the step didn't name the adapters it judged\n%s", run.Said())
	}
}

// ledger-line: an adapter edited, or one a file is taken from, without its `LEDGER.md` is a red on the ledger, and one
// whose ledger is edited beside it isn't. Mutants: the ledger read as changed for every adapter, and the run passes;
// a file taken away left unread, and 20-scripted owes nothing.
func TestAdaptationFailsAnAdapterChangedWithoutItsLedger(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree())
	candidate := made.Commit(map[string]string{
		typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'more.ts'] };\n",
	}, scriptedAdapter+"/output.mutants.md")
	reds := redsOf(test, verifyAdaptation(test, made, base, candidate), []string{
		typedAdapter + "/LEDGER.md AdapterLedgerUnchanged",
		scriptedAdapter + " AdapterWithoutMutants",
		scriptedAdapter + "/LEDGER.md AdapterLedgerUnchanged",
	})
	for _, finding := range reds {
		if finding.Rule == "AdapterLedgerUnchanged" && !strings.Contains(finding.Message, "say in its ledger entry") {
			test.Errorf("the ledger red says %q, want it to say what to write", finding.Message)
		}
	}
}

// The evidence rule: an adapter the change edits or adds holds a *.mutants.md of its plants beside it, and, unless its
// ledger says it is type-only, a test.cjs of its output; a ledger that says nothing of its class is read as changing
// JavaScript, and a declaration in a subdirectory is no adapter's plants. Mutants: the ledger's first line read
// without its blank lines passed over, and 40-new, whose ledger opens blank, owes an output test; the output test
// asked of every adapter, and the type-only 40-new owes one; a subdirectory's declaration counted, and 40-new owes no
// plants.
func TestAdaptationFailsAnAdapterWithoutItsPlantsOrItsOutputTest(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree())
	candidate := made.Commit(map[string]string{
		bareAdapter + "/adapt.cjs":                "module.exports = { edits: ['bare.ts'] };\n",
		bareAdapter + "/LEDGER.md":                "none: no upstream note was recorded, still.\n",
		"stage3/adapt/40-new/adapt.cjs":           "module.exports = { edits: ['new.ts'] };\n",
		"stage3/adapt/40-new/LEDGER.md":           "\n- **TYPE-ONLY widening:** new.ts reads a wider type.\n",
		"stage3/adapt/40-new/proofs/x.mutants.md": "| Mutant | Patch | Red | Run |\n",
	})
	reds := redsOf(test, verifyAdaptation(test, made, base, candidate), []string{
		bareAdapter + " AdapterWithoutMutants",
		bareAdapter + " AdapterWithoutOutputTest",
		"stage3/adapt/40-new AdapterWithoutMutants",
	})
	for _, finding := range reds {
		if finding.Rule == "AdapterWithoutOutputTest" && !strings.Contains(finding.Message, "holds no test.cjs") {
			test.Errorf("the output test red says %q, want it to name test.cjs", finding.Message)
		}
	}
}

// The structural rule: adapter code the change adds or edits that hashes a whole file's text is a red on the file,
// read through a helper that makes the digest and through a name bound to a SourceFile, while a digest of a node's
// text, the output test's digest of a file, and a proof script's in a subdirectory aren't. Mutants: the helpers'
// calls left unread, and pin(sourceFile.text) passes; a bound SourceFile's text left unread, and tree.getText()
// passes; test.cjs read as adapter code, and its digest is red.
func TestAdaptationFailsAnAdapterThatPinsAWholeFile(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree())
	candidate := made.Commit(map[string]string{
		typedAdapter + "/LEDGER.md": "- **Type-only narrowing:** pinned again.\n",
		typedAdapter + "/adapt.cjs": "const crypto = require('node:crypto');\n" +
			"const fs = require('node:fs');\n" +
			"const pin = text => crypto.createHash('sha256').update(text).digest('hex');\n" +
			"module.exports.whole = crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex');\n" +
			"const nodePin = pin(node.getText());\n" +
			"const filePin = pin(sourceFile.text);\n",
		typedAdapter + "/tree.cjs": "const tree = ts.createSourceFile(name, text, target);\n" +
			"function digest(value) { return crypto.createHash('sha256').update(value).digest('hex'); }\n" +
			"module.exports = digest(tree.getText());\n",
		typedAdapter + "/test.cjs": "module.exports.seen = crypto.createHash('sha256')" +
			".update(fs.readFileSync(after)).digest();\n",
		typedAdapter + "/proofs/check.cjs": "const same = crypto.createHash('sha256')" +
			".update(fs.readFileSync(before)).digest();\n",
	})
	reds := redsOf(test, verifyAdaptation(test, made, base, candidate), []string{
		typedAdapter + "/adapt.cjs AdapterPinsAWholeFile",
		typedAdapter + "/adapt.cjs AdapterPinsAWholeFile",
		typedAdapter + "/tree.cjs AdapterPinsAWholeFile",
	})
	var said []string
	for _, finding := range reds {
		said = append(said, finding.Message)
	}
	for _, words := range []string{
		`hashes "fs.readFileSync(file)"`,
		`hashes "sourceFile.text"`,
		`hashes "tree.getText()"`,
	} {
		if !strings.Contains(strings.Join(said, "\n"), words) {
			test.Errorf("no red says %s: %q", words, said)
		}
	}
}

// A change that touches no adapter ends the step Skipped saying so: one that edits stage 3's prose and the file
// directly in stage3/adapt, and one with no base. Mutant: a file directly in stage3/adapt read as an adapter's, and
// the step judges it.
func TestAdaptationSkipsAChangeThatTouchesNoAdapter(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree())
	candidate := made.Commit(map[string]string{
		"stage3/README.md":                   "stage 3, read again\n",
		"stage3/adapt/checker-evidence.json": "{\"read\": true}\n",
	})
	for _, example := range []struct {
		name string
		base string
		want string
	}{
		{name: "no adapter", base: base, want: "no adapter under stage3/adapt/ in this change"},
		{name: "no base", base: "", want: steward.VariableBase + " is unset, so there is no change to read"},
	} {
		run := verifyAdaptation(test, made, example.base, candidate)
		if run.ExitCode != 0 {
			test.Errorf("%s: verify exited %d, want 0\n%s", example.name, run.ExitCode, run.Said())
		}
		if got := endedOf(run, AdaptationName); got != AdaptationName+" Skipped "+example.want {
			test.Errorf("%s: the step ended %q, want it Skipped saying %q", example.name, got, example.want)
		}
	}
}
