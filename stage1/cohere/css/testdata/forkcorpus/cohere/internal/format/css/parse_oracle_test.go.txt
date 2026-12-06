package css

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/system-inc/cohere/internal/format/estree"
	"github.com/system-inc/cohere/internal/format/oracle_testing"
	"github.com/system-inc/cohere/internal/json_value"
)

// glueParseFixture is an inline input; malformed says which way the fork must go on it.
type glueParseFixture struct {
	name      string
	text      string
	malformed bool
}

var glueParseFixtures = []glueParseFixture{
	// Rules, selectors and declarations.
	{name: "rule and declarations", text: "a { color: red; background: blue }\nb{c:d}"},
	{name: "selector with slashes in quotes", text: "a[href=\"//x\"], a:not([x='/*']) { x: y }"},
	{name: "comment between selector and brace", text: "a /* c */ { x: y }\nb\n/* d */\n{ }"},
	{
		name: "progid",
		text: "a { filter: progid:DXImageTransform.Microsoft.gradient(startColorstr='#000', endColorstr='#fff'); }",
	},

	// Custom properties.
	{
		name: "custom properties",
		text: ":root { --a: 1px; --b: { color: red; margin: 0 }; --c: {}; --d:{a:b}; --e: ; --f: {/* c */ a: b}; --g: [x] }",
	},
	{name: "custom property that is not a block", text: ":root { --x: {a} b }", malformed: true},

	// At-rules.
	{
		name: "font face",
		text: "@font-face { font-family: X; src: url(a.woff2) format(\"woff2\"), url('b.woff'); unicode-range: U+0000-00FF, U+0131, u+4??; font-display: swap }",
	},
	{name: "media with interpolation", text: "@media screen, \"#{\" { a { b: c } }"},
	{name: "media with a comment", text: "@media /* c */ screen { }\n@media screen /* d */ { }"},
	{
		name: "supports",
		text: "@supports (display: grid) and (not (display: inline-grid)) { a { b: c } }\n@supports selector(a > b) { }\n@supports not selector(:is(a, b)) {}\n@Supports (x: y) {}",
	},
	{name: "custom selector without a name", text: "@custom-selector foo;", malformed: true},
	{
		name: "extend nest at-root warn error",
		text: "a { @extend .b; @nest & > c { d: e } }\n@at-root (without: media) { }\n@at-root .x { }\n@at-root (with: rule) {}\n@warn \"x\";\n@error \"y\";",
	},
	{
		name: "scss-like directives",
		text: "@include foo (1, 2);\n@mixin bar ($a...) {}\n@include baz($args ...);\n@if $a == 1 { }\n@else if ($b) { }\n@each $x in a, b { }\n@function f($a) { @return $a; }\n@debug \"x\";\n@define-mixin m $a { }\n@add-mixin m 1;",
	},

	// Values.
	{
		name: "value functions",
		text: "a { width: calc(100% - (2 * var(--x, 10px))); transition: all .3s cubic-bezier(.1,.2,.3,.4); color: rgb(0 0 0 / 50%); x: a,b , c; y: f(a, /* c */); z: f(1, /* c */) }",
	},

	// Front matter.
	{name: "toml front matter", text: "+++\na = 1\n+++\n\na{}"},

	// Text shapes.
	{
		name: "non-ASCII",
		text: "a::before { content: \"\xc3\xa9\xe2\x86\x92\xf0\x9f\x98\x80\"; }\n.\xc3\xa9\xf0\x9f\x98\x80 > b { font-family: \"\xc3\x9cn\xc3\xafcode\", \xf0\x9f\x98\x80; margin: 1px \xc3\xa9 2px }\n/* \xe6\x97\xa5\xe6\x9c\xac */ b { c: url(\xc3\xa9.png) }\n@media (min-width: 1px) and \xc3\xa9 { }",
	},
	{name: "non-ASCII before a custom property block", text: "/* \xf0\x9f\x98\x80 */\n:root { --x: { a: \xc3\xa9 } }"},
}

// TestParseAgreesWithPrettierCssParser is the glue's acceptance test: for every inline fixture, the Go tree
// must equal what the fork's parsers.css.parse returns, key for key, Prettier's source.startOffset and
// endOffset included, and a refusal must be a refusal on both sides. The fork's answers are recorded (see
// oracle_testing): its bundle's prettier.__debug.parse with parser "css", which runs Prettier's core
// normalization and then the postcss plugin's parsers.css.parse, dumped whole (every own enumerable key of
// every object, sorted, parent and source.input left out, undefined as null so a key written with undefined
// still counts as present), or the first line of its refusal. Offsets are UTF-16 there; the Go side converts
// its byte offsets to match. The golden keeps that tree as oracle_testing.Tree writes it, so a number is its
// float64 and 1 and 1.0 are one number, as they are in JavaScript, on one line; a failure shows both trees
// indented, one value a line. The live
// differential also walked the corpora COHERE_CSS_CORPORA named; the fixtures hold the constructs it reached.
//
// On a text with a non-ASCII character, sourceIndex is left out on both sides, the fork's before it was
// recorded: it is relative to a value, selector or params string, not to the file, and only absolute
// offsets are converted from bytes here. startOffset and endOffset, which upstream derives from it, are still
// compared.
//
// The fixtures each say which way the fork must go, so an oracle that refused everything could not read
// as agreement.
//
// The fixtures were cut from 62 to 17 by a litmus (#e0jhdz3) of 24 mutants planted in the glue: each tree is
// several kilobytes, so the set keeps its first fixture and, for each mutant it caught, the smallest set of
// fixtures that still catches it. Seven of those mutants are caught by nothing else in the package.
func TestParseAgreesWithPrettierCssParser(test *testing.T) {
	test.Parallel()
	golden := oracle_testing.Open(test, test.Name())
	identical, refusedByBoth, different, nullEnds := 0, 0, 0, 0
	fail := func(format string, arguments ...any) {
		different++
		if different <= 20 {
			test.Errorf(format, arguments...)
		}
	}
	for _, fixture := range glueParseFixtures {
		answer := golden.Answer(oracle_testing.Key("cssParse", fixture.text))
		if fixture.malformed != answer.Refused() {
			fail("%s: the fixture says malformed=%v and the fork answered %v", fixture.name, fixture.malformed, answer)
			continue
		}
		text := normalizeGlueInput(fixture.text)
		got, dumpGlueParseError := dumpGlueParse(text)
		switch {
		case answer.Refused() && dumpGlueParseError != nil:
			refusedByBoth++
		case answer.Refused():
			fail("%s: the fork refuses it (%v) and Go parsed it", fixture.name, answer)
		case dumpGlueParseError != nil:
			fail("%s: the fork parses it and Go refused: %v", fixture.name, dumpGlueParseError)
		default:
			if !isAscii(text) {
				got = withoutKey(got, "sourceIndex")
			}
			tree, treeError := oracle_testing.Tree(got)
			if treeError != nil {
				test.Fatalf("%s: the Go tree is not JSON: %v", fixture.name, treeError)
			}
			if !answer.IsTree(tree) {
				fail("%s: %s", fixture.name, answer.AgainstTree(tree))
				continue
			}
			// The Go tree is the fork's now, so its null ends are the fork's.
			nullEnds += countNullEndOffsets(got)
			identical++
		}
	}
	test.Logf(
		"%d fixtures: %d identical, %d refused by both, %d different; %d nodes with a null endOffset",
		len(glueParseFixtures),
		identical,
		refusedByBoth,
		different,
		nullEnds,
	)
}

// normalizeGlueInput is what Prettier's core does to the text before the parser sees it
// (normalizeInputAndOptions): a byte order mark dropped, and \r\n and \r turned into \n.
func normalizeGlueInput(text string) string {
	withoutByteOrderMark := strings.TrimPrefix(text, "\xef\xbb\xbf")
	withoutCarriageReturnLineFeeds := strings.ReplaceAll(withoutByteOrderMark, "\r\n", "\n")
	return strings.ReplaceAll(withoutCarriageReturnLineFeeds, "\r", "\n")
}

// dumpGlueParse parses one text and renders it the way the oracle script does, as the JSON value the
// script prints.
func dumpGlueParse(text string) (json_value.Value, error) {
	root, parseError := parse(text)
	if parseError != nil {
		return nil, parseError
	}
	return dumpGlueValue(root, utf16OffsetTable(text)), nil
}

// dumpGlueValue renders a value in the oracle's shape, as the JSON value json.Marshal would have written
// for it. The absolute offsets (source.startOffset and endOffset, postcss's source.start.offset and
// end.offset, and the front matter's start.index and end.index) are converted from bytes to UTF-16. Each
// node's Range must agree with its source offsets. A float64 JSON cannot carry, which json.Marshal would
// refuse, becomes a description no oracle prints, so the comparison still fails on it.
func dumpGlueValue(value estree.Value, toUtf16 func(int) json_value.Value) json_value.Value {
	switch typed := value.(type) {
	case nil:
		return json_value.Null{}
	case *estree.Node:
		if typed == nil {
			return json_value.Null{}
		}
		result := json_value.Object{}
		if typed.Type() != "" {
			result["type"] = textThroughJson(typed.Type())
		}
		for _, key := range typed.Keys() {
			child := typed.Get(key)
			switch {
			case key == "source":
				result[key] = dumpGlueSource(child, toUtf16)
			case typed.Type() == "front-matter" && (key == "start" || key == "end"):
				dumped := dumpGlueValue(child, toUtf16)
				position, isPosition := dumped.(json_value.Object)
				if !isPosition {
					// Not an object: kept as dumped, so the comparison with the fork names it.
					result[key] = dumped
					continue
				}
				// The index is converted where the value dumped is an Integer, which only the Go value tells.
				var index estree.Value
				switch original := child.(type) {
				case estree.Record:
					index = original["index"]
				case *estree.Node:
					index = original.Get("index")
				default:
					// Only a record or a node dumps as an object, so no other kind reaches here holding an index.
				}
				if integer, isInteger := index.(estree.Integer); isInteger {
					position["index"] = toUtf16(int(integer))
				}
				result[key] = position
			default:
				result[key] = dumpGlueValue(child, toUtf16)
			}
		}
		if source := sourceOf(typed); source != nil {
			if typed.Range != [2]int{locStart(typed), locEnd(typed)} {
				result["<range>"] = json_value.String(
					fmt.Sprintf("Range %v disagrees with the source offsets", typed.Range),
				)
			}
		}
		return result
	case estree.Nodes:
		if typed == nil {
			return json_value.String("a nil list, which no JavaScript array is")
		}
		result := make(json_value.Array, len(typed))
		for index, child := range typed {
			result[index] = dumpGlueValue(child, toUtf16)
		}
		return result
	case estree.Values:
		result := make(json_value.Array, len(typed))
		for index, child := range typed {
			result[index] = dumpGlueValue(child, toUtf16)
		}
		return result
	case estree.Record:
		result := json_value.Object{}
		for key, child := range typed {
			result[key] = dumpGlueValue(child, toUtf16)
		}
		return result
	case estree.Number:
		// JSON.stringify writes NaN (postcss-values-parser's column for a paren at the start) as null.
		if math.IsNaN(float64(typed)) {
			return json_value.Null{}
		}
		if math.IsInf(float64(typed), 0) {
			return json_value.String(fmt.Sprintf("a float64 of %v, which JSON cannot carry", float64(typed)))
		}
		return json_value.Number(strconv.FormatFloat(float64(typed), 'g', -1, 64))
	case estree.String:
		return textThroughJson(string(typed))
	case estree.Boolean:
		return json_value.Boolean(typed)
	case estree.Integer:
		return json_value.Number(strconv.Itoa(int(typed)))
	default:
		return json_value.String(fmt.Sprintf("an unexpected %T", typed))
	}
}

// textThroughJson is text as it comes back from json.Marshal and json.Unmarshal, the trip the whole tree
// used to make: each byte of invalid UTF-8 becomes U+FFFD, and every other byte is kept. A string sliced
// at a byte offset inside a character holds such bytes. Keys are left as they are: they are the
// libraries' own ASCII property names.
func textThroughJson(text string) json_value.String {
	if utf8.ValidString(text) {
		return json_value.String(text)
	}
	var builder strings.Builder
	for index := 0; index < len(text); {
		character, size := utf8.DecodeRuneInString(text[index:])
		if character == utf8.RuneError && size == 1 {
			builder.WriteRune(utf8.RuneError)
		} else {
			builder.WriteString(text[index : index+size])
		}
		index += size
	}
	return json_value.String(builder.String())
}

func dumpGlueSource(value estree.Value, toUtf16 func(int) json_value.Value) json_value.Value {
	source, isMap := value.(estree.Record)
	if !isMap {
		return dumpGlueValue(value, toUtf16)
	}
	result := json_value.Object{}
	for key, child := range source {
		switch key {
		case "startOffset", "endOffset":
			if offset, isNumber := child.(estree.Integer); isNumber {
				result[key] = toUtf16(int(offset))
				continue
			}
			result[key] = dumpGlueValue(child, toUtf16)
		case "start", "end":
			position, isPosition := child.(estree.Record)
			if !isPosition {
				result[key] = dumpGlueValue(child, toUtf16)
				continue
			}
			dumped := dumpGlueValue(position, toUtf16)
			converted, isConverted := dumped.(json_value.Object)
			if !isConverted {
				// Not an object: kept as dumped, so the comparison with the fork names it.
				result[key] = dumped
				continue
			}
			if offset, isNumber := position["offset"].(estree.Integer); isNumber {
				converted["offset"] = toUtf16(int(offset))
			}
			result[key] = converted
		default:
			result[key] = dumpGlueValue(child, toUtf16)
		}
	}
	return result
}

// utf16OffsetTable maps a byte offset into text to its UTF-16 index. An offset inside a character, or
// past the end, is reported as such, so it cannot pass for a real position.
func utf16OffsetTable(text string) func(int) json_value.Value {
	offsets := make([]int, len(text)+1)
	starts := make([]bool, len(text)+1)
	index := 0
	for position, character := range text {
		offsets[position] = index
		starts[position] = true
		index += len(utf16.Encode([]rune{character}))
	}
	offsets[len(text)] = index
	starts[len(text)] = true
	return func(byteOffset int) json_value.Value {
		if byteOffset < 0 || byteOffset > len(text) {
			return json_value.String(fmt.Sprintf("byte offset %d outside the text", byteOffset))
		}
		if !starts[byteOffset] {
			return json_value.String(fmt.Sprintf("byte offset %d inside a character", byteOffset))
		}
		return json_value.Number(strconv.Itoa(offsets[byteOffset]))
	}
}

func isAscii(text string) bool {
	for index := 0; index < len(text); index++ {
		if text[index] >= 0x80 {
			return false
		}
	}
	return true
}

// withoutKey drops a key everywhere in a JSON value.
func withoutKey(value json_value.Value, key string) json_value.Value {
	switch typed := value.(type) {
	case json_value.Object:
		result := json_value.Object{}
		for each, child := range typed {
			if each != key {
				result[each] = withoutKey(child, key)
			}
		}
		return result
	case json_value.Array:
		result := make(json_value.Array, len(typed))
		for index, child := range typed {
			result[index] = withoutKey(child, key)
		}
		return result
	case json_value.Boolean, json_value.Null, json_value.Number, json_value.String:
		// Only an object or an array holds keys, so every JSON scalar comes back as it is.
	}
	return value
}

// countNullEndOffsets counts sources whose endOffset upstream left null.
func countNullEndOffsets(value json_value.Value) int {
	count := 0
	switch typed := value.(type) {
	case json_value.Object:
		if source, isObject := typed["source"].(json_value.Object); isObject {
			if _, isNull := source["endOffset"].(json_value.Null); isNull {
				count++
			}
		}
		for _, child := range typed {
			count += countNullEndOffsets(child)
		}
	case json_value.Array:
		for _, child := range typed {
			count += countNullEndOffsets(child)
		}
	case json_value.Boolean, json_value.Null, json_value.Number, json_value.String:
		// Only an object or an array holds a source, so a JSON scalar counts none.
	}
	return count
}
