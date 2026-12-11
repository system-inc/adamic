package native

import (
	"fmt"
	"slices"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Distinct parameters keep clang from diagnosing identical emitted operands.
// Number equality remains IEEE equality, including NaN and signed zero.
func (nativeEmitter *emitter) scalarEquality(operator ir.Operator, operandType ir.Type, left, right string) string {
	name, representation := "reference", "const void *"
	switch operandType {
	case ir.Number:
		name, representation = "number", "double"
	case ir.Boolean:
		name, representation = "boolean", "bool"
	}
	helper := "adamic_same_" + name
	declaration := fmt.Sprintf(
		"static inline bool %s(%s left, %s right) { return left == right; }",
		helper,
		representation,
		representation,
	)
	if !slices.Contains(nativeEmitter.declarations, declaration) {
		nativeEmitter.declarations = append(nativeEmitter.declarations, declaration)
	}
	comparison := fmt.Sprintf("%s(%s, %s)", helper, left, right)
	if operator == ir.NotEqual {
		return "(!" + comparison + ")"
	}
	return comparison
}
