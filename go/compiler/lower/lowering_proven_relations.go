package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// provenRelation holds satisfies and erased upcasts to the same writable-slot and nominal
// proofs as assignments. Contextual typing may build a fresh literal at the target type;
// values it contains are still checked at their own assignment sites by the refusal walk.
func (lowering *lowering) provenRelation(where, expression *ast.Node, target *checker.Type) error {
	source := lowering.checker.GetTypeAtLocation(expression)
	refuse := func(part, fix string) error {
		return &Refused{Where: lowering.program.Where(where), What: "an unproven relation from " +
			lowering.checker.TypeToString(source) +
			" to " +
			lowering.checker.TypeToString(target) +
			": " +
			part, Fix: fix}
	}
	if !lowering.checker.IsTypeAssignableTo(source, target) &&
		!lowering.checker.IsTypeAssignableTo(lowering.checker.GetWidenedType(source), target) {
		return refuse(
			"the source is not assignable to the target",
			"use a compatible type or narrow the value before using it",
		)
	}
	if found := lowering.freshOrWidened(expression, source, target); found != nil {
		// A write that can store a value hiding a field (#4ysqm2m) is the hazard the optional walk below
		// names by its field's path (element.count, pet.count), in the write direction it already walks for
		// a mutable container and field, so that word comes first. Where it doesn't name one, the widening
		// refuses as before.
		if found.hiding {
			if field := lowering.optionalRelationFailure(
				source,
				target,
				expression,
				map[[2]*checker.Type]bool{},
			); field != "" {
				return refuse(
					"optional field "+field+" has no proven compatible presence/type",
					"keep compatible optional fields in both views, or construct an object with explicitly compatible fields (adamic/no-optional-widening)",
				)
			}
		}
		return lowering.wideningRefusal(where, source, target, found)
	}
	if field := lowering.optionalRelationFailure(source, target, expression, map[[2]*checker.Type]bool{}); field != "" {
		return refuse(
			"optional field "+field+" has no proven compatible presence/type",
			"keep compatible optional fields in both views, or construct an object with explicitly compatible fields (adamic/no-optional-widening)",
		)
	}
	if mismatch := lowering.nominalMismatch(source, target, map[[2]*checker.Type]bool{}); mismatch != nil {
		return refuse(
			"nominal ancestry for "+lowering.checker.TypeToString(mismatch),
			"construct that class or a subclass; use an interface for structural values (adamic/nominal-class)",
		)
	}
	return nil
}

// Under #msn1j8r (Adamic.md#casts.untagged-interface-view), a checked view can take over this proof
// because every read through the view is checked, including hidden optional fields.
func (lowering *lowering) optionalOnlyRelationFailure(expression *ast.Node, target *checker.Type) bool {
	source := lowering.checker.GetTypeAtLocation(expression)
	return (lowering.checker.IsTypeAssignableTo(source, target) ||
		lowering.checker.IsTypeAssignableTo(lowering.checker.GetWidenedType(source), target)) &&
		lowering.freshOrWidened(expression, source, target) == nil &&
		lowering.optionalRelationFailure(source, target, expression, map[[2]*checker.Type]bool{}) != "" &&
		lowering.nominalMismatch(source, target, map[[2]*checker.Type]bool{}) == nil
}

// Optional fields absent from a structural view may exist with an unrelated type at runtime.
// Follow containers, callback arguments/results and nested fields, as the other relation walks do.
// Mutates: seen holds the pairs on the walk's path, each marked going in and deleted coming out, so the caller's
// set comes back as it went in.
func (lowering *lowering) optionalRelationFailure(
	from, to *checker.Type,
	origin *ast.Node,
	seen map[[2]*checker.Type]bool,
) string {
	if from == nil || to == nil || from == to || seen[[2]*checker.Type{from, to}] {
		return ""
	}
	seen[[2]*checker.Type{from, to}] = true
	defer delete(seen, [2]*checker.Type{from, to})
	bare := origin
	if origin != nil {
		bare = ast.SkipParentheses(origin)
	}
	exact := bare != nil && bare.Kind == ast.KindObjectLiteralExpression
	if exact {
		for _, property := range bare.AsObjectLiteralExpression().Properties.Nodes {
			if property.Kind == ast.KindSpreadAssignment {
				exact = false
			}
		}
	}
	if from.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range from.Types() {
			if field := lowering.optionalRelationFailure(member, to, bare, seen); field != "" {
				return field
			}
		}
		return ""
	}
	if to.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range to.Types() {
			if lowering.checker.IsTypeAssignableTo(from, member) {
				if field := lowering.optionalRelationFailure(from, member, bare, seen); field != "" {
					return field
				}
			}
		}
		return ""
	}
	if from.Flags()&checker.TypeFlagsTypeParameter != 0 {
		return lowering.optionalRelationFailure(lowering.checker.GetBaseConstraintOfType(from), to, nil, seen)
	}
	if !lowering.structured(from) || !lowering.structured(to) {
		return ""
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(from, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(to, checker.SignatureKindCall)
	if len(fromSignatures) > 0 && len(toSignatures) > 0 {
		parameters := toSignatures[0].Parameters()
		if lowering.censusNeverRestSignature(toSignatures[0]) {
			parameters = nil
		}
		for index, parameter := range parameters {
			if index >= len(fromSignatures[0].Parameters()) {
				break
			}
			if field := lowering.optionalRelationFailure(
				lowering.checker.GetTypeOfSymbol(parameter),
				lowering.checker.GetTypeOfSymbol(fromSignatures[0].Parameters()[index]),
				nil,
				seen,
			); field != "" {
				return "parameter." + field
			}
		}
		return lowering.optionalRelationFailure(
			lowering.checker.GetReturnTypeOfSignature(fromSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(toSignatures[0]),
			nil,
			seen,
		)
	}
	// Class type arguments are invariant even when the class only exposes readonly fields.
	if isClassInstance(to) {
		if declaration := lowering.classNodeFor(to); declaration != nil {
			if actual := lowering.classView(from, declaration); actual != nil {
				fromArguments, toArguments := lowering.checker.GetTypeArguments(
					actual,
				), lowering.checker.GetTypeArguments(to)
				for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
					if field := lowering.optionalRelationFailure(
						fromArguments[index],
						toArguments[index],
						nil,
						seen,
					); field != "" {
						return "type argument." + field
					}
					if field := lowering.optionalRelationFailure(
						toArguments[index],
						fromArguments[index],
						nil,
						seen,
					); field != "" {
						return "type argument." + field
					}
				}
			}
		}
	}
	fresh := exact || (bare != nil && (bare.Kind == ast.KindArrayLiteralExpression || lowering.freshValue(bare)))
	for _, target := range lowering.containers(to) {
		for _, source := range lowering.containers(from) {
			if !lowering.sameContainer(source, target) {
				continue
			}
			fromArguments, toArguments := lowering.checker.GetTypeArguments(
				source,
			), lowering.checker.GetTypeArguments(target)
			if bare != nil &&
				bare.Kind == ast.KindArrayLiteralExpression &&
				len(toArguments) == 1 &&
				!checker.IsTupleType(target) {
				for _, element := range bare.AsArrayLiteralExpression().Elements.Nodes {
					if element.Kind == ast.KindSpreadElement {
						if field := lowering.optionalRelationFailure(
							lowering.checker.GetTypeAtLocation(element.AsSpreadElement().Expression),
							target,
							nil,
							seen,
						); field != "" {
							return field
						}
					} else if field := lowering.optionalRelationFailure(
						lowering.checker.GetTypeAtLocation(element),
						toArguments[0],
						element,
						seen,
					); field != "" {
						return "element." + field
					}
				}
				continue
			}
			if checker.IsTupleType(source) && !checker.IsTupleType(target) && len(toArguments) == 1 {
				elements := make([]*checker.Type, len(fromArguments))
				for index := range elements {
					elements[index] = toArguments[0]
				}
				toArguments = elements
			}
			mutable := !fresh &&
				!lowering.isLibraryType(target, "ReadonlyArray", "ReadonlyMap", "ReadonlySet") &&
				!(checker.IsTupleType(target) && target.TargetTupleType().IsReadonly())
			for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
				if field := lowering.optionalRelationFailure(
					fromArguments[index],
					toArguments[index],
					nil,
					seen,
				); field != "" {
					return "element." + field
				}
				if mutable {
					if field := lowering.optionalRelationFailure(
						toArguments[index],
						fromArguments[index],
						nil,
						seen,
					); field != "" {
						return "element." + field
					}
				}
			}
		}
	}
	if len(lowering.containers(to)) > 0 {
		return ""
	}
	for _, property := range lowering.checker.GetPropertiesOfType(to) {
		inside := lowering.checker.GetPropertyOfType(from, property.Name())
		if inside == nil {
			if property.Flags()&ast.SymbolFlagsOptional != 0 && !exact {
				return property.Name()
			}
			continue
		}
		if field := lowering.optionalRelationFailure(
			lowering.checker.GetTypeOfSymbol(inside),
			lowering.checker.GetTypeOfSymbol(property),
			relationFieldExpression(bare, property.Name()),
			seen,
		); field != "" {
			return property.Name() + "." + field
		}
		if !fresh &&
			!lowering.checker.IsReadonlySymbol(property) &&
			property.Flags()&ast.SymbolFlagsMethod == 0 &&
			inside.Flags()&ast.SymbolFlagsMethod == 0 {
			if field := lowering.optionalRelationFailure(
				lowering.checker.GetTypeOfSymbol(property),
				lowering.checker.GetTypeOfSymbol(inside),
				nil,
				seen,
			); field != "" {
				return property.Name() + "." + field
			}
		}
	}
	return ""
}

// An explicitly written field may itself be an exact literal. Shorthands and spread fields
// remain structural views, whose runtime fields their types may hide.
func relationFieldExpression(origin *ast.Node, name string) *ast.Node {
	if origin == nil || origin.Kind != ast.KindObjectLiteralExpression {
		return nil
	}
	for _, property := range origin.AsObjectLiteralExpression().Properties.Nodes {
		if property.Kind == ast.KindPropertyAssignment &&
			property.Name().Kind != ast.KindComputedPropertyName &&
			property.Name().Text() == name {
			return property.AsPropertyAssignment().Initializer
		}
	}
	return nil
}
