package mutants

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// Each test builds a tree in a repository of its own (gate_fixture): a module of a few lines whose package doubles a
// number, two tests of it, and patches that plant a mutant the tests catch, one they don't, and one that no longer
// applies. A test whose step runs a mutant runs through gate_fixture.EachRunner: replaying what the real bash and go
// said in the mutant's checkout, recorded in testdata/tool_runs, and, with `ADAMIC_STEWARD_REAL_TOOLS=1`, running the
// machine's own, handed gate_fixture's GoVariables, so go builds the module from itself and fetches nothing. A test
// whose step should run no tool hands a runner that runs none.

// doubleSource is the fixture's package: Double, which its tests read, and Triple, which they don't.
const doubleSource = "package double\n" +
	"\n" +
	"// Double is n twice.\n" +
	"func Double(n int) int {\n" +
	"\treturn n * 2\n" +
	"}\n" +
	"\n" +
	"// Triple is n three times, which no test reads.\n" +
	"func Triple(n int) int {\n" +
	"\treturn n * 3\n" +
	"}\n"

// doubleTests are the package's two tests: one that catches Double tripling, and one that can't, since zero tripled
// is still zero.
const doubleTests = "package double\n" +
	"\n" +
	"import \"testing\"\n" +
	"\n" +
	"func TestStandinDouble(test *testing.T) {\n" +
	"\tif got := Double(3); got != 6 {\n" +
	"\t\ttest.Errorf(\"Double(3) is %d, want 6\", got)\n" +
	"\t}\n" +
	"}\n" +
	"\n" +
	"func TestStandinDoubleOfZero(test *testing.T) {\n" +
	"\tif got := Double(0); got != 0 {\n" +
	"\t\ttest.Errorf(\"Double(0) is %d, want 0\", got)\n" +
	"\t}\n" +
	"}\n"

// caughtPatch makes Double triple, which TestStandinDouble catches.
const caughtPatch = "--- a/double/double.go\n" +
	"+++ b/double/double.go\n" +
	"@@ -3,4 +3,4 @@\n" +
	" // Double is n twice.\n" +
	" func Double(n int) int {\n" +
	"-\treturn n * 2\n" +
	"+\treturn n * 3\n" +
	" }\n"

// uncaughtPatch makes Triple quadruple, which no test reads.
const uncaughtPatch = "--- a/double/double.go\n" +
	"+++ b/double/double.go\n" +
	"@@ -8,4 +8,4 @@\n" +
	" // Triple is n three times, which no test reads.\n" +
	" func Triple(n int) int {\n" +
	"-\treturn n * 3\n" +
	"+\treturn n * 4\n" +
	" }\n"

// stalePatch edits a line the package no longer holds.
const stalePatch = "--- a/double/double.go\n" +
	"+++ b/double/double.go\n" +
	"@@ -3,4 +3,4 @@\n" +
	" // Double is n twice.\n" +
	" func Double(n int) int {\n" +
	"-\treturn n + n\n" +
	"+\treturn n * 3\n" +
	" }\n"

// The patches' paths in the fixture's tree.
const (
	caughtPath   = "double/mutants/caught.patch"
	uncaughtPath = "double/mutants/uncaught.patch"
	stalePath    = "double/mutants/stale.patch"
)

// declarationPath is the fixture's declaration of its mutants.
const declarationPath = "double/double.mutants.md"

// runDouble is a Run cell that runs TestStandinDouble alone.
const runDouble = "go test -count=1 -run '^TestStandinDouble$' ./double/"

// declaration is a declaration of the given rows under a title and a table head, so its first row is at line 5.
func declaration(rows ...string) string {
	return "# The doubling mutants\n" +
		"\n" +
		"| Mutant | Edit | Patch | Red | Run |\n" +
		"| ------ | ---- | ----- | --- | --- |\n" +
		strings.Join(rows, "")
}

// mutantRow is a row of a declaration in machine form.
func mutantRow(name string, patch string, test string, run string) string {
	return "| " + name + " | an edit | `" + patch + "` | `" + test + "` | `" + run + "` |\n"
}

// fixtureTree is a base's files: the module, its package and tests, and the patches beside them.
func fixtureTree() map[string]string {
	return map[string]string{
		"go.mod":                "module standin\n\ngo 1.22\n",
		"double/double.go":      doubleSource,
		"double/double_test.go": doubleTests,
		caughtPath:              caughtPatch,
		uncaughtPath:            uncaughtPatch,
		stalePath:               stalePatch,
		"README.md":             "the doubling module\n",
	}
}

// historyLacks is what the library says of a submodule pin the history doesn't hold, which it refuses to copy.
const historyLacks = "which the history doesn't hold, and a copy never fetches it"

// passes is a step after Mutants that judges and passes, so a run whose Mutants skipped still judged something and
// ends Passed, as verify's other steps do.
var passes = steward.Step{Name: "Passes", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}

// mutantsStep is Mutants as verify holds it, but for its rows, which run atOnce side by side whatever the machine.
func mutantsStep(atOnce int) steward.Step {
	return steward.Step{
		Name:  MutantsName,
		Phase: report.PhaseTest,
		Run: func(stepContext *steward.Context) error {
			return judge(stepContext, func() (int, error) { return atOnce, nil })
		},
		Description: MutantsDescription,
	}
}

// verifyMutants runs Mutants, then passes, over the change from base to candidate in made's checkout, its tools run
// through tools, with go reading no go env file, using only the local toolchain and reaching no proxy
// (gate_fixture.GoVariables). An empty base runs it with none. Its rows run one at a time, so a recording holds what
// the tools said in one order.
func verifyMutants(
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
	return made.VerifyGiven([]steward.Step{mutantsStep(1), passes}, variables, gate_fixture.Given{Tools: tools})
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

// leftAlone fails the test unless the checkout still holds the package as committed and the repository holds no
// worktree but the checkout, so no mutant's patch or checkout outlived its row.
func leftAlone(test *testing.T, made gate_fixture.Repository) {
	test.Helper()
	held, readError := os.ReadFile(filepath.Join(made.Root, "double", "double.go"))
	if readError != nil || string(held) != doubleSource {
		test.Errorf("the checkout's double/double.go reads %q (%v), want it as committed", held, readError)
	}
	if listed := made.Git("worktree", "list", "--porcelain"); strings.Count(listed, "worktree ") != 1 {
		test.Errorf("the repository holds worktrees beside the checkout:\n%s", listed)
	}
}

// A declaration whose every row is in machine form and red on its own test passes, each row run in a checkout of its
// own, and the checkout and the repository are left as they were. Mutant: a run's test failure read past (any exit
// other than 0 taken for red, or none needed), and the test of the rows that should be red reads green.
func TestMutantsPassesWhenEveryRowIsRedOnItsOwnTest(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree())
		candidate := made.Commit(map[string]string{
			declarationPath: declaration(
				mutantRow("A", caughtPath, "TestStandinDouble", runDouble),
				mutantRow("B", caughtPath, "TestStandinDouble", "go test -count=1 ./double/"),
			),
		})
		run := verifyMutants(made, base, candidate, tools)
		if run.ExitCode != 0 || len(run.Findings) != 0 || len(run.Failures) != 0 {
			test.Fatalf("verify exited %d with findings or failures, want 0 and none\n%s", run.ExitCode, run.Said())
		}
		if got := endedOf(run, MutantsName); got != MutantsName+" Passed" {
			test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
		}
		for _, words := range []string{
			"Mutants: double/double.mutants.md:1 (" + caughtPath + "): red on TestStandinDouble",
			"Mutants: double/double.mutants.md:2 (" + caughtPath + "): red on TestStandinDouble",
			"Mutants: 1 declarations, 2 mutants in machine form run, 0 reds",
		} {
			if !strings.Contains(run.StandardOutput, words) {
				test.Errorf("the step didn't say %q\n%s", words, run.Said())
			}
		}
		leftAlone(test, made)
	})
}

// A mutant its test doesn't catch, one whose run fails on another test, and one whose patch no longer applies are each
// a red at its row's line, naming the row, while the row beside them that holds is none. Mutants: a run that exits 0
// read as red, and the uncaught row reads green; any exit other than 0 read as red, and the row red on another test
// reads green; a patch that doesn't apply run anyway, and the replay sees a run it didn't record.
func TestMutantsFailsEachRowThatGivesNoEvidence(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree())
		candidate := made.Commit(map[string]string{
			declarationPath: declaration(
				mutantRow("A", caughtPath, "TestStandinDouble", runDouble),
				mutantRow("B", uncaughtPath, "TestStandinDouble", runDouble),
				mutantRow("C", caughtPath, "TestStandinDoubleOfZero", "go test -count=1 ./double/"),
				mutantRow("D", stalePath, "TestStandinDouble", runDouble),
			),
		})
		run := verifyMutants(made, base, candidate, tools)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		want := []string{
			declarationPath + ":6 MutantNotCaught",
			declarationPath + ":7 MutantRedOnAnotherTest",
			declarationPath + ":8 MutantPatchDoesntApply",
		}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
		for index, words := range [][]string{
			{declarationPath + ":2", "exited 0", "doesn't catch the mutant"},
			{declarationPath + ":3", "exited 1", "TestStandinDoubleOfZero's own", "--- FAIL: TestStandinDouble"},
			{declarationPath + ":4", stalePath, "doesn't apply"},
		} {
			for _, word := range words {
				if !strings.Contains(run.Findings[index].Message, word) {
					test.Errorf("the finding %q doesn't say %q", run.Findings[index].Message, word)
				}
			}
		}
		if len(run.Failures) != 1 || !strings.Contains(run.Failures[0].Message, "3 reds") {
			test.Errorf("the failures are %v, want one counting 3 reds\n%s", run.Failures, run.Said())
		}
		leftAlone(test, made)
	})
}

// A row that isn't in machine form is a red at its line naming the row and each cell that doesn't read, whatever its
// table holds, and so is a declaration with no table of mutants, and nothing is run for either. Mutant: the form
// left unchecked, and the rows read as runnable ask for a tool.
func TestMutantsFailsARowNotInMachineForm(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree())
	candidate := made.Commit(map[string]string{
		"notes/legacy.mutants.md": "# Mutants written for a person\n" +
			"\n" +
			"| Mutant | Edit | Red |\n" +
			"| :----- | ---- | --- |\n" +
			"| A | Double triples | `TestStandinDouble` |\n",
		declarationPath: declaration(
			mutantRow("A", "double/mutants/caught.txt", "TestStandinDouble", runDouble),
			mutantRow("B", "../outside.patch", "TestStandinDouble", runDouble),
			mutantRow("C", caughtPath, "Test Standin Double", runDouble),
		),
		"notes/prose.mutants.md": "Undo the doubling by hand and watch TestStandinDouble go red.\n",
	})
	run := verifyMutants(made, base, candidate, noTools(test))
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	want := []string{
		declarationPath + ":5 MutantNotInMachineForm",
		declarationPath + ":6 MutantNotInMachineForm",
		declarationPath + ":7 MutantNotInMachineForm",
		"notes/legacy.mutants.md:5 MutantNotInMachineForm",
		"notes/prose.mutants.md MutantsWithoutTable",
	}
	if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
		test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
	}
	said := map[string][]string{
		declarationPath + ":1":      {"its Patch cell doesn't read", "write the row in machine form"},
		declarationPath + ":2":      {"its Patch cell doesn't read", "write the row in machine form"},
		declarationPath + ":3":      {"its Red cell doesn't read", "write the row in machine form"},
		"notes/legacy.mutants.md:1": {"its Patch and Run cells don't read", "write the row in machine form"},
		"notes/prose.mutants.md":    {"declares no mutant row", "| Mutant |"},
	}
	for _, finding := range run.Findings {
		name := *finding.File
		if finding.Line != nil {
			name, _, _ = strings.Cut(finding.Message, ": ")
		}
		words, named := said[name]
		if !named {
			test.Errorf("the finding %q names no row this test declares", finding.Message)
		}
		for _, word := range words {
			if !strings.Contains(finding.Message, word) {
				test.Errorf("the finding %q doesn't say %q", finding.Message, word)
			}
		}
	}
}

// A change that gives the step no work ends it Skipped saying so, and the command goes on: one that edits no
// declaration, one that deletes its only declaration, and one with no base. Mutant: every changed path read as a
// declaration, and the step reads a row from double/double.go's table-less text and red.
func TestMutantsSkipsAChangeThatGivesItNoWork(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	tree := fixtureTree()
	tree[declarationPath] = declaration(mutantRow("A", caughtPath, "TestStandinDouble", runDouble))
	base := made.Commit(tree)
	edited := made.Commit(map[string]string{"double/double.go": doubleSource + "\n// Quadruple is unwritten.\n"})
	deleted := made.Commit(nil, declarationPath)
	for _, example := range []struct {
		name      string
		base      string
		candidate string
		want      string
	}{
		{name: "no declaration edited", base: base, candidate: edited,
			want: "no *.mutants.md added or edited in this change, nor beside an adapter it changes"},
		{name: "the declaration deleted", base: edited, candidate: deleted,
			want: "no *.mutants.md added or edited in this change, nor beside an adapter it changes"},
		{name: "no base", base: "", candidate: edited,
			want: steward.VariableBaseCommit + " is unset, so there is no change to read"},
	} {
		run := verifyMutants(made, example.base, example.candidate, noTools(test))
		if run.ExitCode != 0 {
			test.Errorf("%s: verify exited %d, want 0\n%s", example.name, run.ExitCode, run.Said())
		}
		if got := endedOf(run, MutantsName); got != MutantsName+" Skipped "+example.want {
			test.Errorf("%s: the step ended %q, want it Skipped saying %q", example.name, got, example.want)
		}
	}
	asked, askedError := MutantsAsked(gate.Change{}, []gate.ChangedPath{
		{Status: gate.StatusDeleted, BasePath: declarationPath},
		{Status: gate.StatusModified, BasePath: "README.md", CandidatePath: "README.md", CandidateMode: "100644"},
	})
	if asked || askedError != nil {
		test.Errorf("a change deleting its declaration asked %t (%v), want false", asked, askedError)
	}
	asked, askedError = MutantsAsked(gate.Change{}, []gate.ChangedPath{{Status: gate.StatusRenamed,
		BasePath: "old.mutants.md", CandidatePath: "double/double.mutants.md", CandidateMode: "100644"}})
	if !asked || askedError != nil {
		test.Errorf("a change moving a declaration asked %t (%v), want true", asked, askedError)
	}
}

// A mutant's checkout links each submodule to the checkout's, and removing it takes the link and the worktree away
// and leaves the checkout's submodule whole. A change whose submodule pin the history doesn't hold can't be copied
// into the tree the step judges, so the run is refused, exit 2, naming the submodule, before any mutant runs, whatever
// the checkout holds: the change's tree is the library's copy of the change, never the checkout. Mutants: the link
// left out, and the checkout's submodule isn't read through the tree; the step judged in the checkout, and it runs a
// tool.
func TestMutantsLinksTheCheckoutsSubmodulesAtTheCandidatesPins(test *testing.T) {
	test.Parallel()
	inner := gate_fixture.NewRepository(test)
	innerHead := inner.Commit(map[string]string{"inner.txt": "inside\n"})
	made := gate_fixture.NewRepository(test)
	made.Git("clone", "--quiet", inner.Root, "libraries/inner")
	base := made.Commit(fixtureTree())
	candidate := made.Commit(map[string]string{
		declarationPath: declaration(mutantRow("A", caughtPath, "TestStandinDouble", runDouble)),
	})
	change := gate.Change{Base: base, Candidate: candidate, Repository: made.Root}
	gitlinks, gitlinksError := gate.GitlinksAt(change.Git(), candidate)
	if gitlinksError != nil || len(gitlinks) != 1 || gitlinks["libraries/inner"] != innerHead {
		test.Fatalf("the candidate's submodules read %v (%v), want libraries/inner at %s", gitlinks, gitlinksError,
			innerHead)
	}
	directory := filepath.Join(test.TempDir(), treeName)
	tree, addError := gate.AddWorktree(change, change.Candidate, directory, nil)
	if addError != nil {
		test.Fatal(addError)
	}
	if layError := tree.LaySubmodules(change, made.Root); layError != nil {
		test.Fatalf("the checkout holding libraries/inner at its pin wasn't linked: %v", layError)
	}
	if read, readError := os.ReadFile(filepath.Join(directory, "libraries", "inner", "inner.txt")); readError != nil ||
		string(read) != "inside\n" {
		test.Errorf("the tree's libraries/inner/inner.txt reads %q (%v), want the checkout's", read, readError)
	}
	if read, readError := os.ReadFile(filepath.Join(directory, declarationPath)); readError != nil ||
		!strings.Contains(string(read), "| A |") {
		test.Errorf("the tree's %s reads %q (%v), want the candidate's", declarationPath, read, readError)
	}
	if removeError := tree.Remove(); removeError != nil {
		test.Fatal(removeError)
	}
	if _, statError := os.Lstat(directory); !errors.Is(statError, os.ErrNotExist) {
		test.Errorf("the tree is still at %s (%v)", directory, statError)
	}
	if read, readError := os.ReadFile(filepath.Join(made.Root, "libraries", "inner", "inner.txt")); readError != nil ||
		string(read) != "inside\n" {
		test.Errorf("the checkout's libraries/inner/inner.txt reads %q (%v) once the tree is removed", read, readError)
	}
	if listed := made.Git("worktree", "list", "--porcelain"); strings.Count(listed, "worktree ") != 1 {
		test.Errorf("the repository holds worktrees beside the checkout:\n%s", listed)
	}
	made.Git("-C", "libraries/inner", "commit", "--quiet", "--allow-empty", "--message", "moved")
	run := verifyMutants(made, base, candidate, noTools(test))
	if got := endedOf(run, MutantsName); run.ExitCode != 2 || got != MutantsName+" Skipped" ||
		!strings.Contains(run.Said(), "libraries/inner pins the commit "+innerHead) ||
		!strings.Contains(run.Said(), historyLacks) {
		test.Errorf("over a submodule pin the history lacks, verify exited %d and the step ended %q, want 2, "+
			"Skipped and the pin named\n%s", run.ExitCode, got, run.Said())
	}
	bare := gate_fixture.NewRepository(test)
	bareBase := bare.Commit(fixtureTree())
	// The submodule's directory is there and empty, as a checkout that never laid it holds it, so the commit keeps the
	// pin rather than reading the submodule as deleted.
	if makeError := os.MkdirAll(filepath.Join(bare.Root, "libraries", "inner"), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	bare.Git("update-index", "--add", "--cacheinfo", "160000,"+innerHead+",libraries/inner")
	bareCandidate := bare.Commit(map[string]string{
		declarationPath: declaration(mutantRow("A", caughtPath, "TestStandinDouble", runDouble)),
	})
	run = verifyMutants(bare, bareBase, bareCandidate, noTools(test))
	if run.ExitCode != 2 || !strings.Contains(run.Said(), historyLacks) {
		test.Errorf("over a checkout with no submodule, verify exited %d, want 2 naming the pin the history lacks\n%s",
			run.ExitCode, run.Said())
	}
}

// Rows are counted from 1 across every table headed `| Mutant |` in the file, at their own lines, each cell's one
// pair of backticks taken off; the line under a head is no row, a line that isn't a table's ends the table, and a
// table under another head holds none. Mutants: the count started again at each table, and the second table's row
// reads as its first; a line outside a table left the table open, and the other table's row is read.
func TestMutantsCountsRowsAcrossTheFilesTables(test *testing.T) {
	test.Parallel()
	content := "# Two tables\n" +
		"\n" +
		"| Mutant | Patch | Red | Run |\n" +
		"| :----: | ----- | --- | --- |\n" +
		"| A | `a.patch` | `TestA` | `go test ./a/` |\n" +
		"\n" +
		"| Case | Patch | Red | Run |\n" +
		"| ---- | ----- | --- | --- |\n" +
		"| x | `x.patch` | `TestX` | `go test ./x/` |\n" +
		"\n" +
		"  | mutant | run | red | patch |\n" +
		"  | --- | --- | --- | --- |\n" +
		"  | B | python3 -m unittest b | test_b.Cases.test_b | b/b.patch |\n"
	rows := readRows("two.mutants.md", []byte(content))
	want := []row{
		{file: "two.mutants.md", ordinal: 1, line: 5, patch: "a.patch", test: "TestA", run: "go test ./a/"},
		{file: "two.mutants.md", ordinal: 2, line: 13, patch: "b/b.patch", test: "test_b.Cases.test_b",
			run: "python3 -m unittest b"},
	}
	if !slices.EqualFunc(rows, want, func(got row, wanted row) bool {
		return got.file == wanted.file && got.ordinal == wanted.ordinal && got.line == wanted.line &&
			got.patch == wanted.patch && got.test == wanted.test && got.run == wanted.run && len(got.unread) == 0
	}) {
		test.Errorf("the rows read\n%+v\nwant\n%+v", rows, want)
	}
	if got := rows[1].name(); got != "two.mutants.md:2" {
		test.Errorf("the second row is named %q, want two.mutants.md:2", got)
	}
}

// A run is red on its test when it says that test's own failure as Go or unittest says one, and on no other test's,
// nor on a test whose name only begins the same. Mutant: the name's closing ` (` left out, and a run that failed
// TestStandinDoubleOfZero reads red on TestStandinDouble; a run's last lines read alone (last-lines-read-alone), and a
// test that logs more than they hold reads as no failure of its own.
func TestMutantsReadsATestsOwnFailureLine(test *testing.T) {
	test.Parallel()
	for _, example := range []struct {
		name  string
		lines []string
		test  string
		want  bool
	}{
		{name: "go", lines: []string{"--- FAIL: TestStandinDouble (0.00s)", "FAIL"}, test: "TestStandinDouble",
			want: true},
		{name: "a go subtest, indented", lines: []string{"--- FAIL: TestCases (0.00s)",
			"    --- FAIL: TestCases/zero (0.00s)"}, test: "TestCases/zero", want: true},
		{name: "unittest", lines: []string{"FAIL: test_b (test_b.Cases.test_b)", "FAILED (failures=1)"},
			test: "test_b", want: true},
		{name: "a test that logs much", lines: append([]string{"--- FAIL: TestStandinDouble (0.00s)"},
			slices.Repeat([]string{"    double_test.go:7: a line of the run it read"}, 60)...),
			test: "TestStandinDouble", want: true},
		{name: "another test", lines: []string{"--- FAIL: TestStandinDoubleOfZero (0.00s)"},
			test: "TestStandinDouble", want: false},
		{name: "a build that broke", lines: []string{"FAIL\tstandin/double [build failed]"},
			test: "TestStandinDouble", want: false},
	} {
		ran := steward.ToolResult{ExitCode: 1, Output: []byte(strings.Join(example.lines, "\n") + "\n")}
		if got := redOn(ran, example.test); got != example.want {
			test.Errorf("%s: red on %s read %t, want %t", example.name, example.test, got, example.want)
		}
	}
}

// A change to a stage 3 adapter runs the declarations beside it though it doesn't edit them, since an adapter's
// mutants are its plants: one directly in the adapter's directory is read, and red here for holding no table, while
// one in a subdirectory, and one beside an adapter the change removes whole, aren't. Mutants: the adapters'
// declarations left unread, and the step skips; a subdirectory's declaration read, and proofs/deep.mutants.md is red
// too.
func TestMutantsRunsTheDeclarationsBesideAChangedAdapter(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	tree := fixtureTree()
	tree["adamic/language/adapt/10-doubling/adapt.cjs"] = "module.exports = {};\n"
	tree["adamic/language/adapt/10-doubling/LEDGER.md"] = "- **Type-only doubling.**\n"
	tree["adamic/language/adapt/10-doubling/plants.mutants.md"] = "Undo the doubling by hand.\n"
	tree["adamic/language/adapt/10-doubling/proofs/deep.mutants.md"] = "A proof's own notes.\n"
	tree["adamic/language/adapt/20-gone/adapt.cjs"] = "module.exports = {};\n"
	tree["adamic/language/adapt/20-gone/LEDGER.md"] = "none: gone soon.\n"
	tree["adamic/language/adapt/20-gone/plants.mutants.md"] = "Nothing to run.\n"
	base := made.Commit(tree)
	candidate := made.Commit(
		map[string]string{"adamic/language/adapt/10-doubling/adapt.cjs": "module.exports = { doubled: true };\n"},
		"adamic/language/adapt/20-gone/adapt.cjs",
		"adamic/language/adapt/20-gone/LEDGER.md",
		"adamic/language/adapt/20-gone/plants.mutants.md",
	)
	run := verifyMutants(made, base, candidate, noTools(test))
	if run.ExitCode != 1 {
		test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
	}
	want := []string{"adamic/language/adapt/10-doubling/plants.mutants.md MutantsWithoutTable"}
	if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
		test.Errorf("the findings are %v, want %v\n%s", got, want, run.Said())
	}
}
