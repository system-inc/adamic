package css

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/system-inc/adamic/internal/childguard"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/css/oracles"
)

// Opt-in immutable artifacts let profiling and comparison share the same source.
// Not parallel: writes artifacts and binaries in the fixed ADAMIC_CSS_PROFILE_DIR directory.
func TestCssProfileArtifacts(test *testing.T) {
	directory := os.Getenv("ADAMIC_CSS_PROFILE_DIR")
	if directory == "" {
		test.Skip("set ADAMIC_CSS_PROFILE_DIR")
	}
	if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	cases, _ := askedCases(test)
	expected := printerAnswers(test, cases, "default")
	narrow := printerAnswers(test, cases, "narrow")
	// Reads: internal/native_runtime/c/*.c
	repo, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	data, readError := os.ReadFile(cases)
	if readError != nil {
		test.Fatal(readError)
	}
	inputs := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	// The shared inputs are those Go and cohere's fork format alike, read from the fork's recording of the printer's
	// corpus, which leaves out only cases Go refuses and files from ADAMIC_CSS_FIXTURES (cssPrinterForkAsked).
	corpus := oracles.LoadParserCorpus(test)
	if !slices.Equal(inputs, corpus.Inputs) {
		test.Fatal("the live corpus differs from the parser's corpus product, which the fork's recording answers")
	}
	goLines := strings.Split(strings.TrimSuffix(expected, "\n"), "\n")
	forkAnswers := cssPrinterForkRecorded(test, "default", corpus, expected)
	var shared []string
	var units []int
	var manifest strings.Builder
	largest, largestSize := 0, 0
	for index, input := range inputs {
		var goValue string
		var jsValue string
		if json.Unmarshal([]byte(goLines[index*2+1]), &goValue) == nil &&
			json.Unmarshal([]byte(forkAnswers[index]), &jsValue) == nil &&
			goValue == jsValue {
			if len(input) > largestSize {
				largest, largestSize = len(shared), len(input)
			}
			shared = append(shared, input)
			units = append(units, len(utf16.Encode([]rune(goValue))))
		}
	}
	var sample []string
	totalUnits := 0
	for index, input := range shared {
		if index < 32 || index%16 == 0 || index == largest {
			sample = append(sample, input)
			totalUnits += units[index]
			fmt.Fprintf(&manifest, "%d\t%d\t%d\n", index, len(input), units[index])
		}
	}
	for name, data := range map[string][]byte{
		"cases.txt":           data,
		"expected.txt":        []byte(expected),
		"narrow-expected.txt": []byte(narrow),
		"shared.txt":          []byte(strings.Join(shared, "\n") + "\n"),
		"sample.txt":          []byte(strings.Join(sample, "\n") + "\n"),
		"manifest.tsv":        []byte(manifest.String()),
		"sample-expected.txt": []byte(
			fmt.Sprintf("%d of %d stylesheets formatted, %d units\n", len(sample), len(sample), totalUnits),
		),
	} {
		if writeError := os.WriteFile(filepath.Join(directory, name), data, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	copied := portDirectory(test, nil)
	snapshot := filepath.Join(directory, "source")
	if createDirectoryError := os.MkdirAll(snapshot, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	parent := filepath.Dir(copied)
	for _, slice := range []string{"css", "selector", "values", "mediaquery", "cssstrings", "cssnumbers"} {
		entries, readDirectoryError := os.ReadDir(filepath.Join(parent, slice))
		if readDirectoryError != nil {
			test.Fatal(readDirectoryError)
		}
		if createDirectoryError := os.MkdirAll(filepath.Join(snapshot, slice), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		for _, entry := range entries {
			data, readError := os.ReadFile(filepath.Join(parent, slice, entry.Name()))
			if readError != nil {
				test.Fatal(readError)
			}
			if writeError := os.WriteFile(
				filepath.Join(snapshot, slice, entry.Name()),
				data,
				0o644,
			); writeError != nil {
				test.Fatal(writeError)
			}
		}
	}
	program := lowered(test, filepath.Join(snapshot, "css/print_main.ts"))
	code := native.C(program)
	source := filepath.Join(directory, "main.c")
	if writeError := os.WriteFile(source, []byte(code), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	for _, build := range []struct {
		name    string
		options native_runtime.Options
	}{{"printer", native_runtime.Options{}}, {"counted", native_runtime.Options{Count: true}}} {
		if buildError := native.Build(code, filepath.Join(directory, build.name), build.options); buildError != nil {
			test.Fatal(buildError)
		}
	}
	runtimeDirectory := filepath.Join(repo, "internal/native_runtime/c")
	files, globError := filepath.Glob(filepath.Join(runtimeDirectory, "*.c"))
	if globError != nil {
		test.Fatal(globError)
	}
	// The runtime's units are compiled with the program's features as flags, as main.c's #defines say.
	arguments := append(
		native_runtime.SourceFlags(code, native_runtime.Options{}),
		"-g",
		"-I",
		runtimeDirectory,
		"-o",
		filepath.Join(directory, "profiled"),
		source,
	)
	arguments = append(arguments, files...)
	arguments = append(arguments, "-lm")
	result := execute(test, nil, "clang", arguments...)
	if result.exitCode != 0 || len(result.stderr) != 0 {
		test.Fatalf("profile build %d %s", result.exitCode, result.stderr)
	}

	request, encodeError := json.Marshal(
		map[string]any{"Cases": filepath.Join(directory, "shared.txt"), "Repeat": "once", "Rounds": 1},
	)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if writeError := os.WriteFile(filepath.Join(directory, "go-request.json"), request, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	side, absolutePathError := filepath.Abs("testdata/print_side_test.go")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	overlay, encodeError := json.Marshal(map[string]any{
		"Replace": map[string]string{filepath.Join(repo, "cohere/internal/format/css/adamic_print_side_test.go"): side},
	})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	overlayPath := filepath.Join(directory, "go-overlay.json")
	if writeError := os.WriteFile(overlayPath, overlay, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	command := bounded(
		test,
		"go",
		"test",
		"-c",
		"-overlay="+overlayPath,
		"-o",
		filepath.Join(directory, "go-printer"),
		"./internal/format/css",
	)
	command.Dir = filepath.Join(repo, "cohere")
	if output, combinedOutputError := childguard.CombinedOutput(
		command,
		childguard.Options{Stall: oracles.ChildStallLimit},
	); combinedOutputError != nil {
		test.Fatalf("Go benchmark build: %v %s", combinedOutputError, output)
	}
	test.Logf("saved %d shared inputs and %d profile inputs, %d output units", len(shared), len(sample), totalUnits)
}

// Not parallel: askedCases writes the shared ADAMIC_CSS_KEEP and ADAMIC_CSS_KEEP_RAW paths when configured.
func TestCssProfileSnapshotsAgree(test *testing.T) {
	asked := os.Getenv("ADAMIC_CSS_PROFILE_SNAPSHOTS")
	if asked == "" {
		test.Skip("set ADAMIC_CSS_PROFILE_SNAPSHOTS")
	}
	cases, _ := askedCases(test)
	for _, mode := range []string{"default", "narrow"} {
		expected := printerAnswers(test, cases, mode)
		for _, directory := range filepath.SplitList(asked) {
			js := onNode(test, filepath.Join(directory, "source/css/print_main.ts"), cases, "output", "once", mode)
			if js.exitCode != 0 || len(js.stderr) != 0 {
				test.Fatalf("snapshot Node: %d %s", js.exitCode, js.stderr)
			}
			if difference := firstDifference(string(js.stdout), expected); difference != "" {
				test.Fatalf("snapshot Node %s: %s", mode, difference)
			}
			test.Logf("%s source Node %s: %d exact Go answer bytes", filepath.Base(directory), mode, len(expected))
			for _, name := range []string{"printer", "profiled", "counted"} {
				result := execute(test, nil, filepath.Join(directory, name), cases, "output", "once", mode)
				if result.exitCode != 0 || (name != "counted" && len(result.stderr) != 0) {
					test.Fatalf("%s %s %d %s", directory, name, result.exitCode, result.stderr)
				}
				if difference := firstDifference(string(result.stdout), expected); difference != "" {
					test.Fatalf("%s %s %s: %s", directory, name, mode, difference)
				}
				test.Logf("%s %s %s: %d exact Go answer bytes", filepath.Base(directory), name, mode, len(expected))
			}
		}
	}
}
