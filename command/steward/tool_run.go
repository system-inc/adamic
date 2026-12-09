package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/system-inc/steward-go/source/steward"
)

// programOutputBound is how long steward waits, once a program it ran has exited, for its output to end, as the
// library's own session waits (steward.DefaultHeldOutputBound).
const programOutputBound = steward.DefaultHeldOutputBound

// runProgram runs program through tools in directory with variables less Loom's (withoutLoomVariables), input on its
// standard input, and answers what it printed, what it said on standard error and the code it exited with. It answers
// an error only when the program couldn't be found or run; an exit other than 0 is the caller's to judge.
func runProgram(
	cancel context.Context,
	tools steward.ToolRunner,
	program string,
	directory string,
	variables []string,
	input string,
	arguments ...string,
) (string, string, int, error) {
	if tools.Find == nil || tools.Run == nil {
		return "", "", 0, fmt.Errorf("steward was handed no way to run %s", program)
	}
	found, findError := tools.Find(program)
	if findError != nil {
		return "", "", 0, fmt.Errorf("%s isn't on the path: %w", program, findError)
	}
	var output bytes.Buffer
	var said bytes.Buffer
	exit, runError := tools.Run(cancel, steward.ToolCommand{
		Path:           found,
		Arguments:      arguments,
		Directory:      directory,
		Variables:      withoutLoomVariables(variables),
		StandardInput:  strings.NewReader(input),
		StandardOutput: &output,
		StandardError:  &said,
	})
	awaitProgramOutput(exit)
	if runError != nil {
		return "", "", 0, fmt.Errorf("%s couldn't be run: %w", program, runError)
	}
	return output.String(), said.String(), exit.Code, nil
}

// runGit is runProgram of git, answering what git printed, as it printed it, or an error in git's words when it
// exited with another code than 0.
func runGit(
	cancel context.Context,
	tools steward.ToolRunner,
	directory string,
	variables []string,
	input string,
	arguments ...string,
) (string, error) {
	output, said, code, runError := runProgram(cancel, tools, "git", directory, variables, input, arguments...)
	if runError != nil {
		return "", runError
	}
	if code != 0 {
		return "", fmt.Errorf("git %s exited %d: %s", strings.Join(arguments, " "), code, strings.TrimSpace(said))
	}
	return output, nil
}

// awaitProgramOutput waits for a program's output to end once it has exited, for at most programOutputBound, since
// something it started may hold its output open; past the bound the reading stops, and the wait is only for the
// readers to return.
func awaitProgramOutput(exit steward.ToolExit) {
	if exit.OutputEnded == nil {
		return
	}
	timer := time.NewTimer(programOutputBound)
	defer timer.Stop()
	select {
	case <-exit.OutputEnded:
		return
	case <-timer.C:
	}
	if exit.StopReading != nil {
		exit.StopReading()
	}
	<-exit.OutputEnded
}
