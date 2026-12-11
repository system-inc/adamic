package lower

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/native"
)

// countTypePruneSource has a number local and a string local, count and label, whose types are primitives, beside an
// object-typed local and a {}-typed one, held and anything, each holding a closure, and two functions of their own
// types, so its count targets are primitives, which no closure fits, and types every closure fits (#wavembw).
const countTypePruneSource = `function increment(n: number): number { return n + 1; }
function shout(s: string): string { return s + "!"; }
const count: number = increment(1);
const label: string = shout("a");
const held: object = (): number => 1;
const anything: {} = (): number => 2;
console.log(String(count) + label + String(held !== anything));
`

// countTypeBudgetSource is count functions, each returning its own number literal type, so each is a record and a
// callee of a class of its own, and the count-target matrix is about count by count asks (#wavembw).
func countTypeBudgetSource(count int) string {
	var source strings.Builder
	sum := make([]string, 0, count)
	for index := range count {
		fmt.Fprintf(&source, "function f%d(n: number): %d { return %d; }\n", index, index, index)
		sum = append(sum, fmt.Sprintf("f%d(%d)", index, index))
	}
	source.WriteString("console.log(String(" + strings.Join(sum, " + ") + "));\n")
	return source.String()
}

// TestCountTypeTargetsLowerAsBefore writes what a lowering other than a first-link one makes of each closure program
// count_types_classes_test.go and count_types_budget_test.go read: the stop's type and text, or the emitted C and
// JavaScript and each FunctionTypeTargets row by its type's id, each with its temporary directory taken out. A job
// names the file in ADAMIC_COUNT_TYPES_DUMP at main and at the head that reads the relation budget partway and prunes
// primitive targets, and compares the two byte for byte (#wavembw): the budget read changes nothing where the budget
// isn't spent, and the prune gives each pruned row what asking gave. With none named it writes into its own temporary
// directory, so alone it holds that each program lowers or stops and emits. It reads only what main has, so the same
// file runs at main.
func TestCountTypeTargetsLowerAsBefore(test *testing.T) {
	test.Parallel()
	path := os.Getenv("ADAMIC_COUNT_TYPES_DUMP")
	if path == "" {
		path = filepath.Join(test.TempDir(), "dump.txt")
	}
	var dump strings.Builder
	for _, row := range []struct{ name, source string }{
		{"classes", countTypeClassesSource},
		{"compare", countTypeClassesCompareSource},
		{"method", countTypeClassesMethodSource},
		{"nested", countTypeClassesNestedSource},
		{"parameter", countTypeClassesParameterSource},
		{"prune", countTypePruneSource},
		{"budget", countTypeBudgetSource(80)},
	} {
		file := writeAgreementSource(test, "main.ts", row.source)
		loaded, loadError := load.Load([]string{file})
		if loadError != nil {
			test.Fatalf("%s: Load: %v", row.name, loadError)
		}
		program, lowerError := Lower(context.Background(), loaded)
		var lowered strings.Builder
		if lowerError != nil {
			fmt.Fprintf(&lowered, "stop %T: %s\n", lowerError, lowerError)
		} else {
			lowered.WriteString(native.C(program) + "\n" + javascript.JavaScript(program) + "\n")
			for _, id := range slices.Sorted(maps.Keys(program.FunctionTypeTargets)) {
				fmt.Fprintf(&lowered, "targets %d: %v\n", id, program.FunctionTypeTargets[id])
			}
		}
		fmt.Fprintf(
			&dump,
			"== %s\n%s",
			row.name,
			strings.ReplaceAll(lowered.String(), filepath.Dir(file)+string(filepath.Separator), ""),
		)
	}
	if writeError := os.WriteFile(path, []byte(dump.String()), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}
