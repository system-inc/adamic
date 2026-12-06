package markdown_blocks

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
)

// grainDecodeForkAnswers holds what cohere's Prettier fork decoded for the inputs grainDecodeCorpus asks it, a file
// for each group of them, relative to stage1/cohere/markdown_blocks. It sits beside the width oracle's recording in
// oracles/testdata, out of this package's testdata, whose whole directory keys every grain family's Go oracle: a
// recording there would rebuild them all whenever it changed. With ADAMIC_RECORD_FORK set to a directory, the union
// test asks the fork in ADAMIC_FORK_BUNDLES instead and records its answers into the directory's decode, to be
// committed here.
const grainDecodeForkAnswers = "oracles/testdata/forkanswers/decode"

// grainDecodeForkOptions is what decode_library.mjs asks the fork about each input, the options part of every answer's
// key.
const grainDecodeForkOptions = "decode_library.mjs: the markdown bundle's private decodeString, " +
	"micromark-util-decode-string, on the input"

// grainDecodeUnescape reads back a line of the decoders' output, which escapes a backslash, a newline, a carriage
// return and a tab, as the text decoded.
var grainDecodeUnescape = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\r`, "\r", `\t`, "\t")

// grainDecodeSampledEntities are the entities whose five other forms the fork is asked, beside every entity's own
// reference. Those forms test the scan around a reference: an escape before it, no semicolon, an unknown longer name,
// an ampersand before it, and text on either side. What they test turns on a name's length and case and on what its
// text holds, never on which entity it is, so a few chosen by those stand for all.
var grainDecodeSampledEntities = map[string]bool{
	// The texts that are reference or escape syntax, or that the line protocol escapes.
	"AMP": true, "amp": true, "num": true, "semi": true, "bsol": true, "NewLine": true, "Tab": true,
	// Each table's shortest and longest name, the port keeping the upper-case names in a table of their own.
	// CounterClockwiseContourIntegral is 31 letters, the bound, so its unknown longer form is past it.
	"DD": true, "CounterClockwiseContourIntegral": true, "ac": true, "leftrightsquigarrow": true,
	// A text past the Basic Multilingual Plane, a text of two code points, and a name holding digits.
	"Afr": true, "NotEqualTilde": true, "blk12": true,
}

// grainDecodeNumericEdges are the code points whose decimal and hexadecimal references the fork is asked. The fork's
// numeric decoder, micromark-util-decode-numeric-character-reference (Rr in the markdown bundle), decodes the code
// points in these ranges to U+FFFD and every other one to itself, so a reference decodes alike all through a range or
// a gap between two: each range's first and last code point, and the one on either side, are kept, and a range moved
// by one at either end changes a recorded answer. The decoder never reads a reference past seven decimal digits or six
// hexadecimal ones, which the edge inputs hold.
func grainDecodeNumericEdges() map[int]bool {
	ranges := [][2]int{
		{0x0, 0x8},
		{0xB, 0xB},
		{0xE, 0x1F},
		{0x7F, 0x9F},
		{0xD800, 0xDFFF},
		{0xFDD0, 0xFDEF},
	}
	// Each plane's last two code points are noncharacters.
	for plane := 0; plane <= 0x10; plane++ {
		ranges = append(ranges, [2]int{plane<<16 | 0xFFFE, plane<<16 | 0xFFFF})
	}
	edges := map[int]bool{}
	for _, edge := range ranges {
		for _, code := range []int{edge[0] - 1, edge[0], edge[1], edge[1] + 1} {
			if code >= 0 {
				edges[code] = true
			}
		}
	}
	// Past the top of Unicode, 0x10FFFF, every reference decodes to U+FFFD: the last plane's edges hold 0x10FFFF and
	// 0x110000, the first past it.
	return edges
}

// grainDecodeCorpus is the decode test's inputs, and the group each input the fork is asked is recorded in.
type grainDecodeCorpus struct {
	inputs   []auditInput
	files    int
	entities int
	// compact is how many inputs come before the numeric sweep, the ones the mutant shards decode.
	compact int
	// forkGroups is, by name, the group of each input the fork is asked. The other inputs are held to Go alone: the
	// fork's answers to all of them, 2.24 million, are far past a recording's file, and the inputs the fork is asked
	// still fail on every edge where its decoding turns (grainDecodeSampledEntities, grainDecodeNumericEdges).
	forkGroups map[string]string
}

// grainDecodeForkQuestion is what the fork is asked for input.
func grainDecodeForkQuestion(input auditInput) fork_answers.Question {
	return fork_answers.Question{Options: grainDecodeForkOptions, Input: input.Text}
}

// grainDecodeBatch is inputs as the decoders read them, a line each, escaped.
func grainDecodeBatch(inputs []auditInput) []byte {
	escape := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	var batch strings.Builder
	for _, input := range inputs {
		batch.WriteString("x" + escape.Replace(input.Text) + "\n")
	}
	return []byte(batch.String())
}

func grainDecodeInputs(test *testing.T) grainDecodeCorpus {
	// Reads: stage1/cohere/markdown_blocks/oracles/testdata/auditcorpus/*
	// Reads: cohere
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	corpus := grainDecodeCorpus{forkGroups: map[string]string{}}
	// add appends input, recording it in group when the fork is asked it, and never when group is empty.
	add := func(group string, input auditInput) {
		corpus.inputs = append(corpus.inputs, input)
		if group == "" {
			return
		}
		if earlier, asked := corpus.forkGroups[input.Name]; asked {
			test.Fatalf("two inputs the fork is asked are named %q, in %s and %s", input.Name, earlier, group)
		}
		corpus.forkGroups[input.Name] = group
	}
	documents, files := auditCorpus(test, root)
	corpus.files = files
	for _, input := range documents {
		add("corpus", input)
	}
	// cohere's entity table is a map literal in each of its parts, joined in entities_table.go.
	parts, globError := filepath.Glob(
		filepath.Join(root, "cohere/internal/format/markdown/micromark/entities_table_part_*.go"),
	)
	if globError != nil {
		test.Fatal(globError)
	}
	if len(parts) == 0 {
		test.Fatal("cohere's micromark package holds no entities_table_part_*.go, the parts of its entity table")
	}
	seen := map[string]bool{}
	for _, part := range parts {
		tree, parseFileError := parser.ParseFile(token.NewFileSet(), part, nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		ast.Inspect(tree, func(node ast.Node) bool {
			pair, ok := node.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			key, isLiteral := pair.Key.(*ast.BasicLit)
			if !isLiteral {
				test.Fatalf("an entity key in %s isn't a string literal: %T", part, pair.Key)
			}
			name, unquoteError := strconv.Unquote(key.Value)
			if unquoteError != nil {
				test.Fatal(unquoteError)
			}
			if seen[name] {
				test.Fatalf("%s names the entity %s, which another part of the table names too", part, name)
			}
			seen[name] = true
			add("entities", auditInput{Name: "entity/&" + name + ";", Text: "&" + name + ";"})
			group := ""
			if grainDecodeSampledEntities[name] {
				group = "entity_forms"
			}
			for _, text := range []string{
				"\\&" + name + ";",
				"&" + name,
				"&" + name + "X;",
				"&&" + name + ";;",
				"a&" + name + ";中",
			} {
				add(group, auditInput{Name: "entity/" + text, Text: text})
			}
			corpus.entities++
			return false
		})
	}
	for name := range grainDecodeSampledEntities {
		if !seen[name] {
			test.Fatalf("cohere's entity table holds no %s, which the fork is asked in every form", name)
		}
	}
	for _, text := range []string{
		"",
		"&#;",
		"&#x;",
		"&#X;",
		"&;",
		"&unknown;",
		"&#12345678;",
		"&#x1234567;",
		"&" + strings.Repeat("a", 32) + ";",
		"&amp;copy;",
		"\\\\&amp;",
		"\\&#65;",
		"&#8;",
		"&#0000000;",
		"&#x000000;",
		"&#x0000000;",
		"&#00000000;",
		"&#9999999;",
		"&#xFFFFFF;",
		// The most digits a reference takes, and one more, leading zeros counted, on a code point that decodes.
		"&#0000065;",
		"&#00000065;",
		"&#x000041;",
		"&#x0000041;",
		// The hexadecimal form's other cases: an upper-case X, and lower-case digits.
		"&#X41;",
		"&#xe9;",
	} {
		add("edges", auditInput{Name: "edge/" + text, Text: text})
	}
	for code := 0; code < 256; code++ {
		text := "a\\" + string(rune(code)) + "&amp;中"
		add("escapes", auditInput{Name: fmt.Sprintf("escape/%d", code), Text: text})
	}
	corpus.compact = len(corpus.inputs)
	edges := grainDecodeNumericEdges()
	for code := 0; code <= 0x110020; code++ {
		group := ""
		if edges[code] {
			group = "numeric"
		}
		for _, text := range []string{fmt.Sprintf("&#%d;", code), fmt.Sprintf("&#x%X;", code)} {
			add(group, auditInput{Name: "numeric/" + text, Text: text})
		}
	}
	return corpus
}

// grainDecodeForkSide holds Go's decoding of each of inputs the fork is asked, want's line for it, to the fork's
// recorded answer, naming up to 20 inputs where the two part, and says how many it compared. With ADAMIC_RECORD_FORK
// set it compares none, since the union test is recording the answers.
func grainDecodeForkSide(test *testing.T, corpus grainDecodeCorpus, inputs []auditInput, want []byte) int {
	test.Helper()
	if os.Getenv("ADAMIC_RECORD_FORK") != "" {
		test.Log("recording: the union test records the fork's answers, and this shard compares none of them")
		return 0
	}
	lines := strings.Split(string(want), "\n")
	if len(lines) != len(inputs)+1 || lines[len(inputs)] != "" {
		test.Fatalf("%d inputs, and Go decoded %d lines", len(inputs), len(lines)-1)
	}
	recording := fork_answers.Open(test, grainDecodeForkAnswers)
	compared, parted := 0, 0
	for index, input := range inputs {
		if _, asked := corpus.forkGroups[input.Name]; !asked {
			continue
		}
		answer, recorded := recording.Answer(input.Name, grainDecodeForkQuestion(input))
		if !recorded {
			// Answer has failed the test already, naming the input.
			continue
		}
		compared++
		decoded := grainDecodeUnescape.Replace(lines[index])
		if answer.Matches(decoded) {
			continue
		}
		parted++
		if parted <= 20 {
			test.Errorf("%q: Go's decoding is ours, and %s", input.Name, answer.Against(decoded))
		}
	}
	if parted > 20 {
		test.Errorf("the fork's recorded decoding and Go's part on %d inputs in all", parted)
	}
	if test.Failed() {
		test.FailNow()
	}
	return compared
}

// grainDecodeRecordFork asks the fork's bundles in ADAMIC_FORK_BUNDLES to decode every input of corpus it is asked,
// through decode_library.mjs, and records each answer into directory, which must be new.
func grainDecodeRecordFork(test *testing.T, corpus grainDecodeCorpus, directory string) {
	test.Helper()
	bundles := os.Getenv("ADAMIC_FORK_BUNDLES")
	if bundles == "" {
		test.Fatal("ADAMIC_RECORD_FORK records the fork's answers, and ADAMIC_FORK_BUNDLES names no bundles to ask")
	}
	recorder, recorderError := fork_answers.NewRecorder(directory, bundles)
	if recorderError != nil {
		test.Fatal(recorderError)
	}
	var asked []auditInput
	for _, input := range corpus.inputs {
		if _, isAsked := corpus.forkGroups[input.Name]; isAsked {
			asked = append(asked, input)
		}
	}
	cases := filepath.Join(test.TempDir(), "cases.txt")
	write(test, cases, grainDecodeBatch(asked))
	result := grainExecute(test, nil, "node", "testdata/decode_library.mjs", bundles, cases)
	clean(test, "the fork's decodeString", result)
	lines := strings.Split(string(result.stdout), "\n")
	if len(lines) != len(asked)+1 || lines[len(asked)] != "" {
		test.Fatalf("decode_library.mjs printed %d lines for %d inputs", len(lines)-1, len(asked))
	}
	for index, input := range asked {
		if recordError := recorder.Record(
			corpus.forkGroups[input.Name],
			input.Name,
			grainDecodeForkQuestion(input),
			fork_answers.Printed(grainDecodeUnescape.Replace(lines[index])),
		); recordError != nil {
			test.Fatal(recordError)
		}
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	test.Logf("recorded the fork's decoding of %d inputs into %s", len(asked), directory)
}

func runGrainDecode(test *testing.T, shard int) {
	products := grainReady(test, "decode")
	if shard == 11 {
		generator := grainGenerator(test, "decode")
		formatter := grainTool(test, "formatter")
		stop := grainOwn(test)
		defer stop()
		grainRegenerate(test, "decode", generator, formatter)
		grainPlanted(test)
		return
	}
	stop := grainOwn(test)
	defer stop()
	corpus := grainDecodeInputs(test)
	inputs, files := corpus.inputs, corpus.files
	if shard >= grainCorpusShards {
		inputs = inputs[:corpus.compact]
	}
	if shard < grainCorpusShards {
		inputs = grainSelect(inputs, shard)
		files = (files + grainCorpusShards - 1 - shard) / grainCorpusShards
		if len(inputs) == 0 {
			grainPlanted(test)
			test.Log("empty corpus group")
			return
		}
	}
	grainPlanted(test)

	dir := test.TempDir()
	cases := filepath.Join(dir, "cases.txt")
	write(test, cases, grainDecodeBatch(inputs))
	goBinary := products.goBinary

	want := grainExecute(test, nil, goBinary, cases)
	clean(test, "Go decoder", want)
	main := products.main
	forkCompared := 0
	if shard < grainCorpusShards {
		answer := grainExecute(test, []string{"ASAN_OPTIONS=detect_leaks=0"}, products.sanitized, cases)

		for _, side := range []struct {
			name   string
			result run
		}{
			{"native decoder", answer},
			{"source Node", grainNode(test, main, cases)},
			{"backend", grainNode(test, products.backend, cases)},
		} {
			clean(test, side.name, side.result)
			if grainDifference(side.result.stdout, want.stdout) != nil {
				actual := strings.Split(string(side.result.stdout), "\n")
				expected := strings.Split(string(want.stdout), "\n")
				for index, line := range expected {
					if index >= len(actual) || actual[index] != line {
						test.Fatalf(
							"%s mismatch %d %q: got %q want %q",
							side.name,
							index,
							inputs[index].Name,
							actual[index],
							line,
						)
					}
				}
			}
		}
		if report := grainLeaks(test, products, cases); report != "" {
			test.Fatal(report)
		}
		// Last, so a red here says the port agreed with Go and Go parted from the fork: a drift the two share, as a
		// change to cohere's tables that the port's generated tables follow, shows only here.
		forkCompared = grainDecodeForkSide(test, corpus, inputs, want.stdout)
	}
	mutantCases, mutantWant := cases, want

	for mutationIndex, testCase := range []struct{ name, from, to string }{
		{"numeric replacement", "code < 9 ||", "code < 8 ||"},
		{"hex digit bound", "hexadecimal ? 6 : 7", "hexadecimal ? 7 : 7"},
		{"escape punctuation", "code >= 33 && code <= 47", "code >= 34 && code <= 47"},
	} {
		if shard != grainCorpusShards+mutationIndex {
			continue
		}
		func(test *testing.T) {
			scratch := test.TempDir()
			if createDirectoryError := os.Mkdir(
				filepath.Join(scratch, "testdata"),
				0o755,
			); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			for _, file := range []string{
				"decodeString.ts",
				"upperEntityNames.ts",
				"upperEntityValues.ts",
				"lowerEntityNames.ts",
				"lowerEntityValues.ts",
				"codec.ts",
				"testdata/decode_probe.ts",
			} {
				content, readError := os.ReadFile(file)
				if readError != nil {
					test.Fatal(readError)
				}
				if file == "decodeString.ts" {
					if strings.Count(string(content), testCase.from) != 1 {
						test.Fatal("mutation anchor")
					}
					content = []byte(strings.Replace(string(content), testCase.from, testCase.to, 1))
				}
				write(test, filepath.Join(scratch, file), content)
			}
			result := grainNode(test, filepath.Join(scratch, "testdata/decode_probe.ts"), mutantCases)
			clean(test, testCase.name, result)
			if bytes.Equal(result.stdout, mutantWant.stdout) {
				test.Fatal("survived")
			}
			test.Log("caught by decoded bytes")
		}(test)
	}
	if shard < grainCorpusShards {

		if os.Getenv("ADAMIC_MARKDOWN_BENCH") != "" {
			fast := products.release

			for _, side := range []struct {
				name, command string
				arguments     []string
			}{
				{"Go", goBinary, []string{cases}},
				{"native", fast, []string{cases}},
			} {
				started := time.Now()
				for index := 0; index < 3; index++ {
					result := grainExecute(test, nil, side.command, side.arguments...)
					clean(test, side.name, result)
					equal(test, side.name, result.stdout, want.stdout)
				}
				test.Logf(
					"%s %.1f texts/s, startup, decoding, serialization and stdout included",
					side.name,
					float64(3*len(inputs))/time.Since(started).Seconds(),
				)
			}
		} else {
			result := grainExecute(test, nil, products.release, cases)
			clean(test, "release decoder", result)
			equal(test, "release decoder", result.stdout, want.stdout)
		}
		test.Logf(
			"%d source strings: %d repository files, %d named entities in six contexts, 256 escape units, all numeric code points in decimal/hex plus boundaries; %d held to the fork's recorded answers",
			len(inputs),
			files,
			corpus.entities,
			forkCompared,
		)

	}

}

func TestMarkdownSourceDecoding_000(test *testing.T) { test.Parallel(); runGrainDecode(test, 0) }

func TestMarkdownSourceDecoding_001(test *testing.T) { test.Parallel(); runGrainDecode(test, 1) }

func TestMarkdownSourceDecoding_002(test *testing.T) { test.Parallel(); runGrainDecode(test, 2) }

func TestMarkdownSourceDecoding_003(test *testing.T) { test.Parallel(); runGrainDecode(test, 3) }

func TestMarkdownSourceDecoding_004(test *testing.T) { test.Parallel(); runGrainDecode(test, 4) }

func TestMarkdownSourceDecoding_005(test *testing.T) { test.Parallel(); runGrainDecode(test, 5) }

func TestMarkdownSourceDecoding_006(test *testing.T) { test.Parallel(); runGrainDecode(test, 6) }

func TestMarkdownSourceDecoding_007(test *testing.T) { test.Parallel(); runGrainDecode(test, 7) }

func TestMarkdownSourceDecoding_008(test *testing.T) { test.Parallel(); runGrainDecode(test, 8) }

func TestMarkdownSourceDecoding_009(test *testing.T) { test.Parallel(); runGrainDecode(test, 9) }

func TestMarkdownSourceDecoding_010(test *testing.T) { test.Parallel(); runGrainDecode(test, 10) }

func TestMarkdownSourceDecoding_011(test *testing.T) { test.Parallel(); runGrainDecode(test, 11) }

// TestMarkdownSourceDecodingUnion holds the shards to every input, each once, and the fork's recording to every input
// the fork is asked (fork_answers' RequireExactly), so an input dropped or changed leaves no answer behind that
// compares against nothing. With ADAMIC_RECORD_FORK set it records the fork's answers instead.
func TestMarkdownSourceDecodingUnion(test *testing.T) {
	test.Parallel()
	corpus := grainDecodeInputs(test)
	grainUnion(test, corpus.inputs, 12, "TestMarkdownSourceDecoding", "runGrainDecode")
	if directory := os.Getenv("ADAMIC_RECORD_FORK"); directory != "" {
		grainDecodeRecordFork(test, corpus, filepath.Join(directory, "decode"))
		return
	}
	asked := map[string]fork_answers.Question{}
	for _, input := range corpus.inputs {
		if _, isAsked := corpus.forkGroups[input.Name]; isAsked {
			asked[input.Name] = grainDecodeForkQuestion(input)
		}
	}
	fork_answers.Open(test, grainDecodeForkAnswers).RequireExactly(asked)
}
