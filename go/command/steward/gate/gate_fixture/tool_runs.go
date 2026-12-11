package gate_fixture

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/steward-go/source/steward"
)

// RealToolsVariable opts a test into running the machine's real tools beside the recorded ones:
// `ADAMIC_STEWARD_REAL_TOOLS=1 go test ./go/command/steward/...`. Unset, a test replays what the real tools once said
// (EachRunner), so no test the line runs ever starts go, as the house's rule for a check that needs the outside world
// asks: an integration test is opt-in.
const RealToolsVariable = "ADAMIC_STEWARD_REAL_TOOLS"

// RecordVariable, set to 1 beside RealToolsVariable, has each real run write what its tools said into its package's
// testdata/tool_runs, for the recorded runs to replay.
const RecordVariable = "ADAMIC_STEWARD_RECORD"

// testToken stands for the test's temporary directory in a recorded run, and temporaryToken for a scratch directory a
// step made beside it, named with its random digits.
const (
	testToken      = "{{test}}"
	temporaryToken = "{{temporary}}"
)

// runScratch is the scratch a run built from the base makes for its copied trees under its temporary directory, its
// name ending in the random digits os.MkdirTemp gives it, and runToken stands for it in a recorded run, so a run of
// the candidate's work tree replays whatever digits the replay's run drew.
var runScratch = regexp.MustCompile(`steward-run-[0-9]+`)

// runToken is a run's scratch as a recorded run writes it.
const runToken = "steward-run-{{run}}"

// decidingVariables are the variables a recorded run keeps and a replayed one must match: those that decide what go
// builds and how, and so what it says.
var decidingVariables = []string{"GOOS", "GOARCH", "CGO_ENABLED", "GOPROXY", "GOFLAGS", "GOWORK", "GOTOOLCHAIN"}

// EachRunner runs check twice, each a subtest handed the runner its steps' tools run through: RecordedTools replays
// what the real tools said when this test was recorded (testdata/tool_runs/<test>.txt), so it never starts a program;
// RealTools runs the machine's own, skipped unless RealToolsVariable is 1, and with RecordVariable 1 writes the
// recording. A replay is strict: each run the step asks for must be the recorded one, in order, with the same program,
// arguments, directory and deciding variables, or the test fails naming the difference, so a step that asks go
// something else is caught as surely as one that reads go's answer wrong.
func EachRunner(test *testing.T, check func(test *testing.T, tools *steward.ToolRunner)) {
	test.Helper()
	runsPath := filepath.Join("testdata", "tool_runs", test.Name()+".txt")
	test.Run("RecordedTools", func(test *testing.T) {
		tools := replay(test, runsPath)
		check(test, &tools)
	})
	test.Run("RealTools", func(test *testing.T) {
		if os.Getenv(RealToolsVariable) != "1" {
			test.Skipf("runs the machine's real tools: run it with %s=1 go test ./go/command/steward/...",
				RealToolsVariable)
		}
		tools := steward.FromProcess().Tools
		if os.Getenv(RecordVariable) == "1" {
			tools = record(test, runsPath, tools)
		}
		check(test, &tools)
	})
}

// testBase is the directory every test.TempDir of test sits in, which a recorded run writes as testToken. Asking
// for it makes one temporary directory, so a recording and its replay each ask first.
func testBase(test *testing.T) string {
	test.Helper()
	return filepath.Dir(test.TempDir())
}

// replay is a runner answering each run from the recording at runsPath, in order, with base standing for testToken.
func replay(test *testing.T, runsPath string) steward.ToolRunner {
	test.Helper()
	base := testBase(test)
	runs := readToolRuns(test, runsPath)
	var mutex sync.Mutex
	next := 0
	test.Cleanup(func() {
		if next < len(runs) && !test.Failed() {
			test.Errorf("the step asked for %d of the %d tool runs %s recorded", next, len(runs), runsPath)
		}
	})
	return steward.ToolRunner{
		Find: func(name string) (string, error) {
			return filepath.Join(base, "replayed", filepath.Base(name)), nil
		},
		Run: func(_ context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			mutex.Lock()
			defer mutex.Unlock()
			asked := askedOf(command, base)
			if next >= len(runs) {
				test.Errorf("the step asked for a tool run %s didn't record: %s", runsPath, asked.said())
				return steward.ToolExit{Code: -1}, errors.New("no recorded run is left to replay")
			}
			want := runs[next]
			next++
			if asked.said() != want.said() {
				test.Errorf("tool run %d asked for\n  %s\nwhere %s recorded\n  %s", next, asked.said(), runsPath,
					want.said())
				return steward.ToolExit{Code: -1}, errors.New("the step asked for another run than the recorded one")
			}
			// Ignored: the replayed words reach RunTool's own writers, which don't fail a write.
			_, _ = io.WriteString(command.StandardOutput, untokened(want.StandardOutput, base, command))
			// Ignored: as above.
			_, _ = io.WriteString(command.StandardError, untokened(want.StandardError, base, command))
			return steward.ToolExit{Code: want.ExitCode}, nil
		},
	}
}

// record is real with each run it answers kept, written to runsPath when the test passes.
func record(test *testing.T, runsPath string, real steward.ToolRunner) steward.ToolRunner {
	test.Helper()
	base := testBase(test)
	var mutex sync.Mutex
	runs := []ToolRun{}
	test.Cleanup(func() {
		if !test.Failed() {
			writeToolRuns(test, runsPath, runs)
		}
	})
	return steward.ToolRunner{
		Find: real.Find,
		Run: func(cancel context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
			var standardOutput bytes.Buffer
			var standardError bytes.Buffer
			teed := command
			teed.StandardOutput = io.MultiWriter(command.StandardOutput, &standardOutput)
			teed.StandardError = io.MultiWriter(command.StandardError, &standardError)
			exit, runError := real.Run(cancel, teed)
			if runError != nil {
				return exit, runError
			}
			// The run is kept once its output has ended, so what it said is whole.
			if exit.OutputEnded != nil {
				<-exit.OutputEnded
			}
			run := askedOf(command, base)
			run.ExitCode = exit.Code
			run.StandardOutput = runScratch.ReplaceAllString(strings.ReplaceAll(standardOutput.String(), base,
				testToken), runToken)
			run.StandardError = runScratch.ReplaceAllString(strings.ReplaceAll(standardError.String(), base,
				testToken), runToken)
			mutex.Lock()
			runs = append(runs, run)
			mutex.Unlock()
			return steward.ToolExit{Code: exit.Code}, nil
		},
	}
}

// askedOf is what command asks, as a recording keeps it: the program's name, and its arguments, directory and
// deciding variables with base written as testToken and each scratch directory as temporaryToken.
func askedOf(command steward.ToolCommand, base string) ToolRun {
	asked := ToolRun{Program: filepath.Base(command.Path), Directory: tokened(command.Directory, base)}
	for _, argument := range command.Arguments {
		asked.Arguments = append(asked.Arguments, tokened(argument, base))
	}
	for _, entry := range command.Variables {
		name, value, _ := strings.Cut(entry, "=")
		if slices.Contains(decidingVariables, name) {
			asked.Variables = append(asked.Variables, name+"="+tokened(value, base))
		}
	}
	return asked
}

// scratchDirectory is a directory a step made under the machine's temporary directory, its name ending in the random
// digits os.MkdirTemp gives it.
var scratchDirectory = regexp.MustCompile(regexp.QuoteMeta(filepath.Clean(os.TempDir())) + `/[A-Za-z_-]*[0-9]+`)

// tokened is text with base written as testToken, each scratch directory as temporaryToken and a run's scratch as
// runToken.
func tokened(text string, base string) string {
	tokenedText := scratchDirectory.ReplaceAllString(strings.ReplaceAll(text, base, testToken), temporaryToken)
	return runScratch.ReplaceAllString(tokenedText, runToken)
}

// untokened is what a recorded run said, with testToken written as base and runToken as the run's scratch the
// replayed command names in its directory, where it names one.
func untokened(said string, base string, command steward.ToolCommand) string {
	untokenedSaid := strings.ReplaceAll(said, testToken, base)
	if scratch := runScratch.FindString(command.Directory); scratch != "" {
		return strings.ReplaceAll(untokenedSaid, runToken, scratch)
	}
	return untokenedSaid
}

// toolRunsHeader is the first line of a recording, saying what it is.
const toolRunsHeader = "# What the real tools said in one test's runs, recorded by gate_fixture.EachRunner with " +
	RealToolsVariable + "=1 and " + RecordVariable + "=1, and replayed by its RecordedTools subtest: each run a " +
	"line of JSON, then its standard output and standard error, each as many bytes as the line says, then a newline.\n"

// writeToolRuns writes runs to runsPath as toolRunsHeader says.
func writeToolRuns(test *testing.T, runsPath string, runs []ToolRun) {
	test.Helper()
	var written bytes.Buffer
	written.WriteString(toolRunsHeader)
	for _, run := range runs {
		run.StandardOutputBytes = len(run.StandardOutput)
		run.StandardErrorBytes = len(run.StandardError)
		line, encodeError := json.Marshal(run)
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		written.Write(line)
		written.WriteString("\n" + run.StandardOutput + run.StandardError + "\n")
	}
	if makeError := os.MkdirAll(filepath.Dir(runsPath), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(runsPath, written.Bytes(), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

// readToolRuns reads the recording at runsPath, failing the test when it can't be read, since a replay with nothing
// to replay judges nothing.
func readToolRuns(test *testing.T, runsPath string) []ToolRun {
	test.Helper()
	content, readError := os.ReadFile(runsPath)
	if readError != nil {
		test.Fatalf("%v: record it with %s=1 %s=1 go test -run '^%s$'", readError, RealToolsVariable,
			RecordVariable, strings.Split(test.Name(), "/")[0])
	}
	reader := bufio.NewReader(bytes.NewReader(content))
	runs := []ToolRun{}
	for {
		line, lineError := reader.ReadBytes('\n')
		if errors.Is(lineError, io.EOF) && len(line) == 0 {
			return runs
		}
		if lineError != nil {
			test.Fatalf("%s ends inside a line: %v", runsPath, lineError)
		}
		if bytes.HasPrefix(line, []byte("#")) {
			continue
		}
		var run ToolRun
		if decodeError := json.Unmarshal(line, &run); decodeError != nil {
			test.Fatalf("%s holds a line that isn't a run: %v", runsPath, decodeError)
		}
		said := make([]byte, run.StandardOutputBytes+run.StandardErrorBytes+1)
		if _, fullError := io.ReadFull(reader, said); fullError != nil || said[len(said)-1] != '\n' {
			test.Fatalf("%s's run %q doesn't hold the bytes its line counts", runsPath, run.said())
		}
		run.StandardOutput = string(said[:run.StandardOutputBytes])
		run.StandardError = string(said[run.StandardOutputBytes : len(said)-1])
		runs = append(runs, run)
	}
}
