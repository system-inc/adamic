package css

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/stage1/cohere/css/oracles"
)

var printerMutants = []mutant{
	{
		"declarations lose their semicolons",
		"print.ts",
		"let ending = documents.text(';');\n        if(node.truth('nodes'))\n            ending",
		"let ending = documents.text('');\n        if(node.truth('nodes'))\n            ending",
	},
	{
		"rule bodies lose indentation",
		"print.ts",
		"documents.indent(documents.concat([documents.hard(), this.sequence(path)]))",
		"documents.concat([documents.hard(), this.sequence(path)])",
	},
	{
		"groups ignore the remaining width",
		"print_doc.ts",
		"flat =\n                        !docNode.broken &&\n                        this.fits(\n                            command(docNode.parts[0] ?? 0, current.indent, true),\n                            stack,\n                            width - column,\n                            suffix.length > 0,\n                            false,\n                        );",
		"flat = !docNode.broken;",
	},
}

func printerAnswers(test *testing.T, cases, mode string) string {
	test.Helper()
	repo, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	directory := test.TempDir()
	answers := filepath.Join(directory, "answers.txt")
	request, encodeError := json.Marshal(map[string]string{"Cases": cases, "Answers": answers, "Mode": mode})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	requestPath := filepath.Join(directory, "request.json")
	if writeError := os.WriteFile(requestPath, request, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	// The Go printer is css-printer-oracle-1, cohere's css package with testdata/print_side_test.go laid over it, built
	// ahead; the unit only runs it, in the package's directory (#5qykzj5).
	command := bounded(
		test,
		oracles.ComparisonOracle(test, true),
		"-test.timeout=0",
		"-test.v",
		"-test.count=1",
		"-test.run=^TestAdamicPrinterCases$",
	)
	command.Dir = filepath.Join(repo, "cohere", "internal", "format", "css")
	command.Env = append(os.Environ(), "ADAMIC_PORT_REQUEST="+requestPath)
	output, combinedOutputError := child_guard.CombinedOutput(
		command,
		child_guard.Options{Stall: oracles.ChildStallLimit},
	)
	if combinedOutputError != nil {
		test.Fatalf("Go printer: %v\n%s", combinedOutputError, output)
	}
	test.Logf("%s", output)
	data, readError := os.ReadFile(answers)
	if readError != nil {
		test.Fatal(readError)
	}
	return string(data)
}

// Not parallel: native.Build writes the shared adamic/runtime cache.
func TestClosedPrinterRegexGap(test *testing.T) {
	path, absolutePathError := filepath.Abs("gaps/6_printer_regex_tree.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program := lowered(test, path)
	binary := filepath.Join(programSanitized(test, "gaps/6_printer_regex_tree.ts"), "port")
	nativeRun := sanitizedRun(test, binary)
	for _, side := range []struct {
		name   string
		result run
	}{
		{"native", nativeRun}, {"Node", onNode(test, path)}, {"JavaScript backend", onJavaScriptBackend(test, program)},
	} {
		if side.result.exitCode != 0 || len(side.result.stderr) != 0 || string(side.result.stdout) != "2\nOk\n" {
			test.Fatalf("%s: %d %q %s", side.name, side.result.exitCode, side.result.stdout, side.result.stderr)
		}
	}
	if report := leaks(test, program, binary); report != "" {
		test.Fatal(report)
	}
}

type printerGap struct {
	Input    string `json:"input"`
	Go       string `json:"go"`
	Prettier string `json:"prettier"`
	Mode     string `json:"mode"`
	Variant  string `json:"variant"`
	Class    string `json:"class"`
}

// comparePrinterLibrary holds npm Prettier, the scratch install in library, to Go's answers, expected, for the cases
// in cases (comparePrinterPrettier).
func comparePrinterLibrary(test *testing.T, cases, expected, library, mode string) {
	test.Helper()
	script, absolutePathError := filepath.Abs("testdata/print_library.mjs")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	output := execute(test, nil, "node", script, library, cases, mode, "npm")
	if output.exitCode != 0 || len(output.stderr) != 0 {
		test.Fatalf("Prettier npm: %d %s", output.exitCode, output.stderr)
	}
	data, readError := os.ReadFile(cases)
	if readError != nil {
		test.Fatal(readError)
	}
	inputs := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	answers, printerLibraryAnswersError := printerLibraryAnswers(string(output.stdout), len(inputs))
	if printerLibraryAnswersError != nil {
		test.Fatalf("Prettier npm: %v", printerLibraryAnswersError)
	}
	comparePrinterPrettier(test, inputs, expected, answers, mode, "npm")
}

// printerLibraryAnswers reads what print_library.mjs printed for count cases, a "case N" line and an answer line for
// each, as each case's answer line.
func printerLibraryAnswers(output string, count int) ([]string, error) {
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	if len(lines) != count*2 {
		return nil, fmt.Errorf("%d lines for %d cases", len(lines), count)
	}
	answers := make([]string, count)
	for index := range answers {
		if lines[index*2] != fmt.Sprintf("case %d", index) {
			return nil, fmt.Errorf("case %d reads %q", index, lines[index*2])
		}
		answers[index] = lines[index*2+1]
	}
	return answers, nil
}

// printerLibraryGaps is testdata/printer_library_gaps.json: every case where a Prettier and Go answer differently, by
// mode and variant, each with both answers and the class of difference `GAPS.md` explains.
func printerLibraryGaps(test *testing.T) []printerGap {
	test.Helper()
	data, readError := os.ReadFile("testdata/printer_library_gaps.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var recorded []printerGap
	if decodeError := json.Unmarshal(data, &recorded); decodeError != nil {
		test.Fatal(decodeError)
	}
	return recorded
}

// samePrettierAnswer says two answer lines are one answer: two JSON strings of one text, or two identical lines.
func samePrettierAnswer(left, right string) bool {
	var leftText string
	var rightText string
	if json.Unmarshal([]byte(left), &leftText) == nil && json.Unmarshal([]byte(right), &rightText) == nil {
		return leftText == rightText
	}
	return left == right
}

// comparePrinterPrettier holds a Prettier's answers to Go's answers, expected, for inputs, the cases as the corpus
// escapes them. answers[i] is that Prettier's answer to inputs[i] as print_library.mjs prints it, a JSON string of the
// formatted text or "error " and the refusal, or "" for a case that Prettier's answers leave out. Formatted texts are
// compared decoded, so JSON's escaping in transport is never a difference, and two refusals agree whatever their
// messages. Any other difference fails the test unless printer_library_gaps.json records it for the mode and variant,
// with both answers.
func comparePrinterPrettier(test *testing.T, inputs []string, expected string, answers []string, mode, variant string) {
	test.Helper()
	goLines := strings.Split(strings.TrimSuffix(expected, "\n"), "\n")
	if len(answers) != len(inputs) || len(goLines) != len(inputs)*2 {
		test.Fatalf(
			"Prettier %s: %d answers and %d Go lines for %d cases",
			variant,
			len(answers),
			len(goLines),
			len(inputs),
		)
	}
	recorded := printerLibraryGaps(test)
	agrees, refuses, gaps, leftOut := 0, 0, 0, 0
	classes := map[string]int{}
	for index, input := range inputs {
		if goLines[index*2] != fmt.Sprintf("case %d", index) {
			test.Fatalf("Go's case %d reads %q", index, goLines[index*2])
		}
		goAnswer, prettierAnswer := goLines[index*2+1], answers[index]
		if prettierAnswer == "" {
			leftOut++
			continue
		}
		if strings.HasPrefix(goAnswer, "error ") && strings.HasPrefix(prettierAnswer, "error ") {
			refuses++
			continue
		}
		var goText string
		var prettierText string
		goOk := json.Unmarshal([]byte(goAnswer), &goText) == nil
		prettierOk := json.Unmarshal([]byte(prettierAnswer), &prettierText) == nil
		if goOk && prettierOk && goText == prettierText {
			agrees++
			continue
		}
		found := false
		for _, gap := range recorded {
			if gap.Mode == mode &&
				gap.Variant == variant &&
				gap.Input == input &&
				gap.Go == goAnswer &&
				samePrettierAnswer(gap.Prettier, prettierAnswer) {
				found = true
				classes[gap.Class]++
				break
			}
		}
		if !found {
			test.Errorf(
				"case %d %q: unrecorded Prettier %s difference: %s; Prettier answers %s, and Go %s",
				index,
				input,
				variant,
				firstDifference(prettierAnswer, goAnswer),
				prettierAnswer,
				goAnswer,
			)
		} else {
			gaps++
		}
	}
	test.Logf(
		"Prettier %s %s: %d byte-identical formats, %d shared refusals, "+
			"%d exact recorded discrepancy occurrences: %v; %d cases left out",
		variant,
		mode,
		agrees,
		refuses,
		gaps,
		classes,
		leftOut,
	)
}

// printerLeaks runs the same platform leak check against a prebuilt printer.
func printerLeaks(test *testing.T, binary string, arguments ...string) string {
	test.Helper()
	switch runtime.GOOS {
	case "darwin":
		report := execute(test, nil, "leaks", append([]string{"--atExit", "--", binary}, arguments...)...)
		if report.exitCode == 0 {
			return ""
		}
		return string(report.stdout)
	case "linux":
		report := execute(test, []string{"ASAN_OPTIONS=detect_leaks=1"}, binary, arguments...)
		if report.exitCode == 0 {
			return ""
		}
		return fmt.Sprintf("exit %d\n%s", report.exitCode, report.stderr)
	}
	test.Fatalf("no leak check for %s", runtime.GOOS)
	return ""
}
