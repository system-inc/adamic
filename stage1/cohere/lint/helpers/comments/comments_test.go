package comments

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	_ "github.com/system-inc/adamic/internal/compiler_job_server"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/internal/test_guard"
	"github.com/system-inc/adamic/internal/toolchain"
	"github.com/system-inc/adamic/stage1/cohere/lint/helpers/comments/oracles"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func run(test *testing.T, dir, name string, arguments ...string) []byte {
	test.Helper()
	command := exec.Command(name, arguments...)
	command.Dir = dir
	if !strings.ContainsRune(name, filepath.Separator) {
		// A bare name (node) is a tool: the one internal/toolchain resolves, with a tool's environment, not PATH's, run
		// in dir with PWD to match. A program a test built (the Go oracle, the native helpers) runs as named, with this
		// process's environment.
		command = toolchain.CommandIn(dir, name, arguments...)
	}
	file, temporaryFileError := os.CreateTemp(test.TempDir(), "output-")
	if temporaryFileError != nil {
		test.Fatal(temporaryFileError)
	}
	command.Stdout = file
	var stderr bytes.Buffer
	command.Stderr = &stderr
	runError := child_guard.Run(command, child_guard.Options{})
	if closeError := file.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	if runError != nil {
		test.Fatalf("%s %v: %v\n%s", name, arguments, runError, &stderr)
	}
	if stderr.Len() != 0 {
		test.Fatalf("%s stderr: %s", name, &stderr)
	}
	data, readError := os.ReadFile(file.Name())
	if readError != nil {
		test.Fatal(readError)
	}
	return data
}

// A nativeMutation is one planted change to the helper sources: old, which must occur in file exactly once, becomes
// new. The zero value is the unmutated program.
type nativeMutation struct{ file, old, new string }

// The sources of the helpers program, copied whole into a mutant's directory.
var helperSources = []string{
	"main.ts",
	"comment.ts",
	"can_begin_at.ts",
	"collect_list_interiors.ts",
	"sort_by_position.ts",
	"all.ts",
	"for_file.ts",
}

// nativeProducts holds one nativeProduct per mutation, so each is got once per process.
var nativeProducts sync.Map

type nativeProduct struct {
	once   sync.Once
	binary string
}

// helpersNative is the sanitized native helpers program built with `mutation` planted, as a product the tree build
// makes ahead (TestProduct_CommentsNative and the mutants' declarations), so no comparison pays for clang. native.Build
// serializes its own runtime cache entries, so products build in parallel.
func helpersNative(test *testing.T, mutation nativeMutation) string {
	test.Helper()
	value, _ := nativeProducts.LoadOrStore(mutation, &nativeProduct{})
	product, isProduct := value.(*nativeProduct)
	if !isProduct {
		test.Fatalf("nativeProducts holds a %T, not a *nativeProduct", value)
	}
	product.once.Do(func() {
		name := "comments-native"
		if mutation.file != "" {
			name += "-mutant-" + mutation.file
		}
		// main.ts imports options_json.ts and the stage-1 parser, which imports the scanner, so load.Load reads these.
		// Reads: stage1/cohere/lint/helpers/options_json.ts
		// Reads: stage1/typescript/parser/grammar.ts
		// Reads: stage1/typescript/parser/jsx.ts
		// Reads: stage1/typescript/parser/lookahead.ts
		// Reads: stage1/typescript/parser/nodes.ts
		// Reads: stage1/typescript/parser/parser.ts
		// Reads: stage1/typescript/parser/statements.ts
		// Reads: stage1/typescript/scanner/characters.ts
		// Reads: stage1/typescript/scanner/scanner.ts
		// Reads: stage1/typescript/scanner/tokens.ts
		files := []string{
			"go.mod",
			"go.work",
			"internal",
			"stage1/typescript",
			"stage1/cohere/lint/helpers/options_json.ts",
			"stage1/cohere/lint/helpers/comments/comments_test.go",
		}
		for _, file := range helperSources {
			files = append(files, "stage1/cohere/lint/helpers/comments/"+file)
		}
		flags := []string{
			"native.Build",
			"Sanitize=true",
			"mutation=" + mutation.file + ":" + mutation.old + "=>" + mutation.new,
			"ADAMIC_NATIVE_SPLIT=" + os.Getenv("ADAMIC_NATIVE_SPLIT"),
		}
		tools := []string{build_cache.Tool("go", "version"), build_cache.CompilerReport("clang")}
		directory := build_cache.Product(test, build_cache.Inputs{
			Name:      name,
			Files:     files,
			Flags:     flags,
			Toolchain: tools,
		}, func(directory string) error {
			source := "."
			if mutation.file != "" {
				source = test.TempDir()
				if writeMutantError := writeMutant(source, mutation); writeMutantError != nil {
					return writeMutantError
				}
			}
			program, loadError := load.Load([]string{filepath.Join(source, "main.ts")})
			if loadError != nil {
				return loadError
			}
			ir, lowerError := lower.Lower(context.Background(), program)
			if lowerError != nil {
				return lowerError
			}
			return native.Build(
				native.C(ir),
				filepath.Join(directory, "helpers"),
				native_runtime.Options{Sanitize: true},
			)
		})
		product.binary = filepath.Join(directory, "helpers")
	})
	if product.binary == "" {
		test.Fatal("helpers native product failed earlier in this process")
	}
	return product.binary
}

// writeMutant copies the helper sources into directory with `mutation` planted, their imports from outside the package
// made absolute.
func writeMutant(directory string, mutation nativeMutation) error {
	parserRoot, absolutePathError := filepath.Abs("../../../../typescript")
	if absolutePathError != nil {
		return absolutePathError
	}
	options, absolutePathError := filepath.Abs("../options_json.ts")
	if absolutePathError != nil {
		return absolutePathError
	}
	for _, file := range helperSources {
		data, readError := os.ReadFile(file)
		if readError != nil {
			return readError
		}
		text := string(data)
		if file == mutation.file {
			if strings.Count(text, mutation.old) != 1 {
				return fmt.Errorf("mutant anchor count %d in %s", strings.Count(text, mutation.old), file)
			}
			text = strings.Replace(text, mutation.old, mutation.new, 1)
		}
		text = strings.ReplaceAll(text, "../../../../typescript", filepath.ToSlash(parserRoot))
		text = strings.ReplaceAll(text, "../options_json.ts", filepath.ToSlash(options))
		if writeError := os.WriteFile(filepath.Join(directory, file), []byte(text), 0o644); writeError != nil {
			return writeError
		}
	}
	return nil
}

func TestProduct_CommentsNative(test *testing.T) {
	test.Parallel()
	helpersNative(test, nativeMutation{})
}

// jsxGuardMutant removes the TSX adapter guard.
var jsxGuardMutant = nativeMutation{"main.ts", "if(adapted < 0 && name.endsWith('.tsx'))", "if(false)"}

func TestProduct_CommentsJsxGuardMutant(test *testing.T) {
	test.Parallel()
	helpersNative(test, jsxGuardMutant)
}

func compare(test *testing.T, got, want []byte) {
	test.Helper()
	if bytes.Equal(got, want) {
		return
	}
	gotLines, wantLines := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
	for index := 0; index < len(gotLines) && index < len(wantLines); index++ {
		if gotLines[index] != wantLines[index] {
			test.Fatalf("output line %d: got %q, Go %q", index+1, gotLines[index], wantLines[index])
		}
	}
	test.Fatalf("output size: got %d Go %d", len(got), len(want))
}

func oracle(test *testing.T) string {
	test.Helper()
	// The oracle is cohere with this port's overlay laid over it, built from the cohere checkout.
	// Reads: cohere
	return oracles.Comments(test)
}

func TestProduct_CommentsFindsGoOracle(test *testing.T) {
	test.Parallel()
	oracle(test)
}

func TestCommentsMatchCohere(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs("testdata/witnesses.json")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	// node.mjs loads adamic.mjs, which re-exports json_encode.mjs and json_decode.mjs.
	// Reads: oracle/node.mjs
	// Reads: oracle/adamic.mjs
	// Reads: oracle/json_decode.mjs
	// Reads: oracle/json_encode.mjs
	runner, absolutePathError := filepath.Abs("../../../../../oracle/node.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	entry, absolutePathError := filepath.Abs("main.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	want := run(test, "", oracle(test), path)
	compare(test, run(test, "", "node", "--disable-warning=ExperimentalWarning", runner, entry, path), want)
	compare(test, run(test, "", helpersNative(test, nativeMutation{}), path), want)
	test.Logf("Go, Node and sanitized native match %d output lines", bytes.Count(want, []byte("\n")))
}

// A parserGap is one row of testdata/parser-gaps.json, in the witness corpus's shape: a file name and its source.
type parserGap struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

func TestJsxParserGapIsExplicit(test *testing.T) {
	test.Parallel()
	data, readError := os.ReadFile("testdata/parser-gaps.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var rows []parserGap
	if decodeError := json.Unmarshal(data, &rows); decodeError != nil {
		test.Fatal(decodeError)
	}
	binary := helpersNative(test, nativeMutation{})
	goOracle := oracle(test)
	runner, absolutePathError := filepath.Abs("../../../../../oracle/node.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	entry, absolutePathError := filepath.Abs("main.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, row := range rows {
		corpus, encodeError := json.Marshal([]parserGap{row})
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		path := filepath.Join(test.TempDir(), "gap.json")
		if writeError := os.WriteFile(path, corpus, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		adapted := run(test, "", goOracle, "--ast", path)
		var facts []struct{ GoDiagnostics int }
		if decodeError := json.Unmarshal(adapted, &facts); decodeError != nil {
			test.Fatal(decodeError)
		}
		if len(facts) != 1 || facts[0].GoDiagnostics != 0 {
			test.Fatal("gap must be valid Go TypeScript")
		}
		var previous string
		for _, command := range [][]string{
			{"node", "--disable-warning=ExperimentalWarning", runner, entry, path},
			{binary, path},
		} {
			_, stderr, gapRunError := gapRun(test, command)
			if !matchesGapRefusal(gapRunError, stderr) {
				test.Fatalf("gap silently accepted or failed differently: %v %s", gapRunError, stderr)
			}
			if previous != "" && previous != stderr {
				test.Fatal("Node and native parser refusals differ")
			}
			previous = stderr
		}
	}
	test.Logf(
		"%d valid Go JSX inputs explicitly refuse in the independent-parser adapter; AST-adapter helper comparisons cover them separately",
		len(rows),
	)
}

// Removing the TSX adapter guard must compile and accept the known wrong parse,
// rather than merely crashing on one of the other unsupported JSX forms.
func TestJsxAdapterGuardMutant(test *testing.T) {
	test.Parallel()
	data, readError := os.ReadFile("testdata/parser-gaps.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var rows []parserGap
	if decodeError := json.Unmarshal(data, &rows); decodeError != nil {
		test.Fatal(decodeError)
	}
	corpus, encodeError := json.Marshal(rows[:1])
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	path := filepath.Join(test.TempDir(), "gap.json")
	if writeError := os.WriteFile(path, corpus, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	output, stderr, gapRunError := gapRun(test, []string{helpersNative(test, jsxGuardMutant), path})
	if gapRunError != nil || stderr != "" {
		test.Fatalf("mutant must finish normally, not crash: %v %s", gapRunError, stderr)
	}
	if matchesGapRefusal(gapRunError, stderr) {
		test.Fatal("compiled adapter-guard mutant survived the actual refusal check")
	}
	if !bytes.Contains(output, []byte("comments ")) {
		test.Fatal("guard mutant did not finish the wrong parsed tree")
	}
	test.Log(
		"compiled adapter-guard mutant finishes the unsupported JSX input with exit 0; the explicit-refusal check requires exit 70 and catches it",
	)
}

func matchesGapRefusal(gapRunError error, stderr string) bool {
	exit, ok := gapRunError.(*exec.ExitError)
	return ok && exit.ExitCode() == 70 && strings.Contains(stderr, "NotYet: stage-1 JSX parser adapter")
}
func gapRun(test *testing.T, command []string) ([]byte, string, error) {
	test.Helper()
	osCommand := exec.Command(command[0], command[1:]...)
	if !strings.ContainsRune(
		command[0],
		filepath.Separator,
	) { // node, through internal/toolchain; a built binary runs as named
		osCommand = toolchain.Command(command[0], command[1:]...)
	}
	out, temporaryFileError := os.CreateTemp(test.TempDir(), "gap-output-")
	if temporaryFileError != nil {
		test.Fatal(temporaryFileError)
	}
	osCommand.Stdout = out
	var stderr bytes.Buffer
	osCommand.Stderr = &stderr
	runError := test_guard.Run(osCommand, time.Minute, test_guard.Ceiling)
	if closeError := out.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	output, readError := os.ReadFile(out.Name())
	if readError != nil {
		test.Fatal(readError)
	}
	return output, stderr.String(), runError
}
