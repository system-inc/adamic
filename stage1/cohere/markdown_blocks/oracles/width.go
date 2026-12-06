package oracles

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
)

// grainWidthGroup is a run of GrainWidthInputs' inputs, in their order, whose widths the fork's recording answers as
// one question, which name names in a failure.
type grainWidthGroup struct {
	name   string
	inputs []AuditInput
}

// grainWidthGroups is GrainWidthInputs' inputs in their order and in groups, about 29,000 in 114: the audit corpus's
// texts, the lines of each text, the scalars at the edges of the width tables' ranges, the three-atom sequences by
// their first atom, and the long sequences. An input added or changed leaves only its own group unrecorded.
func grainWidthGroups(test *testing.T, root string) ([]grainWidthGroup, int) {
	test.Helper()
	corpus, files := AuditCorpus(test, root)
	groups := []grainWidthGroup{{name: "the audit corpus", inputs: corpus}}
	for _, input := range corpus {
		group := grainWidthGroup{name: fmt.Sprintf("the lines of %q", input.Name)}
		for index, line := range strings.Split(input.Text, "\n") {
			group.inputs = append(group.inputs, AuditInput{Name: fmt.Sprintf("%s:%d", input.Name, index+1), Text: line})
		}
		groups = append(groups, group)
	}
	// The ranges StringWidth treats alike are wideRanges in widthTables.ts and the emoji matchers' rune classes in
	// widthRuneRanges.ts, both generated from cohere's pinned string_width_generated.go (TestMarkdownUnicodeWidths_011
	// holds them to it), and the zero-width ranges StringWidth names in its code. The fork's width of every scalar,
	// about 1.1 million answers, can't be recorded under the 1 MB a public repository takes, so the scalars kept are
	// the ones a range moved by a scalar at either end changes the width of. A scalar's width changed inside a range,
	// with no edge moved, is left to the corpus and the sequences.
	edges := grainWidthGroup{name: "the scalars at the width tables' range edges"}
	for _, code := range RangeEdges(
		test,
		root,
		[][2]rune{{0, 0x1f}, {0x7f, 0x9f}, {0x300, 0x36f}, {0xfe00, 0xfe0f}},
		[]RangeTable{{File: "widthTables.ts", Array: "wideRanges"}, {File: "widthRuneRanges.ts"}},
	) {
		edges.inputs = append(edges.inputs, AuditInput{Name: fmt.Sprintf("U+%06X", code), Text: string(code)})
	}
	groups = append(groups, edges)
	atoms := []string{
		"a",
		"\x7f",
		"中",
		"α",
		"\u0300",
		"\ufe0f",
		"\ufe0e",
		"\u200d",
		"©",
		"❤",
		"☀",
		"😀",
		"👩",
		"👨",
		"🧑",
		"🤝",
		"🏳",
		"🏴",
		"🇦",
		"🇿",
		"🏽",
		"🏻",
		"⚕",
		"♂",
		"♀",
		"1",
		"#",
		"\u20e3",
		"🦯",
		"➡",
	}
	for _, first := range atoms {
		group := grainWidthGroup{name: fmt.Sprintf("the sequences beginning %+q", first)}
		for _, second := range atoms {
			for _, third := range atoms {
				group.inputs = append(
					group.inputs,
					AuditInput{Name: "sequence/" + first + second + third, Text: first + second + third},
				)
			}
		}
		groups = append(groups, group)
	}
	long := grainWidthGroup{name: "the long sequences"}
	for _, text := range []string{
		"👩🏽‍⚕️",
		"👨🏻‍❤️‍💋‍👨🏿",
		"🏴\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f",
		"👩‍👩‍👧‍👦",
		"🏳️‍🌈",
		"🧑🏿‍🦽‍➡️",
		"a\x7f",
		"中\x7f",
	} {
		long.inputs = append(long.inputs, AuditInput{Name: "long/" + text, Text: text})
	}
	return append(groups, long), files
}

func GrainWidthInputs(test *testing.T) (string, []AuditInput, int) {
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	groups, files := grainWidthGroups(test, root)
	var inputs []AuditInput
	for _, group := range groups {
		inputs = append(inputs, group.inputs...)
	}
	return root, inputs, files
}

func GrainWidthBatch(inputs []AuditInput) []byte {
	escape := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	var batch strings.Builder
	for _, input := range inputs {
		batch.WriteString("x" + escape.Replace(input.Text) + "\n")
	}
	return []byte(batch.String())
}

// grainWidthForkAnswers holds what cohere's Prettier fork answered for the width of every one of GrainWidthInputs'
// inputs, in one file, a case for each of grainWidthGroups' groups, relative to stage1/cohere/markdown_blocks, where
// both test binaries run. With ADAMIC_RECORD_FORK set to a directory, the owner's product test asks the fork in
// ADAMIC_FORK_BUNDLES instead and records its answers into the directory's width, to be committed here.
const grainWidthForkAnswers = "oracles/testdata/forkanswers/width"

// grainWidthForkFile is the group, and so the file, every width case is recorded in: a case for each group of
// inputs, about 100 KB in all, under the 1 MB a recording's file stays under.
const grainWidthForkFile = "widths"

// grainWidthForkOptions is what width_fork.mjs asks the fork about each text, the options part of every width
// answer's key.
const grainWidthForkOptions = `width_fork.mjs: the least printWidth at which group(["@", text, line, "@"]) prints ` +
	`flat, less 3, at tabWidth 4`

// grainWidthQuestion is what the fork is asked for group: the width of each of its inputs, as the lines of the batch
// width_fork.mjs reads. Its answer is the line it printed for each, every line ending in a newline.
func grainWidthQuestion(group grainWidthGroup) fork_answers.Question {
	return fork_answers.Question{Options: grainWidthForkOptions, Input: string(GrainWidthBatch(group.inputs))}
}

// GrainWidthFullAnswers is Go StringWidth's width and the fork's for every one of GrainWidthInputs' inputs, a line
// each, as goBinary and width_fork.mjs print them. Go's are a product keyed by the Go oracle's bytes and the whole
// batch, one run every caller shares. The fork's are read from its recording, and held to Go's here, so a recorded
// answer that changed fails every caller, naming its input.
func GrainWidthFullAnswers(test *testing.T, goBinary string) ([]byte, []byte) {
	test.Helper()
	groups, _ := grainWidthGroups(test, root(test))
	var inputs []AuditInput
	for _, group := range groups {
		inputs = append(inputs, group.inputs...)
	}
	batch := GrainWidthBatch(inputs)
	goWidths := grainWidthGoAnswers(test, goBinary, batch)
	var forkWidths []byte
	if directory := os.Getenv("ADAMIC_RECORD_FORK"); directory != "" && oracleProducer {
		forkWidths = grainWidthRecordFork(test, groups, batch, filepath.Join(directory, "width"))
	} else {
		forkWidths = grainWidthRecordedFork(test, groups)
	}
	goLines := strings.Split(string(goWidths), "\n")
	forkLines := strings.Split(string(forkWidths), "\n")
	if len(goLines) != len(inputs)+1 || len(forkLines) != len(inputs)+1 {
		test.Fatalf(
			"%d inputs, and Go StringWidth printed %d widths and the fork %d",
			len(inputs),
			len(goLines)-1,
			len(forkLines)-1,
		)
	}
	disagreements := 0
	for index, input := range inputs {
		if forkLines[index] == goLines[index] {
			continue
		}
		disagreements++
		if disagreements <= 20 {
			test.Errorf(
				"%q: the fork's recorded width is %s, and Go StringWidth's %s",
				input.Name,
				forkLines[index],
				goLines[index],
			)
		}
	}
	if disagreements != 0 {
		test.Fatalf(
			"the fork's recorded widths and Go StringWidth's disagree on %d of %d inputs",
			disagreements,
			len(inputs),
		)
	}
	return goWidths, forkWidths
}

// grainWidthGoAnswers is Go StringWidth's width for each line of batch, as goBinary prints them, kept as a product.
func grainWidthGoAnswers(test *testing.T, goBinary string, batch []byte) []byte {
	test.Helper()
	binary, readError := os.ReadFile(goBinary)
	if readError != nil {
		test.Fatal(readError)
	}
	inputs := build_cache.Inputs{
		Name: "markdown-grain-width-go-answers",
		Files: []string{
			"stage1/cohere/markdown_blocks/oracles/corpus.go",
			"stage1/cohere/markdown_blocks/oracles/oracles.go",
			"stage1/cohere/markdown_blocks/oracles/preflight_product_budget.go",
			"stage1/cohere/markdown_blocks/oracles/preflight_products.go",
			"stage1/cohere/markdown_blocks/oracles/range_edges.go",
			"stage1/cohere/markdown_blocks/oracles/text.go",
			"stage1/cohere/markdown_blocks/oracles/width.go",
		},
		Flags: []string{
			fmt.Sprintf("oracle-sha256=%x", sha256.Sum256(binary)),
			fmt.Sprintf("cases-sha256=%x", sha256.Sum256(batch)),
		},
		Toolchain: []string{runtime.GOOS, runtime.GOARCH},
	}
	directory := oracleProduct(test, inputs, func(directory string) (productError error) {
		scratch, temporaryDirectoryError := os.MkdirTemp("", "markdown-width-cases-")
		if temporaryDirectoryError != nil {
			return temporaryDirectoryError
		}
		defer func() { productError = errors.Join(productError, os.RemoveAll(scratch)) }()
		cases := filepath.Join(scratch, "cases.txt")
		if writeError := os.WriteFile(cases, batch, 0o644); writeError != nil {
			return writeError
		}
		result, executeError := execute(test.Context(), nil, goBinary, cases)
		if executeError != nil {
			return executeError
		}
		if result.exitCode != 0 || len(result.stderr) > 0 {
			return fmt.Errorf("Go StringWidth exit %d stderr %s", result.exitCode, result.stderr)
		}
		return os.WriteFile(filepath.Join(directory, "go.txt"), result.stdout, 0o644)
	})
	widths, readError := os.ReadFile(filepath.Join(directory, "go.txt"))
	if readError != nil {
		test.Fatal(readError)
	}
	return widths
}

// grainWidthRecordedFork is the fork's width for every input of groups, a line each, read from grainWidthForkAnswers.
func grainWidthRecordedFork(test *testing.T, groups []grainWidthGroup) []byte {
	test.Helper()
	recording := fork_answers.Open(test, grainWidthForkAnswers)
	asked := map[string]fork_answers.Question{}
	for _, group := range groups {
		asked[group.name] = grainWidthQuestion(group)
	}
	// Every caller asks every group, so each holds the recording to them all: an answer no group asks fails here.
	recording.RequireExactly(asked)
	var widths strings.Builder
	for _, group := range groups {
		answer, recorded := recording.Answer(group.name, asked[group.name])
		switch {
		case !recorded:
			// Answer has failed the test already, naming the group.
		case answer.IsRefusal():
			test.Errorf("the fork's recorded answer for %s is %s, and width_fork.mjs never refuses", group.name, answer)
		case strings.Count(*answer.Output, "\n") != len(group.inputs) || !strings.HasSuffix(*answer.Output, "\n"):
			test.Errorf(
				"the fork's recorded answer for %s holds %d lines, and the group %d inputs",
				group.name,
				strings.Count(*answer.Output, "\n"),
				len(group.inputs),
			)
		default:
			widths.WriteString(*answer.Output)
		}
	}
	if test.Failed() {
		test.FailNow()
	}
	return []byte(widths.String())
}

// grainWidthRecordFork asks the fork's bundles in ADAMIC_FORK_BUNDLES for the width of every line of batch, through
// width_fork.mjs, and records its answer for each of groups into directory, which must be new.
func grainWidthRecordFork(test *testing.T, groups []grainWidthGroup, batch []byte, directory string) []byte {
	test.Helper()
	bundles := os.Getenv("ADAMIC_FORK_BUNDLES")
	if bundles == "" {
		test.Fatal("ADAMIC_RECORD_FORK records the fork's answers, and ADAMIC_FORK_BUNDLES names no bundles to ask")
	}
	recorder, recorderError := fork_answers.NewRecorder(directory, bundles)
	if recorderError != nil {
		test.Fatal(recorderError)
	}
	cases := filepath.Join(test.TempDir(), "cases.txt")
	if writeError := os.WriteFile(cases, batch, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	result, executeError := execute(test.Context(), nil, "node", "testdata/width_fork.mjs", bundles, cases)
	if executeError != nil {
		test.Fatal(executeError)
	}
	if result.exitCode != 0 || len(result.stderr) > 0 {
		test.Fatalf("width_fork.mjs exit %d stderr %s", result.exitCode, result.stderr)
	}
	lines := strings.SplitAfter(string(result.stdout), "\n")
	offset := 0
	for _, group := range groups {
		if offset+len(group.inputs) >= len(lines) {
			test.Fatalf("width_fork.mjs printed %d widths, too few for %s", len(lines)-1, group.name)
		}
		answer := strings.Join(lines[offset:offset+len(group.inputs)], "")
		offset += len(group.inputs)
		if recordError := recorder.Record(
			grainWidthForkFile,
			group.name,
			grainWidthQuestion(group),
			fork_answers.Printed(answer),
		); recordError != nil {
			test.Fatalf("%s: %v", group.name, recordError)
		}
	}
	if offset != len(lines)-1 || lines[offset] != "" {
		test.Fatalf("width_fork.mjs printed %d widths for %d inputs", len(lines)-1, offset)
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	test.Logf("recorded the fork's widths of %d inputs, %d cases, into %s", offset, len(groups), directory)
	return result.stdout
}

func GrainMarkdownWidthFullAnswers(test *testing.T) ([]byte, []byte) {
	test.Helper()
	return GrainWidthFullAnswers(test, GrainGoOracle(test, "width"))
}
