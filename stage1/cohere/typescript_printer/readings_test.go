package typescript_printer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/stage1/cohere/typescript_printer/oracles"
)

// readingCase is a statements file and what the port must answer for it beside Go: "Go", Go's own text;
// "NotYet <reason>", a statement the port doesn't print yet, though Go reads the file; or "Refused", Go's refusal,
// word for word.
type readingCase struct{ source, port string }

// readingCases are the inputs on both sides of Go's module-first reading (cohere 576cea7d54b, #0yhe787), with
// cohere's TestUpdateTargetsAndTopLevelAwaitMatchTheFork's await neighbours among them.
var readingCases = []readingCase{
	// A file with no import or export reads as a module, so `await (x)` is an await of x.
	{"!!await (((((((p)))))));", "Go"},
	{"await(Promise.resolve(1));", "Go"},
	{"await(x);", "Go"},
	// The module reading fails on each, the file is a module only because it was read as one, and it names await, so
	// it reads as a script, as Go reads it.
	{"await;", "Go"},
	{"{await;}", "Go"},
	{"await\nin\nx;", "Go"},
	{"await: x;", "NotYet LabeledStatement"},
	// A binding named await is the binder's to refuse, so the module reading holds.
	{"var await = 1;", "Go"},
	// A module by its own export reads as a script the same way, so both readings fail, and the refusal is the module
	// reading's.
	{"export {};\nawait;", "Refused"},
}

// readingDeadline bounds each port run: a reading that never ends is a red named here, never a hung test.
const readingDeadline = 2 * time.Minute

// Not parallel: a small pin of the port's reading against Go's, beside the corpus gates.
func TestModuleFirstReadings(test *testing.T) {
	root, absolutePathError := filepath.Abs(oracles.Repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	directory := test.TempDir()
	sources := make([]string, len(readingCases))
	for index, item := range readingCases {
		sources[index] = item.source
	}
	encoded, encodeError := json.Marshal(sources)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	sourcesPath := filepath.Join(directory, "sources.json")
	if writeError := os.WriteFile(sourcesPath, encoded, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	answersPath := filepath.Join(directory, "answers.json")
	command := bounded(
		test,
		oracles.PrinterGateGoOracle(test)+"/oracle",
		"-test.v",
		"-test.run=^TestAdamicStatementReadings$",
	)
	command.Dir = root + "/cohere/internal/format/javascript"
	command.Env = append(
		os.Environ(),
		"ADAMIC_TS_STATEMENT_READINGS="+sourcesPath,
		"ADAMIC_TS_STATEMENT_READINGS_OUTPUT="+answersPath,
	)
	if output, combinedOutputError := combinedOutput(command); combinedOutputError != nil {
		test.Fatalf("Go: %v %s", combinedOutputError, output)
	}
	data, readError := os.ReadFile(answersPath)
	if readError != nil {
		test.Fatal(readError)
	}
	var answers []struct{ Source, Go, Error string }
	if decodeError := json.Unmarshal(data, &answers); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(answers) != len(readingCases) {
		test.Fatalf("Go answered %d sources of %d", len(answers), len(readingCases))
	}
	port, absolutePathError := filepath.Abs("statementsMain.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	runner, absolutePathError := filepath.Abs(filepath.Join(oracles.Repository, "oracle", "node.mjs"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	escape := strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\r", "\\r", "\t", "\\t")
	for index, item := range readingCases {
		answer := answers[index]
		if answer.Source != item.source {
			test.Fatalf("Go answered %q for %q", answer.Source, item.source)
		}
		path := filepath.Join(directory, "reading.txt")
		if writeError := os.WriteFile(path, []byte(">"+escape.Replace(item.source)+"\n"), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		if item.port == "Refused" {
			if answer.Error == "" {
				test.Errorf("%q: Go printed %q, and the case says Go refuses it", item.source, answer.Go)
				continue
			}
			at := strings.Index(answer.Error, "parse error at")
			if at < 0 {
				test.Errorf("%q: Go refused it with %q, which isn't a parse error", item.source, answer.Error)
				continue
			}
			refusal := answer.Error[at:]
			file := filepath.Join(directory, "reading.ts")
			if writeError := os.WriteFile(file, []byte(item.source), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			result := runReading(test, runner, port, file)
			if result.ExitCode == 0 || !strings.Contains(string(result.Stderr), refusal) {
				test.Errorf(
					"%q: Go refuses it with %q, and the port answered exit %d, %q, stderr %q",
					item.source,
					refusal,
					result.ExitCode,
					result.Stdout,
					result.Stderr,
				)
			}
			continue
		}
		if answer.Error != "" {
			test.Errorf("%q: Go refused it with %q, and the case says Go reads it", item.source, answer.Error)
			continue
		}
		want := "ok\t" + escape.Replace(answer.Go) + "\n"
		if strings.HasPrefix(item.port, "NotYet ") {
			want = "notyet\t" + strings.TrimPrefix(item.port, "NotYet ") + "\n"
		}
		result := runReading(test, runner, port, "--cases", path, "80")
		if result.ExitCode != 0 || len(result.Stderr) != 0 || string(result.Stdout) != want {
			test.Errorf(
				"%q: Go printed %q, the port must answer %q, and it answered exit %d, %q, stderr %q",
				item.source,
				answer.Go,
				want,
				result.ExitCode,
				result.Stdout,
				result.Stderr,
			)
		}
	}
	test.Logf("%d sources read as Go reads them", len(readingCases))
}

// runReading runs the port on Node under readingDeadline, killing it there, so a reading that never ends fails the
// test by name and leaves nothing running.
func runReading(test *testing.T, runner string, arguments ...string) oracles.Run {
	test.Helper()
	deadline, cancel := context.WithTimeout(context.Background(), readingDeadline)
	defer cancel()
	command := exec.CommandContext(
		deadline,
		"node",
		append([]string{"--disable-warning=ExperimentalWarning", runner}, arguments...)...,
	)
	command.WaitDelay = 5 * time.Second
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	runError := command.Run()
	if errors.Is(deadline.Err(), context.DeadlineExceeded) {
		test.Fatalf(
			"the port ran past its %s deadline on %v and was killed: a reading that never ends",
			readingDeadline,
			arguments,
		)
	}
	var exitError *exec.ExitError
	if runError != nil && !errors.As(runError, &exitError) {
		test.Fatalf("running the port: %v", runError)
	}
	return oracles.Run{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: command.ProcessState.ExitCode()}
}
