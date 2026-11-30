package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// A parameter receives only the tags of its direct arguments when neither its
// binding nor the tag itself can change. Proofs for individual arguments are
// the same ones a local write could spend. The union here gives no fact about
// the value's layout, which the existing named-write judgment still checks.
func (l *lowering) kindUnionParameterTags(receiver *ast.Node, own map[*checker.Type]bool, proof *kindUnion) map[*checker.Type]bool {
	if receiver.Kind != ast.KindIdentifier || proof.tagType == nil {
		return nil
	}
	binding := l.valueSymbol(receiver)
	if binding == nil || binding.ValueDeclaration == nil || binding.ValueDeclaration.Kind != ast.KindParameter ||
		!l.kindUnionFixedBinding(binding) {
		return nil
	}
	param := binding.ValueDeclaration
	owner := param.Parent
	if owner.Kind != ast.KindFunctionDeclaration || owner.Name() == nil || owner.Body() == nil ||
		param.Initializer() != nil || param.AsParameterDeclaration().DotDotDotToken != nil ||
		tagFixedHasOutsideCallers(owner) {
		return nil
	}

	reach := l.fixedTagIndex().scanner.reach
	if reach.escaped[owner] || len(reach.calls[owner]) == 0 || len(reach.dynamic) != 0 {
		return nil
	}
	position := 0
	for _, candidate := range owner.Parameters() {
		if candidate == param {
			break
		}
		if candidate.Name().Text() != "this" {
			position++
		}
	}
	literals := map[*checker.Type]bool{}
	for _, call := range reach.calls[owner] {
		args := call.Arguments()
		if position >= len(args) {
			return nil
		}
		for _, arg := range args[:position+1] {
			if arg.Kind == ast.KindSpreadElement {
				return nil
			}
		}
		arg := ast.SkipParentheses(args[position])
		held := l.checker.GetNonNullableType(l.concrete(l.checker.GetTypeAtLocation(arg)))
		if !l.kindUnionArgumentHolds(arg, held, proof.field) {
			return nil
		}
		for _, member := range castMembers(held) {
			literal := l.fieldLiteral(member, proof.field)
			if literal == nil || !own[literal] {
				return nil
			}
			literals[literal] = true
		}
	}
	if len(literals) == 0 || !l.tagFixed(proof.field, proof.tagType) {
		return nil
	}
	return literals
}

func (l *lowering) kindUnionArgumentHolds(arg *ast.Node, held *checker.Type, field string) bool {
	if arg.Kind != ast.KindAsExpression {
		return l.kindUnionReceiverHolds(arg, held, field)
	}
	operand := ast.SkipParentheses(arg.Expression())
	source := l.concrete(l.checker.GetTypeAtLocation(operand))
	proven, err := l.kindUnionCast(arg, source, held)
	if proven != nil && err == nil && proven.field == field {
		return true
	}
	return identicalTypes(l.checker, l.checker.GetNonNullableType(source), held) && l.kindUnionReceiverHolds(operand, held, field)
}
