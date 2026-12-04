package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// kindUnionReceiverWalk walks the checker's flow back from a write's receiver to where its binding takes its own
// type: the const's declaration, or the start of the function the binding belongs to. A closure takes the narrowing
// of a binding declared outside it from where it's made, as the checker does. Every path must end there narrowed by
// a tag test, or at a kind-checked cast's own result (cast), and every step on it that narrows the receiver must be
// a tag test (tagTest, switchTest) or one that drops only undefined and null without a call. Anything else fails the
// walk: a predicate's call, either side, an assertion's, an `in`, a typeof, an aliased condition, a flow node it
// doesn't know.
type kindUnionReceiverWalk struct {
	lowering    *lowering
	reference   *ast.Node
	declaration *ast.Node
	declared    *checker.Type
	field       string
	cast        bool
	seen        map[kindUnionReceiverStep]bool
}

func (walk *kindUnionReceiverWalk) visit(from *ast.FlowNode, narrowedFrom bool) bool {
	flow := from
	narrowed := narrowedFrom
	for flow != nil {
		at := kindUnionReceiverStep{flow: flow, narrowed: narrowed}
		if walk.seen[at] {
			return true
		}
		walk.seen[at] = true
		switch {
		case flow.Flags&ast.FlowFlagsUnreachable != 0:
			return true
		case flow.Flags&ast.FlowFlagsStart != 0:
			if container := flow.Node; container != nil && !kindUnionDeclaredIn(walk.declaration, container) {
				if outer := container.FlowNodeData(); outer != nil && outer.FlowNode != nil {
					flow = outer.FlowNode
					continue
				}
			}
			return narrowed || walk.cast
		case flow.Flags&ast.FlowFlagsAssignment != 0:
			if flow.Node == walk.declaration {
				return narrowed || walk.cast
			}
			// A const or a never-assigned parameter has no other assignment; meeting one is a binding misread.
			if predicateMatchingReference(walk.lowering.checker, walk.reference, flow.Node) {
				return false
			}
			flow = flow.Antecedent
		case flow.Flags&ast.FlowFlagsCondition != 0:
			condition := ast.SkipParentheses(flow.Node)
			for condition.Kind == ast.KindPrefixUnaryExpression &&
				condition.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {
				condition = ast.SkipParentheses(condition.AsPrefixUnaryExpression().Operand)
			}
			// A call's condition never stands on the path, a predicate's or a boolean's, even one that narrows
			// nothing: the ruling says no predicate between, and a call is never asked whether it was one. A
			// cast's own result seen whole is trusted without a walk (kindUnionReceiverTested), so binder.ts's
			// `isNarrowableReference(expr)` before its write meets no walk.
			if condition.Kind == ast.KindCallExpression {
				return false
			}
			narrows, trusted := walk.step(flow, walk.tagTest(condition), true)
			if !trusted {
				return false
			}
			narrowed = narrowed || narrows
			flow = flow.Antecedent
		case flow.Flags&ast.FlowFlagsSwitchClause != 0:
			narrows, trusted := walk.step(
				flow,
				walk.switchTest(flow.Node.AsFlowSwitchClauseData().SwitchStatement),
				false,
			)
			if !trusted {
				return false
			}
			narrowed = narrowed || narrows
			flow = flow.Antecedent
		case flow.Flags&(ast.FlowFlagsCall|ast.FlowFlagsArrayMutation) != 0:
			// A call that narrows the receiver is an assertion's, never trusted; one that doesn't is passed.
			if _, trusted := walk.step(flow, false, false); !trusted {
				return false
			}
			flow = flow.Antecedent
		case flow.Flags&ast.FlowFlagsReduceLabel != 0:
			// Its target's antecedents are walked whole where the label is reached.
			flow = flow.Antecedent
		case flow.Flags&ast.FlowFlagsLabel != 0:
			for list := flow.Antecedents; list != nil; list = list.Next {
				if !walk.visit(list.Flow, narrowed) {
					return false
				}
			}
			return true
		default:
			return false
		}
	}
	return false
}

// step judges one flow node that may narrow the receiver: narrows says a tag test narrowed it there, and trusted says
// the node may stand on the path. A node leaving the receiver's type as it found it stands. One narrowing it stands
// where tag says it's a tag test whose incoming union can't lie (enumTagHazardOf, as the enum tag walk asks it), or
// where nullish allows a step dropping only undefined and null.
func (walk *kindUnionReceiverWalk) step(flow *ast.FlowNode, tag, nullish bool) (narrows, trusted bool) {
	before := predicateFlowType(
		walk.lowering.checker,
		walk.reference,
		walk.declared,
		walk.declared,
		nil,
		flow.Antecedent,
	)
	after := predicateFlowType(walk.lowering.checker, walk.reference, walk.declared, walk.declared, nil, flow)
	switch {
	case checker.Checker_isTypeIdenticalTo(walk.lowering.checker, after, before):
		return false, true
	case tag:
		return true, walk.lowering.enumTagHazardOf(before, walk.field) == enumTagNoHazard
	case nullish:
		return false, checker.Checker_isTypeIdenticalTo(
			walk.lowering.checker,
			after,
			walk.lowering.checker.GetNonNullableType(before),
		)
	}
	return false, false
}

// tagTest is whether condition compares the receiver's field with a literal, `x.kind !== "c"` or `===`, either way
// round. A comparison with anything but a literal could be with a value whose own narrowing is stale.
func (walk *kindUnionReceiverWalk) tagTest(condition *ast.Node) bool {
	if condition.Kind != ast.KindBinaryExpression {
		return false
	}
	binary := condition.AsBinaryExpression()
	if operator := binary.OperatorToken.Kind; operator != ast.KindEqualsEqualsEqualsToken &&
		operator != ast.KindExclamationEqualsEqualsToken {
		return false
	}
	return walk.fieldRead(binary.Left) && walk.lowering.kindUnionLiteral(binary.Right) ||
		walk.fieldRead(binary.Right) && walk.lowering.kindUnionLiteral(binary.Left)
}

// switchTest is whether statement switches on the receiver's field with a literal in every case, so each clause
// narrows by a tag test.
func (walk *kindUnionReceiverWalk) switchTest(statement *ast.Node) bool {
	switched := statement.AsSwitchStatement()
	if !walk.fieldRead(switched.Expression) {
		return false
	}
	for _, clause := range switched.CaseBlock.AsCaseBlock().Clauses.Nodes {
		if clause.Kind != ast.KindDefaultClause &&
			!walk.lowering.kindUnionLiteral(clause.AsCaseOrDefaultClause().Expression) {
			return false
		}
	}
	return true
}

// fieldRead is whether node reads the walk's field directly off the receiver, as the enum tag walk reads a field: no
// optional chain, and no accessor on any member.
func (walk *kindUnionReceiverWalk) fieldRead(node *ast.Node) bool {
	return (&enumTagWalk{lowering: walk.lowering, reference: walk.reference}).fieldRead(node) == walk.field
}
