package lower

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// checkFlowLiveness passes over a function whose body is a first-link trap's stub alone, and still holds a real body
// named after the graph was built to the compiler bug (#wavembw wall 12 C). On tsc's first link 22 closures of trapped
// units were taken dead and then named by view contracts' function tables written after the build (J-179c3ww). The
// program here is built by hand, as TestReachLateReferenceIsACompilerBug's is, and run through the real flowGraph and
// checkFlowLiveness: tsc's road, a contract table naming a trapped unit's closure after a graph was built over it,
// wasn't reproduced from a source program this small. replace is named by nothing when the graph is built, then a view
// contract's function table names it. Mutant (first-link-flow-liveness.mutants.md, A): the stub's pass-over removed,
// and the stub row fails with the compiler bug.
func TestFirstLinkFlowLivenessPassesOverAStubNamedLate(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name string
		body []ir.Statement
		bug  bool
	}{
		{"a stub body", []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: 0}, Trap: true}}, false},
		{"a real body", []ir.Statement{ir.Assign{Local: 0, Value: ir.Read{Local: 1, Of: ir.Object}}}, true},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			program := &ir.Program{
				Locals: []ir.Local{
					{Name: "current", Type: ir.Object, Global: true, Function: -1},
					{Name: "next", Type: ir.Object, Function: 0},
				},
				Functions: []ir.Function{{Name: "replace", Parameters: []int{1}, Body: row.body}},
				Main:      []ir.Statement{ir.Declare{Local: 0, Value: ir.ObjectLiteral{GraphTypes: []int{-1}}}},
			}
			lowering := &lowering{result: program}
			lowering.flowGraph(program)
			if !lowering.flowDead[0] {
				test.Fatal("the graph didn't take replace to never run, so nothing here is named late")
			}
			program.ViewContracts = append(program.ViewContracts, ir.ViewContract{Functions: []int{0}})
			if running := runningFunctions(program); !running[0] {
				test.Fatal("the view contract's function table doesn't name replace, so nothing here is named late")
			}
			checkFlowLivenessError := checkFlowLiveness(program, lowering.flowDead)
			switch {
			case row.bug && (checkFlowLivenessError == nil ||
				checkFlowLivenessError.Error() != "lower: compiler bug: function 0 was named after "+
					"the flow graph was built"):
				test.Errorf(
					"a real body named after the build: got %v, want the compiler bug naming function 0",
					checkFlowLivenessError,
				)
			case !row.bug && checkFlowLivenessError != nil:
				test.Errorf("a stub body named after the build: got %v, want it passed over", checkFlowLivenessError)
			}
		})
	}
}
