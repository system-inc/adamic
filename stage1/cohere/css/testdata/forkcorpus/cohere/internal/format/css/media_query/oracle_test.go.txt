package media_query

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/system-inc/cohere/internal/format/differential"
	"github.com/system-inc/cohere/internal/format/estree"
	"github.com/system-inc/cohere/internal/format/oracle_testing"
	"github.com/system-inc/cohere/internal/json_value"
	"github.com/system-inc/cohere/internal/testing/recorded"
)

// libraryDirectory holds the comparison's inputs and postcss-media-query-parser's recorded answers.
var libraryDirectory = filepath.Join("testdata", "postcss_media_query_parser")

// parseInputs is parse_inputs.json: each input's name, its params text, and throws, which says the library
// throws on it, so a recording that throws on an input meant to parse, or parses one meant to throw, fails
// the test rather than quietly agreeing.
type parseInputs struct {
	About  string `json:"about"`
	Inputs []struct {
		Name   string `json:"name"`
		Text   string `json:"text"`
		Throws bool   `json:"throws"`
	} `json:"inputs"`
}

// parseAnswer is one recorded answer: the tree the library dumped, or the message it threw, with the text it
// was recorded for. The answers can never be recorded again, so a mismatch is a regression of ours, and the
// failure shows the library's side beside Go's, so a person sees what moved.
type parseAnswer struct {
	recorded.RecordedFor
	Tree  json.RawMessage `json:"tree,omitempty"`
	Error string          `json:"error,omitempty"`
}

// describe is the recorded answer as a failure message shows it.
func (answer parseAnswer) describe() string {
	if answer.Error != "" {
		return "it throws the message " + answer.Error
	}
	return "it parses it to the tree\n" + oracle_testing.TreeText(answer.Tree)
}

// TestParseAgreesWithPostcssMediaQueryParser is the parser's acceptance test: for every params string in
// parse_inputs.json, the Go tree must equal the library's, property for property, and a throw must be a
// refusal here with the same message.
//
// The library's answers are recorded, so the test runs no node and reads nothing outside this package. They
// are postcss-media-query-parser 0.2.3's, the version the Prettier fork pins, loaded as Prettier's
// parser-postcss.js loads it. Each node dumps with its own keys sorted, parent left out; undefined dumps as
// "<undefined>" so presence is compared too. sourceIndex is UTF-16 there; the Go side converts.
// parse_answers.json keeps each tree as oracle_testing.Tree writes it, on its answer's one line, and each
// message as the library threw it. Both trees are compared as oracle_testing.TreeText writes them, one value a
// line, so a red's line lands on the node that moved, and a message must be the same text. They were kept as
// fingerprints for a while (#mjecaaw), and each was written back (#fje72wc) from the answers as recorded, only
// where its fingerprint was the one kept.
//
// The inputs were then cut (#zs1tjbq) from 98 to the 21 rows that catch mutants planted in the parser: 31 of them,
// each a flipped condition, an off-by-one, a dropped case, a wrong node type or a lost position behind a switch,
// every one run against every row. The set keeps, for each mutant it caught, two rows that catch it where the whole
// set had two, and its first row, its plainest case, and after the cut every mutant fails exactly the tests it
// failed before. So the rows are the behaviors they catch, not every case the set once held.
//
// To add or change an input, edit parse_inputs.json and record the answers again with
// record-postcss-media-query-parser.mjs, attached to #yah3d69, its usage in its header, writing them as
// parse_answers.json holds them. An answer recorded for another text than its input's fails here (see
// package recorded).
func TestParseAgreesWithPostcssMediaQueryParser(test *testing.T) {
	test.Parallel()
	inputs, readInputsError := recorded.ReadJson[parseInputs](filepath.Join(libraryDirectory, "parse_inputs.json"))
	if readInputsError != nil {
		test.Fatal(readInputsError)
	}
	answersPath := filepath.Join(libraryDirectory, "parse_answers.json")
	answers, readAnswersError := recorded.ReadJson[recorded.Answers[parseAnswer]](answersPath)
	if readAnswersError != nil {
		test.Fatal(readAnswersError)
	}
	if len(inputs.Inputs) == 0 {
		test.Fatal("parse_inputs.json holds no inputs")
	}
	inputEntries := make([]recorded.Entry, len(inputs.Inputs))
	for index, input := range inputs.Inputs {
		inputEntries[index] = recorded.Entry{Name: input.Name, Input: input.Text}
	}
	answerEntries := make([]recorded.Entry, len(answers.Answers))
	for index, answer := range answers.Answers {
		answerEntries[index] = answer.Entry()
	}
	answerIndexes, matchError := recorded.Match(inputEntries, answerEntries)
	if matchError != nil {
		test.Fatalf(
			"%s: %v: record them again with record-postcss-media-query-parser.mjs, attached to #yah3d69%s",
			answersPath,
			matchError,
			oursUnanswered(inputs, answers.Answers),
		)
	}

	identical, refusedByBoth, different := 0, 0, 0
	fail := func(format string, arguments ...any) {
		different++
		if different <= 20 {
			test.Errorf(format, arguments...)
		}
	}
	for position, input := range inputs.Inputs {
		want := answers.Answers[answerIndexes[position]]
		recordedRefused := want.Error != ""
		if input.Throws != recordedRefused {
			fail("%s: the input says throws=%v and the library says %s", input.Name, input.Throws, want.describe())
			continue
		}
		got, dumpMediaQueryError := dumpMediaQuery(input.Text)
		switch {
		case recordedRefused && dumpMediaQueryError != nil:
			if gotMessage := dumpMediaQueryError.Error(); gotMessage != want.Error {
				fail(
					"%s (%q): both refuse, differently: the library's message (want) and Go's (got) part at %s",
					input.Name,
					input.Text,
					differential.Beside("the library's", want.Error, "Go's", gotMessage),
				)
				continue
			}
			refusedByBoth++
		case recordedRefused:
			fail(
				"%s (%q): the library throws the message %q and Go parsed it to\n%s",
				input.Name,
				input.Text,
				want.Error,
				oracle_testing.TreeText(got),
			)
		case dumpMediaQueryError != nil:
			fail(
				"%s (%q): Go refused, %v, and the library parses it to\n%s",
				input.Name,
				input.Text,
				dumpMediaQueryError,
				oracle_testing.TreeText(want.Tree),
			)
		default:
			wantText, gotText := oracle_testing.TreeText(want.Tree), oracle_testing.TreeText(got)
			if gotText != wantText {
				fail(
					"%s (%q): the library's tree (want) and Go's (got) part at %s",
					input.Name,
					input.Text,
					differential.Beside("the library's", wantText, "Go's", gotText),
				)
				continue
			}
			identical++
		}
	}
	test.Logf(
		"%d compared against %s, recorded %s: %d identical, %d refused by both with the same message, %d different",
		len(inputs.Inputs),
		answers.Source,
		answers.Recorded,
		identical,
		refusedByBoth,
		different,
	)
}

// oursUnanswered is Go's answer for each input no answer is recorded under the name of, so the red for an
// answer deleted, or an input added, shows our side whole beside the answer that is not there.
func oursUnanswered(inputs parseInputs, answers []parseAnswer) string {
	answered := make(map[string]bool, len(answers))
	for _, answer := range answers {
		answered[answer.Name] = true
	}
	var account strings.Builder
	for _, input := range inputs.Inputs {
		if answered[input.Name] {
			continue
		}
		got, dumpMediaQueryError := dumpMediaQuery(input.Text)
		if dumpMediaQueryError != nil {
			fmt.Fprintf(&account, "\n%s (%q) has no recorded answer, and Go refuses it: %v", input.Name, input.Text,
				dumpMediaQueryError)
			continue
		}
		fmt.Fprintf(&account, "\n%s (%q) has no recorded answer, and Go parses it to\n%s", input.Name, input.Text,
			oracle_testing.TreeText(got))
	}
	return account.String()
}

// dumpMediaQuery parses params and renders the tree the way the oracle script does, as the JSON value
// the script prints.
func dumpMediaQuery(parameters string) (json_value.Value, error) {
	tree, parseError := Parse(parameters)
	if parseError != nil {
		return nil, parseError
	}
	return dumpMediaQueryValue(tree, utf16OffsetsOf(parameters)), nil
}

// dumpMediaQueryValue is one value of the tree as JSON. Every string the parser builds is a piece of
// params cut at an ASCII character or around whitespace, and params come from the oracle's JSON, so
// each is valid UTF-8 and reads in JSON as it is.
func dumpMediaQueryValue(value estree.Value, offsets []int) json_value.Value {
	switch typed := value.(type) {
	case nil:
		return json_value.String("<undefined>")
	case *estree.Node:
		result := json_value.Object{"type": json_value.String(typed.Type())}
		if typed.Type() == "" {
			result["type"] = json_value.String("<undefined>")
		}
		if typed.Range != [2]int{0, 0} {
			result["range"] = json_value.String("a range other than [0, 0], which the library has no use for")
		}
		for _, key := range typed.Keys() {
			result[key] = dumpMediaQueryValue(typed.Get(key), offsets)
		}
		return result
	case estree.Nodes:
		if typed == nil {
			return json_value.String("a nil list, which no library field holds")
		}
		result := make(json_value.Array, len(typed))
		for index, child := range typed {
			result[index] = dumpMediaQueryValue(child, offsets)
		}
		return result
	case estree.Integer:
		// Only sourceIndex is an Integer: a byte offset here, a UTF-16 index there.
		if typed < 0 || int(typed) >= len(offsets) {
			return json_value.String(fmt.Sprintf("an offset %d outside the input", typed))
		}
		return json_value.Number(strconv.Itoa(offsets[typed]))
	case estree.String:
		return json_value.String(typed)
	case estree.Boolean:
		return json_value.Boolean(typed)
	default:
		return json_value.String(fmt.Sprintf("an unexpected %T", typed))
	}
}

// utf16OffsetsOf maps every byte offset that starts a character (and the end) to its UTF-16 index.
func utf16OffsetsOf(text string) []int {
	offsets := make([]int, len(text)+1)
	index := 0
	for position, character := range text {
		size := utf8.RuneLen(character)
		if character == utf8.RuneError {
			size = 1
		}
		for byteIndex := position; byteIndex < position+size; byteIndex++ {
			offsets[byteIndex] = index
		}
		index += len(utf16.Encode([]rune{character}))
	}
	offsets[len(text)] = index
	return offsets
}
