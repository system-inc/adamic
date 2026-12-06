package markdown_blocks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
	"github.com/system-inc/adamic/stage1/cohere/markdown_blocks/oracles"
)

// markdownAstForkAnswers holds what cohere's Prettier fork answered for the contexts of blockForkCut's documents and
// every one of the test's own generated contexts, relative to stage1/cohere/markdown_blocks, beside the other
// recordings in oracles/testdata. With ADAMIC_RECORD_FORK set to a directory, TestMarkdownAstPreprocessing asks the
// fork in ADAMIC_FORK_BUNDLES instead and records its answers into the directory's ast, to be committed here.
const markdownAstForkAnswers = "oracles/testdata/forkanswers/ast"

// markdownAstForkOptions is what ast_library.mjs asks the fork about a context, the options part of every answer's
// key.
const markdownAstForkOptions = "ast_library.mjs: the markdown bundle's mdast printer's preprocess of the tree a " +
	"case of Go's AST transport holds, with its source and tab width, printed as its six-pass projection, or the " +
	"message preprocess threw"

// markdownAstForkRawWitness is the corpus document the AST's cut keeps beside blockForkCut's: a table cell holding an
// escaped pipe, whose text's source, a\|b, isn't its value, a|b. Preprocess splits a text into words from its source,
// and blockForkCut's documents hold no text whose source and value differ, so without this one the raw source mutant,
// which splits the value instead, agrees with every recorded answer.
const markdownAstForkRawWitness = "generated/table-layout/| a | b |\n| --- | --- |\n| a\\|b | x |\n| long text | y |\n"

// markdownAstNames is the name of each of inputs, in order.
func markdownAstNames(inputs []markdownAstInput) []string {
	names := make([]string, len(inputs))
	for index, input := range inputs {
		names[index] = input.Name
	}
	return names
}

// markdownAstForkCase is the case the fork's preprocessing of input is recorded as, and its question: segment, the
// case Go's AST transport holds for input.
func markdownAstForkCase(input markdownAstInput, segment string) (string, fork_answers.Question) {
	return input.Name, fork_answers.Question{Options: markdownAstForkOptions, Input: segment}
}

// Parallel execution reserves memory: all parsed ASTs, full six-pass results and sanitizer clones share a large working
// set.
// Not parallel: ADAMIC_MARKDOWNAST_KEEP export directory and shared markdownMemory budget; existing helper controls
// parallel execution.
func TestMarkdownAstPreprocessing(test *testing.T) {
	parallelMarkdownMemory(test, 3)
	fixture := markdownAstPrepare(test)
	inputs, files, goBinary, nativeCases, want := fixture.inputs, fixture.files, fixture.goBinary,
		fixture.nativeCases, fixture.want
	if record := os.Getenv("ADAMIC_RECORD_FORK"); record != "" {
		markdownAstRecordFork(test, fixture, filepath.Join(record, "ast"))
		return
	}
	if keep := os.Getenv("ADAMIC_MARKDOWNAST_KEEP"); keep != "" {
		if createDirectoryError := os.MkdirAll(keep, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		data, readError := os.ReadFile(nativeCases)
		if readError != nil {
			test.Fatal(readError)
		}
		write(test, filepath.Join(keep, "native.txt"), data)
		write(test, filepath.Join(keep, "want.txt"), want.stdout)
		write(test, filepath.Join(keep, "cases.jsonl"), fixture.batch)
	}
	// The lowered port and its sanitized and release builds are products (TestProduct_MarkdownAST*), not built
	// in this test each run.
	lowered := pilotLoweredProduct(test, "ast")
	products := grainProducts{
		backend:   filepath.Join(lowered, "program.mjs"),
		sanitized: pilotNativeProductFromLowered(test, "ast", lowered, true),
		release:   pilotNativeProductFromLowered(test, "ast", lowered, false),
	}
	main, absolutePathError := filepath.Abs("testdata/ast_probe.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	var environment []string
	if runtime.GOOS == "linux" {
		environment = []string{"ASAN_OPTIONS=detect_leaks=0"}
	}
	answer := execute(test, environment, products.sanitized, nativeCases)
	for _, side := range []struct {
		name   string
		result run
	}{
		{"actual Go preprocessing from AST transport", execute(test, nil, goBinary, "--facts", nativeCases)},
		{"native AST preprocessing", answer},
		{"source Node", onNode(test, main, nativeCases)},
		{"backend", onNode(test, products.backend, nativeCases)},
	} {
		clean(test, side.name, side.result)
		if !bytes.Equal(side.result.stdout, want.stdout) {
			gotLines := strings.Split(string(side.result.stdout), "\n")
			wantLines := strings.Split(string(want.stdout), "\n")
			if len(gotLines) != len(wantLines) {
				test.Fatalf("%s result count %d want %d", side.name, len(gotLines), len(wantLines))
			}
			for index, line := range wantLines {
				if gotLines[index] != line {
					offset := firstDifference(gotLines[index], line)
					test.Fatalf(
						"%s mismatch %s byte%d; lengths %d/%d, nearby got %q want %q",
						side.name,
						inputs[index].Name,
						offset,
						len(gotLines[index]),
						len(line),
						gotLines[index][max(0, offset-100):min(len(gotLines[index]), offset+100)],
						line[max(0, offset-100):min(len(line), offset+100)],
					)
				}
			}
		}
	}
	if report := grainLeaks(test, products, nativeCases); report != "" {
		test.Fatal(report)
	}
	// Last, so a red here says the port agreed with Go and Go parted from the fork.
	recording := fork_answers.Open(test, markdownAstForkAnswers)
	forkCompared := markdownAstForkSide(test, recording, fixture)
	for _, testCase := range []struct{ name, file, from, to string }{
		{
			"raw source",
			"astPreprocess.ts",
			"node.raw = this.source.slice(node.start, node.end)",
			"node.raw = node.value",
		},
		{
			"wiki risk",
			"astPreprocess.ts",
			"this.riskyPositions.has(this.arena.node(paragraph).position)",
			"!this.riskyPositions.has(this.arena.node(paragraph).position)",
		},
		{"list alignment", "astLists.ts", "if(firstStart % tabWidth === 0)", "if(firstStart % tabWidth !== 0)"},
	} {
		// Not parallel: the parent's markdownMemory reservation covers one mutant's Node run at a time.
		test.Run(testCase.name, func(test *testing.T) {
			scratch := test.TempDir()
			if createDirectoryError := os.Mkdir(
				filepath.Join(scratch, "testdata"),
				0o755,
			); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			for _, file := range []string{
				"astArena.ts",
				"astWalk.ts",
				"astSource.ts",
				"astLists.ts",
				"astPreprocess.ts",
				"astProtocol.ts",
				"splitText.ts",
				"textTokens.ts",
				"textClasses.ts",
				"emojiMatcher.ts",
				"widthTables.ts",
				"widthRuneRanges.ts",
				"codec.ts",
				"testdata/ast_probe.ts",
			} {
				data, readError := os.ReadFile(file)
				if readError != nil {
					test.Fatal(readError)
				}
				if file == testCase.file {
					if strings.Count(string(data), testCase.from) != 1 {
						test.Fatal("mutation anchor")
					}
					data = []byte(strings.Replace(string(data), testCase.from, testCase.to, 1))
				}
				write(test, filepath.Join(scratch, file), data)
			}
			result := onNode(test, filepath.Join(scratch, "testdata/ast_probe.ts"), nativeCases)
			clean(test, testCase.name, result)
			if bytes.Equal(result.stdout, want.stdout) {
				test.Fatal("survived")
			}
			observed := strings.Split(string(result.stdout), "\n")
			for index, line := range strings.Split(string(want.stdout), "\n") {
				if index >= len(observed) {
					test.Logf("caught by missing AST result %d", index)
					break
				}
				if observed[index] != line {
					test.Logf(
						"caught by %s at projected AST byte%d",
						inputs[index].Name,
						firstDifference(observed[index], line),
					)
					break
				}
			}
			// The fork's recording answers only the cut, so the mutant must part from it there too.
			blockForkMutantCaught(
				test,
				fork_answers.Open(test, markdownAstForkAnswers),
				testCase.name,
				result.stdout,
				want.stdout,
				markdownAstNames(inputs),
				func(index int) (string, fork_answers.Question, bool) {
					name, question := markdownAstForkCase(inputs[index], fixture.segments[index])
					return name, question, fixture.cut[inputs[index].Name]
				},
			)
		})
	}
	test.Logf(
		"%d AST contexts: %d physical Markdown files, 4943 layout corpus plus five-tab-width generated cases; complete six-pass projected fields and shared position identity agree, and %d of Go's are held to the fork's recorded projections",
		len(inputs),
		files,
		forkCompared,
	)
}

// markdownAstForkSide holds Go's projection of each context the fork's recording answers, want's line for it, to the
// fork's recorded preprocessing of the case Go's AST transport holds for it, and the recording to every context it
// answers (RequireExactly), and says how many it compared.
func markdownAstForkSide(test *testing.T, recording *fork_answers.Recording, fixture markdownAstFixture) int {
	test.Helper()
	projections := blockForkLines(test, "Go's AST preprocessing", fixture.want.stdout, len(fixture.inputs))
	var held []blockForkCase
	asked := map[string]fork_answers.Question{}
	for index, input := range fixture.inputs {
		if !fixture.cut[input.Name] {
			continue
		}
		name, question := markdownAstForkCase(input, fixture.segments[index])
		held = append(held, blockForkCase{name: name, question: question, text: projections[index]})
		asked[name] = question
	}
	compared := blockForkHold(test, recording, held)
	recording.RequireExactly(asked)
	if test.Failed() {
		test.FailNow()
	}
	return compared
}

// markdownAstRecordFork asks the fork's bundles in ADAMIC_FORK_BUNDLES to preprocess the case Go's AST transport holds
// for each context of fixture's cut, through ast_library.mjs, and records each answer into directory, which must be
// new.
func markdownAstRecordFork(test *testing.T, fixture markdownAstFixture, directory string) {
	test.Helper()
	recorder, bundles := blockForkRecorder(test, directory)
	var asked []int
	var transport strings.Builder
	for index, input := range fixture.inputs {
		if fixture.cut[input.Name] {
			asked = append(asked, index)
			transport.WriteString(fixture.segments[index])
		}
	}
	cases := filepath.Join(test.TempDir(), "asked.txt")
	write(test, cases, []byte(transport.String()))
	result := execute(test, nil, "node", "testdata/ast_library.mjs", bundles, cases)
	clean(test, "the fork's AST preprocessing", result)
	projections := blockForkLines(test, "ast_library.mjs", result.stdout, len(asked))
	for position, index := range asked {
		name, question := markdownAstForkCase(fixture.inputs[index], fixture.segments[index])
		recordError := recorder.Record("contexts", name, question, blockForkAnswer(projections[position]))
		if recordError != nil {
			test.Fatal(recordError)
		}
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	test.Logf("recorded the fork's preprocessing of %d contexts into %s", len(asked), directory)
}

// The three-run timings of Go and the release port are their own test over the same contexts, every timed run still
// checked against Go's bytes, so neither test carries both the comparisons and the timings.
// Not parallel: parallelMarkdownMemory runs it in parallel under the shared markdownMemory budget, except while an
// `ADAMIC_*_KEEP` export is requested; existing helper controls parallel execution.
func TestMarkdownAstPreprocessingThroughput(test *testing.T) {
	parallelMarkdownMemory(test, 3)
	fixture := markdownAstPrepare(test)
	inputs, goBinary, nativeCases, want := fixture.inputs, fixture.goBinary, fixture.nativeCases, fixture.want
	fast := pilotNativeProductFromLowered(test, "ast", pilotLoweredProduct(test, "ast"), false)
	for _, side := range []struct {
		name, command string
		arguments     []string
	}{
		{"actual Go preprocess", goBinary, []string{"--facts", nativeCases}},
		{"native preprocess", fast, []string{nativeCases}},
	} {
		started := time.Now()
		for index := 0; index < 3; index++ {
			result := execute(test, nil, side.command, side.arguments...)
			clean(test, side.name, result)
			equal(test, side.name, result.stdout, want.stdout)
		}
		test.Logf(
			"%s %.1f documents/s; three runs, startup, tree transport and output included; parsing excluded on all three sides",
			side.name,
			float64(3*len(inputs))/time.Since(started).Seconds(),
		)
	}
}

// markdownAstInput is one AST preprocessing context as the Go driver and the probes read it.
type markdownAstInput struct {
	Name, Text string
	Mode       string
	TabWidth   int
}

// markdownAstFixture is what both AST preprocessing tests start from: the contexts, Go's projected bytes for them,
// the AST transport Go wrote for the other sides and its case for each context, and the names of the contexts the
// fork's recording answers.
type markdownAstFixture struct {
	inputs                []markdownAstInput
	files                 int
	batch                 []byte
	goBinary, nativeCases string
	segments              []string
	cut                   map[string]bool
	want                  run
}

func markdownAstPrepare(test *testing.T) markdownAstFixture {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	corpus, files := blockCorpus(test, root, "whitespace")
	// The fork's recording answers blockForkCut's documents, markdownAstForkRawWitness and every generated context
	// below.
	cut := blockForkCut(test, corpus, files)
	if !slices.ContainsFunc(corpus, func(input auditInput) bool { return input.Name == markdownAstForkRawWitness }) {
		test.Fatalf("the corpus holds no %q, the AST cut's raw source witness", markdownAstForkRawWitness)
	}
	cut[markdownAstForkRawWitness] = true
	// This file sweep is small beside the mandatory generated and fixed checks.
	selection := selectMarkdownFiles(test, root, corpus, files, 1)
	if selection.Sample {
		test.Log(selection.Log(test.Name()))
	}
	corpus, files = selectedMarkdownInputs(corpus, files, selection)
	inputs := []markdownAstInput{}
	for _, item := range corpus {
		inputs = append(inputs, markdownAstInput{Name: item.Name, Text: item.Text, TabWidth: 4})
	}
	for _, text := range []string{
		"[[a\n[[wiki]]",
		"[[a\ntext ]]",
		"[[a **b** c]]",
		"[[a [x](/y) ]]",
		"> a\n> b",
		"> > a\n> > b",
		"> a >b\n> > c",
		" > a\n > b",
		"> **a\n> b**",
		"a\n    ===\nb",
		"\tcode\n",
		"\n    code",
		"![a [b] c](/x)",
		"![a\\]b](/x)",
		"![a\\[b](/x)",
		"![😀中](/x)",
		"![x][a]\n\n[a]: /x",
		"1. a\n2. b\n",
		"11. a\n1.  b\n",
		"11. a\n1. b\n",
		"1.   a\n2. b\n",
		"1.\n\n2.\n",
		"1. a\n\n        code\n",
		"1. a\n\n   - b\n",
		"a\u00a0 b\n",
		"a\u000b b\n",
		"a\u0085 b\n",
		"a\u3000中\n",
		"[[a\n**b**\n[[wiki]]",
		"a *b\n c* d",
		"\ufeffa\r\nb\rc\n",
	} {
		for _, tab := range []int{1, 2, 3, 4, 8} {
			name := fmt.Sprintf("generated/AST/%d/%s", tab, text)
			inputs = append(inputs, markdownAstInput{Name: name, Text: text, TabWidth: tab})
			cut[name] = true
		}
	}
	inputs = append(
		inputs,
		markdownAstInput{Name: "synthetic/adjacent_text", Text: "a b", Mode: "adjacent_text", TabWidth: 4},
	)
	cut["synthetic/adjacent_text"] = true
	dir := test.TempDir()
	var batch bytes.Buffer
	encoder := json.NewEncoder(&batch)
	for _, item := range inputs {
		if encodeError := encoder.Encode(item); encodeError != nil {
			test.Fatal(encodeError)
		}
	}
	cases := filepath.Join(dir, "cases.jsonl")
	write(test, cases, batch.Bytes())
	goBinary := astGoOracle(test)
	nativeCases := filepath.Join(dir, "native.txt")
	want := execute(test, nil, goBinary, cases, nativeCases)
	clean(test, "Go preprocessing", want)
	stream, readError := os.ReadFile(nativeCases)
	if readError != nil {
		test.Fatal(readError)
	}
	return markdownAstFixture{
		inputs:      inputs,
		files:       files,
		batch:       batch.Bytes(),
		goBinary:    goBinary,
		nativeCases: nativeCases,
		segments:    blockForkSegments(test, stream, len(inputs)),
		cut:         cut,
		want:        want,
	}
}

// astGoOracle is the Go side, cohere with the driver and bridge its overlay lays over it, a product built ahead
// (#5qykzj5).
func astGoOracle(test *testing.T) string { test.Helper(); return oracles.AstGoOracle(test) }

func TestProduct_MarkdownAstLowered(test *testing.T) {
	test.Parallel()
	pilotLoweredProduct(test, "ast")
}

func TestProduct_MarkdownAstNativeSanitized(test *testing.T) {
	test.Parallel()
	pilotNativeProduct(test, "ast", true)
}

func TestProduct_MarkdownAstNativeRelease(test *testing.T) {
	test.Parallel()
	pilotNativeProduct(test, "ast", false)
}
