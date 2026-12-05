package selector

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/cohere/internal/format/differential"
	"github.com/system-inc/cohere/internal/format/estree"
	"github.com/system-inc/cohere/internal/format/oracle_testing"
	"github.com/system-inc/cohere/internal/json_value"
	"github.com/system-inc/cohere/internal/testing/recorded"
)

// libraryDirectory holds the comparisons' inputs and postcss-selector-parser's recorded answers.
var libraryDirectory = filepath.Join("testdata", "postcss_selector_parser")

// recorder names the script that records every answer here, for the message that asks for it again.
const recorder = "record-postcss-selector-parser.mjs, attached to #yah3d69"

// selectorInput is one selector to compare: its name, its text, and malformed, which says the library
// refuses it, so a recording that refuses a valid fixture, or accepts a malformed one, fails the test
// rather than quietly agreeing. The random and vendored inputs carry no malformed; they are held to nothing
// but agreement.
type selectorInput struct {
	Name      string `json:"name"`
	Text      string `json:"text"`
	Malformed bool   `json:"malformed"`
}

// selectorInputs is an inputs file, parse_inputs.json.
type selectorInputs struct {
	About  string          `json:"about"`
	Inputs []selectorInput `json:"inputs"`
}

// selectorAnswer is the library's answer for one input, with what it was recorded for: the input's name,
// and its text where no inputs file holds it (see inlineEntries). Ast is the tree, as oracle_testing.Tree writes
// it with every sourceIndex in bytes, on its answer's one line, and Error the message it refused with. The
// recorder printed sourceIndex in UTF-16; it was converted to the byte offset Parse promises (the start of the
// character the index falls in, the middle of a surrogate pair included, which splitWord can produce, and past
// the end by the same distance), by code written apart from Parse's conversion so that a bug there cannot hide
// here. The answers can never be recorded again, so a mismatch is a regression of ours, and the failure shows
// the library's side beside Go's, so a person sees what moved. They were kept as fingerprints for a while
// (#mjecaaw), and each was written back (#fje72wc) from the answers as recorded, converted again, only where
// its fingerprint was the one kept.
type selectorAnswer struct {
	recorded.RecordedFor
	Ast   json.RawMessage `json:"ast,omitempty"`
	Error string          `json:"error,omitempty"`
}

// readSelectorAnswers reads the answers file at path and returns its answers paired with entries, entry by
// entry, and the answers' source. An entry with no answer, or one recorded for another text, fails the test,
// showing Go's answer for each of inputs no answer is recorded under the name of.
func readSelectorAnswers[Answer interface{ Entry() recorded.Entry }](
	test *testing.T,
	path string,
	inputs []selectorInput,
	entries []recorded.Entry,
) ([]Answer, string) {
	test.Helper()
	file, readAnswersError := recorded.ReadJson[recorded.Answers[Answer]](path)
	if readAnswersError != nil {
		test.Fatal(readAnswersError)
	}
	answerEntries := make([]recorded.Entry, len(file.Answers))
	for index, answer := range file.Answers {
		answerEntries[index] = answer.Entry()
	}
	indexes, matchError := recorded.Match(entries, answerEntries)
	if matchError != nil {
		test.Fatalf(
			"%s: %v: record them again with %s%s",
			path,
			matchError,
			recorder,
			oursUnanswered(inputs, answerEntries),
		)
	}
	paired := make([]Answer, len(indexes))
	for position, index := range indexes {
		paired[position] = file.Answers[index]
	}
	return paired, file.Source + ", recorded " + file.Recorded
}

// oursUnanswered is Go's answer for each of inputs no answer is recorded under the name of, so the red for an
// answer deleted, or an input added, shows our side whole beside the answer that is not there.
func oursUnanswered(inputs []selectorInput, answerEntries []recorded.Entry) string {
	answered := make(map[string]bool, len(answerEntries))
	for _, entry := range answerEntries {
		answered[entry.Name] = true
	}
	var account strings.Builder
	for _, input := range inputs {
		if answered[input.Name] {
			continue
		}
		got, dumpSelectorError := dumpSelector(input.Text)
		if dumpSelectorError != nil {
			fmt.Fprintf(&account, "\n%s (%q) has no recorded answer, and Go refuses it: %v", input.Name, input.Text,
				dumpSelectorError)
			continue
		}
		fmt.Fprintf(&account, "\n%s (%q) has no recorded answer, and Go parses it to\n%s", input.Name, input.Text,
			oracle_testing.TreeText(got))
	}
	return account.String()
}

// inlineEntries are parse_inputs.json's inputs as recorded.Match pairs them, by name alone: their answers
// keep no copy of the text, which parse_inputs.json holds, so an edited input reads as a difference from
// the answer recorded for the text it had, and is recorded again.
func inlineEntries(inputs []selectorInput) []recorded.Entry {
	entries := make([]recorded.Entry, len(inputs))
	for index, input := range inputs {
		entries[index] = recorded.Entry{Name: input.Name}
	}
	return entries
}

// selectorEntries are inputs as recorded.Match pairs them, by name and text.
func selectorEntries(inputs []selectorInput) []recorded.Entry {
	entries := make([]recorded.Entry, len(inputs))
	for index, input := range inputs {
		entries[index] = recorded.Entry{Name: input.Name, Input: input.Text}
	}
	return entries
}

// compareSelector parses text and compares it with the library's answer, its tree, wantAst, or its refusal,
// wantError: Go's tree, as oracle_testing.TreeText writes it, must be the library's, so the same tree, property
// for property with sourceIndex in bytes, or Go's message the library's, so the same refusal. It says whether
// the library refused, Go's message when Go refused, and any difference, which shows the library's side
// beside Go's through differential.Beside, a tree one value a line, so its first line apart is the node that
// moved.
func compareSelector(text string, wantAst json.RawMessage, wantError string) (bool, string, string) {
	got, dumpSelectorError := dumpSelector(text)
	switch {
	case wantError != "" && dumpSelectorError != nil:
		if gotMessage := dumpSelectorError.Error(); gotMessage != wantError {
			return true, gotMessage, fmt.Sprintf(
				"both refuse, differently: the library's message (want) and Go's (got) part at %s",
				differential.Beside("the library's", wantError, "Go's", gotMessage),
			)
		}
		return true, dumpSelectorError.Error(), ""
	case wantError != "":
		return true, "", fmt.Sprintf(
			"the library refuses it with the message %q and Go parsed it to\n%s",
			wantError,
			oracle_testing.TreeText(got),
		)
	case dumpSelectorError != nil:
		return false, dumpSelectorError.Error(), fmt.Sprintf(
			"Go refused it, %v, and the library parses it to\n%s",
			dumpSelectorError,
			oracle_testing.TreeText(wantAst),
		)
	}
	wantText, gotText := oracle_testing.TreeText(wantAst), oracle_testing.TreeText(got)
	if gotText != wantText {
		return false, "", fmt.Sprintf(
			"the library's tree (want) and Go's (got) part at %s",
			differential.Beside("the library's", wantText, "Go's", gotText),
		)
	}
	return false, "", ""
}

// describeSelectorAnswer is a recorded answer as a failure message shows it.
func describeSelectorAnswer(answer selectorAnswer) string {
	if answer.Error != "" {
		return "it refuses it with the message " + answer.Error
	}
	return "it parses it to the tree\n" + oracle_testing.TreeText(answer.Ast)
}

// vendoredKeptSelectors are the selectors of Prettier's own css fixtures, vendored in ../testdata/prettier/css,
// whose answers vendored_answers.json keeps, each named by its fixture's path and its place among the selectors
// the recorder found there (a selector an earlier fixture gave left out). The text is its answer's own, so a row
// stands without its fixture. The set held every selector of all 157 fixtures until mutants planted in the
// parser (#e0jhdz3) showed which of them catch what the inline and random inputs miss: these do, two rows for
// each such mutant where the fixtures held two, and the set's first, its plainest case.
var vendoredKeptSelectors = []selectorInput{
	// The set's first row, its plainest case.
	{Name: "atrule/at-root.css#0", Text: ".parent"},
	// A nesting glued to the word after it, a BEM suffix.
	{Name: "postcss-plugins/postcss-nested.css#1", Text: "&_title"},
	{Name: "stylefmt-repo/nested-indention/nested-indention.css#0", Text: "&__row"},
	// A combinator that ends the selector, and a run of three combinator characters.
	{Name: "selector-list/selectors.css#21", Text: ".parent>"},
	{Name: "selector-list/selectors.css#66", Text: ".parent>>>.child"},
	{Name: "selector-list/selectors.css#69", Text: ".parent>>>"},
	// A backslash escaping a parenthesis.
	{Name: "character-escaping/character_escaping.css#10", Text: "#\\3A \\)"},
	{Name: "character-escaping/character_escaping.css#11", Text: "#\\3A \\`\\("},
	// A backslash escaping a combinator character.
	{Name: "character-escaping/character_escaping.css#14", Text: "#\\<p\\>"},
	{Name: "character-escaping/character_escaping.css#33", Text: "#f\\~o\\~o"},
	// A backslash escaping a hash, which splitWord still splits an id at.
	{Name: "character-escaping/character_escaping.css#17", Text: "#\\#"},
	{Name: "character-escaping/character_escaping.css#20", Text: "#\\#fake-id"},
	// A backslash escaping a quote, the only row of its kind.
	{Name: "character-escaping/character_escaping.css#32", Text: "#f\\'o\\'o"},
	// A nesting right after a pseudo's closing parenthesis, the only row of its kind.
	{Name: "modules/modules.css#1", Text: ":global(h1)&"},
	// A slash inside a word, not opening a comment, the only row of its kind.
	{Name: "combinator/combinator.css#0", Text: "-Option/root .public/section ~ .public/section:before"},
}

// TestParseAgreesWithPostcssSelectorParser is the parser's acceptance test: for every inline input in
// parse_inputs.json, and every selector of Prettier's own css fixtures kept in vendoredKeptSelectors, the Go
// tree must equal postcss-selector-parser 2.2.3's, property for property, and a refusal must be a refusal on
// both sides with the same message.
//
// The library's answers are recorded, so the test runs no node and reads nothing outside this repository.
// They are postcss-selector-parser 2.2.3's, the version the Prettier fork pins, called the way Prettier's
// parse-selector.js calls it. Every own key but parent dumps, sorted, "<undefined>" against absent. The answers
// keep each tree and each message (see selectorAnswer), parse_answers.json for the inline inputs and
// vendored_answers.json for the vendored selectors, each with its selector's text.
//
// The vendored answers were every selector the recorder found in the 157 fixtures, 497 of them, 373,115 bytes.
// They were cut (#e0jhdz3) to the 15 that catch mutants planted in the tokenizer, the parser and the offsets, 44
// of them, each a flipped condition, an off-by-one, a dropped case or a lost position behind a switch, every one
// run against every row of the three sets. Where a mutant was caught here and not by an inline input, the set
// keeps two rows that catch it where it had two, and its first row, and after the cut every mutant fails
// exactly the tests it failed before. So the rows are the behaviors they catch, not every selector the fixtures
// hold.
//
// The inline inputs were then cut (#mvc27qm) from 163 to 51 by the same 44 mutants and 16 more planted where the
// tokenizer and the parser throw, each a refusal dropped, its message changed or another throw in its place: for
// each mutant they caught, two rows that catch it where the whole set had two, and their first row. The malformed
// rows the refusal mutants catch hold the check that the library refuses what an input calls malformed, and
// nothing else. After the cut every mutant fails exactly the tests it failed before.
//
// To add or change an input, record the answers again with record-postcss-selector-parser.mjs, attached to
// #yah3d69, its usage in its header, writing them as the answers files hold them.
func TestParseAgreesWithPostcssSelectorParser(test *testing.T) {
	test.Parallel()
	inputs, readInputsError := recorded.ReadJson[selectorInputs](filepath.Join(libraryDirectory, "parse_inputs.json"))
	if readInputsError != nil {
		test.Fatal(readInputsError)
	}
	if len(inputs.Inputs) == 0 {
		test.Fatal("parse_inputs.json holds no inputs")
	}
	answers, source := readSelectorAnswers[selectorAnswer](
		test,
		filepath.Join(libraryDirectory, "parse_answers.json"),
		inputs.Inputs,
		inlineEntries(inputs.Inputs),
	)
	vendoredAnswers, _ := readSelectorAnswers[selectorAnswer](
		test,
		filepath.Join(libraryDirectory, "vendored_answers.json"),
		vendoredKeptSelectors,
		selectorEntries(vendoredKeptSelectors),
	)

	identical, refusedByBoth, different := 0, 0, 0
	fail := func(format string, arguments ...any) {
		different++
		if different <= 20 {
			test.Errorf(format, arguments...)
		}
	}
	tally := func(name string, text string, wantAst json.RawMessage, wantError string) {
		refused, _, difference := compareSelector(text, wantAst, wantError)
		switch {
		case difference != "":
			fail("%s %q: %s", name, text, difference)
		case refused:
			refusedByBoth++
		default:
			identical++
		}
	}
	for position, input := range inputs.Inputs {
		want := answers[position]
		if input.Malformed != (want.Error != "") {
			fail("%s: the input says malformed=%v and the library says %s", input.Name, input.Malformed,
				describeSelectorAnswer(want))
			continue
		}
		tally(input.Name, input.Text, want.Ast, want.Error)
	}
	for position, input := range vendoredKeptSelectors {
		tally(input.Name, input.Text, vendoredAnswers[position].Ast, vendoredAnswers[position].Error)
	}
	test.Logf(
		"%d inputs and %d vendored selectors against %s: %d identical, %d refused by both with the same message, "+
			"%d different",
		len(inputs.Inputs),
		len(vendoredKeptSelectors),
		source,
		identical,
		refusedByBoth,
		different,
	)
}

// randomSelectorPieces are the fragments randomSelectors strings together: every character the tokenizer
// and parser branch on, plus words, escapes and non-ASCII text.
var randomSelectorPieces = []string{
	"a", "b", "div", "i", "n", "1", "-", "_", ".", "#", ":", "::", "(", ")", "[", "]", "=", "~=", "|=",
	"^=", "$=", "*=", "|", "*", "&", ",", " ", "  ", "\n", "\t", "\f", "\r\n", ">", "+", "~", "\\", "\\:",
	"\\ ", "'", "\"", "'x'", "\"y z\"", "/*", "*/", "/* c */", "/", "@", "@m", ";", "{", "}", "#{", "!", "%",
	"\xc3\xa9", "\xf0\x9f\x98\x80", "\xc2\xa0", ":not(", ":is(", ":nth-child(", " of ", "2n+1",
}

// randomSelectorsDrawn is how many random selectors randomSelectors draws, the first tenth of the 20,000 the
// old live test ran, which the answers were recorded for: drawing them all keeps every selector's name, its
// place among them, whichever of them the test compares.
const randomSelectorsDrawn = 2000

// randomSelectorCount is how many of the drawn selectors, from the first, the test compares. It compared all
// 2,000 until mutants planted in the tokenizer, the parser and the offsets (#1mcvp3r) found every catch the
// 2,000 made, but for the far ones kept in randomKeptSelectors, within the first 193; 250 leave a margin.
const randomSelectorCount = 250

// randomKeptSelectors are the selectors past randomSelectorCount the test compares as well, by name: the
// first of the 2,000 to catch a mutant the first 250 miss. Selector 289 caught an index past the end of the
// text clamped to its end; 487, a backslash escaping a form feed, which no other row of the package caught;
// 824, a comment's last line one column off; 1238, a parenthesis after a tag left out of its value.
var randomKeptSelectors = []int{289, 487, 824, 1238}

// randomSelectorsLeftOut are the places, counted from 0 among the distinct selectors randomSelectors draws,
// of the 33 the old live test left out because Go refuses them with ErrLoopsForever and the library never
// returns on them. That test found them by parsing each; they are named here so the inputs stay where the
// answers were recorded for them whatever the parser does, and the test holds Go to ErrLoopsForever on them.
var randomSelectorsLeftOut = []int{
	183, 214, 248, 313, 362, 514, 554, 641, 659, 736, 837, 880, 990, 1002, 1089, 1128, 1132, 1149, 1160, 1233,
	1261, 1319, 1398, 1427, 1455, 1469, 1585, 1615, 1773, 1947, 1973, 1991, 1995,
}

// randomSelectors are TestParseAgreesOnRandomSelectors' inputs, drawn as the old live test drew them, from
// its generator at its fixed seed, rand.NewPCG(2, 3): 1 to 10 of randomSelectorPieces strung together, each
// selector drawn before left out, and the first randomSelectorsDrawn that remain, named by their place
// among them. math/rand/v2 pins the streams of a Rand over a seeded PCG in its own regression test, so every
// Go release draws the same. It returns the inputs the test compares, the first randomSelectorCount and
// randomKeptSelectors, and the selectors left out at randomSelectorsLeftOut.
func randomSelectors() ([]selectorInput, []string) {
	random := rand.New(rand.NewPCG(2, 3))
	leftOutPlaces := map[int]bool{}
	for _, place := range randomSelectorsLeftOut {
		leftOutPlaces[place] = true
	}
	seen := map[string]bool{}
	var inputs []selectorInput
	var leftOut []string
	drawn := 0
	for drawn < randomSelectorsDrawn {
		var text strings.Builder
		for range 1 + random.IntN(10) {
			text.WriteString(randomSelectorPieces[random.IntN(len(randomSelectorPieces))])
		}
		if seen[text.String()] {
			continue
		}
		place := len(seen)
		seen[text.String()] = true
		if leftOutPlaces[place] {
			leftOut = append(leftOut, text.String())
			continue
		}
		if drawn < randomSelectorCount || slices.Contains(randomKeptSelectors, drawn) {
			inputs = append(inputs, selectorInput{Name: strconv.Itoa(drawn), Text: text.String()})
		}
		drawn++
	}
	return inputs, leftOut
}

// TestParseAgreesOnRandomSelectors holds the parser to the library on random selectors, most of them
// malformed in some way: the same tree or the same error on each. They are the old live test's, drawn again
// by randomSelectors from its generator at its fixed seed (the generator is attached to #yah3d69 as
// generate-random-selectors.go too). A selector Go refuses with ErrLoopsForever was left out, since the
// library never returns on it, and each left out must still be refused so.
//
// The answers are recorded in random_answers.json, as TestParseAgreesWithPostcssSelectorParser's are,
// each with its selector's text, so a draw that moves fails as answers recorded for other texts.
func TestParseAgreesOnRandomSelectors(test *testing.T) {
	test.Parallel()
	inputs, leftOut := randomSelectors()
	if len(leftOut) != len(randomSelectorsLeftOut) {
		test.Fatalf("%d selectors were left out, and randomSelectorsLeftOut names %d", len(leftOut),
			len(randomSelectorsLeftOut))
	}
	for _, text := range leftOut {
		if _, parseError := Parse(text); !errors.Is(parseError, ErrLoopsForever) {
			test.Errorf(
				"%q is left out of the random selectors because Go refused it with ErrLoopsForever, and Go now gives "+
					"%v: the library never returns on it, so it cannot be recorded",
				text,
				parseError,
			)
		}
	}
	answers, source := readSelectorAnswers[selectorAnswer](
		test,
		filepath.Join(libraryDirectory, "random_answers.json"),
		inputs,
		selectorEntries(inputs),
	)
	parsed, refused, different := 0, 0, 0
	messages := map[string]int{}
	for position, input := range inputs {
		libraryRefused, message, difference := compareSelector(
			input.Text,
			answers[position].Ast,
			answers[position].Error,
		)
		if difference != "" {
			different++
			if different <= 20 {
				test.Errorf("%s %q: %s", input.Name, input.Text, difference)
			}
			continue
		}
		if libraryRefused {
			refused++
			// Go's message, which is the library's.
			messages[message]++
		} else {
			parsed++
		}
	}
	test.Logf(
		"%d random selectors against %s: %d parsed alike, %d refused alike, %d different",
		len(inputs),
		source,
		parsed,
		refused,
		different,
	)
	for message, times := range messages {
		test.Logf("  %5d refused with %q", times, message)
	}
	if parsed < len(inputs)/10 {
		test.Errorf("only %d of %d random selectors parsed; the comparison is mostly of refusals", parsed,
			len(inputs))
	}
}

// dumpSelector parses one selector and renders it the way the oracle script does, as the JSON value the
// script prints. sourceIndex stays in bytes; the library's side was converted when its answers were written
// (see selectorAnswer).
func dumpSelector(text string) (json_value.Value, error) {
	root, parseError := Parse(text)
	if parseError != nil {
		return nil, parseError
	}
	return dumpSelectorValue(root), nil
}

// dumpSelectorValue is one value of the tree as JSON. Every string on the finished tree is well-formed
// UTF-8 (see wellFormedTree), so it reads in JSON as it is. A float64 JSON cannot carry, which
// json.Marshal would refuse, becomes a description no oracle prints, so the comparison still fails on it.
func dumpSelectorValue(value estree.Value) json_value.Value {
	switch typed := value.(type) {
	case nil:
		return json_value.String("<undefined>")
	case *estree.Node:
		if typed.Range != [2]int{} {
			return json_value.String(fmt.Sprintf("a %s with a Range, which the parser never sets", typed.Type()))
		}
		result := json_value.Object{"type": json_value.String(typed.Type())}
		for _, key := range typed.Keys() {
			result[key] = dumpSelectorValue(typed.Get(key))
		}
		return result
	case estree.Nodes:
		if typed == nil {
			return json_value.String("a nil list, which no library field holds")
		}
		result := make(json_value.Array, len(typed))
		for index, child := range typed {
			result[index] = dumpSelectorValue(child)
		}
		return result
	case estree.Record:
		result := json_value.Object{}
		for key, each := range typed {
			result[key] = dumpSelectorValue(each)
		}
		return result
	case estree.Number:
		if math.IsNaN(float64(typed)) {
			return json_value.Null{} // NaN, which JSON.stringify writes as null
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
