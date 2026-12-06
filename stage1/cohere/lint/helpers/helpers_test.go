package helpers

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/lint/helpers/oracles"

	"github.com/system-inc/adamic/internal/child_guard"
	_ "github.com/system-inc/adamic/internal/compiler_job_server"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/toolchain"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func run(test *testing.T, dir, name string, arguments ...string) []byte {
	test.Helper()
	command := exec.Command(name, arguments...)
	command.Dir = dir
	if !strings.ContainsRune(name, filepath.Separator) {
		// A bare name (node) is a tool: the one internal/toolchain resolves, with a tool's environment, not PATH's, run
		// in dir with PWD to match. A program a test built (the Go oracle, the native build) runs as named, with this
		// process's environment.
		command = toolchain.CommandIn(dir, name, arguments...)
	}
	file, temporaryFileError := os.CreateTemp(test.TempDir(), "output-")
	if temporaryFileError != nil {
		test.Fatal(temporaryFileError)
	}
	// Ignored: the child writes through its own descriptor and the output is read back by name, so this handle's close
	// changes nothing read.
	defer file.Close()
	command.Stdout = file
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if runError := child_guard.Run(command, child_guard.Options{}); runError != nil {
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
func oracle(test *testing.T) string {
	test.Helper()
	// The oracle is cohere with this port's overlay laid over it, built from the cohere checkout.
	// Reads: cohere
	return oracles.Helpers(test)
}
func TestProduct_HelpersFindsGoOracle(test *testing.T) {
	test.Parallel()
	oracle(test)
}
func build(test *testing.T, directory string) string {
	test.Helper()
	program, loadError := load.Load([]string{filepath.Join(directory, "main.ts")})
	if loadError != nil {
		test.Fatal(loadError)
	}
	ir, lowerError := lower.Lower(context.Background(), program)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	binary := filepath.Join(test.TempDir(), "helpers")
	if buildError := native.Build(native.C(ir), binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	return binary
}

func TestHelpersMatchCohere(test *testing.T) {
	test.Parallel()
	goOracle := oracle(test)
	catalog := run(test, "", goOracle, "catalog")
	descriptor := run(test, "", goOracle, "descriptors")
	pinned, readError := os.ReadFile("testdata/descriptors.json")
	if readError != nil || !bytes.Equal(descriptor, pinned) {
		test.Fatal("regenerate target descriptors against Go cohere")
	}
	current, readError := os.ReadFile("testdata/catalog.json")
	if readError != nil {
		test.Fatal(readError)
	}
	if !bytes.Equal(catalog, current) {
		test.Fatal("regenerate catalog against pinned Go cohere")
	}
	cases := fixture(test)
	catalogPath := absolutePath(test, "testdata/catalog.json")
	want := run(test, "", goOracle, cases)
	// node.mjs loads adamic.mjs, which re-exports json_encode.mjs and json_decode.mjs.
	// Reads: oracle/node.mjs
	// Reads: oracle/adamic.mjs
	// Reads: oracle/json_decode.mjs
	// Reads: oracle/json_encode.mjs
	runner := absolutePath(test, "../../../../oracle/node.mjs")
	entry := absolutePath(test, "main.ts")
	node := run(test, "", "node", "--disable-warning=ExperimentalWarning", runner, entry, cases, catalogPath)
	compare(test, node, want)
	compare(test, run(test, "", helperMutantProduct(test, helperClean), cases, catalogPath), want)
	test.Logf(
		"%d oracle output lines matched Go, Node and sanitized native",
		len(strings.Split(strings.TrimSpace(string(want)), "\n")),
	)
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

// absolutePath is path from this package's directory, made absolute for a child that runs elsewhere.
func absolutePath(test *testing.T, path string) string {
	test.Helper()
	absolute, absolutePathError := filepath.Abs(path)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return absolute
}

func fixture(test *testing.T) string {
	test.Helper()
	file, openError := os.Open("testdata/cases.json.gz")
	if openError != nil {
		test.Fatal(openError)
	}
	// Ignored: the file is only read, and io.Copy below has read all of it and reported any failure.
	defer file.Close()
	reader, gzipError := gzip.NewReader(file)
	if gzipError != nil {
		test.Fatal(gzipError)
	}
	// Ignored: io.Copy below reads the stream to its end and reports its error, which Close would only repeat.
	defer reader.Close()
	path := filepath.Join(test.TempDir(), "cases.json")
	out, createError := os.Create(path)
	if createError != nil {
		test.Fatal(createError)
	}
	if _, copyError := io.Copy(out, reader); copyError != nil {
		test.Fatal(copyError)
	}
	if closeError := out.Close(); closeError != nil {
		test.Fatal(closeError)
	}
	return path
}

func smallFixture[Corpus any](test *testing.T, corpus Corpus) string {
	test.Helper()
	data, encodeError := json.Marshal(corpus)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	path := filepath.Join(test.TempDir(), "cases.json")
	if writeError := os.WriteFile(path, data, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path
}

func TestMessageRefusalsMatchGo(test *testing.T) {
	test.Parallel()
	binary := helperMutantProduct(test, helperClean)
	goOracle := oracle(test)
	catalog := absolutePath(test, "testdata/catalog.json")
	runner := absolutePath(test, "../../../../oracle/node.mjs")
	entry := absolutePath(test, "main.ts")
	cases := []map[string]any{
		{"Kind": "message", "Rule": "missing/rule", "Id": "missing", "Values": map[string]string{}},
		{"Kind": "message", "Rule": "nexus/consistency-no-for-in", "Id": "missing", "Values": map[string]string{}},
		{
			"Kind":   "message",
			"Rule":   "nexus/consistency-no-stuttering-name",
			"Id":     "stutteringName",
			"Values": map[string]string{},
		},
		{
			"Kind":   "message",
			"Rule":   "nexus/consistency-no-stuttering-name",
			"Id":     "stutteringName",
			"Values": map[string]string{"other": "x"},
		},
		{
			"Kind":   "message",
			"Rule":   "nexus/consistency-no-for-in",
			"Id":     "forIn",
			"Values": map[string]string{"extra": "x"},
		},
		{
			"Kind":   "message",
			"Rule":   "nexus/consistency-no-for-in",
			"Id":     "forIn",
			"Values": map[string]string{},
			"Choices": []map[string]string{
				{"Rule": "nexus/consistency-no-for-in", "Id": "forIn", "Phrase": "reason", "Name": "missing"},
			},
		},
	}
	phraseRule := "structure/consistency-require-matching-file-name"
	phraseId := "requireMatchingFileName"
	choice := map[string]string{"Rule": phraseRule, "Id": phraseId, "Phrase": "alternative", "Name": "none"}
	for _, choices := range [][]map[string]string{
		nil,
		{choice, choice},
		{{"Rule": "wrong/rule", "Id": phraseId, "Phrase": "alternative", "Name": "none"}},
		{{"Rule": phraseRule, "Id": "wrong", "Phrase": "alternative", "Name": "none"}},
	} {
		cases = append(cases, map[string]any{
			"Kind":    "message",
			"Rule":    phraseRule,
			"Id":      phraseId,
			"Values":  map[string]string{},
			"Choices": choices,
		})
	}
	for index, testCase := range cases {
		path := smallFixture(test, map[string]any{"Definitions": map[string]string{}, "Cases": []any{testCase}})
		want := strings.TrimSpace(string(run(test, "", goOracle, path)))
		if !strings.HasPrefix(want, "panic: ") {
			test.Fatalf("guard %d: Go did not refuse", index)
		}
		expected := "adamic: " + want + "\n"
		for _, command := range [][]string{
			{binary, path, catalog},
			{"node", "--disable-warning=ExperimentalWarning", runner, entry, path, catalog},
		} {
			// Refusals are silent until their final panic; protect startup with FirstOutput.
			osCommand := exec.Command(command[0], command[1:]...)
			if !strings.ContainsRune(
				command[0],
				filepath.Separator,
			) { // node, through internal/toolchain; the native build runs as named
				osCommand = toolchain.Command(command[0], command[1:]...)
			}
			output, temporaryFileError := os.CreateTemp(test.TempDir(), "stdout-")
			if temporaryFileError != nil {
				test.Fatal(temporaryFileError)
			}
			osCommand.Stdout = output
			var stderr bytes.Buffer
			osCommand.Stderr = &stderr
			runError := child_guard.Run(osCommand, child_guard.Options{})
			// Ignored: the child's stdout is never read; the file only gives it somewhere to write.
			output.Close()
			exit, ok := runError.(*exec.ExitError)
			if !ok || exit.ExitCode() != 70 || stderr.String() != expected {
				test.Fatalf("guard %d %s: %v stderr %q, Go %q", index, command[0], runError, stderr.String(), expected)
			}
		}
	}
	test.Logf("%d message refusal cases match Go on Node and sanitized native", len(cases))
}

func TestKnownGapsAreExplicit(test *testing.T) {
	test.Parallel()
	corpus := map[string]any{"Definitions": map[string]string{
		"regex":  `{"type":"array","items":{"type":"string","pattern":"x"}}`,
		"custom": `{"kind":"unsupported"}`,
		"fold":   `{"kind":"object","fields":{"Ignore":{"tagged":false,"shape":{"kind":"boolean"}}}}`,
	}, "Cases": []map[string]string{
		{"Kind": "schema", "Schema": "regex", "Input": "[]"},
		{"Kind": "decode", "Schema": "custom", "Input": "null"},
		{"Kind": "decode", "Schema": "fold", "Input": "{\"ſgnore\":true}"},
		{"Kind": "decode", "Schema": "fold", "Input": "{}"},
	}}
	path := smallFixture(test, corpus)
	catalog := absolutePath(test, "testdata/catalog.json")
	runner := absolutePath(test, "../../../../oracle/node.mjs")
	entry := absolutePath(test, "main.ts")
	want := []byte(
		"NotYet: unsupported schema keyword pattern\nNotYet: custom or unsupported Go option type\nNotYet: Unicode fold for untagged option keys\nvalid\n",
	)
	compare(test, run(test, "", "node", "--disable-warning=ExperimentalWarning", runner, entry, path, catalog), want)
	compare(test, run(test, "", helperMutantProduct(test, helperClean), path, catalog), want)
}
