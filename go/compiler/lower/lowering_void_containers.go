package lower

import (
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/go/compiler/load"
)

// refuseVoidContainerRead refuses a use of a value that holds void at a position, unless the use is a
// move (#p7t8tmh, ruled Oct 28 on Language's attack). A discard releases what a void call returns
// where Node keeps it, so `[1, 2].map((i) => mark(i))` holds 1 and 2 on Node and undefined here, and
// `all.includes(undefined)` printed true where Node prints false: the library read the elements. H2
// refuses a read of one void value; this refuses a read of many, made by whatever the container is
// handed to. It judges expressions, not bindings: a call's result, a field or element read, a callback
// parameter, every expression whose type holds void in an element, a type argument, a property or an
// index signature, at any depth. A use not on the list of moves is a read, so a member nobody named
// fails closed, which is how includes got through a list of readers.
//
// The moves: length and any other field read, an element read (each yields a value judged in turn by
// its own type), === and !== on the container, entering a slot whose type keeps every void position
// exactly void, push, pop, shift, unshift, splice, slice and forEach called on it, for...of binding
// its element to a name, flowing on where the whole expression stands, and a discard. A promise adds
// two (#tfycfvw, ruled Oct 28): await, and then and catch with callbacks written in place. Promise.all,
// allSettled and race need no case of their own: the tuple they take keeps each void exactly, so the
// promises enter it as a slot, and the container they yield is judged in turn.
func (lowering *lowering) refuseVoidContainerRead(node *ast.Node) error {
	if node.Kind == ast.KindParenthesizedExpression ||
		!lowering.isExpression(node) ||
		ast.IsDeclarationName(node) ||
		ast.IsAssignmentTarget(node) {
		return nil
	}
	if lowering.generatorStepped(node) {
		return nil // A spread or Array.from never reads a generator's last value (lowering_generators.go).
	}
	if node.Kind == ast.KindExpressionWithTypeArguments {
		return nil // A heritage clause names a type, and holds no value.
	}
	if node.Parent != nil &&
		node.Parent.Kind == ast.KindPropertyAccessExpression &&
		node.Parent.AsPropertyAccessExpression().Name() == node {
		return nil // The access is the use, never the name it reads.
	}
	source := lowering.checker.GetTypeAtLocation(node)
	if source == nil || !lowering.holdsVoid(source) {
		return nil
	}
	role := lowering.voidContainerUse(node, source)
	if role == "" {
		return nil
	}
	return &Refused{
		Where: lowering.program.Where(node),
		What:  "a read of a void container's elements, " + role,
		Fix:   "keep the values with a non-void return type, or discard them with forEach (adamic/no-void-read)",
	}
}

func init() {
	refusalRules.register(3260, "refuseVoidContainerRead", (*lowering).refuseVoidContainerRead)
}

// voidContainerMethods are the members that read no element of the container they're called on: they
// add values, remove them, copy a run of them into another container of the same type, or hand each to
// a callback whose parameter is judged as any void value is.
var voidContainerMethods = map[string]bool{
	"push":    true,
	"pop":     true,
	"shift":   true,
	"unshift": true,
	"splice":  true,
	"slice":   true,
	"forEach": true,
}

// voidContainerUse is what the place node stands in does with the container it holds, or "" for a move.
func (lowering *lowering) voidContainerUse(node *ast.Node, source *checker.Type) string {
	site := node
	for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {
		site = site.Parent
	}
	parent := site.Parent
	if parent == nil {
		return "as a value"
	}
	if discarded(site) {
		return ""
	}
	switch parent.Kind {
	case ast.KindForStatement:
		return "as a loop condition"
	case ast.KindPropertyAccessExpression:
		access := parent.AsPropertyAccessExpression()
		return lowering.voidContainerMember(
			parent,
			source,
			lowering.checker.GetSymbolAtLocation(parent),
			access.Name().Text(),
		)
	case ast.KindElementAccessExpression:
		if parent.AsElementAccessExpression().Expression != site {
			return "as an index"
		}
		argument := parent.AsElementAccessExpression().ArgumentExpression
		if lowering.checker.GetTypeAtLocation(argument).Flags()&checker.TypeFlagsNumberLike != 0 {
			return lowering.voidElementRead(parent, "an element read")
		}
		symbol := lowering.checker.GetSymbolAtLocation(argument)
		name := "a computed member"
		if symbol != nil {
			name = symbol.Name()
		}
		return lowering.voidContainerMember(parent, source, symbol, name)
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindEqualsEqualsEqualsToken, ast.KindExclamationEqualsEqualsToken:
			return "" // Identity reads no element.
		case ast.KindCommaToken:
			return lowering.voidContainerFlows(parent)
		case ast.KindAmpersandAmpersandToken, ast.KindBarBarToken, ast.KindQuestionQuestionToken:
			if binary.Right == site {
				return lowering.voidContainerFlows(parent)
			}
		case ast.KindEqualsToken:
			return lowering.voidContainerSlot(
				source,
				lowering.checker.GetTypeAtLocation(binary.Left),
				"an assigned value",
			)
		}
		return "as an operand of " + scanner.TokenToString(binary.OperatorToken.Kind)
	case ast.KindConditionalExpression:
		if parent.AsConditionalExpression().Condition == site {
			return "as a condition"
		}
		return lowering.voidContainerFlows(parent)
	case ast.KindArrayLiteralExpression, ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment:
		// The literal holding it is judged in turn by its own type.
		literal := parent
		if parent.Kind != ast.KindArrayLiteralExpression {
			literal = parent.Parent
		}
		return lowering.voidContainerFlows(literal)
	case ast.KindAwaitExpression, ast.KindNonNullExpression:
		return lowering.voidContainerFlows(parent)
	case ast.KindAsExpression, ast.KindSatisfiesExpression:
		if role := lowering.voidContainerSlot(
			source,
			lowering.checker.GetTypeAtLocation(parent),
			"an assertion's operand",
		); role != "" {
			return role
		}
		return lowering.voidContainerFlows(parent)
	case ast.KindVariableDeclaration, ast.KindParameter, ast.KindPropertyDeclaration, ast.KindBindingElement:
		name := parent.Name()
		if name == nil || name.Kind != ast.KindIdentifier {
			return "as a destructured value"
		}
		return lowering.voidContainerSlot(source, lowering.checker.GetTypeAtLocation(name), "a binding's initializer")
	case ast.KindReturnStatement:
		return lowering.voidContainerReturn(source, ast.GetContainingFunction(parent))
	case ast.KindArrowFunction:
		if parent.Body() == site {
			return lowering.voidContainerReturn(source, parent)
		}
	case ast.KindForOfStatement:
		statement := parent.AsForInOrOfStatement()
		if statement.Expression != site {
			break
		}
		// Each element is bound to a name typed as the element is, and judged there.
		if initializer := statement.Initializer; initializer != nil &&
			initializer.Kind == ast.KindVariableDeclarationList {
			declarations := initializer.AsVariableDeclarationList().Declarations.Nodes
			if len(declarations) == 1 && declarations[0].Name().Kind == ast.KindIdentifier {
				return ""
			}
		}
		return "as a for...of source bound to an existing name or a pattern"
	case ast.KindCallExpression, ast.KindNewExpression:
		if parent.Kind == ast.KindCallExpression && parent.AsCallExpression().Expression == site ||
			parent.Kind == ast.KindNewExpression && parent.AsNewExpression().Expression == site {
			// Calling or constructing reads none of the callee's own fields; its body is judged
			// where it's written.
			return ""
		}
		return lowering.voidContainerSlot(source, lowering.argumentSlot(parent, site), "an argument")
	case ast.KindSpreadElement, ast.KindSpreadAssignment:
		return "as a spread"
	case ast.KindTemplateSpan:
		return "as a template literal part"
	case ast.KindTypeOfExpression:
		return "as typeof's operand"
	}
	return "as a value"
}

// discarded is whether the value site stands for (parentheses already climbed) is thrown away where it
// stands: an expression statement, void's operand, a for statement's initializer or incrementor, or a
// comma's left operand. The void-container classifier takes a discard as a move, and the promise
// discard rule (lowering_promise_into_void.go) refuses a promise thrown away there, so both read one list.
func discarded(site *ast.Node) bool {
	parent := site.Parent
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindExpressionStatement, ast.KindVoidExpression:
		return true
	case ast.KindForStatement:
		statement := parent.AsForStatement()
		return statement.Initializer == site || statement.Incrementor == site
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		return binary.OperatorToken.Kind == ast.KindCommaToken && binary.Left == site
	}
	return false
}

// voidContainerMember judges a member read off a container: a field or an accessor is a read of that
// one value, judged by its own type, and a method is a read of the elements unless it is on the list
// and called.
func (lowering *lowering) voidContainerMember(
	access *ast.Node,
	receiver *checker.Type,
	symbol *ast.Symbol,
	name string,
) string {
	if symbol == nil {
		return "through " + name
	}
	if symbol.Flags()&ast.SymbolFlagsMethod == 0 {
		return lowering.voidElementRead(access, "a field read")
	}
	promised := (name == "then" || name == "catch") && lowering.isLibraryType(receiver, "Promise")
	if !voidContainerMethods[name] && !promised || !called(access) {
		return "through " + name + lowering.voidMethodReads(receiver, symbol, name)
	}
	call := access
	for call.Parent.Kind == ast.KindParenthesizedExpression {
		call = call.Parent
	}
	call = call.Parent
	switch {
	case name == "forEach":
		return lowering.voidCallbackParameters(call, name, 1)
	case promised:
		return lowering.voidCallbackParameters(call, name, 2)
	}
	if name == "pop" || name == "shift" {
		return lowering.voidElementRead(call, name)
	}
	return ""
}

// voidElementRead judges what a field read, an element read, pop or shift hands out. A container or an
// exactly void value is judged in turn, by this rule or by H2's. A union that holds void came from a
// void position (a tuple read at a computed index, or one member of a union of containers), so it is a
// void read wherever it's read, even beside undefined, and only a discard keeps it.
func (lowering *lowering) voidElementRead(read *ast.Node, what string) string {
	element := lowering.checker.GetTypeAtLocation(read)
	if element == nil || element.Flags()&checker.TypeFlagsUnion == 0 {
		return ""
	}
	for _, member := range element.Types() {
		if lowering.isVoidValue(member) {
			if role := lowering.voidReadRole(read); role != "" {
				return "through " + what + " whose value is read as " + role
			}
			return ""
		}
	}
	return ""
}

// voidCallbackParameters keeps forEach, then and catch moves only for callbacks written in place whose
// parameters keep the types the method hands them: each is then judged where it's read. A function
// named instead of written, or a parameter typed wider, would read the elements unseen. The first
// callbacks arguments are the callbacks, and then's and catch's may be passed as undefined or null.
func (lowering *lowering) voidCallbackParameters(call *ast.Node, method string, callbacks int) string {
	for position, argument := range call.AsCallExpression().Arguments.Nodes {
		if position >= callbacks {
			break
		}
		callback := ast.SkipParentheses(argument)
		if method != "forEach" && lowering.checker.GetTypeAtLocation(
			callback,
		).Flags()&^(checker.TypeFlagsUndefined|checker.TypeFlagsNull) == 0 {
			continue
		}
		if callback.Kind != ast.KindArrowFunction && callback.Kind != ast.KindFunctionExpression {
			return "through " + method + " with a callback not written in place"
		}
		expected := lowering.argumentSlot(call, argument)
		if expected != nil {
			expected = lowering.checker.GetNonNullableType(expected)
		}
		var signatures []*checker.Signature
		if expected != nil {
			signatures = lowering.checker.GetSignaturesOfType(expected, checker.SignatureKindCall)
		}
		if len(signatures) != 1 {
			return "through " + method + " with a callback whose type can't be read"
		}
		for index, parameter := range callback.Parameters() {
			name := parameter.Name()
			if name == nil ||
				name.Kind != ast.KindIdentifier ||
				parameter.AsParameterDeclaration().DotDotDotToken != nil {
				return "through " + method + "'s callback parameter " + strconv.Itoa(index) + ", destructured or rest"
			}
			if !lowering.voidKeepsPosition(
				lowering.checker.GetTypeAtPosition(signatures[0], index),
				lowering.checker.GetTypeAtLocation(name),
				0,
				map[[2]*checker.Type]bool{},
			) {
				return "through " + method + "'s callback parameter " + name.Text() + ", typed wider"
			}
		}
	}
	return ""
}

// voidContainerFlows is a move when the expression the container flows into is judged in turn: it
// holds void itself, or it is a single void value H2 judges.
func (lowering *lowering) voidContainerFlows(whole *ast.Node) string {
	if whole != nil {
		if flowed := lowering.checker.GetTypeAtLocation(
			whole,
		); flowed != nil && (lowering.isVoidValue(flowed) || lowering.holdsVoid(flowed)) {
			return ""
		}
	}
	return "as a value seen without its void"
}

func (lowering *lowering) voidContainerSlot(source, target *checker.Type, role string) string {
	if target == nil || !lowering.voidKeeps(source, target, 0, map[[2]*checker.Type]bool{}) {
		return "as " + role
	}
	return ""
}

// voidContainerReturn compares what a function returns with its return type, or for an async function
// with either its promise or what that resolves to.
func (lowering *lowering) voidContainerReturn(source *checker.Type, function *ast.Node) string {
	if function == nil || !ast.IsFunctionLike(function) {
		return "as a returned value"
	}
	signature := lowering.checker.GetSignatureFromDeclaration(function)
	if signature == nil {
		return "as a returned value"
	}
	returns := lowering.checker.GetReturnTypeOfSignature(signature)
	if ast.HasSyntacticModifier(function, ast.ModifierFlagsAsync) &&
		lowering.voidContainerSlot(source, checker.CheckerGetAwaitedType(lowering.checker, returns), "") == "" {
		return ""
	}
	return lowering.voidContainerSlot(source, returns, "a returned value")
}

// argumentSlot is the instantiated parameter type argument enters, or nil, or the slot a caller set for
// it (slotSet).
func (lowering *lowering) argumentSlot(call, argument *ast.Node) *checker.Type {
	if lowering.slotSet(argument) {
		return lowering.slotType(argument)
	}
	signature := lowering.checker.GetResolvedSignature(call)
	if signature == nil {
		return nil
	}
	var arguments []*ast.Node
	if call.Kind == ast.KindCallExpression {
		arguments = call.AsCallExpression().Arguments.Nodes
	} else if call.AsNewExpression().Arguments != nil {
		arguments = call.AsNewExpression().Arguments.Nodes
	}
	for index, each := range arguments {
		if each == argument {
			return lowering.checker.GetTypeAtPosition(signature, index)
		}
	}
	return nil
}

// holdsVoid is whether a value of type holds void at a position: an element, a type argument, a
// property or an index signature, at any depth, and a type parameter holds what its constraint
// holds. A function's return isn't a position (calling one is H2's), and neither is a member of a
// union: void | X is the union ruling's. A primitive brand
// (`string & { __escapedIdentifier: void }`) holds nothing, since a primitive has no own property.
func (lowering *lowering) holdsVoid(subjectType *checker.Type) bool {
	if held, known := lowering.voidHolders[subjectType]; known {
		return held
	}
	visited := map[*checker.Type]bool{}
	held := lowering.holdsVoidWalk(subjectType, visited)
	if lowering.voidHolders == nil {
		lowering.voidHolders = map[*checker.Type]bool{}
	}
	if held {
		lowering.voidHolders[subjectType] = true
	} else {
		// Nothing the walk reached holds void, or it would have said so: every type it visited is settled.
		for visit := range visited {
			lowering.voidHolders[visit] = false
		}
	}
	return held
}

// holdsVoidWalk is holdsVoid's walk of subjectType.
//
// Mutates: visited is the walk's set of types already reached, shared with every call it makes, which holdsVoid
// reads afterwards to settle every type the walk reached.
func (lowering *lowering) holdsVoidWalk(subjectType *checker.Type, visited map[*checker.Type]bool) bool {
	if subjectType == nil || visited[subjectType] {
		return false
	}
	if exactly, bound := lowering.voidBound[subjectType]; bound {
		// Inside a generic instantiated at void (#p7t8tmh, part 2): a parameter bound to a type holding
		// void holds it, and one bound to void itself is a void value, a position but no holder.
		return !exactly
	}
	if held, known := lowering.voidHolders[subjectType]; known {
		return held
	}
	visited[subjectType] = true
	position := func(inside *checker.Type) bool {
		return inside != nil && (lowering.isVoidValue(inside) || lowering.holdsVoidWalk(inside, visited))
	}
	switch {
	case subjectType.Flags()&checker.TypeFlagsUnion != 0:
		for _, member := range subjectType.Types() {
			if lowering.holdsVoidWalk(member, visited) {
				return true
			}
		}
		return false
	case subjectType.Flags()&checker.TypeFlagsIntersection != 0:
		for _, member := range subjectType.Types() {
			if member.Flags()&(checker.TypeFlagsStringLike|checker.TypeFlagsNumberLike|checker.TypeFlagsBooleanLike|
				checker.TypeFlagsBigIntLike|checker.TypeFlagsESSymbolLike|checker.TypeFlagsVoid|
				checker.TypeFlagsUndefined) != 0 {
				return false
			}
		}
		for _, member := range subjectType.Types() {
			if lowering.holdsVoidWalk(member, visited) {
				return true
			}
		}
		return false
	case subjectType.Flags()&checker.TypeFlagsTypeParameter != 0:
		// A type parameter holds what its constraint holds. this is one, the class's polymorphic this
		// type, constrained by the instance type: in a class whose field holds void, this holds it
		// too, so JSON.stringify(this) in a constructor is judged as the instance would be (Lower, on
		// #p7t8tmh). A T extends void[] really is a holder at every instantiation.
		return lowering.holdsVoidWalk(lowering.checker.GetBaseConstraintOfType(subjectType), visited)
	case subjectType.Flags()&checker.TypeFlagsObject == 0:
		return false
	}
	if subjectType.ObjectFlags()&checker.ObjectFlagsReference != 0 && subjectType.Target() != nil {
		for _, argument := range lowering.checker.GetTypeArguments(subjectType) {
			if position(argument) {
				return true
			}
		}
	}
	for _, info := range lowering.checker.GetIndexInfosOfType(subjectType) {
		if position(checker.CheckerGetIndexTypeOfType(lowering.checker, subjectType, info.KeyType())) {
			return true
		}
	}
	constructs := len(lowering.checker.GetSignaturesOfType(subjectType, checker.SignatureKindConstruct)) > 0
	for _, property := range lowering.checker.GetPropertiesOfType(subjectType) {
		// A method's type is a function, and a function's return isn't a position. A class's
		// prototype is typed as an instance but holds no field's value: fields live on instances.
		if property.Flags()&ast.SymbolFlagsMethod == 0 &&
			!(constructs && property.Name() == "prototype") &&
			position(lowering.checker.GetTypeOfSymbol(property)) {
			return true
		}
	}
	return false
}

// voidKeeps is whether a slot of type target keeps every position where source holds void exactly
// void, so that what enters it is still judged as a void container wherever it's used. Anything it
// can't show keeps them is false: a union of more than one container, a property the target drops, a
// type parameter, any, unknown.
//
// Mutates: seen is the walk's set of pairs already weighed, shared with every call it makes so a cycle is weighed
// once.
func (lowering *lowering) voidKeeps(source, target *checker.Type, depth int, seen map[[2]*checker.Type]bool) bool {
	if source == target {
		return true
	}
	if source == nil || target == nil || depth >= 32 {
		return false
	}
	if !lowering.holdsVoid(source) {
		return true
	}
	pair := [2]*checker.Type{source, target}
	if seen[pair] {
		return true // A cycle that has kept every position so far keeps them.
	}
	seen[pair] = true
	if source.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range source.Types() {
			if !lowering.voidKeeps(member, target, depth+1, seen) {
				return false
			}
		}
		return true
	}
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		// An optional slot is the one union that keeps the container whole.
		var kept *checker.Type
		for _, member := range target.Types() {
			if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0 {
				continue
			}
			if kept != nil {
				return false
			}
			kept = member
		}
		return kept != nil && lowering.voidKeeps(source, kept, depth+1, seen)
	}
	if source.Flags()&checker.TypeFlagsObject == 0 || target.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	if lowering.isArrayType(source) ||
		checker.IsTupleType(source) ||
		lowering.isArrayType(target) ||
		checker.IsTupleType(target) {
		if !(lowering.isArrayType(source) || checker.IsTupleType(source)) ||
			!(lowering.isArrayType(target) || checker.IsTupleType(target)) {
			return false
		}
		if checker.IsTupleType(source) {
			targets := lowering.checker.GetTypeArguments(target)
			for index, inside := range lowering.checker.GetTypeArguments(source) {
				to := lowering.checker.GetNumberIndexType(target)
				if checker.IsTupleType(target) {
					if index >= len(targets) {
						return false
					}
					to = targets[index]
				}
				if !lowering.voidKeepsPosition(inside, to, depth+1, seen) {
					return false
				}
			}
			return true
		}
		return !checker.IsTupleType(target) && lowering.voidKeepsPosition(
			lowering.checker.GetNumberIndexType(source),
			lowering.checker.GetNumberIndexType(target),
			depth+1,
			seen,
		)
	}
	if source.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		target.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		source.Target() != nil &&
		source.Target() == target.Target() {
		targets := lowering.checker.GetTypeArguments(target)
		for index, inside := range lowering.checker.GetTypeArguments(source) {
			if index >= len(targets) || !lowering.voidKeepsPosition(inside, targets[index], depth+1, seen) {
				return false
			}
		}
		return true
	}
	for _, info := range lowering.checker.GetIndexInfosOfType(source) {
		if from := checker.CheckerGetIndexTypeOfType(
			lowering.checker,
			source,
			info.KeyType(),
		); lowering.holdsPosition(from) {
			to := checker.CheckerGetIndexTypeOfType(lowering.checker, target, info.KeyType())
			if to == nil || !lowering.voidKeepsPosition(from, to, depth+1, seen) {
				return false
			}
		}
	}
	for _, property := range lowering.checker.GetPropertiesOfType(source) {
		if property.Flags()&ast.SymbolFlagsMethod != 0 {
			continue
		}
		from := lowering.checker.GetTypeOfSymbol(property)
		if !lowering.holdsPosition(from) {
			continue
		}
		// A target that drops the property still hands the whole value to whatever reads it.
		to := lowering.checker.GetTypeOfPropertyOfType(target, property.Name())
		if to == nil || !lowering.voidKeepsPosition(from, to, depth+1, seen) {
			return false
		}
	}
	return true
}

// holdsPosition is whether a position's type is void or holds void.
func (lowering *lowering) holdsPosition(inside *checker.Type) bool {
	return inside != nil && (lowering.isVoidValue(inside) || lowering.holdsVoid(inside))
}

// voidKeepsPosition is voidKeeps for one position: exactly void stays exactly void.
func (lowering *lowering) voidKeepsPosition(from, to *checker.Type, depth int, seen map[[2]*checker.Type]bool) bool {
	if from == nil || !lowering.holdsPosition(from) {
		return true
	}
	if lowering.isVoidValue(from) {
		// A void value keeps only an exactly void slot, and a type parameter bound to void only its own.
		return to != nil && (to == from || from.Flags() == checker.TypeFlagsVoid && to.Flags() == checker.TypeFlagsVoid)
	}
	return lowering.voidKeeps(from, to, depth, seen)
}

// isVoidValue is whether a value of type `subjectType` is a void value: void itself, or inside a generic
// instantiated at void, a type parameter bound to exactly void.
func (lowering *lowering) isVoidValue(subjectType *checker.Type) bool {
	return subjectType != nil && (subjectType.Flags() == checker.TypeFlagsVoid || lowering.voidBound[subjectType])
}

// voidMethodReads says, for a method written in the program with a body, what holds the void and what
// the method does with it (Adamic, on #p7t8tmh): `Cell<void>` holds it in its type argument, and show
// reads it in its body. The call stays refused, since a method is no move: dispatch can reach an
// override, and a body is judged where it is. When the receiver is a generic class, the method's own
// body is judged with the class's type parameters bound, which finds the read cheaply.
func (lowering *lowering) voidMethodReads(receiver *checker.Type, symbol *ast.Symbol, name string) string {
	if symbol == nil || len(symbol.Declarations()) != 1 {
		return ""
	}
	method := symbol.Declarations()[0]
	if method.Kind != ast.KindMethodDeclaration ||
		method.Body() == nil ||
		load.IsLibrary(ast.GetSourceFileOfNode(method)) {
		return ""
	}
	said := ": " +
		lowering.checker.TypeToString(receiver) +
		" holds void in " +
		lowering.voidHolding(receiver) +
		", and " +
		name +
		" reads it"
	class := method.Parent
	if class == nil || len(class.TypeParameters()) == 0 || receiver.ObjectFlags()&checker.ObjectFlagsReference == 0 {
		return said
	}
	arguments := lowering.checker.GetTypeArguments(receiver)
	voidBound := map[*checker.Type]bool{}
	for index, parameter := range class.TypeParameters() {
		if index >= len(arguments) {
			break
		}
		if arguments[index].Flags() == checker.TypeFlagsVoid {
			voidBound[lowering.checker.GetTypeAtLocation(parameter.Name())] = true
		} else if lowering.holdsVoid(arguments[index]) {
			voidBound[lowering.checker.GetTypeAtLocation(parameter.Name())] = false
		}
	}
	if len(voidBound) == 0 || lowering.voidMessageMethods[method] {
		// A method already being judged for a message (a method reaching itself through a receiver
		// typed by its own class, or a pair doing so) is said without its site: judging it again would
		// never end (Lower, on #p7t8tmh).
		return said
	}
	if lowering.voidMessageMethods == nil {
		lowering.voidMessageMethods = map[*ast.Node]bool{}
	}
	lowering.voidMessageMethods[method] = true
	outerBound, outerHolders := lowering.voidBound, lowering.voidHolders
	lowering.voidBound, lowering.voidHolders = voidBound, map[*checker.Type]bool{}
	read, role := lowering.genericVoidRead(method)
	lowering.voidBound, lowering.voidHolders = outerBound, outerHolders
	delete(lowering.voidMessageMethods, method)
	if read == nil {
		return said
	}
	return said + " at " + lowering.program.Where(read) + " " + role
}

// voidHolding names the first place type holds void: an element, a type argument, a field or an index
// signature.
func (lowering *lowering) voidHolding(subjectType *checker.Type) string {
	holds := func(inside *checker.Type) bool { return lowering.isVoidValue(inside) || lowering.holdsVoid(inside) }
	if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range subjectType.Types() {
			if lowering.holdsVoid(member) {
				return lowering.voidHolding(member)
			}
		}
	}
	if lowering.isArrayType(subjectType) || checker.IsTupleType(subjectType) {
		return "its elements"
	}
	if subjectType.ObjectFlags()&checker.ObjectFlagsReference != 0 && subjectType.Target() != nil {
		for index, argument := range lowering.checker.GetTypeArguments(subjectType) {
			if holds(argument) {
				return "its type argument " +
					strconv.Itoa(index+1) +
					" (" +
					lowering.checker.TypeToString(argument) +
					")"
			}
		}
	}
	for _, property := range lowering.checker.GetPropertiesOfType(subjectType) {
		if property.Flags()&ast.SymbolFlagsMethod == 0 && holds(lowering.checker.GetTypeOfSymbol(property)) {
			return "field " + property.Name()
		}
	}
	return "an index signature"
}
