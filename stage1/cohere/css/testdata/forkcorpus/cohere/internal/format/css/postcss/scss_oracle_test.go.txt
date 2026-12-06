package postcss

import (
	"os"
	"path/filepath"
	"testing"
	"unicode/utf8"

	"github.com/system-inc/cohere/internal/json_value"
	"github.com/system-inc/cohere/internal/testing/recorded"
)

// postcssScssDirectory holds TestParseScssAgreesWithPostcssScss's inputs and postcss-scss's recorded
// answers for them and for the vendored scss fixtures named in vendoredKeptFixtures.
var postcssScssDirectory = filepath.Join("testdata", "postcss_scss")

// vendoredScssDirectory is Prettier's own scss fixtures, vendored for the css package's tests.
var vendoredScssDirectory = filepath.Join("..", "testdata", "prettier", "scss")

// vendoredKeptFixtures are the fixtures of vendoredScssDirectory whose answers vendored_answers.json keeps, by
// their paths there. The set held all 90 until mutants planted in the parser (#e0jhdz3) showed which of them
// catch, in this test, what the inline inputs miss: each answer is a whole file's tree, so the set keeps the
// fewest files that still catch every such mutant, one each, and the corpus itself stays whole.
var vendoredKeptFixtures = []string{
	// An at-rule whose name is followed by a `//` comment, which is its afterName and not its params.
	"comments/at-rule.scss",
	// A comment right after a word, between a property and its colon: `prop/* block */:`.
	"comments/between-decl.scss",
	// A pseudo-element after a colon (`a::AFTER`, `::-WEBKIT-PROGRESS-BAR`) and a pseudo-class made of
	// interpolation (`:#{$Keep}`), each a rule and not a nested property.
	"case/case.scss",
	// A url() holding parentheses of its own, inside interpolation.
	"interpolation/3943.scss",
	// An underscore hack (`_:_`) and a `progid:` value, whose colon is not the declaration's.
	"math/3945.scss",
	// An at-rule the file ends inside: in `ur\n  l(//fonts...)` the parenthesis is not a url's, so its `//` opens
	// a comment that runs to the end, and the at-rule never meets its semicolon.
	"no-semicolon/url.scss",
	// Custom properties holding braces and ending in a space.
	"variables/postcss-8-improment.scss",
	// Front matter, which postcss-scss refuses: the set's one refusal, kept beside the fewest files as a case
	// of its own.
	"yaml/yaml.scss",
}

// TestParseScssAgreesWithPostcssScss is the scss parser's acceptance test, TestParseAgreesWithPostcss's
// twin: every inline input in parse_inputs.json, and every fixture Prettier tests itself with (vendored in
// ../testdata/prettier/scss) named in vendoredKeptFixtures, must parse to postcss-scss's tree or be refused by
// both with the same error.
//
// postcss-scss's answers are recorded, so the test runs no node and reads nothing outside this repository.
// They are postcss-scss 4.0.9's, the version the Prettier fork pins, called as Prettier's parseScss calls
// it, scssParse(text, { map: false }), dumped as TestParseAgreesWithPostcss's are. A refusal that is not a
// CssSyntaxError (postcss-scss's TypeError) dumps as notCssSyntaxError, "name: message". The answers keep
// each dump as oracle_testing.Tree writes it, on its answer's one line, and an answer for a vendored file
// carries the file's SHA-256, so a changed file fails until it is recorded again. The features postcss-scss
// adds are counted in Go's trees and refusals, each once it matched postcss-scss's, so they are counted in
// what was compared and agreed.
//
// The vendored answers were every one of Prettier's 90 scss fixtures, 396,995 bytes. They were cut (#e0jhdz3)
// to the files that catch mutants planted in the tokenizers, the parsers and the offsets, 44 of them, each a
// flipped condition, an off-by-one, a dropped case or a lost position behind a switch, every one run against
// every row of the three sets. Eleven failed this test only through the vendored files; the set keeps the
// fewest files that still catch each of them, one a mutant, since a file's answer is its whole tree and two
// a mutant would hold far more than the guard's 51,200 bytes, and after the cut every mutant fails exactly
// the tests it failed before.
//
// The inline inputs were 123, 121,032 bytes with their answers. The same 44 mutants, and 20 more aimed at the
// refusals, cut them (#mvc27qm) to 29: for each mutant this test or TestParseScssNeverPanics caught through
// them, two inputs that catch it where there were two, the set's first input, the inputs whose lines end the two
// files, so the cut deletes whole lines, and one input for each feature below that only it held
// (raws.params.scss, TypeError refusal). After the cut every mutant fails exactly the tests it failed before.
//
// To add or change an input, or after a kept fixture changes, record the answers again with
// record-postcss-scss.mjs, attached to #yah3d69, its usage in its header.
func TestParseScssAgreesWithPostcssScss(test *testing.T) {
	test.Parallel()
	const recorder = "record-postcss-scss.mjs, attached to #yah3d69"
	inputs := readParseInputs(test, filepath.Join(postcssScssDirectory, "parse_inputs.json"))
	source, answers := readParseAnswers(
		test,
		filepath.Join(postcssScssDirectory, "parse_answers.json"),
		recorder,
		inputs,
		inputEntries(inputs),
		ParseScss,
	)

	vendored := make([]parseInput, len(vendoredKeptFixtures))
	vendoredEntries := make([]recorded.Entry, len(vendoredKeptFixtures))
	for index, name := range vendoredKeptFixtures {
		contents, readError := os.ReadFile(filepath.Join(vendoredScssDirectory, filepath.FromSlash(name)))
		if readError != nil {
			test.Fatal(readError)
		}
		if !utf8.Valid(contents) {
			test.Fatalf("%s is not UTF-8, which postcss-scss's answers cannot be compared with", name)
		}
		vendored[index] = parseInput{Name: name, Text: string(contents)}
		vendoredEntries[index] = recorded.Entry{Name: name, Input: recorded.Digest(contents)}
	}
	_, vendoredAnswers := readParseAnswers(
		test,
		filepath.Join(postcssScssDirectory, "vendored_answers.json"),
		recorder,
		vendored,
		vendoredEntries,
		ParseScss,
	)

	counts := map[parseVerdict]int{}
	// What postcss-scss adds must be in the trees compared, or agreement says nothing about it. The features
	// are counted in Go's dump once it matched postcss-scss's, which makes it the same tree or the same
	// refusal, so only what both sides hold is counted.
	features := map[string]int{}
	compare := func(input parseInput, want parseAnswer, holdToMalformed bool) {
		if holdToMalformed && input.Malformed != want.refused() {
			counts[verdictDifferent]++
			test.Errorf("%s: the input says malformed=%v and postcss-scss says %s", input.Name, input.Malformed,
				describeAnswer(want))
			return
		}
		verdict, dumped, difference := compareParse(ParseScss, input.Text, want, "postcss-scss")
		counts[verdict]++
		switch verdict {
		case verdictIdentical:
			countScssFeatures(dumped, features)
		case verdictRefusedByBoth:
			// A refusal that is not a CssSyntaxError dumps its message as a string under notCssSyntaxError.
			if object, isObject := dumped.(json_value.Object); isObject {
				if _, present := object["notCssSyntaxError"]; present {
					features["TypeError refusal"]++
				}
			}
		case verdictDifferent:
			if counts[verdictDifferent] <= 20 {
				test.Errorf("%s: %s", input.Name, difference)
			}
		}
	}
	for position, input := range inputs {
		compare(input, answers[position], true)
	}
	for position, input := range vendored {
		compare(input, vendoredAnswers[position], false)
	}
	test.Logf(
		"%d compared (%d vendored .scss files, %d inputs) against %s: %d identical, %d refused by both with "+
			"the same error, %d different",
		len(vendored)+len(inputs),
		len(vendored),
		len(inputs),
		source,
		counts[verdictIdentical],
		counts[verdictRefusedByBoth],
		counts[verdictDifferent],
	)

	test.Logf("postcss-scss features compared: %v", features)
	for _, feature := range []string{
		"inline comment",
		"inline comment raws.text",
		"nested declaration",
		"raws.selector.scss",
		"raws.value.scss",
		"raws.params.scss",
		"TypeError refusal",
	} {
		if features[feature] == 0 {
			test.Errorf("no input exercises %s", feature)
		}
	}
}

// countScssFeatures counts, in a dumped tree, the nodes and raws only postcss-scss makes.
//
// Mutates: features the walk adds every feature it finds to the count, so one map gathers a whole corpus.
func countScssFeatures(value json_value.Value, features map[string]int) {
	switch typed := value.(type) {
	case json_value.Array:
		for _, each := range typed {
			countScssFeatures(each, features)
		}
	case json_value.Object:
		raws, _ := typed["raws"].(json_value.Object)
		if typed["type"] == json_value.String("comment") && raws["inline"] == json_value.Boolean(true) {
			features["inline comment"]++
			if _, hasText := raws["text"]; hasText {
				features["inline comment raws.text"]++
			}
		}
		if typed["type"] == json_value.String("decl") && typed["isNested"] == json_value.Boolean(true) {
			features["nested declaration"]++
		}
		for _, field := range []string{"selector", "value", "params"} {
			if raw, isMap := raws[field].(json_value.Object); isMap {
				if _, hasScss := raw["scss"]; hasScss {
					features["raws."+field+".scss"]++
				}
			}
		}
		countScssFeatures(typed["nodes"], features)
	case json_value.Boolean, json_value.Null, json_value.Number, json_value.String:
		// Only an object or an array holds a node or raws, so a JSON scalar has no feature to count.
	}
}
