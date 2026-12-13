package renames

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/safe_directory"
)

// Git runs git with arguments in one repository, with input on its standard input, and answers its standard output.
// It fails with a GitError when git exits other than 0, so a caller that reads an exit of 1 as an answer (git grep's
// "nothing matched") can tell it from a failure.
type Git func(input []byte, arguments ...string) ([]byte, error)

// GitError is a git run that exited other than 0 or never ran: its arguments, its exit code (-1 when it never ran)
// and what it said on standard error.
type GitError struct {
	Arguments     []string
	ExitCode      int
	StandardError string
	Cause         error
}

func (gitError *GitError) Error() string {
	return fmt.Sprintf("git %s: %v: %s", strings.Join(gitError.Arguments, " "), gitError.Cause, gitError.StandardError)
}

func (gitError *GitError) Unwrap() error {
	return gitError.Cause
}

// CommandGit answers a Git that runs the git on `PATH` in directory. A nil environment is the process's own; a test
// hands one of its own, so the machine's git configuration never reaches the repository it builds. Every run names
// directory a safe one (safe_directory.Arguments), since the repository may be another account's, as Loom's history
// for an integrate job is.
func CommandGit(directory string, environment []string) Git {
	return func(input []byte, arguments ...string) ([]byte, error) {
		command := exec.Command("git", slices.Concat(safe_directory.Arguments(directory),
			[]string{"-C", directory}, arguments)...)
		command.Env = environment
		if input != nil {
			command.Stdin = bytes.NewReader(input)
		}
		var standardOutput bytes.Buffer
		var standardError bytes.Buffer
		command.Stdout = &standardOutput
		command.Stderr = &standardError
		if runError := command.Run(); runError != nil {
			exitCode := -1
			var exitError *exec.ExitError
			if errors.As(runError, &exitError) {
				exitCode = exitError.ExitCode()
			}
			return standardOutput.Bytes(), &GitError{
				Arguments:     arguments,
				ExitCode:      exitCode,
				StandardError: strings.TrimSpace(standardError.String()),
				Cause:         runError,
			}
		}
		return standardOutput.Bytes(), nil
	}
}
