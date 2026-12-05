package values

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/cohere/internal/format/differential"
	"github.com/system-inc/cohere/internal/format/estree"
	"github.com/system-inc/cohere/internal/format/oracle_testing"
	"github.com/system-inc/cohere/internal/json_value"
	"github.com/system-inc/cohere/internal/testing/recorded"
)

// libraryDirectory holds the comparison's inputs and postcss-values-parser's recorded answers.
var libraryDirectory = filepath.Join("testdata", "postcss_values_parser")

// parseInputs is parse_inputs.json: each input's name, its text, and malformed, which says the library
// refuses it with { loose: true }, the way Prettier runs it, so a recording that refuses a valid input, or
// accepts a malformed one, fails the test rather than quietly agreeing.
type parseInputs struct {
	About  string `json:"about"`
	Inputs []struct {
		Name      string `json:"name"`
		Text      string `json:"text"`
		Malformed bool   `json:"malformed"`
	} `json:"inputs"`
}

// parseAnswer is one answer of parse_answers.json: the library's result with { loose: true } and with
// { loose: false }, with the text it was recorded for. Strict is kept only where it differs from Loose, since
// the two agree on most inputs and a tree twice is bytes, not a case; absent, the library's strict result is
// its loose one, and the test holds Go's strict result to that.
type parseAnswer struct {
	recorded.RecordedFor
	Loose  oracleResult  `json:"loose"`
	Strict *oracleResult `json:"strict,omitempty"`
}

// strictResult is the library's result with { loose: false } for answer: Strict where it is kept, and Loose,
// which it equals, where it is not.
func strictResult(answer parseAnswer) oracleResult {
	if answer.Strict != nil {
		return *answer.Strict
	}
	return answer.Loose
}

// TestParseAgreesWithPostcssValuesParser is the parser's acceptance test: for every value in
// parse_inputs.json, the Go tree must equal postcss-values-parser's, field for field, under both
// { loose: true } and { loose: false }, and a refusal must be a refusal on both sides with the same
// message.
//
// The library's answers are recorded, so the test runs no node and reads nothing outside this package. They
// are postcss-values-parser 2.0.1's (with an s, the package Prettier's parse-value.js loads, lib/parser.js),
// the version the Prettier fork pins. A node dumps as its own enumerable fields minus parent, sorted; NaN
// dumps as "NaN" and undefined as "<undefined>"; sourceIndex is UTF-16 there, and the Go side converts. A
// throw dumps as String(error). parse_answers.json keeps each tree as oracle_testing.Tree writes it, on its
// answer's one line, and each message as the library threw it, and the strict result only where it differs
// from the loose one. Both trees are compared as oracle_testing.TreeText writes them, one value a line, so a
// red's line lands on the node that moved, and a message must be the same text. They were kept as fingerprints
// for a while (#mjecaaw), and each was written back (#fje72wc) from the answers as recorded, only where its
// fingerprint was the one kept.
//
// The inputs were then cut (#zs1tjbq) from 80 to the 27 rows that catch mutants planted in the tokenizer, the
// parser and the nodes: 31 of them, each a flipped condition, an off-by-one, a dropped case, a wrong token kind or
// a lost position behind a switch, every one run against every row. The set keeps, for each mutant it caught, two
// rows that catch it where the whole set had two, its first row, its plainest case, and its last row, so the cut
// removes whole entries; after the cut every mutant fails exactly the tests it failed before. So the rows are the
// behaviors they catch, not every case the set once held.
//
// To add or change an input, edit parse_inputs.json and record the answers again with
// record-postcss-values-parser.mjs, attached to #yah3d69, its usage in its header, writing them as
// parse_answers.json holds them. An answer recorded for another text than its input's fails here (see
// package recorded).
func TestParseAgreesWithPostcssValuesParser(test *testing.T) {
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
			"%s: %v: record them again with record-postcss-values-parser.mjs, attached to #yah3d69%s",
			answersPath,
			matchError,
			oursUnanswered(inputs, answers.Answers),
		)
	}

	compared, identical, refusedByBoth, different := 0, 0, 0, 0
	fail := func(format string, arguments ...any) {
		different++
		if different <= 25 {
			test.Errorf(format, arguments...)
		}
	}
	for position, input := range inputs.Inputs {
		answer := answers.Answers[answerIndexes[position]]
		label := fmt.Sprintf("%s %q", input.Name, input.Text)
		if refused := answer.Loose.Error != ""; refused != input.Malformed {
			fail("%s: the input says malformed=%v and the library says %s", label, input.Malformed,
				answer.Loose.describe())
			continue
		}
		for _, mode := range []struct {
			name  string
			want  oracleResult
			loose bool
		}{{"loose", answer.Loose, true}, {"strict", strictResult(answer), false}} {
			compared++
			got, dumpValuesError := dumpValues(input.Text, Options{Loose: mode.loose})
			switch {
			case mode.want.Error != "" && dumpValuesError != nil:
				thrown, isThrown := asError(dumpValuesError)
				if !isThrown {
					fail(
						"%s %s: both refuse, and Go's refusal is no *Error (the library's message is %s): %v",
						label,
						mode.name,
						mode.want.Error,
						dumpValuesError,
					)
					continue
				}
				if gotMessage := thrown.Error(); gotMessage != mode.want.Error {
					fail(
						"%s %s: both refuse, differently: the library's message (want) and Go's (got) part at %s",
						label,
						mode.name,
						differential.Beside("the library's", mode.want.Error, "Go's", gotMessage),
					)
					continue
				}
				refusedByBoth++
			case mode.want.Error != "":
				fail(
					"%s %s: the library refuses it with the message %q and Go parsed it to\n%s",
					label,
					mode.name,
					mode.want.Error,
					oracle_testing.TreeText(got),
				)
			case dumpValuesError != nil:
				fail(
					"%s %s: Go refused, %v, and the library parses it to\n%s",
					label,
					mode.name,
					dumpValuesError,
					oracle_testing.TreeText(mode.want.Tree),
				)
			default:
				wantText, gotText := oracle_testing.TreeText(mode.want.Tree), oracle_testing.TreeText(got)
				if gotText != wantText {
					fail(
						"%s %s: the library's tree (want) and Go's (got) part at %s",
						label,
						mode.name,
						differential.Beside("the library's", wantText, "Go's", gotText),
					)
					continue
				}
				identical++
			}
		}
	}
	test.Logf(
		"%d inputs, %d comparisons (loose and strict) against %s, recorded %s: %d identical, %d refused by both "+
			"with the same message, %d different",
		len(inputs.Inputs),
		compared,
		answers.Source,
		answers.Recorded,
		identical,
		refusedByBoth,
		different,
	)
}

// oracleResult is what the oracle script reports for one value in one mode: the tree for a parse, or
// String(error) for a throw. The answers can never be recorded again, so a mismatch is a regression of ours,
// and the failure shows the library's side beside Go's, so a person sees what moved.
type oracleResult struct {
	Tree  json.RawMessage `json:"tree,omitempty"`
	Error string          `json:"error,omitempty"`
}

// describe is the result as a failure message shows it.
func (result oracleResult) describe() string {
	if result.Error != "" {
		return "it throws the message " + result.Error
	}
	return "it parses to the tree\n" + oracle_testing.TreeText(result.Tree)
}

// asError is the first *Error in the chain dumpValuesError unwraps to, and whether there is one.
func asError(dumpValuesError error) (*Error, bool) {
	for current := dumpValuesError; current != nil; {
		if thrown, isThrown := current.(*Error); isThrown {
			return thrown, true
		}
		unwrapper, isUnwrapper := current.(interface{ Unwrap() error })
		if !isUnwrapper {
			return nil, false
		}
		current = unwrapper.Unwrap()
	}
	return nil, false
}

// dumpValues parses one value and renders it the way the oracle script does, as the JSON value the
// script prints, with sourceIndex converted back to UTF-16.
func dumpValues(text string, options Options) (json_value.Value, error) {
	tree, parseError := Parse(text, options)
	if parseError != nil {
		return nil, parseError
	}
	return dumpValuesValue(tree, utf16IndexOf(text)), nil
}

// dumpValuesValue is one of a node's properties as the JSON value the oracle script prints for it.
// Every string the parser builds is decoded from UTF-16, so it is valid UTF-8 and reads in JSON as
// it is. A float64 JSON cannot carry, which json.Marshal would refuse, becomes a description no
// oracle prints, so the comparison still fails on it.
func dumpValuesValue(value estree.Value, toUtf16 func(int) int) json_value.Value {
	switch typed := value.(type) {
	case nil:
		return json_value.String("<undefined>")
	case *estree.Node:
		if typed.Range != [2]int{0, 0} {
			return json_value.String(
				fmt.Sprintf("a node with range %v, which the port leaves at [0, 0]", typed.Range),
			)
		}
		result := json_value.Object{"type": json_value.String(typed.Type())}
		for _, key := range typed.Keys() {
			if key == "sourceIndex" {
				index, isInt := typed.Get(key).(estree.Integer)
				if !isInt {
					result[key] = json_value.String(fmt.Sprintf("a sourceIndex of type %T", typed.Get(key)))
					continue
				}
				result[key] = json_value.Number(strconv.Itoa(toUtf16(int(index))))
				continue
			}
			result[key] = dumpValuesValue(typed.Get(key), toUtf16)
		}
		return result
	case estree.Nodes:
		if typed == nil {
			return json_value.String("a nil list, which no field of the library holds")
		}
		result := make(json_value.Array, len(typed))
		for index, child := range typed {
			result[index] = dumpValuesValue(child, toUtf16)
		}
		return result
	case estree.Record:
		result := json_value.Object{}
		for key, each := range typed {
			result[key] = dumpValuesValue(each, toUtf16)
		}
		return result
	case estree.Number:
		if math.IsNaN(float64(typed)) {
			return json_value.String("NaN")
		}
		if math.IsInf(float64(typed), 0) {
			return json_value.String(fmt.Sprintf("a float64 of %v, which JSON cannot carry", float64(typed)))
		}
		return json_value.Number(strconv.FormatFloat(float64(typed), 'g', -1, 64))
	case estree.String:
		return json_value.String(typed)
	case estree.Boolean:
		return json_value.Boolean(typed)
	case estree.Integer:
		return json_value.Number(strconv.Itoa(int(typed)))
	default:
		return json_value.String(fmt.Sprintf("an unexpected %T", typed))
	}
}

// utf16IndexOf inverts the byte offsets utf16Units assigns, extrapolating one unit per byte past the
// end the way Parser.sourceIndex does.
func utf16IndexOf(text string) func(int) int {
	_, offsets := utf16Units(text)
	byByte := map[int]int{}
	for index, offset := range offsets {
		if _, present := byByte[offset]; !present {
			byByte[offset] = index
		}
	}
	return func(offset int) int {
		if index, present := byByte[offset]; present {
			return index
		}
		if offset > len(text) {
			return len(offsets) - 1 + offset - len(text)
		}
		return -1000000 - offset
	}
}

// oursUnanswered is Go's answer, loose and strict, for each input no answer is recorded under the name of, so
// the red for an answer deleted, or an input added, shows our side whole beside the answer that is not there.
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
		for _, mode := range []struct {
			name  string
			loose bool
		}{{"loose", true}, {"strict", false}} {
			got, dumpValuesError := dumpValues(input.Text, Options{Loose: mode.loose})
			if dumpValuesError != nil {
				fmt.Fprintf(&account, "\n%s %q %s has no recorded answer, and Go refuses it: %v", input.Name,
					input.Text, mode.name, dumpValuesError)
				continue
			}
			fmt.Fprintf(&account, "\n%s %q %s has no recorded answer, and Go parses it to\n%s", input.Name,
				input.Text, mode.name, oracle_testing.TreeText(got))
		}
	}
	return account.String()
}
