package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// Admit one concrete object representation plus both nullish tags. Collections,
// closures, weak handles and erased structural primitives need their own proofs.
func (lowering *lowering) nullableObjectUnion(proven *checker.Type) bool {
	concrete := lowering.concrete(proven)
	if concrete.Flags()&checker.TypeFlagsUnion == 0 ||
		!lowering.includesNull(concrete) ||
		!lowering.includesUndefined(concrete) {
		return false
	}
	present := lowering.checker.GetNonNullableType(concrete)
	held, known := lowering.representation(present)
	return known && held == ir.Object && present.Flags()&checker.TypeFlagsObject != 0
}

// nullableBareLookup is whether value, held as a bare reference, is read where its type holds both null and
// undefined. Every slot of such a type is boxed (#7yt238q), so the only way a value gets here bare is a
// lookup: a Map's get, an element read past an array's end, a pop. A bare pointer has one empty value, so a
// missing key and a stored null are the same pointer, and one of them reads wrong (#92cnfpf: Map<string,
// RegExpExecArray | null>'s get of a missing key and an array read past its end, on both backends). An
// object is nullableObjectUnion's, as it was; every other bare reference kind, a string, a record and a weak
// handle included, is judged here the same way.
func (lowering *lowering) nullableBareLookup(node *ast.Node, value ir.Expression) bool {
	if value.Type() == ir.Object {
		return lowering.nullableObjectUnion(lowering.checker.GetTypeAtLocation(node))
	}
	// Every bare reference kind is judged, never a list of them, so a kind added later fails closed (Compiler's
	// must on #92cnfpf): a Union is never bare, and an object is nullableObjectUnion's above.
	if !value.Type().IsReference() || value.Type() == ir.Union {
		return false
	}
	proven := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	if proven.Flags()&checker.TypeFlagsUnion == 0 ||
		!lowering.includesNull(proven) ||
		!lowering.includesUndefined(proven) {
		return false
	}
	held, known := lowering.representation(lowering.checker.GetNonNullableType(proven))
	return known && held == value.Type()
}

func unionObservation(node *ast.Node) bool {
	outermost := node
	parent := node.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		outermost, parent = parent, parent.Parent
	}
	if comparedWithUndefined(outermost) || parent != nil && parent.Kind == ast.KindTypeOfExpression {
		return true
	}
	if parent != nil && parent.Kind == ast.KindBinaryExpression {
		binary := parent.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindEqualsEqualsEqualsToken, ast.KindExclamationEqualsEqualsToken:
			return true
		case ast.KindQuestionQuestionToken:
			return binary.Left == outermost
		}
	}
	return false
}

func (lowering *lowering) checkedNullableObject(node *ast.Node, read ir.Expression) ir.Expression {
	observed := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	narrowed, known := lowering.representation(observed)
	contextual := lowering.slotType(node)
	if contextual != nil && lowering.nullableObjectUnion(contextual) {
		return read
	}
	if !known || narrowed == ir.Union || unionObservation(node) {
		return read
	}
	builder := lowering.libraryArrayBuilder([]ir.Expression{read})
	held := builder.read(builder.parameters[0])
	null := ir.Expression(ir.IsNull{Value: held})
	matches := ir.Expression(ir.Binary{Operator: ir.And,
		Left: ir.Binary{
			Operator: ir.Equal,
			Left:     ir.TypeOf{Value: held},
			Right:    ir.StringConstant{Index: lowering.constant("object")},
		},
		Right: ir.Unary{Operator: ir.Not, Operand: null}})
	if lowering.includesNull(observed) {
		matches = ir.Binary{Operator: ir.Or, Left: matches, Right: null}
	}
	if lowering.includesUndefined(observed) {
		matches = ir.Binary{Operator: ir.Or, Left: matches, Right: ir.IsUndefined{Value: held}}
	}
	message := "union member where the checker narrowed it away: a call since the narrowing put it back"
	builder.body = append(builder.body, ir.If{
		Condition: ir.Unary{Operator: ir.Not, Operand: matches},
		Then:      []ir.Statement{ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message)}}},
	})
	result := ir.Expression(ir.Narrow{Value: held, To: ir.Object})
	if lowering.includesNull(observed) {
		result = ir.Conditional{Condition: null, WhenTrue: ir.Null{Of: ir.Object}, WhenNot: result, Of: ir.Object}
	}
	call := builder.finish("narrowed_nullable_object", result)
	lowering.result.Functions[builder.function].CheckedUnionNarrow = true
	return call
}

// A reference that may be null uses `NULL` for null, an object, an array or a
// function alike. Normalize it when a contextual tagged slot receives it,
// evaluating the source only once.
func (lowering *lowering) nullableObjectBoundary(node *ast.Node, value ir.Expression) ir.Expression {
	if value == nil || !value.Type().IsReference() || value.Type() == ir.Weak {
		return value
	}
	if value.Type() == ir.Union {
		return lowering.nullableReferenceBoundary(node, value)
	}
	own := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	if !lowering.includesNull(own) || lowering.includesUndefined(own) {
		return value
	}
	contextual := lowering.slotType(node)
	if contextual == nil {
		return value
	}
	target, known := lowering.representation(contextual)
	if !known || target != ir.Union {
		return value
	}
	if _, literal := value.(ir.Null); literal {
		return value
	}
	return lowering.boxNullableReference(value)
}

// fitNullable is fit for a value of a type, whose null keeps its own tag where a bare reference is boxed.
func (lowering *lowering) fitNullable(value ir.Expression, own *checker.Type, to ir.Type) ir.Expression {
	if _, literal := value.(ir.Null); !literal && to == ir.Union && lowering.nullHeldBare(value, own) {
		return lowering.boxNullableReference(value)
	}
	return fit(value, to)
}

// nullHeldBare reports whether a value is a reference whose missing pointer is null.
func (lowering *lowering) nullHeldBare(value ir.Expression, own *checker.Type) bool {
	return value != nil &&
		value.Type().IsReference() &&
		value.Type() != ir.Union &&
		value.Type() != ir.Weak &&
		lowering.includesNull(own) &&
		!lowering.includesUndefined(own)
}

// nullableReferenceBoundary is nullableObjectBoundary the other way round: a box narrowed to a reference or null, given
// to a slot that holds one as its pointer. Its null has a tag of its own, which native followed as the reference's
// address (#54r9nhp).
func (lowering *lowering) nullableReferenceBoundary(node *ast.Node, value ir.Expression) ir.Expression {
	own := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	contextual := lowering.slotType(node)
	if contextual == nil || !lowering.includesNull(own) || lowering.includesUndefined(own) {
		return value
	}
	held, known := lowering.representation(own)
	target, targetKnown := lowering.representation(contextual)
	if !known || !targetKnown || held != target {
		return value
	}
	return lowering.unboxNullableReference(value, held)
}

// unboxNullableReference converts a box known to hold a reference of a kind, or null, into that reference, whose null is
// the missing pointer.
func (lowering *lowering) unboxNullableReference(value ir.Expression, to ir.Type) ir.Expression {
	if !to.IsReference() || to == ir.Union || to == ir.Weak {
		return ir.Narrow{Value: value, To: to}
	}
	builder := lowering.libraryArrayBuilder([]ir.Expression{value})
	held := builder.read(builder.parameters[0])
	return builder.finish("union_to_nullable_reference", ir.Conditional{
		Condition: ir.IsNull{Value: held},
		WhenTrue:  ir.Null{Of: to},
		WhenNot:   ir.Narrow{Value: held, To: to},
		Of:        to,
	})
}

// boxNullableReference converts a reference whose null uses the missing pointer
// into a Union whose null has its own tag.
func (lowering *lowering) boxNullableReference(value ir.Expression) ir.Expression {
	builder := lowering.libraryArrayBuilder([]ir.Expression{value})
	held := builder.read(builder.parameters[0])
	return builder.finish("nullable_object_to_union", ir.Conditional{
		Condition: ir.IsNull{Value: held},
		WhenTrue:  ir.Box{Value: ir.Null{}},
		WhenNot:   ir.Box{Value: held},
		Of:        ir.Union,
	})
}

// Optional access skips both nullish tags; only an actual object reaches the read.
func (lowering *lowering) optionalNullableObject(read ir.Expression) ir.Expression {
	builder := lowering.libraryArrayBuilder([]ir.Expression{read})
	held := builder.read(builder.parameters[0])
	absent := ir.Binary{Operator: ir.Or, Left: ir.IsNull{Value: held}, Right: ir.IsUndefined{Value: held}}
	return builder.finish("optional_nullable_object", ir.Conditional{
		Condition: absent,
		WhenTrue:  ir.Undefined{Of: ir.Object},
		WhenNot:   ir.Narrow{Value: held, To: ir.Object},
		Of:        ir.Object,
	})
}

// optionalDynamicProperty is a ?. read by run-time key (dynamicProperty) of a receiver held as a union, one
// nullableObjectUnion doesn't take: a record that may be null or undefined, or a field declared unknown. The
// key read tests nothing, and a nullish receiver stops it in both backends (union.c's dynamic_property, and
// a TypeError on JavaScript), where Node gives undefined (#0q0cv0m). So the receiver is read once, and only
// one that is neither null nor undefined reaches the key read.
func (lowering *lowering) optionalDynamicProperty(
	node *ast.Node,
	receiver ir.Expression,
	name string,
) (ir.Expression, error) {
	of, typeOfError := lowering.typeOf(node)
	if typeOfError != nil {
		return nil, typeOfError
	}
	// The read's own type holds the undefined a missing receiver gives: a maybe, or a reference other than a
	// weak handle, whose undefined is the target's and not its own.
	if !of.IsMaybe() && (!of.IsReference() || of == ir.Weak) {
		return nil, lowering.notYet(
			node,
			"?. to a run-time key read of a "+typeName(of)+", which has no undefined for a missing receiver",
		)
	}
	builder := lowering.libraryArrayBuilder([]ir.Expression{receiver})
	held := builder.read(builder.parameters[0])
	read, dynamicPropertyError := lowering.dynamicProperty(node, held, name)
	if dynamicPropertyError != nil {
		return nil, dynamicPropertyError
	}
	missing := ir.Binary{Operator: ir.Or, Left: ir.IsNull{Value: held}, Right: ir.IsUndefined{Value: held}}
	return builder.finish(
		"optional_dynamic_property",
		ir.Conditional{Condition: missing, WhenTrue: fit(ir.Undefined{}, of), WhenNot: read, Of: of},
	), nil
}

// A value boundary can normalize a pointer. Shared fields, elements and callable
// signatures cannot change their storage convention without a copy or adapter.
// Mutates: visited is the walk's set of pairs met, shared with every call the walk makes, so each pair is judged once.
func (lowering *lowering) nullableObjectSharedView(from, to *checker.Type, visited map[[2]*checker.Type]bool) bool {
	presentFrom, presentTo := lowering.present(lowering.concrete(from)), lowering.present(lowering.concrete(to))
	if presentFrom == nil || presentTo == nil || presentFrom == presentTo ||
		visited[[2]*checker.Type{presentFrom, presentTo}] {
		return false
	}
	visited[[2]*checker.Type{presentFrom, presentTo}] = true
	shared := func(inside, viewed *checker.Type) bool {
		concreteInside, concreteViewed := lowering.concrete(inside), lowering.concrete(viewed)
		before, knownBefore := lowering.representation(concreteInside)
		after, knownAfter := lowering.representation(concreteViewed)
		if knownBefore && knownAfter && before != after &&
			(before == ir.Object && lowering.includesNull(concreteInside) && after == ir.Union ||
				after == ir.Object && lowering.includesNull(concreteViewed) && before == ir.Union) {
			return true
		}
		return lowering.nullableObjectSharedView(concreteInside, concreteViewed, visited)
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(presentFrom, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(presentTo, checker.SignatureKindCall)
	if len(fromSignatures) > 0 && len(toSignatures) > 0 {
		for index, parameter := range fromSignatures[0].Parameters() {
			if index < len(toSignatures[0].Parameters()) &&
				shared(
					lowering.checker.GetTypeOfSymbol(parameter),
					lowering.checker.GetTypeOfSymbol(toSignatures[0].Parameters()[index]),
				) {
				return true
			}
		}
		return shared(
			lowering.checker.GetReturnTypeOfSignature(fromSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(toSignatures[0]),
		)
	}
	if lowering.isArrayType(presentFrom) ||
		checker.IsTupleType(presentFrom) ||
		lowering.isLibraryType(presentFrom, "Map", "ReadonlyMap", "Set", "ReadonlySet") {
		fromArguments, toArguments := lowering.typeArguments(presentFrom), lowering.typeArguments(presentTo)
		for index := range fromArguments {
			if index < len(toArguments) && shared(fromArguments[index], toArguments[index]) {
				return true
			}
		}
		return false
	}
	for _, field := range lowering.checker.GetPropertiesOfType(presentTo) {
		if field.Flags()&ast.SymbolFlagsMethod != 0 {
			continue
		}
		if previous := lowering.checker.GetPropertyOfType(
			presentFrom,
			field.Name(),
		); previous != nil &&
			shared(lowering.checker.GetTypeOfSymbol(previous), lowering.checker.GetTypeOfSymbol(field)) {
			return true
		}
	}
	return false
}

func freshNullableObjectStorage(node *ast.Node) bool {
	bare := ast.SkipParentheses(node)
	if bare.Kind != ast.KindArrayLiteralExpression && bare.Kind != ast.KindObjectLiteralExpression {
		return false
	}
	for _, part := range literalParts(bare) {
		if part.Kind == ast.KindSpreadElement || part.Kind == ast.KindSpreadAssignment {
			return false
		}
	}
	return true
}

func (lowering *lowering) nullableObjectViewHazard(node *ast.Node, contextual *checker.Type) bool {
	// RegExp replacement adapts the closure's actual signature instead of sharing
	// lib.d.ts's callable `ABI`, including its declared return conversion.
	if lowering.regexReplacementArgument(node) ||
		lowering.nullableObjectAdaptedMapCallback(node, contextual) ||
		lowering.nullableObjectAdaptedSearchCallback(node, contextual) {
		return false
	}
	return !freshNullableObjectStorage(node) &&
		lowering.nullableObjectSharedView(
			lowering.checker.GetTypeAtLocation(node),
			contextual,
			map[[2]*checker.Type]bool{},
		)
}

// These existing typeof paths retain the lookup slot's presence until it is
// classified. An ordinary nullable pointer lookup loses that distinction.
func nullableObjectLookupTypeOf(node *ast.Node, value ir.Expression) bool {
	parent := node.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		parent = parent.Parent
	}
	if parent == nil || parent.Kind != ast.KindTypeOfExpression {
		return false
	}
	switch value.(type) {
	case ir.ArrayIndex, ir.ViewElement, ir.MapGet, ir.ArrayPop:
		return true
	default:
		// Every other expression is no element or entry lookup.
	}
	return false
}

// Map adapts each supplied value to the callback's actual signature. It does not
// adapt storage reachable through a parameter, or change the result protocol.
func (lowering *lowering) nullableObjectAdaptedMapCallback(node *ast.Node, contextual *checker.Type) bool {
	if !lowering.libraryMapArgument(node) {
		return false
	}
	outer := node
	for outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	callee := ast.SkipParentheses(outer.Parent.AsCallExpression().Expression)
	receiver := lowering.concrete(lowering.checker.GetTypeAtLocation(callee.AsPropertyAccessExpression().Expression))
	if !lowering.isArrayType(receiver) && !checker.IsTupleType(receiver) {
		return false
	}
	actual := lowering.checker.GetSignaturesOfType(lowering.checker.GetTypeAtLocation(node), checker.SignatureKindCall)
	expected := lowering.checker.GetSignaturesOfType(contextual, checker.SignatureKindCall)
	if len(actual) != 1 || len(expected) != 1 || len(actual[0].Parameters()) > len(expected[0].Parameters()) {
		return false
	}
	if lowering.concrete(
		lowering.checker.GetReturnTypeOfSignature(actual[0]),
	) != lowering.concrete(lowering.checker.GetReturnTypeOfSignature(expected[0])) {
		return false
	}
	for index, parameter := range actual[0].Parameters() {
		if len(parameter.Declarations()) > 0 &&
			parameter.Declarations()[0].Kind == ast.KindParameter &&
			parameter.Declarations()[0].AsParameterDeclaration().DotDotDotToken != nil {
			return false
		}
		if !lowering.nullableObjectCallbackStorageMatches(
			lowering.checker.GetTypeOfSymbol(parameter),
			lowering.checker.GetTypeOfSymbol(expected[0].Parameters()[index]),
		) {
			return false
		}
	}
	return true
}

// A search converts each element to its callback's own value representation and
// tags null separately when that value is a union (arraySearchContract, in
// lowering_array_search_contract.go). That adapts the value parameter only, so the index
// and array parameters must keep the receiver's storage, as map's do. Unlike map,
// the result needs no identical type: a search reads it only as a boolean.
func (lowering *lowering) nullableObjectAdaptedSearchCallback(node *ast.Node, contextual *checker.Type) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent == nil || outer.Parent.Kind != ast.KindCallExpression {
		return false
	}
	call := outer.Parent.AsCallExpression()
	if len(call.Arguments.Nodes) != 1 || call.Arguments.Nodes[0] != outer {
		return false
	}
	callee := ast.SkipParentheses(call.Expression)
	if callee.Kind != ast.KindPropertyAccessExpression || !lowering.libraryMember(callee) {
		return false
	}
	switch callee.Name().Text() {
	case "find", "findIndex", "findLast", "findLastIndex":
	default:
		return false
	}
	receiver := lowering.concrete(lowering.checker.GetTypeAtLocation(callee.AsPropertyAccessExpression().Expression))
	if !lowering.isArrayType(receiver) && !checker.IsTupleType(receiver) {
		return false
	}
	actual := lowering.checker.GetSignaturesOfType(lowering.checker.GetTypeAtLocation(node), checker.SignatureKindCall)
	expected := lowering.checker.GetSignaturesOfType(contextual, checker.SignatureKindCall)
	if len(actual) != 1 || len(expected) != 1 || len(actual[0].Parameters()) > len(expected[0].Parameters()) {
		return false
	}
	for index, parameter := range actual[0].Parameters() {
		if len(parameter.Declarations()) > 0 &&
			parameter.Declarations()[0].Kind == ast.KindParameter &&
			parameter.Declarations()[0].AsParameterDeclaration().DotDotDotToken != nil {
			return false
		}
		if index > 0 && !lowering.nullableObjectCallbackStorageMatches(
			lowering.checker.GetTypeOfSymbol(parameter),
			lowering.checker.GetTypeOfSymbol(expected[0].Parameters()[index]),
		) {
			return false
		}
	}
	return true
}

// Only primitive alternatives may change at a value boundary. Keep every
// nonprimitive member identical, including an array's element-storage type.
func (lowering *lowering) nullableObjectCallbackStorageMatches(from, to *checker.Type) bool {
	members := func(proven *checker.Type) []*checker.Type {
		var held []*checker.Type
		var visit func(*checker.Type)
		visit = func(each *checker.Type) {
			concrete := lowering.concrete(each)
			if concrete.Flags()&checker.TypeFlagsUnion != 0 {
				for _, part := range concrete.Types() {
					visit(part)
				}
			} else if concrete.Flags()&(checker.TypeFlagsStringLike|checker.TypeFlagsNumberLike|
				checker.TypeFlagsBooleanLike|checker.TypeFlagsNull|checker.TypeFlagsUndefined|checker.TypeFlagsVoid|
				checker.TypeFlagsNever) == 0 {
				held = append(held, concrete)
			}
		}
		visit(proven)
		return held
	}
	left, right := members(from), members(to)
	if len(left) != len(right) {
		return false
	}
	for _, member := range left {
		found := false
		for _, other := range right {
			found = found || member == other
		}
		if !found {
			return false
		}
	}
	return true
}
