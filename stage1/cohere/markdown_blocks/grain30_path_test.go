package markdown_blocks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
)

// grainPathForkAnswers holds what cohere's Prettier fork answered for the AstPath observations of blockForkCut's
// documents and of grainPathForkDepths' generated ones, and for the key witness, relative to
// stage1/cohere/markdown_blocks, beside the other recordings in oracles/testdata. With ADAMIC_RECORD_FORK set to a
// directory, the union test asks the fork in ADAMIC_FORK_BUNDLES instead and records its answers into the directory's
// path, to be committed here.
const grainPathForkAnswers = "oracles/testdata/forkanswers/path"

// grainPathForkOptions is what path_library.mjs asks the fork about a context, the options part of every observation
// answer's key.
const grainPathForkOptions = "path_library.mjs: the standalone bundle's AstPath over the tree a case of Go's AST " +
	"transport holds, every node's getters and each parent's call, callParent, map and each, printed as its " +
	"observation rows"

// grainPathForkKeyGapCase is the case the fork's key witness is recorded as.
const grainPathForkKeyGapCase = "key witness"

// grainPathForkKeyGapOptions is what path_library.mjs --key-gap asks the fork, the options part of the key witness's
// key. It asks about no input.
const grainPathForkKeyGapOptions = "path_library.mjs --key-gap: the standalone bundle's AstPath on an empty root, " +
	"calling into absent, children and 0, printing the key the callback sees and its type"

// grainPathForkDepths is how many of the generated depths the fork's recording answers, the shallowest. A depth's
// answer grows with its square, 14 KB at depth 1 and 214 KB at depth 32, 3 MB for all 32; depth 1's tree already
// reaches every count the observation asks of a node's ancestors, and depth 2 nests one quote in another.
const grainPathForkDepths = 2

// grainPathForkCase is the case the fork's observation of input is recorded as, and its question: segment, the case
// Go's AST transport holds for input.
func grainPathForkCase(input auditInput, segment string) (string, fork_answers.Question) {
	return input.Name, fork_answers.Question{Options: grainPathForkOptions, Input: segment}
}

// grainPathInputs is the family's contexts, the repository root, how many of the contexts are files, and the names of
// those the fork's recording answers: blockForkCut's documents and the first grainPathForkDepths depths.
func grainPathInputs(test *testing.T) (string, []auditInput, int, map[string]bool) {
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	inputs, files := blockCorpus(test, root, "whitespace")
	cut := blockForkCut(test, inputs, files)
	// This file sweep is small beside the mandatory generated and fixed checks.
	selection := selectMarkdownFiles(test, root, inputs, files, 1)
	if selection.Sample {
		test.Log(selection.Log(test.Name()))
	}
	inputs, files = selectedMarkdownInputs(inputs, files, selection)
	for depth := 1; depth <= 32; depth++ {
		text := strings.Repeat("> ", depth) + "- a *b*\n"
		inputs = append(inputs, auditInput{Name: fmt.Sprintf("generated/path/depth%d", depth), Text: text})
		if depth <= grainPathForkDepths {
			cut[inputs[len(inputs)-1].Name] = true
		}
	}
	return root, inputs, files, cut
}

func runGrainPath(test *testing.T, shard int) {
	products := grainReady(test, "path")
	stop := grainOwn(test)
	defer stop()
	_, inputs, files, cut := grainPathInputs(test)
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

	goBinary := products.goBinary
	nativeCases, want := grainPathCases(test, goBinary, inputs)
	if keep := os.Getenv("ADAMIC_PATH_KEEP"); keep != "" {
		keep = filepath.Join(keep, test.Name())
		if createDirectoryError := os.MkdirAll(keep, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		data, readError := os.ReadFile(nativeCases)
		if readError != nil {
			test.Fatal(readError)
		}
		write(test, filepath.Join(keep, "native.txt"), data)
		write(test, filepath.Join(keep, "want.txt"), want.stdout)
	}
	gapGo := grainExecute(test, nil, goBinary, "--key-gap")
	clean(test, "Go key witness", gapGo)
	equal(test, "Go key witness", gapGo.stdout, []byte("key=\"\" present=false\n"))
	// The fork's side of the witness is its recorded answer, and the observations' are held below.
	recordingFork := os.Getenv("ADAMIC_RECORD_FORK") != ""
	var recording *fork_answers.Recording
	if !recordingFork {
		recording = fork_answers.Open(test, grainPathForkAnswers)
		gapFork, recorded := recording.Answer(grainPathForkKeyGapCase, grainPathForkKeyGapQuestion())
		if !recorded {
			// Answer has failed the test already, naming the case.
			test.FailNow()
		}
		if !gapFork.Matches("key=0 type=number\n") {
			test.Fatalf("the fork's recorded key witness is %s, and GAPS.md retains \"key=0 type=number\"", gapFork)
		}
	}
	main := products.main
	forkCompared := 0
	if shard < grainCorpusShards {
		answer := grainExecute(test, []string{"ASAN_OPTIONS=detect_leaks=0"}, products.sanitized, nativeCases)

		for _, side := range []struct {
			name   string
			result run
		}{
			{"actual Go AstPath from transport", grainExecute(test, nil, goBinary, "--facts", nativeCases)},
			{"native", answer},
			{"source Node", grainNode(test, main, nativeCases)},
			{"backend", grainNode(test, products.backend, nativeCases)},
		} {
			clean(test, side.name, side.result)
			if grainDifference(side.result.stdout, want.stdout) != nil {
				gotLines := strings.Split(string(side.result.stdout), "\n")
				wantLines := strings.Split(string(want.stdout), "\n")
				if len(gotLines) != len(wantLines) {
					test.Fatalf("%s result count %d/%d", side.name, len(gotLines), len(wantLines))
				}
				for index, line := range wantLines {
					if gotLines[index] != line {
						offset := firstDifference(gotLines[index], line)
						test.Fatalf(
							"%s %s byte%d got %q want %q",
							side.name,
							inputs[index].Name,
							offset,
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
		if recordingFork {
			test.Log("recording: the union test records the fork's answers, and this shard compares none of them")
		} else {
			held := grainPathForkCases(test, inputs, cut, nativeCases, want.stdout)
			forkCompared = blockForkHold(test, recording, held)
		}
	}

	for mutationIndex, testCase := range []struct{ name, from, to string }{
		{
			"map callback result",
			"results.push(callback(path, index, array));",
			"results.push(callback(path, index, array) + 1);",
		},
		{"array frame", "this.at(-3)", "this.at(-5)"},
		{"ancestor order", "index -= 2", "index -= 4"},
		{
			"call restore",
			"this.truncate(length);\n        return result;",
			"this.truncate(length + 2);\n        return result;",
		},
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
				"astArena.ts",
				"astWalk.ts",
				"astProtocol.ts",
				"codec.ts",
				"astPath.ts",
				"pathObserve.ts",
				"testdata/path_probe.ts",
			} {
				data, readError := os.ReadFile(file)
				if readError != nil {
					test.Fatal(readError)
				}
				if file == "astPath.ts" {
					if !strings.Contains(string(data), testCase.from) {
						test.Fatal("mutation anchor")
					}
					data = []byte(strings.Replace(string(data), testCase.from, testCase.to, 1))
				}
				write(test, filepath.Join(scratch, file), data)
			}
			result := grainNode(test, filepath.Join(scratch, "testdata/path_probe.ts"), nativeCases)
			clean(test, testCase.name, result)
			if bytes.Equal(result.stdout, want.stdout) {
				test.Fatal("survived")
			}
			test.Logf(
				"caught by path bytes, first difference%d",
				firstDifference(string(result.stdout), string(want.stdout)),
			)
			// The fork's recording answers only the cut, so the mutant must part from it there too.
			if !recordingFork {
				segments := grainPathSegments(test, nativeCases, len(inputs))
				blockForkMutantCaught(
					test,
					recording,
					testCase.name,
					result.stdout,
					want.stdout,
					auditNames(inputs),
					func(index int) (string, fork_answers.Question, bool) {
						name, question := grainPathForkCase(inputs[index], segments[index])
						return name, question, cut[inputs[index].Name]
					},
				)
			}
		}(test)
	}
	if shard < grainCorpusShards {
		test.Logf(
			"%d contexts, %d physical files, all per-node getter bytes and parent-node call/map/each/parent restore bytes agree, and %d of Go's are held to the fork's recorded observations; %d output bytes",
			len(inputs),
			files,
			forkCompared,
			len(want.stdout),
		)
	}
}

// Go's and the release port's three timed runs are their own test beside the corpus shard of the same number,
// which owns the same contexts, so neither carries both the comparisons and the timings.
func runGrainPathThroughput(test *testing.T, shard int) {
	products := grainReady(test, "path")
	stop := grainOwn(test)
	defer stop()
	_, inputs, _, _ := grainPathInputs(test)
	inputs = grainSelect(inputs, shard)
	grainPlanted(test)
	if len(inputs) == 0 {
		test.Log("empty corpus group")
		return
	}
	goBinary := products.goBinary
	nativeCases, want := grainPathCases(test, goBinary, inputs)
	fast := products.release

	for _, side := range []struct {
		name, command string
		arguments     []string
	}{
		{"actual Go AstPath", goBinary, []string{"--facts", nativeCases}},
		{"native AstPath", fast, []string{nativeCases}},
	} {
		start := time.Now()
		for index := 0; index < 3; index++ {
			result := grainExecute(test, nil, side.command, side.arguments...)
			clean(test, side.name, result)
			equal(test, side.name, result.stdout, want.stdout)
		}
		test.Logf(
			"%s %.1f documents/s, three runs, full path observation I/O, AST parsing excluded",
			side.name,
			float64(3*len(inputs))/time.Since(start).Seconds(),
		)
	}
}

// grainPathCases writes a shard's contexts as the probes read them and returns Go's path bytes for them.
func grainPathCases(test *testing.T, goBinary string, inputs []auditInput) (string, run) {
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
	nativeCases := filepath.Join(dir, "native.txt")
	want := grainExecute(test, nil, goBinary, cases, nativeCases)
	clean(test, "actual Go AstPath", want)
	return nativeCases, want
}

// grainPathForkKeyGapQuestion is what the key witness asks the fork.
func grainPathForkKeyGapQuestion() fork_answers.Question {
	return fork_answers.Question{Options: grainPathForkKeyGapOptions}
}

// grainPathSegments is the file nativeCases, Go's AST transport for count contexts, cut into its cases.
func grainPathSegments(test *testing.T, nativeCases string, count int) []string {
	test.Helper()
	stream, readError := os.ReadFile(nativeCases)
	if readError != nil {
		test.Fatal(readError)
	}
	return blockForkSegments(test, stream, count)
}

// grainPathForkCases is the question the fork's recording answers about each of inputs on the cut, keyed by its case
// of Go's AST transport in the file nativeCases, beside Go's observation of it, want's line for it.
func grainPathForkCases(
	test *testing.T,
	inputs []auditInput,
	cut map[string]bool,
	nativeCases string,
	want []byte,
) []blockForkCase {
	test.Helper()
	observations := blockForkLines(test, "Go's AstPath", want, len(inputs))
	segments := grainPathSegments(test, nativeCases, len(inputs))
	var held []blockForkCase
	for index, input := range inputs {
		if cut[input.Name] {
			name, question := grainPathForkCase(input, segments[index])
			held = append(held, blockForkCase{name: name, question: question, text: observations[index]})
		}
	}
	return held
}

// grainPathForkUnion holds the fork's recording to every question the shards ask it: the key witness, and every
// context of the cut, keyed by Go's AST transport for it. With ADAMIC_RECORD_FORK set to a directory it asks the fork
// in ADAMIC_FORK_BUNDLES instead and records its answers into the directory's path.
func grainPathForkUnion(test *testing.T, inputs []auditInput, cut map[string]bool) {
	test.Helper()
	var asked []auditInput
	for _, input := range inputs {
		if cut[input.Name] {
			asked = append(asked, input)
		}
	}
	nativeCases, want := grainPathCases(test, grainProduct(test, "path", "go").goBinary, asked)
	held := grainPathForkCases(test, asked, cut, nativeCases, want.stdout)
	if record := os.Getenv("ADAMIC_RECORD_FORK"); record != "" {
		recorder, bundles := blockForkRecorder(test, filepath.Join(record, "path"))
		gap := grainExecute(test, nil, "node", "testdata/path_library.mjs", bundles, "--key-gap")
		clean(test, "the fork's key witness", gap)
		gapError := recorder.Record(
			"paths",
			grainPathForkKeyGapCase,
			grainPathForkKeyGapQuestion(),
			fork_answers.Printed(string(gap.stdout)),
		)
		if gapError != nil {
			test.Fatal(gapError)
		}
		observed := grainExecute(test, nil, "node", "testdata/path_library.mjs", bundles, nativeCases)
		clean(test, "the fork's AstPath", observed)
		observations := blockForkLines(test, "path_library.mjs", observed.stdout, len(asked))
		for index, context := range held {
			answer := blockForkAnswer(observations[index])
			if recordError := recorder.Record("paths", context.name, context.question, answer); recordError != nil {
				test.Fatal(recordError)
			}
		}
		if writeError := recorder.Write(); writeError != nil {
			test.Fatal(writeError)
		}
		test.Logf("recorded the fork's key witness and its observations of %d contexts into %s", len(asked), record)
		return
	}
	questions := map[string]fork_answers.Question{grainPathForkKeyGapCase: grainPathForkKeyGapQuestion()}
	for _, context := range held {
		questions[context.name] = context.question
	}
	fork_answers.Open(test, grainPathForkAnswers).RequireExactly(questions)
	test.Logf("the fork's recording answers the key witness and %d contexts", len(asked))
}

func TestMarkdownAstPath_000(test *testing.T) { test.Parallel(); runGrainPath(test, 0) }

func TestMarkdownAstPath_001(test *testing.T) { test.Parallel(); runGrainPath(test, 1) }

func TestMarkdownAstPath_002(test *testing.T) { test.Parallel(); runGrainPath(test, 2) }

func TestMarkdownAstPath_003(test *testing.T) { test.Parallel(); runGrainPath(test, 3) }

func TestMarkdownAstPath_004(test *testing.T) { test.Parallel(); runGrainPath(test, 4) }

func TestMarkdownAstPath_005(test *testing.T) { test.Parallel(); runGrainPath(test, 5) }

func TestMarkdownAstPath_006(test *testing.T) { test.Parallel(); runGrainPath(test, 6) }

func TestMarkdownAstPath_007(test *testing.T) { test.Parallel(); runGrainPath(test, 7) }

func TestMarkdownAstPath_008(test *testing.T) { test.Parallel(); runGrainPath(test, 8) }

func TestMarkdownAstPath_009(test *testing.T) { test.Parallel(); runGrainPath(test, 9) }

func TestMarkdownAstPath_010(test *testing.T) { test.Parallel(); runGrainPath(test, 10) }

func TestMarkdownAstPath_011(test *testing.T) { test.Parallel(); runGrainPath(test, 11) }

func TestMarkdownAstPathThroughput_000(test *testing.T) {
	test.Parallel()
	runGrainPathThroughput(test, 0)
}

func TestMarkdownAstPathThroughput_001(test *testing.T) {
	test.Parallel()
	runGrainPathThroughput(test, 1)
}

func TestMarkdownAstPathThroughput_002(test *testing.T) {
	test.Parallel()
	runGrainPathThroughput(test, 2)
}

func TestMarkdownAstPathThroughput_003(test *testing.T) {
	test.Parallel()
	runGrainPathThroughput(test, 3)
}

func TestMarkdownAstPathThroughput_004(test *testing.T) {
	test.Parallel()
	runGrainPathThroughput(test, 4)
}

func TestMarkdownAstPathThroughput_005(test *testing.T) {
	test.Parallel()
	runGrainPathThroughput(test, 5)
}

func TestMarkdownAstPathThroughput_006(test *testing.T) {
	test.Parallel()
	runGrainPathThroughput(test, 6)
}

func TestMarkdownAstPathThroughput_007(test *testing.T) {
	test.Parallel()
	runGrainPathThroughput(test, 7)
}

// TestMarkdownAstPathUnion holds the shards to every context, each once, and the fork's recording to every question
// they ask it (grainPathForkUnion). With ADAMIC_RECORD_FORK set it records the fork's answers instead.
func TestMarkdownAstPathUnion(test *testing.T) {
	test.Parallel()
	_, inputs, _, cut := grainPathInputs(test)
	grainUnion(test, inputs, 12, "TestMarkdownAstPath", "runGrainPath")
	// The timing shards select with the corpus shards' grainSelect, so the union above covers them too.
	grainVerifyChildren(test, "TestMarkdownAstPathThroughput", "runGrainPathThroughput", grainCorpusShards)
	grainPathForkUnion(test, inputs, cut)
}
