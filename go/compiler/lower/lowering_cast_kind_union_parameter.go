package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// A parameter receives only the tags of its direct arguments when neither its
// binding nor the tag itself can change. Proofs for individual arguments are
// the same ones a local write could spend. The union here gives no fact about
// the value's layout, which the existing named-write judgment still checks.
//
// kindUnionParameterTags is those tags, or nil where any premise fails (#db79g62, engine 1's A): the receiver is a
// parameter its function never assigns, with no default and no spread; the function is a declaration, never used as a
// value, with no caller outside the program; every call passes the argument, and each argument is held to its tags
// (kindUnionArgumentHolds), every one among own; and the tag is fixed (tagFixed).
func (lowering *lowering) kindUnionParameterTags(
	receiver *ast.Node,
	own map[*checker.Type]bool,
	proof *kindUnion,
) map[*checker.Type]bool {
	if receiver.Kind != ast.KindIdentifier || proof.tagType == nil {
		return nil
	}
	binding := lowering.valueSymbol(receiver)
	if binding == nil ||
		binding.ValueDeclaration() == nil ||
		binding.ValueDeclaration().Kind != ast.KindParameter ||
		!lowering.kindUnionFixedBinding(binding) {
		return nil
	}
	parameter := binding.ValueDeclaration()
	owner := parameter.Parent
	if owner.Kind != ast.KindFunctionDeclaration ||
		owner.Name() == nil ||
		owner.Body() == nil ||
		parameter.Initializer() != nil ||
		parameter.AsParameterDeclaration().DotDotDotToken != nil ||
		tagFixedHasOutsideCallers(owner) {
		return nil
	}

	reach := lowering.fixedTagIndex().scan.reach
	if reach.escaped[owner] || len(reach.calls[owner]) == 0 || len(reach.dynamic) != 0 {
		return nil
	}
	position := 0
	for _, candidate := range owner.Parameters() {
		if candidate == parameter {
			break
		}
		if !ast.IsThisParameter(candidate) {
			position++
		}
	}
	literals := map[*checker.Type]bool{}
	for _, call := range reach.calls[owner] {
		arguments := call.Arguments()
		if position >= len(arguments) {
			return nil
		}
		for _, argument := range arguments[:position+1] {
			if argument.Kind == ast.KindSpreadElement {
				return nil
			}
		}
		argument := ast.SkipParentheses(arguments[position])
		held := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(argument)))
		if !lowering.kindUnionArgumentHolds(argument, held, proof.field) {
			return nil
		}
		for _, member := range castMembers(held) {
			literal := lowering.fieldLiteral(member, proof.field)
			if literal == nil || !own[literal] {
				return nil
			}
			literals[literal] = true
		}
	}
	if len(literals) == 0 || !lowering.tagFixed(proof.field, proof.tagType) {
		return nil
	}
	return literals
}

// kindUnionArgumentHolds is whether argument holds only the tags of held: a cast on the kind-union road, which tests
// them at run time, or a value already held to them (kindUnionReceiverHolds). The cast is asked of
// kindUnionExpressionCast, never of kindUnionCast alone, which answers for a union source even where castProof takes
// another road and no tag is tested.
func (lowering *lowering) kindUnionArgumentHolds(argument *ast.Node, held *checker.Type, field string) bool {
	if argument.Kind != ast.KindAsExpression {
		return lowering.kindUnionReceiverHolds(argument, held, field)
	}
	if cast := lowering.kindUnionExpressionCast(argument); cast != nil && cast.field == field {
		return true
	}
	operand := ast.SkipParentheses(argument.Expression())
	source := lowering.concrete(lowering.checker.GetTypeAtLocation(operand))
	return identicalTypes(lowering.checker, lowering.checker.GetNonNullableType(source), held) &&
		lowering.kindUnionReceiverHolds(operand, held, field)
}
