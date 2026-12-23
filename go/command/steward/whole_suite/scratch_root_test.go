package whole_suite

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// noJobScratch reads the variables of a job whose runner names no scratch, so the scratch root is the machine's
// temporary directory, where a recorded run names its scratch.
func noJobScratch(string) (string, bool) {
	return "", false
}

// jobScratchAt reads the variables of a job whose runner names named as its scratch.
func jobScratchAt(named string) func(name string) (string, bool) {
	return func(name string) (string, bool) {
		if name != jobScratchVariable {
			return "", false
		}
		return named, true
	}
}

// The scratch root is the job's scratch Loom's runner names when it is an absolute path to a directory, cleaned, so a
// scratch made in it is one removeScratch takes as directly in it. Mutant: the variable ignored (the root is the
// machine's temporary directory).
func TestScratchRootIsTheJobsScratch(test *testing.T) {
	test.Parallel()
	jobScratch := test.TempDir()
	for _, named := range []string{jobScratch, jobScratch + "/", jobScratch + "/./"} {
		if root, notTaken := scratchRootOf(jobScratchAt(named)); root != jobScratch || notTaken != nil {
			test.Errorf("%s named %q answered %s (%v), want %s", jobScratchVariable, named, root, notTaken,
				jobScratch)
		}
	}
}

// With no job's scratch named, the variable unset or empty, the scratch root is the machine's temporary directory, and
// so it is for a variable naming a relative path, a path that isn't there or a file, each of those answered with why
// it wasn't taken, for the step to say, the stat's own error wrapped. Mutants: a relative path taken (it answers
// relative/scratch); the directory never asked for (it answers the file); the stat's error formatted, not wrapped (a
// missing path isn't fs.ErrNotExist).
func TestScratchRootFallsBackToTheTemporaryDirectory(test *testing.T) {
	test.Parallel()
	temporary := filepath.Clean(os.TempDir())
	file := filepath.Join(test.TempDir(), "file")
	missing := filepath.Join(test.TempDir(), "missing")
	if writeError := os.WriteFile(file, []byte("a file, no directory\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	for _, row := range []struct {
		name   string
		lookup func(name string) (string, bool)
		why    string
	}{
		{"unset", noJobScratch, ""},
		{"empty", jobScratchAt(""), ""},
		{"relative", jobScratchAt("relative/scratch"), `is "relative/scratch", a relative path`},
		{"missing", jobScratchAt(missing), "names a path that can't be read: stat " + missing + ": "},
		{"a file", jobScratchAt(file), "is " + file + ", which isn't a directory"},
	} {
		root, notTaken := scratchRootOf(row.lookup)
		if root != temporary {
			test.Errorf("%s: the scratch root is %s, want the machine's temporary directory %s", row.name, root,
				temporary)
		}
		if row.why == "" && notTaken != nil {
			test.Errorf("%s: answered %v, want nothing said", row.name, notTaken)
		}
		if row.why != "" && (notTaken == nil || !strings.Contains(notTaken.Error(), row.why)) {
			test.Errorf("%s: answered %v, want it to say %q", row.name, notTaken, row.why)
		}
	}
	if _, notTaken := scratchRootOf(jobScratchAt(missing)); !errors.Is(notTaken, fs.ErrNotExist) {
		test.Errorf("a missing path answered %v, which doesn't wrap the stat's %v", notTaken, fs.ErrNotExist)
	}
}

// removeScratch removes a scratch directly in its root named with the step's prefix, and leaves, saying so, one with
// the prefix in another directory, one in the root without the prefix, and one a level deeper in the root. Mutants:
// the root read as the machine's temporary directory (the scratch in the root stays); the prefix never held (the one
// without it is removed); the root matched as a prefix of the scratch's directory (the deeper one is removed).
func TestRemoveScratchRemovesOnlyItsOwnInTheRoot(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	root := test.TempDir()
	made := func(directory string, pattern string) string {
		test.Helper()
		path, makeError := os.MkdirTemp(directory, pattern)
		if makeError != nil {
			test.Fatal(makeError)
		}
		return path
	}
	own := made(root, scratchPrefix)
	elsewhere := made(test.TempDir(), scratchPrefix)
	unprefixed := made(root, "other-")
	deeper := made(made(root, scratchPrefix), scratchPrefix)
	step := steward.Step{Name: TestsName, Phase: report.PhaseTest, Run: func(stepContext *steward.Context) error {
		for _, scratch := range []string{own, elsewhere, unprefixed, deeper} {
			removeScratch(stepContext.StandardOutput, TestsName, root, scratchPrefix, scratch)
		}
		return nil
	}}
	run := verifyOnTheRoad(fixture, []steward.Step{step}, report.RunReasonIntegrate, merge, noTools(test))
	if run.ExitCode != 0 {
		test.Fatalf("verify exited %d, want 0\n%s", run.ExitCode, run.Said())
	}
	if _, statError := os.Lstat(own); !errors.Is(statError, fs.ErrNotExist) {
		test.Errorf("the scratch %s, directly in the root and named with the prefix, is still there (%v)", own,
			statError)
	}
	for _, kept := range []string{elsewhere, unprefixed, deeper} {
		if _, statError := os.Lstat(kept); statError != nil {
			test.Errorf("%s was removed, and isn't a %s* directory directly in %s (%v)", kept, scratchPrefix, root,
				statError)
		}
		said := "Tests: the scratch " + kept + " stays: it isn't a " + scratchPrefix + "* directory in " + root + "\n"
		if !strings.Contains(run.Said(), said) {
			test.Errorf("the run doesn't say %q\n%s", said, run.Said())
		}
	}
}

// Products makes the two steps' scratch in the job's scratch Loom's runner names: the tree Tests hands bash is in a
// scratch directly there, the suite's `TMPDIR` and `GOTMPDIR` are that scratch's own with the variable taken from the
// suite, Tests says what the run took of the scratch's filesystem, and the scratch is gone after the run. Its bash is a
// stand-in that says nothing and exits 0, and its plan reuses every package, so the run needs no recording. Mutants:
// the variable ignored (the tree is in the machine's temporary directory); the removal held to the machine's temporary
// directory (the scratch stays).
func TestWholeSuiteMakesItsScratchInTheJobsScratch(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	jobScratch := test.TempDir()
	asked := steward.ToolCommand{}
	treeThere := false
	tools := &steward.ToolRunner{
		Find: func(name string) (string, error) { return filepath.Join("/stand-in", name), nil },
		Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			asked = command
			if len(command.Arguments) >= 5 {
				_, statError := os.Stat(command.Arguments[3])
				treeThere = statError == nil
			}
			return steward.ToolExit{Code: 0}, nil
		},
	}
	variables := gate_fixture.Integrating(gate_fixture.GoVariables(), fixture.base, merge)
	variables[steward.VariableRunReason] = string(report.RunReasonIntegrate)
	variables[steward.VariableGitRepository] = filepath.Join(fixture.made.Root, ".git")
	variables[jobScratchVariable] = jobScratch
	steps := suiteSteps(planning(newSuite(fixture.block, jobScratchAt(jobScratch), noKeys), everyPackageReused))
	run := fixture.made.VerifyGiven(append(steps, passes), variables, gate_fixture.Given{Tools: tools})
	if run.ExitCode != 0 || endedOf(run) != TestsName+" Passed" || len(asked.Arguments) < 5 {
		test.Fatalf("verify exited %d with %q having asked bash for %q, want 0, Tests Passed and the suite run\n%s",
			run.ExitCode, endedOf(run), asked.Arguments, run.Said())
	}
	scratch := filepath.Dir(asked.Arguments[3])
	if filepath.Dir(scratch) != jobScratch || !strings.HasPrefix(filepath.Base(scratch), scratchPrefix) {
		test.Fatalf("the tree was copied into %s, want a %s* directory in the job's scratch %s", scratch,
			scratchPrefix, jobScratch)
	}
	if !treeThere {
		test.Errorf("the tree %s wasn't there when bash was asked to run the suite in it", asked.Arguments[3])
	}
	temporary := filepath.Join(scratch, temporaryName)
	for _, want := range []string{"TMPDIR=" + temporary, "GOTMPDIR=" + temporary} {
		if !slices.Contains(asked.Variables, want) {
			test.Errorf("the suite ran without %s, its variables %q", want, asked.Variables)
		}
	}
	if slices.ContainsFunc(asked.Variables, func(variable string) bool {
		return strings.HasPrefix(variable, jobScratchVariable+"=")
	}) {
		test.Errorf("the suite ran with %s set, which sandboxed-job.sh would put its caches in", jobScratchVariable)
	}
	if !strings.Contains(run.Said(), "Tests: scratch used ") ||
		!strings.Contains(run.Said(), " on "+mountOf(jobScratch)) {
		test.Errorf("the run doesn't say what it took of the job's scratch's filesystem, %s\n%s",
			mountOf(jobScratch), run.Said())
	}
	if _, statError := os.Lstat(scratch); !errors.Is(statError, fs.ErrNotExist) {
		test.Errorf("the scratch %s is still there after the run (%v)", scratch, statError)
	}
}

// Box's headroom reads the scratch root: the job's scratch Loom's runner names when it is a directory, and the
// machine's temporary directory, said with why, when the variable names a relative path. Each run is on a box with no
// image, so it runs no tool, and its hold names that gap alone. Mutant: the variable ignored (the headroom names the
// machine's temporary directory).
func TestBoxStepReadsTheHeadroomOfTheScratchRoot(test *testing.T) {
	test.Parallel()
	fixture := newSuiteFixture(test)
	merge := fixture.made.Commit(map[string]string{judgedPath: "merge\n"})
	missing := filepath.Join(test.TempDir(), "no-image")
	jobScratch := test.TempDir()
	temporary := filepath.Clean(os.TempDir())
	for _, row := range []struct {
		named string
		root  string
		said  []string
	}{
		{jobScratch, jobScratch, nil},
		{"relative/scratch", temporary, []string{"Box: the scratch goes in " + temporary + ", since " +
			jobScratchVariable + " is \"relative/scratch\", a relative path"}},
	} {
		probes := goodProbes(test)
		probes.lookup = jobScratchAt(row.named)
		run := verifyBox(fixture, missing, probes, report.RunReasonIntegrate, merge, noTools(test))
		heldNaming(test, run, "1 gap:", append([]string{"Box: headroom: " + row.root + ", on "}, row.said...)...)
	}
}
