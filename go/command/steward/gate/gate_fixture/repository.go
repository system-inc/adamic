// Package gate_fixture is what a test of a step built on gate builds its change with: a repository of its own under
// the test's temporary directory, committed into with an identity and clock of the test's and git's environment from
// toolchain, which reads no configuration but the repository's own, so nothing of the machine's git reaches it; and
// one verify run of the steps under test, read back from its report.
package gate_fixture

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Repository is a repository a test writes commits into, its checkout at Root.
type Repository struct {
	test *testing.T
	Root string
}

// NewRepository makes an empty repository under the test's temporary directory.
func NewRepository(test *testing.T) Repository {
	test.Helper()
	made := Repository{test: test, Root: test.TempDir()}
	made.Git("init", "--quiet")
	return made
}

// RepositoryAt is the repository a test's own fixture already made at root, for a verify run through VerifyGiven.
func RepositoryAt(test *testing.T, root string) Repository {
	return Repository{test: test, Root: root}
}

// Git runs git in the repository, failing the test when it fails, and is its standard output, trimmed.
func (made Repository) Git(arguments ...string) string {
	made.test.Helper()
	command := toolchain.GitCommandIn(made.Root, arguments...)
	command.Env = append(command.Env, "TZ=UTC", "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid",
		"GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z")
	output, runError := command.CombinedOutput()
	if runError != nil {
		made.test.Fatalf("git %s: %v\n%s", strings.Join(arguments, " "), runError, output)
	}
	return strings.TrimSpace(string(output))
}

// Commit writes files, each path slash-separated from the root, removes removed, commits every change, and is the
// commit's full name.
func (made Repository) Commit(files map[string]string, removed ...string) string {
	made.test.Helper()
	for name, content := range files {
		full := filepath.Join(made.Root, filepath.FromSlash(name))
		if makeError := os.MkdirAll(filepath.Dir(full), 0o755); makeError != nil {
			made.test.Fatal(makeError)
		}
		if writeError := os.WriteFile(full, []byte(content), 0o644); writeError != nil {
			made.test.Fatal(writeError)
		}
	}
	for _, name := range removed {
		if removeError := os.Remove(filepath.Join(made.Root, filepath.FromSlash(name))); removeError != nil {
			made.test.Fatal(removeError)
		}
	}
	made.Git("add", "--all")
	made.Git("commit", "--quiet", "--allow-empty", "--message", "change")
	return made.Git("rev-parse", "HEAD")
}

// Verify runs verify with steps in the repository's checkout, with the runner's variables given, and reads back what
// its report holds. A step's tools are the real programs it names (VerifyGiven).
func (made Repository) Verify(steps []steward.Step, variables map[string]string) Verified {
	made.test.Helper()
	return made.VerifyGiven(steps, variables, Given{})
}

// VerifyGiven is Verify handed what given holds beside its steps and variables: verify's own flags and the arguments
// that give them, and the runner a step's tools run through.
func (made Repository) VerifyGiven(steps []steward.Step, variables map[string]string, given Given) Verified {
	made.test.Helper()
	// The project's name is a stand-in, since a package that spells Adamic's own name reads to the compiler census as
	// one that runs the compiler, and its tests would rerun on every compiler change.
	project := steward.Project{
		Name:       "standin",
		Verify:     &steward.Command{Steps: steps, Flags: given.Flags},
		Events:     given.Events,
		Generators: given.Generators,
	}
	// The report goes to a file of its own, since on a log it is framed and can't be read as it is.
	reportPath := filepath.Join(made.test.TempDir(), "report.jsonl")
	// The process's own tool runner unless given hands one, so a step that runs a tool through RunTool runs the real
	// one. A tool runs with the test's variables alone, never the machine's, and only a program the test's step names.
	tools := steward.FromProcess().Tools
	if given.Tools != nil {
		tools = *given.Tools
	}
	var standardOutput bytes.Buffer
	var standardError bytes.Buffer
	arguments := append([]string{"verify", "--report", reportPath}, given.Arguments...)
	exitCode := steward.Run(project, arguments, steward.Environment{
		StandardOutput:   &standardOutput,
		StandardError:    &standardError,
		Variables:        variables,
		WorkingDirectory: made.Root,
		Now:              time.Now,
		Tools:            tools,
		// The run's scratch is the test's own, so nothing a step lays outlives the test.
		TemporaryDirectory: made.test.TempDir(),
	})
	reported, readError := os.ReadFile(reportPath)
	if readError != nil {
		made.test.Fatalf("%v\n%s", readError, standardError.String())
	}
	run := Verified{
		ExitCode:       exitCode,
		StandardOutput: standardOutput.String(),
		StandardError:  standardError.String(),
		Report:         reported,
	}
	lines := bufio.NewScanner(bytes.NewReader(reported))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		// The report's last line is its end line, which isn't an object.
		if !bytes.HasPrefix(lines.Bytes(), []byte("{")) {
			continue
		}
		var object Reported
		if decodeError := json.Unmarshal(lines.Bytes(), &object); decodeError != nil {
			made.test.Fatalf("the report holds a line that isn't JSON: %v\n%s", decodeError, lines.Bytes())
		}
		switch object.Type {
		case string(report.TypeFinding):
			run.Findings = append(run.Findings, object)
		case string(report.TypeFailure):
			run.Failures = append(run.Failures, object)
		case string(report.TypeStepEnded):
			run.StepsEnded = append(run.StepsEnded, object)
		case string(report.TypeEvent):
			run.Events = append(run.Events, object)
		}
	}
	if scanError := lines.Err(); scanError != nil {
		made.test.Fatal(scanError)
	}
	return run
}
