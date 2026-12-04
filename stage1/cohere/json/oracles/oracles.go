// Package oracles owns json's compiler-free Go reference products.
// Both test binaries resolve relative paths from stage1/cohere/json.
package oracles

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/toolchain"
)

const repository = "../../.."

var oracleProducer bool

// EnableProductProduction is shared with the parent json tests.
func EnableProductProduction() { oracleProducer = true }
func oracleProduct(test *testing.T, inputs build_cache.Inputs, build func(string) error) string {
	test.Helper()
	return build_cache.Product(test, inputs, func(dir string) error {
		if !oracleProducer {
			return fmt.Errorf("settle json/oracles owners first: %s", inputs.Name)
		}
		return build(dir)
	})
}
func stockOracle(
	caller *testing.T,
	output, packagePath string,
	arguments []string,
	mutations []build_cache.Mutation,
	test bool,
) string {
	caller.Helper()
	if oracleProducer {
		if !test {
			return build_cache.GoBuildIn(caller, "cohere", output, packagePath, arguments)
		}
		if len(mutations) == 0 {
			return build_cache.GoTest(caller, "cohere", output, packagePath, arguments)
		}
		return build_cache.GoTestMutated(caller, "cohere", output, packagePath, arguments, mutations)
	}
	var inputs build_cache.Inputs
	var inputsError error
	if test {
		inputs, inputsError = build_cache.GoTestInputs("cohere", output, packagePath, arguments, mutations)
	} else {
		inputs, inputsError = build_cache.GoBuildInInputs("cohere", output, packagePath, arguments, mutations)
	}
	if inputsError != nil {
		caller.Fatal(inputsError)
	}
	directory := build_cache.BuiltElsewhere(
		caller,
		output,
		inputs,
		"stage1/cohere/json/oracles owner",
		func(string) error { return fmt.Errorf("settle json/oracles owners first") },
	)
	return filepath.Join(directory, output)
}

type ComparisonCase struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

type ComparisonAnswer struct {
	Output string `json:"output"`
	Error  string `json:"error"`
}

// SameAnswer is shared with the parent json tests.
func SameAnswer(left, right ComparisonAnswer) bool {
	if (left.Error == "") != (right.Error == "") {
		return false
	}
	return left.Error != "" || left.Output == right.Output
}

func escape(text string) string {
	return strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\r", "\\r", "\t", "\\t").Replace(text)
}

// Protocol is shared with the parent json tests.
func Protocol(cases []ComparisonCase, answers []ComparisonAnswer) (string, string) {
	var inputs strings.Builder
	var outputs strings.Builder
	for index, item := range cases {
		fmt.Fprintf(&inputs, "%s\t%s\n", item.Name, escape(item.Text))
		value := answers[index]
		if value.Error != "" {
			fmt.Fprintf(&outputs, "error\t%s\n", escape(value.Error))
		} else {
			fmt.Fprintf(&outputs, "ok\t%s\n", escape(value.Output))
		}
	}
	return inputs.String(), outputs.String()
}

// ParseAnswers is shared with the parent json tests.
func ParseAnswers(protocol string, count int) ([]ComparisonAnswer, error) {
	lines := strings.Split(strings.TrimSuffix(protocol, "\n"), "\n")
	if len(lines) != count {
		return nil, fmt.Errorf("Go answered %d/%d cases", len(lines), count)
	}
	unescape := strings.NewReplacer("\\\\", "\\", "\\n", "\n", "\\r", "\r", "\\t", "\t")
	answers := make([]ComparisonAnswer, count)
	for index, line := range lines {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("Go case %d malformed answer", index)
		}
		value := unescape.Replace(parts[1])
		switch parts[0] {
		case "ok":
			answers[index].Output = value
		case "error":
			answers[index].Error = value
		default:
			return nil, fmt.Errorf("Go case %d unknown answer kind %q", index, parts[0])
		}
	}
	return answers, nil
}

var upstreamParityOracleBuild struct {
	once sync.Once
	path string
}

// AuditOracle is shared with the parent json tests.
func AuditOracle(test *testing.T) string {
	test.Helper()
	upstreamParityOracleBuild.once.Do(func() {
		root, absolutePathError := filepath.Abs(repository)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		side, absolutePathError := filepath.Abs("testdata/cohere_side_test.go")
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		overlay, encodeError := json.Marshal(map[string]any{"Replace": map[string]string{
			filepath.Join(root, "cohere/internal/format/javascript/adamic_json_audit_test.go"): side,
		}})
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		path := filepath.Join(test.TempDir(), "overlay.json")
		if writeError := os.WriteFile(path, overlay, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		upstreamParityOracleBuild.path = stockOracle(
			test,
			"oracle-oracle-owner-v1",
			"./internal/format/javascript",
			[]string{"-overlay=" + path},
			nil,
			true,
		)
	})
	if upstreamParityOracleBuild.path == "" {
		test.Fatal("upstream oracle preparation failed")
	}
	return upstreamParityOracleBuild.path
}

// FormatterOracle is shared with the parent json tests.
func FormatterOracle(test *testing.T) string {
	test.Helper()

	// cohere's command/formatter_comparison with testdata/cohere_driver.go laid over its main, keyed by what go
	// says the build compiles (GoBuildIn). The overlay names this checkout's paths, so it sits in a temporary
	// directory: it builds the product and is never part of it (#tqrqx60).
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	source, absolutePathError := filepath.Abs("testdata/cohere_driver.go")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	overlay, encodeError := json.Marshal(map[string]any{
		"Replace": map[string]string{filepath.Join(root, "cohere/command/formatter_comparison/main.go"): source},
	})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	path := filepath.Join(test.TempDir(), "overlay.json")
	if writeError := os.WriteFile(path, overlay, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return stockOracle(
		test,
		"go-cohere-oracle-owner-v1",
		"./command/formatter_comparison",
		[]string{"-overlay=" + path},
		nil,
		false,
	)
}

type PrinterMutation struct{ Name, File, From, To string }

var printerMutations = []PrinterMutation{
	{
		"missing final newline",
		"print_json.go",
		`return concatIn(path, print("node", nil), hardline)`,
		`return print("node", nil)`,
	},
	{
		"missing property space",
		"print_json.go",
		`print("key", nil), doc.Text(": "), print("value", nil)`,
		`print("key", nil), doc.Text(":"), print("value", nil)`,
	},
	{"wrong filename parser", "printer.go", `return "json-stringify"`, `return "json"`},
}

// PrinterMutations is shared with the parent json tests.
func PrinterMutations() []PrinterMutation { return append([]PrinterMutation(nil), printerMutations...) }

// PrinterMutant is shared with the parent json tests.
func PrinterMutant(test *testing.T, planted []build_cache.Mutation) string {
	test.Helper()
	cohere, absolutePathError := filepath.Abs("../../../cohere")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	side, absolutePathError := filepath.Abs("testdata/cohere_side_test.go")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	overlayPath := filepath.Join(test.TempDir(), "overlay.json")
	writeJson(test, overlayPath, map[string]map[string]string{"Replace": {
		filepath.Join(cohere, "internal/format/javascript/adamic_json_audit_test.go"): side,
	}})
	return stockOracle(
		test,
		"javascript.test-oracle-owner-v1",
		"./internal/format/javascript",
		[]string{"-overlay=" + overlayPath},
		planted,
		true,
	)
}

func writeJson(test *testing.T, path string, value map[string]map[string]string) {
	test.Helper()
	encoded, encodeError := json.Marshal(value)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if writeError := os.WriteFile(path, encoded, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

// classOrderDirectory is where cohere keeps its class-order fixture, as parts under 50 KB that cohere's recorded.Join
// reads in part order. Each part is a JSON document of its own, so each is a case of the corpus.
const classOrderDirectory = "cohere/internal/typescript_language/rules/tailwind/collapse/testdata/classorder_fixtures"

// ClassOrderParts are the class-order fixture's parts in the order cohere reads them, part_1.json to part_8.json. A
// re-cut that changes the count fails the class-order tests, which require every part once.
var ClassOrderParts = classOrderParts(8)

func classOrderParts(count int) []string {
	parts := make([]string, count)
	for index := range parts {
		parts[index] = fmt.Sprintf("%s/part_%d.json", classOrderDirectory, index+1)
	}
	return parts
}

// ClassOrderAnswerInputs is shared with the parent json tests.
func ClassOrderAnswerInputs(oracle []byte, items []ComparisonCase) build_cache.Inputs {
	flags := []string{fmt.Sprintf("Go oracle binary sha256 %x", sha256.Sum256(oracle))}
	for _, item := range items {
		flags = append(flags, fmt.Sprintf("case %s sha256 %x", item.Name, sha256.Sum256([]byte(item.Text))))
	}
	return build_cache.Inputs{
		Name:  "json class-order Go answer oracle-owner-v1",
		Files: []string{"stage1/cohere/json/class_order_grain30_test.go", "stage1/cohere/json/port_test.go"},
		Flags: append(flags, "--cases"),
	}
}

func buildJsonClassOrderAnswer(oracle string, items []ComparisonCase) func(string) error {
	return func(directory string) error {
		input, _ := Protocol(items, make([]ComparisonAnswer, len(items)))
		cases := filepath.Join(directory, "cases.txt")
		if writeError := os.WriteFile(cases, []byte(input), 0o644); writeError != nil {
			return writeError
		}
		reference, executeResultError := executeResult(nil, oracle, "--cases", cases)
		if executeResultError != nil {
			return executeResultError
		}
		if reference.exitCode != 0 || len(reference.stderr) != 0 {
			return fmt.Errorf("Go oracle: exit %d stderr %s", reference.exitCode, reference.stderr)
		}
		if _, parseAnswersError := ParseAnswers(string(reference.stdout), len(items)); parseAnswersError != nil {
			return parseAnswersError
		}
		return os.WriteFile(filepath.Join(directory, "answer.txt"), reference.stdout, 0o644)
	}
}

var jsonClassOrderAnswer struct {
	once   sync.Once
	answer string
}

// ClassOrderAnswer is shared with the parent json tests.
func ClassOrderAnswer(test *testing.T) string {
	test.Helper()
	jsonClassOrderAnswer.once.Do(func() {
		oracle := FormatterOracle(test)
		binary, readError := os.ReadFile(oracle)
		if readError != nil {
			test.Fatal(readError)
		}
		all := CorpusCases(test)
		var items []ComparisonCase
		for _, part := range ClassOrderParts {
			for _, item := range all {
				if item.Name == part {
					items = append(items, item)
				}
			}
		}
		if len(items) != len(ClassOrderParts) {
			test.Fatalf(
				"class-order parts in the corpus: %d, want each of the %d once",
				len(items),
				len(ClassOrderParts),
			)
		}
		directory := oracleProduct(
			test,
			ClassOrderAnswerInputs(binary, items),
			buildJsonClassOrderAnswer(oracle, items),
		)
		stored, readError := os.ReadFile(filepath.Join(directory, "answer.txt"))
		if readError != nil {
			test.Fatal(readError)
		}
		jsonClassOrderAnswer.answer = string(stored)
	})
	if jsonClassOrderAnswer.answer == "" {
		test.Fatal("the class-order Go answer failed earlier in this process")
	}
	return jsonClassOrderAnswer.answer
}

var jsonGuard = child_guard.Options{Stall: 5 * time.Minute}

type execution struct {
	stdout, stderr []byte
	exitCode       int
}

func executeResult(_ []string, binary string, arguments ...string) (execution, error) {
	command := toolchain.CommandIn("", binary, arguments...)
	command.Env = nil
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	runError := child_guard.Run(command, jsonGuard)
	var exitError interface{ ExitCode() int }
	if runError != nil && !errors.As(runError, &exitError) {
		return execution{}, runError
	}
	return execution{stdout.Bytes(), stderr.Bytes(), command.ProcessState.ExitCode()}, nil
}
