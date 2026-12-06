package lower

import (
	_ "unsafe"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// A value comparison proves a layout only when no member the incoming type keeps could hold that
// value with a different layout (#drwm5pj, ruled Oct 20). So a refinement of a union whose tags can
// lie is judged where it happens: at each step that narrowed the read, on every path into it,
// against the type flowing into that step, never against the variable's declared union.

type enumTagHazard int

const (
	enumTagNoHazard enumTagHazard = iota
	enumTagOpenHazard
	enumTagSharedValueHazard
)

// enumTagHazardOf names how a refinement of union could rest on a tag that lies: a field an open
// numeric enum types that isn't one type in every member, or same-named tags from two enums that
// share a value. With field set, only that field is asked about.
func (lowering *lowering) enumTagHazardOf(union *checker.Type, field string) enumTagHazard {
	if union.Flags()&checker.TypeFlagsUnion == 0 {
		return enumTagNoHazard
	}
	objects := 0
	for _, member := range union.Types() {
		if member.Flags()&checker.TypeFlagsPrimitive == 0 {
			objects++
		}
	}
	if objects < 2 {
		return enumTagNoHazard
	}
	for _, member := range union.Types() {
		for _, property := range lowering.checker.GetPropertiesOfType(member) {
			if field != "" && property.Name() != field {
				continue
			}
			tag := lowering.checker.GetTypeOfSymbol(property)
			if lowering.tagHoldsAnyNumber(tag) && !sharedByEveryMember(lowering.checker, union, property.Name(), tag) {
				return enumTagOpenHazard
			}
		}
	}
	if lowering.enumTagsShareValue(union, field) {
		return enumTagSharedValueHazard
	}
	return enumTagNoHazard
}

// enumTagWalkHazardOf is enumTagHazardOf as the walk asks it: a member whose open tag is the field and
// which closedKinds calls closed is no open hazard, since a comparison of the field reads its kind
// domain there (enumTagClosedTag, lowering_enum_tag_closed_kind.go). The shared-value hazard is enumTagHazardOf's.
func (lowering *lowering) enumTagWalkHazardOf(union *checker.Type, field string) enumTagHazard {
	hazard := lowering.enumTagHazardOf(union, field)
	if hazard != enumTagOpenHazard {
		return hazard
	}
	for _, member := range union.Types() {
		for _, property := range lowering.checker.GetPropertiesOfType(member) {
			if field != "" && property.Name() != field {
				continue
			}
			tag := lowering.checker.GetTypeOfSymbol(property)
			if lowering.tagHoldsAnyNumber(tag) &&
				!sharedByEveryMember(lowering.checker, union, property.Name(), tag) &&
				lowering.enumTagClosedTag(union, member, property.Name(), tag) == nil {
				return enumTagOpenHazard
			}
		}
	}
	if lowering.enumTagsShareValue(union, field) {
		return enumTagSharedValueHazard
	}
	return enumTagNoHazard
}

// enumTagClosedTag is the tag the walk reads member's field as when it isn't the field's own type: K(S)
// for S the member, when tag, the field's type there, is an open numeric enum that makes union a hazard
// and closedKinds calls the member closed for the field. nil otherwise.
func (lowering *lowering) enumTagClosedTag(union, member *checker.Type, field string, tag *checker.Type) *checker.Type {
	if union.Flags()&checker.TypeFlagsUnion == 0 ||
		!lowering.openNumericEnumType(tag) ||
		sharedByEveryMember(lowering.checker, union, field, tag) {
		return nil
	}
	kinds, closed, _ := lowering.closedKinds(member, field)
	if !closed {
		return nil
	}
	return kinds
}

// The checker's own reference prefix test: an assignment to v resets every narrowing of v.inner.
//
// Unsafe: this declaration is containsMatchingReference's own signature in the checker go.work pins, its
// receiver first, and the checker answers by reading the two nodes alone.
//
//go:linkname enumTagContainsReference github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).containsMatchingReference
func enumTagContainsReference(receiver *checker.Checker, source, target *ast.Node) bool

// The checker's reduction of a type: a union less the intersections in it that hold no value, whose
// members' discriminants conflict (`ParameterDeclaration & ClassDeclaration`, made when an
// intersection of unions like `HasModifiers & HasDecorators` distributes), and such an intersection
// itself reduced to never. The checker's narrowing drops those members, so the walk does too: one
// has no field to read, and asking it for one would fail a step that holds for every value.
//
// Unsafe: this declaration is getReducedType's own signature in the checker go.work pins, its receiver
// first, and the checker answers from the reduction it caches on the type.
//
//go:linkname enumTagReducedType github.com/microsoft/TypeScript/tsc/internal/checker.(*Checker).getReducedType
func enumTagReducedType(receiver *checker.Checker, of *checker.Type) *checker.Type

// enumTagRefinementProven reports whether every step that narrowed reference, on every path into
// it, is either a recognized comparison on one of its fields read directly that passes against
// the type flowing into it, or a step that changes nothing but null and undefined there, and at
// least one such step explains the narrowing. Anything else, a flow node the walk doesn't know
// among them, leaves the refinement unproven.
//
// A reference that is a property access (`h.n`) is proven only under Lower's local rule (#qeanycw,
// Adamic's ruling on #00rd54t, Nov 4): no flow node marks an ordinary call, and a call can store
// another member in h.n while the checker's narrowing of it stands. So every step that narrows it
// sits in the test of a conditional whose branch holds the read, of an `&&` whose right holds it, or
// of an if whose block holds it, with no loop, label or function between, and nothing that can run
// program code completes from where that step starts to the read (accessLocalTests, codeBetween):
// code inside the step runs after it reads h.n too, as `h.n.kind === kindOf()` does. The exact
// predicate's own call is the one exception, since its body reads one plain field and compares it,
// and that field's name may have no accessor anywhere in the program.
func (lowering *lowering) enumTagRefinementProven(reference *ast.Node, declared *checker.Type) bool {
	data := reference.FlowNodeData()
	if data == nil || data.FlowNode == nil {
		return false
	}
	walk := &enumTagWalk{
		lowering:   lowering,
		reference:  reference,
		declared:   declared,
		seen:       map[*ast.FlowNode]bool{},
		firstProof: -1,
		exempt:     map[*ast.Node]bool{},
	}
	if reference.Kind == ast.KindPropertyAccessExpression {
		tests, local := lowering.accessLocalTests(reference)
		if !local {
			return false
		}
		walk.tests = tests
	}
	if !walk.visit(data.FlowNode) || walk.proved == 0 {
		return false
	}
	return walk.tests == nil || !lowering.codeBetween(walk.firstProof, reference, walk.exempt)
}

// accessLocalTests is where an access reference's narrowing may be written (#qeanycw): the tests of
// the conditionals, `&&` chains and ifs that hold the read, walking out from it until a function, a
// class, a loop or a label, any of which would let code run between a test and the read that no
// source order shows. The reference must be a chain of plain data fields off a name: no optional
// link, no element access, no `this` (a constructor still writes its readonly fields), and no link
// a getter or setter could serve, judged by name over the program and failing closed (accessorName).
func (lowering *lowering) accessLocalTests(read *ast.Node) ([]*ast.Node, bool) {
	for node := read; ; {
		access := node.AsPropertyAccessExpression()
		if access.QuestionDotToken != nil ||
			node.Flags&ast.NodeFlagsOptionalChain != 0 ||
			lowering.accessorName(access.Name().Text()) ||
			!lowering.plainDataLink(node) {
			return nil, false
		}
		if access.Expression.Kind == ast.KindIdentifier {
			break
		}
		if access.Expression.Kind != ast.KindPropertyAccessExpression {
			return nil, false
		}
		node = access.Expression
	}
	tests := []*ast.Node{}
	child := read
	for parent := read.Parent; parent != nil; child, parent = parent, parent.Parent {
		if ast.IsFunctionLike(parent) || ast.IsClassLike(parent) || parent.Kind == ast.KindSourceFile {
			break
		}
		switch parent.Kind {
		case ast.KindForStatement, ast.KindForInStatement, ast.KindForOfStatement, ast.KindWhileStatement,
			ast.KindDoStatement, ast.KindLabeledStatement:
			return tests, len(tests) != 0
		case ast.KindConditionalExpression:
			conditional := parent.AsConditionalExpression()
			if child == conditional.WhenTrue || child == conditional.WhenFalse {
				tests = append(tests, conditional.Condition)
			}
		case ast.KindBinaryExpression:
			binary := parent.AsBinaryExpression()
			if binary.OperatorToken.Kind == ast.KindAmpersandAmpersandToken && child == binary.Right {
				tests = append(tests, binary.Left)
			}
		case ast.KindIfStatement:
			statement := parent.AsIfStatement()
			if child != statement.Expression {
				tests = append(tests, statement.Expression)
			}
		}
	}
	return tests, len(tests) != 0
}

// plainDataLink is whether one link of an access path is a data field on every object member its
// object can be: never an accessor or a method, whose every read can answer differently.
func (lowering *lowering) plainDataLink(link *ast.Node) bool {
	access := link.AsPropertyAccessExpression()
	owner := enumTagReducedType(lowering.checker, lowering.checker.GetTypeAtLocation(access.Expression))
	members := []*checker.Type{owner}
	if owner.Flags()&checker.TypeFlagsUnion != 0 {
		members = owner.Types()
	}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsPrimitive != 0 {
			continue
		}
		property := lowering.checker.GetPropertyOfType(member, access.Name().Text())
		if property == nil ||
			property.Flags()&(ast.SymbolFlagsGetAccessor|ast.SymbolFlagsSetAccessor|ast.SymbolFlagsMethod) != 0 {
			return false
		}
	}
	return true
}

// accessorName is whether some getter or setter the program writes, in a class or an object literal,
// has this name. An interface's readonly field can be served by a class's getter, which the field's
// own symbol never shows, so the name decides, and an accessor with a computed name makes every name
// one (fail closed). Declaration files write no accessor bodies. Collected once.
func (lowering *lowering) accessorName(name string) bool {
	if lowering.writtenAccessorNames == nil {
		lowering.writtenAccessorNames = map[string]bool{}
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if node.Kind == ast.KindGetAccessor || node.Kind == ast.KindSetAccessor {
				if key := node.Name(); key != nil && (key.Kind == ast.KindIdentifier ||
					key.Kind == ast.KindStringLiteral ||
					key.Kind == ast.KindPrivateIdentifier) {
					lowering.writtenAccessorNames[key.Text()] = true
				} else {
					lowering.writtenAccessorNames[""] = true
				}
			}
			node.ForEachChild(visit)
			return false
		}
		for _, file := range lowering.program.Files() {
			if !file.IsDeclarationFile {
				file.AsNode().ForEachChild(visit)
			}
		}
	}
	return lowering.writtenAccessorNames[name] || lowering.writtenAccessorNames[""]
}

// codeBetween is whether anything that can run program code completes after from, where an access
// reference's earliest narrowing step starts, and before the read starts, anywhere in the function
// that holds the read. A nested function's body runs only when called, and the call is what counts.
// An exempt node, an exact predicate's call, isn't counted, though its arguments are.
func (lowering *lowering) codeBetween(from int, read *ast.Node, exempt map[*ast.Node]bool) bool {
	container := read.Parent
	for container != nil && !ast.IsFunctionLike(container) && container.Kind != ast.KindSourceFile {
		container = container.Parent
	}
	if container == nil {
		return true
	}
	found := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if found || node.Pos() >= read.Pos() {
			return found
		}
		if node.End() > from && node.End() <= read.Pos() && !exempt[node] && lowering.mayRunCode(node) {
			found = true
			return true
		}
		if ast.IsFunctionLike(node) {
			return false
		}
		node.ForEachChild(visit)
		return found
	}
	container.ForEachChild(visit)
	return found
}

// mayRunCode is whether evaluating node can run program code beyond its parts', or change what the
// read sees: a call of any kind, new, a tagged template, await, yield, delete, a class (its static
// parts run), a spread or a destructuring pattern (iterators and getters), instanceof
// (Symbol.hasInstance), an element access, a property read a getter of that name could serve, an
// operator or a template substitution that converts an object to a primitive, and any write to a
// property or an element, which may store through another name for the read's object (`g.n = b`
// with g the same object as h makes no flow node for h.n).
func (lowering *lowering) mayRunCode(node *ast.Node) bool {
	switch node.Kind {
	case ast.KindCallExpression, ast.KindNewExpression, ast.KindTaggedTemplateExpression, ast.KindAwaitExpression,
		ast.KindYieldExpression, ast.KindDeleteExpression, ast.KindClassExpression, ast.KindSpreadElement,
		ast.KindSpreadAssignment, ast.KindObjectBindingPattern, ast.KindArrayBindingPattern,
		ast.KindElementAccessExpression, ast.KindForOfStatement, ast.KindForInStatement:
		return true
	case ast.KindPropertyAccessExpression:
		return lowering.accessorName(node.AsPropertyAccessExpression().Name().Text())
	case ast.KindTemplateSpan:
		return !lowering.primitiveTyped(node.AsTemplateSpan().Expression)
	case ast.KindPrefixUnaryExpression:
		unary := node.AsPrefixUnaryExpression()
		if unary.Operator == ast.KindPlusPlusToken || unary.Operator == ast.KindMinusMinusToken {
			return writesStorage(unary.Operand)
		}
		return (unary.Operator == ast.KindPlusToken ||
			unary.Operator == ast.KindMinusToken ||
			unary.Operator == ast.KindTildeToken) && !lowering.primitiveTyped(unary.Operand)
	case ast.KindPostfixUnaryExpression:
		return writesStorage(node.AsPostfixUnaryExpression().Operand)
	case ast.KindBinaryExpression:
		binary := node.AsBinaryExpression()
		if ast.IsAssignmentOperator(binary.OperatorToken.Kind) && writesStorage(binary.Left) {
			return true
		}
		switch binary.OperatorToken.Kind {
		case ast.KindInstanceOfKeyword:
			return true
		case ast.KindEqualsEqualsEqualsToken, ast.KindExclamationEqualsEqualsToken, ast.KindAmpersandAmpersandToken,
			ast.KindBarBarToken, ast.KindQuestionQuestionToken, ast.KindCommaToken, ast.KindInKeyword,
			ast.KindEqualsToken, ast.KindBarBarEqualsToken, ast.KindAmpersandAmpersandEqualsToken,
			ast.KindQuestionQuestionEqualsToken:
			// A write's target is a property access or element access judged on its own, or a name.
			return binary.Left.Kind == ast.KindObjectLiteralExpression ||
				binary.Left.Kind == ast.KindArrayLiteralExpression
		}
		return !lowering.primitiveTyped(binary.Left) || !lowering.primitiveTyped(binary.Right)
	}
	return false
}

// writesStorage is whether a write's target is a property or an element, not a plain name.
func writesStorage(written *ast.Node) bool {
	target := ast.SkipParentheses(written)
	return target.Kind == ast.KindPropertyAccessExpression || target.Kind == ast.KindElementAccessExpression
}

// primitiveTyped is whether every member of node's type is a primitive, whose conversion runs no
// program code.
func (lowering *lowering) primitiveTyped(node *ast.Node) bool {
	of := lowering.checker.GetTypeAtLocation(node)
	members := []*checker.Type{of}
	if of.Flags()&checker.TypeFlagsUnion != 0 {
		members = of.Types()
	}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsPrimitive == 0 {
			return false
		}
	}
	return true
}
