package lower

import (
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// A fixed tuple is already held as named slots. Numeric dispatch preserves that
// layout, and a shorter member of a tuple union has no slot past its own end.
func (lowering *lowering) indexedTupleRead(node *ast.Node, object ir.Expression) (ir.Expression, bool, error) {
	access := node.AsElementAccessExpression()
	receiver := lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(access.Expression))
	members := []*checker.Type{receiver}
	if receiver.Flags()&checker.TypeFlagsUnion != 0 {
		members = receiver.Types()
	}
	for _, member := range members {
		if !checker.IsTupleType(member) {
			return nil, false, nil
		}
	}
	if lowering.questionDot(node) {
		return nil, false, nil
	}
	if checker.IsTupleType(receiver) && ast.SkipParentheses(access.ArgumentExpression).Kind == ast.KindNumericLiteral {
		return nil, false, nil
	}
	stored := []ir.Type{}
	for _, member := range members {
		if checker.CombinedFlagsOfTupleType(member.TargetTupleType())&checker.ElementFlagsVariable != 0 {
			return nil, true, lowering.notYet(node, "numeric indexing of a tuple with variable elements")
		}
		elements := lowering.checker.GetTypeArguments(member)
		for index, element := range elements {
			of, known := lowering.representation(element)
			if !known || censusFieldSlotless(of) || of == ir.Weak || lowering.includesNull(element) {
				return nil, true, lowering.notYet(node, "numeric indexing of an unrepresented tuple element")
			}
			if index == len(stored) {
				stored = append(stored, of)
			} else if stored[index] != of {
				return nil, true, lowering.notYet(node, "a tuple union storing an index in different representations")
			}
		}
	}
	result, typeOfError := lowering.typeOf(node)
	if typeOfError != nil {
		return nil, true, typeOfError
	}
	// The unmatched numeric keys (including negative, fractional and NaN) read
	// undefined. Do not manufacture a value when the result cannot hold it.
	missing := fit(ir.Undefined{}, result)
	if missing.Type() != result || (!result.IsReference() && !result.IsMaybe()) {
		return nil, true, lowering.notYet(node, "a dynamic tuple read without an undefined representation")
	}
	key, expressionError := lowering.expression(access.ArgumentExpression)
	if expressionError != nil {
		return nil, true, expressionError
	}
	if key.Type() != ir.Number {
		return nil, true, lowering.notYet(node, "a tuple index that is not a number")
	}
	builder := lowering.libraryArrayBuilder([]ir.Expression{object, key})
	heldObject, heldKey := builder.read(builder.parameters[0]), builder.read(builder.parameters[1])
	for index, of := range stored {
		absent := false
		for _, member := range members {
			if index >= len(lowering.checker.GetTypeArguments(member)) {
				absent = true
			}
		}
		if absent {
			of = ir.Maybe(of)
		}
		property := ir.Property{Object: heldObject, Name: strconv.Itoa(index), Of: of, Absent: absent}
		if of == ir.Union {
			property.HeldWhere = lowering.program.Where(node)
		}
		read := fit(property, result)
		if read.Type() != result {
			return nil, true, lowering.notYet(
				node,
				"a dynamic tuple result with an incompatible element representation",
			)
		}
		builder.body = append(builder.body, ir.If{
			Condition: ir.Binary{Operator: ir.Equal, Left: heldKey, Right: ir.NumberConstant{Value: float64(index)}},
			Then:      []ir.Statement{ir.Return{Value: read}},
		})
	}
	return builder.finish("element_access_tuple", missing), true, nil
}
