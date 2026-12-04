package markdownblocks

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/markdownblocks/oracles"
)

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
	for _, text := range []string{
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
			auditInput{Name: fmt.Sprintf("generated/front-matter/short-%d", len(inputs)), Text: text},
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
	cohere := filepath.Join(root, "cohere")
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
	fork := os.Getenv("ADAMIC_MARKDOWNBLOCKS_FORK")
	if fork == "" {
		fork = filepath.Join(cohere, "internal/format/prettier/bundles")
	}
	for _, name := range []string{"standalone.js", "plugins/markdown.js"} {
		original, readError := os.ReadFile(filepath.Join(cohere, "internal/format/prettier/bundles", name))
		if readError != nil {
			test.Fatal(readError)
		}
		installed, readError := os.ReadFile(filepath.Join(fork, name))
		if readError != nil {
			test.Fatal(readError)
		}
		equal(test, "pinned parser "+name, installed, original)
	}
	script, absolutePathError := filepath.Abs("testdata/frontmatter_library.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	library := execute(test, nil, "node", script, fork, cases)
	clean(test, "original parser front matter", library)
	equal(test, "original parser front matter", library.stdout, want.stdout)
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
		})
	}
	fast := filepath.Join(probeNative(test, frontMatterProbe, native_runtime.Options{}), "port")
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
		"front-matter stage %d physical Markdown files and %d generated cases, %d total: Go/native/source Node/backend/pinned library byte parity, ASan/UBSan/leaks",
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
