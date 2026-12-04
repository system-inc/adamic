package printer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/stage1/cohere/forkanswers"
)

// printerModes are the option sets the preflight runs, a shard each, in shard order.
var printerModes = []string{"defaults", "narrow", "tight", "tabs"}

// printerForkAnswers holds what cohere's Prettier fork answered for every case, a recording for each mode. With
// ADAMIC_RECORD_FORK set to a directory, the preflight asks the fork in ADAMIC_FORK_BUNDLES instead and records its
// answers there, a directory for each mode, to be committed here.
const printerForkAnswers = "testdata/forkanswers"

// printerEscaper and printerUnescaper write and read a text as one line of the corpus protocol, as prettier.mjs and the
// Go oracle's escapePrinter do.
var (
	printerEscaper   = strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	printerUnescaper = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\r`, "\r", `\t`, "\t")
)

// printerKnownDifferences are the Go oracle's rows for the inputs, as the cases file escapes them, where Go cohere
// refuses and Prettier prints the empty text (GAPS.md's whitespace-only files). The preflight reads a difference there
// by the fork's text, so the fork's answers to them are always kept whole.
var printerKnownDifferences = map[string]string{
	">":       "error\tSyntax Error: Unexpected <EOF>. (1:1)",
	"> ":      "error\tSyntax Error: Unexpected <EOF>. (1:2)",
	">\\n\\r": "error\tSyntax Error: Unexpected <EOF>. (3:1)",
	">\\r":    "error\tSyntax Error: Unexpected <EOF>. (2:1)",
}

// printerFingerprintOver is the size in bytes past which the fork's output is recorded as its fingerprint: it takes the
// deep-nesting texts, whose answers run to a megabyte, and leaves every other answer whole and readable in review.
const printerFingerprintOver = 16 * 1024

// printerFingerprintPolicy keeps as its fingerprint each output over printerFingerprintOver that the preflight compares
// for equality alone, which is every output but a known difference's.
func printerFingerprintPolicy(question forkanswers.Question, output string) bool {
	_, known := printerKnownDifferences[">"+printerEscaper.Replace(question.Input)]
	return len(output) > printerFingerprintOver && !known
}

type printerPreflightCounts struct {
	accepted, refused, known, unexpected int
	details                              []string
}

// printerPreflightDisagreement holds Prettier's answer for each of the shard's cases to the Go oracle's row. A
// difference prints the Go row in full beside Prettier's answer, which is the fork's fingerprint where it kept one.
func printerPreflightDisagreement(
	number int,
	shard printerShard,
	answers []forkanswers.Answer,
) (printerPreflightCounts, error) {
	counts := printerPreflightCounts{}
	if len(answers) != len(shard.cases) {
		return counts, fmt.Errorf("shard-%03d answer count: %d vs %d", number, len(answers), len(shard.cases))
	}
	for index, item := range shard.cases {
		answer, want := answers[index], item.want
		kind, escaped, _ := strings.Cut(want, "\t")
		text := printerUnescaper.Replace(escaped)
		switch {
		case kind == "ok" && answer.Matches(text), kind == "error" && answer.IsRefusal() && *answer.Error == text:
			counts.accepted++
		case kind == "error" && answer.IsRefusal():
			counts.refused++
		case printerKnownDifferences[item.input] == want && answer.Matches(""):
			counts.known++
		default:
			counts.unexpected++
			if counts.unexpected <= 5 {
				counts.details = append(counts.details, fmt.Sprintf("%s: Prettier %s; Go %q", item.id, answer, want))
			}
		}
	}
	if counts.unexpected != 0 {
		return counts, fmt.Errorf(
			"shard-%03d: %d unexpected differences: %s",
			number,
			counts.unexpected,
			strings.Join(counts.details, "; "),
		)
	}
	if counts.known != 5 {
		return counts, fmt.Errorf(
			"shard-%03d known difference count changed: %d, recorded 5 in GAPS.md",
			number,
			counts.known,
		)
	}
	return counts, nil
}

// printerForkOptions is what Prettier is given in mode, as JSON that prettier.mjs spreads into its options. It is the
// options part of every recorded answer's key too, so an answer is read only under the options it was recorded with.
func printerForkOptions(test *testing.T, mode string) string {
	test.Helper()
	if !slices.Contains(printerModes, mode) {
		test.Fatalf("no GraphQL printer mode %q", mode)
	}
	options := struct {
		Parser         string `json:"parser"`
		PrintWidth     int    `json:"printWidth"`
		TabWidth       int    `json:"tabWidth"`
		UseTabs        bool   `json:"useTabs"`
		BracketSpacing bool   `json:"bracketSpacing"`
	}{Parser: "graphql", PrintWidth: 120, TabWidth: 4, UseTabs: mode == "tabs", BracketSpacing: mode != "tight"}
	if mode == "narrow" {
		options.PrintWidth = 80
		options.TabWidth = 2
	}
	encoded, encodeError := json.Marshal(options)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	return string(encoded)
}

// printerForkQuestion is what the fork is asked for a case: its text, under mode's options.
func printerForkQuestion(test *testing.T, mode string, item printerCase) forkanswers.Question {
	test.Helper()
	return forkanswers.Question{
		Options: printerForkOptions(test, mode),
		Input:   printerUnescaper.Replace(strings.TrimPrefix(item.input, ">")),
	}
}

// printerAnswer is a line prettier.mjs printed, as an answer.
func printerAnswer(row string) (forkanswers.Answer, error) {
	kind, text, found := strings.Cut(row, "\t")
	switch {
	case found && kind == "ok":
		return forkanswers.Printed(printerUnescaper.Replace(text)), nil
	case found && kind == "error":
		return forkanswers.Refusal(printerUnescaper.Replace(text)), nil
	}
	return forkanswers.Answer{}, fmt.Errorf("prettier.mjs printed %q, which is neither an output nor an error", row)
}

// printerPrettierAnswers asks the Prettier in directory, the npm package's or the fork's bundles as engine says, for
// every case in the shard, and returns its answer to each.
func printerPrettierAnswers(
	test *testing.T,
	number int,
	shard printerShard,
	directory, engine string,
) ([]forkanswers.Answer, error) {
	test.Helper()
	script, absolutePathError := filepath.Abs("testdata/prettier.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	result := execute(test, nil, "node", script, directory, shard.path, printerForkOptions(test, shard.mode), engine)
	if result.exitCode != 0 || len(result.stderr) > 0 {
		return nil, fmt.Errorf("shard-%03d: exit %d, %s", number, result.exitCode, result.stderr)
	}
	rows := strings.Split(string(result.stdout), "\n")
	if len(rows) != len(shard.cases)+1 || rows[len(rows)-1] != "" {
		return nil, fmt.Errorf("shard-%03d answer count: %d vs %d", number, len(rows)-1, len(shard.cases))
	}
	answers := make([]forkanswers.Answer, len(shard.cases))
	for index, item := range shard.cases {
		answer, answerError := printerAnswer(rows[index])
		if answerError != nil {
			return nil, fmt.Errorf("%s: %w", item.id, answerError)
		}
		answers[index] = answer
	}
	return answers, nil
}

// printerForkSide is the fork's answer to every case in the shard: read from the shard's recording, or, with
// ADAMIC_RECORD_FORK set, asked of the fork's bundles in ADAMIC_FORK_BUNDLES and recorded.
func printerForkSide(test *testing.T, number int, shard printerShard) ([]forkanswers.Answer, error) {
	test.Helper()
	if directory := os.Getenv("ADAMIC_RECORD_FORK"); directory != "" {
		return printerRecordFork(test, number, shard, filepath.Join(directory, shard.mode))
	}
	recording := forkanswers.Open(test, filepath.Join(printerForkAnswers, shard.mode))
	answers := make([]forkanswers.Answer, len(shard.cases))
	unrecorded := 0
	for index, item := range shard.cases {
		answer, recorded := recording.Answer(item.id, printerForkQuestion(test, shard.mode, item))
		if !recorded {
			unrecorded++
			continue
		}
		answers[index] = answer
	}
	if unrecorded != 0 {
		return nil, fmt.Errorf("shard-%03d: %d cases have no recorded answer", number, unrecorded)
	}
	return answers, nil
}

// printerRecordFork asks the fork's bundles in ADAMIC_FORK_BUNDLES for every case in the shard and records each answer
// into directory, which must be new, under printerFingerprintPolicy.
func printerRecordFork(
	test *testing.T,
	number int,
	shard printerShard,
	directory string,
) ([]forkanswers.Answer, error) {
	test.Helper()
	bundles := os.Getenv("ADAMIC_FORK_BUNDLES")
	if bundles == "" {
		test.Fatal("ADAMIC_RECORD_FORK records the fork's answers, and ADAMIC_FORK_BUNDLES names no bundles to ask")
	}
	recorder, recorderError := forkanswers.NewRecorder(directory, bundles, printerFingerprintPolicy)
	if recorderError != nil {
		return nil, recorderError
	}
	answers, answersError := printerPrettierAnswers(test, number, shard, bundles, "embedded")
	if answersError != nil {
		return nil, answersError
	}
	for index, item := range shard.cases {
		if recordError := recorder.Record(printerForkQuestion(test, shard.mode, item), answers[index]); recordError != nil {
			return nil, fmt.Errorf("%s: %w", item.id, recordError)
		}
	}
	if writeError := recorder.Write(); writeError != nil {
		return nil, writeError
	}
	test.Logf("recorded the fork's %d answers into %s", len(shard.cases), directory)
	return answers, nil
}

// printerForkAnswersAreTheModes holds printerForkAnswers to a recording for each mode and nothing else, since a
// recording no shard reads would never be held to its cases.
func printerForkAnswersAreTheModes(test *testing.T) {
	test.Helper()
	entries, readDirectoryError := os.ReadDir(printerForkAnswers)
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
	want := slices.Sorted(slices.Values(printerModes))
	if !slices.Equal(names, want) {
		test.Errorf("%s holds %q, and it holds a recording for each of %q", printerForkAnswers, names, want)
	}
}

// printerPreflightSide is one Prettier the preflight holds the Go oracle to: its name, and its answers for a shard.
type printerPreflightSide struct {
	name    string
	answers func() ([]forkanswers.Answer, error)
}

func printerUpstreamUnit(test *testing.T, unit int) {
	setupStart := time.Now()
	test.Helper()
	var whole []printerCase
	var shards []printerShard
	for _, mode := range printerModes {
		cases, want := printerCases(test, mode)
		enumeration := enumeratePrinter(test, mode, cases, want)
		whole = append(whole, enumeration...)
		shards = append(shards, printerShard{mode: mode, path: cases, cases: enumeration})
	}
	if len(shards) != testPrinterUpstreamPreflightShards {
		test.Fatalf("enumerated %d shards, declared %d", len(shards), testPrinterUpstreamPreflightShards)
	}
	if printerShardUnionError := printerShardUnion(whole, shards); printerShardUnionError != nil {
		test.Fatal(printerShardUnionError)
	}
	test.Logf("union: %d unique mode/case ids across %d shards", len(whole), len(shards))
	if unit < 0 {
		if os.Getenv("ADAMIC_RECORD_FORK") == "" {
			printerForkAnswersAreTheModes(test)
		}
		test.Logf("setup wall %.3fs", time.Since(setupStart).Seconds())
		return
	}
	selected, printerShardSelectionError := printerShardSelection(os.Getenv("ADAMIC_TEST_SHARD"), len(shards))
	if printerShardSelectionError != nil {
		test.Fatal(printerShardSelectionError)
	}
	for number, shard := range shards {
		if number != unit || !selected[number] {
			continue
		}
		{
			test.Logf("setup wall %.3fs", time.Since(setupStart).Seconds())
			start := time.Now()
			defer func() { test.Logf("own work wall %.3fs", time.Since(start).Seconds()) }()
			test.Cleanup(func() {
				if elapsed := time.Since(start); elapsed > 30*time.Second {
					test.Errorf("invalid test unit: %.3fs exceeds 30s", elapsed.Seconds())
				}
			})
			test.Logf("mode %s, cases 0..%d", shard.mode, len(shard.cases)-1)
			sides := []printerPreflightSide{
				{"cohere's fork", func() ([]forkanswers.Answer, error) { return printerForkSide(test, number, shard) }},
			}
			// npm Prettier is a second oracle beside the fork, where a box installs it.
			if library := os.Getenv("ADAMIC_GRAPHQL_PRETTIER"); library != "" {
				sides = append(sides, printerPreflightSide{"npm Prettier", func() ([]forkanswers.Answer, error) {
					return printerPrettierAnswers(test, number, shard, library, "npm")
				}})
			} else {
				test.Log("npm Prettier: not compared; set ADAMIC_GRAPHQL_PRETTIER to prettier@3.9.6 and graphql@17.0.2")
			}
			for _, side := range sides {
				answers, answersError := side.answers()
				if answersError != nil {
					test.Errorf("%s: %v", side.name, answersError)
					continue
				}
				counts, printerPreflightDisagreementError := printerPreflightDisagreement(number, shard, answers)
				test.Logf(
					"%s: %d texts: %d byte-identical formatted, %d shared refusals, %d known whitespace differences, %d unexpected differences",
					side.name,
					len(shard.cases),
					counts.accepted,
					counts.refused,
					counts.known,
					counts.unexpected,
				)
				if printerPreflightDisagreementError != nil {
					test.Errorf("%s: %v", side.name, printerPreflightDisagreementError)
				}
			}
		}
	}
}

func TestPrinterPreflightPlantedDisagreement(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_RECORD_FORK") != "" {
		test.Skip("recording: the preflight units record each mode once, and this test reads their recordings")
	}
	var shards []printerShard
	var results [][]forkanswers.Answer
	for number, mode := range []string{"defaults", "tabs"} {
		cases, want := printerCases(test, mode)
		shard := printerShard{mode: mode, path: cases, cases: enumeratePrinter(test, mode, cases, want)}
		got, answersError := printerForkSide(test, number, shard)
		if answersError != nil {
			test.Fatal(answersError)
		}
		if _, printerPreflightDisagreementError := printerPreflightDisagreement(
			number,
			shard,
			got,
		); printerPreflightDisagreementError != nil {
			test.Fatal(printerPreflightDisagreementError)
		}
		shards = append(shards, shard)
		results = append(results, got)
	}
	shards[0].cases[0].want += "planted disagreement"
	caught := 0
	for number, shard := range shards {
		if _, printerPreflightDisagreementError := printerPreflightDisagreement(
			number,
			shard,
			results[number],
		); printerPreflightDisagreementError != nil {
			caught++
			if number != 0 ||
				!strings.Contains(printerPreflightDisagreementError.Error(), "shard-000") ||
				!strings.Contains(printerPreflightDisagreementError.Error(), "defaults/case-000000") {
				test.Fatalf("wrong owner: %v", printerPreflightDisagreementError)
			}
			test.Logf("planted disagreement caught: %v", printerPreflightDisagreementError)
		}
	}
	if caught != 1 {
		test.Fatalf("planted disagreement caught by %d shards, want exactly one", caught)
	}
}

// A one-byte change to the Go oracle's output for a case whose recorded answer is the fork's fingerprint reads as an
// unexpected difference, naming the case and printing the fingerprint beside the Go row; the same answers unchanged
// read clean.
func TestPrinterPreflightFingerprintCatchesOneByte(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_RECORD_FORK") != "" {
		test.Skip("recording: the preflight units record each mode once, and this test reads their recordings")
	}
	cases, want := printerCases(test, "defaults")
	shard := printerShard{mode: "defaults", path: cases, cases: enumeratePrinter(test, "defaults", cases, want)}
	answers, answersError := printerForkSide(test, 0, shard)
	if answersError != nil {
		test.Fatal(answersError)
	}
	if _, printerPreflightDisagreementError := printerPreflightDisagreement(
		0,
		shard,
		answers,
	); printerPreflightDisagreementError != nil {
		test.Fatal(printerPreflightDisagreementError)
	}
	planted := slices.IndexFunc(answers, func(answer forkanswers.Answer) bool { return answer.Fingerprint != nil })
	if planted < 0 {
		test.Fatal("the defaults recording keeps no output as its fingerprint")
	}
	item := &shard.cases[planted]
	// A letter that no backslash escapes, so the change is one byte of the output and not of an escape.
	letter := -1
	for index := len("ok\t"); index < len(item.want); index++ {
		if 'a' <= item.want[index] && item.want[index] <= 'z' && item.want[index-1] != '\\' {
			letter = index
			break
		}
	}
	if letter < 0 {
		test.Fatalf("%s: the Go output holds no letter to change", item.id)
	}
	item.want = item.want[:letter] + strings.ToUpper(item.want[letter:letter+1]) + item.want[letter+1:]
	_, printerPreflightDisagreementError := printerPreflightDisagreement(0, shard, answers)
	if printerPreflightDisagreementError == nil ||
		!strings.Contains(printerPreflightDisagreementError.Error(), item.id) ||
		!strings.Contains(printerPreflightDisagreementError.Error(), *answers[planted].Fingerprint) {
		test.Fatalf("a one-byte change under %s's fingerprint read as %v", item.id, printerPreflightDisagreementError)
	}
	test.Logf("one byte changed under a fingerprint caught: %.300s", printerPreflightDisagreementError)
}
