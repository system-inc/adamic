package markdown_blocks

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
)

// grainMdastForkAnswers holds what cohere's Prettier fork answered for the documents of blockForkCut and every one of
// the family's own generated documents, relative to stage1/cohere/markdown_blocks, beside the other recordings in
// oracles/testdata, out of this package's testdata, whose whole directory keys the grain families' Go oracles. With
// ADAMIC_RECORD_FORK set to a directory, the union test asks the fork in ADAMIC_FORK_BUNDLES instead and records its
// answers into the directory's mdast, to be committed here. A group for each question: trees, the fork's own parse of
// each document, and events, its compiler on Go's events for it.
const grainMdastForkAnswers = "oracles/testdata/forkanswers/mdast"

// grainMdastForkTreeOptions is what mdast_library.mjs asks the fork about a document, the options part of every trees
// answer's key.
const grainMdastForkTreeOptions = "mdast_library.mjs: the document, its line endings made \\n and a leading byte " +
	"order mark dropped, through the markdown bundle's front matter split and parseMarkdown, printed as its content " +
	"and canonical tree"

// grainMdastForkEventOptions is what mdast_library.mjs --events asks the fork about a document's case of Go's
// transport, the options part of every events answer's key.
const grainMdastForkEventOptions = "mdast_library.mjs --events: the markdown bundle's mdast compiler on the events " +
	"of Go's transport, with the front matter split of its source, printed as its content and canonical tree"

// grainMdastForkTreeCase is the case the fork's parse of input is recorded as, and its question.
func grainMdastForkTreeCase(input auditInput) (string, fork_answers.Question) {
	return "tree " + input.Name, fork_answers.Question{Options: grainMdastForkTreeOptions, Input: input.Text}
}

// grainMdastForkEventCase is the case the fork's compiling of the events Go's transport holds for input, segment, is
// recorded as, and its question.
func grainMdastForkEventCase(input auditInput, segment string) (string, fork_answers.Question) {
	return "events " + input.Name, fork_answers.Question{Options: grainMdastForkEventOptions, Input: segment}
}

// grainMdastInputs is the family's documents as its shards read them, the names of those the fork's recording answers,
// the repository root and how many of the documents are files.
func grainMdastInputs(test *testing.T) (string, []auditInput, int, map[string]bool) {
	root, inputs, files, smokeStart := grainMdastEnumeration(test)
	cut := grainMdastForkCut(test, inputs, files, smokeStart)
	if os.Getenv("ADAMIC_MDAST_SMOKE") != "" {
		inputs = append(inputs[smokeStart:smokeStart+11], inputs[len(inputs)-6:]...)
		files = 0
	}
	// This file sweep is small beside the mandatory generated and fixed checks.
	selection := selectMarkdownFiles(test, root, inputs, files, 1)
	if selection.Sample {
		test.Log(selection.Log(test.Name()))
	}
	inputs, files = selectedMarkdownInputs(inputs, files, selection)
	return root, inputs, files, cut
}

// grainMdastEnumeration is every document of the family, the corpus's and then its own generated ones from smokeStart,
// with the repository root and how many of the documents are files.
func grainMdastEnumeration(test *testing.T) (root string, inputs []auditInput, files, smokeStart int) {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	inputs, files = blockCorpus(test, root, "whitespace")
	smokeStart = len(inputs)
	for _, text := range []string{
		"",
		"~~a\nb~~\n",
		"$$ meta\na\nb\n$$\n",
		"$ a $ and $b$\n",
		"[[target]] {{x}} {% x\ny %}\n",
		"[^a]: x\n\n[^a]\n",
		"[x]: /u \"title\"\n\n![a &amp; b][x]\n",
		"| a | b |\n|:-:|--:|\n|`a\\|b`|~~x~~|\n",
		"- [x] \n- [ ] a\n\n  > b\n",
		"<a href=\"x\">t</a>\n",
		"a &NotEqualTilde; &#x1F600; &#0; \\*\n",
	} {
		inputs = append(inputs, auditInput{Name: "generated/mdast/" + text, Text: text})
	}
	for _, delimiter := range []string{"---", "+++"} {
		for _, language := range []string{"", " yaml", " toml", " JSON", "\uFEFFyaml\u00A0", "\u0085yaml"} {
			for _, closing := range []string{"---", "+++", "...", "---suffix"} {
				text := delimiter + language + "\n中😀: x\n" + closing + "\n\n# h\n"
				inputs = append(inputs, auditInput{Name: "generated/mdast-front/" + text, Text: text})
			}
		}
	}
	for _, text := range []string{
		"---\n---",
		"---\n...",
		"+++\n+++tail",
		"---yaml\n",
		"--- yaml\n---suffix\nx",
		"---\n😀\n...\n中",
	} {
		inputs = append(inputs, auditInput{Name: "generated/mdast-front-edge/" + text, Text: text})
	}
	return root, inputs, files, smokeStart
}

// grainMdastForkCut is the names of the documents of inputs, as grainMdastEnumeration gives them, the fork's recording
// answers: blockForkCut's of the corpus, and every one of the family's own generated documents from smokeStart.
func grainMdastForkCut(test *testing.T, inputs []auditInput, files, smokeStart int) map[string]bool {
	test.Helper()
	cut := blockForkCut(test, inputs[:smokeStart], files)
	for _, input := range inputs[smokeStart:] {
		cut[input.Name] = true
	}
	return cut
}

func runGrainMdast(test *testing.T, shard int) {
	products := grainReady(test, "mdast")
	stop := grainOwn(test)
	defer stop()
	_, inputs, files, cut := grainMdastInputs(test)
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
	var buffer bytes.Buffer
	enc := json.NewEncoder(&buffer)
	for _, input := range inputs {
		if encodeError := enc.Encode(input); encodeError != nil {
			test.Fatal(encodeError)
		}
	}
	cases := filepath.Join(dir, "cases.jsonl")
	write(test, cases, buffer.Bytes())
	goBinary := products.goBinary

	transport := filepath.Join(dir, "events.txt")
	want := grainExecute(test, nil, goBinary, cases, transport)
	clean(test, "actual Go mdast", want)
	if keep := os.Getenv("ADAMIC_MDAST_KEEP"); keep != "" {
		keep = filepath.Join(keep, test.Name())
		if createDirectoryError := os.MkdirAll(keep, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		data, readError := os.ReadFile(transport)
		if readError != nil {
			test.Fatal(readError)
		}
		write(test, filepath.Join(keep, "events.txt"), data)
		write(test, filepath.Join(keep, "want.txt"), want.stdout)
		write(test, filepath.Join(keep, "cases.jsonl"), buffer.Bytes())
	}
	main := products.main
	forkCompared := 0
	if shard < grainCorpusShards {
		answer := grainExecute(test, []string{"ASAN_OPTIONS=detect_leaks=0"}, products.sanitized, transport)

		for _, side := range []struct {
			name   string
			result run
		}{
			{"actual Go compiler from events", grainExecute(test, nil, goBinary, "--events", transport)},
			{"native", answer},
			{"source Node", grainNode(test, main, transport)},
			{"backend", grainNode(test, products.backend, transport)},
		} {
			clean(test, side.name, side.result)
			if grainDifference(side.result.stdout, want.stdout) != nil {
				gotLines := strings.Split(string(side.result.stdout), "\n")
				z := strings.Split(string(want.stdout), "\n")
				if len(gotLines) != len(z) {
					test.Fatalf("%s tree count%d/%d", side.name, len(gotLines), len(z))
				}
				for index, row := range z {
					if row != gotLines[index] {
						offset := firstDifference(gotLines[index], row)
						test.Fatalf(
							"%s %s byte%d got%q want%q",
							side.name,
							inputs[index].Name,
							offset,
							gotLines[index][max(0, offset-100):min(len(gotLines[index]), offset+100)],
							row[max(0, offset-100):min(len(row), offset+100)],
						)
					}
				}
			}
		}
		if report := grainLeaks(test, products, transport); report != "" {
			test.Fatal(report)
		}
		// Last, so a red here says the port agreed with Go and Go parted from the fork.
		forkCompared = grainMdastForkSide(test, inputs, cut, transport, want.stdout)
	}

	for mutationIndex, testCase := range []struct{ name, file, from, to string }{
		{
			"text construction",
			"mdastCompile.ts",
			"tail.value += this.serialize(token);",
			"tail.value += '!' + this.serialize(token);",
		},
		{"list spread", "mdastCompile.ts", "this.top().spread = token.spread;", "this.top().spread = !token.spread;"},
		{"front matter fallback", "parseFrontMatter.ts", "language === 'yaml'", "language === 'toml'"},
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
				"tokenizerEvents.ts",
				"tokenArena.ts",
				"tokenSource.ts",
				"mdastNode.ts",
				"inputChunks.ts",
				"codec.ts",
				"mdastArena.ts",
				"mdastCompile.ts",
				"parseFrontMatter.ts",
				"identifier.ts",
				"identifierCaseKeys.ts",
				"identifierCaseValues.ts",
				"decodeString.ts",
				"upperEntityNames.ts",
				"upperEntityValues.ts",
				"lowerEntityNames.ts",
				"lowerEntityValues.ts",
				"testdata/mdast_probe.ts",
			} {
				data, readError := os.ReadFile(file)
				if readError != nil {
					test.Fatal(readError)
				}
				if file == testCase.file {
					if !strings.Contains(string(data), testCase.from) {
						test.Fatal("mutation anchor")
					}
					data = []byte(strings.Replace(string(data), testCase.from, testCase.to, 1))
				}
				write(test, filepath.Join(scratch, file), data)
			}
			result := grainNode(test, filepath.Join(scratch, "testdata/mdast_probe.ts"), transport)
			clean(test, testCase.name, result)
			if bytes.Equal(result.stdout, want.stdout) {
				test.Fatal("survived")
			}
			gotLines := strings.Split(string(result.stdout), "\n")
			z := strings.Split(string(want.stdout), "\n")
			for index, row := range z {
				if index >= len(gotLines) || gotLines[index] != row {
					if index >= len(gotLines) {
						test.Logf("caught by missing tree%d", index)
					} else {
						test.Logf("caught by %s at byte%d", inputs[index].Name, firstDifference(gotLines[index], row))
					}
					break
				}
			}
			// The fork's recording answers only the cut, so the mutant must part from it there too.
			if os.Getenv("ADAMIC_RECORD_FORK") == "" {
				recording := fork_answers.Open(test, grainMdastForkAnswers)
				blockForkMutantCaught(
					test,
					recording,
					testCase.name,
					result.stdout,
					want.stdout,
					auditNames(inputs),
					func(index int) (string, fork_answers.Question, bool) {
						name, question := grainMdastForkTreeCase(inputs[index])
						return name, question, cut[inputs[index].Name]
					},
				)
			}
		}(test)
	}
	if shard < grainCorpusShards {
		fast := products.release

		for _, side := range []struct {
			name, command string
			arguments     []string
		}{
			{"actual Go construction", goBinary, []string{"--events", transport}},
			{"native construction", fast, []string{transport}},
		} {
			started := time.Now()
			for index := 0; index < 3; index++ {
				result := grainExecute(test, nil, side.command, side.arguments...)
				clean(test, side.name, result)
				equal(test, side.name, result.stdout, want.stdout)
			}
			test.Logf(
				"%s %.1f texts/s; three runs, identical event input and tree output, startup/I/O included, lexical parsing excluded",
				side.name,
				float64(3*len(inputs))/time.Since(started).Seconds(),
			)
		}
		test.Logf(
			"%d full constructed trees, %d physical files; actual Go, native/source/backend, sanitizer and leaks agree on every field and coordinate, and %d of Go's trees are held to the fork's recorded ones; %d bytes",
			len(inputs),
			files,
			forkCompared,
			len(want.stdout),
		)

	}

}

// grainMdastForkSide holds Go's tree for each of inputs the fork's recording answers, want's line for it, to the
// fork's recorded parse of the document and to its compiling of the events Go's transport holds for it, the file
// transport, and says how many answers it compared. With ADAMIC_RECORD_FORK set it compares none, since the union test
// is recording them.
func grainMdastForkSide(test *testing.T, inputs []auditInput, cut map[string]bool, transport string, want []byte) int {
	test.Helper()
	if os.Getenv("ADAMIC_RECORD_FORK") != "" {
		test.Log("recording: the union test records the fork's answers, and this shard compares none of them")
		return 0
	}
	trees := blockForkLines(test, "Go's mdast oracle", want, len(inputs))
	stream, readError := os.ReadFile(transport)
	if readError != nil {
		test.Fatal(readError)
	}
	segments := blockForkSegments(test, stream, len(inputs))
	var held []blockForkCase
	for index, input := range inputs {
		if !cut[input.Name] {
			continue
		}
		name, question := grainMdastForkTreeCase(input)
		held = append(held, blockForkCase{name: name, question: question, text: trees[index]})
		name, question = grainMdastForkEventCase(input, segments[index])
		held = append(held, blockForkCase{name: name, question: question, text: trees[index]})
	}
	return blockForkHold(test, fork_answers.Open(test, grainMdastForkAnswers), held)
}

// grainMdastForkUnion holds the fork's recording to every question the shards ask it, about every document of the
// cut, the events question keyed by Go's transport for the document. With ADAMIC_RECORD_FORK set to a directory it
// asks the fork in ADAMIC_FORK_BUNDLES instead and records its answers into the directory's mdast.
func grainMdastForkUnion(test *testing.T) {
	test.Helper()
	_, enumerated, files, smokeStart := grainMdastEnumeration(test)
	cut := grainMdastForkCut(test, enumerated, files, smokeStart)
	var inputs []auditInput
	for _, input := range enumerated {
		if cut[input.Name] {
			inputs = append(inputs, input)
		}
	}
	directory := test.TempDir()
	var batch bytes.Buffer
	encoder := json.NewEncoder(&batch)
	for _, input := range inputs {
		if encodeError := encoder.Encode(input); encodeError != nil {
			test.Fatal(encodeError)
		}
	}
	cases, transport := filepath.Join(directory, "cases.jsonl"), filepath.Join(directory, "events.txt")
	write(test, cases, batch.Bytes())
	goBinary := grainProduct(test, "mdast", "go").goBinary
	clean(test, "actual Go mdast", grainExecute(test, nil, goBinary, cases, transport))
	stream, readError := os.ReadFile(transport)
	if readError != nil {
		test.Fatal(readError)
	}
	segments := blockForkSegments(test, stream, len(inputs))
	if record := os.Getenv("ADAMIC_RECORD_FORK"); record != "" {
		recorder, bundles := blockForkRecorder(test, filepath.Join(record, "mdast"))
		parsed := grainExecute(test, nil, "node", "testdata/mdast_library.mjs", bundles, cases)
		clean(test, "the fork's mdast", parsed)
		compiled := grainExecute(test, nil, "node", "testdata/mdast_library.mjs", bundles, "--events", transport)
		clean(test, "the fork's mdast compiler from events", compiled)
		trees := blockForkLines(test, "mdast_library.mjs", parsed.stdout, len(inputs))
		events := blockForkLines(test, "mdast_library.mjs --events", compiled.stdout, len(inputs))
		for index, input := range inputs {
			name, question := grainMdastForkTreeCase(input)
			recordError := recorder.Record("trees", name, question, blockForkAnswer(trees[index]))
			if recordError != nil {
				test.Fatal(recordError)
			}
			name, question = grainMdastForkEventCase(input, segments[index])
			recordError = recorder.Record("events", name, question, blockForkAnswer(events[index]))
			if recordError != nil {
				test.Fatal(recordError)
			}
		}
		if writeError := recorder.Write(); writeError != nil {
			test.Fatal(writeError)
		}
		test.Logf("recorded the fork's trees and events for %d documents into %s", len(inputs), record)
		return
	}
	asked := map[string]fork_answers.Question{}
	for index, input := range inputs {
		name, question := grainMdastForkTreeCase(input)
		asked[name] = question
		name, question = grainMdastForkEventCase(input, segments[index])
		asked[name] = question
	}
	fork_answers.Open(test, grainMdastForkAnswers).RequireExactly(asked)
	test.Logf("the fork's recording answers %d questions about %d documents", len(asked), len(inputs))
}

func TestNativeMdastConstruction_000(test *testing.T) { test.Parallel(); runGrainMdast(test, 0) }

func TestNativeMdastConstruction_001(test *testing.T) { test.Parallel(); runGrainMdast(test, 1) }

func TestNativeMdastConstruction_002(test *testing.T) { test.Parallel(); runGrainMdast(test, 2) }

func TestNativeMdastConstruction_003(test *testing.T) { test.Parallel(); runGrainMdast(test, 3) }

func TestNativeMdastConstruction_004(test *testing.T) { test.Parallel(); runGrainMdast(test, 4) }

func TestNativeMdastConstruction_005(test *testing.T) { test.Parallel(); runGrainMdast(test, 5) }

func TestNativeMdastConstruction_006(test *testing.T) { test.Parallel(); runGrainMdast(test, 6) }

func TestNativeMdastConstruction_007(test *testing.T) { test.Parallel(); runGrainMdast(test, 7) }

func TestNativeMdastConstruction_008(test *testing.T) { test.Parallel(); runGrainMdast(test, 8) }

func TestNativeMdastConstruction_009(test *testing.T) { test.Parallel(); runGrainMdast(test, 9) }

func TestNativeMdastConstruction_010(test *testing.T) { test.Parallel(); runGrainMdast(test, 10) }

// TestNativeMdastConstructionUnion holds the shards to every document, each once, and the fork's recording to every
// question they ask it (grainMdastForkUnion). With ADAMIC_RECORD_FORK set it records the fork's answers instead.
func TestNativeMdastConstructionUnion(test *testing.T) {
	test.Parallel()
	_, inputs, _, _ := grainMdastInputs(test)
	grainUnion(test, inputs, 11, "TestNativeMdastConstruction", "runGrainMdast")
	grainMdastForkUnion(test)
}
