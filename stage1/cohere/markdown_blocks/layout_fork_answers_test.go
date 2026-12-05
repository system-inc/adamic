package markdown_blocks

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
	"github.com/system-inc/adamic/stage1/cohere/markdown_blocks/oracles"
)

// layoutForkAnswers holds what cohere's Prettier fork answered for the documents of the six layout families (list,
// quote, structure, table, whitespace and leaf composition), relative to stage1/cohere/markdown_blocks, where the test
// binary runs. The families ask the fork the same questions of the same documents, each cutting them into shards its
// own way, so they share one recording, which TestMarkdownLayoutForkAnswers holds to the union of their questions; with
// ADAMIC_RECORD_FORK set to a directory, that test asks the fork in ADAMIC_FORK_BUNDLES instead and records its answers
// into the directory's layout, to be committed here. A group for each question:
//
//   - markdown: library.mjs's off-mode formatting of each document,
//   - documents: document_library.mjs's printing of the canonical document Go's list oracle builds for each document,
//   - whitespace: whitespace_library.mjs's classification of each document's whitespace nodes, the S rows of the
//     port's cases Go's list oracle writes for it, for the whitespace family's documents that hold any.
const layoutForkAnswers = "testdata/forkanswers/layout"

// layoutForkDocumentOptions is what document_library.mjs asks the fork about a canonical document, the options part of
// every documents answer's key.
const layoutForkDocumentOptions = "document_library.mjs: prettier.doc.printer.printDocToString(the canonical " +
	"document, {printWidth: 120, tabWidth: 4, useTabs: false}).formatted, after a byte order mark when its R row " +
	"flags one"

// layoutForkWhitespaceOptions is what whitespace_library.mjs asks the fork about a document's S rows, the options part
// of every whitespace answer's key.
const layoutForkWhitespaceOptions = "whitespace_library.mjs: the private markdown dispatch and whitespace printers' " +
	"classification of each S row, in proseWrap preserve, always and never"

// layoutForkEncode is how the Go list oracle and document_library.mjs write a printed document on one line.
var layoutForkEncode = strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`)

// layoutForkDecode is the printed document line holds, written by layoutForkEncode, and whether line is one it wrote.
func layoutForkDecode(line string) (string, bool) {
	var text strings.Builder
	for index := 0; index < len(line); index++ {
		if line[index] != '\\' {
			text.WriteByte(line[index])
			continue
		}
		index++
		if index == len(line) {
			return "", false
		}
		switch line[index] {
		case 'n':
			text.WriteByte('\n')
		case 'r':
			text.WriteByte('\r')
		case 't':
			text.WriteByte('\t')
		case '\\':
			text.WriteByte('\\')
		default:
			return "", false
		}
	}
	return text.String(), true
}

// layoutForkMarkdownCase is the case the fork's off-mode formatting of input is recorded as, and its question.
func layoutForkMarkdownCase(input auditInput) (string, fork_answers.Question) {
	return "markdown " + input.Name, fork_answers.Question{Options: markdownForkOptions("off"), Input: input.Text}
}

// layoutForkDocumentCase is the case the fork's printing of input's canonical document is recorded as, and its
// question.
func layoutForkDocumentCase(input auditInput, canonical string) (string, fork_answers.Question) {
	return "document " + input.Name, fork_answers.Question{Options: layoutForkDocumentOptions, Input: canonical}
}

// layoutForkWhitespaceCase is the case the fork's classification of input's whitespace nodes is recorded as, and its
// question: the S rows of the port's cases for input.
func layoutForkWhitespaceCase(input auditInput, rows string) (string, fork_answers.Question) {
	return "whitespace " + input.Name, fork_answers.Question{Options: layoutForkWhitespaceOptions, Input: rows}
}

// layoutForkSegments is a stream the Go list oracle wrote, canonical documents or the port's cases, cut into its
// documents, one for each of count inputs, each its rows through its R row.
func layoutForkSegments(test *testing.T, stream []byte, count int) []string {
	test.Helper()
	var segments []string
	// start is where the next document begins and end where its rows read so far end, both offsets into stream.
	for start := 0; start < len(stream); {
		end := start
		for {
			newline := bytes.IndexByte(stream[end:], '\n')
			if newline < 0 {
				test.Fatalf("the Go list oracle's stream holds rows after its R row %d", len(segments))
			}
			row := stream[end : end+newline+1]
			end += newline + 1
			if bytes.HasPrefix(row, []byte("R\t")) {
				break
			}
		}
		segments = append(segments, string(stream[start:end]))
		start = end
	}
	if len(segments) != count {
		test.Fatalf("the Go list oracle's stream holds %d documents for %d inputs", len(segments), count)
	}
	return segments
}

// layoutForkRows is the S rows of segment, the port's cases for one document, each with its newline.
func layoutForkRows(segment string) string {
	var rows strings.Builder
	for _, row := range strings.SplitAfter(segment, "\n") {
		if strings.HasPrefix(row, "S\t") {
			rows.WriteString(row)
		}
	}
	return rows.String()
}

// layoutForkMarkdown is the fork's recorded off-mode formatting of each of inputs, as library.mjs printed it.
func layoutForkMarkdown(test *testing.T, inputs []auditInput) []auditOutput {
	test.Helper()
	recording := fork_answers.Open(test, layoutForkAnswers)
	answers := make([]auditOutput, len(inputs))
	for index, input := range inputs {
		answers[index].Name = input.Name
		name, question := layoutForkMarkdownCase(input)
		answer, recorded := recording.Answer(name, question)
		switch {
		case !recorded:
			// Answer has failed the test already, naming the case.
		case answer.IsRefusal():
			test.Errorf("the fork's recorded answer for %s is %s, and the corpus formats", name, answer)
		default:
			answers[index].Off = *answer.Output
		}
	}
	if test.Failed() {
		test.FailNow()
	}
	return answers
}

// layoutForkDocuments is the fork's recorded printing of the canonical document Go built for each of inputs, in the
// file canonicalCases, as document_library.mjs printed it: a line each.
func layoutForkDocuments(test *testing.T, inputs []auditInput, canonicalCases string) run {
	test.Helper()
	stream, readError := os.ReadFile(canonicalCases)
	if readError != nil {
		test.Fatal(readError)
	}
	recording := fork_answers.Open(test, layoutForkAnswers)
	var printed strings.Builder
	for index, segment := range layoutForkSegments(test, stream, len(inputs)) {
		name, question := layoutForkDocumentCase(inputs[index], segment)
		answer, recorded := recording.Answer(name, question)
		switch {
		case !recorded:
			// Answer has failed the test already, naming the case.
		case answer.IsRefusal():
			test.Errorf("the fork's recorded answer for %s is %s, and document_library.mjs never refuses", name, answer)
		default:
			printed.WriteString(layoutForkEncode.Replace(*answer.Output) + "\n")
		}
	}
	if test.Failed() {
		test.FailNow()
	}
	return run{stdout: []byte(printed.String())}
}

// layoutForkWhitespace is the fork's recorded classification of every whitespace node in the port's cases for inputs,
// the file nativeCases, as whitespace_library.mjs printed it: a line for each S row.
func layoutForkWhitespace(test *testing.T, inputs []auditInput, nativeCases string) run {
	test.Helper()
	stream, readError := os.ReadFile(nativeCases)
	if readError != nil {
		test.Fatal(readError)
	}
	recording := fork_answers.Open(test, layoutForkAnswers)
	var printed strings.Builder
	for index, segment := range layoutForkSegments(test, stream, len(inputs)) {
		rows := layoutForkRows(segment)
		if rows == "" {
			continue
		}
		name, question := layoutForkWhitespaceCase(inputs[index], rows)
		answer, recorded := recording.Answer(name, question)
		switch {
		case !recorded:
			// Answer has failed the test already, naming the case.
		case answer.IsRefusal():
			test.Errorf(
				"the fork's recorded answer for %s is %s, and whitespace_library.mjs never refuses",
				name,
				answer,
			)
		default:
			printed.WriteString(*answer.Output)
		}
	}
	if test.Failed() {
		test.FailNow()
	}
	return run{stdout: []byte(printed.String())}
}

// layoutForkUnion is every document a layout family asks the fork about, in order and each once, and the
// whitespace family's documents, whose whitespace nodes it asks about too.
func layoutForkUnion(test *testing.T) ([]auditInput, map[string]bool) {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	blocks, _ := blockCorpus(test, root, "whitespace")
	lists, _ := listLayoutInputs(test, root)
	quotes, _ := quoteLayoutEnumerate(test)
	whitespaces, _ := whitespaceLayoutEnumerate(test)
	families := [][]auditInput{
		lists,
		quotes,
		structureLayoutEnumeration(test).inputs,
		blocks, // The table and leaf composition families' own enumeration.
		whitespaces,
	}
	var union []auditInput
	texts := map[string]string{}
	for _, family := range families {
		for _, input := range family {
			text, seen := texts[input.Name]
			switch {
			case !seen:
				texts[input.Name] = input.Text
				union = append(union, input)
			case text != input.Text:
				test.Fatalf("two layout families ask about %s with different texts", input.Name)
			}
		}
	}
	whitespace := map[string]bool{}
	for _, input := range whitespaces {
		whitespace[input.Name] = true
	}
	return union, whitespace
}

// TestMarkdownLayoutForkAnswers holds the layout families' shared recording to every question any of them asks: the
// off-mode formatting of every document, the printing of the canonical document Go's list oracle builds for each, and
// the classification of the whitespace family's whitespace nodes. A shard reads only its own documents' answers, so an
// answer a dropped or renamed document left behind fails here. With ADAMIC_RECORD_FORK set, it records instead.
func TestMarkdownLayoutForkAnswers(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	inputs, whitespace := layoutForkUnion(test)
	directory := test.TempDir()
	var batch bytes.Buffer
	encoder := json.NewEncoder(&batch)
	for _, input := range inputs {
		if encodeError := encoder.Encode(input); encodeError != nil {
			test.Fatal(encodeError)
		}
	}
	cases := filepath.Join(directory, "cases.jsonl")
	nativeCases, canonicalCases := filepath.Join(directory, "native.txt"), filepath.Join(directory, "canonical.txt")
	write(test, cases, batch.Bytes())
	goList := oracles.LeafCompositionGoProduct(test, root, "adamic_markdown_lists", "list_go.go")
	clean(test, "Go list fixtures", execute(test, nil, goList, cases, nativeCases, canonicalCases))
	canonicalStream, readError := os.ReadFile(canonicalCases)
	if readError != nil {
		test.Fatal(readError)
	}
	nativeStream, readError := os.ReadFile(nativeCases)
	if readError != nil {
		test.Fatal(readError)
	}
	canonical := layoutForkSegments(test, canonicalStream, len(inputs))
	native := layoutForkSegments(test, nativeStream, len(inputs))
	if record := os.Getenv("ADAMIC_RECORD_FORK"); record != "" {
		layoutForkRecord(test, inputs, whitespace, canonical, native, filepath.Join(record, "layout"))
		return
	}
	asked := map[string]fork_answers.Question{}
	for index, input := range inputs {
		name, question := layoutForkMarkdownCase(input)
		asked[name] = question
		name, question = layoutForkDocumentCase(input, canonical[index])
		asked[name] = question
		if rows := layoutForkRows(native[index]); whitespace[input.Name] && rows != "" {
			name, question = layoutForkWhitespaceCase(input, rows)
			asked[name] = question
		}
	}
	fork_answers.Open(test, layoutForkAnswers).RequireExactly(asked)
	test.Logf("the layout families' recording answers %d questions about %d documents", len(asked), len(inputs))
}

// layoutForkRecord asks the fork's bundles in ADAMIC_FORK_BUNDLES every question the layout families ask about inputs,
// whose canonical documents and port's cases Go's list oracle built are canonical and native, and records its answers
// into directory, which must be new. Each script runs once over every document it is asked about.
func layoutForkRecord(
	test *testing.T,
	inputs []auditInput,
	whitespace map[string]bool,
	canonical, native []string,
	directory string,
) {
	test.Helper()
	bundles := os.Getenv("ADAMIC_FORK_BUNDLES")
	if bundles == "" {
		test.Fatal("ADAMIC_RECORD_FORK records the fork's answers, and ADAMIC_FORK_BUNDLES names no bundles to ask")
	}
	recorder, recorderError := fork_answers.NewRecorder(directory, bundles)
	if recorderError != nil {
		test.Fatal(recorderError)
	}
	record := func(group, name string, question fork_answers.Question, answer fork_answers.Answer) {
		if recordError := recorder.Record(group, name, question, answer); recordError != nil {
			test.Fatal(recordError)
		}
	}
	// lines runs script on the fork over the file holding contents and gives the lines it printed.
	lines := func(script, contents string, arguments ...string) []string {
		path := filepath.Join(test.TempDir(), "asked.txt")
		write(test, path, []byte(contents))
		result := execute(test, nil, "node", append([]string{script, bundles, path}, arguments...)...)
		clean(test, script+" on the fork", result)
		return strings.Split(strings.TrimSuffix(string(result.stdout), "\n"), "\n")
	}
	var batch bytes.Buffer
	encoder := json.NewEncoder(&batch)
	for _, input := range inputs {
		if encodeError := encoder.Encode(input); encodeError != nil {
			test.Fatal(encodeError)
		}
	}
	formatted := lines("testdata/library.mjs", batch.String(), "fork", "off-only")
	if len(formatted) != len(inputs) {
		test.Fatalf("library.mjs printed %d documents for %d inputs", len(formatted), len(inputs))
	}
	for index, line := range formatted {
		var printed auditOutput
		if decodeError := json.Unmarshal([]byte(line), &printed); decodeError != nil {
			test.Fatal(decodeError)
		}
		if printed.Name != inputs[index].Name {
			test.Fatalf("library.mjs printed %s where %s was asked", printed.Name, inputs[index].Name)
		}
		answer := fork_answers.Printed(printed.Off)
		if printed.OffError != "" {
			answer = fork_answers.Refusal(printed.OffError)
		}
		name, question := layoutForkMarkdownCase(inputs[index])
		record("markdown", name, question, answer)
	}
	documents := lines("testdata/document_library.mjs", strings.Join(canonical, ""))
	if len(documents) != len(inputs) {
		test.Fatalf("document_library.mjs printed %d documents for %d inputs", len(documents), len(inputs))
	}
	for index, line := range documents {
		text, decoded := layoutForkDecode(line)
		if !decoded || layoutForkEncode.Replace(text) != line {
			test.Fatalf("document_library.mjs printed %q for %s, which encodes no document", line, inputs[index].Name)
		}
		name, question := layoutForkDocumentCase(inputs[index], canonical[index])
		record("documents", name, question, fork_answers.Printed(text))
	}
	// Only the whitespace family's documents that hold whitespace nodes are asked, a document's S rows in a row.
	var asked []auditInput
	var rows []string
	for index, input := range inputs {
		if documentRows := layoutForkRows(native[index]); whitespace[input.Name] && documentRows != "" {
			asked, rows = append(asked, input), append(rows, documentRows)
		}
	}
	classifications := lines("testdata/whitespace_library.mjs", strings.Join(rows, ""))
	offset := 0
	for index, input := range asked {
		count := strings.Count(rows[index], "\n")
		if offset+count > len(classifications) {
			test.Fatalf(
				"whitespace_library.mjs printed %d classifications, too few for %s",
				len(classifications),
				input.Name,
			)
		}
		name, question := layoutForkWhitespaceCase(input, rows[index])
		answer := strings.Join(classifications[offset:offset+count], "\n") + "\n"
		record("whitespace", name, question, fork_answers.Printed(answer))
		offset += count
	}
	if offset != len(classifications) {
		test.Fatalf("whitespace_library.mjs printed %d classifications for %d S rows", len(classifications), offset)
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	test.Logf(
		"recorded the fork's answers about %d documents, %d of them with whitespace nodes, into %s",
		len(inputs),
		len(asked),
		directory,
	)
}
