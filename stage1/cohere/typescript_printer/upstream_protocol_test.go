package typescript_printer

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/system-inc/adamic/stage1/cohere/typescript_printer/oracles"
)

// comparePrinterLibrary holds an external printer's answers to Go's: every case printed, byte for byte, as Go cohere
// printed it. External printers keep their own bytes and parser errors, compared and never normalized into Go output.
// Go cohere and Prettier 3.9.6 agree on every case of the corpus, the tsc conformance files included, since cohere
// 576cea7d54b reads `await (x)` as an operator and refuses `1++` as Prettier does, so no case is excepted.
func comparePrinterLibrary(test *testing.T, name string, result oracles.Run, specs string) {
	test.Helper()
	if result.ExitCode != 0 || len(result.Stderr) != 0 {
		test.Fatalf("%s: exit %d stderr %s", name, result.ExitCode, result.Stderr)
	}
	data, readError := os.ReadFile(specs)
	if readError != nil {
		test.Fatal(readError)
	}
	var cases []oracles.PrinterCase
	if decodeError := json.Unmarshal(data, &cases); decodeError != nil {
		test.Fatal(decodeError)
	}
	lines := strings.Split(strings.TrimSuffix(string(result.Stdout), "\n"), "\n")
	if len(lines) != len(cases) {
		test.Fatalf("%s: %d answers, want %d", name, len(lines), len(cases))
	}
	escape := strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\r", "\\r", "\t", "\\t")
	for index, item := range cases {
		expected := "ok\t" + escape.Replace(item.Want)
		if lines[index] != expected {
			test.Errorf("%s %s: %s", name, item.Label, firstDifference(lines[index], expected))
		}
	}
	test.Logf("%s: %d cases, every one's bytes match Go", name, len(cases))
}
