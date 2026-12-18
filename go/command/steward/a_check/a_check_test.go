package a_check

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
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
// is a stand-in for adamic c, built from the standard library alone, answering a program by the words it holds as the
// real front end would (a refusal for `)!`, a type error for "one", a stop before C for nextTick, the darwin platform
// stop for apple/, and a clean check for anything else), and .a programs of a line or two that keep or break their
// promise as the test wants. A test whose step runs a tool runs through gate_fixture.EachRunner: replaying what the
// real go and the stand-in said over the same tree, recorded in testdata/tool_runs, and, with
// `ADAMIC_STEWARD_REAL_TOOLS=1`, running the machine's own go, handed gate_fixture's GoVariables, so it builds the
// module from itself and fetches nothing. A replay is strict, so a step that checks another program, in another order,
// or one a package owns, fails the test as surely as one that reads an outcome wrong. A test whose step should run no
// tool hands a runner that runs none.

// fakeAdamic is the stand-in for adamic c: on standard error, the words the real front end says for each kind of
// program, at the place it names, and its exit; on standard output, for a program it checks clean, the C it lowered.
const fakeAdamic = `package main

import (
	"fmt"
	"os"
	"strings"
)

// place is where trigger first sits in text, as a line and a column.
func place(text string, trigger string) (int, int) {
	index := strings.Index(text, trigger)
	return strings.Count(text[:index], "\n") + 1, index - strings.LastIndex(text[:index], "\n")
}

// main stands in for adamic c, answering a program by the words it holds.
func main() {
	if len(os.Args) != 3 || os.Args[1] != "c" {
		fmt.Fprintln(os.Stderr, "usage: adamic c <program>")
		os.Exit(2)
	}
	program := os.Args[2]
	content, readError := os.ReadFile(program)
	if readError != nil {
		fmt.Fprintf(os.Stderr, "adamic: %v\n", readError)
		os.Exit(1)
	}
	text := string(content)
	switch {
	case strings.Contains(text, "apple/"):
		fmt.Fprintf(os.Stderr, "adamic: load %s: darwin platform missing: Xcode SDK\n", program)
		os.Exit(5)
	case strings.Contains(text, ")!"):
		line, column := place(text, ")!")
		fmt.Fprintf(os.Stderr, "adamic: %s:%d:%d: Adamic 0.1 refuses the non-null assertion !\n",
			program, line, column+1)
		os.Exit(1)
	case strings.Contains(text, "\"one\""):
		line, column := place(text, "\"one\"")
		fmt.Fprintf(os.Stderr, "%s(%d,%d): error TS2322: Type 'string' is not assignable to type 'number'.\n",
			program, line, column)
		os.Exit(1)
	case strings.Contains(text, "nextTick"):
		fmt.Fprintf(os.Stderr, "adamic: %s:1:1: stage 0 can't lower node:process.Process.nextTick yet\n", program)
		os.Exit(1)
	}
	fmt.Println("int main(void) { return 0; }")
}
`

// The programs the tests check, each a line or two the stand-in answers as the real front end would.
const (
	// cleanProgram checks clean.
	cleanProgram = "const total: number = 1 + 2;\nconsole.log(total);\n"
	// goneProgram is the base's program a change deletes.
	goneProgram = "console.log(\"gone\");\n"
	// refusingProgram is refused for its non-null assertion, on its line 4.
	refusingProgram = "function missing(): string | undefined {\n\treturn undefined;\n}\n" +
		"const value = missing()!;\nconsole.log(value);\n"
	// mistypedProgram is a type error, `TS2322`, on its line 1.
	mistypedProgram = "const count: number = \"one\";\nconsole.log(count);\n"
	// laterProgram stops before C on a call stage 0 can't lower yet, which refuses nothing.
	laterProgram = "process.nextTick(() => console.log(\"later\"));\n"
	// darwinProgram imports an apple/ module, and adamic stops it at load for the darwin platform.
	darwinProgram = "import { Window } from 'apple/appkit/window';\nconst window = new Window();\n"
	// mentionProgram names an apple/ module only in a comment, and the stand-in stops it for the platform anyway.
	mentionProgram = "// names 'apple/appkit/window' only in a comment\nconsole.log(\"plain\");\n"
)

// The first lines that promise how adamic c must fail.
const (
	promisedRefusal   = "// a-check: refused the non-null assertion !\n"
	promisedTypeError = "// a-check: type error TS2322\n"
)

// fixtureRules is the base's executors.txt: a comment, a mode, rules, a reads line, and an exemption whose * spans a
// directory.
const fixtureRules = "# The fixture's rules.\n" +
	"mode enforce\n" +
	"inert          *.md\n" +
	"a-check        *.a\n" +
	"a-check-exempt evidence/*.a\n" +
	"reads cloud programs/* paths\n"

// fixtureTree is a base's files: the rules given, a module whose ./go/command/adamic is the stand-in, a package, and a
// program outside every package for a change to delete. Rules of "" leave executors.txt out.
func fixtureTree(rules string) map[string]string {
	files := map[string]string{
		"go.mod":                    "module standin\n\ngo 1.22\n",
		"go/command/adamic/main.go": fakeAdamic,
		"pkg/pkg.go":                "package pkg\n",
		"programs/gone.a":           goneProgram,
		"programs/README.md":        "the programs\n",
	}
	if rules != "" {
		files[reads_lines.ExecutorsPath] = rules
	}
	return files
}

// passes is a step after ACheck that judges and passes, so a run whose ACheck skipped still judged something and ends
// Passed, as verify's other steps do.
var passes = steward.Step{Name: "Passes", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}

// aCheckStep is ACheck as verify holds it.
var aCheckStep = steward.Step{
	Name:        ACheckName,
	Phase:       report.PhaseTest,
	Run:         ACheck,
	Description: ACheckDescription,
}

// verifyACheck runs ACheck, then passes, over the change from base to candidate in made's checkout, its tools run
// through tools, with go reading no go env file, using only the local toolchain and reaching no proxy
// (gate_fixture.GoVariables). An empty base runs it with none.
func verifyACheck(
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
	return made.VerifyGiven([]steward.Step{aCheckStep, passes}, variables, gate_fixture.Given{Tools: tools})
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

// saidLines are the lines the step said on its output, each from its name on.
func saidLines(run gate_fixture.Verified) []string {
	var said []string
	for line := range strings.Lines(run.StandardOutput) {
		if index := strings.Index(line, ACheckName+": "); index >= 0 {
			said = append(said, strings.TrimSpace(line[index:]))
		}
	}
	return said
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

// Each program the change adds or edits outside every package is checked, in path order, and keeps its first line's
// promise: one that checks clean, one stopped before C, one refused and one a type error as their first lines say, one
// beside a Go file only an ignore tag builds, and one under testdata beside a Go file there, neither of which makes a
// package. A program a package owns, at its directory or below, is checked by nothing; one the base exempts, by a glob
// whose * spans a directory, and one the change deletes, is a note. Mutants: the first line left unread, and the
// promised refusal is red; a program a package owns checked, and the replay sees a run it didn't record; any directory
// with a Go file taken as a package, and the replay is asked for fewer runs than it recorded; the exemption's glob
// stopped at a slash, and the replay sees a run it didn't record; the deleted program left unsaid.
func TestACheckHoldsEachProgramToItsFirstLine(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		candidate := made.Commit(map[string]string{
			"programs/clean.a":             cleanProgram,
			"programs/later.a":             laterProgram,
			"programs/refused.a":           promisedRefusal + refusingProgram,
			"programs/typed.a":             promisedTypeError + mistypedProgram,
			"programs/README.md":           "the programs, again\n",
			"tools/generate.go":            "//go:build ignore\n\npackage main\n",
			"tools/tool.a":                 cleanProgram + "console.log(\"tool\");\n",
			"fixtures/testdata/fixture.go": "package fixture\n",
			"fixtures/testdata/fixture.a":  cleanProgram + "console.log(\"fixture\");\n",
			"pkg/broken.a":                 mistypedProgram,
			"pkg/deep/broken.a":            mistypedProgram + "console.log(\"deep\");\n",
			"evidence/old/broken.a":        mistypedProgram + "console.log(\"evidence\");\n",
		}, "programs/gone.a")
		run := verifyACheck(made, base, candidate, tools)
		if run.ExitCode != 0 || len(run.Failures) != 0 {
			test.Fatalf("verify exited %d with failures, want 0 and none\n%s", run.ExitCode, run.Said())
		}
		if got := endedOf(run, ACheckName); got != ACheckName+" Passed" {
			test.Errorf("the step ended %q, want it Passed\n%s", got, run.Said())
		}
		wantNotes := []string{"evidence/old/broken.a ExemptProgram", "programs/gone.a DeletedProgram"}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, wantNotes) {
			test.Errorf("the findings are %v, want the notes %v\n%s", got, wantNotes, run.Said())
		}
		want := []string{
			"ACheck: go build ./go/command/adamic exited 0",
			"ACheck: adamic c fixtures/testdata/fixture.a exited 0",
			"ACheck: adamic c programs/clean.a exited 0",
			"ACheck: adamic c programs/later.a exited 1",
			"ACheck: adamic c programs/refused.a exited 1",
			"ACheck: adamic c programs/typed.a exited 1",
			"ACheck: adamic c tools/tool.a exited 0",
		}
		if got := saidLines(run); !slices.Equal(got, want) {
			test.Errorf("the step said %q, want %q", got, want)
		}
	})
}

// A program whose first line promises a refusal and that checks clean breaks its promise: a red at that first line,
// saying what adamic did and what to do. Mutant: a promised refusal met by any outcome, and the run is green.
func TestACheckFailsAHeadedRefusalThatChecksClean(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		candidate := made.Commit(map[string]string{"programs/promised.a": promisedRefusal + cleanProgram})
		run := verifyACheck(made, base, candidate, tools)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		want := []string{"programs/promised.a:1 ACheckPromise"}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
		for _, words := range []string{"checked clean", "promises it is refused the non-null assertion !",
			"fix the program"} {
			if !strings.Contains(run.Findings[0].Message, words) {
				test.Errorf("the finding says %q, want it to say %q", run.Findings[0].Message, words)
			}
		}
		if len(run.Failures) != 1 || !strings.Contains(run.Failures[0].Message, "break the promise") {
			test.Errorf("the failures are %v, want one saying a promise is broken\n%s", run.Failures, run.Said())
		}
	})
}

// A program with no promise on its first line must check clean, so one that is a type error is red at the place
// adamic names, saying the error. Mutants: an unpromised program met by any outcome but a failure, and the run is
// green; the place adamic names left unread, and the red has no line.
func TestACheckFailsAnUnheadedProgramWithATypeError(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		candidate := made.Commit(map[string]string{"programs/mistyped.a": "// counts the ones\n" + mistypedProgram})
		run := verifyACheck(made, base, candidate, tools)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		want := []string{"programs/mistyped.a:2 ACheckPromise"}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
		for _, words := range []string{"found a type error", "error TS2322", "must check clean"} {
			if !strings.Contains(run.Findings[0].Message, words) {
				test.Errorf("the finding says %q, want it to say %q", run.Findings[0].Message, words)
			}
		}
	})
}

// The exemptions are read as the change records them, since the change's own steward judges it: a change that exempts
// its own program is judged by that exemption, the program said as a note and left unchecked, and the step skips.
// What keeps a change from exempting a broken program quietly is the review of executors.txt, a guarded path on Loom's
// integrate road, never this step. Mutant: the exemptions read at the base, and the program is checked and red.
func TestACheckJudgesByTheChangesOwnExemptions(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		candidate := made.Commit(map[string]string{
			reads_lines.ExecutorsPath: fixtureRules + "a-check-exempt programs/*.a\n",
			"programs/mistyped.a":     mistypedProgram,
		})
		run := verifyACheck(made, base, candidate, tools)
		if run.ExitCode != 0 {
			test.Fatalf("verify exited %d, want 0\n%s", run.ExitCode, run.Said())
		}
		want := []string{"programs/mistyped.a ExemptProgram"}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Errorf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
	})
}

// A program adamic stops at load for the darwin platform, whose imports reach apple/, is darwin's: a finding saying
// the record that judges it isn't read yet, and the run Refused, exit 2, its reason opening darwinRecordMissing and
// naming the program, never NotNow. A platform stop of a program that names apple/ only in a comment isn't darwin's,
// and is red beside it, and the red wins. Mutants: the import key dropped, and the stop without apple/ is refused, not
// red; the darwin program held NotNow, and the run exits 75.
func TestACheckRefusesADarwinProgramWithoutItsRecordAndFailsAStopWithoutApple(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		darwinOnly := made.Commit(map[string]string{"examples/apple/app.a": darwinProgram})
		run := verifyACheck(made, base, darwinOnly, tools)
		if run.ExitCode != 2 || len(run.Failures) != 0 ||
			!strings.Contains(run.StandardError, darwinRecordMissing+" examples/apple/app.a:") {
			test.Fatalf("verify exited %d with failures, want 2 and none, refused with %s naming the program\n%s",
				run.ExitCode, darwinRecordMissing, run.Said())
		}
		want := []string{"examples/apple/app.a DarwinProgram"}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Fatalf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
		for _, words := range []string{"darwin platform missing", "reach apple/", "darwin leg record"} {
			if !strings.Contains(run.Findings[0].Message, words) {
				test.Errorf("the finding says %q, want it to say %q", run.Findings[0].Message, words)
			}
		}
		// The second candidate holds the darwin program too, since it follows the first.
		mention := made.Commit(map[string]string{"programs/plain.a": mentionProgram})
		run = verifyACheck(made, base, mention, tools)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		want = []string{"examples/apple/app.a DarwinProgram", "programs/plain.a ACheckPromise"}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Errorf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
	})
}

// An adamic whose build fails at a place in the tree is the change's red, at that place, and no program is checked
// with it. Mutant: a build that fails read as built, and the replay sees a run it didn't record.
func TestACheckFailsAnAdamicThatDoesntBuild(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		broken := strings.Replace(fakeAdamic, "\ttext := string(content)\n",
			"\ttext := string(content)\n\tundefinedHelper()\n", 1)
		line := strings.Count(broken[:strings.Index(broken, "undefinedHelper")], "\n") + 1
		candidate := made.Commit(map[string]string{
			"go/command/adamic/main.go": broken,
			"programs/clean.a":          cleanProgram,
		})
		run := verifyACheck(made, base, candidate, tools)
		if run.ExitCode != 1 {
			test.Fatalf("verify exited %d, want 1\n%s", run.ExitCode, run.Said())
		}
		want := []string{"go/command/adamic/main.go:" + strconv.Itoa(line) + " ACheckBuild"}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, want) {
			test.Errorf("the findings are %v, want %v\n%s", got, want, run.Said())
		}
	})
}

// A change that gives the step no work ends it Skipped saying so, and the command goes on, with a note for each
// program it saw and didn't check: one with no base, one with no .a, one whose programs a package owns, one whose
// programs are exempt or deleted, and one over a base with no executors.txt, which exempts nothing. Mutants: a
// deleted program left unsaid; every .a read as outside every package, and the step asks for a tool.
func TestACheckSkipsAChangeThatGivesItNoWork(test *testing.T) {
	test.Parallel()
	const skipped = "no .a program outside a Go package for adamic c to check in this change"
	for _, example := range []struct {
		name      string
		rules     string
		noBase    bool
		files     map[string]string
		removed   []string
		wantSkip  string
		wantNotes []string
	}{
		{name: "no base", rules: fixtureRules, noBase: true, files: map[string]string{"programs/x.a": cleanProgram},
			wantSkip: steward.VariableBaseCommit + " is unset, so there is no change to read"},
		{name: "no program", rules: fixtureRules, files: map[string]string{"programs/README.md": "again\n"},
			wantSkip: skipped},
		{name: "programs a package owns", rules: fixtureRules, files: map[string]string{
			"pkg/broken.a":      mistypedProgram,
			"pkg/deep/broken.a": mistypedProgram + "console.log(\"deep\");\n",
		}, wantSkip: skipped},
		{name: "an exempt program and a deleted one", rules: fixtureRules,
			files: map[string]string{"evidence/broken.a": mistypedProgram}, removed: []string{"programs/gone.a"},
			wantSkip:  skipped,
			wantNotes: []string{"evidence/broken.a ExemptProgram", "programs/gone.a DeletedProgram"}},
		{name: "a base with no executors.txt", rules: "", removed: []string{"programs/gone.a"},
			wantSkip: skipped, wantNotes: []string{"programs/gone.a DeletedProgram"}},
	} {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(example.rules))
		candidate := made.Commit(example.files, example.removed...)
		if example.noBase {
			base = ""
		}
		run := verifyACheck(made, base, candidate, noTools(test))
		if run.ExitCode != 0 || len(run.Failures) != 0 {
			test.Errorf("%s: verify exited %d with failures, want 0 and none\n%s", example.name, run.ExitCode,
				run.Said())
		}
		if got := endedOf(run, ACheckName); got != ACheckName+" Skipped "+example.wantSkip {
			test.Errorf("%s: the step ended %q, want it Skipped saying %q", example.name, got, example.wantSkip)
		}
		if got := gate_fixture.Places(run.Findings); !slices.Equal(got, example.wantNotes) {
			test.Errorf("%s: the findings are %v, want %v", example.name, got, example.wantNotes)
		}
	}
}

// ACheckAsked, which the units listing asks, answers yes exactly when the step runs rather than skips, so a listing
// never leaves out a change the step would judge or plans one it would skip: a program outside every package, one a
// package owns, one the base exempts, one the change deletes, and no program. Mutant: ACheckAsked answers yes for
// notes alone, and the exempt and deleted programs are listed while the step skips them.
func TestACheckAskedAnswersAsTheStepSkips(test *testing.T) {
	test.Parallel()
	// Every tool exits 0, so a step that doesn't skip passes, and nothing runs.
	passing := &steward.ToolRunner{
		Find: func(name string) (string, error) { return filepath.Join("/replayed", filepath.Base(name)), nil },
		Run: func(context.Context, steward.ToolCommand) (steward.ToolExit, error) {
			return steward.ToolExit{Code: 0}, nil
		},
	}
	for _, example := range []struct {
		name    string
		files   map[string]string
		removed []string
		want    bool
	}{
		{name: "a program outside every package", files: map[string]string{"programs/new.a": cleanProgram},
			want: true},
		{name: "a program a package owns", files: map[string]string{"pkg/deep/owned.a": cleanProgram}},
		{name: "a program the base exempts", files: map[string]string{"evidence/old/x.a": mistypedProgram}},
		{name: "a deleted program", files: map[string]string{}, removed: []string{"programs/gone.a"}},
		{name: "no program", files: map[string]string{"programs/README.md": "again\n"}},
	} {
		made := gate_fixture.NewRepository(test)
		base := made.Commit(fixtureTree(fixtureRules))
		candidate := made.Commit(example.files, example.removed...)
		change := gate.Change{Base: base, Candidate: candidate, Repository: made.Root}
		changes, changesError := gate.ReadChangedPaths(change.Git(), base, candidate)
		if changesError != nil {
			test.Fatal(changesError)
		}
		asked, askedError := ACheckAsked(change, changes)
		if askedError != nil {
			test.Fatalf("%s: ACheckAsked: %v", example.name, askedError)
		}
		run := verifyACheck(made, base, candidate, passing)
		ran := !strings.HasPrefix(endedOf(run, ACheckName), ACheckName+" Skipped")
		if asked != example.want || ran != example.want {
			test.Errorf("%s: ACheckAsked answered %t and the step ran %t, want both %t\n%s", example.name, asked, ran,
				example.want, run.Said())
		}
	}
}

// An executors.txt the change holds that doesn't parse, in any of the shapes executors.Parse refuses, is the change's
// own red, exit 1, saying Parse's own words, since the change can fix it, even when the base's parsed. Mutant: an
// exemption line with no glob skipped, and the change is judged.
func TestACheckFailsAnExecutorsFileThatDoesntParse(test *testing.T) {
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
			"programs/mistyped.a":     mistypedProgram,
		})
		run := verifyACheck(made, base, candidate, noTools(test))
		if run.ExitCode != 1 || !strings.Contains(run.Said(), "doesn't parse") ||
			!strings.Contains(run.Said(), parseError.Error()) {
			test.Errorf("%s: verify exited %d, want 1 saying %q\n%s", shape, run.ExitCode, parseError, run.Said())
		}
	}
}

// An adamic a signal stopped judged nothing, and a box with more room can judge it, so the run is NotNow, exit 75, and
// never red. Mutant: the signal's stop refused, and the run exits 2.
func TestACheckIsNotNowWhenASignalStopsAdamic(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree(fixtureRules))
	candidate := made.Commit(map[string]string{"programs/clean.a": cleanProgram})
	tools := &steward.ToolRunner{
		Find: func(name string) (string, error) {
			return filepath.Join(made.Root, "replayed", filepath.Base(name)), nil
		},
		Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			if filepath.Base(command.Path) == "go" {
				return steward.ToolExit{Code: 0}, nil
			}
			return steward.ToolExit{Code: -1}, nil
		},
	}
	run := verifyACheck(made, base, candidate, tools)
	if run.ExitCode != 75 || !strings.Contains(run.StandardError, "a signal stopped adamic c programs/clean.a") {
		test.Errorf("verify exited %d, want 75 saying a signal stopped adamic\n%s", run.ExitCode, run.Said())
	}
}

// An outcome is read and held to its promise as run.py's aCheckOutcome and aCheckMeets read them: a clean check or a
// stop before C is checked, then a refusal, a type error, or a failure; a promised refusal must name its rule, a
// promised type error its code (any, without one), and no promise must check clean. The red sits where adamic names
// the program, by its path alone or at the end of a longer one, else at a promising first line.
func TestACheckReadsEachOutcomeAsRunPyDoes(test *testing.T) {
	test.Parallel()
	refusal := "adamic: x.a:3:5: Adamic 0.1 refuses the non-null assertion !"
	for _, example := range []struct {
		name     string
		promise  string
		exitCode int
		said     string
		want     string
	}{
		{name: "a clean check", exitCode: 0},
		{name: "a stop before C", exitCode: 1, said: "adamic: x.a:1:1: stage 0 can't lower node:x yet"},
		{name: "a refusal unpromised", exitCode: 1, said: refusal, want: "x.a:3 was refused"},
		{name: "the refusal promised", promise: "refused the non-null assertion !", exitCode: 1, said: refusal},
		{name: "another refusal than promised", promise: "refused other", exitCode: 1, said: refusal,
			want: "x.a:3 was refused"},
		{name: "the type error promised", promise: "type error TS2591", exitCode: 1,
			said: "x.a(2,1): error TS2591: Cannot find name"},
		{name: "any type error promised", promise: "type error", exitCode: 1,
			said: "x.a(2,1): error TS2304: Cannot find name"},
		{name: "a type error promised and a clean check", promise: "type error TS2591", exitCode: 0,
			want: "x.a:1 checked clean"},
		{name: "another type error than promised", promise: "type error TS2591", exitCode: 1,
			said: "/root/tree/x.a(7,1): error TS2304: Cannot find name", want: "x.a:7 found a type error"},
		{name: "a failure", exitCode: 4, said: "adamic: compiler bug: panic", want: "x.a failed"},
		{name: "a path that only ends like the program", exitCode: 1, said: "adamic: max.a:9:1: Adamic 0.1 refuses x",
			want: "x.a was refused"},
	} {
		red, broken := brokenPromise(program{path: "x.a", promise: example.promise}, example.exitCode, example.said)
		got := ""
		if broken {
			got = gate_fixture.Reported{File: red.File, Line: red.Line}.Place()
			got = strings.TrimSuffix(got, " ") + " " + strings.TrimPrefix(red.Message, "adamic c x.a ")
		}
		if (example.want == "") != (got == "") || !strings.HasPrefix(got, example.want) {
			test.Errorf("%s: the red is %q, want one starting %q", example.name, got, example.want)
		}
	}
	for content, want := range map[string]string{
		"// a-check: refused the rule \nconst x = 1;\n": "refused the rule",
		"  // a-check:type error TS2322":                "type error TS2322",
		"// a plain comment\n":                          "",
		"const x = 1;\n// a-check: refused late\n":      "",
	} {
		if got := promiseOf([]byte(content)); got != want {
			test.Errorf("promiseOf(%q) = %q, want %q", content, got, want)
		}
	}
}

// A change that deletes the executors.txt its base holds is refused, exit 2, naming the deletion, and runs no tool,
// never judged as one with no exemptions: the step reads its exemptions from that file (gate.RefuseDeletedPolicy).
// ACheckAsked answers the same refusal. Mutant: the refusal taken out of askedWork, and the change is checked, exit 1.
func TestACheckRefusesAChangeThatDeletesItsRules(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	base := made.Commit(fixtureTree(fixtureRules))
	candidate := made.Commit(map[string]string{"programs/mistyped.a": mistypedProgram}, reads_lines.ExecutorsPath)
	run := verifyACheck(made, base, candidate, noTools(test))
	says := "the change deletes " + reads_lines.ExecutorsPath
	if run.ExitCode != 2 || !strings.Contains(run.StandardError, says) {
		test.Errorf("verify exited %d, want 2 saying %q\n%s", run.ExitCode, says, run.Said())
	}
	change := gate.Change{Base: base, Candidate: candidate, Repository: made.Root}
	changes, changesError := gate.ReadChangedPaths(change.Git(), change.Base, change.Candidate)
	if changesError != nil {
		test.Fatal(changesError)
	}
	if _, askedError := ACheckAsked(change, changes); askedError == nil || !strings.Contains(askedError.Error(), says) {
		test.Errorf("ACheckAsked answered %v, want a refusal saying %q", askedError, says)
	}
}
