package markdownblocks

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/stage1/cohere/forkanswers"
	"github.com/system-inc/adamic/stage1/cohere/markdownblocks/oracles"
)

// Fixed hash shards keep existing cases in place as repository Markdown grows.
// ADAMIC_TEST_SHARD=i/n selects top-level shards by index modulo n; unset runs all.
const testMarkdownTextSplittingShards = 64

// textSplittingGroup is a run of textSplittingGroups' inputs, in their order, which name names in the fork's
// recording and in a failure.
type textSplittingGroup struct {
	name   string
	inputs []auditInput
}

// textForkLinesLeftOut is the one document of the audit corpus whose lines the fork's recording doesn't answer one by
// one. The document itself is recorded whole, and it holds every word its lines hold and the newlines between them;
// its lines, about 470 KB of answers more, would take the recording past the 1 MB it stays under. Go and the port are
// still held to each other on its lines in every shard.
const textForkLinesLeftOut = "stage1/cohere/markdownblocks/GAPS.md"

// textSplittingGroups is every input the text shards split, in their order and in groups (every), and the part of
// them the fork's recording answers (recorded), from the same enumeration: the audit corpus's texts, the lines of each
// text, every Unicode scalar, the three-atom sequences by their first atom, and the variation-selector sequences.
// recorded is every group whole but for two cuts: the lines of textForkLinesLeftOut, and the scalars, of which it
// keeps those at the edges of the text classes' ranges (textClassEdges). The fork's splitText of every scalar, about
// 1.1 million answers and 35 MB, can't be recorded under the 1 MB a recording stays under.
func textSplittingGroups(test *testing.T, root string) (every, recorded []textSplittingGroup) {
	test.Helper()
	corpus, _ := auditCorpus(test, root)
	textVerifyCorpus(test, corpus)
	every = append(every, textSplittingGroup{name: "the audit corpus", inputs: corpus})
	recorded = append(recorded, every[0])
	for _, input := range corpus {
		group := textSplittingGroup{name: fmt.Sprintf("the lines of %q", input.Name)}
		for index, line := range strings.Split(input.Text, "\n") {
			group.inputs = append(group.inputs, auditInput{Name: fmt.Sprintf("%s:%d", input.Name, index+1), Text: line})
		}
		every = append(every, group)
		if input.Name != textForkLinesLeftOut {
			recorded = append(recorded, group)
		}
	}
	scalars := textSplittingGroup{name: "every Unicode scalar"}
	edges := textSplittingGroup{name: "the scalars at the text classes' range edges"}
	edge := textClassEdges(test, root)
	for code := rune(0); code <= 0x10ffff; code++ {
		if code >= 0xd800 && code <= 0xdfff {
			continue
		}
		input := auditInput{Name: fmt.Sprintf("U+%06X", code), Text: string(code)}
		scalars.inputs = append(scalars.inputs, input)
		if edge[code] {
			edges.inputs = append(edges.inputs, input)
		}
	}
	every = append(every, scalars)
	recorded = append(recorded, edges)
	atoms := []string{"a", "!", "中", "。", "한", "\u3000", "\t", "\n", " ", "\ufe0f", "\U000e0100", "😀", "\U00020000"}
	for _, first := range atoms {
		group := textSplittingGroup{name: fmt.Sprintf("the sequences beginning %+q", first)}
		for _, second := range atoms {
			for _, third := range atoms {
				group.inputs = append(
					group.inputs,
					auditInput{Name: "sequence/" + first + second + third, Text: first + second + third},
				)
			}
		}
		every = append(every, group)
		recorded = append(recorded, group)
	}
	selectors := textSplittingGroup{name: "the variation-selector sequences"}
	for _, point := range []rune{0x2c7, 0x1100, 0x3000, 0x4e00, 0xac00, 0xff10, 0x20000, 0x31350} {
		for _, selector := range []rune{0xfe00, 0xfe0f, 0xe0100, 0xe01ef} {
			for _, suffix := range []string{"", "a", "中", "!", " ", "😀"} {
				text := "a" + string(point) + string(selector) + suffix
				selectors.inputs = append(selectors.inputs, auditInput{Name: "selector/" + text, Text: text})
			}
		}
	}
	every = append(every, selectors)
	recorded = append(recorded, selectors)
	return every, recorded
}

func textSplittingInputs(test *testing.T) (string, []auditInput) {
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	every, _ := textSplittingGroups(test, root)
	var inputs []auditInput
	for _, group := range every {
		inputs = append(inputs, group.inputs...)
	}
	return root, inputs
}

// textClassTable reads the arrays of textClasses.ts, `export const <name>: readonly number[] = [...]`, each a run of
// ranges as first and last code point.
var textClassTable = regexp.MustCompile(`(?s)export const (\w+): readonly number\[\] = \[(.*?)\];`)

// textClassEdges is every Unicode scalar at an edge of a range splitText treats alike, as a set: each range's first
// and last scalar and the scalar on either side of it. The ranges are textClasses.ts' classes (CJK, variation
// selectors, punctuation, Hangul and space separators, generated from cohere's pinned classes_table.go and held to it
// by TestMarkdownTextSplitting_Setup), the Basic Multilingual Plane, where splitText's UTF-16 indexes step by one
// unit, the planes above it, where they step by two, and the surrogates, which are no scalars. A range moved by a
// scalar at either end still changes a recorded answer. A scalar's class changed inside a range, with no edge moved,
// is left to the corpus and the sequences.
func textClassEdges(test *testing.T, root string) map[rune]bool {
	test.Helper()
	ranges := [][2]rune{{0, 0xffff}, {0x10000, 0x10ffff}, {0xd800, 0xdfff}}
	source, readError := os.ReadFile(filepath.Join(root, "stage1/cohere/markdownblocks/textClasses.ts"))
	if readError != nil {
		test.Fatal(readError)
	}
	matches := textClassTable.FindAllStringSubmatch(string(source), -1)
	if len(matches) == 0 {
		test.Fatal("textClasses.ts holds no class table")
	}
	for _, match := range matches {
		var bounds []rune
		for _, field := range strings.FieldsFunc(match[2], func(character rune) bool {
			return character == ',' || character == ' ' || character == '\n'
		}) {
			bound, parseError := strconv.ParseInt(field, 10, 32)
			if parseError != nil {
				test.Fatalf("textClasses.ts' %s holds %q, which is no number: %v", match[1], field, parseError)
			}
			bounds = append(bounds, rune(bound))
		}
		if len(bounds)%2 != 0 {
			test.Fatalf("textClasses.ts' %s holds %d bounds, which pair into no ranges", match[1], len(bounds))
		}
		for index := 0; index < len(bounds); index += 2 {
			ranges = append(ranges, [2]rune{bounds[index], bounds[index+1]})
		}
	}
	edges := map[rune]bool{}
	for _, edge := range ranges {
		for _, code := range []rune{edge[0] - 1, edge[0], edge[1], edge[1] + 1} {
			if code >= 0 && code <= 0x10ffff && (code < 0xd800 || code > 0xdfff) {
				edges[code] = true
			}
		}
	}
	return edges
}

// textBatch is inputs as the lines every splitText driver reads, each text escaped after an x.
func textBatch(inputs []auditInput) []byte {
	escape := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	var batch strings.Builder
	for _, input := range inputs {
		batch.WriteString("x" + escape.Replace(input.Text) + "\n")
	}
	return []byte(batch.String())
}

// textForkAnswers holds what cohere's Prettier fork's splitText answered for every input of textSplittingGroups'
// recorded groups, in one file, a case for each group, relative to this package. With ADAMIC_RECORD_FORK set to a
// directory, TestMarkdownTextSplittingForkAnswers asks the fork in ADAMIC_FORK_BUNDLES instead and records its
// answers into the directory's text, to be committed here.
const textForkAnswers = "oracles/testdata/forkanswers/text"

// textForkFile is the group, and so the file, every text case is recorded in: about 850 KB, under the 1 MB a
// recording's file stays under.
const textForkFile = "tokens"

// textForkOptions is what text_library.mjs asks the fork about each text, the options part of every text answer's key.
const textForkOptions = `text_library.mjs: the fork's splitText of each text, each token's type, kind, CJ and ` +
	`punctuation flags and value`

// textForkQuestion is what the fork is asked for group: the splitText of each of its inputs, as the lines of the batch
// text_library.mjs reads. Its answer is the line it printed for each, every line ending in a newline.
func textForkQuestion(group textSplittingGroup) forkanswers.Question {
	return forkanswers.Question{Options: textForkOptions, Input: string(textBatch(group.inputs))}
}

// TestMarkdownTextSplittingForkAnswers holds Go splitText and the port's, run from source on Node, to what the fork's
// splitText answered, recorded once, for every input of textSplittingGroups' recorded groups. The shards hold the
// port to Go on every input; this is where both meet the fork, which cohere no longer holds.
func TestMarkdownTextSplittingForkAnswers(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	_, recorded := textSplittingGroups(test, root)
	var inputs []auditInput
	for _, group := range recorded {
		inputs = append(inputs, group.inputs...)
	}
	cases := filepath.Join(test.TempDir(), "cases.txt")
	write(test, cases, textBatch(inputs))
	var fork []byte
	if directory := os.Getenv("ADAMIC_RECORD_FORK"); directory != "" {
		fork = textRecordFork(test, recorded, cases, filepath.Join(directory, "text"))
	} else {
		fork = textRecordedFork(test, recorded)
	}
	for _, side := range []struct {
		name   string
		result run
	}{
		{"Go splitText", textExecute(test, nil, oracles.TextGoBuild(test, "go"), cases)},
		{
			"the port's splitText on Node",
			textOnNode(test, filepath.Join(root, "stage1/cohere/markdownblocks/testdata/text_probe.ts"), cases),
		},
	} {
		clean(test, side.name, side.result)
		textForkDisagreements(test, side.name, inputs, side.result.stdout, fork)
	}
	test.Logf("%d splitText sources in %d groups held to the fork's recorded answers", len(inputs), len(recorded))
}

// textForkDisagreements fails the test for each of inputs whose line in got, side's splitText, isn't its line in
// fork, naming up to 20 of them and then how many there are.
func textForkDisagreements(test *testing.T, side string, inputs []auditInput, got, fork []byte) {
	test.Helper()
	gotLines := strings.Split(string(got), "\n")
	forkLines := strings.Split(string(fork), "\n")
	if len(gotLines) != len(inputs)+1 || len(forkLines) != len(inputs)+1 {
		test.Errorf(
			"%d inputs, and %s printed %d answers and the fork %d",
			len(inputs),
			side,
			len(gotLines)-1,
			len(forkLines)-1,
		)
		return
	}
	disagreements := 0
	for index, input := range inputs {
		if gotLines[index] == forkLines[index] {
			continue
		}
		disagreements++
		if disagreements <= 20 {
			test.Errorf(
				"%q: the fork's recorded splitText is %s, and %s's %s",
				input.Name,
				forkLines[index],
				side,
				gotLines[index],
			)
		}
	}
	if disagreements != 0 {
		test.Errorf(
			"%s and the fork's recorded splitText disagree on %d of %d inputs",
			side,
			disagreements,
			len(inputs),
		)
	}
}

// textRecordedFork is the fork's splitText of every input of groups, a line each, read from textForkAnswers.
func textRecordedFork(test *testing.T, groups []textSplittingGroup) []byte {
	test.Helper()
	recording := forkanswers.Open(test, textForkAnswers)
	asked := map[string]forkanswers.Question{}
	for _, group := range groups {
		asked[group.name] = textForkQuestion(group)
	}
	// The test asks every recorded group, so it holds the recording to them all: an answer no group asks fails here.
	recording.RequireExactly(asked)
	var answers strings.Builder
	for _, group := range groups {
		answer, answered := recording.Answer(group.name, asked[group.name])
		switch {
		case !answered:
			// Answer has failed the test already, naming the group.
		case answer.IsRefusal():
			test.Errorf(
				"the fork's recorded answer for %s is %s, and text_library.mjs never refuses",
				group.name,
				answer,
			)
		case strings.Count(*answer.Output, "\n") != len(group.inputs) || !strings.HasSuffix(*answer.Output, "\n"):
			test.Errorf(
				"the fork's recorded answer for %s holds %d lines, and the group %d inputs",
				group.name,
				strings.Count(*answer.Output, "\n"),
				len(group.inputs),
			)
		default:
			answers.WriteString(*answer.Output)
		}
	}
	if test.Failed() {
		test.FailNow()
	}
	return []byte(answers.String())
}

// textRecordFork asks the fork's bundles in ADAMIC_FORK_BUNDLES for the splitText of every line of cases, through
// text_library.mjs, and records its answer for each of groups, whose inputs cases holds in order, into directory,
// which must be new.
func textRecordFork(test *testing.T, groups []textSplittingGroup, cases, directory string) []byte {
	test.Helper()
	bundles := os.Getenv("ADAMIC_FORK_BUNDLES")
	if bundles == "" {
		test.Fatal("ADAMIC_RECORD_FORK records the fork's answers, and ADAMIC_FORK_BUNDLES names no bundles to ask")
	}
	recorder, recorderError := forkanswers.NewRecorder(directory, bundles)
	if recorderError != nil {
		test.Fatal(recorderError)
	}
	result := textExecute(test, nil, "node", "testdata/text_library.mjs", bundles, cases)
	clean(test, "the fork's splitText", result)
	lines := strings.SplitAfter(string(result.stdout), "\n")
	offset := 0
	for _, group := range groups {
		if offset+len(group.inputs) >= len(lines) {
			test.Fatalf("text_library.mjs printed %d answers, too few for %s", len(lines)-1, group.name)
		}
		answer := strings.Join(lines[offset:offset+len(group.inputs)], "")
		offset += len(group.inputs)
		if recordError := recorder.Record(
			textForkFile,
			group.name,
			textForkQuestion(group),
			forkanswers.Printed(answer),
		); recordError != nil {
			test.Fatalf("%s: %v", group.name, recordError)
		}
	}
	if offset != len(lines)-1 || lines[offset] != "" {
		test.Fatalf("text_library.mjs printed %d answers for %d inputs", len(lines)-1, offset)
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	test.Logf("recorded the fork's splitText of %d inputs, %d cases, into %s", offset, len(groups), directory)
	return result.stdout
}

func TestMarkdownTextSplitting_Setup(test *testing.T) {
	test.Parallel()
	textReadySetup(test)
}

func TestMarkdownTextSplittingUnion(test *testing.T) {
	test.Parallel()
	setup := textReadySetup(test)
	stop := textDeadline(test)
	defer stop()
	textVerifyLeaves(test)
	textShardInputs(test, setup.inputs, testMarkdownTextSplittingShards)
}

func textSplittingShard(test *testing.T, shard int) {
	if !textShardSelected(test, shard) {
		test.Skip("assigned to another worker")
	}
	setup := textReadySetup(test)
	configureMarkdownMemory(test)
	markdownMemory.acquire(2)
	test.Cleanup(func() { markdownMemory.release(2) })
	// Shared preparation and admission are complete before the case deadline starts.
	stopDeadline := textDeadline(test)
	defer stopDeadline()
	inputs, products := setup.shards[shard], setup.products
	cases := filepath.Join(test.TempDir(), "cases.txt")
	write(test, cases, textBatch(inputs))
	goBinary := products.goBinary
	want := textExecute(test, nil, goBinary, cases)
	clean(test, "Go splitText", want)
	main := products.main
	binary := products.sanitized
	answer := textExecute(test, []string{"ASAN_OPTIONS=detect_leaks=0"}, binary, cases)
	for _, side := range []struct {
		name   string
		result run
	}{
		{"native", answer},
		{"source Node", textOnNode(test, main, cases)},
		{"backend", textOnNode(test, products.backend, cases)},
	} {
		clean(test, side.name, side.result)
		if textOutputDifferenceError := textOutputDifference(
			inputs,
			side.result.stdout,
			want.stdout,
		); textOutputDifferenceError != nil {
			test.Fatalf("%s: %v", side.name, textOutputDifferenceError)
		}
	}
	if report := textLeakReport(test, products, cases); report != "" {
		test.Fatal(report)
	}
	for _, testCase := range []struct{ name, file, from, to string }{
		{"fake whitespace", "textTokens.ts", "!between &&", "between &&"},
		{"Hangul kind", "splitText.ts", "tokens.word(text, 'k-letter', false", "tokens.word(text, 'cj-letter', false"},
		{
			"variation selector",
			"splitText.ts",
			"if(inRanges(selector, variationSelectorRanges))",
			"if(!inRanges(selector, variationSelectorRanges))",
		},
	} {
		func() {
			scratch := test.TempDir()
			if createDirectoryError := os.Mkdir(
				filepath.Join(scratch, "testdata"),
				0o755,
			); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			for _, fileName := range []string{
				"splitText.ts",
				"textTokens.ts",
				"textClasses.ts",
				"emojiMatcher.ts",
				"widthTables.ts",
				"widthRuneRanges.ts",
				"codec.ts",
				"testdata/text_probe.ts",
			} {
				content, readError := os.ReadFile(fileName)
				if readError != nil {
					test.Fatal(readError)
				}
				if fileName == testCase.file {
					if strings.Count(string(content), testCase.from) != 1 {
						test.Fatal("mutation anchor")
					}
					content = []byte(strings.Replace(string(content), testCase.from, testCase.to, 1))
				}
				write(test, filepath.Join(scratch, fileName), content)
			}
			run := textOnNode(test, filepath.Join(scratch, "testdata/text_probe.ts"), cases)
			clean(test, testCase.name, run)
			if textShardFor(textMutantWitness(testCase.name), testMarkdownTextSplittingShards) == shard &&
				bytes.Equal(run.stdout, want.stdout) {
				test.Fatal("survived")
			}
			if !bytes.Equal(run.stdout, want.stdout) {
				test.Logf("%s caught in shard-%03d by observable token fields", testCase.name, shard)
			}
		}()
	}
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
				run := textExecute(test, nil, side.command, side.arguments...)
				clean(test, side.name, run)
				equal(test, side.name, run.stdout, want.stdout)
			}
			test.Logf(
				"%s %.1f texts/s, startup, decoding and output included",
				side.name,
				float64(3*len(inputs))/time.Since(started).Seconds(),
			)
		}
	} else {
		result := textExecute(test, nil, products.release, cases)
		clean(test, "release splitText", result)
		equal(test, "release splitText", result.stdout, want.stdout)
	}
	test.Logf("%d splitText sources in shard-%03d", len(inputs), shard)
}
