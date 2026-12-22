package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// assignmentValue keeps the assignment visible to write analysis and reads its
// stored value immediately. A local has no setter that could replace that value.
func (lowering *lowering) assignmentValue(node *ast.Node) (ir.Expression, error) {
	if lowering.uninitializedInitializer(node.AsBinaryExpression().Right) {
		return nil, lowering.notYet(node, "using the result of a placeholder reset")
	}
	target := ast.SkipParentheses(node.AsBinaryExpression().Left)
	if target.Kind == ast.KindPropertyAccessExpression &&
		node.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken &&
		!lowering.namespaceMember(target) {
		return lowering.memberAssignmentValue(node, target)
	}
	if !ast.IsIdentifier(target) {
		return nil, lowering.notYet(target, "an assignment value to a member")
	}
	body, assignmentError := lowering.assignment(node)
	if assignmentError != nil {
		return nil, assignmentError
	}
	local, known := lowering.local(target)
	if !known {
		return nil, lowering.notYet(target, "an assignment value to this binding")
	}
	lowering.result.Locals[local].ExpressionAssigned = true
	result, typeOfError := lowering.typeOf(node)
	if typeOfError != nil {
		return nil, typeOfError
	}
	var value ir.Expression = ir.Read{
		Local:   local,
		Of:      lowering.result.Locals[local].Type,
		Checked: lowering.checked(local),
	}
	if origin := lowering.result.Locals[local].Placeholder; origin != "" && !lowering.placeholderAllowsUnset(node) {
		value = ir.PlaceholderUse{
			Value:  value,
			Origin: origin,
			Use:    "assignment result",
			Path:   sourceExpression(node),
			Where:  lowering.program.Where(node),
			Of:     result,
		}
	}
	if lowering.unsetLets[local] &&
		value.Type() == ir.Union &&
		lowering.nullableObjectUnion(lowering.unsetLetType(target)) {
		// The value just written may be null, which its slot holds apart from undefined.
		value = lowering.checkedNullableObject(node, value)
	} else if value.Type() == ir.Union && result != ir.Union {
		value = ir.Narrow{Value: value, To: result}
	} else {
		value = fit(value, result)
	}
	if value.Type() != result {
		return nil, lowering.notYet(node, "an assignment result with different storage")
	}
	return ir.Effects{Body: body, Result: value}, nil
}

// memberAssignmentValue lowers o.f = v used as a value, as tsc's sources write it (la = la.next ||
// (la.next = new LinkedArray(la)), lnIdx = la.pos = 1; revcomp, #4gxxhvf). The write is the statement
// form's, unchanged, so every rule a plain o.f = v meets (Rule C's holds, checked views, readonly and
// presence slots, a host member's write) judges it here too, and a target that form refuses stays refused.
// Its receiver and its value are each held in a local, in Node's order: the receiver, then the value, then
// the store, so a value that rebinds the receiver's name still stores into the object named first. The
// result reads the value's local back: the value is evaluated once, and a store is never read back, since
// a getter may not give it.
func (lowering *lowering) memberAssignmentValue(node, target *ast.Node) (ir.Expression, error) {
	body, assignmentError := lowering.assignment(node)
	if assignmentError != nil {
		return nil, assignmentError
	}
	if len(body) == 0 {
		return nil, lowering.notYet(target, "an assignment value to a member with no field store")
	}
	store, isStore := body[len(body)-1].(ir.SetProperty)
	if !isStore || store.Uninitialized || store.Unset || store.Define {
		// A private static, a super accessor or a foreign write stores through a call, and an entries
		// record's write defines its key (entriesRecordWrite, Define with Record), none of which this holds
		// the value of yet. A plain Record<K, V> write is an ordinary field store and lowers here. So does a
		// setter the statement form writes as a field store: finishAccessors turns that store into its
		// dispatcher call, which takes the two reads, so the result is still the value, never what a getter
		// gives back.
		return nil, lowering.notYet(target, "an assignment value to a member that isn't a plain field store")
	}
	result, typeOfError := lowering.typeOf(node)
	if typeOfError != nil {
		return nil, typeOfError
	}
	receiver := len(lowering.result.Locals)
	lowering.result.Locals = append(lowering.result.Locals, ir.Local{
		Name:               "assigned_receiver",
		Type:               store.Object.Type(),
		Function:           lowering.functionIndex,
		ExpressionAssigned: true,
	})
	held := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{
			Name:               "assigned",
			Type:               store.Value.Type(),
			Function:           lowering.functionIndex,
			ExpressionAssigned: true,
		},
	)
	statements := append(
		append([]ir.Statement{}, body[:len(body)-1]...),
		ir.Declare{Local: receiver, Value: store.Object},
		ir.Declare{Local: held, Value: store.Value},
	)
	store.Object = ir.Read{Local: receiver, Of: lowering.result.Locals[receiver].Type}
	store.Value = ir.Read{Local: held, Of: lowering.result.Locals[held].Type}
	statements = append(statements, store)
	var value ir.Expression = ir.Read{Local: held, Of: lowering.result.Locals[held].Type}
	if value.Type() == ir.Union && result != ir.Union {
		value = ir.Narrow{Value: value, To: result}
	} else {
		value = fit(value, result)
	}
	if value.Type() != result {
		return nil, lowering.notYet(node, "an assignment result with different storage")
	}
	return ir.Effects{Body: statements, Result: value}, nil
}
