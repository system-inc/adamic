package css

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/stage1/cohere/css/oracles"
	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
)

// cssPrinterForkAnswers holds what cohere's Prettier fork answered for the printer's corpus, a recording for each mode
// (stage1/cohere/fork_answers). cohere removed the fork (c075b4a19bd), so TestCssPrinterAgreesWithTheFork reads these
// answers and never runs it. With ADAMIC_RECORD_FORK set to a directory, the test asks the fork's bundles in
// ADAMIC_FORK_BUNDLES instead, the ones cohere 5360753e held, and records their answers there, a directory for each
// mode, to be committed here.
const cssPrinterForkAnswers = "testdata/forkanswers"

// cssPrinterForkCorpus holds frozen copies of the corpus files the fork's answers were recorded for, each at its
// repository path with .txt after its name: cohere's css test files, whose literals the corpus takes, and the corpus
// roots' stylesheets, as cohere ffafaaf2 and stage 1 held them (README.md there). The fork can't be asked again once
// its bundles are gone, so its comparison reads these and never the live files, which follow cohere; Go's answers
// to them are live.
const cssPrinterForkCorpus = "testdata/forkcorpus"

// cssPrinterForkCutGroups are the groups whose whole answers pass fork_answers.FileLimit: thousands of short texts the
// fork refuses, each refusal kept whole. Their recording keeps only the answers the comparison reads past a shared
// refusal (cssPrinterForkAsked).
var cssPrinterForkCutGroups = []string{"generated", "truncations"}

// cssPrinterForkGroupName turns a corpus root into a recording's group name, which is lower-case letters, digits and _.
var cssPrinterForkGroupName = regexp.MustCompile(`[^a-z0-9]+`)

// cssPrinterUnescaper reads a case as the corpus escapes it on one line, as print_library.mjs and the Go oracles do.
var cssPrinterUnescaper = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\r`, "\r", `\t`, "\t")

// cssPrinterForkGroup is the group a case's answer is recorded in, by the case's key in the corpus (the overlay's
// ids.json): the kind of text the overlay took or generated, or the corpus root a repository file lies under. A file
// from ADAMIC_CSS_FIXTURES is in no group, "": the fork was never asked them, since that checkout is opt-in.
func cssPrinterForkGroup(test *testing.T, key string) string {
	test.Helper()
	switch {
	case strings.HasPrefix(key, "pinned/"):
		return "cohere_tests"
	case strings.HasPrefix(key, "parse_fixtures/"):
		return "parse_fixtures"
	case strings.HasPrefix(key, "truncations/"):
		return "truncations"
	case strings.HasPrefix(key, "generated/"):
		return "generated"
	case strings.HasPrefix(key, "fixtures/"):
		return ""
	case strings.HasPrefix(key, "repository/"):
		for _, root := range oracles.CorpusRoots() {
			if strings.HasPrefix(key, "repository/"+root+"/") {
				return cssPrinterForkGroupName.ReplaceAllString(root, "_")
			}
		}
	}
	test.Fatalf("the corpus's case %s is of no kind the fork's recording knows", key)
	return ""
}

// cssPrinterForkQuestion is what the fork is asked for a case, line, as the corpus escapes it: its text, under the
// options print_library.mjs gives Prettier in mode, with the parser its ">C" or ">S" names.
func cssPrinterForkQuestion(test *testing.T, mode, line string) fork_answers.Question {
	test.Helper()
	if len(line) < 2 || line[0] != '>' || (line[1] != 'C' && line[1] != 'S') {
		test.Fatalf("the corpus's case %q names no parser", line)
	}
	options := struct {
		Parser        string `json:"parser"`
		PrintWidth    int    `json:"printWidth"`
		TabWidth      int    `json:"tabWidth"`
		UseTabs       bool   `json:"useTabs"`
		SingleQuote   bool   `json:"singleQuote"`
		TrailingComma string `json:"trailingComma"`
	}{Parser: "css", PrintWidth: 80, TabWidth: 2, TrailingComma: "all"}
	if line[1] == 'S' {
		options.Parser = "scss"
	}
	switch mode {
	case "default":
	case "narrow":
		options.PrintWidth = 24
		options.TabWidth = 4
		options.UseTabs = true
		options.SingleQuote = true
		options.TrailingComma = "none"
	default:
		test.Fatalf("no CSS printer mode %q", mode)
	}
	encoded, encodeError := json.Marshal(options)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	return fork_answers.Question{Options: string(encoded), Input: cssPrinterUnescaper.Replace(line[2:])}
}

// cssPrinterForkAnswer is an answer line print_library.mjs printed for the fork, as the fork's answer: a JSON string is
// the text it printed, and "error " is followed by its refusal, the error's name, message and location as JSON.
func cssPrinterForkAnswer(line string) (fork_answers.Answer, error) {
	if refusal, refused := strings.CutPrefix(line, "error "); refused {
		return fork_answers.Refusal(refusal), nil
	}
	var text string
	if decodeError := json.Unmarshal([]byte(line), &text); decodeError != nil {
		return fork_answers.Answer{}, fmt.Errorf("print_library.mjs printed %q, neither a text nor an error", line)
	}
	return fork_answers.Printed(text), nil
}

// cssPrinterForkLine is a recorded answer as print_library.mjs prints it, so the fork's answers are compared with Go's
// as npm Prettier's are (comparePrinterPrettier).
func cssPrinterForkLine(answer fork_answers.Answer) (string, error) {
	if answer.IsRefusal() {
		return "error " + *answer.Error, nil
	}
	if answer.Output == nil {
		return "", fmt.Errorf("an answer with no text: %s", answer)
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if encodeError := encoder.Encode(*answer.Output); encodeError != nil {
		return "", encodeError
	}
	return strings.TrimSuffix(buffer.String(), "\n"), nil
}

// cssPrinterForkCases enumerates the corpus the fork's answers cover, as the parser's Go oracle enumerates the live
// one (askedCasesIn) but from cssPrinterForkCorpus: the cases file, as the corpus escapes each case on a line, and
// the cases with their keys. ADAMIC_CSS_FIXTURES never enters it, since the fork was never asked those.
func cssPrinterForkCases(test *testing.T) (string, oracles.ParserCorpus) {
	test.Helper()
	repo, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	frozen, absolutePathError := filepath.Abs(cssPrinterForkCorpus)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	directory := test.TempDir()
	cases := filepath.Join(directory, "cases.txt")
	ids := filepath.Join(directory, "ids.json")
	request, encodeError := json.Marshal(map[string]any{
		"cases":      cases,
		"answers":    filepath.Join(directory, "answers.txt"),
		"ids":        ids,
		"repository": repo,
		"roots":      oracles.CorpusRoots(),
		"frozen":     frozen,
	})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	requestPath := filepath.Join(directory, "request.json")
	if writeError := os.WriteFile(requestPath, request, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	command := bounded(
		test,
		oracles.ComparisonOracle(test, false),
		"-test.timeout=0",
		"-test.v",
		"-test.count=1",
		"-test.run=^TestAdamicPortCases$",
	)
	command.Dir = filepath.Join(repo, "cohere", "internal", "format", "css", "postcss")
	command.Env = append(os.Environ(), "ADAMIC_PORT_REQUEST="+requestPath)
	output, combinedOutputError := child_guard.CombinedOutput(
		command,
		child_guard.Options{Stall: oracles.ChildStallLimit},
	)
	if combinedOutputError != nil {
		test.Fatalf("the fork's corpus: %v\n%s", combinedOutputError, output)
	}
	data, readError := os.ReadFile(cases)
	if readError != nil {
		test.Fatal(readError)
	}
	corpus := oracles.ParserCorpus{Inputs: strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")}
	manifest, readError := os.ReadFile(ids)
	if readError != nil {
		test.Fatal(readError)
	}
	if decodeError := json.Unmarshal(manifest, &corpus.CaseKeys); decodeError != nil {
		test.Fatal(decodeError)
	}
	if len(corpus.CaseKeys) != len(corpus.Inputs) {
		test.Fatalf("the fork's corpus: %d keys for %d cases", len(corpus.CaseKeys), len(corpus.Inputs))
	}
	return cases, corpus
}

// cssPrinterForkAsked is the question for every case the fork's recording answers in mode, by the case's key, given
// Go's answers for the whole corpus, expected. Every group is recorded whole but those in cssPrinterForkCutGroups;
// there the recording keeps the cases Go formats and the cases printer_library_gaps.json records a fork difference
// for. What it leaves out are cases Go refuses, and when the fork answered, every one of them was held to the fork
// (cssPrinterRecordFork) and the fork refused it too, so a shared refusal is all the comparison would read there. A
// left-out case Go formats later is asked and has no answer, and a kept case Go stops formatting leaves an answer no
// case asks: the union fails on either.
func cssPrinterForkAsked(
	test *testing.T,
	mode string,
	corpus oracles.ParserCorpus,
	expected string,
) map[string]fork_answers.Question {
	test.Helper()
	goLines := strings.Split(strings.TrimSuffix(expected, "\n"), "\n")
	if len(goLines) != len(corpus.Inputs)*2 || len(corpus.CaseKeys) != len(corpus.Inputs) {
		test.Fatalf(
			"%s: %d Go lines and %d keys for %d cases",
			mode,
			len(goLines),
			len(corpus.CaseKeys),
			len(corpus.Inputs),
		)
	}
	gapInputs := map[string]bool{}
	for _, gap := range printerLibraryGaps(test) {
		if gap.Mode == mode && gap.Variant == "fork" {
			gapInputs[gap.Input] = true
		}
	}
	asked := map[string]fork_answers.Question{}
	for index, key := range corpus.CaseKeys {
		group := cssPrinterForkGroup(test, key)
		if group == "" {
			continue
		}
		input := corpus.Inputs[index]
		if !slices.Contains(cssPrinterForkCutGroups, group) ||
			!strings.HasPrefix(goLines[index*2+1], "error ") ||
			gapInputs[input] {
			asked[key] = cssPrinterForkQuestion(test, mode, input)
		}
	}
	return asked
}

// cssPrinterForkRecorded is the fork's recorded answer to each case of the corpus in mode, as print_library.mjs prints
// it, and "" for a case the recording doesn't answer (cssPrinterForkAsked), given Go's answers, expected. It holds
// the recording to exactly the cases asked first, so a case without an answer, or an answer no case asks, fails the
// test by name.
func cssPrinterForkRecorded(test *testing.T, mode string, corpus oracles.ParserCorpus, expected string) []string {
	test.Helper()
	asked := cssPrinterForkAsked(test, mode, corpus, expected)
	recording := fork_answers.Open(test, filepath.Join(cssPrinterForkAnswers, mode))
	recording.RequireExactly(asked)
	answers := make([]string, len(corpus.Inputs))
	for index, key := range corpus.CaseKeys {
		question, isAsked := asked[key]
		if !isAsked {
			continue
		}
		answer, recorded := recording.Answer(key, question)
		if !recorded {
			continue
		}
		line, cssPrinterForkLineError := cssPrinterForkLine(answer)
		if cssPrinterForkLineError != nil {
			test.Fatalf("%s: %v", key, cssPrinterForkLineError)
		}
		answers[index] = line
	}
	test.Logf("%s: the fork's recording answers exactly the %d of %d cases asked", mode, len(asked), len(answers))
	return answers
}

// cssPrinterRecordFork asks the fork's bundles in ADAMIC_FORK_BUNDLES for every case of the corpus in mode, holds each
// answer to Go's, expected, and records the answers cssPrinterForkAsked keeps into directory, which must be new, a
// file for each group. Every case is compared before any is left out, so a case the recording keeps no answer for is
// one Go and the fork both refused.
func cssPrinterRecordFork(
	test *testing.T,
	mode, cases string,
	corpus oracles.ParserCorpus,
	expected, directory string,
) {
	test.Helper()
	bundles := os.Getenv("ADAMIC_FORK_BUNDLES")
	if bundles == "" {
		test.Fatal("ADAMIC_RECORD_FORK records the fork's answers, and ADAMIC_FORK_BUNDLES names no bundles to ask")
	}
	recorder, recorderError := fork_answers.NewRecorder(directory, bundles)
	if recorderError != nil {
		test.Fatal(recorderError)
	}
	script, absolutePathError := filepath.Abs("testdata/print_library.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	output := execute(test, nil, "node", script, bundles, cases, mode, "fork")
	if output.exitCode != 0 || len(output.stderr) != 0 {
		test.Fatalf("the fork, %s: exit %d, %s", mode, output.exitCode, output.stderr)
	}
	lines, printerLibraryAnswersError := printerLibraryAnswers(string(output.stdout), len(corpus.Inputs))
	if printerLibraryAnswersError != nil {
		test.Fatalf("the fork, %s: %v", mode, printerLibraryAnswersError)
	}
	comparePrinterPrettier(test, corpus.Inputs, expected, lines, mode, "fork")
	asked := cssPrinterForkAsked(test, mode, corpus, expected)
	for index, key := range corpus.CaseKeys {
		question, isAsked := asked[key]
		if !isAsked {
			continue
		}
		answer, cssPrinterForkAnswerError := cssPrinterForkAnswer(lines[index])
		if cssPrinterForkAnswerError != nil {
			test.Fatalf("%s: %v", key, cssPrinterForkAnswerError)
		}
		if recordError := recorder.Record(cssPrinterForkGroup(test, key), key, question, answer); recordError != nil {
			test.Fatal(recordError)
		}
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	test.Logf("%s: recorded the fork's answers to %d of %d cases into %s", mode, len(asked), len(lines), directory)
}

// cssPrinterForkAnswersAreTheModes holds cssPrinterForkAnswers to a recording for each mode and nothing else, since a
// recording no mode reads would never be held to its cases.
func cssPrinterForkAnswersAreTheModes(test *testing.T) {
	test.Helper()
	entries, readDirectoryError := os.ReadDir(cssPrinterForkAnswers)
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	var names []string
	for _, entry := range entries {
		// A name starting with a dot is the disk's, as macOS's .DS_Store is, and never a recording.
		if !strings.HasPrefix(entry.Name(), ".") {
			names = append(names, entry.Name())
		}
	}
	if want := slices.Sorted(slices.Values(cssPrinterModes)); !slices.Equal(names, want) {
		test.Errorf("%s holds %q, and it holds a recording for each of %q", cssPrinterForkAnswers, names, want)
	}
}

// TestCssPrinterAgreesWithTheFork holds Go cohere's printer to cohere's Prettier fork, an oracle independent of both
// cohere and the port, over the printer's corpus as the fork's answers froze it (cssPrinterForkCorpus) in both modes:
// every case where the two differ is one printer_library_gaps.json records. The port is held to Go's answers over the
// live corpus by the printer's shards. The fork's answers are read from cssPrinterForkAnswers, and with
// ADAMIC_RECORD_FORK set they are asked of the fork and recorded.
func TestCssPrinterAgreesWithTheFork(test *testing.T) {
	test.Parallel()
	cases, corpus := cssPrinterForkCases(test)
	oracle := oracles.ComparisonOracle(test, true)
	record := os.Getenv("ADAMIC_RECORD_FORK")
	if record == "" {
		cssPrinterForkAnswersAreTheModes(test)
	}
	for _, mode := range cssPrinterModes {
		expected := cssPrinterAnswers(test, oracle, cases, mode)
		if record != "" {
			cssPrinterRecordFork(test, mode, cases, corpus, expected, filepath.Join(record, mode))
			continue
		}
		comparePrinterPrettier(
			test,
			corpus.Inputs,
			expected,
			cssPrinterForkRecorded(test, mode, corpus, expected),
			mode,
			"fork",
		)
	}
}
