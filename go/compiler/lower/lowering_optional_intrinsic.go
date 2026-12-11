package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// Receiver-optional library methods keep the receiver once and evaluate the call
// (including its arguments) only when it is present. Optional function calls need a
// different guard and `ABI`, and a chain that continues past the call is
// optionalChain's (lowering_optional_chain.go).
func (lowering *lowering) optionalIntrinsic(node *ast.Node) (ir.Expression, bool, error) {
	if lowering.questionDot(node) {
		return nil, false, nil
	}
	// `(x?.m)()` with m a library method calls what the chain gives, undefined when x is, and throws. The
	// binders below don't take it (optionalCallee), and declining isn't enough: the general road lowers a
	// library method's call with its receiver read as present, which natively dereferences the missing
	// receiver (J-nhq8bve, a string, a Map and an array). So it stops here (#492fbpd). A program method
	// keeps the general road, which calls what the chain gives (grouped_call.a, #cdpxjmb). The stop comes
	// before the spread and continuing returns below, since those decline to the same general road:
	// `(x?.push)(...more)` and `(x?.join)(",").length` dereferenced the missing receiver natively too
	// (J-g1zw2ta).
	if parenthesizedOptionalCallee(node) {
		inner := ast.SkipParentheses(node.AsCallExpression().Expression)
		if inner.Kind == ast.KindPropertyAccessExpression &&
			(lowering.libraryMember(inner) || lowering.nodeFileSystemEntryMethod(inner)) {
			return nil, true, lowering.notYet(
				node,
				"a call of a parenthesized optional chain, whose parentheses end the chain",
			)
		}
	}
	if optionalIntrinsicContinues(node) {
		return nil, false, nil
	}
	// The callee as written: `(x?.m)()` isn't x?.m(), since the parentheses end the chain (optionalCallee).
	callee := lowering.optionalCallee(node)
	spread := hasSpread(node)
	// Rulings.md:212, family 92: only the library array insertions already pack
	// spread arguments. Keep that packing inside the guard's present branch.
	// The gate sits after #492fbpd's stop, as Compiler ruled (0aecda65), and reads optionalCallee's
	// callee, so a parenthesized callee has already stopped with that stop's words and is never admitted.
	if spread && (callee == nil ||
		(callee.Name().Text() != "push" && callee.Name().Text() != "unshift") ||
		!lowering.libraryMember(callee) ||
		!lowering.isArrayType(lowering.checker.GetNonNullableType(
			lowering.concrete(lowering.checker.GetTypeAtLocation(callee.Expression())),
		))) {
		return nil, false, nil
	}
	// join already owns its receiver guard and effect-local lifetime.
	if lowering.isOptionalJoin(node) {
		return nil, false, nil
	}
	if value, handled, optionalMapGetError := lowering.optionalMapGet(node); handled {
		return value, true, optionalMapGetError
	}
	if callee == nil || (!lowering.libraryMember(callee) && !lowering.nodeFileSystemEntryMethod(callee)) {
		return nil, false, nil
	}
	access := callee.AsPropertyAccessExpression()
	receiver, receiverError := lowering.expression(access.Expression)
	if receiverError != nil {
		return nil, true, receiverError
	}
	function := -1
	if lowering.function != nil {
		function = lowering.functionIndex
	}
	local := len(lowering.result.Locals)
	read := ir.Read{Local: local, Of: receiver.Type()}
	bound := ir.Expression(read)
	if spread && receiver.Type() == ir.Union {
		// The type check above leaves only the array after the nullish test.
		bound = ir.Narrow{Value: read, To: ir.Array}
	}
	lowering.result.Locals = append(lowering.result.Locals, ir.Local{
		Name:               "optional_intrinsic_receiver",
		Type:               receiver.Type(),
		Function:           function,
		ExpressionAssigned: true,
	})
	lowered, known, uses, loweredError := func() (ir.Expression, bool, int, error) {
		previousCall, previousBinding := lowering.optionalReceiverCall, lowering.optionalReceiverBinding
		lowering.optionalReceiverCall = node
		lowering.optionalReceiverBinding = optionalReceiverBinding{call: node, receiver: access.Expression, read: bound}
		defer func() {
			lowering.optionalReceiverCall, lowering.optionalReceiverBinding = previousCall, previousBinding
		}()
		value, known, builtinError := lowering.builtin(node)
		return value, known, lowering.optionalReceiverBinding.uses, builtinError
	}()
	if !known || loweredError != nil {
		return nil, known, loweredError
	}
	if !receiver.Type().IsReference() {
		return nil, true, lowering.notYet(node, "an optional intrinsic without a reference receiver")
	}
	if uses == 0 {
		return nil, true, lowering.notYet(node, "an optional intrinsic whose receiver is not an explicit operand")
	}
	if uses > 1 {
		return nil, true, lowering.notYet(node, "an optional intrinsic that reads its receiver more than once")
	}
	body := []ir.Statement{ir.Declare{Local: local, Value: receiver}}
	present := ir.Unary{
		Operator: ir.Not,
		Operand:  ir.Binary{Operator: ir.Or, Left: ir.IsUndefined{Value: read}, Right: ir.IsNull{Value: read}},
	}
	if lowered.Type() == 0 {
		body = append(body, ir.If{Condition: present, Then: []ir.Statement{ir.Evaluate{Value: lowered}}})
		return ir.Effects{Body: body, Result: ir.Undefined{}}, true, nil
	}
	of, typeOfError := lowering.typeOf(node)
	if typeOfError != nil {
		return nil, true, typeOfError
	}
	// The receiver is tested whatever its type says, since a record's value read can be missing
	// where the type holds none (a.r["k"]?.push(a)). So a number or a boolean result is held as a
	// maybe even where TypeScript types the call without undefined, and reads undefined there as
	// Node's does; held as the scalar, the absent arm would be undefined in a double (#qgthc6g).
	of = ir.Maybe(of)
	return ir.Effects{Body: body, Result: ir.Conditional{
		Condition: present,
		WhenTrue:  fit(lowered, of), WhenNot: fit(ir.Undefined{}, of), Of: of,
	}}, true, nil
}

// This binding belongs to one call. Snapshots copy its counter by value, and a
// nested optional call restores the enclosing binding when its builtin returns.
type optionalReceiverBinding struct {
	call, receiver *ast.Node
	read           ir.Expression
	uses           int
}

// A non-null assertion stays in the chain, while parentheses end it. A new
// optional access has its own guard and can read this call's undefined result.
func optionalIntrinsicContinues(node *ast.Node) bool {
	asserted := node
	for asserted.Parent != nil && asserted.Parent.Kind == ast.KindNonNullExpression {
		asserted = asserted.Parent
	}
	parent := asserted.Parent
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindPropertyAccessExpression:
		access := parent.AsPropertyAccessExpression()
		return access.Expression == asserted && access.QuestionDotToken == nil
	case ast.KindElementAccessExpression:
		access := parent.AsElementAccessExpression()
		return access.Expression == asserted && access.QuestionDotToken == nil
	case ast.KindCallExpression:
		call := parent.AsCallExpression()
		return call.Expression == asserted && call.QuestionDotToken == nil
	}
	return false
}

// A guarded builtin sees the same generic receiver type as its plain call after
// narrowing, a guarded optional chain's steps included (optionalChainOperandType).
// Other type queries retain the checker's original nullish members.
func (lowering *lowering) intrinsicReceiverType(node *ast.Node) *checker.Type {
	proven := lowering.optionalChainOperandType(node)
	if call := lowering.optionalReceiverCall; call != nil {
		callee := ast.SkipParentheses(call.AsCallExpression().Expression)
		if callee.Kind == ast.KindPropertyAccessExpression && callee.AsPropertyAccessExpression().Expression == node {
			return lowering.checker.GetNonNullableType(proven)
		}
	}
	return proven
}
