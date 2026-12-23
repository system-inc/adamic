package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/whole_suite"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// Each test builds its own repository under its temporary directory, with git's environment from toolchain, which
// reads no configuration but the repository's own, and an identity and clock of the test's, so nothing of the
// machine's git reaches it.

// changeRepository is a repository a test writes commits into.
type changeRepository struct {
	test      *testing.T
	directory string
}

// newChangeRepository makes an empty repository under the test's temporary directory.
func newChangeRepository(test *testing.T) changeRepository {
	test.Helper()
	repository := changeRepository{test: test, directory: test.TempDir()}
	repository.git("init", "--quiet")
	return repository
}

// git runs git in the repository, failing the test when it fails, and is its standard output, trimmed.
func (repository changeRepository) git(arguments ...string) string {
	repository.test.Helper()
	command := toolchain.GitCommandIn(repository.directory, arguments...)
	command.Env = append(command.Env, "TZ=UTC", "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid",
		"GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z")
	output, runError := command.CombinedOutput()
	if runError != nil {
		repository.test.Fatalf("git %s: %v\n%s", strings.Join(arguments, " "), runError, output)
	}
	return strings.TrimSpace(string(output))
}

// commit writes files, removes removed, commits every change, and is the commit's full name.
func (repository changeRepository) commit(files map[string]string, removed ...string) string {
	repository.test.Helper()
	writeTree(repository.test, repository.directory, files)
	for _, path := range removed {
		if removeError := os.Remove(filepath.Join(repository.directory, filepath.FromSlash(path))); removeError != nil {
			repository.test.Fatal(removeError)
		}
	}
	repository.git("add", "--all")
	repository.git("commit", "--quiet", "--allow-empty", "--message", "change")
	return repository.git("rev-parse", "HEAD")
}

// movedChange builds a base and a candidate on it. The candidate moves the folder tools to scripts while README.md and
// guide/start.md still name it, and a log, a dated record, names it too; it moves a csv, adds a file under data/, and
// adds a line to a log the base already tracks. The candidate is the checkout's `HEAD`.
func movedChange(test *testing.T) (repository changeRepository, base string, candidate string) {
	test.Helper()
	repository = newChangeRepository(test)
	base = repository.commit(map[string]string{
		"tools/run.sh":   "echo run\n",
		"README.md":      "Run tools/run.sh first.\n",
		"guide/start.md": "Start here,\nthen run tools/run.sh again.\n",
		"notes/old.log":  "first\n",
		"tables/old.csv": "a,b\n",
	})
	candidate = repository.commit(map[string]string{
		"scripts/run.sh":  "echo run\n",
		"tables/new.csv":  "a,b\n",
		"data/fresh.json": "{}\n",
		"results/run.log": "ran tools/run.sh\n",
		"notes/old.log":   "first\nsecond\n",
	}, "tools/run.sh", "tables/old.csv")
	return repository, base, candidate
}

// verified is what one verify run said: its exit code, its output, and the Finding, Failure and StepEnded objects its
// report holds.
type verified struct {
	exitCode       int
	standardOutput string
	standardError  string
	findings       []reportedObject
	failures       []reportedObject
	stepsEnded     []reportedObject
}

// reportedObject is the part of one report object the tests read: its type, and the fields of a Finding, a Failure and
// a StepEnded they check, each absent field its zero value or nil.
type reportedObject struct {
	Type    string  `json:"type"`
	Name    string  `json:"name"`
	Outcome string  `json:"outcome"`
	Reason  *string `json:"reason"`
	File    *string `json:"file"`
	Line    *uint64 `json:"line"`
	Rule    string  `json:"rule"`
	Message string  `json:"message"`
}

// verifyStep runs verify with step alone in root, with the runner's variables given.
func verifyStep(test *testing.T, root string, step steward.Step, variables map[string]string) verified {
	test.Helper()
	return verifySteps(test, root, []steward.Step{step}, variables)
}

// verifySteps runs verify with steps in root, with the runner's variables given.
func verifySteps(test *testing.T, root string, steps []steward.Step, variables map[string]string) verified {
	test.Helper()
	project := steward.Project{Name: "adamic", Verify: &steward.Command{Steps: steps}}
	// The report goes to a file of its own, since on a log it is framed and can't be read as it is.
	reportPath := filepath.Join(test.TempDir(), "report.jsonl")
	var standardOutput bytes.Buffer
	var standardError bytes.Buffer
	exitCode := steward.Run(project, []string{"verify", "--report", reportPath}, steward.Environment{
		StandardOutput:   &standardOutput,
		StandardError:    &standardError,
		Variables:        variables,
		WorkingDirectory: root,
		Now:              time.Now,
	})
	reported, readError := os.ReadFile(reportPath)
	if readError != nil {
		test.Fatal(readError)
	}
	run := verified{exitCode: exitCode, standardOutput: standardOutput.String(), standardError: standardError.String()}
	lines := bufio.NewScanner(bytes.NewReader(reported))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		// The report's last line is its end line, which isn't an object.
		if !bytes.HasPrefix(lines.Bytes(), []byte("{")) {
			continue
		}
		var object reportedObject
		if decodeError := json.Unmarshal(lines.Bytes(), &object); decodeError != nil {
			test.Fatalf("the report holds a line that isn't JSON: %v\n%s", decodeError, lines.Bytes())
		}
		switch object.Type {
		case string(report.TypeFinding):
			run.findings = append(run.findings, object)
		case string(report.TypeFailure):
			run.failures = append(run.failures, object)
		case string(report.TypeStepEnded):
			run.stepsEnded = append(run.stepsEnded, object)
		}
	}
	if scanError := lines.Err(); scanError != nil {
		test.Fatal(scanError)
	}
	return run
}

// findingPlaces are each finding's file, and its line when it has one, sorted.
func findingPlaces(findings []reportedObject) []string {
	var places []string
	for _, finding := range findings {
		place := ""
		if finding.File != nil {
			place = *finding.File
		}
		if finding.Line != nil {
			place = fmt.Sprintf("%s:%d", place, *finding.Line)
		}
		places = append(places, place)
	}
	slices.Sort(places)
	return places
}

// The Renames step names every line that still spells a moved folder, each its own finding on its line, and fails
// once naming them all. The log that names the folder is a dated record, and no finding.
func TestRenamesStepFindsEveryLineAndFailsOnce(test *testing.T) {
	test.Parallel()
	repository, base, candidate := movedChange(test)
	run := verifyStep(
		test,
		repository.directory,
		steward.Step{Name: renamesStep, Phase: report.PhasePreflight, Run: checkRenames},
		map[string]string{steward.VariableBaseCommit: base, steward.VariableChangeCommit: candidate},
	)
	if run.exitCode != 1 {
		test.Errorf("verify exited %d, want 1\n%s\n%s", run.exitCode, run.standardOutput, run.standardError)
	}
	if places, want := findingPlaces(run.findings), []string{"README.md:1", "guide/start.md:2"}; !slices.Equal(
		places,
		want,
	) {
		test.Errorf("the findings are at %v, want %v", places, want)
	}
	for _, finding := range run.findings {
		if finding.Rule != "RenamedFolder" || finding.Message != "names tools, which the change moved to scripts" {
			test.Errorf("a finding says %v", finding)
		}
	}
	if len(run.failures) != 1 {
		test.Fatalf("the report holds %d failures, want 1: %v", len(run.failures), run.failures)
	}
	if !strings.HasPrefix(run.failures[0].Message, "2 lines still name a path or package the change moved") {
		test.Errorf("the failure says %q", run.failures[0].Message)
	}
	if !strings.Contains(run.standardOutput, "1 of them in dated records") {
		test.Errorf("the step's output doesn't count the log's line as a record's\n%s", run.standardOutput)
	}
}

// A candidate whose every text spells the moved folder by its new name passes Renames.
func TestRenamesStepPassesWhenNothingNamesAMove(test *testing.T) {
	test.Parallel()
	repository, base, _ := movedChange(test)
	fixed := repository.commit(map[string]string{
		"README.md":      "Run scripts/run.sh first.\n",
		"guide/start.md": "Start here,\nthen run scripts/run.sh again.\n",
	})
	run := verifyStep(
		test,
		repository.directory,
		steward.Step{Name: renamesStep, Phase: report.PhasePreflight, Run: checkRenames},
		map[string]string{steward.VariableBaseCommit: base, steward.VariableChangeCommit: fixed},
	)
	if run.exitCode != 0 || len(run.findings) != 0 || len(run.failures) != 0 {
		test.Errorf("verify exited %d with findings %v and failures %v, want 0 and none\n%s\n%s",
			run.exitCode, run.findings, run.failures, run.standardOutput, run.standardError)
	}
}

// A line in a file the change's executors.txt keeps as history (`# renames-history: <glob>: <why>`) is counted and no
// finding, since it names the paths of its day on purpose; every other line still fails. The policy is the change's
// own, so a history line the candidate writes counts as one the base kept, and one the candidate takes away counts
// for nothing. Mutants: historyApart reads the base's policy, and the second run finds recordings/old.txt and the
// third doesn't; it keeps every hit, and recordings/old.txt is a finding in the first.
func TestRenamesStepCountsTheChangesHistoryAndFailsOnTheRest(test *testing.T) {
	test.Parallel()
	step := steward.Step{Name: renamesStep, Phase: report.PhasePreflight, Run: checkRenames}
	for _, example := range []struct {
		name        string
		baseHistory string
		history     string
		want        []string
	}{
		{
			name:        "the base keeps it and the change keeps it",
			baseHistory: "# renames-history: recordings/*: runs of their day\n",
			history:     "# renames-history: recordings/*: runs of their day\n",
			want:        []string{"README.md:1"},
		},
		{
			name:    "the candidate writes it",
			history: "# renames-history: recordings/*: runs of their day\n",
			want:    []string{"README.md:1"},
		},
		{
			name:        "the candidate takes it away",
			baseHistory: "# renames-history: recordings/*: runs of their day\n",
			want:        []string{"README.md:1", "recordings/old.txt:1"},
		},
	} {
		repository := newChangeRepository(test)
		base := repository.commit(map[string]string{
			"tools/run.sh":            "echo run\n",
			"README.md":               "Run tools/run.sh first.\n",
			"recordings/old.txt":      "ran tools/run.sh\n",
			reads_lines.ExecutorsPath: "inert *.md\n" + example.baseHistory,
		})
		candidate := repository.commit(map[string]string{
			"scripts/run.sh":          "echo run\n",
			reads_lines.ExecutorsPath: "inert *.md\n" + example.history,
		}, "tools/run.sh")
		run := verifyStep(test, repository.directory, step, map[string]string{
			steward.VariableBaseCommit:   base,
			steward.VariableChangeCommit: candidate,
		})
		if places := findingPlaces(run.findings); run.exitCode != 1 || !slices.Equal(places, example.want) {
			test.Errorf("%s: verify exited %d with findings at %v, want 1 and %v\n%s\n%s", example.name, run.exitCode,
				places, example.want, run.standardOutput, run.standardError)
		}
		counted := strings.Contains(run.standardOutput, "1 of them in files the change's")
		if counted != (example.history != "") {
			test.Errorf("%s: the step's output counts the history as %t\n%s", example.name, counted, run.standardOutput)
		}
	}
}

// The Records step names each file the push hook would refuse, each its own finding, and fails once naming them all
// with why. The log the base already tracks is left out, and so is the csv moved with bytes the base already holds.
func TestRecordsStepFailsNamingEachFileTheHookWouldRefuse(test *testing.T) {
	test.Parallel()
	repository, base, _ := movedChange(test)
	// The candidate is read from `HEAD`, the checkout's, when STEWARD_CHANGE_COMMIT is unset.
	run := verifyStep(
		test,
		repository.directory,
		steward.Step{Name: recordsStep, Phase: report.PhasePreflight, Run: checkRecords},
		map[string]string{steward.VariableBaseCommit: base},
	)
	if run.exitCode != 1 {
		test.Errorf("verify exited %d, want 1\n%s\n%s", run.exitCode, run.standardOutput, run.standardError)
	}
	want := []string{"data/fresh.json", "results/run.log"}
	if places := findingPlaces(run.findings); !slices.Equal(places, want) {
		test.Errorf("the findings name %v, want %v", places, want)
	}
	for _, finding := range run.findings {
		if !strings.HasPrefix(finding.Message, "ahra's push hook would refuse it") {
			test.Errorf("a finding says %v", finding)
		}
	}
	if len(run.failures) != 1 {
		test.Fatalf("the report holds %d failures, want 1: %v", len(run.failures), run.failures)
	}
	if !strings.HasPrefix(run.failures[0].Message, "2 files read as data to ahra's push hook") {
		test.Errorf("the failure says %q", run.failures[0].Message)
	}
	if !strings.Contains(run.standardOutput, "4 listed, 2 the push hook would refuse") {
		test.Errorf("the step's output doesn't count the listing\n%s", run.standardOutput)
	}
}

// A change whose listed files the hook would all pass, a log the base tracks and a csv moved with the base's bytes,
// passes Records. It is built on the base, since a file a change adds and removes again still travels.
func TestRecordsStepPassesWhenTheHookWouldRefuseNothing(test *testing.T) {
	test.Parallel()
	repository, base, _ := movedChange(test)
	repository.git("checkout", "--quiet", "--detach", base)
	cleared := repository.commit(map[string]string{"tables/new.csv": "a,b\n", "notes/old.log": "first\nsecond\n"},
		"tables/old.csv")
	run := verifyStep(
		test,
		repository.directory,
		steward.Step{Name: recordsStep, Phase: report.PhasePreflight, Run: checkRecords},
		map[string]string{steward.VariableBaseCommit: base, steward.VariableChangeCommit: cleared},
	)
	if run.exitCode != 0 || len(run.findings) != 0 || len(run.failures) != 0 {
		test.Errorf("verify exited %d with findings %v and failures %v, want 0 and none\n%s\n%s",
			run.exitCode, run.findings, run.failures, run.standardOutput, run.standardError)
	}
}

// With no STEWARD_BASE_COMMIT there is no change to read, and each step ends Skipped saying so, judging nothing, while
// the command goes on to a step that judges.
func TestPreflightStepsSkipWithoutABase(test *testing.T) {
	test.Parallel()
	repository, _, _ := movedChange(test)
	judges := steward.Step{Name: "Judges", Phase: report.PhaseCheck, Run: func(*steward.Context) error { return nil }}
	for _, step := range []steward.Step{
		{Name: planStep, Phase: report.PhasePreflight, Run: checkPlan},
		{Name: renamesStep, Phase: report.PhasePreflight, Run: checkRenames},
		{Name: recordsStep, Phase: report.PhasePreflight, Run: checkRecords},
	} {
		run := verifySteps(test, repository.directory, []steward.Step{step, judges}, map[string]string{})
		if run.exitCode != 0 || len(run.findings) != 0 || len(run.failures) != 0 {
			test.Errorf("%s: verify exited %d with findings %v and failures %v, want 0 and none\n%s",
				step.Name, run.exitCode, run.findings, run.failures, run.standardError)
		}
		var outcomes []string
		for _, ended := range run.stepsEnded {
			outcome := ended.Name + " " + ended.Outcome
			if ended.Reason != nil {
				outcome += " " + *ended.Reason
			}
			outcomes = append(outcomes, outcome)
		}
		want := []string{
			step.Name + " Skipped STEWARD_BASE_COMMIT is unset, so there is no change to read",
			"Judges Passed",
		}
		if !slices.Equal(outcomes, want) {
			test.Errorf("%s: the steps ended %q, want %q", step.Name, outcomes, want)
		}
	}
}

// A base the history doesn't hold is the runner's to fix, so the steps refuse, judging nothing, and never fail the
// change.
func TestPreflightStepsRefuseABaseTheHistoryLacks(test *testing.T) {
	test.Parallel()
	repository, _, candidate := movedChange(test)
	missing := strings.Repeat("0", 40)
	for _, step := range []steward.Step{
		{Name: planStep, Phase: report.PhasePreflight, Run: checkPlan},
		{Name: renamesStep, Phase: report.PhasePreflight, Run: checkRenames},
		{Name: recordsStep, Phase: report.PhasePreflight, Run: checkRecords},
	} {
		run := verifyStep(
			test,
			repository.directory,
			step,
			map[string]string{steward.VariableBaseCommit: missing, steward.VariableChangeCommit: candidate},
		)
		if run.exitCode != 2 {
			test.Errorf(
				"%s: verify exited %d, want 2\n%s\n%s",
				step.Name,
				run.exitCode,
				run.standardOutput,
				run.standardError,
			)
		}
	}
}

// Verify holds Box, Plan, Renames and Records in its Preflight phase, Box first, so the box is read before anything
// builds, and all four run, side by side, before anything builds.
func TestVerifyHoldsBoxPlanRenamesAndRecordsInPreflight(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	writeTree(test, root, map[string]string{"go.mod": "module example.com/project\n\ngo 1.27\n"})
	project, projectError := projectAt(root, whole_suite.NewSuite(whole_suite.Block))
	if projectError != nil {
		test.Fatal(projectError)
	}
	var preflight []string
	for _, step := range project.Verify.Steps {
		if step.Phase == report.PhasePreflight {
			preflight = append(preflight, step.Name)
		}
	}
	if want := []string{whole_suite.BoxName, planStep, renamesStep, recordsStep}; !slices.Equal(preflight, want) {
		test.Errorf("verify's Preflight steps are %v, want %v", preflight, want)
	}
}
