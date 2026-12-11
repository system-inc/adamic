package native

import (
	"bytes"
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strings"
	"testing"
)

// constantArraysSource builds a flat table and a table of rows past constantNumbers, with the
// numbers a table must keep exactly (NaN, both infinities, -0, the smallest subnormal, the largest
// double), in main and in a function, each array fresh: one changed later changes no other.
func constantArraysSource() string {
	flat := []string{"0", "-0", "NaN", "Infinity", "-Infinity", "5e-324", "1.7976931348623157e308", "0.1", "-2.5"}
	for value := 0; len(flat) < constantNumbers+6; value++ {
		flat = append(flat, fmt.Sprint(value*7-30))
	}
	rows := []string{"[]"}
	for row := 1; len(rows) < 40; row++ {
		values := []string{}
		for column := 0; column < row%5; column++ {
			values = append(values, fmt.Sprint(row*10+column))
		}
		rows = append(rows, "["+strings.Join(values, ", ")+"]")
	}
	return fmt.Sprintf(`const flat = [%s];
const rows = [%s];
function table() {
	return [%s];
}
flat.push(1);
for (const row of rows) {
	if (row.length === 2) {
		row.push(3);
	}
}
const first = table();
const second = table();
const changed = first[1];
if (changed !== undefined) {
	changed.push(4);
}
console.log(`+"`${flat.length} ${rows.length} ${1 / (flat[1] ?? 1)} "+
		"${flat[2] ?? 0} ${flat[5] ?? 0} ${flat[6] ?? 0}`"+`);
console.log(flat.join(','));
console.log(rows.map((row) => row.join(' ')).join('|'));
console.log(`+"`${first[1]?.length ?? -1} ${second[1]?.length ?? -1} ${first.length}`"+`);
`, strings.Join(flat, ", "), strings.Join(rows, ", "), strings.Join(rows, ", "))
}

// Constant tables print what Node prints, under the sanitizers, and let go of every array they make.
// Four mutants must each be seen: the flat loop one short, every table read at index 0, a row the
// outer array retains instead of taking, and each table's first entry written as 12.
func TestConstantArraysAgreeWithNode(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	source := constantArraysSource()
	path := filepath.Join(directory, "tables.ts")
	script := filepath.Join(directory, "tables.mjs")
	for _, file := range []string{path, script} {
		if writeError := os.WriteFile(file, []byte(source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	want := runWithInput(test, "", "node", script)
	code := C(loopProgram(test, path))
	// Identical row literals share their immutable data, while each evaluation
	// still allocates fresh array shells, as the mutation below proves.
	if strings.Count(code, "static const double adamic_numbers_") != 2 ||
		strings.Count(code, "static const size_t adamic_lengths_") != 1 {
		test.Fatalf("the tables weren't emitted as data:\n%s", code)
	}
	if got, failed := runConstantArrays(test, code); failed != "" || got != want {
		test.Fatalf("native %q (%s); Node %q", got, failed, want)
	}
	flatBound := regexp.MustCompile(`(for \(size_t index = 0; index < )(count)(;)`)
	rowRead := regexp.MustCompile(`(\.number = adamic_numbers_[A-Za-z0-9_]+\[)(adamic_temporary_[A-Za-z0-9_]+)(\]\})`)
	tableEntry := regexp.MustCompile(`(static const double adamic_numbers_[A-Za-z0-9_]+\[\d+\] = \{)(\([^)]*\)|NAN)`)
	rowTaken := regexp.MustCompile(`(\(adamic_value\)\{\.reference = )(adamic_temporary_[A-Za-z0-9_]+)(\}\);\n\t*\})`)
	for _, mutant := range []struct {
		name    string
		pattern *regexp.Regexp
		replace string
	}{
		{"flat loop one short", flatBound, "${1}${2} - 1${3}"},
		{"table read at index 0", rowRead, "${1}0${3}"},
		{"row retained", rowTaken, "${1}adamic_retain(${2})${3}"},
		{"a table's first entry written wrong", tableEntry, "${1}(0x1.8p+03)"},
	} {
		if !mutant.pattern.MatchString(code) {
			test.Fatalf("mutant %q lost its anchor", mutant.name)
		}
		got, failed := runConstantArrays(test, mutant.pattern.ReplaceAllString(code, mutant.replace))
		if failed == "" && got == want {
			if mutant.name == "row retained" && goruntime.GOOS != "linux" {
				// The leak shows to LeakSanitizer, which only Linux's sanitized builds run.
				continue
			}
			test.Fatalf("mutant %q survived", mutant.name)
		}
	}
}

// runConstantArrays builds code under the sanitizers and runs it, returning what it printed and,
// when it failed or leaked, why.
func runConstantArrays(test *testing.T, code string) (string, string) {
	test.Helper()
	binary := filepath.Join(test.TempDir(), "tables")
	if buildError := Build(code, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	command := programCommand(test.Context(), "", binary)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	runError := child_guard.CaptureTo(test_deadline.Context(test), command, &stdout, &stderr)
	if runError != nil || stderr.Len() > 0 {
		return stdout.String(), fmt.Sprintf("%v: %s", runError, stderr.String())
	}
	return stdout.String(), ""
}

// A literal of rows with a spread among them keeps the push path, whatever the checker would have
// allowed: a table of rows can't say what a spread makes.
func TestConstantArraysRefuseASpreadOfRows(test *testing.T) {
	test.Parallel()
	row := ir.ArrayLiteral{Element: ir.Number}
	for value := range constantNumbers {
		row.Elements = append(row.Elements, ir.NumberConstant{Value: float64(value)})
	}
	literal := ir.ArrayLiteral{Element: ir.Array, Elements: []ir.Expression{row, row}, Spread: []bool{false, true}}
	emitter := &emitter{program: &ir.Program{}}
	if _, constant := emitter.constantArray(literal); constant {
		test.Fatal("a literal of rows with a spread was emitted as a table")
	}
	literal.Spread = nil
	emitter.scopes = [][]string{nil}
	if _, constant := emitter.constantArray(literal); !constant {
		test.Fatal("the same rows without a spread weren't emitted as a table, so this proves nothing")
	}
}
