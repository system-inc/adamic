package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// A placeholder field (undefined!) under an enum key, on each road that reads the key's member before the field's
// value. The numeric road (ruling (A), numericKeyRead) stops it, since no fixture holds that read to Node yet
// (#kgngvxj). Road 2 (orderedEnumFieldName, tail family 40) keeps it: its member read runs before the unset value,
// which both backends evaluate. Mutant: the stop no longer scoped to the numeric road (numericKey dropped from its
// condition) stops road 2's row too, in this stop's words.
// Ruling: Adamic.md#enums.const-member-computed-key.
func TestEnumKeyPlaceholderFieldByRoad(test *testing.T) {
	test.Parallel()
	const stop = "an uninitialized object field whose computed key reads an enum member"

	test.Run("numeric road stops", func(test *testing.T) {
		test.Parallel()
		_, lowerSourceAsError := lowerSourceAs(test, `function read(): number {
    const table = { [Pending.Low]: undefined! as number };
    return table[250];
}
enum Pending { Low = 250 }
console.log(String(read()));
`, ".ts")
		var notYet *NotYet
		if !errors.As(lowerSourceAsError, &notYet) ||
			notYet.What != stop ||
			!strings.Contains(notYet.Where, "main.ts:2:") {
			test.Fatalf("want NotYet %q on line 2, got %v", stop, lowerSourceAsError)
		}
	})

	test.Run("road 2 keeps its read", func(test *testing.T) {
		test.Parallel()
		program, lowerSourceAsError := lowerSourceAs(
			test,
			`enum PollingInterval { High = 2000, Medium = 500, Low = 250 }
function make() {
    return { [PollingInterval.Low]: undefined! as number, [PollingInterval.Medium]: 64 };
}
console.log(Object.keys(make()).join(","));
`,
			".ts",
		)
		if lowerSourceAsError != nil {
			test.Fatal(lowerSourceAsError)
		}
		found := false
		for _, function := range program.Functions {
			walk(function.Body, func(node any) bool {
				literal, ok := node.(ir.ObjectLiteral)
				if !ok || len(literal.Fields) != 2 || literal.Fields[0].Name != "250" {
					return true
				}
				_, sequenced := literal.Fields[0].Value.(ir.Comma)
				found = found || sequenced && literal.Fields[0].Uninitialized
				return true
			})
		}
		if !found {
			test.Fatal("road 2's placeholder field must stay uninitialized with its key's read before it")
		}
	})
}
