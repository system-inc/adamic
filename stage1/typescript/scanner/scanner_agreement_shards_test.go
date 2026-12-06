package scanner

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/corpus_files"
	"github.com/system-inc/adamic/internal/toolchain"
)

const repository = "../../.."
const compilerCommit = "050880ce59e30b356b686bd3144efe24f875ebc8"

var portFiles = []string{"characters.ts", "tokens.ts", "scanner.ts", "main.ts"}

type execution struct {
	output   []byte
	duration time.Duration
}

// Guarded output is captured in a file so the large corpus need not stay in memory while running.
func execute(test *testing.T, directory, name string, arguments ...string) execution {
	test.Helper()
	command := exec.Command(name, arguments...)
	command.Dir = directory
	output, temporaryFileError := os.CreateTemp(test.TempDir(), "stdout-")
	if temporaryFileError != nil {
		test.Fatal(temporaryFileError)
	}
	command.Stdout = output
	var stderr bytes.Buffer
	command.Stderr = &stderr
	started := time.Now()
	runError := child_guard.Run(command, child_guard.Options{})
	duration := time.Since(started)
	closeError := output.Close()
	if runError != nil || stderr.Len() != 0 {
		test.Fatalf("%s %v: %v\n%s", name, arguments, runError, &stderr)
	}
	if closeError != nil {
		test.Fatal(closeError)
	}
	data, readError := os.ReadFile(output.Name())
	if readError != nil {
		test.Fatal(readError)
	}
	return execution{data, duration}
}

func goOracle(test *testing.T) string {
	test.Helper()
	return filepath.Join(scannerOracleProduct(test), "oracle")
}

func buildPort(test *testing.T, directory string, sanitize bool) string {
	test.Helper()
	return filepath.Join(scannerPortProduct(test, directory, sanitize), "scanner")
}

func copyPort(test *testing.T, file, from, to string) string {
	test.Helper()
	directory := test.TempDir()
	for _, name := range portFiles {
		data, readError := os.ReadFile(name)
		if readError != nil {
			test.Fatal(readError)
		}
		source := string(data)
		if name == file {
			if strings.Count(source, from) != 1 {
				test.Fatalf("mutant must change exactly one site in %s: %q", file, from)
			}
			source = strings.Replace(source, from, to, 1)
		}
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return directory
}

func node(test *testing.T, directory, manifest string, count bool) execution {
	test.Helper()
	runner, absolutePathError := filepath.Abs(filepath.Join(repository, "oracle/node.mjs"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	arguments := []string{
		"--disable-warning=ExperimentalWarning",
		runner,
		filepath.Join(directory, "main.ts"),
		"--manifest",
		manifest,
	}
	if count {
		arguments = append(arguments, "--count")
	}
	return execute(test, "", "node", arguments...)
}

func difference(got, want []byte) string {
	if bytes.Equal(got, want) {
		return ""
	}
	gotLines, wantLines := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
	for index := 0; index < len(gotLines) || index < len(wantLines); index++ {
		left, right := "<EOF>", "<EOF>"
		if index < len(gotLines) {
			left = gotLines[index]
		}
		if index < len(wantLines) {
			right = wantLines[index]
		}
		if left != right {
			return fmt.Sprintf("line %d: port %q, Go %q", index+1, left, right)
		}
	}
	return "different bytes"
}

func compilerSource(test *testing.T) string {
	test.Helper()
	directory := os.Getenv("ADAMIC_TYPESCRIPT_SOURCE")
	if directory == "" {
		directory = filepath.Join(test.TempDir(), "typescript")
		// Clone messages are expected on stderr, so this setup command has its own log.
		command := toolchain.GitCommand(
			"clone",
			"--quiet",
			"--depth",
			"1",
			"--branch",
			"v6.0.3",
			"https://github.com/microsoft/TypeScript.git",
			directory,
		)
		output, combinedOutputError := command.CombinedOutput()
		if combinedOutputError != nil {
			test.Fatalf("clone pinned corpus: %v\n%s", combinedOutputError, output)
		}
	}
	// An environment override must be the same pinned checkout, not merely a directory with .ts files.
	command := toolchain.GitCommand("-C", directory, "rev-parse", "HEAD")
	output, outputError := command.Output()
	if outputError != nil || strings.TrimSpace(string(output)) != compilerCommit {
		test.Fatalf("TypeScript corpus must be v6.0.3 at %s, got %q (%v)", compilerCommit, output, outputError)
	}
	return filepath.Join(directory, "src/compiler")
}

func sourceFiles(test *testing.T, directory string) []string {
	test.Helper()
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if filepath.Clean(directory) == filepath.Join(root, "stage1") ||
		filepath.Clean(directory) == filepath.Clean(filepath.Join(repository, "stage1")) {
		// Every .ts file tracked under stage1, read as text to scan: the scanner follows no import, so what they
		// import is never read. Without .git, corpus_files asks git check-ignore which unrecorded files under stage1
		// the tree's ignore rules leave out, which reads the .gitignore of the root and of every directory down to
		// them.
		// Reads: stage1/*.ts
		// Reads: .gitignore
		// Reads: stage1/*.gitignore
		return corpus_files.Repository(test, root, []string{"stage1"}, []string{"*.ts"})
	}
	return corpus_files.Upstream(
		test,
		filepath.Dir(filepath.Dir(directory)),
		compilerCommit,
		[]string{"src/compiler"},
		[]string{"*.ts"},
	)
}

type corpus struct {
	all, edges, compiler string
	files, generated     int
}

func askedCorpus(test *testing.T) corpus {
	test.Helper()
	directory := test.TempDir()
	var all strings.Builder
	var edges strings.Builder
	var compiler strings.Builder
	compilerFiles := sourceFiles(test, compilerSource(test))
	for _, path := range compilerFiles {
		fmt.Fprintf(&compiler, "scan\t%s\n", path)
	}
	all.WriteString(compiler.String())
	stageFiles := sourceFiles(test, filepath.Join(repository, "stage1"))
	for _, path := range stageFiles {
		fmt.Fprintf(&all, "scan\t%s\n", path)
	}
	generated := 0
	add := func(mode, text string) {
		path := filepath.Join(directory, fmt.Sprintf("edge-%05d.ts", generated))
		generated++
		if writeError := os.WriteFile(path, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		fmt.Fprintf(&edges, "%s\t%s\n", mode, path)
	}
	// The oracle's token table, read from the cohere checkout, as the Go oracle itself is built from it.
	// Reads: cohere
	tokens, readError := os.ReadFile(
		filepath.Join(repository, "cohere/libraries/typescript_go/tsc/internal/scanner/scanner.go"),
	)
	if readError != nil {
		test.Fatal(readError)
	}
	// The oracle's table determines coverage, independently of the port's table.
	spellings := regexp.MustCompile(`"([^"\\]*(?:\\.[^"\\]*)*)":\s+ast.Kind(\w+)`).FindAllStringSubmatch(
		string(tokens),
		-1,
	)
	if len(spellings) < 100 {
		test.Fatal("oracle token table was not found")
	}
	for _, fields := range spellings {
		spelling, unquoteError := strconv.Unquote(`"` + fields[1] + `"`)
		if unquoteError != nil {
			test.Fatal(unquoteError)
		}
		add("scan", spelling)
		if strings.Contains(fields[2], "Token") {
			add("greater", spelling)
		}
	}
	for _, literal := range []string{
		"0",
		"9007199254740993",
		"1.25",
		".5",
		"1.",
		"1e3",
		"1E+3",
		"1e-9",
		"1e",
		"1e+",
		"01",
		"077",
		"088",
		"0_1",
		"1_2",
		"1__2",
		"1_",
		"_1",
		"1._2",
		"1.2_",
		"1e_2",
		"1e2_",
		"0x",
		"0XfF",
		"0x_1",
		"0x1__2",
		"0x1_",
		"0b",
		"0b_1",
		"0b102",
		"0o",
		"0o8",
		"0o7_7",
		"0o_7",
		"0o7__7",
		"1n",
		"1_2n",
		"0xFFn",
		"1.1n",
		"1e2n",
		"123abc",
		"0x1foo",
		"1_n",
		"01n",
		"0" + strings.Repeat("7", 40),
	} {
		add("scan", literal)
	}
	for _, prefix := range []string{"", "0x", "0X", "0o", "0O", "0b", "0B"} {
		for length := 1; length <= 100; length++ {
			for _, digit := range []string{"0", "1", "7", "9", "f"} {
				literal := prefix + strings.Repeat(digit, length)
				add("scan", literal)
				add("scan", literal+"n")
			}
		}
	}
	for _, literal := range []string{"1", "12", "123", "1.2", "1e2", "1e+2", "0xf", "0o7", "0b1"} {
		for position := 0; position <= len(literal); position++ {
			for _, separator := range []string{"_", "__", "___"} {
				add("scan", literal[:position]+separator+literal[position:])
			}
		}
	}
	escapes := []string{
		`\é`,
		`\😀`,
		"\\\u2028",
		"\\\u2029",
		`\x00`,
		`\xFF`,
		`\x0`,
		`\xGG`,
		`\u0000`,
		`\u00ff`,
		`\uD800`,
		`\uD83D\uDE00`,
		`\u{d800}\u{dc00}`,
		`\u{10ffff}`,
		`\u{110000}`,
		`\u{}`,
		`\u{0`,
		`\u{123q}`,
		`\u123`,
		`\u000G`,
		`\u{FFFFFFFFFFFFFFFFFFFFFFFF}`,
	}
	for code := rune(0); code < 128; code++ {
		escapes = append(escapes, "\\"+string(code))
	}
	for number := 0; number < 512; number++ {
		escapes = append(escapes, fmt.Sprintf(`\%03o`, number))
	}
	for _, escape := range escapes {
		for _, quote := range []string{`"`, `'`, "`"} {
			add("scan", quote+escape+quote)
			add("scan", quote+escape)
		}
	}
	for _, text := range []string{
		"",
		"é",
		"日本語",
		"𐐀",
		"a\u200c",
		"a\u200d",
		"a\u0300",
		"\u0300a",
		`\u0061`,
		`a\u0062`,
		`\u{10400}`,
		`\uD801\uDC00`,
		`a\u{}`,
		`a\u0020`,
		`a\u{110000}`,
		`\u{0}`,
		"#name",
		`#\u0061`,
		"#",
		"#1",
		"#!x\nx",
		"x #!x",
		"\ufffd x",
		"\ufeff a",
		"\u0085 a",
		"a\u2028b",
		"a\u2029b",
		"/** @deprecated @link x */ a",
		"/** @deprecatedx */ a",
		"/*x",
		"//x",
		"<<<<<<< ours\na\n=======\nb\n>>>>>>> theirs",
		// A conflict marker starts a line only when the character just before it is a line break.
		"\u2028<<<<<<< x",
		"\nab<<<<<<< x",
		"`a${b}c${d}e`",
		"`a\r\nb`",
	} {
		add("scan", text)
	}
	// Every Unicode identifier range's two ends, one before and one after, and one stride.
	table, readError := os.ReadFile(
		filepath.Join(
			repository,
			"cohere/libraries/typescript_go/tsc/internal/stringutil/identifier_parts_generated.go",
		),
	)
	if readError != nil {
		test.Fatal(readError)
	}
	ranges := regexp.MustCompile(`\{(0x[0-9A-Fa-f]+), (0x[0-9A-Fa-f]+), (\d+)\}`).FindAllStringSubmatch(
		string(table),
		-1,
	)
	if len(ranges) < 1000 {
		test.Fatal("oracle Unicode ranges were not found")
	}
	for _, match := range ranges {
		fields := match[1:]
		low, parseError := strconv.ParseInt(fields[0], 0, 32)
		if parseError != nil {
			test.Fatal(parseError)
		}
		high, parseError := strconv.ParseInt(fields[1], 0, 32)
		if parseError != nil {
			test.Fatal(parseError)
		}
		stride, parseError := strconv.Atoi(strings.TrimSuffix(fields[2], ","))
		if parseError != nil {
			test.Fatal(parseError)
		}
		for _, point := range []int64{low - 1, low, low + int64(stride), high, high + 1} {
			if point < 0 || point > 0x10ffff || point >= 0xd800 && point <= 0xdfff {
				continue
			}
			character := string(rune(point))
			add("scan", character+" a"+character+" "+fmt.Sprintf(`\u{%x} a\u{%x}`, point, point))
		}
	}
	for _, text := range []string{
		`"😀𐐀"`,
		`'😀𐐀'`,
		`"😀𐐀`,
		"`😀𐐀`",
		"`😀𐐀",
		"/*😀𐐀*/x",
		"/*😀𐐀",
		"//😀𐐀\nx",
		"//😀\u2028x",
		"/*😀\u2029*/x",
		"#!😀\nx",
	} {
		add("scan", text)
	}
	add("template", "`😀${x}𐐀`")
	for _, text := range []string{"`a${b}c${d}e`", "`a${b}\\uZZZZ`", "`a${b}\\1`"} {
		add("template", text)
	}
	for _, text := range []string{
		`/abc/g`,
		`/a\/b/i`,
		`/[/]/g`,
		`/[[]/v`,
		`/a`,
		`/a ;`,
		`/a) ; x`,
		`/[a`,
		"/a\nnext",
		"/a\u2028b/g",
		`/=abc/`,
		`/x/é`,
		`/\u{d800}/u`,
		`/(?<x>a)/`,
		`/a/vu`,
		`/x/gg`,
		`a/b/c`,
		"//x\n/ok/",
	} {
		add("regex", text)
		add("scan", text)
	}
	for _, text := range []string{" hello\nworld <x> { }", "\n  \t", "x>y}z", "é😀", "<x>words</x>", "\n\n<x>"} {
		add("jsx", text)
	}
	all.WriteString(edges.String())
	write := func(name, text string) string {
		path := filepath.Join(directory, name)
		if writeError := os.WriteFile(path, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		return path
	}
	test.Logf("%d compiler files, %d stage1 files, %d generated inputs", len(compilerFiles), len(stageFiles), generated)
	return corpus{
		write("all.txt", all.String()),
		write("edges.txt", edges.String()),
		write("compiler.txt", compiler.String()),
		len(compilerFiles) + len(stageFiles),
		generated,
	}
}

// Not parallel: best-of-five scanner throughput timing requires exclusive CPU use.
func TestPerformance(test *testing.T) {
	if os.Getenv("ADAMIC_SCANNER_BENCH") == "" {
		test.Skip("set ADAMIC_SCANNER_BENCH=1 for best-of-five throughput")
	}
	asked := askedCorpus(test)
	oracle := goOracle(test)
	directory := copyPort(test, "", "", "")
	binary := buildPort(test, directory, false)
	want := execute(test, "", oracle, "--manifest", asked.compiler, "--count").output
	tokens, parseError := strconv.Atoi(strings.TrimSpace(string(want)))
	if parseError != nil {
		test.Fatal(parseError)
	}
	best := map[string]time.Duration{}
	for round := 0; round < 5; round++ {
		for _, side := range []struct {
			name string
			run  func() execution
		}{
			{"native", func() execution { return execute(test, "", binary, "--manifest", asked.compiler, "--count") }},
			{"Go", func() execution { return execute(test, "", oracle, "--manifest", asked.compiler, "--count") }},
			{"Node", func() execution { return node(test, directory, asked.compiler, true) }},
		} {
			result := side.run()
			if !bytes.Equal(result.output, want) {
				test.Fatalf("%s count %q, Go %q", side.name, result.output, want)
			}
			if best[side.name] == 0 || result.duration < best[side.name] {
				best[side.name] = result.duration
			}
			test.Logf("round %d %s %.6fs", round+1, side.name, result.duration.Seconds())
		}
	}
	for _, name := range []string{"native", "Go", "Node"} {
		test.Logf(
			"%s best of 5: %d tokens / %.6fs = %.0f tokens/s",
			name,
			tokens,
			best[name].Seconds(),
			float64(tokens)/best[name].Seconds(),
		)
	}
}
