package wide_packages

import (
	"context"
	"errors"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
	"github.com/system-inc/adamic/go/command/steward/unit_key/build_floor"
)

// passes is a step after WidePackages that judges and passes, as verify's other steps do.
var passes = steward.Step{Name: "Passes", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}

// verifyWith runs the step over candidate in made's checkout, its packages read by read and excused, and its go
// answered by goSays.
func verifyWith(
	made gate_fixture.Repository,
	candidate string,
	read func(root string, run unit_key.Runner) ([]Package, error),
	excused map[string]string,
	goSays func(command steward.ToolCommand) string,
) gate_fixture.Verified {
	step := steward.Step{
		Name:        StepName,
		Phase:       report.PhaseCheck,
		Run:         func(stepContext *steward.Context) error { return judge(stepContext, read, excused) },
		Description: StepDescription,
	}
	variables := gate_fixture.GoVariables()
	variables[steward.VariableChangeCommit] = candidate
	return made.VerifyGiven([]steward.Step{step, passes}, variables, gate_fixture.Given{Tools: &steward.ToolRunner{
		Find: func(name string) (string, error) { return "/stand-in/" + name, nil },
		Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			// Ignored: the words reach the step's own buffer, which doesn't fail a write.
			_, _ = io.WriteString(command.StandardOutput, goSays(command))
			return steward.ToolExit{}, nil
		},
	}})
}

// noGo answers for go in a test whose packages are read without it.
func noGo(steward.ToolCommand) string { return "" }

// The step ends red with a finding at each start's file and line and one for each excuse not needed, says how to write
// a start once, and names a few of the packages a start runs again. A package that couldn't be read refuses the step
// with no finding, and where a start is red too the step is red and says the package it couldn't read. Mutants: the
// starts passed over, and the red tree passes; a package that couldn't be read passed over, and its tree passes.
func TestTheStepNamesEachStartAndRefusesWhatItCouldntRead(test *testing.T) {
	test.Parallel()
	start := build_floor.Site{File: "a/start.go", Line: 12, Function: "start", Call: "exec.Command", Why: "unread: why"}
	runs := []Package{}
	for _, name := range []string{"m/a", "m/b", "m/c", "m/d", "m/e", "m/f", "m/g"} {
		runs = append(runs, Package{ImportPath: name, Unread: []build_floor.Site{start}})
	}
	failed := Package{ImportPath: "m/failed", Failed: errors.New("disk full")}
	read := Package{ImportPath: "m/read"}
	for name, held := range map[string]struct {
		packages []Package
		excused  map[string]string
		exitCode int
		places   []string
		says     []string
	}{
		"nothing wrong": {packages: []Package{read}},
		"a start, and an excuse not needed": {
			packages: append([]Package{read}, runs...),
			excused:  map[string]string{"m/read": "why"},
			exitCode: 1,
			places:   []string{"a/start.go:12 " + unreadStartRule, excusesPath + " " + unexcusingRule},
			says:     []string{"would run m/a, m/b, m/c, m/d, m/e and 2 more packages again"},
		},
		"a package that couldn't be read": {
			packages: []Package{read, failed},
			exitCode: 2,
			says:     []string{"m/failed couldn't be read", "disk full"},
		},
		"a start, and a package that couldn't be read": {
			packages: append([]Package{failed}, runs...),
			exitCode: 1,
			places:   []string{"a/start.go:12 " + unreadStartRule},
			says:     []string{"m/failed couldn't be read"},
		},
		"no package": {exitCode: 2, says: []string{"read no package"}},
	} {
		made := gate_fixture.NewRepository(test)
		candidate := made.Commit(map[string]string{"README.md": "a tree\n"})
		run := verifyWith(made, candidate, func(string, unit_key.Runner) ([]Package, error) {
			return held.packages, nil
		}, held.excused, noGo)
		if places := gate_fixture.Places(run.Findings); run.ExitCode != held.exitCode ||
			!slices.Equal(places, append([]string{}, held.places...)) {
			test.Errorf("%s: verify exited %d with %q, want %d with %q\n%s", name, run.ExitCode, places, held.exitCode,
				held.places, run.Said())
		}
		for _, words := range held.says {
			if !strings.Contains(run.Said(), words) {
				test.Errorf("%s: the run doesn't say %q\n%s", name, words, run.Said())
			}
		}
		if held.exitCode == 1 {
			if len(run.Failures) != 1 || strings.Count(strings.Join(run.Failures[0].Lines, "\n"), howToWriteIt) != 1 {
				test.Errorf("%s: the failure is %+v, want one that says once how to write a start", name, run.Failures)
			}
		}
	}
}

// The step judges the change, though the checkout around it has moved on: what unit_key asks of git is answered as git
// answers it in a checkout of the change, go runs in the change's copy, and a question the step doesn't know is an
// error. Mutant: the checkout judged, and its file is listed where the change's should be.
func TestTheStepReadsTheChangeAndNeverTheCheckout(test *testing.T) {
	test.Parallel()
	made := gate_fixture.NewRepository(test)
	candidate := made.Commit(map[string]string{
		"go.mod":         "module standin\n\ngo 1.22\n",
		"a b/file.go":    "package file\n",
		"kept/script.sh": "true\n",
	})
	want, listingError := closure.RunCommand(made.Root, "git", "ls-files", "-s", "-z")
	if listingError != nil {
		test.Fatal(listingError)
	}
	made.Commit(map[string]string{"later.go": "package later\n"}, "a b/file.go")
	answers := map[string]string{}
	goRanIn := ""
	run := verifyWith(made, candidate, func(root string, run unit_key.Runner) ([]Package, error) {
		resolved, resolveError := filepath.EvalSymlinks(root)
		if resolveError != nil {
			return nil, resolveError
		}
		for name, arguments := range map[string][]string{
			"index":  {"git", "ls-files", "-s", "-z"},
			"status": {"git", "status", "--porcelain=v1", "-z", "--untracked-files=no"},
			"tree":   {"git", "rev-parse", "--verify", "HEAD^{tree}"},
			"module": {"go", "list", "-m"},
		} {
			answer, runError := run(resolved, arguments[0], arguments[1:]...)
			if runError != nil {
				return nil, runError
			}
			answers[name] = string(answer)
		}
		if _, runError := run(resolved, "git", "log"); runError == nil {
			test.Error("a question the step has no answer to was answered")
		}
		if _, runError := run(made.Root, "go", "list", "-m"); runError == nil {
			test.Error("go ran in the checkout")
		}
		return []Package{{ImportPath: "standin"}}, nil
	}, nil, func(command steward.ToolCommand) string {
		goRanIn = command.Directory
		return "standin\n"
	})
	if run.ExitCode != 0 {
		test.Fatalf("verify exited %d, want 0\n%s", run.ExitCode, run.Said())
	}
	wanted := map[string]string{"index": string(want), "status": "", "tree": candidate + "\n", "module": "standin\n"}
	if !maps.Equal(answers, wanted) {
		test.Errorf("the step answered\n%q\nwant\n%q", answers, wanted)
	}
	if goRanIn == "" || goRanIn == made.Root {
		test.Errorf("go ran in %q, want the change's copy and not the checkout %s", goRanIn, made.Root)
	}
}
