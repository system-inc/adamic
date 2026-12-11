package plan

import (
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// A base from before the layout move holds its floors at the former policy folder, and the floors check reads them
// there for the one landing that carries the move (gate.BasePolicyPaths): a reader its package's floor covers is no
// red, and one with no floor is. Mutant: policyEntry tries the table's home alone, and the covered reader is red too,
// since the base then holds no table.
func TestFloorsReadTheBasesTableAtTheFormerPolicyFolder(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(map[string]string{
		"go.mod": goModule,
		gate.FormerPolicyFolder + "unit-needs.json": unitNeedsOf(`{"package": "floored", "memoryMegabytes": 4096}`),
	})
	candidate := made.commit(map[string]string{
		"floored/floored_test.go": memoryReader("floored_test"),
		"bare/bare_test.go":       memoryReader("bare_test"),
	})
	found, checkError := checkFloors(made.judged(base, candidate))
	if checkError != nil {
		test.Fatal(checkError)
	}
	want := []string{"bare/bare_test.go:5 MemoryFloorUndeclared"}
	if got := places(found.reds); !slices.Equal(got, want) {
		test.Fatalf("floors found %v, want %v", got, want)
	}
}
