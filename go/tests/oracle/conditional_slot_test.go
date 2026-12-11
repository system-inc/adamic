package oracle

import "testing"

// A conditional going straight into a readonly slot judges each branch against that slot, not against
// the branches' union tsc reduces it to (#2vjqseg, tsc's semver.ts:211): it lowers and agrees with Node
// on every backend, and leaks nothing. The control that must stay refused, a conditional with no slot
// whose variable then writes, is go/compiler/lower's TestConditionalBranchesAreJudgedAgainstTheirSlot.
func TestConditionalIntoAReadonlySlotAgreesWithNode(test *testing.T) {
	test.Parallel()
	generatorAgrees(test, "go/tests/oracle/testdata/conditional_slot/readonly_field.a")
}
