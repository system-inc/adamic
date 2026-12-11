package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// optionalAssignmentValue judges every handle that holds an assignment's result against
// its receiving slot (#7n03qzg). A chain's innermost handle can write through the result
// even when its outermost handle declares exactly the receiving type.
func (lowering *lowering) optionalAssignmentValue(node *ast.Node, target *checker.Type) *optionalWidening {
	if target == nil {
		return nil
	}
	if lowering.assignmentIntoWrittenVoid(node, target) {
		// Its value has no reader, so it's judged as a plain assignment: the right side at its own site,
		// against its target's slot.
		return nil
	}
	value := node
	for value.Kind == ast.KindBinaryExpression && value.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
		value = ast.SkipParentheses(value.AsBinaryExpression().Right)
	}
	assigned := lowering.checker.GetTypeAtLocation(value)
	// Any and unknown do not prove absence, even when non-nullable keeps their identity.
	nonnull := assigned.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) == 0 &&
		lowering.checker.GetNonNullableType(assigned) == assigned
	judgeValue := false
	for assignment := node; assignment.Kind == ast.KindBinaryExpression &&
		assignment.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken; assignment = ast.SkipParentheses(
		assignment.AsBinaryExpression().Right,
	) {
		left := ast.SkipParentheses(assignment.AsBinaryExpression().Left)
		if left.Kind == ast.KindObjectLiteralExpression || left.Kind == ast.KindArrayLiteralExpression {
			return &optionalWidening{
				handle: lowering.notYet(assignment, "an assignment to a destructuring pattern used as a value"),
			}
		}
		source := lowering.assignmentWriteType(left)
		if lowering.assignmentEvolvingLet(left, source) {
			// An evolving let has no fixed declared handle. GetTypeAtLocation(value)
			// gives the post-store value's RHS type; later flow writes are judged separately.
			if assigned.Flags()&checker.TypeFlagsAny != 0 {
				return &optionalWidening{handle: lowering.notYet(
					assignment,
					"an assignment used as a value without a known target write type",
				)}
			}
			judgeValue = true
			continue
		}
		if source == nil || source.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
			if !assignmentPrimitiveMembers(assigned) {
				return &optionalWidening{handle: lowering.notYet(
					assignment,
					"an assignment used as a value without a known target write type",
				)}
			}
			judgeValue = true
			continue
		}
		if nonnull {
			// The value just stored is neither null nor undefined, literal or not.
			source = lowering.checker.GetNonNullableType(source)
		}
		if assignmentPrimitiveMembers(source) {
			// Primitives are copied values. Reassigning their handle cannot change a field of the result.
			judgeValue = true
			continue
		}
		if found := lowering.optionalWidened(source, target, nil, map[[2]*checker.Type]bool{}); found != nil {
			return found
		}
		// The handle can declare a conflicting field, not just hide one. optionalWidened
		// skips nonassignable pairs, so keep the ordinary mutable relation here too.
		if found := lowering.widened(source, target, map[[2]*checker.Type]bool{}); found != nil {
			return &optionalWidening{handle: lowering.wideningRefusal(node, source, target, found)}
		}
		if !lowering.checker.IsTypeAssignableTo(source, target) {
			return &optionalWidening{
				handle: lowering.notYet(node, "an assignment used as a value whose target write type "+
					lowering.checker.TypeToString(source)+
					" cannot be read as "+
					lowering.checker.TypeToString(target)),
			}
		}
	}
	if judgeValue {
		return lowering.optionalValue(value, target)
	}
	return nil
}

// assignmentIntoWrittenVoid is whether an assignment's value lands only in a void result, where nothing
// reads it, so no later write through a handle can break a reader (Adamic on #dsfzs4y,
// Adamic.md#library.void-unobservable applied): tsc's `forEach(file => diagnostics = addRange(diagnostics, ...))`.
// Three conditions, each failing closed to #7n03qzg's judgment. The void is written: target is void, and the arrow's
// slot is one signature whose declared return is the `void` keyword, so `f<T>(cb: () => T): T` at T = void, which
// hands the value back, and a return of `void | undefined`, which can be read, don't count. The value
// can't hold a promise (Adamic.md#concurrency.hidden-promise): a right side that can, or an any or unknown one, keeps
// its stop. And nothing reads the value first: the assignment is the arrow's own expression body or a block body's
// return, never a chain's inner value, a comma's operand or a pattern.
func (lowering *lowering) assignmentIntoWrittenVoid(node *ast.Node, target *checker.Type) bool {
	if target.Flags() != checker.TypeFlagsVoid ||
		node.Kind != ast.KindBinaryExpression ||
		node.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsToken {
		return false
	}
	left, right := ast.SkipParentheses(
		node.AsBinaryExpression().Left,
	), ast.SkipParentheses(node.AsBinaryExpression().Right)
	if left.Kind == ast.KindObjectLiteralExpression || left.Kind == ast.KindArrayLiteralExpression {
		return false
	}
	if right.Kind == ast.KindBinaryExpression && right.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
		return false
	}
	assigned := lowering.checker.GetTypeAtLocation(right)
	if assigned.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 ||
		lowering.mayHoldPromise(assigned, 0) ||
		lowering.holdsPromiseInside(assigned, 0, map[*checker.Type]bool{}) {
		return false
	}
	site := node
	for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {
		site = site.Parent
	}
	arrow := site.Parent
	if arrow == nil {
		return false
	}
	if arrow.Kind == ast.KindReturnStatement {
		// The return's function is the first function-like ancestor, as relationSite finds it.
		for arrow != nil && !ast.IsFunctionLike(arrow) {
			arrow = arrow.Parent
		}
		if arrow == nil ||
			arrow.Kind != ast.KindArrowFunction ||
			arrow.Body() == nil ||
			arrow.Body().Kind != ast.KindBlock {
			return false
		}
	} else if arrow.Kind != ast.KindArrowFunction || arrow.Body() != site {
		return false
	}
	if arrow.Type() != nil {
		// A return type written on the arrow is its own slot, not the callback's.
		return false
	}
	slot := lowering.slotType(arrow)
	if slot == nil {
		return false
	}
	// An optional callback's slot holds undefined beside the one signature the arrow is seen through.
	signatures := lowering.checker.GetSignaturesOfType(lowering.withoutUndefined(slot), checker.SignatureKindCall)
	if len(signatures) != 1 || signatures[0].Declaration() == nil {
		return false
	}
	written := signatures[0].Declaration().Type()
	return written != nil && written.Kind == ast.KindVoidKeyword
}

// freshAssignmentHandles proves an assignment chain's value is a container made right there (a
// literal, or a copy freshValue names) whose only handles are the chain's targets, each declaring
// exactly what the value is seen as (#r11wppy, applying #7n03qzg). tsc types the literal in
// `(list || (list = [])).push(item)` or `lists[i] = list = []` as never[], which the slot would
// otherwise refuse though nothing else holds it. Every handle is judged, never only the outermost:
// in `v = (b = a = [])` a write through v lands where a reads. A pattern, a handle with no write
// type, or an any or unknown one (an evolving let's) proves nothing, and the caller judges as before.
func (lowering *lowering) freshAssignmentHandles(node *ast.Node, contextual *checker.Type) bool {
	value := node
	for value.Kind == ast.KindBinaryExpression && value.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
		value = ast.SkipParentheses(value.AsBinaryExpression().Right)
	}
	if value.Kind != ast.KindObjectLiteralExpression &&
		value.Kind != ast.KindArrayLiteralExpression &&
		!lowering.freshValue(value) {
		return false
	}
	definedContextual := lowering.withoutUndefined(contextual)
	for assignment := node; assignment.Kind == ast.KindBinaryExpression &&
		assignment.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken; assignment = ast.SkipParentheses(
		assignment.AsBinaryExpression().Right,
	) {
		left := ast.SkipParentheses(assignment.AsBinaryExpression().Left)
		if left.Kind == ast.KindObjectLiteralExpression || left.Kind == ast.KindArrayLiteralExpression {
			return false
		}
		handle := lowering.assignmentWriteType(left)
		if handle == nil || handle.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
			return false
		}
		// A handle declared T[] | undefined writes a T[].
		handle = lowering.withoutUndefined(handle)
		if lowering.widened(handle, definedContextual, map[[2]*checker.Type]bool{}) != nil ||
			!lowering.checker.IsTypeAssignableTo(handle, definedContextual) {
			return false
		}
	}
	return true
}

// assignmentPrimitiveMembers proves there is no object alias, including in a union.
// An intersection, object, non-primitive or opaque type is never taken as that proof.
func assignmentPrimitiveMembers(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range proven.Types() {
			if !assignmentPrimitiveMembers(member) {
				return false
			}
		}
		return true
	}
	return proven.Flags()&(checker.TypeFlagsPrimitive|checker.TypeFlagsNever) != 0
}

// Only a plain, unannotated let without an initializer has an evolving-any
// declared type. An annotation, initializer, property or other binding keeps its write type.
func (lowering *lowering) assignmentEvolvingLet(left *ast.Node, source *checker.Type) bool {
	if !ast.IsIdentifier(left) || source == nil || source.Flags()&checker.TypeFlagsAny == 0 {
		return false
	}
	symbol := lowering.symbol(left)
	if symbol == nil {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind == ast.KindVariableDeclaration &&
			declaration.Type() == nil &&
			declaration.Initializer() == nil &&
			declaration.Parent != nil &&
			declaration.Parent.Flags&ast.NodeFlagsLet != 0 {
			return true
		}
	}
	return false
}

// assignmentWriteType reads declared storage, never the flow-narrowed value of an
// identifier or a getter's read type. The checker reads an element on the left of =
// with AccessFlagsWriting, including array and record slots, so noUncheckedIndexedAccess
// adds no undefined there. Unresolved targets are not guessed from the right operand.
func (lowering *lowering) assignmentWriteType(left *ast.Node) *checker.Type {
	switch left.Kind {
	case ast.KindIdentifier, ast.KindPropertyAccessExpression:
		if symbol := lowering.symbol(left); symbol != nil {
			return checker.CheckerGetWriteTypeOfSymbol(lowering.checker, symbol)
		}
	case ast.KindElementAccessExpression:
		return lowering.checker.GetTypeAtLocation(left)
	}
	return nil
}

// Destructuring results have several distinct handles. Hold them before the ordinary
// invariant relation can give a different stop for their aggregate pattern type.
func (lowering *lowering) assignmentPatternValueGap(node *ast.Node) error {
	if node.Kind != ast.KindBinaryExpression || node.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsToken {
		return nil
	}
	left := ast.SkipParentheses(node.AsBinaryExpression().Left)
	if left.Kind != ast.KindObjectLiteralExpression && left.Kind != ast.KindArrayLiteralExpression {
		return nil
	}
	if viewSite(node) && lowering.slotType(node) != nil || lowering.impliedTarget(node) != nil {
		return lowering.notYet(node, "an assignment to a destructuring pattern used as a value")
	}
	return nil
}

func init() {
	refusalRules.register(3090, "assignmentPatternValueGap", (*lowering).assignmentPatternValueGap)
}
