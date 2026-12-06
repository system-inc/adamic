package regex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/system-inc/adamic/internal/build_cache"
	_ "github.com/system-inc/adamic/internal/compiler_job_server"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/internal/toolchain"
	"github.com/system-inc/adamic/stage1/cohere/lint/regex/oracles"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func run(test *testing.T, cwd, command string, arguments ...string) []byte {
	test.Helper()
	process := exec.Command(command, arguments...)
	process.Dir = cwd
	if !strings.ContainsRune(command, filepath.Separator) {
		// A bare name (node) is a tool: the one internal/toolchain resolves, with a tool's environment, not PATH's, run
		// in cwd with PWD to match. A program a test built (an oracle, the native runner) runs as named, with this
		// process's environment.
		process = toolchain.CommandIn(cwd, command, arguments...)
	}
	var out bytes.Buffer
	var stderr bytes.Buffer
	process.Stdout = &out
	process.Stderr = &stderr
	if runError := process.Run(); runError != nil || stderr.Len() != 0 {
		test.Fatalf("%s: %v stderr=%s", command, runError, stderr.String())
	}
	return out.Bytes()
}

// absolute is path made absolute against the working directory, failing test when that can't be read.
func absolute(test *testing.T, path string) string {
	test.Helper()
	resolved, absolutePathError := filepath.Abs(path)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return resolved
}

// backends are the runner's answers on source Node, emitted JS and sanitized native, the last two built ahead by
// runnerProduct from the same source tree.
func backends(test *testing.T, root, product string) [][]byte {
	test.Helper()
	entry := filepath.Join(root, "testdata/runner.a")
	repository := absolute(test, "../../../..")
	// node.mjs loads adamic.mjs, which re-exports json_encode.mjs and json_decode.mjs.
	// Reads: oracle/node.mjs
	// Reads: oracle/adamic.mjs
	// Reads: oracle/json_decode.mjs
	// Reads: oracle/json_encode.mjs
	return [][]byte{run(
		test,
		root,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "oracle/node.mjs"),
		entry,
	), run(
		test,
		root,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "oracle/node.mjs"),
		filepath.Join(product, "runner.js"),
	), run(test, root, filepath.Join(product, "runner"))}
}

// corpusFiles are the runner's inputs as generate.py writes them: corpus.a, which joins the parts in corpus.json's
// order, and the parts.
var corpusFiles = []string{
	"testdata/corpus.a",
	"testdata/corpus_controls.a",
	"testdata/corpus_identifiers.a",
	"testdata/corpus_comments.a",
}

// translationMutant is the one translation character TestFixedPatterns changes in patterns.a.
var translationMutant = [2]string{"/PaginationInput(", "/PaginationInputBROKEN("}

// writeTranslationMutant writes the runner's source tree into directory with translationMutant applied.
func writeTranslationMutant(directory string) error {
	if createDirectoryError := os.MkdirAll(filepath.Join(directory, "testdata"), 0o755); createDirectoryError != nil {
		return createDirectoryError
	}
	for _, name := range slices.Concat([]string{"patterns.a", "testdata/runner.a"}, corpusFiles) {
		content, readError := os.ReadFile(name)
		if readError != nil {
			return readError
		}
		if name == "patterns.a" {
			content = bytes.Replace(content, []byte(translationMutant[0]), []byte(translationMutant[1]), 1)
		}
		if writeError := os.WriteFile(filepath.Join(directory, name), content, 0o644); writeError != nil {
			return writeError
		}
	}
	return nil
}

// corpusPaths are corpusFiles named from the repository root, as a product's key names its files.
func corpusPaths() []string {
	paths := []string{}
	for _, name := range corpusFiles {
		paths = append(paths, "stage1/cohere/lint/regex/"+name)
	}
	return paths
}

// runnerProducts are the real runner's product and the mutant's, each looked up once.
var runnerProducts [2]struct {
	once      sync.Once
	directory string
}

// runnerProduct is testdata/runner.a lowered once to emitted JS (runner.js) and a sanitized native binary (runner),
// built ahead so the unit only runs them. With mutant, it is built from writeTranslationMutant's tree, which the
// product also holds (mutant/) for source Node. Its key is the runner's sources (patterns.a, runner.a and
// corpusFiles), every file go list says the lowering and building packages compile (GoInputs: their sources, embedded
// runtime and modules, Go and C), the mutation, clang and the native flags. Each is looked up once per process.
func runnerProduct(test *testing.T, mutant bool) string {
	test.Helper()
	product := &runnerProducts[0]
	if mutant {
		product = &runnerProducts[1]
	}
	product.once.Do(func() { product.directory = buildRunnerProduct(test, mutant) })
	if product.directory == "" {
		test.Fatal("runner product lookup did not complete")
	}
	return product.directory
}

func buildRunnerProduct(test *testing.T, mutant bool) string {
	test.Helper()
	// Reads: cohere
	compiler, goInputsError := build_cache.GoInputs(
		"regex-runner",
		"./internal/load ./internal/lower ./internal/javascript ./internal/native",
		nil,
		nil,
	)
	if goInputsError != nil {
		test.Fatal(goInputsError)
	}
	inputs := build_cache.Inputs{
		Name: "regex-runner",
		Files: slices.Concat([]string{
			"stage1/cohere/lint/regex/patterns.a",
			"stage1/cohere/lint/regex/testdata/runner.a",
		}, corpusPaths(), compiler.Files),
		Flags: slices.Concat(
			compiler.Flags,
			native_runtime.Flags(native_runtime.Options{Sanitize: true}),
			[]string{"ADAMIC_NATIVE_SPLIT=" + os.Getenv("ADAMIC_NATIVE_SPLIT")},
		),
		Toolchain: slices.Concat(compiler.Toolchain, []string{build_cache.CompilerReport("clang")}),
	}
	if mutant {
		inputs.Name = "regex-runner-mutant"
		inputs.Flags = append(
			inputs.Flags,
			"mutant "+strconv.Quote(translationMutant[0])+" "+strconv.Quote(translationMutant[1]),
		)
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		root, absolutePathError := filepath.Abs(".")
		if absolutePathError != nil {
			return absolutePathError
		}
		if mutant {
			root = filepath.Join(directory, "mutant")
			if writeTranslationMutantError := writeTranslationMutant(root); writeTranslationMutantError != nil {
				return writeTranslationMutantError
			}
		}
		program, loadError := load.Load([]string{filepath.Join(root, "testdata/runner.a")})
		if loadError != nil {
			return loadError
		}
		ir, lowerError := lower.Lower(context.Background(), program)
		if lowerError != nil {
			return lowerError
		}
		if writeError := os.WriteFile(
			filepath.Join(directory, "runner.js"),
			[]byte(javascript.JavaScript(ir)),
			0o644,
		); writeError != nil {
			return writeError
		}
		return native.Build(native.C(ir), filepath.Join(directory, "runner"), native_runtime.Options{Sanitize: true})
	})
}

// cohereProgram is one of testdata's Go programs built in cohere's module, where it ran with go run: a product built
// ahead, so the unit only runs it (#5qykzj5).
func cohereProgram(test *testing.T, file, output string) string {
	test.Helper()
	return oracles.Program(test, file, output)
}

// firstDifference names the first row where a and b differ: the id of the pattern its row number names, or the row
// itself when it doesn't start with a row number of ids, or that b runs on past a's end.
func firstDifference(ids []string, got, want []byte) string {
	left := strings.Split(string(got), "\n")
	right := strings.Split(string(want), "\n")
	for index, text := range left {
		if index >= len(right) || text != right[index] {
			number, atoiError := strconv.Atoi(strings.Split(text, ":")[0])
			if atoiError != nil || number < 0 || number >= len(ids) {
				return "row " + strconv.Quote(text)
			}
			return ids[number]
		}
	}
	return "rows past the expected output's end"
}

func TestFixedPatterns(test *testing.T) {
	test.Parallel()
	root := absolute(test, ".")
	cohere := absolute(test, "../../../../cohere")
	expected := run(
		test,
		cohere,
		cohereProgram(test, "testdata/oracle.go", "regex-oracle"),
		filepath.Join(root, "table.json"),
		filepath.Join(root, "testdata/corpus.json"),
	)
	var rows []struct {
		Id      string  `json:"id"`
		Pattern *string `json:"go_pattern"`
	}
	data, readError := os.ReadFile("table.json")
	if readError != nil {
		test.Fatal(readError)
	}
	if decodeError := json.Unmarshal(data, &rows); decodeError != nil {
		test.Fatal(decodeError)
	}
	ids := []string{}
	for _, row := range rows {
		if row.Pattern != nil {
			ids = append(ids, row.Id)
		}
	}
	for backend, actual := range backends(test, root, runnerProduct(test, false)) {
		if !bytes.Equal(expected, actual) {
			test.Fatalf("backend %d differs: %s", backend, firstDifference(ids, expected, actual))
		}
	}
	test.Logf(
		"%d fixed patterns, %d match records, %d identical bytes on Go, Node, emitted JS and sanitized native",
		len(ids),
		bytes.Count(expected, []byte("\n")),
		len(expected),
	)
	mutant := runnerProduct(test, true)
	for backend, actual := range backends(test, filepath.Join(mutant, "mutant"), mutant) {
		if bytes.Equal(expected, actual) {
			test.Fatalf("translation mutant escaped backend %d", backend)
		}
		test.Logf(
			"translation mutant caught by byte comparison on backend %d: %s",
			backend,
			firstDifference(ids, expected, actual),
		)
	}
}

// corpusOrderProblem names the first place joined, the runner's inputs, leaves corpus.json's order: an input out of
// place, which a part dropped from the join or joined twice puts there, or a count that differs. It is empty when the
// two agree.
func corpusOrderProblem(joined, corpus []string) string {
	for index := range min(len(joined), len(corpus)) {
		if joined[index] != corpus[index] {
			return fmt.Sprintf("input %d is %q, where corpus.json has %q", index, joined[index], corpus[index])
		}
	}
	if len(joined) != len(corpus) {
		return fmt.Sprintf("the parts join to %d inputs, where corpus.json has %d", len(joined), len(corpus))
	}
	return ""
}

// TestCorpusPartsJoinInOrder holds corpus.a's join of the generated parts to corpus.json, the inputs the Go oracle
// reads, so a part dropped from the join or joined twice fails by name here, not only as shifted match records in
// TestFixedPatterns.
func TestCorpusPartsJoinInOrder(test *testing.T) {
	test.Parallel()
	repository := absolute(test, "../../../..")
	out := run(
		test,
		".",
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "oracle/node.mjs"),
		absolute(test, "testdata/corpus_order.a"),
	)
	var joined []string
	if decodeError := json.Unmarshal(out, &joined); decodeError != nil {
		test.Fatal(decodeError)
	}
	data, readError := os.ReadFile("testdata/corpus.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var corpus []string
	if decodeError := json.Unmarshal(data, &corpus); decodeError != nil {
		test.Fatal(decodeError)
	}
	if problem := corpusOrderProblem(joined, corpus); problem != "" {
		test.Fatal(problem)
	}
	test.Logf("%d inputs joined from the parts in corpus.json's order", len(joined))
}

// TestCorpusOrderCheckCanFail drops the middle part, drops the last, and joins one twice, and requires each to be
// reported, with the whole join reported as sound.
func TestCorpusOrderCheckCanFail(test *testing.T) {
	test.Parallel()
	corpus := []string{"TODO", "PaginationInput", "// XXX"}
	for name, joined := range map[string][]string{
		"middle part dropped": {"TODO", "// XXX"},
		"last part dropped":   {"TODO", "PaginationInput"},
		"part joined twice":   {"TODO", "PaginationInput", "PaginationInput", "// XXX"},
	} {
		if corpusOrderProblem(joined, corpus) == "" {
			test.Errorf("a join with its %s went unreported", name)
		}
	}
	if problem := corpusOrderProblem(corpus, corpus); problem != "" {
		test.Errorf("the whole join was reported: %s", problem)
	}
}

func TestDynamicPatternGap(test *testing.T) {
	test.Parallel()
	entry := absolute(test, "testdata/dynamic_gap.a")
	repository := absolute(test, "../../../..")
	out := run(
		test,
		".",
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "oracle/node.mjs"),
		entry,
		"TODO",
	)
	if string(out) != "true\n" {
		test.Fatalf("Node %q", out)
	}
	program, loadError := load.Load([]string{entry})
	if loadError != nil {
		test.Fatal(loadError)
	}
	_, lowerError := lower.Lower(context.Background(), program)
	if lowerError == nil || !strings.Contains(lowerError.Error(), "RegExp with a nonconstant pattern") {
		test.Fatalf("expected named native gap, got %v", lowerError)
	}
	test.Log(lowerError)
}

func TestOptionDialectGap(test *testing.T) {
	test.Parallel()
	root := absolute(test, ".")
	cohere := absolute(test, "../../../../cohere")
	goAnswer := run(test, cohere, cohereProgram(test, "testdata/option_dialects.go", "regex-option-dialects"))
	nodeAnswer := run(test, root, "node", filepath.Join(root, "testdata/option_dialects.mjs"))
	expectedGo := "\\s\tfalse\na$\tfalse\n(?i)todo\ttrue\n\\p{Greek}\ttrue\na\\z\ttrue\n(?P<word>a)\ttrue\n"
	expectedNode := "\\s\ttrue\na$\tfalse\n(?i)todo\tSyntaxError\n\\p{Greek}\tSyntaxError\na\\z\tSyntaxError\n(?P<word>a)\tSyntaxError\n"
	if string(goAnswer) != expectedGo || string(nodeAnswer) != expectedNode {
		test.Fatalf("dialect observations changed: Go %q Node %q", goAnswer, nodeAnswer)
	}
	test.Logf(
		"raw new RegExp(pattern, u) differs from accepted Go options on five of six named controls; Go=%q Node=%q",
		goAnswer,
		nodeAnswer,
	)
}

func TestInventoryMatchesPinnedSource(test *testing.T) {
	test.Parallel()
	cohere := absolute(test, "../../../../cohere")
	actual := run(
		test,
		cohere,
		cohereProgram(test, "testdata/inventory.go", "regex-inventory"),
		filepath.Join(cohere, "internal/typescript_language/rules"),
	)
	expected, readError := os.ReadFile("sites.json")
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(expected, actual) {
		test.Fatal("regexp census drifted from pinned cohere AST; regenerate and review the table")
	}
}
