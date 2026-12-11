package lower

import (
	"fmt"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// Only receiver-optional intrinsic join is supported here. Its arguments belong
// inside the present branch, and the receiver must be held before that branch.
// A guarded optional chain's join is plain: its guard holds the receiver.
func (lowering *lowering) isOptionalJoin(node *ast.Node) bool {
	// The callee as written: `(a?.join)(s)` calls what a?.join gives, and throws when a is missing
	// (optionalCallee, #492fbpd).
	callee := lowering.optionalCallee(node)
	if lowering.questionDot(node) || callee == nil {
		return false
	}
	access := callee.AsPropertyAccessExpression()
	if access.Name().Text() != "join" {
		return false
	}
	of, known := lowering.representation(lowering.checker.GetTypeAtLocation(access.Expression))
	return known && of == ir.Array && lowering.libraryMember(callee)
}

func (lowering *lowering) optionalJoin(node *ast.Node) (ir.Expression, error) {
	receiver := ast.SkipParentheses(node.AsCallExpression().Expression).AsPropertyAccessExpression().Expression
	value, _, arrayMethodError := lowering.arrayMethod(node, receiver, "join")
	if arrayMethodError != nil {
		return nil, arrayMethodError
	}
	join, isJoin := value.(ir.ArrayJoin)
	if !isJoin {
		// Invariant: arrayMethod lowers an array's join it doesn't refuse as an ir.ArrayJoin, and isOptionalJoin
		// admits only an array's join.
		panic(fmt.Sprintf("an optional join lowered to a %T", value))
	}
	function := -1
	if lowering.function != nil {
		function = lowering.functionIndex
	}
	local := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "optional_join_receiver", Type: ir.Array, Function: function, ExpressionAssigned: true},
	)
	read := ir.Read{Local: local, Of: ir.Array}
	array := join.Array
	join.Array = read
	return ir.Effects{Body: []ir.Statement{ir.Declare{Local: local, Value: array}}, Result: ir.Conditional{
		Condition: ir.Truthy{Value: read}, WhenTrue: join, WhenNot: ir.Undefined{}, Of: ir.String,
	}}, nil
}
