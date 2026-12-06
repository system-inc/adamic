package postcss

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/system-inc/cohere/internal/format/differential"
	"github.com/system-inc/cohere/internal/format/estree"
	"github.com/system-inc/cohere/internal/format/oracle_testing"
	"github.com/system-inc/cohere/internal/json_value"
	"github.com/system-inc/cohere/internal/testing/recorded"
)

// postcssDirectory holds TestParseAgreesWithPostcss's inputs and postcss's recorded answers for them.
var postcssDirectory = filepath.Join("testdata", "postcss")

// parseInput is one input of a recorded comparison: its name, its text, and malformed, which says whether
// the library refuses the whole text, so a recording that refuses a valid input, or accepts a malformed
// one, fails the test rather than quietly agreeing.
type parseInput struct {
	Name      string `json:"name"`
	Text      string `json:"text"`
	Malformed bool   `json:"malformed"`
}

// parseInputs is an inputs file, parse_inputs.json.
type parseInputs struct {
	About  string       `json:"about"`
	Inputs []parseInput `json:"inputs"`
}

// parseAnswer is one recorded answer: the tree the library dumped, or the error it refused with, each as
// oracle_testing.Tree writes it, on its answer's one line, with what it was recorded for: the input's name,
// and a vendored file's Digest (see inputEntries). The answers can never be recorded again, so a mismatch is
// a regression of ours, and the failure shows the library's side beside Go's, so a person sees what moved.
type parseAnswer struct {
	recorded.RecordedFor
	Root  json.RawMessage `json:"root,omitempty"`
	Error json.RawMessage `json:"error,omitempty"`
}

// refused says the library refused the input rather than parsing it.
func (answer parseAnswer) refused() bool {
	return answer.Error != nil
}

// readParseInputs reads an inputs file, failing the test when it does not read or holds no inputs.
func readParseInputs(test *testing.T, path string) []parseInput {
	test.Helper()
	inputs, readError := recorded.ReadJson[parseInputs](path)
	if readError != nil {
		test.Fatal(readError)
	}
	if len(inputs.Inputs) == 0 {
		test.Fatalf("%s holds no inputs", path)
	}
	return inputs.Inputs
}

// readParseAnswers reads an answers file and returns its source and, for each entry in order, its answer.
// An entry with no answer, or one recorded for another input, fails the test, naming the recorder to run
// again and showing Go's answer, parsed with parse, for each of inputs no answer is recorded under the name of.
func readParseAnswers(
	test *testing.T,
	path string,
	recorder string,
	inputs []parseInput,
	entries []recorded.Entry,
	parse func(string) (*estree.Node, error),
) (string, []parseAnswer) {
	test.Helper()
	answers, readError := recorded.ReadJson[recorded.Answers[parseAnswer]](path)
	if readError != nil {
		test.Fatal(readError)
	}
	answerEntries := make([]recorded.Entry, len(answers.Answers))
	for index, answer := range answers.Answers {
		answerEntries[index] = answer.Entry()
	}
	indexes, matchError := recorded.Match(entries, answerEntries)
	if matchError != nil {
		test.Fatalf(
			"%s: %v: record them again with %s%s",
			path,
			matchError,
			recorder,
			oursUnanswered(parse, inputs, answers.Answers),
		)
	}
	aligned := make([]parseAnswer, len(entries))
	for position, index := range indexes {
		aligned[position] = answers.Answers[index]
	}
	return answers.Source + ", recorded " + answers.Recorded, aligned
}

// oursUnanswered is Go's answer for each input no answer is recorded under the name of, parsed with parse, so the
// red for an answer deleted, or an input added, shows our side whole beside the answer that is not there.
func oursUnanswered(parse func(string) (*estree.Node, error), inputs []parseInput, answers []parseAnswer) string {
	answered := make(map[string]bool, len(answers))
	for _, answer := range answers {
		answered[answer.Name] = true
	}
	var account strings.Builder
	for _, input := range inputs {
		if answered[input.Name] {
			continue
		}
		got, gotError := dumpParseWith(parse, input.Text)
		if gotError != nil {
			fmt.Fprintf(&account, "\n%s has no recorded answer, and Go refuses it with the error\n%s", input.Name,
				oracle_testing.TreeText(gotError))
			continue
		}
		fmt.Fprintf(&account, "\n%s has no recorded answer, and Go parses it to\n%s", input.Name,
			oracle_testing.TreeText(got))
	}
	return account.String()
}

// inputEntries is each input of an inputs file as recorded.Match pairs it, by name alone: its answer keeps no
// copy of the text, or of its Digest, since the inputs file holds the text, so an edited input reads as a
// difference from the answer recorded for the text it had, and is recorded again.
func inputEntries(inputs []parseInput) []recorded.Entry {
	entries := make([]recorded.Entry, len(inputs))
	for index, input := range inputs {
		entries[index] = recorded.Entry{Name: input.Name}
	}
	return entries
}

// parseVerdict is how one comparison came out.
type parseVerdict int

const (
	verdictIdentical parseVerdict = iota
	verdictRefusedByBoth
	verdictDifferent
)

// describeAnswer is a recorded answer as a failure message shows it.
func describeAnswer(answer parseAnswer) string {
	if answer.refused() {
		return "it refuses it with the error\n" + oracle_testing.TreeText(answer.Error)
	}
	return "it parses it to the tree\n" + oracle_testing.TreeText(answer.Root)
}

// compareParse parses text with parse and compares it with the library's recorded answer: Go's tree or
// refusal, as oracle_testing.TreeText writes it, must be the library's, so the same tree, field for field and
// in creation order, or the same refusal. It returns Go's dump, the tree or the error, so a caller can read
// what was compared. A difference shows the library's side beside Go's through differential.Beside, one value a
// line, so its first line apart is the node that moved; library names the library in it.
func compareParse(
	parse func(string) (*estree.Node, error),
	text string,
	want parseAnswer,
	library string,
) (parseVerdict, json_value.Value, string) {
	got, gotError := dumpParseWith(parse, text)
	switch {
	case want.refused() && gotError != nil:
		wantText, gotText := oracle_testing.TreeText(want.Error), oracle_testing.TreeText(gotError)
		if gotText != wantText {
			return verdictDifferent, gotError, fmt.Sprintf(
				"both refuse, differently: %s's error (want) and Go's (got) part at %s",
				library,
				differential.Beside(library+"'s", wantText, "Go's", gotText),
			)
		}
		return verdictRefusedByBoth, gotError, ""
	case want.refused():
		return verdictDifferent, got, fmt.Sprintf(
			"%s refuses it with the error\n%s\nand Go parsed it to\n%s",
			library,
			oracle_testing.TreeText(want.Error),
			oracle_testing.TreeText(got),
		)
	case gotError != nil:
		return verdictDifferent, gotError, fmt.Sprintf(
			"Go refused it with the error\n%s\nand %s parses it to\n%s",
			oracle_testing.TreeText(gotError),
			library,
			oracle_testing.TreeText(want.Root),
		)
	}
	wantText, gotText := oracle_testing.TreeText(want.Root), oracle_testing.TreeText(got)
	if gotText != wantText {
		return verdictDifferent, got, fmt.Sprintf(
			"%s's tree (want) and Go's (got) part at %s",
			library,
			differential.Beside(library+"'s", wantText, "Go's", gotText),
		)
	}
	return verdictIdentical, got, ""
}

// TestParseAgreesWithPostcss is the parser's acceptance test: for every input in
// testdata/postcss/parse_inputs.json, the Go tree must equal postcss's, field for field and in creation
// order, and a refusal must be a refusal on both sides with the same CssSyntaxError.
//
// postcss's answers are recorded, so the test runs no node and reads nothing outside this package. They are
// postcss 8.5.16's, the version the Prettier fork pins, called the way Prettier's parser-postcss.js calls
// it, postcssParse.default(text, { map: false }). Every node dumps its type, every own enumerable field but
// parent (source without input) with sorted keys, plus "keys", the field order Object.keys gives, so
// creation order is compared too. Offsets are UTF-16 there; the Go side converts. A refusal dumps the
// CssSyntaxError's name, reason, positions and input offsets. parse_answers.json keeps each dump as
// oracle_testing.Tree writes it, keys sorted, on its answer's one line, by its input's name. They were kept as
// fingerprints for a while (#mjecaaw), and each was written back (#fje72wc) from the answers as recorded, only
// where its fingerprint was the one kept.
//
// The inputs were 140, 113,164 bytes with their answers. They were cut (#mvc27qm) to the 41 that catch mutants
// planted in the tokenizers, the parsers and the offsets, 64 of them, each a flipped condition, an off-by-one, a
// dropped case or a lost position behind a switch, every one run against every row; 20 of them aim at the
// refusals, each place a CssSyntaxError is thrown and the reason, line, column and offsets it carries. For each
// mutant this test or TestParseNeverPanics caught, the set keeps two inputs that catch it where there were two,
// its first input, and the inputs whose lines end the two files, so the cut deletes whole lines. After the cut
// every mutant fails exactly the tests it failed before.
//
// To add or change an input, edit parse_inputs.json and record the answers again with record-postcss.mjs,
// attached to #yah3d69, its usage in its header: it reads the inputs, runs postcss from the fork's
// node_modules under a sandbox with no network, and prints the answers, which are then written as
// parse_answers.json holds them. An input with no answer, or an answer with no input, fails here (see
// package recorded).
func TestParseAgreesWithPostcss(test *testing.T) {
	test.Parallel()
	inputs := readParseInputs(test, filepath.Join(postcssDirectory, "parse_inputs.json"))
	source, answers := readParseAnswers(
		test,
		filepath.Join(postcssDirectory, "parse_answers.json"),
		"record-postcss.mjs, attached to #yah3d69",
		inputs,
		inputEntries(inputs),
		Parse,
	)
	counts := map[parseVerdict]int{}
	for position, input := range inputs {
		want := answers[position]
		if input.Malformed != want.refused() {
			counts[verdictDifferent]++
			test.Errorf("%s: the input says malformed=%v and postcss says %s", input.Name, input.Malformed,
				describeAnswer(want))
			continue
		}
		verdict, _, difference := compareParse(Parse, input.Text, want, "postcss")
		counts[verdict]++
		if verdict == verdictDifferent && counts[verdictDifferent] <= 20 {
			test.Errorf("%s: %s", input.Name, difference)
		}
	}
	test.Logf(
		"%d compared against %s: %d identical, %d refused by both with the same error, %d different",
		len(inputs),
		source,
		counts[verdictIdentical],
		counts[verdictRefusedByBoth],
		counts[verdictDifferent],
	)
}

// dumpParseWith parses one text with parse, Parse or ParseScss, and renders it the way the recorders dump
// the library's answer, as JSON values: the tree, or a non-nil error dump.
func dumpParseWith(parse func(string) (*estree.Node, error), text string) (json_value.Value, json_value.Value) {
	offsets := utf16OffsetsOf(stripByteOrderMark(text))
	root, parseError := parse(text)
	if parseError != nil {
		var syntaxError *CssSyntaxError
		if !errors.As(parseError, &syntaxError) {
			return nil, json_value.Object{"notCssSyntaxError": json_value.String(parseError.Error())}
		}
		dumped := json_value.Object{
			"name":   jsonString(syntaxError.Name()),
			"reason": jsonString(syntaxError.Reason),
			"line":   jsonInteger(syntaxError.Line),
			"column": jsonInteger(syntaxError.Column),
			"offset": jsonInteger(offsets(syntaxError.Offset)),
		}
		if syntaxError.HasEnd {
			dumped["endLine"] = jsonInteger(syntaxError.EndLine)
			dumped["endColumn"] = jsonInteger(syntaxError.EndColumn)
			dumped["endOffset"] = jsonInteger(offsets(syntaxError.EndOffset))
		}
		return nil, dumped
	}
	return dumpParseValue(root, offsets), nil
}

// jsonString is text as it reads back from JSON: encoding/json writes each byte that is not UTF-8 as
// U+FFFD, and converting to runes and back does the same, so a string compares as the trip through JSON
// the oracle's tree takes would leave it.
func jsonString(text string) json_value.String {
	return json_value.String(string([]rune(text)))
}

// jsonInteger is an int as a JSON number.
func jsonInteger(number int) json_value.Number {
	return json_value.Number(strconv.Itoa(number))
}

// dumpParseValue is one of a node's properties as the JSON value the oracle script prints for it, with
// every offset converted to UTF-16.
func dumpParseValue(value estree.Value, offsets func(int) int) json_value.Value {
	switch typed := value.(type) {
	case nil:
		return json_value.String("<undefined>")
	case *estree.Node:
		result := json_value.Object{"type": jsonString(typed.Type())}
		keys := json_value.Array{}
		for _, key := range typed.Keys() {
			keys = append(keys, jsonString(key))
			result[key] = dumpParseValue(typed.Get(key), offsets)
		}
		result["keys"] = keys
		if source, isMap := typed.Get("source").(estree.Record); isMap {
			start, _ := source["start"].(estree.Record)
			end, hasEnd := source["end"].(estree.Record)
			wantRange := [2]int{0, 0}
			if start != nil && hasEnd {
				startOffset, startIsInt := start["offset"].(estree.Integer)
				endOffset, endIsInt := end["offset"].(estree.Integer)
				if !startIsInt || !endIsInt {
					result["range"] = jsonString(fmt.Sprintf(
						"source offsets %#v and %#v are not both ints",
						start["offset"],
						end["offset"],
					))
					return result
				}
				wantRange = [2]int{int(startOffset), int(endOffset)}
			}
			if typed.Range != wantRange {
				result["range"] = jsonString(fmt.Sprintf("Range %v is not source's %v", typed.Range, wantRange))
			}
		}
		return result
	case estree.Nodes:
		if typed == nil {
			return json_value.String("a nil list, which no postcss field holds")
		}
		result := make(json_value.Array, len(typed))
		for index, child := range typed {
			result[index] = dumpParseValue(child, offsets)
		}
		return result
	case estree.Record:
		result := json_value.Object{}
		for key, each := range typed {
			if key == "offset" {
				if offset, isInt := each.(estree.Integer); isInt {
					result[key] = jsonInteger(offsets(int(offset)))
					continue
				}
			}
			result[key] = dumpParseValue(each, offsets)
		}
		return result
	case estree.String:
		return jsonString(string(typed))
	case estree.Boolean:
		return json_value.Boolean(typed)
	case estree.Integer:
		return jsonInteger(int(typed))
	default:
		return json_value.String(fmt.Sprintf("an unexpected %T", typed))
	}
}

// stripByteOrderMark drops what Input drops, so offsets convert against the text postcss parsed.
func stripByteOrderMark(text string) string {
	if strings.HasPrefix(text, "\xef\xbb\xbf") || strings.HasPrefix(text, "\xef\xbf\xbe") {
		return text[3:]
	}
	return text
}

// utf16OffsetsOf converts a byte offset into the text to its UTF-16 index, an offset past the end
// keeping its distance past the end.
func utf16OffsetsOf(text string) func(int) int {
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
		if character > 0xFFFF {
			index += 2
		} else {
			index++
		}
	}
	offsets[len(text)] = index
	return func(offset int) int {
		if offset > len(text) {
			return index + offset - len(text)
		}
		if offset < 0 {
			return offset
		}
		return offsets[offset]
	}
}
