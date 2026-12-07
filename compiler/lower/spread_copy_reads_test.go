package lower

import (
	"os"
	"testing"

	"github.com/system-inc/adamic/compiler/ir"
)

// A literal that writes after its spread a name the spread may pass over as a class's prototype getter is routed to
// spread_with by finishAccessors (spreadWritesPassedGetter, #vjvcnnj's write half), and only such a literal is:
// written_after's { ...built, weight: built.weight + 1 } over a Sized whose weight is its prototype's getter is a
// SpreadWith literal, while { ...built, label: "x" } over the same Sized, whose label is an own data field, stays the
// plain copy. Behavior can't tell the two roads apart, since adamic_object_spread_with answers what Node's spread does
// whichever literal takes it: routing every literal that writes a name keeps every value and costs a fresh object built
// at run time where the copy serves, so the flag is held here (spread_prototype.mutants.md's M2).
func TestSpreadWritesPassedGetterRoutesOnlyThatLiteral(test *testing.T) {
	test.Parallel()
	writtenAfter, readError := os.ReadFile("../../internal/oracle/testdata/spread_prototype/written_after.ts")
	if readError != nil {
		test.Fatal(readError)
	}
	for _, probe := range []struct {
		name, source string
		spreadWith   bool
	}{
		{"getter's name written", string(writtenAfter), true},
		{"data field written", `interface Source {
	readonly label: string;
	readonly weight: number;
}
class Sized {
	readonly label = "t";
	get weight(): number {
		return 20;
	}
}
const built: Source = new Sized();
const value: Source = { ...built, label: "x" };
console.log(value.label);
`, false},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			if lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
			var spreads []ir.ObjectLiteral
			check := func(node any) bool {
				if literal, ok := node.(ir.ObjectLiteral); ok && literal.Spread != nil {
					spreads = append(spreads, literal)
				}
				return true
			}
			walk(program.Main, check)
			for _, function := range program.Functions {
				walk(function.Body, check)
			}
			if len(spreads) != 1 {
				test.Fatalf("want one spread literal, got %d", len(spreads))
			}
			if spreads[0].SpreadWith != probe.spreadWith {
				test.Fatalf("SpreadWith is %v, want %v", spreads[0].SpreadWith, probe.spreadWith)
			}
		})
	}
}
