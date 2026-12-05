package css

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/cohere/internal/format/doc"
	"github.com/system-inc/cohere/internal/format/format_options"
	"github.com/system-inc/cohere/internal/format/oracle_testing"
)

// Each snippet goes through this printer and through the embedded Prettier fork, and the two outputs must
// be equal. Snippets are written unformatted, so the oracle rewrites each one and an identity printer
// cannot pass; contains spells out what the case is about, so a printer and an oracle that both lost it
// cannot agree their way past it, asked of our output once it is the fork's. Every case runs under every
// option set in formatOptionSets.

type formatCase struct {
	name     string
	source   string
	contains []string
}

var formatCases = []formatCase{
	{
		name:     "rules: selectors, declarations, empty rules, semicolons",
		source:   "a{color:red;background:blue}\nb { }\nc{color:red;;}\n\n\n\nd{COLOR:Red}\ne{margin:0}",
		contains: []string{"a {\n", "color: red;", "b {\n}", "color: Red;"},
	},
	{
		name: "selectors: combinators, pseudo-classes, pseudo-elements, attributes, namespaces, lists",
		source: "a>b~c+d   e{x:y}\nA:HOVER::BEFORE,.Class:not(.b,.c):nth-child(2N+1){x:y}\n" +
			"[data-foo=bar],[data-foo='bar' i],[ data-x ],svg|a,*|*,|b,*{x:y}\na:is(.b , .c) > d:where(.e){x:y}\n" +
			".a.b#c::after,ul li:first-child{x:y}\n:root{x:y}\na >>> b{x:y}\n.a\n.b{x:y}",
		contains: []string{
			"a > b ~ c + d e",
			"A:hover::before,\n",
			".Class:not(.b, .c):nth-child(2n + 1)",
			"[data-foo='bar' i]",
		},
	},
	{
		name: "a long selector list and a long compound selector break",
		source: ".a-very-long-selector-name-number-one .another-long-descendant-selector > .child-selector-name ~ " +
			".sibling-selector-name-here{x:y}\n" +
			".first-selector-in-the-list,.second-selector-in-the-list,.third-selector-in-the-list{x:y}\n" +
			"a:not(.a-very-long-class-name-number-one,.a-very-long-class-name-number-two,.a-very-long-class-name-number-three){x:y}",
		contains: []string{".first-selector-in-the-list,\n"},
	},
	{
		name: "@media: types, features, ranges, and, or, not, only, lists",
		source: "@media screen and (min-width:100px) , print and (orientation:LANDSCAPE){a{x:y}}\n" +
			"@media (min-width:640PX) and (max-width:1023.50px){a{x:y}}\n@media not all and (monochrome){a{x:y}}\n" +
			"@media only screen   and (max-width : 100px){a{x:y}}\n@media (width>=600px){a{x:y}}\n" +
			"@MEDIA print{a{x:y}}\n" +
			"@media tv2.50,(min-resolution:2.00DPPX){a{x:y}}",
		contains: []string{
			"@media screen and (min-width: 100px), print and (orientation: LANDSCAPE) {",
			"@media print {",
			"tv2.50,",
			"2dppx",
		},
	},
	{
		name:   "@supports, @layer, @container and nesting",
		source: "@supports (display:grid) and (not (display:inline-grid)){a{x:y}}\n@supports (-webkit-touch-callout:none){a{x:y}}\n@layer base,components,utilities;\n@layer base{a{x:y}@media (min-width:1px){b{x:y}}}\n@container sidebar (min-width:400px){a{x:y}}",
		contains: []string{
			"@supports (display: grid) and (not (display: inline-grid)) {",
			"@layer base,components,utilities;",
			"@layer base {\n",
		},
	},
	{
		name: "Tailwind v4: @theme, @utility, @apply, @custom-variant, @config, @source, @import with source()",
		source: "@config '../../TailwindConfiguration.ts';\n@import 'tailwindcss' source(none);\n" +
			"@source '../../app/';\n" +
			"@theme{--color-primary:#FFF;--font-sans:'Inter',sans-serif;--spacing:0.25REM;--breakpoint-xs:30rem}\n" +
			"@theme inline{--color-x:var(--x)}\n@utility tab-*{tab-size:--value(integer)}\n" +
			"@utility typing-dots{@apply flex   gap-1;}\n" +
			"@custom-variant dark (&:where(.scheme-dark,.scheme-dark *));\n" +
			"@custom-variant hover{&:hover{@media (hover:hover){@slot;}}}\n" +
			".btn{@apply px-4 py-2 rounded-lg hover:bg-blue-500 focus:outline-none;}",
		contains: []string{"@theme {\n", "--color-primary: #fff;", "@utility tab-* {", "@apply flex   gap-1;"},
	},
	{
		name: "@keyframes with from, to, percentages, and @font-face",
		source: "@keyframes Bounce{FROM{transform:translateY(0)}50.0%{transform:translateY(-25%)}" +
			"TO{transform:none}}\n" +
			"@-webkit-keyframes spin{0%{x:y}100%{x:y}}\n" +
			"@font-face{font-family:\"Inter\";font-style:normal;font-weight:100 900;font-display:swap;src:url(\"Inter.woff2\") format(\"woff2\"),url(Inter.woff) format('woff');unicode-range:U+0000-00FF,U+0131}",
		contains: []string{"from {", "to {", "50.0% {", "font-family: 'Inter';", "unicode-range: U+0000-00FF, U+0131;"},
	},
	{
		name: "custom properties: plain, empty, json-ish, nested braces, var() fallbacks",
		source: ":root{--a:1px;--b: ;--c:{a:b};--d:  calc( 1px+2px );--E:Value;--f:var(--g,10px);--h:var(--i , );" +
			"--j:rgb(0 0 0/50%);--k:'quoted';--l:12px/1.5 Inter}\na{color:VAR(--A)}",
		contains: []string{"--a: 1px;", "--E: Value;", "var(--g, 10px)"},
	},
	{
		name: "comments: top level, in rules, between declarations, inline after declarations, in values, in selectors",
		source: "/* top */\n/* second */a{/* first */color:red;/* between */\nbackground:blue; /* trailing */\n}\n" +
			"a /* in selector */ b{x:y}\nb{margin:1px /* in value */ 2px}\n\n" +
			"/* before at-rule */@media print{/* inside */}\n" +
			"c{x:y}/* after rule */\n/* last */",
		contains: []string{
			"/* top */\n/* second */\na {",
			"/* between */",
			"background: blue; /* trailing */",
			"/* last */\n",
		},
	},
	{
		name:     "prettier-ignore keeps the next node as written",
		source:   "/* prettier-ignore */\na{color:RED;   margin:0 0 0 0}\nb{\n/* prettier-ignore */\ncolor  :  RED;\nmargin:0}\n",
		contains: []string{"a{color:RED;   margin:0 0 0 0}", "color  :  RED;"},
	},
	{
		name: "long comma lists and space lists break at the print width",
		source: "a{transition:opacity 0.3s cubic-bezier(0.25,0.46,0.45,0.94)," +
			"transform 0.3s cubic-bezier(0.25,0.46,0.45,0.94),visibility 0s linear 0.3s;" +
			"font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,'Helvetica Neue',Arial,sans-serif," +
			"'Apple Color Emoji','Segoe UI Emoji';" +
			"box-shadow:0 0 0 1px rgba(0,0,0,0.05),0 1px 2px 0 rgba(0,0,0,0.1),0 2px 4px -1px rgba(0,0,0,0.06)," +
			"inset 0 1px 0 rgba(255,255,255,0.1);" +
			"grid-template-columns:[full-start] minmax(1rem,1fr) [content-start] minmax(0,60rem) [content-end] " +
			"minmax(1rem,1fr) [full-end] repeat(auto-fill,minmax(10rem,1fr));" +
			"mask-image:linear-gradient(to right,transparent 0%,black 10%,black 90%,transparent 100%),linear-gradient(to bottom,transparent,black)}",
		contains: []string{"transition:\n"},
	},
	{
		name: "a long space-separated value fills its lines",
		source: "a{mask:linear-gradient(black,transparent) center center / contain no-repeat border-box content-box " +
			"alpha luminance add subtract intersect exclude;" +
			"margin:var(--a-long-custom-property-name) var(--another-long-custom-property) var(--yet-another-long-property) var(--and-the-last-one-here)}",
		contains: []string{
			"mask: linear-gradient(black, transparent) center center / contain no-repeat border-box content-box alpha luminance\n",
		},
	},
	{
		name: "grid templates keep their rows on their lines",
		source: "a{grid-template-areas:\"header header\"\n\"sidebar main\";grid-template-columns:\n[full-start] 1fr\n" +
			"[full-end];" +
			"grid:auto-flow / 1fr 1fr;grid-area:1/2/3/4}",
		contains: []string{"grid-template-areas:\n"},
	},
	{
		name:     "!important in every spelling",
		source:   "a{color:red!important;margin:0 ! important;padding:0 !IMPORTANT;top:0   !important}",
		contains: []string{"color: red !important;", "margin: 0 !important;", "padding: 0 !important;"},
	},
	{
		name: "numbers and units: zeros, signs, exponents, unit case, unknown units",
		source: "a{margin:0.50px +.5em -0.0PX 10.0E3px;width:calc(100% - 10PX);line-height:1.50;" +
			"transform:rotate(45DEG) scale(1.0);" +
			"top:00.5Q;x:1e+3;y:1E-03;z:10Hz 2KHZ;opacity:.0;flex:1 1 0%;w:10furlongs;h:+.5;q:1.}",
		contains: []string{"0.5px", "+0.5em", "rotate(45deg)", "line-height: 1.5;"},
	},
	{
		name: "strings and quotes: preference, escapes, mixed quotes",
		source: "a{content:\"double\";b:'single';c:\"it's\";d:'say \"hi\"';e:\"\\\"escaped\\\"\";f:'\\'esc\\'';" +
			"font-family:\"Helvetica Neue\",Arial}\n[title=\"x\"]{x:y}\na::after{content:\"\\201C\"}",
		contains: []string{"content: 'double';", "c: \"it's\";"},
	},
	{
		name: "url(): unquoted, quoted, data URIs, with spaces, in @import",
		source: "a{background:url(image.png);b:url( 'image.png' );c:url(\"image.png\");" +
			"d:url(data:image/svg+xml;base64,AAAA);" +
			"e:url(  spaced.png  ) no-repeat,url(two.png)}\n@import url(\"foo.css\") screen and (orientation:landscape);\n@import 'bar.css';\n@import \"baz.css\" layer(base);",
		contains: []string{"url(image.png)", "@import url('foo.css') screen and (orientation: landscape);"},
	},
	{
		name: "colors, functions, operators, wide keywords",
		source: "a{color:#FFF;background:#AbCdEf;border-color:RGB(0,0,0);x:INHERIT;y:Initial;" +
			"z:hsl(120DEG 100% 50%/0.5);" +
			"w:calc(1px+2px);v:calc( (100% - 2*10px)/3 );u:min(10px,5vw) max(1px , 2px);t:clamp(1rem,2.5vw,2rem)}",
		contains: []string{"color: #fff;", "x: inherit;"},
	},
	{
		name:     "at-rules without blocks and with odd params",
		source:   "@charset \"utf-8\";\n@namespace svg url(http://www.w3.org/2000/svg);\n@page :first{margin:1in}\n@custom-media --small-viewport (max-width:30em);\n@media (--small-viewport){a{x:y}}",
		contains: []string{"@charset \"utf-8\";", "@page :first {"},
	},
	{
		name:     "CSS nesting with &",
		source:   ".a{color:red;&:hover{color:blue}& .b{x:y}.c &{x:y}> .d{x:y}@media (min-width:1px){x:y}}",
		contains: []string{"&:hover {", "& .b {", "> .d {"},
	},
	{
		name:     "blank lines between nodes are kept, runs collapse to one",
		source:   "a{x:y}\n\n\n\nb{x:y;\n\n\n\nz:w}\n@media print{\n\na{x:y}\n\n\nb{x:y}\n}",
		contains: []string{"}\n\nb {", "x: y;\n\n"},
	},
}

// formatOptionSets are the options every case runs under: ahra's defaults (printWidth 120, tabWidth 4,
// singleQuote), printWidth 80 with Prettier's tabWidth 2, double quotes, and tabs.
func formatOptionSets() map[string]format_options.Options {
	narrow := format_options.Default()
	narrow.PrintWidth = 80
	narrow.TabWidth = 2
	doubleQuotes := format_options.Default()
	doubleQuotes.SingleQuote = false
	tabs := format_options.Default()
	tabs.UseTabs = true
	return map[string]format_options.Options{
		"defaults":          format_options.Default(),
		"printWidth 80":     narrow,
		"singleQuote false": doubleQuotes,
		"useTabs":           tabs,
	}
}

// unsettledCases are the cases whose fork output the fork itself rewrites, so Format, which prints as the fork does,
// rewrites it on a second pass too. Their second pass is held to the fork's own, recorded beside the first in
// <test>SecondPass.json, so a change to it in either direction fails, settling included. One whose recorded
// second pass settles everywhere fails too, so the list only shrinks.
var unsettledCases = map[string]bool{
	// `|b`, a type in no namespace, prints as `,|b`, and each pass adds a line holding a lone comma before it.
	"selectors: combinators, pseudo-classes, pseudo-elements, attributes, namespaces, lists": true,
	// A grid property keeps the line breaks of its source, so the second pass keeps the breaks the first chose and
	// lays the value out again.
	"long comma lists and space lists break at the print width": true,
}

func TestFormatMatchesTheFork(test *testing.T) {
	test.Parallel()
	// The oracle's answers, recorded (see oracle_testing), so no JavaScript runs here.
	golden := oracle_testing.Open(test, test.Name())
	secondPass := oracle_testing.Open(test, test.Name()+"SecondPass")
	unsettled := map[string]bool{}
	for optionsName, options := range formatOptionSets() {
		oracle := golden.Formatter(options)
		forkAgain := secondPass.Formatter(options)
		for _, testCase := range formatCases {
			expected := oracle.Format("Probe.css", testCase.source)
			if expected.Refused() {
				test.Fatalf("%s (%s): the oracle failed: %v", testCase.name, optionsName, expected)
			}
			if expected.Is(testCase.source) {
				test.Fatalf(
					"%s (%s): the oracle left the snippet unchanged, so an identity printer would pass",
					testCase.name,
					optionsName,
				)
			}
			actual, formatError := Format(testCase.source, options, nil)
			if formatError != nil {
				test.Errorf("%s (%s): %v", testCase.name, optionsName, formatError)
				continue
			}
			if !expected.Is(actual) {
				test.Errorf("%s (%s): %s", testCase.name, optionsName, expected.Against(actual))
				continue
			}
			checkContains(test, testCase, optionsName, actual)
			// Formatted output formats to itself, or every run rewrites what the last one wrote.
			again, againError := Format(actual, options, nil)
			if unsettledCases[testCase.name] {
				want := forkAgain.Format("Probe.css", actual)
				unsettled[testCase.name] = unsettled[testCase.name] || !want.Is(actual)
				if (againError != nil) != want.Refused() || againError == nil && !want.Is(again) {
					test.Errorf("%s (%s): formatted again (%v), not as the fork formats it again: %s",
						testCase.name, optionsName, againError, want.Against(again))
				}
			} else if againError != nil || again != actual {
				test.Errorf("%s (%s): formatted again (%v):\n%s", testCase.name, optionsName, againError,
					firstDifference(actual, again))
			}
		}
	}
	// Only a clean run judges the list: a case whose first pass differed never reached its second.
	for name := range unsettledCases {
		if !test.Failed() && !unsettled[name] {
			test.Errorf("the fork formats %s to itself on a second pass, so take it out of unsettledCases", name)
		}
	}
}

// checkContains holds the fork's output for a case under the defaults, which actual is once it matches, to
// what the case is about.
func checkContains(test *testing.T, testCase formatCase, optionsName string, actual string) {
	test.Helper()
	if optionsName != "defaults" {
		return
	}
	for _, substring := range testCase.contains {
		if !strings.Contains(actual, substring) {
			test.Errorf("%s (%s): the fork's output lacks %q:\n%s", testCase.name, optionsName, substring, actual)
		}
	}
}

// The option sets have to change the output somewhere, or running under them proves nothing.
func TestOptionSetsChangeTheOutput(test *testing.T) {
	test.Parallel()
	for optionsName, options := range formatOptionSets() {
		if optionsName == "defaults" {
			continue
		}
		changed := false
		for _, testCase := range formatCases {
			withDefaults, defaultsError := Format(testCase.source, format_options.Default(), nil)
			withOptions, optionsError := Format(testCase.source, options, nil)
			if defaultsError == nil && optionsError == nil && withDefaults != withOptions {
				changed = true
				break
			}
		}
		if !changed {
			test.Errorf("%s printed every case as the defaults do", optionsName)
		}
	}
}

// What the fork refuses, Format refuses, as a syntax error.
func TestFormatRefusesWhatTheForkRefuses(test *testing.T) {
	test.Parallel()
	// The oracle's answers, recorded (see oracle_testing), so no JavaScript runs here.
	oracle := oracle_testing.Open(test, test.Name()).Formatter(format_options.Default())
	for _, source := range []string{"a { color: red;\n", "a { color: \"unclosed; }\n", "}\n"} {
		if answer := oracle.Format("Probe.css", source); !answer.Refused() {
			test.Fatalf("the oracle accepted %q: %v", source, answer)
		}
		if formatted, formatError := Format(source, format_options.Default(), nil); formatError == nil {
			test.Errorf("%q was printed instead of refused:\n%s", source, formatted)
		}
	}
}

// A file Prettier's core normalizes before any parser runs (#08m6pqx): a leading byte order mark, which
// postcss drops too, so comments printed from the text must not slip by its width; and text that is only
// JavaScript whitespace, U+00A0 included, which formats to nothing where postcss would call it an unknown
// word. The fork puts the mark back on its output, and Format leaves it off, so ours is compared with it put back.
func TestCoreNormalizedInputMatchesTheFork(test *testing.T) {
	test.Parallel()
	bomFixture, readError := os.ReadFile(filepath.Join("testdata", "prettier", "css", "bom", "bom.css"))
	if readError != nil {
		test.Fatal(readError)
	}
	cases := []struct {
		fileName string
		source   string
		// contains is what the fork's output must hold, so a printer and an oracle that both lost it cannot
		// agree, asked of ours once it is the fork's. The whitespace-only cases hold nothing, and the output
		// must be empty.
		contains string
	}{
		{fileName: "Probe.css", source: "\ufeff/**/", contains: "/**/\n"},
		{fileName: "Probe.scss", source: "\ufeff//", contains: "//\n"},
		{fileName: "Probe.css", source: string(bomFixture), contains: "/* Block comment */\n"},
		{fileName: "Probe.scss", source: string(bomFixture), contains: "/* Block comment */\n"},
		{fileName: "Probe.css", source: "\u00a0"},
		{fileName: "Probe.scss", source: "\u00a0"},
		{fileName: "Probe.css", source: "\u00a0\n"},
		{fileName: "Probe.scss", source: "\u00a0\n"},
		{fileName: "Probe.css", source: "\u00a0\u00a0\t\n"},
		{fileName: "Probe.scss", source: "\u00a0\u00a0\t\n"},
	}
	// The oracle's answers, recorded (see oracle_testing), so no JavaScript runs here.
	golden := oracle_testing.Open(test, test.Name())
	for optionsName, options := range formatOptionSets() {
		oracle := golden.Formatter(options)
		for _, testCase := range cases {
			expected := oracle.Format(testCase.fileName, testCase.source)
			if expected.Refused() {
				test.Fatalf("%q as %s (%s): the oracle failed: %v", testCase.source, testCase.fileName, optionsName,
					expected)
			}
			format := Format
			if testCase.fileName == "Probe.scss" {
				format = FormatScss
			}
			actual, formatError := format(testCase.source, options, nil)
			// The fork keeps a leading mark on its output, so ours is compared with the mark put back.
			withMark := actual
			if strings.HasPrefix(testCase.source, "\ufeff") {
				withMark = "\ufeff" + actual
			}
			if formatError != nil || !expected.Is(withMark) {
				test.Errorf("%q as %s (%s), native %q (%v): %s", testCase.source, testCase.fileName, optionsName,
					withMark, formatError, expected.Against(withMark))
				continue
			}
			if testCase.contains == "" && actual != "" || !strings.Contains(actual, testCase.contains) {
				test.Fatalf("%q as %s (%s): the fork printed %q", testCase.source, testCase.fileName, optionsName,
					withMark)
			}
			// Formatted output formats to itself, or every run rewrites what the last one wrote.
			if again, againError := format(actual, options, nil); againError != nil || again != actual {
				test.Errorf("%q as %s (%s): formatted again, %q (%v)", testCase.source, testCase.fileName, optionsName,
					again, againError)
			}
		}
	}
}

// PrintToDoc is the same doc without its trailing hardline, which an embedding printer lays out.
func TestPrintToDocIsFormatWithoutTheTrailingHardline(test *testing.T) {
	test.Parallel()
	options := format_options.Default()
	for _, testCase := range formatCases {
		formatted, formatError := Format(testCase.source, options, nil)
		if formatError != nil {
			test.Fatalf("%s: %v", testCase.name, formatError)
		}
		document, printToDocError := PrintToDoc(testCase.source, options, nil)
		if printToDocError != nil {
			test.Fatalf("%s: %v", testCase.name, printToDocError)
		}
		printed := doc.Print(
			document,
			doc.Options{PrintWidth: options.PrintWidth, TabWidth: options.TabWidth, UseTabs: options.UseTabs},
		)
		if printed != strings.TrimSuffix(formatted, "\n") {
			test.Errorf("%s:\n--- Format\n%s--- PrintToDoc\n%s", testCase.name, formatted, printed)
		}
	}
}

// prettierFixturesUnderOtherOptions are the css fixtures TestPrettierFixturesMatchTheFork runs under each option
// set but the defaults, which run every fixture. A litmus (#e0jhdz3) planted 41 mutants, 17 of them in the printer
// and the code that reads the options, and kept, for each mutant this test caught only under another option set,
// two fixtures that catch it there, or the one where only one did. Three of them (a tie between quote counts gone
// to the alternate under double quotes, an at-rule's selector and a media query list aligned by four spaces) are
// caught by nothing else in the package.
var prettierFixturesUnderOtherOptions = map[string][]string{
	"printWidth 80": {
		"atrule/custom-selector.css",
		"custom-properties/17806.css",
		"indent/indent.css",
		"indent/selectors.css",
		"inline-url/empty.css",
		"parens/empty-lines.css",
		"stylefmt-repo/at-media/at-media.css",
	},
	"singleQuote false": {
		"attribute/namespaces.css",
		"attribute/sensitive.css",
		"quotes/quotes.css",
		"selector-string/string.css",
	},
	"useTabs": {
		"atrule/custom-selector.css",
		"custom-properties/17806.css",
		"indent/selectors.css",
		"inline-url/empty.css",
		"stylefmt-repo/at-media/at-media.css",
	},
}

// fixturesUnder is the fixtures a corpus test runs under the option set named: every one under the defaults, and
// under any other set the ones kept for it, each of which must still be there.
func fixturesUnder(
	test *testing.T,
	optionsName string,
	files []string,
	directory string,
	kept map[string][]string,
) []string {
	test.Helper()
	if optionsName == "defaults" {
		return files
	}
	var selected []string
	for _, name := range kept[optionsName] {
		path := filepath.Join(directory, filepath.FromSlash(name))
		if !slices.Contains(files, path) {
			test.Fatalf("%s is kept under %s and is not in %s", name, optionsName, directory)
		}
		selected = append(selected, path)
	}
	return selected
}

// Prettier's own CSS fixtures, tests/format/css in the fork, are the widest set of edge cases there is:
// 157 files written to exercise the printer and parser, vendored in testdata/prettier/css (#sycrdr6), so
// the test runs on any machine. Two kinds of file are set aside by name, each for a stated reason, and
// must still behave as described; everything else must match the fork byte for byte. Every fixture runs under
// the defaults, and the few in prettierFixturesUnderOtherOptions under the other option sets: the snippet tests
// run every option set, and the corpus answers under them caught nothing more than those few keep.
func TestPrettierFixturesMatchTheFork(test *testing.T) {
	test.Parallel()
	fixtures := filepath.Join("testdata", "prettier", "css")
	var files []string
	walkError := filepath.WalkDir(fixtures, func(path string, entry os.DirEntry, pathError error) error {
		if pathError == nil && !entry.IsDir() && strings.HasSuffix(path, ".css") {
			files = append(files, path)
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}

	// The oracle's answers, recorded (see oracle_testing), so no JavaScript runs here.
	golden := oracle_testing.Open(test, test.Name())
	for optionsName, options := range formatOptionSets() {
		oracle := golden.Formatter(options)
		compared, refusedByBoth := 0, 0
		for _, file := range fixturesUnder(test, optionsName, files, fixtures, prettierFixturesUnderOtherOptions) {
			source, readError := os.ReadFile(file)
			if readError != nil {
				test.Fatal(readError)
			}
			text := string(source)
			actual, nativeError := Format(text, options, nil)

			// The fork puts a byte order mark back on its output, and Format leaves it off.
			// TestCoreNormalizedInputMatchesTheFork compares this file without it.
			if strings.HasPrefix(text, "\xef\xbb\xbf") {
				continue
			}
			// yaml front matter is formatted by the yaml printer, which Format cannot reach, so it refuses.
			if strings.HasPrefix(text, "---") && strings.Contains(text[3:], "\n---") {
				if frontMatterRoot, parseError := parse(text); parseError == nil &&
					frontMatterRoot.Child("frontMatter").String("language") == "yaml" &&
					strings.TrimSpace(frontMatterRoot.Child("frontMatter").String("value")) != "" {
					if nativeError == nil {
						test.Errorf("%s (%s): yaml front matter was printed instead of refused", file, optionsName)
					}
					continue
				}
			}

			expected := oracle.Format("Probe.css", text)
			switch {
			case expected.Refused() && nativeError != nil:
				refusedByBoth++
			case expected.Refused():
				test.Errorf("%s (%s): the fork refused it (%v) and Format printed it", file, optionsName, expected)
			case nativeError != nil:
				test.Errorf("%s (%s): %v", file, optionsName, nativeError)
			default:
				compared++
				if !expected.Is(actual) {
					test.Errorf("%s (%s): differs from the fork: %s", file, optionsName, expected.Against(actual))
				} else if again, againError := Format(actual, options, nil); againError != nil || again != actual {
					// Formatted output formats to itself, or every run rewrites what the last one wrote.
					test.Errorf("%s (%s): formatted again (%v):\n%s", file, optionsName, againError,
						firstDifference(actual, again))
				}
			}
		}
		// The refusal threshold: an oracle or a printer that refuses everything cannot read as agreement. A kept
		// fixture is kept for what it catches, so each must be compared.
		if optionsName == "defaults" && compared < 130 ||
			optionsName != "defaults" && compared != len(prettierFixturesUnderOtherOptions[optionsName]) {
			test.Errorf("%s: only %d fixtures were compared (%d refused by both)", optionsName, compared, refusedByBoth)
		}
		test.Logf("%s: %d fixtures compared, %d refused by both", optionsName, compared, refusedByBoth)
	}
}

// firstDifference shows the first line where two outputs part.
func firstDifference(expected string, actual string) string {
	expectedLines := strings.Split(expected, "\n")
	actualLines := strings.Split(actual, "\n")
	for index := 0; index < max(len(expectedLines), len(actualLines)); index++ {
		var expectedLine string
		var actualLine string
		if index < len(expectedLines) {
			expectedLine = expectedLines[index]
		}
		if index < len(actualLines) {
			actualLine = actualLines[index]
		}
		if expectedLine != actualLine {
			return fmt.Sprintf("line %d\n--- fork\n%s\n--- native\n%s", index+1, expectedLine, actualLine)
		}
	}
	return "(no differing line)"
}

// scssFormatCases are the scss snippets: each goes through FormatSCSS and through the fork as a .scss
// file, under every option set (printWidth 120 and 80 among them), and the outputs must be equal. As
// with formatCases, contains spells out what each case is about in the fork's output.
var scssFormatCases = []formatCase{
	{
		name:     "// comments: top level, inline after declarations, inside rules, last",
		source:   "// top\n// second\na{// first\ncolor:red; // trailing\n// between\nbackground:blue}\n$x:1px;// after variable\n// last",
		contains: []string{"// top\n// second\na {", "color: red; // trailing", "// last\n"},
	},
	{
		name: "$variables with !default and !global, and math with them",
		source: "$a:1px;$b : 2px!default;$c:red !global;$d: 3px   !default  !global;\n" +
			"a{$e:1 !default;width:$a+$b;height:$a*2;margin:-$a;padding:$a/2 $b}",
		contains: []string{"$b: 2px !default;", "$c: red !global;", "$e: 1 !default;"},
	},
	{
		name: "maps: flat, nested, lists, map functions, a long map that breaks",
		source: "$map:(key1:value1,key2:value2,key3:value3);\n$nested:(a:(b:1,c:2),d:(e:3));\n$list:(1,2,3);\n" +
			"$breakpoints:(small:576px,medium:768px,large:992px,xlarge:1200px,xxlarge:1400px,xxxlarge:1600px," +
			"huge:1920px);\n" +
			"a{width:map-get($map,key1);height:map.get($nested,a,b)}",
		contains: []string{"$map: (\n", "key1: value1,\n", "map-get($map, key1)"},
	},
	{
		name:     "nested properties: a property block, and a value with a block",
		source:   "a{font:{family:serif;size:12PX;weight:bold}margin:0 {top:1px;bottom:2px}}",
		contains: []string{"font: {\n", "family: serif;"},
	},
	{
		name: "#{} interpolation in selectors, property names, values and strings",
		source: "#{$sel} .a-#{$x}{#{$prop}-top:#{$v}px;width:calc(100% - #{$w});content:\"#{$a} b\";" +
			"--#{$name}:#{$value}}\n@media #{$query} and (min-width:#{$w}){a{x:y}}\n.b-#{$i}:hover{x:y}",
		contains: []string{"#{$sel} .a-#{$x} {", "#{$prop}-top: #{$v}px;", "calc(100% - #{$w})"},
	},
	{
		name: "@mixin and @include with arguments, defaults, keyword arguments, rest arguments and content blocks",
		source: "@mixin m($a,$b:10px,$args...){width:$a;height:$b}\n@mixin bare{x:y}\n" +
			"a{@include m(1px,$b:2px);@include bare;@include m(1px, $list...);@include breakpoint(md){color:red}}\n" +
			"@mixin rtl($property,$ltr-value,$rtl-value){#{$property}:$ltr-value;[dir=rtl] &{#{$property}:$rtl-value}}",
		contains: []string{
			"@mixin m($a, $b: 10px, $args...) {",
			"@include m(1px, $b: 2px);",
			"@include breakpoint(md) {",
		},
	},
	{
		name: "@if, @else if and @else, at the top and in a rule, with comparison and boolean operators",
		source: "@if $a==1{a{x:y}}@else if $a>2 and $b!=3{b{x:y}}@else{c{x:y}}\n" +
			"a{@if not $flag{color:red}@else{color:blue}}\n@if ($a == 1) {d{x:y}}",
		contains: []string{"@if $a==1 {", "} @else if $a>2 and $b!=3 {", "} @else {"},
	},
	{
		name: "@each, @for and @while",
		source: "@each $name,$glyph in $icons{.icon-#{$name}:before{content:$glyph}}\n" +
			"@each $key,$value in (a:1,b:2){.x-#{$key}{x:$value}}\n" +
			"@for $i from 1 through 3{.m-#{$i}{margin:$i*4px}}\n$i:6;@while $i>0{.w-#{$i}{width:10px*$i}$i:$i - 2}",
		contains: []string{"@each $name, $glyph in $icons {", "@for $i from 1 through 3 {", "@while $i>0 {"},
	},
	{
		name:     "a custom property holding a block, which the scss parser parses again",
		source:   ":root{\n--x:{\n// note\ncolor:RED;\nwidth:$w * 2;\n};\n--y:{a:b};\n}",
		contains: []string{"        // note\n        color: RED;", "width: $w * 2;"},
	},
	{
		name:     "%placeholders and @extend",
		source:   "%message{border:1px solid #CCC;padding:10px}\n.a{@extend %message;color:red}\n.b{@extend .a !optional}",
		contains: []string{"%message {", "@extend %message;", "#ccc"},
	},
	{
		name:     "& with suffixes, pseudo-classes, combinators and as a suffix",
		source:   ".block{&-element{x:y}&--mod{x:y}&:hover{x:y}& + &{x:y}.parent &{x:y}&.is-active{x:y}>&__child{x:y}}",
		contains: []string{"&-element {", "&--mod {", "& + & {", ".parent & {"},
	},
	{
		name: "@use, @forward, @function and @return",
		source: "@use 'sass:math';@use \"config\" as cfg with ($primary:blue,$secondary:red);\n" +
			"@forward 'src/list' hide list-reset,$horizontal-list-gap;\n@forward 'lib' as lib-*;\n" +
			"@function double($n){@return $n*2}\n@function sum($numbers...){$sum:0;@each $n in $numbers{$sum:$sum+$n}@return $sum}",
		contains: []string{"@use 'sass:math';", "@function double($n) {", "@return $n * 2;"},
	},
	{
		name:     "unary minus before a function and a parenthesis, if() branches, and rest numbers",
		source:   "a{margin:- fn(1);b:-fn(1);c:-($a + $b);d:if(sass($a): 1; else: 2)}\n@include foo(50...);\n@include bar(1px...);",
		contains: []string{"c: -($a + $b);"},
	},
	{
		name: "control directives, maps and long arguments break at the print width",
		source: "@include very-long-mixin-name($first-argument-value,$second-argument-value,$third-argument-value," +
			"$fourth-argument-value);\n" +
			"$theme-colors:(\"primary\":$blue,\"secondary\":$gray-600,\"success\":$green,\"info\":$cyan," +
			"\"warning\":$yellow);\n" +
			"@if $condition-number-one == true and $condition-number-two == false or $condition-number-three != null{a{x:y}}",
		contains: []string{"$theme-colors: (\n"},
	},
}

func TestFormatScssMatchesTheFork(test *testing.T) {
	test.Parallel()
	// The oracle's answers, recorded (see oracle_testing), so no JavaScript runs here.
	golden := oracle_testing.Open(test, test.Name())
	for optionsName, options := range formatOptionSets() {
		oracle := golden.Formatter(options)
		for _, testCase := range scssFormatCases {
			expected := oracle.Format("Probe.scss", testCase.source)
			if expected.Refused() {
				test.Fatalf("%s (%s): the oracle failed: %v", testCase.name, optionsName, expected)
			}
			if expected.Is(testCase.source) {
				test.Fatalf(
					"%s (%s): the oracle left the snippet unchanged, so an identity printer would pass",
					testCase.name,
					optionsName,
				)
			}
			actual, formatScssError := FormatScss(testCase.source, options, nil)
			if formatScssError != nil {
				test.Errorf("%s (%s): %v", testCase.name, optionsName, formatScssError)
				continue
			}
			if !expected.Is(actual) {
				test.Errorf("%s (%s): %s", testCase.name, optionsName, expected.Against(actual))
				continue
			}
			checkContains(test, testCase, optionsName, actual)
			// Formatted output formats to itself, or every run rewrites what the last one wrote.
			if again, againError := FormatScss(actual, options, nil); againError != nil || again != actual {
				test.Errorf("%s (%s): formatted again (%v):\n%s", testCase.name, optionsName, againError,
					firstDifference(actual, again))
			}
		}
	}
}

// The scss parser is not the css one: the same text formats differently under each, so FormatSCSS is
// not Format under another name. Each of these is printed differently by the fork as .css and as .scss.
func TestFormatScssIsNotFormat(test *testing.T) {
	test.Parallel()
	// The oracle's answers, recorded (see oracle_testing), so no JavaScript runs here.
	oracle := oracle_testing.Open(test, test.Name()).Formatter(format_options.Default())
	for _, source := range []string{
		"a{\n// comment\ncolor:red;\n}",
		"$map:(key1:value1,key2:value2);",
		"@if $a==1{a{x:y}}@else{b{x:y}}",
	} {
		asCss := oracle.Format("Probe.css", source)
		asScss := oracle.Format("Probe.scss", source)
		if asScss.Refused() {
			test.Fatalf("%q: the oracle refused it as scss: %v", source, asScss)
		}
		// The scss answer is an output, since a refusal stopped the test above, unless it was never recorded,
		// which has failed the test already.
		if asScss.Output != nil && asCss.Is(*asScss.Output) {
			test.Fatalf(
				"%q: the oracle prints it the same as css and as scss, so it tells the parsers apart for nothing",
				source,
			)
		}
		actualScss, formatScssError := FormatScss(source, format_options.Default(), nil)
		if formatScssError != nil || !asScss.Is(actualScss) {
			test.Errorf("%q as scss (%v): %s", source, formatScssError, asScss.Against(actualScss))
		} else if again, againError := FormatScss(actualScss, format_options.Default(), nil); againError != nil ||
			again != actualScss {
			// Formatted output formats to itself, or every run rewrites what the last one wrote.
			test.Errorf("%q as scss: formatted again (%v):\n%s", source, againError,
				firstDifference(actualScss, again))
		}
		actualCss, formatError := Format(source, format_options.Default(), nil)
		if (formatError != nil) != asCss.Refused() || formatError == nil && !asCss.Is(actualCss) {
			test.Errorf("%q as css (native %v): %s", source, formatError, asCss.Against(actualCss))
		} else if formatError == nil {
			if again, againError := Format(actualCss, format_options.Default(), nil); againError != nil ||
				again != actualCss {
				test.Errorf("%q as css: formatted again (%v):\n%s", source, againError,
					firstDifference(actualCss, again))
			}
		}
	}
}

// PrintToDocSCSS is FormatSCSS's doc without its trailing hardline.
func TestPrintToDocScssIsFormatScssWithoutTheTrailingHardline(test *testing.T) {
	test.Parallel()
	options := format_options.Default()
	for _, testCase := range scssFormatCases {
		formatted, formatScssError := FormatScss(testCase.source, options, nil)
		if formatScssError != nil {
			test.Fatalf("%s: %v", testCase.name, formatScssError)
		}
		document, printToDocScssError := PrintToDocScss(testCase.source, options, nil)
		if printToDocScssError != nil {
			test.Fatalf("%s: %v", testCase.name, printToDocScssError)
		}
		printed := doc.Print(
			document,
			doc.Options{PrintWidth: options.PrintWidth, TabWidth: options.TabWidth, UseTabs: options.UseTabs},
		)
		if printed != strings.TrimSuffix(formatted, "\n") {
			test.Errorf("%s:\n--- FormatSCSS\n%s--- PrintToDocSCSS\n%s", testCase.name, formatted, printed)
		}
	}
}

// prettierScssFixturesUnderOtherOptions are the scss fixtures TestPrettierScssFixturesMatchTheFork runs under each
// option set but the defaults, kept by the same litmus and rule as prettierFixturesUnderOtherOptions.
var prettierScssFixturesUnderOtherOptions = map[string][]string{
	"printWidth 80": {
		"comments/14544.scss",
		"comments/4878.scss",
		"function/if/19355.scss",
		"parens/issue-16594.scss",
		"scss/scss.scss",
		"trailing-comma/declaration.scss",
	},
	"singleQuote false": {
		"case/case.scss",
		"import/import_comma.scss",
		"quotes/forward-with.scss",
		"scss/3757.scss",
	},
	"useTabs": {
		"parens/issue-16594.scss",
		"scss/scss.scss",
		"trailing-comma/declaration.scss",
	},
}

// Prettier's own SCSS fixtures, tests/format/scss in the fork: 90 files written for the scss parser and
// printer, vendored beside the CSS ones in testdata/prettier/scss. Every file the fork formats must match
// byte for byte, and a file the fork refuses must be refused here too. The one kind set aside is yaml
// front matter, which FormatSCSS refuses as Format does. Every fixture runs under the defaults, and the few in
// prettierScssFixturesUnderOtherOptions under the other option sets.
func TestPrettierScssFixturesMatchTheFork(test *testing.T) {
	test.Parallel()
	fixtures := filepath.Join("testdata", "prettier", "scss")
	var files []string
	walkError := filepath.WalkDir(fixtures, func(path string, entry os.DirEntry, pathError error) error {
		if pathError == nil && !entry.IsDir() && strings.HasSuffix(path, ".scss") {
			files = append(files, path)
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}

	// The oracle's answers, recorded (see oracle_testing), so no JavaScript runs here.
	golden := oracle_testing.Open(test, test.Name())
	for optionsName, options := range formatOptionSets() {
		oracle := golden.Formatter(options)
		compared, matched, rewritten, refusedByBoth, skipped := 0, 0, 0, 0, 0
		for _, file := range fixturesUnder(test, optionsName, files, fixtures, prettierScssFixturesUnderOtherOptions) {
			source, readError := os.ReadFile(file)
			if readError != nil {
				test.Fatal(readError)
			}
			// The shared layer normalizes line endings before any printer runs, as Prettier's core does.
			text := strings.ReplaceAll(string(source), "\r\n", "\n")
			actual, nativeError := FormatScss(text, options, nil)

			// yaml front matter is formatted by the yaml printer, which FormatSCSS cannot reach, so it refuses.
			if strings.HasPrefix(text, "---") && strings.Contains(text[3:], "\n---") {
				if frontMatterRoot, parseError := scssParse(text); parseError == nil &&
					frontMatterRoot.Child("frontMatter").String("language") == "yaml" &&
					strings.TrimSpace(frontMatterRoot.Child("frontMatter").String("value")) != "" {
					if nativeError == nil {
						test.Errorf("%s (%s): yaml front matter was printed instead of refused", file, optionsName)
					}
					skipped++
					continue
				}
			}

			expected := oracle.Format("Probe.scss", text)
			switch {
			case expected.Refused() && nativeError != nil:
				refusedByBoth++
			case expected.Refused():
				test.Errorf(
					"%s (%s): the fork refused it (%v) and FormatSCSS printed it",
					file,
					optionsName,
					expected,
				)
			case nativeError != nil:
				test.Errorf("%s (%s): %v", file, optionsName, nativeError)
			default:
				compared++
				if !expected.Is(text) {
					rewritten++
				}
				if expected.Is(actual) {
					matched++
					// Formatted output formats to itself, or every run rewrites what the last one wrote.
					if again, againError := FormatScss(actual, options, nil); againError != nil || again != actual {
						test.Errorf("%s (%s): formatted again (%v):\n%s", file, optionsName, againError,
							firstDifference(actual, again))
					}
				} else {
					test.Errorf("%s (%s): differs from the fork: %s", file, optionsName, expected.Against(actual))
				}
			}
		}
		// The refusal threshold: an oracle or a printer that refuses everything cannot read as agreement,
		// and fixtures the oracle leaves as written would let an identity printer through. A kept fixture is kept
		// for what it catches, so each must be compared.
		if optionsName == "defaults" && (compared < 80 || rewritten < 60) ||
			optionsName != "defaults" && compared != len(prettierScssFixturesUnderOtherOptions[optionsName]) {
			test.Errorf(
				"%s: only %d fixtures were compared, %d rewritten by the fork (%d refused by both, %d set aside)",
				optionsName,
				compared,
				rewritten,
				refusedByBoth,
				skipped,
			)
		}
		test.Logf(
			"%s: %d of %d fixtures compared match the fork, %d of them rewritten (%d refused by both, %d set aside for yaml front matter)",
			optionsName,
			matched,
			compared,
			rewritten,
			refusedByBoth,
			skipped,
		)
	}
}
