package workers

import (
	"context"
	"errors"
	"maps"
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

// Each test builds a tree in a repository of its own (gate_fixture): a module of a few lines whose ./go/command/adamic
// builds from the standard library alone, and workers scripts of a line or two that pass, fail or don't parse as the
// test wants. A test whose step runs a tool runs through gate_fixture.EachRunner: replaying what the real go and node
// said over the same tree, recorded in testdata/tool_runs, and, with `ADAMIC_STEWARD_REAL_TOOLS=1`, running the
// machine's own, handed gate_fixture's GoVariables, so go builds the module from itself and fetches nothing. A replay
// is strict, so a step that runs another script, in another order, or one past the first red, fails the test as surely
// as one that reads an exit wrong. A test whose step should run no tool hands a runner that runs none.

// fixtureRules is the base's executors.txt: a comment, a mode, an allow line, a reads line and an a-check exemption,
// none of them a rule, then rules whose order decides each path's executor. Markdown is inert before any workers rule
// can take it, and go/performance/ is inert only after its harnesses' rule.
const fixtureRules = "# The fixture's executor rules.\n" +
	"mode enforce\n" +
	"# allow: cloud *: a comment, never a rule\n" +
	"inert          *.md\n" +
	"workers        go/tests/workers/*\n" +
	"bench-workers  go/performance/workers/*.mjs\n" +
	"inert          go/performance/*\n" +
	"a-check-exempt go/performance/*.a\n" +
	"reads cloud go/tests/workers/* paths\n"

// harnessRules are a base's rules that give go/performance/workers its harnesses' rule and name no workers.
const harnessRules = "inert          *.md\n" +
	"bench-workers  go/performance/workers/*.mjs\n" +
	"inert          go/performance/*\n"

// passingScript is a workers script that passes.
const passingScript = "console.log(\"passed\");\n"

// failingScript is a workers script that fails, saying why.
const failingScript = "console.error(\"verify: the twin answered 41, not 42\");\nprocess.exit(1);\n"

// handlerScript is verify-handler.mjs: it passes only when it is handed an adamic that is a file.
const handlerScript = "import { statSync } from \"node:fs\";\n" +
	"const adamic = process.argv[2];\n" +
	"if (!adamic || !statSync(adamic, { throwIfNoEntry: false })?.isFile()) {\n" +
	"\tconsole.error(\"verify-handler: no adamic was handed to it\");\n" +
	"\tprocess.exit(1);\n" +
	"}\n" +
	"console.log(\"handled\");\n"

// tornScript is a harness node can't parse: its line 3 closes a block nothing opened.
const tornScript = "export function measure() {\n\treturn 1;\n}}\n"

// fixtureTree is a base's files: the rules given, a module whose ./go/command/adamic builds, the workers' scripts, each
// passing, and the harnesses beside them.
func fixtureTree(rules string) map[string]string {
	return map[string]string{
		reads_lines.ExecutorsPath:            rules,
		"go.mod":                             "module standin\n\ngo 1.22\n",
		"go/command/adamic/main.go":          "package main\n\nfunc main() {}\n",
		verifyScript:                         passingScript,
		replayAllScript:                      passingScript,
		verifyHandlerScript:                  handlerScript,
		verifyUrlScript:                      passingScript,
		"go/tests/workers/replay.mjs":        "export const replay = 1;\n",
		"go/tests/workers/README.md":         "the workers\n",
		"go/performance/workers/measure.mjs": "export const measure = 1;\n",
		"go/performance/notes.txt":           "notes\n",
		"documentation.md":                   "words\n",
	}
}

// passes is a step after Workers that judges and passes, so a run whose Workers skipped still judged something and
// ends Passed, as verify's other steps do.
var passes = steward.Step{Name: "Passes", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}

// workersStep is Workers as verify holds it.
var workersStep = steward.Step{
	Name:        WorkersName,
	Phase:       report.PhaseTest,
	Run:         Workers,
	Description: WorkersDescription,
}

// verifyWorkers runs Workers, then passes, over the change from base to candidate in made's checkout, its tools run
// through tools, with go reading no go env file, using only the local toolchain and reaching no proxy
// (gate_fixture.GoVariables). An empty base runs it with none.
func verifyWorkers(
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
	return made.VerifyGiven([]steward.Step{workersStep, passes}, variables, gate_fixture.Given{Tools: tools})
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

// A change to the transport runs the whole suite in run.py's order: adamic built, then verify.mjs, replay-all.mjs,
// verify-handler.mjs handed the adamic just built, and verify-url.mjs; paths an earlier rule makes inert ask for
// nothing more. Mutants: verify-url.mjs left out for the transport, and the replay is asked for 4 of its 5 runs; the
// adamic left out of verify-handler.mjs's arguments, and the replay sees another run than the recorded one.
func TestWorkersRunsTheSuiteInOrderForAChangedTransport(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		candidate := made.Commit(map[string]string{
			"go/tests/workers/replay.mjs": "export const replay = 2;\n",
			"go/tests/workers/README.md":  "the workers, again\n",
			"go/performance/notes.txt":    "more notes\n",
		})
		run := verifyWorkers(made, base, candidate, tools)
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Fatalf("verify exited %d with findings or failures, want 0 and none\n%s", run.ExitCode, run.Said())
		}
		if got := endedOf(run, WorkersName); got != WorkersName+" Passed" {
			test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
		}
		var said []string
		for line := range strings.Lines(run.StandardOutput) {
			if index := strings.Index(line, WorkersName+": "); index >= 0 {
				said = append(said, strings.TrimSpace(line[index:]))
			}
		}
		if adamic := adamicArgument(said); !strings.HasSuffix(adamic, "/"+scratchBinary) {
			test.Errorf("verify-handler.mjs was handed %q, want the adamic the step built\n%s", adamic, run.Said())
		}
		want := []string{
			"Workers: go build ./go/command/adamic exited 0",
			"Workers: node go/tests/workers/compute/verify.mjs exited 0",
			"Workers: node go/tests/workers/replay-all.mjs exited 0",
			"Workers: node go/tests/workers/compute/verify-handler.mjs " + adamicArgument(said) + " exited 0",
			"Workers: node go/tests/workers/compute/verify-url.mjs exited 0",
		}
		if !slices.Equal(said, want) {
			test.Errorf("the step said %q, want %q", said, want)
		}
	})
}

// adamicArgument is the adamic the step handed verify-handler.mjs, as it said it, "" when it said none.
func adamicArgument(said []string) string {
	for _, line := range said {
		if rest, found := strings.CutPrefix(line, "Workers: node "+verifyHandlerScript+" "); found {
			return strings.TrimSuffix(rest, " exited 0")
		}
	}
	return ""
}

// A workers script that fails is the change's red, on the script, with node's words and what to do, and nothing runs
// after it. Mutants: a failed script read as a pass, and the run is green; the runs not stopped at the first red, and
// the replay sees a run it didn't record.
func TestWorkersFailsAtTheFirstScriptThatFails(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		candidate := made.Commit(map[string]string{verifyScript: failingScript})
		run := verifyWorkers(made, base, candidate, tools)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		want := []string{verifyScript + " WorkersScript"}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
		for _, words := range []string{"exited 1", "the twin answered 41, not 42", "fix what it says"} {
			if !strings.Contains(run.Findings[0].Message, words) {
				test.Errorf("the finding says %q, want it to say %q", run.Findings[0].Message, words)
			}
		}
		if len(run.Failures) != 1 || !strings.Contains(run.Failures[0].Message, "node "+verifyScript+" failed") {
			test.Errorf("the failures are %v, want one naming the script\n%s", run.Failures, run.Said())
		}
	})
}

// A harness node can't parse is red at the line node names, after the harness beside it that parses; a harness the
// change deletes, and every path an earlier rule makes inert, is checked by nothing, and no adamic is built for
// harnesses alone. Mutants: node's line left unread, and the red names the file alone; the harness the change deleted
// checked, and the replay sees a run it didn't record.
func TestWorkersFailsAHarnessThatDoesntParseAtItsLine(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		candidate := made.Commit(map[string]string{
			"go/performance/workers/clean.mjs": "export const clean = 1;\n",
			"go/performance/workers/torn.mjs":  tornScript,
			"go/performance/workers/README.md": "the harnesses\n",
		}, "go/performance/workers/measure.mjs")
		run := verifyWorkers(made, base, candidate, tools)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		want := []string{"go/performance/workers/torn.mjs:3 BenchWorkersSyntax"}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
		for _, words := range []string{"SyntaxError", "fix the syntax"} {
			if !strings.Contains(run.Findings[0].Message, words) {
				test.Errorf("the finding says %q, want it to say %q", run.Findings[0].Message, words)
			}
		}
		if !strings.Contains(run.StandardOutput, "Workers: node --check go/performance/workers/clean.mjs exited 0") {
			test.Errorf("the step didn't check the harness that parses first\n%s", run.Said())
		}
	})
}

// The rules are the change's own, since the change's own steward judges it: a change that rules a harness inert, ahead
// of the harnesses' rule, gives the step nothing for it, and the step skips. What keeps a change from ruling its own
// broken harness away quietly is the review of executors.txt, a guarded path on Loom's integrate road. Mutant: the
// rules read at the base, and the step checks the torn harness and the run fails.
func TestWorkersJudgesAChangeByItsOwnRules(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree(harnessRules))
	candidate := made.Commit(map[string]string{
		reads_lines.ExecutorsPath:         "inert          go/performance/*\n" + harnessRules,
		"go/performance/workers/torn.mjs": tornScript,
	})
	run := verifyWorkers(made, base, candidate, noTools(test))
	if run.ExitCode != 0 || len(run.Findings) != 0 {
		test.Fatalf("verify exited %d with findings %v, want 0 and none\n%s", run.ExitCode,
			gate_fixture.Places(run.Findings), run.Said())
	}
	if got := endedOf(run, WorkersName); !strings.HasPrefix(got, WorkersName+" Skipped") {
		test.Errorf("the step ended %q, want it Skipped", got)
	}
}

// A change that gives the step no work ends it Skipped saying so, and the command goes on: one whose every path an
// earlier rule takes, one with no base, and one whose change holds no executors.txt, whose rules give nothing to
// workers. Mutant: every path read as a workers path, and the step asks for a tool.
func TestWorkersSkipsAChangeThatGivesItNoWork(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree(fixtureRules))
	inert := made.Commit(map[string]string{
		"go/tests/workers/README.md": "the workers, again\n",
		"go/performance/notes.txt":   "more notes\n",
		"documentation.md":           "more words\n",
	})
	ruleless := gate_fixture.NewRepository(test)
	ruleTree := fixtureTree(fixtureRules)
	delete(ruleTree, reads_lines.ExecutorsPath)
	ruleBase := ruleless.Commit(ruleTree)
	ruleCandidate := ruleless.Commit(map[string]string{verifyScript: failingScript})
	for _, example := range []struct {
		name      string
		made      gate_fixture.Repository
		base      string
		candidate string
		want      string
	}{
		{name: "inert paths alone", made: made, base: base, candidate: inert,
			want: "no workers or bench-workers path in this change"},
		{name: "no base", made: made, base: "", candidate: inert,
			want: steward.VariableBaseCommit + " is unset, so there is no change to read"},
		{name: "a change with no rules", made: ruleless, base: ruleBase, candidate: ruleCandidate,
			want: "the change holds no " + reads_lines.ExecutorsPath + ", so no rule gives a path to workers"},
	} {
		run := verifyWorkers(example.made, example.base, example.candidate, noTools(test))
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Errorf("%s: verify exited %d with findings or failures, want 0 and none\n%s", example.name,
				run.ExitCode, run.Said())
		}
		if got := endedOf(run, WorkersName); got != WorkersName+" Skipped "+example.want {
			test.Errorf("%s: the step ended %q, want it Skipped saying %q", example.name, got, example.want)
		}
	}
}

// An executors.txt the change holds that doesn't parse, in any of the shapes executors.Parse refuses, is the change's
// own red, exit 1, saying Parse's own words, since the change can fix it. Mutant: a rule line with no glob skipped,
// and the change is judged by the rest.
func TestWorkersFailsAnExecutorsFileThatDoesntParse(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	for _, shape := range slices.Sorted(maps.Keys(gate_fixture.UnparsedExecutors)) {
		unparsed := fixtureRules + gate_fixture.UnparsedExecutors[shape]
		_, parseError := executors.Parse([]byte(unparsed))
		if parseError == nil {
			test.Fatalf("%s: executors.Parse read %q", shape, unparsed)
		}
		base := made.Commit(fixtureTree(fixtureRules))
		candidate := made.Commit(map[string]string{
			reads_lines.ExecutorsPath: unparsed,
			verifyScript:              failingScript,
		})
		run := verifyWorkers(made, base, candidate, noTools(test))
		if run.ExitCode != 1 || !strings.Contains(run.Said(), "doesn't parse") ||
			!strings.Contains(run.Said(), parseError.Error()) {
			test.Errorf("%s: verify exited %d, want 1 saying %q\n%s", shape, run.ExitCode, parseError, run.Said())
		}
	}
}

// A box that can't run node judged nothing, and a box with Node can, so the run is NotNow, exit 75, and never red.
// Mutant: node that couldn't be run refused, and the run exits 2.
func TestWorkersIsNotNowOnABoxWithoutNode(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree(fixtureRules))
	candidate := made.Commit(map[string]string{"go/performance/workers/torn.mjs": tornScript})
	tools := &steward.ToolRunner{
		Find: func(name string) (string, error) {
			return "", errors.New(name + " isn't installed on this box")
		},
		Run: func(context.Context, steward.ToolCommand) (steward.ToolExit, error) {
			test.Error("the step ran a tool no box holds")
			return steward.ToolExit{Code: -1}, errors.New("no tool runs here")
		},
	}
	run := verifyWorkers(made, base, candidate, tools)
	if run.ExitCode != 75 || !strings.Contains(run.StandardError, "couldn't be run on this box") {
		test.Errorf("verify exited %d, want 75 saying node couldn't be run\n%s", run.ExitCode, run.Said())
	}
}

// Each path the change touches, at its base path and its candidate path, goes to its first rule at the base: a workers
// path asks for the suite, the transport for verify-url.mjs too, and a path moved out of workers for the suite; a
// harness the candidate holds for node --check, in order, one it deleted for nothing; a change to executors.txt asks
// for the suite when the rules name workers, and for nothing when they don't.
func TestWorkersSelectsEachPathByItsFirstRule(test *testing.T) {
	test.Parallel()
	rules, parseError := executors.Parse([]byte(fixtureRules))
	if parseError != nil {
		test.Fatal(parseError)
	}
	harnesses, harnessError := executors.Parse([]byte(harnessRules))
	if harnessError != nil {
		test.Fatal(harnessError)
	}
	modified := func(changedPath string) gate.ChangedPath {
		return gate.ChangedPath{Status: gate.StatusModified, BasePath: changedPath, CandidatePath: changedPath}
	}
	for _, example := range []struct {
		name    string
		rules   executors.Policy
		changes []gate.ChangedPath
		want    selection
	}{
		{name: "a script", rules: rules, changes: []gate.ChangedPath{modified("go/tests/workers/compute/twin/run.mjs")},
			want: selection{suite: true}},
		{name: "the transport", rules: rules, changes: []gate.ChangedPath{modified(verifyUrlScript)},
			want: selection{suite: true, verifyUrl: true}},
		{name: "inert paths", rules: rules,
			changes: []gate.ChangedPath{modified("go/tests/workers/README.md"), modified("go/performance/notes.txt")}},
		{name: "a file moved out of workers", rules: rules, changes: []gate.ChangedPath{{
			Status: gate.StatusRenamed, BasePath: "go/tests/workers/old.mjs", CandidatePath: "elsewhere/old.mjs",
		}}, want: selection{suite: true}},
		{
			name:  "harnesses, one deleted",
			rules: rules,
			changes: []gate.ChangedPath{
				modified("go/performance/workers/zeta.mjs"),
				{Status: gate.StatusDeleted, BasePath: "go/performance/workers/gone.mjs"},
				{Status: gate.StatusAdded, CandidatePath: "go/performance/workers/alpha.mjs"},
			},
			want: selection{
				syntaxChecked: []string{"go/performance/workers/alpha.mjs", "go/performance/workers/zeta.mjs"},
			},
		},
		{name: "the rules, naming workers", rules: rules,
			changes: []gate.ChangedPath{modified(reads_lines.ExecutorsPath)}, want: selection{suite: true}},
		{name: "the rules, naming no workers", rules: harnesses,
			changes: []gate.ChangedPath{modified(reads_lines.ExecutorsPath)}},
	} {
		got := selectWork(example.rules, example.changes)
		if got.suite != example.want.suite || got.verifyUrl != example.want.verifyUrl ||
			!slices.Equal(got.syntaxChecked, example.want.syntaxChecked) {
			test.Errorf("%s: the selection is %+v, want %+v", example.name, got, example.want)
		}
	}
}

// The rules are read as run.py's executorMap reads them (executors.Parse): comments, modes, an allow line, reads lines
// and a-check exemptions are no rules, each rule is its two words in file order, and a glob's * spans directories, so
// markdown under workers is inert's and a deep harness bench-workers'.
func TestWorkersReadsExecutorRulesAsRunPyDoes(test *testing.T) {
	test.Parallel()
	policy, parseError := executors.Parse([]byte(fixtureRules))
	if parseError != nil {
		test.Fatal(parseError)
	}
	var got []string
	for _, rule := range policy.Rules {
		got = append(got, rule.Executor+" "+rule.Glob)
	}
	want := []string{
		"inert *.md",
		"workers go/tests/workers/*",
		"bench-workers go/performance/workers/*.mjs",
		"inert go/performance/*",
	}
	if !slices.Equal(got, want) {
		test.Errorf("the rules are %q, want %q", got, want)
	}
	for changedPath, wantExecutor := range map[string]string{
		"go/tests/workers/compute/verify.mjs":  workersExecutor,
		"go/tests/workers/compute/README.md":   "inert",
		"go/performance/workers/deep/time.mjs": benchWorkersExecutor,
		"go/performance/workers/config.capnp":  "inert",
		"cloud/x.txt":                          "",
	} {
		if got := policy.FirstExecutor(changedPath); got != wantExecutor {
			test.Errorf("FirstExecutor(%q) = %q, want %q", changedPath, got, wantExecutor)
		}
	}
}

// A change that deletes the executors.txt its base holds is refused, exit 2, naming the deletion, and runs no tool,
// never skipped as a change no rule gives to workers: deleting the rules would otherwise land a broken harness
// unjudged (gate.RefuseDeletedPolicy). Mutant: the refusal taken out of Workers, and the change ends Skipped, exit 0.
func TestWorkersRefusesAChangeThatDeletesItsRules(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree(fixtureRules))
	candidate := made.Commit(map[string]string{verifyScript: failingScript}, reads_lines.ExecutorsPath)
	run := verifyWorkers(made, base, candidate, noTools(test))
	says := "the change deletes " + reads_lines.ExecutorsPath
	if run.ExitCode != 2 || !strings.Contains(run.StandardError, says) {
		test.Errorf("verify exited %d, want 2 saying %q\n%s", run.ExitCode, says, run.Said())
	}
}

// A change that moves the executors.txt its base holds away from its path, its rules whole at another, is refused as
// one that deletes it, exit 2, naming the deletion, and runs no tool: the step reads its rules at that one path, so
// git's rename leaves nothing there to judge by. Mutant: the refusal taken out of Workers, and the change ends
// Skipped, exit 0.
func TestWorkersRefusesAChangeThatMovesItsRulesAway(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree(fixtureRules))
	moved := gate.PolicyFolder + "executors-moved.txt"
	candidate := made.Commit(map[string]string{moved: fixtureRules, verifyScript: failingScript},
		reads_lines.ExecutorsPath)
	changes, changesError := gate.ReadChangedPaths(gate.Change{Repository: made.Root}.Git(), base, candidate)
	if changesError != nil {
		test.Fatal(changesError)
	}
	if !slices.ContainsFunc(changes, func(changed gate.ChangedPath) bool {
		return changed.Status == gate.StatusRenamed && changed.BasePath == reads_lines.ExecutorsPath &&
			changed.CandidatePath == moved
	}) {
		test.Fatalf("git reads no rename of %s to %s: %v", reads_lines.ExecutorsPath, moved, changes)
	}
	run := verifyWorkers(made, base, candidate, noTools(test))
	says := "the change deletes " + reads_lines.ExecutorsPath
	if run.ExitCode != 2 || !strings.Contains(run.StandardError, says) {
		test.Errorf("verify exited %d, want 2 saying %q\n%s", run.ExitCode, says, run.Said())
	}
}
