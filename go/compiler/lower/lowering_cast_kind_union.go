package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// kindUnion is a cast from an open-kind interface to a union of kinded interfaces (tsc's `node as
// PropertyAccessExpression | ElementAccessExpression` of a Node, whose kind is the open SyntaxKind): the
// tag interface downcast Adamic ruled on Nov 3 (#b5w3ycg slice 4). The cast tests the tag against exactly
// the target members' literals, and every later read through the result is checked by each member's own
// view, since the tag proves the kind, not the layout. Two members may share a literal (a
// MethodDeclaration and a PrivateIdentifierMethodDeclaration): the tag passes either, and a field the
// value's own layout lacks stops at its read through the view.
type kindUnion struct {
	field   string
	members []*checker.Type
	// literals are the tag's allowed values, each once, in the members' order.
	literals []*checker.Type
	// tagType is every value the source's tag field can be declared over, an enum member widened to its enum, so
	// tagFixed counts a write to any member of the enum, not only the cast's own.
	tagType *checker.Type
}

// kindUnionCast is the judgment castProof makes of a plain interface or a union of plain object
// sources cast to a union target. A union source must hold a literal on the tested field in every member. The target
// holds two or more members, each an object that isn't a class instance or an intersection of plain objects
// (viewableIntersection, tsc's `RequireOrImportCall = CallExpression & { expression: Identifier; ... }`, #sm4tzrn),
// each assignable to the source with no slot widened (against a union source, member by member with a readonly-only
// difference passed over, unionSourceWidened), and each holding one constant literal on the same tag field, a field the
// source declares, every literal of one runtime type. An intersection member is sound on the same two legs as an
// interface's: the tag proves the kind, and the member's view, which l.view builds from the checker's merged
// properties as a cast to the intersection alone builds it (intersectionViewTarget), checks each field the
// intersection refines where it's read, so a value of the right kind with the wrong layout stops at that read. Its
// tag is fieldLiteral's read of the merged property, a literal wherever the checker's merge of the members'
// declarations is one (`1` alone, or `number & 1`). An intersection tsc reduces to never (two tags that can't
// meet), one holding a type parameter or any other member a view can't read field by field, and one whose merged
// field no value holds are declined, so the cast keeps castIntersectionMember's stop (unionTargetCause). The
// source's fields are tried in order, as interfaceCast tries them. In .a a test every source value passes is
// vacuous and refused, as interfaceCast refuses it. Nil and no error is a cast this judgment doesn't hold, which
// castProof refuses as before.
func (lowering *lowering) kindUnionCast(node *ast.Node, source, target *checker.Type) (*kindUnion, error) {
	unionSource := source.Flags()&checker.TypeFlagsUnion != 0
	if source.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsUnion) == 0 ||
		target.Flags()&checker.TypeFlagsUnion == 0 ||
		len(target.Types()) < 2 {
		return nil, nil
	}
	if from, known := lowering.representation(source); !known || from != ir.Object {
		return nil, nil
	}
	if unionSource {
		for _, member := range source.Types() {
			if !lowering.plainViewObject(member) {
				return nil, nil
			}
		}
	}
	members := target.Types()
	for _, member := range members {
		admitted := member.Flags()&checker.TypeFlagsObject != 0 && !isClassInstance(member)
		if member.Flags()&checker.TypeFlagsIntersection != 0 {
			ok, neverField := lowering.viewableIntersection(member)
			admitted = ok && neverField == nil
		}
		if !admitted {
			return nil, nil
		}
		if !lowering.checker.IsTypeAssignableTo(member, source) {
			return nil, nil
		}
		if unionSource {
			if lowering.unionSourceWidened(member, source) {
				return nil, nil
			}
		} else if lowering.widened(member, source, map[[2]*checker.Type]bool{}) != nil {
			return nil, nil
		}
	}
	var vacuous *Refused
	for _, property := range lowering.checker.GetPropertiesOfType(source) {
		cast := &kindUnion{field: property.Name(), members: members}
		var fieldType ir.Type
		valid := true
		if unionSource {
			for _, member := range source.Types() {
				tag := lowering.checker.GetPropertyOfType(member, cast.field)
				if tag == nil || accessorSymbol(tag) || tag.Flags()&ast.SymbolFlagsOptional != 0 {
					valid = false
					break
				}
				literal := lowering.fieldLiteral(member, cast.field)
				if literal == nil || lowering.tagHoldsAnyNumber(literal) {
					valid = false
					break
				}
			}
			if !valid {
				continue
			}
		}
		for _, member := range members {
			literal := lowering.fieldLiteral(member, cast.field)
			if literal == nil {
				valid = false
				break
			}
			_, of, constant := lowering.literalConstant(literal)
			if !constant || (fieldType != 0 && fieldType != of) {
				valid = false
				break
			}
			fieldType = of
			seen := false
			for _, previous := range cast.literals {
				seen = seen || previous == literal
			}
			if !seen {
				cast.literals = append(cast.literals, literal)
			}
		}
		if !valid {
			continue
		}
		if !lowering.checkedAssertionSource(node) &&
			lowering.withinLiterals(lowering.checker.GetTypeOfSymbol(property), cast.literals) {
			if vacuous == nil {
				vacuous = &Refused{
					Where: lowering.program.Where(node),
					What: "a downcast to " +
						lowering.checker.TypeToString(target) +
						" whose tag test is vacuous: every " +
						lowering.checker.TypeToString(source) +
						"'s " +
						cast.field +
						" is one of the target's",
					Fix: "give each of " +
						lowering.checker.TypeToString(target) +
						" a tag of its own in a discriminated union, or build the value as one so the compiler can prove it",
				}
			}
			continue
		}
		// A union source's property type is the union of its members' literals, so both kinds of source are
		// widened to the base enum alike.
		cast.tagType = checker.CheckerGetBaseTypeOfLiteralType(
			lowering.checker,
			lowering.checker.GetTypeOfSymbol(property),
		)
		return cast, nil
	}
	if vacuous != nil {
		return nil, vacuous
	}
	return nil, nil
}

// unionSourceWidened is widened for a union source's target member, judged against each source member it can be,
// as widened judges a union slot, but passing over a readonly-only difference: a source of Mutable<T>, which tsc's
// bindContainer casts (Mutable<HasContainerFlags>), drops each field's readonly and keeps its type, so a readonly
// field of the member seen as the source member's writable one of the same type writes nothing the member can't
// read. That's the only difference passed over. A writable source slot wider than the member's still refuses the
// cast, since the tag test proves which member a value is, never the width of its slots (Lower's must on
// #1h9rbbr: `A { kind: "a"; x: number | string } | B` cast to `A2 { kind: "a"; x: number } | B` traps at A2's x
// where Node reads the string, and the same cast from A alone is refused). A member no one source member takes is
// one tsc let in by decomposing the source, judged by no slot here, so it refuses too.
func (lowering *lowering) unionSourceWidened(member, source *checker.Type) bool {
	taken := false
	for _, held := range source.Types() {
		if !lowering.checker.IsTypeAssignableTo(member, held) {
			continue
		}
		taken = true
		if lowering.widenedPastReadonly(member, held) != nil {
			return true
		}
	}
	return !taken
}

// widenedPastReadonly is widened of from seen as to, two object types, but a top-level field from keeps readonly and
// to can write is judged as if from could write it too: the same field rule widenedProperties gives two writable
// fields, then the walk into the field's type. Any other widening, one inside a field's type included, is returned
// as widened finds it. Only a pair widened walks by its properties is lifted, never a record's index, a container's
// elements or a signature's parameters, which reach readonlyField through a walk of their own.
func (lowering *lowering) widenedPastReadonly(from, to *checker.Type) *widening {
	found := lowering.widened(from, to, map[[2]*checker.Type]bool{})
	byProperties := lowering.recordElement(to) == nil &&
		len(lowering.containers(to)) == 0 &&
		len(lowering.checker.GetSignaturesOfType(to, checker.SignatureKindCall)) == 0
	lifted := map[string]bool{}
	for found != nil && found.readonlyField != "" && byProperties && !lifted[found.readonlyField] {
		viewed, inside := lowering.checker.GetPropertyOfType(
			to,
			found.readonlyField,
		), lowering.checker.GetPropertyOfType(from, found.readonlyField)
		if viewed == nil ||
			inside == nil ||
			lowering.checker.IsReadonlySymbol(viewed) ||
			!lowering.checker.IsReadonlySymbol(inside) ||
			(viewed.Flags()|inside.Flags())&ast.SymbolFlagsMethod != 0 {
			return found
		}
		source, target := lowering.checker.GetTypeOfSymbol(inside), lowering.checker.GetTypeOfSymbol(viewed)
		if source != found.source || target != found.target {
			// The readonly field widened reported is one inside a field's type that shares a top-level name.
			return found
		}
		if !lowering.enumAssignable(target, source) || !lowering.checker.IsTypeAssignableTo(target, source) {
			return &widening{source: source, target: target}
		}
		if lowering.writeHidesField(target, source) {
			return lowering.hidingWrite(source, target, map[[2]*checker.Type]bool{})
		}
		if inner := lowering.widened(source, target, map[[2]*checker.Type]bool{}); inner != nil {
			return inner
		}
		lifted[found.readonlyField] = true
		found = lowering.widenedProperties(from, to, lifted, nil, false, map[[2]*checker.Type]bool{})
	}
	return found
}

// kindUnionValue lowers the cast kindUnionCast proved: the tag test over the target's literals, with the
// cast's own message, then each member's checked view over the same value, so a read through the result is
// checked wherever any member's view checks that field (checkedViewReceiverField's union walk). The union is
// never viewed whole: legacyView refuses every non-scalar field, which every tsc node has (lowering_predicates.go
// views a union target the same way, member by member). An intersection member's view is the one a cast to it
// alone makes, over the checker's merged properties.
func (lowering *lowering) kindUnionValue(
	node *ast.Node,
	value ir.Expression,
	source *checker.Type,
	proof *kindUnion,
	message string,
) (ir.Expression, error) {
	if value.Type() != ir.Object {
		return nil, lowering.notYet(
			node,
			"a checked kind cast from "+lowering.checker.TypeToString(source)+" whose value isn't a plain object",
		)
	}
	cast := ir.CheckedCast{Value: value, Field: proof.field, CheckedFields: true, Message: message}
	for _, literal := range proof.literals {
		allowed, fieldType, _ := lowering.literalConstant(literal)
		cast.Allowed = append(cast.Allowed, allowed)
		cast.FieldType = fieldType
	}
	for _, member := range proof.members {
		if _, viewError := lowering.view(node, value, source, member); viewError != nil {
			return nil, viewError
		}
		lowering.viewSources[len(lowering.viewSources)-1].cast = true
	}
	if kindUnionWritesError := lowering.kindUnionWrites(proof); kindUnionWritesError != nil {
		return nil, kindUnionWritesError
	}
	return cast, nil
}

// kindUnionWrites judges every write whose receiver is the kind cast's union, or a union of two or more of its
// members. The union's members are compared, not its identity, since an alias (AccessExpression) and the same
// union written out are two checker types. A named write the program's declared types refuse is NotYet here
// (kindUnionWriteHeld, #b5w3ycg head 2, lowering_cast_kind_union_writes.go), and one they don't is recorded, to go on
// main's checked-write road only when every object reaching it holds its slot alike (checkSlotWrites); an element write
// and a destructuring's or a loop's target stay NotYet, since head 2 ruled a named write alone, and so would a delete,
// which refuse meets first. A write after narrowing to one member (`if (a.kind === X) a.f = v`, receiver X) isn't
// judged here: it goes on main's checked-write road through X's view, the road main's one-kind cast (interfaceCast)
// already admits. Views are keyed by type, so a write through a value of the union's type that no cast made is judged
// here too. It reads view's site index, every access of the program built once (view_sites.go), so it walks no module.
func (lowering *lowering) kindUnionWrites(proof *kindUnion) error {
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil {
		return moduleOrderError
	}
	if lowering.viewSites == nil {
		lowering.viewSites = &viewSiteIndex{}
	}
	for _, part := range lowering.viewSites.sites(modules).accesses {
		if !ast.IsAssignmentTarget(part) && part.Parent.Kind != ast.KindDeleteExpression {
			continue
		}
		var receiver *ast.Node
		if part.Kind == ast.KindPropertyAccessExpression {
			receiver = part.AsPropertyAccessExpression().Expression
		} else {
			receiver = part.AsElementAccessExpression().Expression
		}
		held := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(receiver)))
		if held.Flags()&checker.TypeFlagsUnion == 0 || len(held.Types()) < 2 {
			continue
		}
		within := true
		for _, member := range held.Types() {
			found := false
			for _, wanted := range proof.members {
				found = found || member == wanted
			}
			within = within && found
		}
		if !within {
			continue
		}
		if part.Parent.Kind == ast.KindDeleteExpression || !kindUnionNamedWrite(part) {
			return lowering.notYet(part, "a write through a kind-checked cast's union "+
				lowering.checker.TypeToString(held)+
				" other than a named assignment, increment or decrement, which #b5w3ycg head 2 leaves waiting")
		}
		if kindUnionWriteHeldError := lowering.kindUnionWriteHeld(
			part,
			proof,
			part.Name().Text(),
		); kindUnionWriteHeldError != nil {
			return kindUnionWriteHeldError
		}
		// The declared index refuses, never admits: what reaches the write is judged once the program is
		// lowered (checkSlotWrites, Adamic's amendment of Nov 19), the slot as every optional write's is.
		name := part.Name().Text()
		lowering.recordSlotWrite(slotWrite{
			part:     part,
			receiver: part.AsPropertyAccessExpression().Expression,
			name:     name,
			opening:  "a write of " + name + " through a kind-checked cast's union",
			written:  lowering.kindUnionWritten(proof, name),
			proof:    proof,
		})
	}
	return nil
}
