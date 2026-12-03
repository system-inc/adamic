package lower

import (
	"reflect"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// cast lowers value as T. as const and a cast to a type the value already has (an upcast) are the
// value itself. A downcast to members of a discriminated union is checked at runtime: the tag is
// there to read. Any other cast is a type the compiler would have to trust, and 0.1 refuses it
// (adamic/no-unchecked-cast).
func (lowering *lowering) castValue(node *ast.Node) (ir.Expression, error) {
	as := node.AsAsExpression()
	proof, castProofError := lowering.castProof(node)
	if castProofError != nil {
		return nil, castProofError
	}
	if proof.speculation {
		return lowering.checkedSpeculativeResult(node)
	}
	if proof.nodeArray {
		return lowering.constructNodeArray(node)
	}
	if proof.construction {
		return lowering.constructLiteral(node)
	}
	if proof.brandMint != nil {
		return lowering.brandMintValue(node, as, proof.brandMint)
	}
	if proof.overloadDefault {
		// The pair's hop to unknown makes no value of its own: x is lowered as itself, and it must already
		// be stored as the target reads it.
		operand := ast.SkipParentheses(as.Expression).AsAsExpression().Expression
		from, target := lowering.concrete(
			lowering.checker.GetTypeAtLocation(operand),
		), lowering.concrete(lowering.checker.GetTypeAtLocation(node))
		if !lowering.sameKeeping(from, target, map[[2]*checker.Type]bool{}) {
			return nil, lowering.notYet(
				node,
				"a proven default cast that changes the runtime representation of "+lowering.checker.TypeToString(from),
			)
		}
		// x goes where the pair goes, never into the hop's unknown, which would read it as a value viewed
		// as unknown (valueSlotTags).
		lowering.keepSlot(operand, lowering.checker.GetTypeAtLocation(node))
		return lowering.expression(operand)
	}
	if proof.present {
		// The claim is presence alone, so the cast is the check `!` makes, with the value and type `!` gives:
		// one presence check for both spellings, not a second one here.
		value, expressionError := lowering.expression(as.Expression)
		if expressionError != nil {
			return nil, expressionError
		}
		return lowering.nonNullValue(node, value)
	}
	if proof.dictionaryView {
		// The view changes the representation on purpose, a union to the record it tests for, so it's lowered
		// before sameKeeping, which would stop it.
		return lowering.dictionaryViewValue(node)
	}
	source := lowering.concrete(lowering.checker.GetTypeAtLocation(as.Expression))
	target := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	// The message names the source as written, undefined included; everything after the absent check
	// reads the present members (absentArm).
	message := lowering.castFailure(source, target)
	// The road castProof proved, judged on the unbranded source; the message above keeps the source as written.
	source = lowering.unbrandedCastSource(source, target)
	if proof.arrayArm != nil {
		return lowering.arrayArmValue(node, proof.arrayArm, source, target, message)
	}
	if proof.keepsNullish {
		return lowering.keepsNullishValue(node, proof, source, target, message)
	}
	if proof.absent {
		source = lowering.absentArm(source, target)
	}
	if !lowering.sameKeeping(source, target, map[[2]*checker.Type]bool{}) {
		return nil, lowering.notYet(node, "a cast that changes the runtime representation or ownership of a reference")
	}
	value, expressionError := lowering.expression(as.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if proof.absent {
		// The absent check comes first, with the cast's own message: an undefined value is a member the
		// target doesn't hold, so it fails the cast as a wrong tag would, and the tag is never read.
		// An object that may be undefined is held as an Object whose undefined is a null reference.
		if value.Type() != ir.Object {
			return nil, lowering.notYet(
				node,
				"a member cast whose source holds undefined, held as other than an object",
			)
		}
		value = ir.Coalesce{Value: value, Panic: ir.StringConstant{Index: lowering.constant(message)}, Of: ir.Object}
	}
	return lowering.castRoadValue(node, proof, value, source, target, message)
}

// castFailure is row 9's message (docs/rulings.md:9), the words every tag check panics with where a value isn't the
// type it's claimed as: `cast failed: this <source> is not a <target>`, each type as the checker prints it. A cast's
// check, a non-null assertion written as a cast, and ruling 17's dispatch check (dispatch_lower.go) all say it.
func (lowering *lowering) castFailure(source, target *checker.Type) string {
	return "cast failed: this " +
		lowering.checker.TypeToString(source) +
		" is not a " +
		lowering.checker.TypeToString(target)
}

// keepsNullishValue lowers a cast that keeps its source's undefined or null (keepsNullishCast): the operand
// once, into a local, and then a nullish value is itself, and a present one takes the road castRoad found
// between the present types, with the cast's own message. The road's test reads the tag, so it sits only in
// the present arm. A present pair with no test at all (an upcast) is the value itself. The test is the one
// optionalIndex makes, IsNull beside IsUndefined where the source holds null, since the JavaScript backend
// holds an object's null as null and IsUndefined there is === undefined.
func (lowering *lowering) keepsNullishValue(
	node *ast.Node,
	proof castProof,
	source, target *checker.Type,
	message string,
) (ir.Expression, error) {
	present, wanted := lowering.checker.GetNonNullableType(source), lowering.checker.GetNonNullableType(target)
	// castValue's check, made on the pair the road runs on: castRoadValue doesn't make it.
	if !lowering.sameKeeping(present, wanted, map[[2]*checker.Type]bool{}) {
		return nil, lowering.notYet(node, "a cast that changes the runtime representation or ownership of a reference")
	}
	value, expressionError := lowering.expression(node.AsAsExpression().Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	// Only an upcast, a proof that asks no check, is the value itself. checksRoad is castRoadValue's own list, so a
	// road added there is a road here: a list of this function's own once missed the untagged arm and the class
	// road, and a cast that kept undefined over an untagged union lowered to the bare operand (#ejthypb, J-zewecvk).
	if !proof.checksRoad() {
		return value, nil
	}
	// An object that may be undefined or null is held as an Object whose nullish value is a null reference,
	// and the result is one too. A value held otherwise, a Union, would need its own tests: it keeps the stop.
	held, known := lowering.representation(target)
	if value.Type() != ir.Object || !known || held != ir.Object {
		return nil, lowering.castStop(node, castKeepsNullish, source, target, "")
	}
	function := -1
	if lowering.function != nil {
		function = lowering.functionIndex
	}
	local := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "cast_operand", Type: ir.Object, Function: function, ExpressionAssigned: true},
	)
	read := ir.Read{Local: local, Of: ir.Object}
	cast, castRoadValueError := lowering.castRoadValue(node, proof, read, present, wanted, message)
	if castRoadValueError != nil {
		return nil, castRoadValueError
	}
	nullish := ir.Expression(ir.IsUndefined{Value: read})
	if lowering.includesNull(source) {
		nullish = ir.Binary{Operator: ir.Or, Left: nullish, Right: ir.IsNull{Value: read}}
	}
	return ir.Effects{Body: []ir.Statement{ir.Declare{Local: local, Value: value}}, Result: ir.Conditional{
		Condition: nullish, WhenTrue: read, WhenNot: cast, Of: ir.Object,
	}}, nil
}

// checksRoad is whether castRoadValue lowers the proof to a check: a view (overlap, untagged, structural or
// interface), a kind union's test, a tag test, or a class test. A proof that answers false is an upcast, which
// castRoadValue gives back as the value itself. It's the one list of castRoadValue's roads, read by castRoadValue's
// own fallback, by keepsNullishValue and by keptCheckDowncastRefusal, so a road added to castRoadValue is added here
// and every reader sees it (Compiler's one-list ask on #eg3krrp, after #ejthypb).
func (proof castProof) checksRoad() bool {
	return proof.overlap ||
		proof.untagged ||
		proof.kindUnion != nil ||
		proof.structuralView ||
		proof.interfaceView ||
		len(proof.allowed) > 0 ||
		len(proof.classes) > 0
}

// castRoadValue lowers the road a proof found over a value already lowered: the view, the tag test or the
// class test, with message as its failure. It takes the value, source and target rather than reading the
// cast's operand, so a composed cast can lower its inner road over a value it made itself (the present
// value of a cast that keeps nullish, once tested, #b5w3ycg). node is the cast, for its place and its
// view's site.
func (lowering *lowering) castRoadValue(
	node *ast.Node,
	proof castProof,
	value ir.Expression,
	source, target *checker.Type,
	message string,
) (ir.Expression, error) {
	if proof.overlap {
		return lowering.overlapViewCast(node, value, source, target)
	}
	if proof.untagged {
		return lowering.untaggedUnionCast(node, value, source, target)
	}
	if proof.kindUnion != nil {
		return lowering.kindUnionValue(node, value, source, proof.kindUnion, message)
	}
	if proof.structuralView {
		// The recorded relation view installs and verifies this cast's contract in value.
		if lowering.castHasRelationView(node, target) {
			return value, nil
		}
		return lowering.structuralViewCast(node, value, source, target)
	}
	if proof.interfaceView {
		checked, interfaceCastError := lowering.interfaceCast(node, value, source, target)
		// castProof found the tag on an object placeholder. A value held otherwise, an array cast to a
		// tuple whose length is the tag (never[] as []), gets no checked cast back, and nil is no value.
		if interfaceCastError == nil && checked == nil {
			return nil, lowering.notYet(node, "a checked cast from "+
				lowering.checker.TypeToString(source)+
				" to "+
				lowering.checker.TypeToString(target)+
				" whose value isn't a plain object")
		}
		return checked, interfaceCastError
	}
	if !proof.checksRoad() {
		return value, nil
	}
	refused := &Refused{
		Where: lowering.program.Where(node),
		What:  "a cast without an object tag representation",
		Fix:   lowering.castRepair(node),
	}
	if value.Type() != ir.Object {
		return nil, refused
	}
	if len(proof.classes) > 0 {
		return lowering.checkedClassCast(node, value, proof.classes, message)
	}
	cast := ir.CheckedCast{Value: value, Field: proof.field, Message: message}
	for _, literal := range proof.allowed {
		allowed, fieldType, constant := lowering.literalConstant(literal)
		if !constant || (cast.FieldType != 0 && cast.FieldType != fieldType) {
			return nil, refused
		}
		cast.Allowed = append(cast.Allowed, allowed)
		cast.FieldType = fieldType
	}
	if _, viewError := lowering.view(node, value, source, target); viewError != nil {
		return nil, viewError
	}
	lowering.viewSources[len(lowering.viewSources)-1].cast = true
	cast.CheckedFields = true
	return cast, nil
}

// fieldLiteral is a member's type for a field when it's a single literal ('Circle', 1, true), the
// kind of field a runtime check can read the member from.
func (lowering *lowering) fieldLiteral(member *checker.Type, field string) *checker.Type {
	for _, property := range lowering.checker.GetPropertiesOfType(member) {
		if property.Name != field {
			continue
		}
		fieldType := lowering.checker.GetTypeOfSymbol(property)
		if fieldType.Flags()&(checker.TypeFlagsStringLiteral|checker.TypeFlagsNumberLiteral|checker.TypeFlagsBooleanLiteral) != 0 {
			return fieldType
		}
	}
	return nil
}

// literalConstant is a literal type as a constant to compare a field with.
func (lowering *lowering) literalConstant(literal *checker.Type) (ir.Expression, ir.Type, bool) {
	flags := literal.Flags()
	switch {
	case flags&checker.TypeFlagsStringLiteral != 0:
		text, isText := literal.AsLiteralType().Value().(string)
		return ir.StringConstant{Index: lowering.constant(text)}, ir.String, isText
	case flags&checker.TypeFlagsNumberLiteral != 0:
		value := reflect.ValueOf(literal.AsLiteralType().Value())
		if value.Kind() != reflect.Float64 {
			return nil, 0, false
		}
		return ir.NumberConstant{Value: value.Float()}, ir.Number, true
	case flags&checker.TypeFlagsBooleanLiteral != 0:
		return ir.BooleanConstant{Value: lowering.checker.TypeToString(literal) == "true"}, ir.Boolean, true
	}
	return nil, 0, false
}
