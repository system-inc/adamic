package typescript_printer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
	"github.com/system-inc/adamic/stage1/cohere/typescript_printer/oracles"
)

// statementUpstreamForkAnswers holds what cohere's Prettier fork answered for each record's source, recorded from
// cohere 5360753e's bundles, since cohere no longer holds the fork. With ADAMIC_RECORD_FORK set to a directory, the
// test asks the fork in ADAMIC_FORK_BUNDLES instead and records its answers into statement-upstream-differences there,
// to be committed here.
const statementUpstreamForkAnswers = "testdata/forkanswers/statement-upstream-differences"

// statementUpstreamForkGroup is the recording's one group: every record is a control-flow statement in a function.
const statementUpstreamForkGroup = "control_flow"

// embeddedForkOptions is what embedded.mjs gives the fork at its default width, as JSON in the order it spells them:
// the options part of every recorded answer's key, so an answer is read only under the options it was recorded with.
const embeddedForkOptions = `{"parser":"typescript","printWidth":80,"tabWidth":4,"singleQuote":true,"semi":true}`

// statementUpstreamRecord is one pinned difference: the source, Go cohere's printing of it, and npm Prettier's.
type statementUpstreamRecord struct{ Source, Go, Prettier string }

// statementUpstreamForkQuestion is what the fork is asked for a record: its source with the semicolon embedded.mjs
// ends it with, under embedded.mjs's options.
func statementUpstreamForkQuestion(record statementUpstreamRecord) fork_answers.Question {
	return fork_answers.Question{Options: embeddedForkOptions, Input: record.Source + ";"}
}

// embeddedRowUnescaper reads a text written as one line of embedded.mjs's output, as its escape wrote it.
var embeddedRowUnescaper = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\r`, "\r", `\t`, "\t")

// embeddedAnswer is a line embedded.mjs printed, as an answer.
func embeddedAnswer(row string) (fork_answers.Answer, error) {
	kind, text, found := strings.Cut(row, "\t")
	switch {
	case found && kind == "ok":
		return fork_answers.Printed(embeddedRowUnescaper.Replace(text)), nil
	case found && kind == "error":
		return fork_answers.Refusal(embeddedRowUnescaper.Replace(text)), nil
	}
	return fork_answers.Answer{}, fmt.Errorf("embedded.mjs printed %q, which is neither an output nor an error", row)
}

// statementUpstreamForkAnswersFor is the fork's answer for every record, each recorded under the record's source as its
// case: read from the recording, held whole to the records, or, with ADAMIC_RECORD_FORK set, asked of the fork's
// bundles in ADAMIC_FORK_BUNDLES and recorded.
func statementUpstreamForkAnswersFor(test *testing.T, records []statementUpstreamRecord) []fork_answers.Answer {
	test.Helper()
	asked := map[string]fork_answers.Question{}
	for _, record := range records {
		if _, repeated := asked[record.Source]; repeated {
			test.Fatalf("two records hold the source %q, and a source names its record's case", record.Source)
		}
		asked[record.Source] = statementUpstreamForkQuestion(record)
	}
	if directory := os.Getenv("ADAMIC_RECORD_FORK"); directory != "" {
		return statementUpstreamRecordFork(test, records, filepath.Join(directory, "statement-upstream-differences"))
	}
	recording := fork_answers.Open(test, statementUpstreamForkAnswers)
	// Every record has its answer and every answer its record, so a record dropped or changed leaves no answer behind.
	recording.RequireExactly(asked)
	if test.Failed() {
		test.FailNow()
	}
	answers := make([]fork_answers.Answer, len(records))
	for index, record := range records {
		answer, recorded := recording.Answer(record.Source, asked[record.Source])
		if !recorded {
			// Answer has failed the test already, naming the record's source.
			test.FailNow()
		}
		answers[index] = answer
	}
	return answers
}

// statementUpstreamRecordFork asks the fork's bundles in ADAMIC_FORK_BUNDLES for every record through embedded.mjs and
// records each answer into directory, which must be new.
func statementUpstreamRecordFork(
	test *testing.T,
	records []statementUpstreamRecord,
	directory string,
) []fork_answers.Answer {
	test.Helper()
	bundles := os.Getenv("ADAMIC_FORK_BUNDLES")
	if bundles == "" {
		test.Fatal("ADAMIC_RECORD_FORK records the fork's answers, and ADAMIC_FORK_BUNDLES names no bundles to ask")
	}
	recorder, recorderError := fork_answers.NewRecorder(directory, bundles)
	if recorderError != nil {
		test.Fatal(recorderError)
	}
	// embedded.mjs reads each case's Source and prints the fork's answer, which the test then holds to Go.
	cases := []map[string]string{}
	for _, record := range records {
		cases = append(cases, map[string]string{"Source": record.Source})
	}
	specs, encodeError := json.Marshal(cases)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	specsPath := filepath.Join(test.TempDir(), "cases.json")
	if writeError := os.WriteFile(specsPath, specs, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	script, absolutePathError := filepath.Abs("testdata/embedded.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	result := execute(test, nil, "node", script, bundles, specsPath)
	if result.ExitCode != 0 || len(result.Stderr) != 0 {
		test.Fatalf("embedded.mjs: exit %d stderr %s", result.ExitCode, result.Stderr)
	}
	rows := strings.Split(string(result.Stdout), "\n")
	if len(rows) != len(records)+1 || rows[len(rows)-1] != "" {
		test.Fatalf("embedded.mjs answered %d records of %d", len(rows)-1, len(records))
	}
	answers := make([]fork_answers.Answer, len(records))
	for index, record := range records {
		answer, answerError := embeddedAnswer(rows[index])
		if answerError != nil {
			test.Fatalf("%q: %v", record.Source, answerError)
		}
		if recordError := recorder.Record(
			statementUpstreamForkGroup,
			record.Source,
			statementUpstreamForkQuestion(record),
			answer,
		); recordError != nil {
			test.Fatal(recordError)
		}
		answers[index] = answer
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	test.Logf("recorded the fork's %d answers into %s", len(records), directory)
	return answers
}

// Not parallel: this is a small pin check on the external formatters, not a port benchmark.
func TestStatementUpstreamDifferences(test *testing.T) {
	root, absolutePathError := filepath.Abs(oracles.Repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	recordsPath, absolutePathError := filepath.Abs("testdata/statement-upstream-differences.json")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	// The same two harnesses over cohere's javascript package are tsprinter-go-oracle-v2, built ahead; the unit only
	// runs it, in the package's directory (#5qykzj5).
	command := bounded(
		test,
		oracles.PrinterGateGoOracle(test)+"/oracle",
		"-test.v",
		"-test.run=^TestAdamicStatementUpstreamDifferences$",
	)
	command.Dir = root + "/cohere/internal/format/javascript"
	command.Env = append(os.Environ(), "ADAMIC_TS_STATEMENT_UPSTREAM="+recordsPath)
	if output, combinedOutputError := combinedOutput(command); combinedOutputError != nil {
		test.Fatalf("Go: %v %s", combinedOutputError, output)
	} else {
		test.Log(string(output))
	}
	data, readError := os.ReadFile(recordsPath)
	if readError != nil {
		test.Fatal(readError)
	}
	var records []statementUpstreamRecord
	if decodeError := json.Unmarshal(data, &records); decodeError != nil {
		test.Fatal(decodeError)
	}
	// cohere's fork printed each source as Go cohere does: the differences are npm Prettier's alone.
	for index, answer := range statementUpstreamForkAnswersFor(test, records) {
		if !answer.Matches(records[index].Go) {
			test.Errorf(
				"%q: the record's Go field is what Go cohere printed, and %s",
				records[index].Source,
				answer.Against(records[index].Go),
			)
		}
	}
	// A subtest, so the npm oracle skips on its own and the fork's answers are still held to every record.
	test.Run("npm Prettier", func(test *testing.T) {
		test.Parallel()
		library := os.Getenv("ADAMIC_TS_PRETTIER")
		if library == "" {
			test.Skip(
				"set ADAMIC_TS_PRETTIER to an npm install of prettier@3.9.6; the gate skips this oracle until #xq2ecw6 (setup --gate-inputs) installs it",
			)
		}
		script, absolutePathError := filepath.Abs("testdata/statementDifferences.mjs")
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		result := execute(test, nil, "node", script, library, recordsPath)
		if result.ExitCode != 0 || len(result.Stderr) != 0 {
			test.Fatalf("npm: exit %d stderr %s", result.ExitCode, result.Stderr)
		}
		test.Log(string(result.Stdout))
	})
}
