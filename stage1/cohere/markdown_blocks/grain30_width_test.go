package markdown_blocks

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/stage1/cohere/markdown_blocks/oracles"
)

func grainWidthInputs(test *testing.T) (string, []auditInput, int) {
	return oracles.GrainWidthInputs(test)
}

func runGrainWidth(test *testing.T, shard int) {

	widthDependencies := os.Getenv("ADAMIC_MARKDOWNWIDTH_DEPS")
	if widthDependencies == "" {
		test.Skip(
			"set ADAMIC_MARKDOWNWIDTH_DEPS to an npm install of emoji-regex@10.6.0, get-east-asian-width@1.6.0 and narrow-emojis@0.0.3; the gate skips this oracle until #xq2ecw6 (setup --gate-inputs) installs it",
		)
	}
	products := grainReady(test, "width")
	if shard == 11 {
		generator := grainGenerator(test, "width")
		formatter := grainTool(test, "formatter")
		stop := grainOwn(test)
		defer stop()
		grainRegenerate(test, "width", generator, formatter)
		grainPlanted(test)
		return
	}
	stop := grainOwn(test)
	defer stop()
	_, inputs, files := grainWidthInputs(test)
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
	batch := grainWidthBatch(inputs)
	cases := filepath.Join(dir, "cases.txt")
	write(test, cases, batch)
	goBinary := products.goBinary

	var want run
	var forkWidths run
	if shard < grainCorpusShards {
		want = grainExecute(test, nil, goBinary, cases)
		_, recorded := grainWidthFullAnswers(test, goBinary)
		forkWidths = run{stdout: grainWidthShardLines(test, recorded.stdout, shard)}
	} else {
		want, forkWidths = grainWidthFullAnswers(test, goBinary)
	}
	clean(test, "Go StringWidth", want)
	library := grainExecute(test, nil, "node", "testdata/width_library.mjs", widthDependencies, cases)
	clean(test, "original dependencies", library)
	equal(test, "Go versus original dependencies", library.stdout, want.stdout)
	equal(test, "the fork's recorded group-fit widths", forkWidths.stdout, want.stdout)
	main := products.main
	if shard < grainCorpusShards {
		answer := grainExecute(test, []string{"ASAN_OPTIONS=detect_leaks=0"}, products.sanitized, cases)

		for _, side := range []struct {
			name   string
			result run
		}{
			{"native", answer},
			{"source Node", grainNode(test, main, cases)},
			{"backend", grainNode(test, products.backend, cases)},
		} {
			clean(test, side.name, side.result)
			if grainDifference(side.result.stdout, want.stdout) != nil {
				gotLines := strings.Split(string(side.result.stdout), "\n")
				wantLines := strings.Split(string(want.stdout), "\n")
				for index := range wantLines {
					if index >= len(gotLines) || gotLines[index] != wantLines[index] {
						test.Fatalf(
							"%s mismatch %q got %q want %q",
							side.name,
							inputs[index].Name,
							gotLines[index],
							wantLines[index],
						)
					}
				}
			}
		}
		if report := grainLeaks(test, products, cases); report != "" {
			test.Fatal(report)
		}
	}

	for mutationIndex, testCase := range []struct{ name, from, to string }{
		{"East Asian width", "inRanges(code, wideRanges) ? 2 : 1", "inRanges(code, wideRanges) ? 1 : 1"},
		{"narrow emoji", "=== end ? 1 : 2", "=== end ? 2 : 2"},
		{"ASCII DEL shortcut", "code > 0x7f", "code > 0x7e"},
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
			for _, fileName := range []string{
				"width.ts",
				"widthTables.ts",
				"widthRuneRanges.ts",
				"emojiMatcher.ts",
				"codec.ts",
				"testdata/width_probe.ts",
			} {
				content, readError := os.ReadFile(fileName)
				if readError != nil {
					test.Fatal(readError)
				}
				if fileName == "width.ts" {
					if strings.Count(string(content), testCase.from) != 1 {
						test.Fatal("mutation anchor")
					}
					content = []byte(strings.Replace(string(content), testCase.from, testCase.to, 1))
				}
				write(test, filepath.Join(scratch, fileName), content)
			}
			run := grainNode(test, filepath.Join(scratch, "testdata/width_probe.ts"), cases)
			clean(test, testCase.name, run)
			if bytes.Equal(run.stdout, want.stdout) {
				test.Fatal("survived")
			}
			test.Log("caught by observable width output")
		}(test)
	}
	if shard < grainCorpusShards {

		if os.Getenv("ADAMIC_MARKDOWN_BENCH") != "" {
			fast := products.release

			for _, side := range []struct {
				name, command string
				arguments     []string
			}{{"Go", goBinary, []string{cases}}, {"native", fast, []string{cases}}, {
				"original Node dependencies",
				"node",
				[]string{"testdata/width_library.mjs", widthDependencies, cases},
			}} {
				started := time.Now()
				for index := 0; index < 3; index++ {
					run := grainExecute(test, nil, side.command, side.arguments...)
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
			result := grainExecute(test, nil, products.release, cases)
			clean(test, "release width", result)
			equal(test, "release width", result.stdout, want.stdout)
		}
		test.Logf(
			"%d widths: %d repository files, source lines, the width tables' range edges and generated sequences",
			len(inputs),
			files,
		)

	}

}

func grainWidthBatch(inputs []auditInput) []byte { return oracles.GrainWidthBatch(inputs) }

// Every shard reads Go's and the fork's widths for the whole corpus, the same answers every time. Go's are a product
// keyed by the Go oracle's bytes and the whole batch, and the fork's are its recorded answers, held to Go's as they're
// read. The three mutant shards hold their mutants to these, and the corpus shards run Go live on their own groups and
// hold it to the fork's recorded widths for that group (grainWidthShardLines). The original dependencies run live here.
func grainWidthFullAnswers(test *testing.T, binary string) (run, run) {
	goWidths, forkWidths := oracles.GrainWidthFullAnswers(test, binary)
	return run{stdout: goWidths}, run{stdout: forkWidths}
}

// grainWidthShardLines is the lines of widths, a line for each of GrainWidthInputs' inputs, that grainSelect gives
// shard: every line whose index leaves shard as its remainder by grainCorpusShards, in order.
func grainWidthShardLines(test *testing.T, widths []byte, shard int) []byte {
	test.Helper()
	lines := strings.SplitAfter(string(widths), "\n")
	if lines[len(lines)-1] != "" {
		test.Fatalf("the fork's recorded widths end in %q, and every width ends its line", lines[len(lines)-1])
	}
	var selected strings.Builder
	for index, line := range lines[:len(lines)-1] {
		if index%grainCorpusShards == shard {
			selected.WriteString(line)
		}
	}
	return []byte(selected.String())
}

func TestMarkdownUnicodeWidths_000(test *testing.T) { test.Parallel(); runGrainWidth(test, 0) }

func TestMarkdownUnicodeWidths_001(test *testing.T) { test.Parallel(); runGrainWidth(test, 1) }

func TestMarkdownUnicodeWidths_002(test *testing.T) { test.Parallel(); runGrainWidth(test, 2) }

func TestMarkdownUnicodeWidths_003(test *testing.T) { test.Parallel(); runGrainWidth(test, 3) }

func TestMarkdownUnicodeWidths_004(test *testing.T) { test.Parallel(); runGrainWidth(test, 4) }

func TestMarkdownUnicodeWidths_005(test *testing.T) { test.Parallel(); runGrainWidth(test, 5) }

func TestMarkdownUnicodeWidths_006(test *testing.T) { test.Parallel(); runGrainWidth(test, 6) }

func TestMarkdownUnicodeWidths_007(test *testing.T) { test.Parallel(); runGrainWidth(test, 7) }

func TestMarkdownUnicodeWidths_008(test *testing.T) { test.Parallel(); runGrainWidth(test, 8) }

func TestMarkdownUnicodeWidths_009(test *testing.T) { test.Parallel(); runGrainWidth(test, 9) }

func TestMarkdownUnicodeWidths_010(test *testing.T) { test.Parallel(); runGrainWidth(test, 10) }

func TestMarkdownUnicodeWidths_011(test *testing.T) { test.Parallel(); runGrainWidth(test, 11) }

func TestMarkdownUnicodeWidthsUnion(test *testing.T) {
	test.Parallel()
	_, inputs, _ := grainWidthInputs(test)
	grainUnion(test, inputs, 12, "TestMarkdownUnicodeWidths", "runGrainWidth")
}
