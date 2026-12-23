package adaptation

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Each test builds a tree of adapters in a repository of its own (gate_fixture) and runs the step over a change to
// it. The step's rules read git alone, but for a type-only adapter it applies the adapters and builds and runs the
// base's stock JavaScript tool: in the fixture, a adamic/language/apply.py stand-in that writes a tree and a
// ./go/command/adamic_stock_js stand-in that judges each adapter it is named as the test chooses. A test whose step
// runs them runs through gate_fixture.EachRunner: replaying what the real python3, go and stand-in said, recorded in
// testdata/tool_runs, and, with `ADAMIC_STEWARD_REAL_TOOLS=1`, running the machine's own, handed gate_fixture's
// GoVariables, so go builds the stand-in from the module alone and fetches nothing. A test whose step should run no
// tool hands a runner that runs none.

// The fixture's adapters: a type-only one with its plants declared, a JavaScript-changing one with its plants and its
// output test, and one whose ledger says nothing of its class and that holds neither.
const (
	typedAdapter    = "adamic/language/adapt/10-typed"
	scriptedAdapter = "adamic/language/adapt/20-scripted"
	bareAdapter     = "adamic/language/adapt/30-bare"
)

// applyStandIn is adamic/language/apply.py's stand-in: with adamic/language/api's install beside it, as the real one
// needs, it writes the adapted tree where it is told, a file in it, and says which TypeScript source it was handed.
const applyStandIn = "import os, sys\n" +
	"\n" +
	"out = sys.argv[1]\n" +
	"install = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'api', 'node_modules')\n" +
	"if not os.path.isdir(install):\n" +
	"    raise RuntimeError('no install beside apply.py')\n" +
	"print('the TypeScript source is ' + os.environ.get('ADAMIC_TYPESCRIPT_SOURCE', 'unnamed'))\n" +
	"os.makedirs(os.path.join(out, 'src'))\n" +
	"with open(os.path.join(out, 'src', 'adapted.ts'), 'w') as written:\n" +
	"    written.write('let adapted = 1;\\n')\n" +
	"print('applied the adapters into the tree')\n"

// failingApply is a stand-in that can make no tree, as a box with no product store and no adamic/language/api install
// can't: it says what it tries on its standard output, then fails with a traceback whose last line, its error, is
// longer than a hold quotes (errorLineKept).
const failingApply = "import sys\n" +
	"\n" +
	"print('restoring the adapted tree from the product store')\n" +
	"sys.stdout.flush()\n" +
	"\n" +
	"\n" +
	"def restore():\n" +
	"    raise RuntimeError(\"stage3 product cache miss; set ADAMIC_TYPESCRIPT_SOURCE to the gate inputs' \"\n" +
	"                       \"TypeScript checkout\" + \", or lay the product store\" * 12)\n" +
	"\n" +
	"\n" +
	"restore()\n"

// jobScriptStandIn is go/setup/sandboxed-job.sh's stand-in: it lays an install as npm does, a directory in the project
// it is named, and names a copy of the TypeScript source as the job's own.
const jobScriptStandIn = "sandboxed_npm() { mkdir \"$1/node_modules\" && echo \"installed offline in $1\"; }\n" +
	"sandboxed_typescript_source() { export ADAMIC_TYPESCRIPT_SOURCE=\"the job's own copy\"; }\n"

// failingJobScript is a stand-in whose install fails as npm's does on a box whose cache lacks a package.
const failingJobScript = "sandboxed_npm() {\n" +
	"\techo \"npm error code ENOTCACHED\" >&2\n" +
	"\techo \"sandboxed-job: npm ci --offline failed in $1\" >&2\n" +
	"\treturn 1\n" +
	"}\n"

// stockJsStandIn is ./go/command/adamic_stock_js's stand-in: it holds that the tree it is handed is there and that
// adamic/language/api's install is where it runs, as the real one requires its typescript from there, and prints
// each adapter it is named as identical but for the places different gives it, exiting 1 when one differs.
func stockJsStandIn(different map[string][]string) string {
	var entries strings.Builder
	for _, name := range slices.Sorted(maps.Keys(different)) {
		entries.WriteString("\t\t" + strconv.Quote(name) + ": {")
		for _, place := range different[name] {
			entries.WriteString(strconv.Quote(place) + ", ")
		}
		entries.WriteString("},\n")
	}
	return "package main\n" +
		"\n" +
		"import (\n\t\"encoding/json\"\n\t\"flag\"\n\t\"fmt\"\n\t\"os\"\n)\n" +
		"\n" +
		"func main() {\n" +
		"\ttree := flag.String(\"tree\", \"\", \"\")\n" +
		"\tflag.Bool(\"json\", false, \"\")\n" +
		"\tflag.Parse()\n" +
		"\tif _, statError := os.Stat(*tree); statError != nil {\n" +
		"\t\tfmt.Fprintln(os.Stderr, \"stock-js: no adapted tree:\", statError)\n" +
		"\t\tos.Exit(2)\n" +
		"\t}\n" +
		"\tif _, statError := os.Stat(\"adamic/language/api/node_modules\"); statError != nil {\n" +
		"\t\tfmt.Fprintln(os.Stderr, \"stock-js: no install where it runs:\", statError)\n" +
		"\t\tos.Exit(2)\n" +
		"\t}\n" +
		"\tdifferent := map[string][]string{\n" + entries.String() + "\t}\n" +
		"\ttype verdict struct {\n" +
		"\t\tName      string   `json:\"name\"`\n" +
		"\t\tDifferent []string `json:\"different\"`\n" +
		"\t}\n" +
		"\tadapters, exit := []verdict{}, 0\n" +
		"\tfor _, name := range flag.Args() {\n" +
		"\t\tadapters = append(adapters, verdict{Name: name, Different: append([]string{}, different[name]...)})\n" +
		"\t\tif len(different[name]) > 0 {\n" +
		"\t\t\texit = 1\n" +
		"\t\t}\n" +
		"\t}\n" +
		"\tencoded, _ := json.Marshal(map[string][]verdict{\"adapters\": adapters})\n" +
		"\tfmt.Println(string(encoded))\n" +
		"\tos.Exit(exit)\n" +
		"}\n"
}

// fixtureTree is a base's files: the three adapters, a file directly in adamic/language/adapt that is no adapter's, the
// adamic/language/api package its install is laid in, and the stand-ins for adamic/language/apply.py, the script that
// lays the install and the stock JavaScript tool, in a module of their own.
func fixtureTree() map[string]string {
	return map[string]string{
		typedAdapter + "/adapt.cjs":                   "module.exports = { edits: ['types.ts'] };\n",
		typedAdapter + "/LEDGER.md":                   "- **Type-only narrowing:** types.ts reads its node by kind.\n",
		typedAdapter + "/plants.mutants.md":           "| Mutant | Patch | Red | Run |\n",
		scriptedAdapter + "/adapt.cjs":                "module.exports = { edits: ['emit.ts'] };\n",
		scriptedAdapter + "/LEDGER.md":                "- **JavaScript-changing emit:** emit.ts writes once.\n",
		scriptedAdapter + "/test.cjs":                 "require('node:assert');\n",
		scriptedAdapter + "/output.mutants.md":        "| Mutant | Patch | Red | Run |\n",
		bareAdapter + "/adapt.cjs":                    "module.exports = {};\n",
		bareAdapter + "/LEDGER.md":                    "none: no upstream note was recorded.\n",
		bareAdapter + "/README.md":                    "the bare adapter\n",
		"adamic/language/adapt/checker-evidence.json": "{}\n",
		"adamic/language/caches.py":                   "# stage 3\n",
		"adamic/language/api/package.json":            "{}\n",
		"go.mod":                                      "module standin\n\ngo 1.22\n",
		"adamic/language/apply.py":                    applyStandIn,
		"go/setup/sandboxed-job.sh":                   jobScriptStandIn,
		"go/command/adamic_stock_js/main.go":          stockJsStandIn(nil),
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

// verifyAdaptation runs Adaptation, then passes, over the change from base to candidate in made's checkout, which it
// gives a adamic/language/api install, an empty directory, as a box Loom lays holds one. Its tools run through tools,
// with go reading no go env file, using only the local toolchain and reaching no proxy (gate_fixture.GoVariables). An
// empty base runs it with none.
func verifyAdaptation(
	test *testing.T,
	made gate_fixture.Repository,
	base string,
	candidate string,
	tools *steward.ToolRunner,
) gate_fixture.Verified {
	test.Helper()
	installError := os.MkdirAll(filepath.Join(made.Root, filepath.FromSlash(apiInstall)), 0o755)
	if installError != nil {
		test.Fatal(installError)
	}
	return verifyBare(made, base, candidate, tools)
}

// verifyBare runs Adaptation, then passes, as verifyAdaptation does, over made's checkout as it stands, with the
// image's TypeScript source named.
func verifyBare(
	made gate_fixture.Repository,
	base string,
	candidate string,
	tools *steward.ToolRunner,
) gate_fixture.Verified {
	variables := gate_fixture.GoVariables()
	variables[steward.VariableChangeCommit] = candidate
	variables["ADAMIC_TYPESCRIPT_SOURCE"] = "the image's"
	if base != "" {
		variables[steward.VariableBaseCommit] = base
	}
	return made.VerifyGiven([]steward.Step{adaptationStep, passes}, variables, gate_fixture.Given{Tools: tools})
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
// directly in adamic/language/adapt edited. Mutant: an adapter removed whole judged, and 30-bare owes its ledger.
func TestAdaptationPassesAChangeWhoseAdaptersOweNothing(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree())
		candidate := made.Commit(map[string]string{
			typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'more.ts'] };\n",
			typedAdapter +
				"/LEDGER.md": "- **Type-only narrowing:** types.ts and more.ts read their nodes.\n",
			scriptedAdapter + "/adapt.cjs": "module.exports = { edits: ['emit.ts', 'write.ts'] };\n",
			scriptedAdapter +
				"/LEDGER.md": "- **JavaScript-changing emit:** emit.ts and write.ts write once.\n",
			"adamic/language/adapt/checker-evidence.json": "{\"read\": true}\n",
		}, bareAdapter+"/adapt.cjs", bareAdapter+"/LEDGER.md", bareAdapter+"/README.md")
		run := verifyAdaptation(test, made, base, candidate, tools)
		if run.ExitCode != 0 || len(run.Findings) != 0 {
			test.Fatalf("verify exited %d with findings, want 0 and none\n%s", run.ExitCode, run.Said())
		}
		if got := endedOf(run, AdaptationName); got != AdaptationName+" Passed" {
			test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
		}
		for _, words := range []string{
			"Adaptation: 2 adapters (10-typed, 20-scripted), 2 changed code files",
			"Adaptation: stock JavaScript of 1 type-only adapters (10-typed), 0 places differing",
		} {
			if !strings.Contains(run.StandardOutput, words) {
				test.Errorf("the step didn't say %q\n%s", words, run.Said())
			}
		}
	})
}

// ledger-line: an adapter edited, or one a file is taken from, without its `LEDGER.md` is a red on the ledger, and one
// whose ledger is edited beside it isn't. Mutants: the ledger read as changed for every adapter, and the run passes;
// a file taken away left unread, and 20-scripted owes nothing.
func TestAdaptationFailsAnAdapterChangedWithoutItsLedger(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree())
		candidate := made.Commit(map[string]string{
			typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'more.ts'] };\n",
		}, scriptedAdapter+"/output.mutants.md")
		reds := redsOf(test, verifyAdaptation(test, made, base, candidate, tools), []string{
			typedAdapter + "/LEDGER.md AdapterLedgerUnchanged",
			scriptedAdapter + " AdapterWithoutMutants",
			scriptedAdapter + "/LEDGER.md AdapterLedgerUnchanged",
		})
		for _, finding := range reds {
			if finding.Rule == "AdapterLedgerUnchanged" &&
				!strings.Contains(finding.Message, "say in its ledger entry") {
				test.Errorf("the ledger red says %q, want it to say what to write", finding.Message)
			}
		}
	})
}

// The evidence rule: an adapter the change edits or adds holds a *.mutants.md of its plants beside it, and, unless its
// ledger says it is type-only, a test.cjs of its output; a ledger that says nothing of its class is read as changing
// JavaScript, and a declaration in a subdirectory is no adapter's plants. Mutants: the ledger's first line read
// without its blank lines passed over, and 40-new, whose ledger opens blank, owes an output test; the output test
// asked of every adapter, and the type-only 40-new owes one; a subdirectory's declaration counted, and 40-new owes no
// plants.
func TestAdaptationFailsAnAdapterWithoutItsPlantsOrItsOutputTest(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree())
		candidate := made.Commit(map[string]string{
			bareAdapter + "/adapt.cjs":                         "module.exports = { edits: ['bare.ts'] };\n",
			bareAdapter + "/LEDGER.md":                         "none: no upstream note was recorded, still.\n",
			"adamic/language/adapt/40-new/adapt.cjs":           "module.exports = { edits: ['new.ts'] };\n",
			"adamic/language/adapt/40-new/LEDGER.md":           "\n- **TYPE-ONLY widening:** new.ts reads a wider type.\n",
			"adamic/language/adapt/40-new/proofs/x.mutants.md": "| Mutant | Patch | Red | Run |\n",
		})
		reds := redsOf(test, verifyAdaptation(test, made, base, candidate, tools), []string{
			bareAdapter + " AdapterWithoutMutants",
			bareAdapter + " AdapterWithoutOutputTest",
			"adamic/language/adapt/40-new AdapterWithoutMutants",
		})
		for _, finding := range reds {
			if finding.Rule == "AdapterWithoutOutputTest" && !strings.Contains(finding.Message, "holds no test.cjs") {
				test.Errorf("the output test red says %q, want it to name test.cjs", finding.Message)
			}
		}
	})
}

// The structural rule: adapter code the change adds or edits that hashes a whole file's text is a red on the file,
// read through a helper that makes the digest and through a name bound to a SourceFile, while a digest of a node's
// text, the output test's digest of a file, and a proof script's in a subdirectory aren't. Mutants: the helpers'
// calls left unread, and pin(sourceFile.text) passes; a bound SourceFile's text left unread, and tree.getText()
// passes; test.cjs read as adapter code, and its digest is red.
func TestAdaptationFailsAnAdapterThatPinsAWholeFile(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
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
		reds := redsOf(test, verifyAdaptation(test, made, base, candidate, tools), []string{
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
	})
}

// A change that touches no adapter ends the step Skipped saying so: one that edits stage 3's prose and the file
// directly in adamic/language/adapt, and one with no base. Mutant: a file directly in adamic/language/adapt read as an
// adapter's, and the step judges it.
func TestAdaptationSkipsAChangeThatTouchesNoAdapter(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree())
	candidate := made.Commit(map[string]string{
		"adamic/language/caches.py":                   "# stage 3, read again\n",
		"adamic/language/adapt/checker-evidence.json": "{\"read\": true}\n",
	})
	for _, example := range []struct {
		name string
		base string
		want string
	}{
		{name: "no adapter", base: base, want: "no adapter under adamic/language/adapt/ in this change"},
		{name: "no base", base: "", want: steward.VariableBaseCommit + " is unset, so there is no change to read"},
	} {
		run := verifyAdaptation(test, made, example.base, candidate, noTools(test))
		if run.ExitCode != 0 {
			test.Errorf("%s: verify exited %d, want 0\n%s", example.name, run.ExitCode, run.Said())
		}
		if got := endedOf(run, AdaptationName); got != AdaptationName+" Skipped "+example.want {
			test.Errorf("%s: the step ended %q, want it Skipped saying %q", example.name, got, example.want)
		}
	}
}

// The stock JavaScript rule: a type-only adapter whose JavaScript the tool finds different is a red on the adapter at
// each place it differs, the adapted tree written for the tool and taken away after. Mutants: the places left unread,
// and the run passes; the tool's verdict read only for its exit, and one red names both places.
func TestAdaptationFailsATypeOnlyAdapterWhoseJavaScriptDiffers(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		tree := fixtureTree()
		tree["go/command/adamic_stock_js/main.go"] = stockJsStandIn(map[string][]string{"10-typed": {
			"src/compiler/checker.ts: lines 12-12:\n    kept.push(next);\n  became lines 12-12:\n    " +
				"kept = [...kept, next];",
			"src/compiler/utilities.ts: lines 40-40:\n    return a;\n  became lines 40-40:\n    return b;",
		}})
		base := made.Commit(tree)
		candidate := made.Commit(map[string]string{
			typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'checker.ts'] };\n",
			typedAdapter + "/LEDGER.md": "- **Type-only narrowing:** types.ts and checker.ts read their nodes.\n",
		})
		reds := redsOf(test, verifyAdaptation(test, made, base, candidate, tools), []string{
			typedAdapter + " TypeOnlyAdapterChangesJavaScript",
			typedAdapter + " TypeOnlyAdapterChangesJavaScript",
		})
		for index, want := range []struct{ place, code string }{
			{"src/compiler/checker.ts: lines 12-12;", "    kept = [...kept, next];"},
			{"src/compiler/utilities.ts: lines 40-40;", "    return b;"},
		} {
			red := reds[index]
			if !strings.Contains(red.Message, "says type-only") || !strings.Contains(red.Message, want.place) ||
				!slices.Contains(red.Lines, want.code) {
				test.Errorf("the red says %q with lines %q, want type-only at %q with %q", red.Message, red.Lines,
					want.place, want.code)
			}
		}
	})
}

// The stock JavaScript tool that judges is the change's own, built from a worktree of the candidate, since the
// change's own steward judges it: a change whose tool finds its type-only adapter different is red, though the base's
// tool would call it identical. Mutant: the tool built from a worktree of the base, and the run passes.
func TestAdaptationJudgesWithTheChangesOwnStockJsTool(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		tree := fixtureTree()
		tree["go/command/adamic_stock_js/main.go"] = stockJsStandIn(nil)
		base := made.Commit(tree)
		candidate := made.Commit(map[string]string{
			typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'blind.ts'] };\n",
			typedAdapter +
				"/LEDGER.md": "- **Type-only narrowing:** types.ts and blind.ts read their nodes.\n",
			"go/command/adamic_stock_js/main.go": stockJsStandIn(map[string][]string{"10-typed": {
				"src/compiler/checker.ts: lines 12-12:\n    kept.push(next);\n  became lines 12-12:\n    " +
					"kept = [...kept, next];",
			}}),
		})
		reds := redsOf(test, verifyAdaptation(test, made, base, candidate, tools), []string{
			typedAdapter + " TypeOnlyAdapterChangesJavaScript",
		})
		if !strings.Contains(reds[0].Message, "src/compiler/checker.ts: lines 12-12") {
			test.Errorf("the red says %q, want the place the change's tool found", reds[0].Message)
		}
	})
}

// A candidate that holds no stock JavaScript tool can't judge a type-only adapter's JavaScript. When its base held the
// tool, the change deleted what the step judges by, so the run is refused, exit 2, naming the deletion
// (gate.RefuseDeletedPolicy); when neither held it, the run ends NotNow, exit 75, saying why. Neither runs a tool, and
// neither is green. Mutants: the base's tree read for the tool, and the step asks for python3; the deletion's refusal
// taken out, and the deleting change is held NotNow.
func TestAdaptationJudgesNothingWhenTheChangeHoldsNoStockJsTool(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name     string
		baseHeld bool
		exitCode int
		says     string
	}{
		{name: "deleted", baseHeld: true, exitCode: 2, says: "the change deletes go/command/adamic_stock_js"},
		{
			name:     "never held",
			exitCode: 75,
			says: "holds no go/command/adamic_stock_js, and the type-only adapters' JavaScript is judged by " +
				"that tool",
		},
	} {
		made := gate_fixture.NewRepository(test)
		tree := fixtureTree()
		if !example.baseHeld {
			delete(tree, "go/command/adamic_stock_js/main.go")
		}
		base := made.Commit(tree)
		var removed []string
		if example.baseHeld {
			removed = append(removed, "go/command/adamic_stock_js/main.go")
		}
		candidate := made.Commit(map[string]string{
			typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'early.ts'] };\n",
			typedAdapter + "/LEDGER.md": "- **Type-only narrowing:** types.ts and early.ts read their nodes.\n",
		}, removed...)
		run := verifyAdaptation(test, made, base, candidate, noTools(test))
		if got := endedOf(run, AdaptationName); run.ExitCode != example.exitCode ||
			got != AdaptationName+" Skipped" {
			test.Errorf("%s: verify exited %d and the step ended %q, want %d and Skipped\n%s", example.name,
				run.ExitCode, got, example.exitCode, run.Said())
		}
		if !strings.Contains(run.StandardError, example.says) {
			test.Errorf("%s: the run doesn't say %q\n%s", example.name, example.says, run.Said())
		}
	}
}

// An adapted tree this box can't make, with no product store and no adamic/language/api install, ends the run NotNow,
// exit 75, and never red, its reason quoting apply.py's error, the last line of its traceback, cut short, and none of
// the lines before it. Mutants: the apply's failure read past, and the tool runs over no tree; the hold quoting the
// apply's last lines whole, and the reason holds its traceback.
func TestAdaptationIsNotNowWithoutAnAdaptedTree(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		tree := fixtureTree()
		tree["adamic/language/apply.py"] = failingApply
		base := made.Commit(tree)
		candidate := made.Commit(map[string]string{
			typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'more.ts'] };\n",
			typedAdapter + "/LEDGER.md": "- **Type-only narrowing:** types.ts and more.ts read their nodes.\n",
		})
		run := verifyAdaptation(test, made, base, candidate, tools)
		if got := endedOf(run, AdaptationName); run.ExitCode != 75 || got != AdaptationName+" Skipped" ||
			len(run.Findings) != 0 {
			test.Fatalf("verify exited %d, the step ended %q, with %d findings; want 75, Skipped and none\n%s",
				run.ExitCode, got, len(run.Findings), run.Said())
		}
		var reason string
		for line := range strings.Lines(run.StandardError) {
			if _, said, found := strings.Cut(line, "not now, said Adaptation: "); found {
				reason = said
			}
		}
		quoted := "(adamic/language/apply.py exited 1: RuntimeError: stage3 product cache miss; set " +
			"ADAMIC_TYPESCRIPT_SOURCE to the gate inputs' TypeScript checkout, or lay the product store"
		if !strings.HasPrefix(reason, "the adapted tree couldn't be made on this box") ||
			!strings.Contains(reason, quoted) || !strings.Contains(reason, "...); a box whose product store") {
			test.Errorf("the hold says %q, want apply.py's error line quoted and cut short\n%s", reason, run.Said())
		}
		for _, unquoted := range []string{"Traceback", "File \"", "restoring the adapted tree",
			strings.Repeat(", or lay the product store", 12)} {
			if strings.Contains(reason, unquoted) {
				test.Errorf("the hold quotes %q, want apply.py's error line alone, cut short: %q", unquoted, reason)
			}
		}
	})
}

// A change whose adapters none says type-only asks no adapted tree, and runs no tool. Mutant: the stock JavaScript
// rule run for every adapter, and the step asks for a tool.
func TestAdaptationRunsNoToolWithoutATypeOnlyAdapter(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree())
	candidate := made.Commit(map[string]string{
		scriptedAdapter + "/adapt.cjs": "module.exports = { edits: ['emit.ts', 'write.ts'] };\n",
		scriptedAdapter + "/LEDGER.md": "- **JavaScript-changing emit:** emit.ts and write.ts write once.\n",
	})
	run := verifyAdaptation(test, made, base, candidate, noTools(test))
	if got := endedOf(run, AdaptationName); run.ExitCode != 0 || got != AdaptationName+" Passed" {
		test.Errorf("verify exited %d and the step ended %q, want 0 and Passed\n%s", run.ExitCode, got, run.Said())
	}
}

// A box that can't make the adapted tree leaves the reds read from git standing: the run is red, not NotNow, and says
// what it couldn't judge. Mutant: the hold returned before git's reds, and the run ends NotNow.
func TestAdaptationStaysRedWhenNoAdaptedTreeCanBeMade(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		tree := fixtureTree()
		tree["adamic/language/apply.py"] = failingApply
		base := made.Commit(tree)
		candidate := made.Commit(map[string]string{
			typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'held.ts'] };\n",
		})
		run := verifyAdaptation(test, made, base, candidate, tools)
		redsOf(test, run, []string{typedAdapter + "/LEDGER.md AdapterLedgerUnchanged"})
		if !strings.Contains(run.StandardOutput, "Adaptation: not judged here: the adapted tree couldn't be made") {
			test.Errorf("the run doesn't say what it couldn't judge\n%s", run.Said())
		}
	})
}

// A checkout that holds no adamic/language/api install, as a merge's holds none before its suite, is judged all the
// same: the step lays the install in its own worktree by the candidate's go/setup/sandboxed-job.sh, applies the
// adapters with the job's own copy of the TypeScript source, and the tool finds the install where it runs. A type-only
// adapter whose JavaScript differs is red, one whose JavaScript doesn't passes, and the checkout still holds no
// install. Mutants: the install laid nowhere, and the run ends NotNow; the image's source handed on, and apply.py reads
// that; the tool run in the change's tree, which holds no install, and the run ends NotNow.
func TestAdaptationLaysTheInstallTheCheckoutLacks(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree())
		same := made.Commit(map[string]string{
			typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'bare.ts'] };\n",
			typedAdapter + "/LEDGER.md": "- **Type-only narrowing:** types.ts and bare.ts read their nodes.\n",
		})
		run := verifyBare(made, base, same, tools)
		if got := endedOf(run, AdaptationName); run.ExitCode != 0 || got != AdaptationName+" Passed" {
			test.Fatalf("verify exited %d and the step ended %q, want 0 and Passed\n%s", run.ExitCode, got, run.Said())
		}
		if !strings.Contains(run.StandardOutput, "the TypeScript source is the job's own copy") {
			test.Errorf("apply.py wasn't handed the job's own copy of the source\n%s", run.Said())
		}
		differs := made.Commit(map[string]string{
			typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'emit.ts'] };\n",
			typedAdapter + "/LEDGER.md": "- **Type-only narrowing:** types.ts and emit.ts read their nodes.\n",
			"go/command/adamic_stock_js/main.go": stockJsStandIn(map[string][]string{"10-typed": {
				"src/compiler/checker.ts: lines 12-12:\n    kept.push(next);\n  became lines 12-12:\n    " +
					"kept = [...kept, next];",
			}}),
		})
		redsOf(test, verifyBare(made, same, differs, tools), []string{
			typedAdapter + " TypeOnlyAdapterChangesJavaScript",
		})
		install := filepath.Join(made.Root, filepath.FromSlash(apiInstall))
		if _, statError := os.Lstat(install); !errors.Is(statError, fs.ErrNotExist) {
			test.Errorf("the checkout holds an install after the runs (%v), want it laid in the step's own tree alone",
				statError)
		}
	})
}

// An install that can't be laid, as on a box whose npm cache lacks a package, ends a type-only change NotNow and never
// red, saying what it was laying and why that failed. Mutant: the lay's failure read past, and the tool runs over no
// tree.
func TestAdaptationIsNotNowWhenTheInstallCantBeLaid(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		tree := fixtureTree()
		tree["go/setup/sandboxed-job.sh"] = failingJobScript
		base := made.Commit(tree)
		candidate := made.Commit(map[string]string{
			typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'bare.ts'] };\n",
			typedAdapter + "/LEDGER.md": "- **Type-only narrowing:** types.ts and bare.ts read their nodes.\n",
		})
		run := verifyBare(made, base, candidate, tools)
		if got := endedOf(run, AdaptationName); run.ExitCode != 75 || got != AdaptationName+" Skipped" ||
			len(run.Findings) != 0 {
			test.Fatalf("verify exited %d and the step ended %q with %d findings, want 75, Skipped and none\n%s",
				run.ExitCode, got, len(run.Findings), run.Said())
		}
		want := "(laying adamic/language/api/node_modules and running adamic/language/apply.py exited 1: " +
			"sandboxed-job: npm ci --offline failed in adamic/language/api)"
		if !strings.Contains(run.StandardError, want) {
			test.Errorf("the run doesn't say %q\n%s", want, run.Said())
		}
	})
}

// The rule leaves nothing behind: the scratch directory it made in the machine's temporary directory, read from where
// it asked apply.py to write the adapted tree, is gone after the run, and the repository lists no worktree but its
// own. Mutant: the scratch left in place, and it is there after.
func TestAdaptationLeavesNothingBehind(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		var mutex sync.Mutex
		var asked [][]string
		watched := *tools
		watched.Run = func(cancel context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			mutex.Lock()
			asked = append(asked, command.Arguments)
			mutex.Unlock()
			return tools.Run(cancel, command)
		}
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree())
		candidate := made.Commit(map[string]string{
			typedAdapter + "/adapt.cjs": "module.exports = { edits: ['types.ts', 'left.ts'] };\n",
			typedAdapter + "/LEDGER.md": "- **Type-only narrowing:** types.ts and left.ts read their nodes.\n",
		})
		run := verifyAdaptation(test, made, base, candidate, &watched)
		if run.ExitCode != 0 || len(asked) == 0 || len(asked[0]) != 2 {
			test.Fatalf("verify exited %d having asked %q, want 0 and apply.py asked first\n%s", run.ExitCode, asked,
				run.Said())
		}
		scratch := filepath.Dir(asked[0][1])
		if filepath.Dir(scratch) != filepath.Clean(os.TempDir()) ||
			!strings.HasPrefix(filepath.Base(scratch), scratchPrefix) {
			test.Fatalf("apply.py wrote the adapted tree in %s, want a %s* directory in %s", scratch, scratchPrefix,
				os.TempDir())
		}
		if _, statError := os.Lstat(scratch); !errors.Is(statError, fs.ErrNotExist) {
			test.Errorf("the scratch %s is still there after the run (%v)", scratch, statError)
		}
		if listed := strings.Count(made.Git("worktree", "list", "--porcelain"), "worktree "); listed != 1 {
			test.Errorf("the repository lists %d worktrees after the run, want its own alone\n%s", listed,
				made.Git("worktree", "list"))
		}
	})
}
