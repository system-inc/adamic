package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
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
}

// kindUnionCast is the judgment castProof makes of a plain interface or a union of plain object
// sources cast to a union target. A union source must hold a literal on the tested field in every member. The target holds two or more members, each an object
// that isn't a class instance or an intersection of plain objects (viewableIntersection, tsc's
// `RequireOrImportCall = CallExpression & { expression: Identifier; ... }`, #sm4tzrn), each assignable to the
// source with no slot widened, and each holding one constant literal on the same tag field, a field the source
// declares, every literal of one runtime type. An intersection member is sound on the same two legs as an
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
func (l *lowering) kindUnionCast(node *ast.Node, source, target *checker.Type) (*kindUnion, error) {
	unionSource := source.Flags()&checker.TypeFlagsUnion != 0
	if source.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsUnion) == 0 || target.Flags()&checker.TypeFlagsUnion == 0 || len(target.Types()) < 2 {
		return nil, nil
	}
	if from, known := l.representation(source); !known || from != ir.Object {
		return nil, nil
	}
	if unionSource {
		for _, member := range source.Types() {
			if !l.plainViewObject(member) {
				return nil, nil
			}
		}
	}
	members := target.Types()
	for _, member := range members {
		admitted := member.Flags()&checker.TypeFlagsObject != 0 && !isClassInstance(member)
		if member.Flags()&checker.TypeFlagsIntersection != 0 {
			ok, neverField := l.viewableIntersection(member)
			admitted = ok && neverField == nil
		}
		if !admitted {
			return nil, nil
		}
		// A union source can be a Mutable<T> of the target, so the reverse relation
		// can remove readonly. The cast itself gives out only the target view.
		if !l.checker.IsTypeAssignableTo(member, source) || (!unionSource && l.widened(member, source, map[[2]*checker.Type]bool{}) != nil) {
			return nil, nil
		}
	}
	var vacuous *Refused
	for _, property := range l.checker.GetPropertiesOfType(source) {
		cast := &kindUnion{field: property.Name, members: members}
		var fieldType ir.Type
		valid := true
		if unionSource {
			for _, member := range source.Types() {
				tag := l.checker.GetPropertyOfType(member, cast.field)
				if tag == nil || accessorSymbol(tag) || tag.Flags&ast.SymbolFlagsOptional != 0 {
					valid = false
					break
				}
				literal := l.fieldLiteral(member, cast.field)
				if literal == nil || l.tagHoldsAnyNumber(literal) {
					valid = false
					break
				}
			}
			if !valid {
				continue
			}
		}
		for _, member := range members {
			literal := l.fieldLiteral(member, cast.field)
			if literal == nil {
				valid = false
				break
			}
			_, of, constant := l.literalConstant(literal)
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
		if !l.checkedAssertionSource(node) && l.withinLiterals(l.checker.GetTypeOfSymbol(property), cast.literals) {
			if vacuous == nil {
				vacuous = &Refused{Where: l.program.Where(node), What: "a downcast to " + l.checker.TypeToString(target) + " whose tag test is vacuous: every " + l.checker.TypeToString(source) + "'s " + cast.field + " is one of the target's", Fix: "give each of " + l.checker.TypeToString(target) + " a tag of its own in a discriminated union, or build the value as one so the compiler can prove it"}
			}
			continue
		}
		return cast, nil
	}
	if vacuous != nil {
		return nil, vacuous
	}
	return nil, nil
}

// kindUnionValue lowers the cast kindUnionCast proved: the tag test over the target's literals, with the
// cast's own message, then each member's checked view over the same value, so a read through the result is
// checked wherever any member's view checks that field (checkedViewReceiverField's union walk). The union is
// never viewed whole: legacyView refuses every non-scalar field, which every tsc node has (predicates.go
// views a union target the same way, member by member). An intersection member's view is the one a cast to it
// alone makes, over the checker's merged properties.
func (l *lowering) kindUnionValue(node *ast.Node, value ir.Expression, source *checker.Type, proof *kindUnion, message string) (ir.Expression, error) {
	if value.Type() != ir.Object {
		return nil, l.notYet(node, "a checked kind cast from "+l.checker.TypeToString(source)+" whose value isn't a plain object")
	}
	cast := ir.CheckedCast{Value: value, Field: proof.field, CheckedFields: true, Message: message}
	for _, literal := range proof.literals {
		allowed, fieldType, _ := l.literalConstant(literal)
		cast.Allowed = append(cast.Allowed, allowed)
		cast.FieldType = fieldType
	}
	for _, member := range proof.members {
		if _, err := l.view(node, value, source, member); err != nil {
			return nil, err
		}
		l.viewSources[len(l.viewSources)-1].cast = true
	}
	if err := l.kindUnionWrites(proof); err != nil {
		return nil, err
	}
	return cast, nil
}

// kindUnionWrites judges every write whose receiver is the kind cast's union, or a union of two or more of its
// members. The union's members are compared, not its identity, since an alias (AccessExpression) and the same
// union written out are two checker types. A named write the program's declared types refuse is NotYet here
// (kindUnionWriteHeld, #b5w3ycg head 2, cast_kind_union_writes.go), and one they don't is recorded, to go on
// main's checked-write road only when every object reaching it holds its slot alike (checkSlotWrites); an element write and a destructuring's or a loop's target stay NotYet, since head 2 ruled a
// named write alone, and so would a delete, which refuse meets first. A write after narrowing to one member
// (`if (a.kind === X) a.f = v`, receiver X) isn't judged here: it goes on main's checked-write road through X's
// view, the road main's one-kind cast (interfaceCast) already admits. Views are keyed by type, so a write through a value of the union's type that
// no cast made is judged here too. It reads view's site index, every access of the program built once
// (view_sites.go), so it walks no module.
func (l *lowering) kindUnionWrites(proof *kindUnion) error {
	modules, err := l.moduleOrder(l.program.Files()[0])
	if err != nil {
		return err
	}
	if l.viewSites == nil {
		l.viewSites = &viewSiteIndex{}
	}
	for _, part := range l.viewSites.sites(modules).accesses {
		if !ast.IsAssignmentTarget(part) && part.Parent.Kind != ast.KindDeleteExpression {
			continue
		}
		var receiver *ast.Node
		if part.Kind == ast.KindPropertyAccessExpression {
			receiver = part.AsPropertyAccessExpression().Expression
		} else {
			receiver = part.AsElementAccessExpression().Expression
		}
		held := l.checker.GetNonNullableType(l.concrete(l.checker.GetTypeAtLocation(receiver)))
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
			return l.notYet(part, "a write through a kind-checked cast's union "+l.checker.TypeToString(held)+" other than a named assignment, increment or decrement, which #b5w3ycg head 2 leaves waiting")
		}
		if err := l.kindUnionWriteHeld(part, proof, part.Name().Text()); err != nil {
			return err
		}
		// The declared index refuses, never admits: what reaches the write is judged once the program is
		// lowered (checkSlotWrites, Adamic's amendment of Nov 19), the slot as every optional write's is.
		name := part.Name().Text()
		l.recordSlotWrite(slotWrite{part: part, receiver: part.AsPropertyAccessExpression().Expression, name: name, opening: "a write of " + name + " through a kind-checked cast's union", written: l.kindUnionWritten(proof, name), proof: proof})
	}
	return nil
}
