package markdown_blocks

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/fork_answers"
	"github.com/system-inc/adamic/stage1/cohere/markdown_blocks/oracles"
)

// frontMatterForkAnswers holds the front matter cohere's Prettier fork's markdown parser found in each of
// TestFrontMatterStage's inputs, relative to stage1/cohere/markdown_blocks, beside the other recordings in
// oracles/testdata. With ADAMIC_RECORD_FORK set to a directory, TestFrontMatterStage asks the fork in
// ADAMIC_FORK_BUNDLES instead and records its answers into the directory's frontmatter, to be committed here.
const frontMatterForkAnswers = "oracles/testdata/forkanswers/frontmatter"

// frontMatterForkOptions is what frontmatter_library.mjs asks the fork about each input, the options part of every
// answer's key.
const frontMatterForkOptions = "frontmatter_library.mjs: the markdown bundle's parsers.markdown.parse of the text, " +
	"and its front matter node's fields with the text's raw front matter blanked, as one escaped line"

// frontMatterForkCase is the case the fork's answer for input is recorded as, and its question.
func frontMatterForkCase(input auditInput) (string, fork_answers.Question) {
	return input.Name, fork_answers.Question{Options: frontMatterForkOptions, Input: input.Text}
}

// frontMatterForkGroup is the group, and so the file, input's answer is recorded in, by the family its name places it
// in: the audit corpus, the delimiter, language, value and suffix grid, the trims and short texts, and the long
// Unicode literal, whose answer alone is about 440 KB.
func frontMatterForkGroup(name string) string {
	switch {
	case name == "generated/front-matter/unicode":
		return "unicode"
	case strings.HasPrefix(name, "generated/front-matter/trim-"),
		strings.HasPrefix(name, "generated/front-matter/short-"):
		return "edges"
	case strings.HasPrefix(name, "generated/front-matter/"):
		return "grid"
	}
	return "corpus"
}

// Not parallel: shared markdownMemory configuration; existing helper controls parallel execution.
func TestFrontMatterStage(test *testing.T) {
	parallelMarkdown(test)
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	inputs, files := auditCorpus(test, root)
	// This file sweep is small beside the mandatory generated and fixed checks.
	selection := selectMarkdownFiles(test, root, inputs, files, 1)
	if selection.Sample {
		test.Log(selection.Log(test.Name()))
	}
	inputs, files = selectedMarkdownInputs(inputs, files, selection)
	original := len(inputs)
	for _, start := range []string{"---", "+++"} {
		for _, language := range []string{
			"",
			"yaml",
			"toml",
			"json",
			"YAML",
			" yaml ",
			"\t yaml\t",
			"\ufeffyaml\ufeff",
			"\u0085yaml\u0085",
			"😀",
			"\u2000\u3000",
			"\r",
		} {
			for _, end := range []string{"---", "+++", "...", "missing"} {
				for _, value := range []string{
					"",
					"x: 1",
					"😀😀\n漢字",
					"a\r\nb\rc",
					"a\t\x00b",
					"x\n---\ny",
					"\n\n",
					"\u2028\u2029",
				} {
					for _, suffix := range []string{"", "\n# h\n", "suffix\n", "😀\n\n"} {
						text := start + language + "\n" + value + "\n" + end + suffix
						inputs = append(inputs, auditInput{
							Name: fmt.Sprintf("generated/front-matter/%d", len(inputs)-original),
							Text: text,
						})
					}
				}
			}
		}
	}
	for _, code := range []rune{
		9,
		10,
		11,
		12,
		13,
		32,
		0x85,
		0xa0,
		0x1680,
		0x180e,
		0x2028,
		0x2029,
		0x202f,
		0x205f,
		0x3000,
		0xfeff,
		0xffff,
		0x10000,
		0x10ffff,
	} {
		inputs = append(inputs, auditInput{
			Name: fmt.Sprintf("generated/front-matter/trim-%x", code),
			Text: "---" + string(code) + "yaml" + string(code) + "\nx\n...",
		})
	}
	for code := rune(0x2000); code <= 0x200b; code++ {
		inputs = append(inputs, auditInput{
			Name: fmt.Sprintf("generated/front-matter/trim-%x", code),
			Text: "---" + string(code) + "yaml" + string(code) + "\nx\n...",
		})
	}
	for index, text := range []string{
		"",
		"---",
		"+++",
		"---\n---",
		"---\n...",
		"---yaml\n...",
		"---json\n...",
		"\ufeff---\nx\n---",
		"\n---\nx\n---",
		"---\nx\n---suffix",
		"---\nx\n...suffix",
		"+++\nx\n+++suffix",
	} {
		inputs = append(
			inputs,
			auditInput{Name: fmt.Sprintf("generated/front-matter/short-%d", index), Text: text},
		)
	}
	// A long literal checks UTF-16 blanking across all Unicode scalar ranges without
	// constructing 65,536 almost-identical one-character tests.
	var unicode strings.Builder
	for code := rune(0); code <= 0xffff; code++ {
		if code >= 0xd800 && code <= 0xdfff {
			continue
		}
		unicode.WriteRune(code)
	}
	inputs = append(
		inputs,
		auditInput{Name: "generated/front-matter/unicode", Text: "---\n" + unicode.String() + "😀\U0010ffff\n---\n# h"},
	)
	dir := test.TempDir()
	encode := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	var batch strings.Builder
	for _, input := range inputs {
		batch.WriteString("x" + encode.Replace(input.Text) + "\n")
	}
	cases := filepath.Join(dir, "cases.txt")
	write(test, cases, []byte(batch.String()))
	if directory := os.Getenv("ADAMIC_RECORD_FORK"); directory != "" {
		frontMatterRecordFork(test, inputs, cases, filepath.Join(directory, "frontmatter"))
		return
	}
	goBinary := frontMatterGoOracle(test)
	want := execute(test, nil, goBinary, cases)
	clean(test, "Go front matter", want)
	main, absolutePathError := filepath.Abs("testdata/frontmatter_probe.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program := lowered(test, main)
	binary := filepath.Join(probeNative(test, frontMatterProbe, native_runtime.Options{Sanitize: true}), "port")
	got := sanitizedRun(test, binary, cases)
	for _, side := range []struct {
		name   string
		result run
	}{
		{"native front matter", got}, {"source Node front matter", onNode(test, main, cases)},
		{"JavaScript backend front matter", onJavaScriptBackend(test, program, cases)},
	} {
		clean(test, side.name, side.result)
		equal(test, side.name, side.result.stdout, want.stdout)
	}
	if report := leaks(test, program, binary, cases); report != "" {
		test.Fatal(report)
	}
	forkAnswers := frontMatterRecordedFork(test, inputs, want.stdout)
	for _, mutation := range []struct{ name, from, to string }{
		{"YAML fallback delimiter", "language === 'yaml'", "language === 'toml'"},
		{"UTF-16 blank prefix", "' '.repeat(index - start)", "' '.repeat(index - start + 1)"},
		{"JavaScript BOM trimming", "code === 0xfeff", "code === 0xfffe"},
	} {
		test.Run(mutation.name, func(test *testing.T) {
			test.Parallel()
			scratch := test.TempDir()
			for _, name := range []string{"frontmatter.ts", "codec.ts"} {
				source, readError := os.ReadFile(name)
				if readError != nil {
					test.Fatal(readError)
				}
				if name == "frontmatter.ts" {
					if strings.Count(string(source), mutation.from) != 1 {
						test.Fatal("mutant must change exactly one site")
					}
					source = []byte(strings.Replace(string(source), mutation.from, mutation.to, 1))
				}
				write(test, filepath.Join(scratch, name), source)
			}
			if createDirectoryError := os.Mkdir(
				filepath.Join(scratch, "testdata"),
				0o755,
			); createDirectoryError != nil {
				test.Fatal(createDirectoryError)
			}
			source, readError := os.ReadFile(main)
			if readError != nil {
				test.Fatal(readError)
			}
			mutantMain := filepath.Join(scratch, "testdata/frontmatter_probe.ts")
			write(test, mutantMain, source)
			answer := onNode(test, mutantMain, cases)
			clean(test, "source Node output-only mutant", answer)
			if bytes.Equal(answer.stdout, want.stdout) {
				test.Fatal("mutant survived")
			}
			offset := firstDifference(string(answer.stdout), string(want.stdout))
			index := bytes.Count(want.stdout[:offset], []byte("\n"))
			test.Logf("source Node output-only mutant caught at output byte %d by %s", offset, inputs[index].Name)
			// The fork's recorded answers catch it on their own too, so the recording still bites without Go.
			if bytes.Equal(answer.stdout, forkAnswers) {
				test.Fatal("mutant survived the fork's recorded answers")
			}
			offset = firstDifference(string(answer.stdout), string(forkAnswers))
			index = bytes.Count(forkAnswers[:offset], []byte("\n"))
			test.Logf("the fork's recorded answers catch it at output byte %d by %s", offset, inputs[index].Name)
		})
	}
	fast := filepath.Join(probeNative(test, frontMatterProbe, native_runtime.Options{}), "port")
	// node.mjs loads adamic.mjs, which re-exports json_encode.mjs and json_decode.mjs.
	// Reads: oracle/node.mjs
	// Reads: oracle/adamic.mjs
	// Reads: oracle/json_decode.mjs
	// Reads: oracle/json_encode.mjs
	runner, absolutePathError := filepath.Abs(filepath.Join(repository, "oracle/node.mjs"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, side := range []struct {
		name, command string
		arguments     []string
	}{
		{"Go front-matter stage", goBinary, []string{cases}},
		{"native front-matter stage", fast, []string{cases}},
		{
			"source Node front-matter stage",
			"node",
			[]string{"--disable-warning=ExperimentalWarning", runner, main, cases},
		},
	} {
		var elapsed time.Duration
		for round := 0; round < 3; round++ {
			start := time.Now()
			answer := execute(test, nil, side.command, side.arguments...)
			elapsed += time.Since(start)
			clean(test, side.name, answer)
			equal(test, side.name, answer.stdout, want.stdout)
		}
		test.Logf(
			"parser-stage throughput %s %.1f texts/s, 3 runs %.6fs; startup/protocol/I/O included, no Markdown layout measured",
			side.name,
			float64(len(inputs)*3)/elapsed.Seconds(),
			elapsed.Seconds(),
		)
	}
	test.Logf(
		"front-matter stage %d physical Markdown files and %d generated cases, %d total: Go/native/source Node/backend/the fork's recorded answers byte parity, ASan/UBSan/leaks",
		files,
		len(inputs)-files,
		len(inputs),
	)
}

// frontMatterGoOracle is the Go side, cohere with the driver and bridge its overlay lays over it, a product built ahead
// (#5qykzj5).
func frontMatterGoOracle(test *testing.T) string {
	test.Helper()
	return oracles.FrontMatterGoOracle(test)
}

// frontMatterRecordedFork is the fork's recorded answer for every one of inputs, a line each, as
// frontmatter_library.mjs printed them, held to the whole set of inputs and to Go's line for each, goLines, so an input
// added, dropped or changed, or an answer that parts from Go's, fails here, naming it.
func frontMatterRecordedFork(test *testing.T, inputs []auditInput, goLines []byte) []byte {
	test.Helper()
	lines := strings.Split(string(goLines), "\n")
	if len(lines) != len(inputs)+1 || lines[len(inputs)] != "" {
		test.Fatalf("Go printed %d front matter lines for %d inputs", len(lines)-1, len(inputs))
	}
	recording := fork_answers.Open(test, frontMatterForkAnswers)
	asked := map[string]fork_answers.Question{}
	var answers strings.Builder
	disagreements := 0
	for index, input := range inputs {
		name, question := frontMatterForkCase(input)
		asked[name] = question
		answer, recorded := recording.Answer(name, question)
		switch {
		case !recorded:
			// Answer has failed the test already, naming the case.
		case answer.IsRefusal():
			test.Errorf("the fork's recorded answer for %s is %s, and the fork parses every input", name, answer)
		case !answer.Matches(lines[index]):
			disagreements++
			if disagreements <= 20 {
				offset := firstDifference(*answer.Output, lines[index])
				test.Errorf(
					"%s: the fork's recorded front matter and Go's part at byte %d, the fork's %q and Go's %q",
					name,
					offset,
					frontMatterWindow(*answer.Output, offset),
					frontMatterWindow(lines[index], offset),
				)
			}
		default:
			answers.WriteString(*answer.Output + "\n")
		}
	}
	recording.RequireExactly(asked)
	if disagreements != 0 {
		test.Errorf("the fork's recorded front matter and Go's part on %d of %d inputs", disagreements, len(inputs))
	}
	if test.Failed() {
		test.FailNow()
	}
	return []byte(answers.String())
}

// frontMatterWindow is the bytes of line around offset a failure shows, since one answer runs to 440 KB.
func frontMatterWindow(line string, offset int) string {
	return line[max(offset-40, 0):min(offset+40, len(line))]
}

// frontMatterRecordFork asks the fork's bundles in ADAMIC_FORK_BUNDLES for the front matter of every one of inputs,
// the lines of cases, through frontmatter_library.mjs, and records each answer into directory, which must be new.
func frontMatterRecordFork(test *testing.T, inputs []auditInput, cases, directory string) {
	test.Helper()
	bundles := os.Getenv("ADAMIC_FORK_BUNDLES")
	if bundles == "" {
		test.Fatal("ADAMIC_RECORD_FORK records the fork's answers, and ADAMIC_FORK_BUNDLES names no bundles to ask")
	}
	recorder, recorderError := fork_answers.NewRecorder(directory, bundles)
	if recorderError != nil {
		test.Fatal(recorderError)
	}
	script, absolutePathError := filepath.Abs("testdata/frontmatter_library.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	result := execute(test, nil, "node", script, bundles, cases)
	clean(test, "the fork's front matter", result)
	lines := strings.Split(string(result.stdout), "\n")
	if len(lines) != len(inputs)+1 || lines[len(inputs)] != "" {
		test.Fatalf("frontmatter_library.mjs printed %d lines for %d inputs", len(lines)-1, len(inputs))
	}
	for index, input := range inputs {
		name, question := frontMatterForkCase(input)
		recordError := recorder.Record(
			frontMatterForkGroup(input.Name),
			name,
			question,
			fork_answers.Printed(lines[index]),
		)
		if recordError != nil {
			test.Fatal(recordError)
		}
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	test.Logf("recorded the fork's front matter for %d inputs into %s", len(inputs), directory)
}
