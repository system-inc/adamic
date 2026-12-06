package markdown_inline

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/corpus_files"
	"github.com/system-inc/adamic/internal/gate_sample"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

const repository = "../../.."

// The cited Cloud sweep took 936s; ceil(936/30)=32. Generated probes stay full.
const markdownInlineCorpusStride = 32

// run is one execution's observable behavior.
type run struct {
	stdout   []byte
	stderr   []byte
	exitCode int
}

// bounded prepares a child without a flat deadline; child_guard owns its process group. It returns the command's
// context with it, for child_guard.Capture to end the reads by.
func bounded(test *testing.T, name string, arguments ...string) (*exec.Cmd, context.Context) {
	test.Helper()
	command, commandContext, cancel := inlineCommand(name, arguments...)
	test.Cleanup(cancel)
	return command, commandContext
}

// execute reads a run's output through child_guard.Capture, to its end with no timer deciding when: exec's own copying
// under a five-second WaitDelay reported exec.ErrWaitDelay whenever the reads hadn't reached EOF five seconds after the
// child exited, so a Go, native, leaks or Node run that had finished could fail its shard under load (#n3gk22h's
// shape). Capture has no stall guard, and the runs lose nothing by it: child_guard.Run's windows (two minutes of
// silence, thirty before the first byte) are longer than the 90 s Loom gives a test unit, which ends a hung run sooner.
func execute(test *testing.T, environment []string, name string, arguments ...string) run {
	test.Helper()
	command, commandContext := bounded(test, name, arguments...)
	if environment != nil {
		command.Env = append(os.Environ(), environment...)
	}
	stdout, stderr, captureError := child_guard.Capture(commandContext, command)
	var exitError *exec.ExitError
	if captureError != nil && !errors.As(captureError, &exitError) {
		test.Fatalf("running %s: %v", name, captureError)
	}
	return run{stdout: stdout, stderr: stderr, exitCode: command.ProcessState.ExitCode()}
}

// onNode runs a program's source on Node, through the oracle's runner, with its arguments.
func onNode(test *testing.T, path string, arguments ...string) run {
	test.Helper()
	// node.mjs loads adamic.mjs, which re-exports json_encode.mjs and json_decode.mjs.
	// Reads: oracle/node.mjs
	// Reads: oracle/adamic.mjs
	// Reads: oracle/json_decode.mjs
	// Reads: oracle/json_encode.mjs
	runner, absolutePathError := filepath.Abs(filepath.Join(repository, "oracle", "node.mjs"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return execute(
		test,
		nil,
		"node",
		append([]string{"--disable-warning=ExperimentalWarning", runner, path}, arguments...)...,
	)
}

// onJavaScriptBackend runs the lowered port through the JavaScript backend, on Node.
func onJavaScriptBackend(test *testing.T, program *ir.Program, arguments ...string) run {
	test.Helper()
	path := filepath.Join(test.TempDir(), "program.mjs")
	if writeError := os.WriteFile(path, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return onNode(test, path, arguments...)
}

// sanitizedRun runs a sanitized build with leak detection off, as the oracle does; leaks is its own run.
func sanitizedRun(test *testing.T, binary string, arguments ...string) run {
	test.Helper()
	var environment []string
	if runtime.GOOS == "linux" {
		environment = []string{"ASAN_OPTIONS=detect_leaks=0"}
	}
	return execute(test, environment, binary, arguments...)
}

// leaks returns a report of everything the finished port never let go of, or "": macOS's leaks tool on
// an unsanitized build, or LeakSanitizer on Linux running the sanitized binary again, as the oracle
// checks every fixture.
func leaks(test *testing.T, program *ir.Program, sanitized string, arguments ...string) string {
	test.Helper()
	switch runtime.GOOS {
	case "darwin":
		binary := filepath.Join(test.TempDir(), "port")
		if buildError := native.Build(native.C(program), binary, native_runtime.Options{}); buildError != nil {
			test.Fatal(buildError)
		}
		report := execute(test, nil, "leaks", append([]string{"--atExit", "--", binary}, arguments...)...)
		if report.exitCode == 0 {
			return ""
		}
		return string(report.stdout)
	case "linux":
		report := execute(test, []string{"ASAN_OPTIONS=detect_leaks=1"}, sanitized, arguments...)
		if report.exitCode == 0 {
			return ""
		}
		return fmt.Sprintf("exit %d\n%s", report.exitCode, report.stderr)
	}
	test.Fatalf("no leak check for %s", runtime.GOOS)
	return ""
}

type inlineCorpusData struct {
	paths, texts        []string
	files, generatedEnd int
	selected            map[string]bool
}

func collectInlineCorpus(test *testing.T) inlineCorpusData {
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	var texts []string
	patterns := []string{"*.md", "*.markdown", "*.mdown", "*.mkd"}
	// Every Markdown file the repository tracks, its name matched without case. .markdown, .mdown and .mkd match no
	// file today, and are named so the first one added moves this package's key. Without .git, corpus_files asks git
	// check-ignore which unrecorded files the tree's ignore rules leave out, which reads the root's .gitignore and the
	// one in every directory above them.
	// Reads: *.[mM][dD]
	// Reads: *.[mM][aA][rR][kK][dD][oO][wW][nN]
	// Reads: *.[mM][dD][oO][wW][nN]
	// Reads: *.[mM][kK][dD]
	// Reads: .gitignore
	// Reads: */.gitignore
	paths := corpus_files.Repository(test, root, []string{"."}, patterns)
	// Reads: cohere
	coherePaths := corpus_files.Upstream(test, filepath.Join(root, "cohere"), corpus_files.CohereCommit, []string{
		"CHANGELOG.md",
		"CONTRIBUTING.md",
		"README.md",
		"THIRD_PARTY_NOTICES.md",
		"libraries/typescript_shim",
		"editors",
		"internal",
		"schema",
		"documentation",
	}, patterns)
	typeScriptPaths := corpus_files.Upstream(
		test,
		filepath.Join(root, "cohere/libraries/typescript_go"),
		corpus_files.TypeScriptGoCommit,
		[]string{
			".github",
			"CODE_OF_CONDUCT.md",
			"CONTRIBUTING.md",
			"README.md",
			"SECURITY.md",
			"SUPPORT.md",
			"packages",
			"tsc",
		},
		patterns,
	)
	if len(paths) == 0 {
		test.Fatal("repository Markdown corpus is empty")
	}
	paths = append(paths, coherePaths...)
	paths = append(paths, typeScriptPaths...)
	sort.Strings(paths)
	names := make([]string, len(paths))
	for index, path := range paths {
		name, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			test.Fatal(relativePathError)
		}
		names[index] = filepath.ToSlash(name)
	}
	selection, selectError := gate_sample.Select(root, names, markdownInlineCorpusStride)
	if selectError != nil {
		test.Fatalf("%s: %v", test.Name(), selectError)
	}
	selected := map[string]bool{}
	if selection.Sample {
		test.Log(selection.Log(test.Name()))
		for _, name := range selection.Paths {
			selected[filepath.Join(root, filepath.FromSlash(name))] = true
		}
	} else {
		for _, path := range paths {
			selected[path] = true
		}
	}
	for _, path := range paths {
		data, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		texts = append(texts, string(data))
	}
	files := len(texts)
	// Reads: .gitmodules
	alphabet := []string{"a", "*", "_", "\\", "`", " ", "\n", "😀"}
	var generate func(string, int)
	generate = func(text string, depth int) {
		texts = append(texts, text)
		if depth > 0 {
			for _, letter := range alphabet {
				generate(text+letter, depth-1)
			}
		}
	}
	generate("", 4)
	texts = append(
		texts,
		"===",
		"---",
		"\r\t\u2028\u2029",
		"\x00",
		" \n ",
		" ` ``, ``` ",
		"a|b\n",
		"'\"< >)[]\\",
		"\t\n\t x",
		strings.Repeat("\\\\**a _b_ `c` |d| 😀 ", 10000),
	)
	generatedEnd := len(texts)
	// Every BMP scalar is examined on both sides of both delimiter kinds. Surrogate units are
	// exercised by astral scalars; isolated surrogates cannot be represented by the UTF-8 file API.
	var unicode strings.Builder
	for code := rune(0); code <= 0xffff; code++ {
		if code >= 0xd800 && code <= 0xdfff {
			continue
		}
		for _, marker := range []string{"*", "_"} {
			unicode.WriteRune(code)
			unicode.WriteString(marker + "a a" + marker)
			unicode.WriteRune(code)
			unicode.WriteString("; ")
		}
	}
	texts = append(texts, unicode.String())
	for _, code := range []rune{0x10100, 0x1039f, 0x1f600, 0x1e95f, 0x10ffff} {
		texts = append(texts, string(code)+"_a a_"+string(code), string(code)+"*a a*"+string(code))
	}
	return inlineCorpusData{paths, texts, files, generatedEnd, selected}
}
func write(test *testing.T, path string, data []byte) {
	test.Helper()
	if writeError := os.WriteFile(path, data, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}
func clean(test *testing.T, name string, run run) {
	test.Helper()
	if run.exitCode != 0 || len(run.stderr) > 0 {
		test.Fatalf("%s exit %d stderr %s", name, run.exitCode, run.stderr)
	}
}
func equal(test *testing.T, name string, left, right []byte) {
	test.Helper()
	if !bytes.Equal(left, right) {
		index := 0
		for index < len(left) && index < len(right) && left[index] == right[index] {
			index++
		}
		test.Fatalf("%s first byte difference at %d (lengths %d/%d)", name, index, len(left), len(right))
	}
}
