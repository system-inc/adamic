package lower

import (
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// Recognize declaration ancestry, never a coincidental type name or structural
// array-like object. Element and extra storage are then resolved by the checker.
//
// Mutates: seen is the walk's set of types already asked, shared with every call it makes so a base reached
// two ways is asked once.
func (lowering *lowering) nodeArrayBase(proven *checker.Type, seen map[*checker.Type]bool) *checker.Type {
	if proven == nil || seen[proven] || proven.Flags()&checker.TypeFlagsObject == 0 {
		return nil
	}
	seen[proven] = true
	if lowering.isLibraryType(proven, "Array", "ReadonlyArray") {
		return proven
	}
	target := proven
	if proven.ObjectFlags()&checker.ObjectFlagsReference != 0 && proven.Target() != nil {
		target = proven.Target()
	}
	if target.ObjectFlags()&checker.ObjectFlagsInterface == 0 {
		return nil
	}
	for _, base := range lowering.checker.GetBaseTypes(target) {
		if found := lowering.nodeArrayBase(base, seen); found != nil {
			return found
		}
	}
	return nil
}

func (lowering *lowering) nodeArrayLayoutOf(proven *checker.Type) (ArrayLayout, *checker.Type, bool) {
	if proven == nil || lowering.isArrayType(proven) || checker.IsTupleType(proven) {
		return ArrayLayout{}, nil, false
	}
	base := lowering.nodeArrayBase(proven, map[*checker.Type]bool{})
	if base == nil {
		return ArrayLayout{}, nil, false
	}
	element := lowering.checker.GetIndexTypeOfType(proven, lowering.checker.GetNumberType())
	if element == nil {
		return ArrayLayout{}, nil, false
	}
	if lowering.nodeArrayBase(element, map[*checker.Type]bool{}) != nil && !lowering.isArrayType(element) {
		return ArrayLayout{}, nil, false
	}
	held, known := lowering.representation(element)
	if !known || slotless(held) {
		return ArrayLayout{}, nil, false
	}
	extras := []FieldContract{}
	for _, property := range lowering.checker.GetPropertiesOfType(proven) {
		if lowering.checker.GetPropertyOfType(base, property.Name()) != nil {
			continue
		}
		declared := lowering.checker.GetTypeOfSymbol(property)
		of, known := lowering.representation(declared)
		if !known {
			return ArrayLayout{}, nil, false
		}
		extras = append(extras, FieldContract{
			Name:         property.Name(),
			DeclaredType: lowering.checker.TypeToString(declared),
			Of:           of,
			Optional:     property.Flags()&ast.SymbolFlagsOptional != 0,
		})
	}
	layout, nodeArrayLayoutError := NodeArrayLayout(held, extras)
	return layout, element, nodeArrayLayoutError == nil
}

func (lowering *lowering) nodeArrayCast(node *ast.Node) bool {
	as := node.AsAsExpression()
	if ast.SkipParentheses(as.Expression).Kind != ast.KindArrayLiteralExpression {
		return false
	}
	layout, element, known := lowering.nodeArrayLayoutOf(lowering.concrete(lowering.checker.GetTypeAtLocation(node)))
	if !known || len(layout.Fields) == 0 {
		return false
	}
	actual := lowering.elementTypeOfArray(lowering.checker.GetTypeAtLocation(as.Expression))
	// Mutable array elements keep their representation and their full element contract.
	return actual != nil &&
		lowering.castAssignable(actual, element) &&
		lowering.castAssignable(element, lowering.checker.GetWidenedType(actual)) &&
		lowering.sameKeeping(actual, element, map[[2]*checker.Type]bool{})
}

// graphNodeArraySite is one NodeArray literal: where, and its NodeArray type.
type graphNodeArraySite struct {
	node  *ast.Node
	array *checker.Type
}

func (lowering *lowering) constructNodeArray(node *ast.Node) (ir.Expression, error) {
	arrayType := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
	layout, element, _ := lowering.nodeArrayLayoutOf(arrayType)
	lowering.graphNodeArrays = append(lowering.graphNodeArrays, graphNodeArraySite{node: node, array: arrayType})
	value, arrayLiteralError := lowering.arrayLiteral(ast.SkipParentheses(node.AsAsExpression().Expression))
	if arrayLiteralError != nil {
		return nil, arrayLiteralError
	}
	literal, known := value.(ir.ArrayLiteral)
	if !known {
		return nil, lowering.notYet(node, "NodeArray construction from a nonliteral array operation")
	}
	held, _ := lowering.representation(element)
	if literal.Element != held {
		return nil, lowering.notYet(node, "NodeArray element storage conversion")
	}
	for _, field := range layout.Fields {
		zero := ir.Expression(zeroValue(field.Of))
		if field.Of.IsReference() {
			zero = ir.Undefined{Of: field.Of}
		}
		literal.Metadata = append(literal.Metadata, ir.Field{Name: field.Name, Value: zero, Absent: true})
	}
	return literal, nil
}

func (lowering *lowering) nodeArrayProperty(
	node *ast.Node,
	object ir.Expression,
	name string,
) (ir.Expression, bool, error) {
	receiver := lowering.checker.GetNonNullableType(
		lowering.checker.GetTypeAtLocation(node.AsPropertyAccessExpression().Expression),
	)
	// A field of NodeArray<E> & readonly [T1..Tn] is its NodeArray part's, in the one storage (nodeArrayTuple).
	if parts, isTuple := lowering.nodeArrayTuple(lowering.concrete(receiver)); isTuple {
		receiver = parts.nodeArray
	}
	layout, _, known := lowering.nodeArrayLayoutOf(receiver)
	if !known {
		return nil, false, nil
	}
	field, readError := layout.Read(name)
	if readError != nil {
		return nil, true, lowering.notYet(node, "a NodeArray field outside its fixed metadata layout")
	}
	declared := lowering.checker.GetTypeOfSymbol(lowering.checker.GetSymbolAtLocation(node.Name()))
	value := ir.DynamicProperty{Object: fit(object, ir.Union), Name: name}
	checked, unsetSpecializationError := lowering.unsetSpecialization(
		node,
		value,
		declared,
		"field '"+name+"', factory 'NodeArray allocation'",
	)
	_ = field // Layout membership is proved independently of observed presence.
	return checked, true, unsetSpecializationError
}

// nodeArrayTupleParts is NodeArray<E> & readonly [T1..Tn] taken apart: the NodeArray part, its element E, and
// each position's Ti.
type nodeArrayTupleParts struct {
	nodeArray, element *checker.Type
	positions          []*checker.Type
}

// nodeArrayTuple is Adamic's ruling 3 on the scout pass (#bbssdcy, Nov 24, families 1 D and 13 B): tsc's
// predicates narrow a NodeArray to NodeArray<E> & readonly [T1..Tn], each Ti extending E, and that intersection
// is held as its NodeArray part's own layout (nodeArrayLayoutOf), one value in one storage, never a dictionary
// (objectIntersection) and never a layout of its own. representationReason holds it as an array, its length is
// the array's, a field read is the NodeArray part's (nodeArrayProperty), and nodeArrayTupleRead reads its
// positions. nodeArrayLayoutOf itself still answers no for it, so every road that asks for an array's element
// type (iteration, the array methods, spread, destructuring) and every write through it keeps the stop it had
// before. Anything else the rule can't decide is no intersection of this kind, and stops where it did: a tuple
// part that isn't readonly or has an optional, rest or variadic element, a third part that isn't implied by the
// NodeArray part (nodeArrayImpliedMember), a Ti that doesn't extend E or is held otherwise, and an E or a Ti that
// admits undefined or null, whose absence a position read couldn't tell from a missing element.
func (lowering *lowering) nodeArrayTuple(proven *checker.Type) (nodeArrayTupleParts, bool) {
	if proven == nil || proven.Flags()&checker.TypeFlagsIntersection == 0 {
		return nodeArrayTupleParts{}, false
	}
	parts := nodeArrayTupleParts{}
	var tuple *checker.Type
	var element *checker.Type
	others := []*checker.Type{}
	for _, part := range proven.Types() {
		switch {
		case checker.IsTupleType(part) && tuple == nil:
			tuple = part
		case checker.IsTupleType(part):
			return nodeArrayTupleParts{}, false
		case parts.nodeArray == nil:
			if _, partElement, known := lowering.nodeArrayLayoutOf(part); known {
				parts.nodeArray, element = part, partElement
				continue
			}
			others = append(others, part)
		default:
			others = append(others, part)
		}
	}
	if tuple == nil ||
		parts.nodeArray == nil ||
		!tuple.TargetTupleType().IsReadonly() ||
		checker.CombinedFlagsOfTupleType(tuple.TargetTupleType())&checker.ElementFlagsNonRequired != 0 {
		return nodeArrayTupleParts{}, false
	}
	for _, member := range others {
		if !lowering.nodeArrayImpliedMember(parts.nodeArray, member) {
			return nodeArrayTupleParts{}, false
		}
	}
	if lowering.includesUndefined(element) || lowering.includesNull(element) {
		return nodeArrayTupleParts{}, false
	}
	held, _ := lowering.representation(element)
	count := len(tuple.TargetTupleType().ElementFlags())
	arguments := lowering.typeArguments(tuple)
	if count == 0 || len(arguments) < count {
		return nodeArrayTupleParts{}, false
	}
	for _, position := range arguments[:count] {
		position = lowering.concrete(position)
		if !lowering.checker.IsTypeAssignableTo(position, element) ||
			lowering.includesUndefined(position) ||
			lowering.includesNull(position) {
			return nodeArrayTupleParts{}, false
		}
		if of, known := lowering.representation(position); !known || of != held {
			return nodeArrayTupleParts{}, false
		}
		parts.positions = append(parts.positions, position)
	}
	parts.element = element
	return parts, true
}

// nodeArrayImpliedMember is Adamic's answer on #tjfrgyq (Nov 25 00:20Z): a part of NodeArray<E> & readonly
// [T1..Tn] beside those two adds no constraint and no slot when every property of it is the NodeArray part's own,
// readonly on both sides and at an identical type, as tsc's Readonly<TextRange> is beside NodeArray's
// ReadonlyTextRange pos and end (types.ts:3056, BindableObjectDefinePropertyCall's arguments). A member that
// declares any property mutable, optional where the NodeArray part's isn't, at another type or absent from the
// NodeArray part isn't implied, and neither is one with a call, construct or index signature, or a tuple.
func (lowering *lowering) nodeArrayImpliedMember(nodeArray, member *checker.Type) bool {
	if member.Flags()&checker.TypeFlagsObject == 0 || checker.IsTupleType(member) {
		return false
	}
	if len(lowering.checker.GetSignaturesOfType(member, checker.SignatureKindCall)) != 0 ||
		len(lowering.checker.GetSignaturesOfType(member, checker.SignatureKindConstruct)) != 0 ||
		len(lowering.checker.GetIndexInfosOfType(member)) != 0 {
		return false
	}
	for _, property := range lowering.checker.GetPropertiesOfType(member) {
		own := lowering.checker.GetPropertyOfType(nodeArray, property.Name())
		if own == nil ||
			property.Flags()&ast.SymbolFlagsOptional != own.Flags()&ast.SymbolFlagsOptional ||
			!lowering.checker.IsReadonlySymbol(property) ||
			!lowering.checker.IsReadonlySymbol(own) {
			return false
		}
		if !checker.CheckerIsTypeIdenticalTo(
			lowering.checker,
			lowering.checker.GetTypeOfSymbol(property),
			lowering.checker.GetTypeOfSymbol(own),
		) {
			return false
		}
	}
	return true
}

// nodeArrayTupleRead is x[i] on NodeArray<E> & readonly [T1..Tn] (nodeArrayTuple), handled when x is one. Under
// ruling 3 as Adamic amended it by @system_adamic_language's must (#bbssdcy, Nov 24 16:4xZ), a length test proves
// a position is present, never that its element is still Ti: readonly binds the view, not the array, and a
// mutable alias of the backing array can swap element 0 for another E without changing the length. Language's
// t01 (go/tests/oracle/testdata/node_array_tuple/t01.ts) is that program, and t01-alias.ts beside it is the same
// program on a construction the subset admits: a four-field MutableNodeArray literal its caller keeps, handed
// out as NodeArray. So, at a literal position i below n:
//
//   - where Ti is E, the read is the NodeArray's own element read when a length test covering i (or the
//     predicate that made the intersection, which tests the length) dominates it with no call and no write
//     between, and a checked read otherwise;
//   - where Ti is narrower than E, the read is a checked view read of Ti, which stops at exit 70 with a located
//     message when the element isn't a Ti, unless the proof of Ti itself, that predicate or a kind test of that
//     position, dominates it with no call and no write between. A length test alone never skips this check.
//
// Any other read, a computed index, a position the tuple part doesn't hold or an optional one, stops.
func (lowering *lowering) nodeArrayTupleRead(
	node *ast.Node,
	object ir.Expression,
	optional bool,
) (ir.Expression, bool, error) {
	access := node.AsElementAccessExpression()
	receiver := lowering.checker.GetNonNullableType(
		lowering.concrete(lowering.checker.GetTypeAtLocation(access.Expression)),
	)
	parts, isTuple := lowering.nodeArrayTuple(receiver)
	if !isTuple || object.Type() != ir.Array {
		return nil, false, nil
	}
	key := ast.SkipParentheses(access.ArgumentExpression)
	if optional || key.Kind != ast.KindNumericLiteral {
		return nil, true, lowering.notYet(
			node,
			"a read of "+lowering.checker.TypeToString(receiver)+" other than at a literal position",
		)
	}
	position, parseError := strconv.Atoi(key.Text())
	if parseError != nil || position < 0 || position >= len(parts.positions) {
		return nil, true, lowering.notYet(
			node,
			"a read of "+lowering.checker.TypeToString(receiver)+" at a position its tuple part doesn't hold",
		)
	}
	held, _ := lowering.representation(parts.element)
	read := ir.ArrayIndex{Array: object, Index: ir.NumberConstant{Value: float64(position)}, Element: held}
	at := parts.positions[position]
	if lowering.nodeArrayPositionProven(
		node,
		access.Expression,
		receiver,
		position,
		at,
		checker.CheckerIsTypeIdenticalTo(lowering.checker, at, parts.element),
	) {
		return read, true, nil
	}
	id, viewContractError := lowering.viewContract(node, at)
	if viewContractError != nil {
		return nil, true, viewContractError
	}
	view := sourceExpression(node) + " at " + lowering.program.Where(node)
	expected := lowering.checker.TypeToString(at)
	checked := ir.ViewElement{
		Array:    object,
		Index:    read.Index,
		Contract: id,
		Where:    lowering.program.Where(node),
		View:     view,
		ViewType: expected,
		Of:       held,
		Element:  held,
		Position: true,
	}
	// The check hands out undefined where the alias shortened the array, which is no Ti either. Where the read is a
	// property read's receiver, Node throws there, so the stop says Node's TypeError, as defined's does.
	absent := "element read failed: " + view + " is not a " + expected + "; expected " + expected + ", found undefined"
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if parent := outer.Parent; parent != nil &&
		parent.Kind == ast.KindPropertyAccessExpression &&
		parent.AsPropertyAccessExpression().Expression == outer &&
		!lowering.questionDot(parent) {
		absent = "TypeError: Cannot read properties of undefined (reading '" + parent.Name().Text() + "')"
	}
	return ir.Defined{Value: checked, Message: absent}, true, nil
}

// nodeArrayPositionProven is whether a proof dominates read, receiver[position] on intersection, with no call and
// no write between (codeBetween) and no assignment of receiver: a test read takes the true side of, an if's
// condition, a && chain's left or a conditional's condition, in read's own function and inside any loop that
// holds read, since a loop's next pass runs what follows the read before the read again. A conjunct of the test
// proves the position when it's a call of a predicate claiming intersection for receiver itself, or, where the
// position's type is E (same), a length test covering it, or, where it's narrower, a test of that position's
// kind against its literal. receiver must be a name; any other receiver is never proven.
func (lowering *lowering) nodeArrayPositionProven(
	read, writtenReceiver *ast.Node,
	intersection *checker.Type,
	position int,
	at *checker.Type,
	same bool,
) bool {
	receiver := ast.SkipParentheses(writtenReceiver)
	if receiver.Kind != ast.KindIdentifier {
		return false
	}
	symbol := lowering.valueSymbol(receiver)
	if symbol == nil {
		return false
	}
	names := func(written *ast.Node) bool {
		node := ast.SkipParentheses(written)
		return node.Kind == ast.KindIdentifier && lowering.valueSymbol(node) == symbol
	}
	proves := func(written *ast.Node) bool {
		conjunct := ast.SkipParentheses(written)
		if conjunct.Kind == ast.KindCallExpression {
			call := conjunct.AsCallExpression()
			signature := lowering.checker.GetResolvedSignature(conjunct)
			if signature == nil {
				return false
			}
			claim := predicateOfSignature(lowering.checker, signature)
			if claim == nil ||
				claim.Kind() != checker.TypePredicateKindIdentifier ||
				claim.Type() == nil ||
				claim.ParameterIndex() < 0 ||
				int(claim.ParameterIndex()) >= len(call.Arguments.Nodes) {
				return false
			}
			return names(call.Arguments.Nodes[claim.ParameterIndex()]) &&
				checker.CheckerIsTypeIdenticalTo(lowering.checker, lowering.concrete(claim.Type()), intersection)
		}
		if conjunct.Kind != ast.KindBinaryExpression {
			return false
		}
		binary := conjunct.AsBinaryExpression()
		operator := binary.OperatorToken.Kind
		left, right := ast.SkipParentheses(binary.Left), ast.SkipParentheses(binary.Right)
		if left.Kind != ast.KindPropertyAccessExpression {
			return false
		}
		field := left.AsPropertyAccessExpression()
		if lowering.questionDot(left) || lowering.inOptionalChain(left) {
			return false
		}
		if same {
			if field.Name().Text() != "length" || !names(field.Expression) || right.Kind != ast.KindNumericLiteral {
				return false
			}
			bound, parseError := strconv.ParseFloat(right.Text(), 64)
			if parseError != nil {
				return false
			}
			switch operator {
			case ast.KindEqualsEqualsEqualsToken, ast.KindEqualsEqualsToken, ast.KindGreaterThanEqualsToken:
				return bound > float64(position)
			case ast.KindGreaterThanToken:
				return bound >= float64(position)
			}
			return false
		}
		tag := lowering.fieldLiteral(at, "kind")
		if tag == nil ||
			field.Name().Text() != "kind" ||
			(operator != ast.KindEqualsEqualsEqualsToken && operator != ast.KindEqualsEqualsToken) {
			return false
		}
		element := ast.SkipParentheses(field.Expression)
		if element.Kind != ast.KindElementAccessExpression ||
			lowering.questionDot(element) ||
			!names(element.AsElementAccessExpression().Expression) {
			return false
		}
		index := ast.SkipParentheses(element.AsElementAccessExpression().ArgumentExpression)
		if index.Kind != ast.KindNumericLiteral || index.Text() != strconv.Itoa(position) {
			return false
		}
		compared := lowering.checker.GetTypeAtLocation(right)
		return compared.Flags()&(checker.TypeFlagsStringLiteral|checker.TypeFlagsNumberLiteral|
			checker.TypeFlagsBooleanLiteral) != 0 &&
			lowering.checker.IsTypeAssignableTo(compared, tag) &&
			lowering.checker.IsTypeAssignableTo(tag, compared)
	}
	untouched := func(from int) bool {
		if lowering.codeBetween(from, read, nil) {
			return false
		}
		assigned := false
		lowering.visitBetween(from, read, func(node *ast.Node) {
			if node.Kind == ast.KindBinaryExpression &&
				ast.IsAssignmentOperator(node.AsBinaryExpression().OperatorToken.Kind) &&
				names(node.AsBinaryExpression().Left) {
				assigned = true
			}
		})
		return !assigned
	}
	var conjuncts func(test *ast.Node) []*ast.Node
	conjuncts = func(written *ast.Node) []*ast.Node {
		test := ast.SkipParentheses(written)
		if test.Kind == ast.KindBinaryExpression &&
			test.AsBinaryExpression().OperatorToken.Kind == ast.KindAmpersandAmpersandToken {
			return append(conjuncts(test.AsBinaryExpression().Left), conjuncts(test.AsBinaryExpression().Right)...)
		}
		return []*ast.Node{test}
	}
	provenBy := func(test *ast.Node) bool {
		for _, conjunct := range conjuncts(test) {
			if proves(conjunct) && untouched(conjunct.End()) {
				return true
			}
		}
		return false
	}
	child := read
	for parent := read.Parent; parent != nil; child, parent = parent, parent.Parent {
		if ast.IsFunctionLike(parent) || ast.IsClassLike(parent) || parent.Kind == ast.KindSourceFile {
			return false
		}
		switch parent.Kind {
		case ast.KindForStatement, ast.KindForInStatement, ast.KindForOfStatement, ast.KindWhileStatement,
			ast.KindDoStatement, ast.KindLabeledStatement:
			return false
		case ast.KindIfStatement:
			if child == parent.AsIfStatement().ThenStatement && provenBy(parent.AsIfStatement().Expression) {
				return true
			}
		case ast.KindBinaryExpression:
			if binary := parent.AsBinaryExpression(); binary.OperatorToken.Kind == ast.KindAmpersandAmpersandToken &&
				child == binary.Right &&
				provenBy(binary.Left) {
				return true
			}
		case ast.KindConditionalExpression:
			if conditional := parent.AsConditionalExpression(); child == conditional.WhenTrue &&
				provenBy(conditional.Condition) {
				return true
			}
		}
	}
	return false
}

// nodeArrayTupleMembership is predicateMembership's test that value, held as an array, is NodeArray<E> & readonly
// [T1..Tn] (nodeArrayTuple): its length is n, and each position whose Ti is narrower than the source's element is
// a Ti by that type's own membership, read once the length has said the position is there. It's the predicate's
// proof of every Ti, which nodeArrayTupleRead takes in place of a position's check only where nothing runs between
// it and the read. A source not held as an array, or a position whose own membership needs statements ahead of
// the length test, stops.
func (lowering *lowering) nodeArrayTupleMembership(
	node *ast.Node,
	value ir.Expression,
	source *checker.Type,
	parts nodeArrayTupleParts,
	local func(string, ir.Type) int,
	depth int,
) ([]ir.Statement, ir.Expression, error) {
	_, element, known := lowering.nodeArrayLayoutOf(source)
	if !known && lowering.isArrayType(source) {
		element, known = lowering.elementTypeOfArray(source), true
	}
	if value.Type() != ir.Array || !known || element == nil {
		return nil, nil, lowering.notYet(node, "a predicate narrowing "+
			lowering.checker.TypeToString(source)+
			" to "+
			lowering.checker.TypeToString(parts.nodeArray)+
			" and a readonly tuple, from a value not held as an array")
	}
	held, known := lowering.representation(element)
	if expected, _ := lowering.representation(parts.element); !known || held != expected {
		return nil, nil, lowering.notYet(node, "a predicate narrowing "+
			lowering.checker.TypeToString(source)+
			" to a NodeArray and a readonly tuple whose element is held otherwise")
	}
	var test ir.Expression = ir.Binary{Operator: ir.And, Left: censusCondition(value), Right: ir.Binary{
		Operator: ir.Equal,
		Left:     ir.Length{Array: value},
		Right:    ir.NumberConstant{Value: float64(len(parts.positions))},
	}}
	for position, at := range parts.positions {
		if checker.CheckerIsTypeIdenticalTo(lowering.checker, lowering.concrete(element), at) {
			continue
		}
		statements, member, predicateMembershipError := lowering.predicateMembership(
			node,
			ir.ArrayIndex{Array: value, Index: ir.NumberConstant{Value: float64(position)}, Element: held},
			element,
			at,
			local,
			depth+1,
			false,
		)
		if predicateMembershipError != nil {
			return nil, nil, predicateMembershipError
		}
		if len(statements) != 0 {
			return nil, nil, lowering.notYet(
				node,
				"a predicate narrowing to a NodeArray and a readonly tuple whose position "+
					strconv.Itoa(position)+
					" needs statements to test",
			)
		}
		test = ir.Binary{Operator: ir.And, Left: test, Right: member}
	}
	return nil, test, nil
}
