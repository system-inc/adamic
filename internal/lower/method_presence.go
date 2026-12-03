package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// A method read whose only consumer tests for it is an observation, not a detach (#4q1b2er): the
// operand of typeof or of !, a condition (the test of if, while, do...while, for, and of ?:), the
// left of &&, whose falsy left would be the whole value, while a method value is never falsy, so
// nothing detached escapes it, and the right of an && that is itself tested for truthiness alone
// (truthinessOnly, road P), which lowers to a boolean (methodPresenceAndRight). tsc probes its host this way (`typeof
// Object.setPrototypeOf === "function"`, `if (array.fill)`, `if (ch.repeat)`). Every other consumer keeps the method
// value and stays refused as a method read as a value (methodValueRefusal): ||, ??, an arm of ?:, an assignment
// or an initializer, an argument, a return, an alias and a comma operand.
//
// Only a method each of whose declarations is a method declaration or signature with no question
// token is admitted, and its answer is a constant only where the receiver's construction proves the
// method there: a library global's library method (Object.setPrototypeOf), a library method on a value
// Adamic holds as its own array or string (array.fill, ch.repeat), a program class's method on a
// receiver of that class's type, and a method a host object's registration names on a receiver
// hostOrigin proves is that host object by how it was made (#q9nfg88, tsc's tryGetPerformanceHooks).
// A required structural method tested for truthiness reads its slot, including absence. Its receiver
// can be a checked view or a host object. Structural typeof remains unproven. The library cases are true
// only because load pins every program to lib.es2024.d.ts (load.go's compilerOptions): a bundled
// declaration is then one Node 24 has, where lib.es2026's Math.sumPrecise and Uint8Array.fromBase64,
// say, are not (TestMethodPresenceLibraryStopsAtES2024 goes red if the pin moves). And all three rest
// on the stops that keep a method from being taken off such a receiver, Object.defineProperty,
// Object.setPrototypeOf, Object.assign, Reflect.set, a write and a delete
// (TestMethodPresenceRestsOnTheseStops). The constant comes once the
// receiver is evaluated, once, for its effects. Through ?. the receiver may be missing, and its
// presence is the answer. An optional method (m?(): T) is never a
// constant, since nothing proves it there: its presence test is read off its slot as it runs, the way
// an optional function-typed field's is (property), and stops where its receiver may hold anything but
// a plain object literal (optionalMemberPresenceTest, #p2n17c4 shape 1).

// methodPresenceTest reports whether node reads a method that is always there only to test for it.
// A read the library observations already admit (typeof String.raw, typeof Array.prototype.map,
// typeof performance.now) keeps the lowering it has.
func (lowering *lowering) methodPresenceTest(node *ast.Node) bool {
	if node.Kind != ast.KindPropertyAccessExpression || !lowering.alwaysPresentMethod(node) || !presenceConsumer(node) {
		return false
	}
	return !lowering.stringMethodObservation(node) &&
		!lowering.libraryArrayObservedMethod(node) &&
		!lowering.nodeProcessMethodObservation(node)
}

// alwaysPresentMethod reports whether a property access reads a method every declaration of which is a
// method declaration or signature that isn't optional.
func (lowering *lowering) alwaysPresentMethod(node *ast.Node) bool {
	symbol := lowering.checker.GetSymbolAtLocation(node)
	if symbol == nil || len(symbol.Declarations) == 0 {
		return false
	}
	for _, declaration := range symbol.Declarations {
		if declaration.Kind != ast.KindMethodDeclaration && declaration.Kind != ast.KindMethodSignature ||
			ast.HasQuestionToken(declaration) {
			return false
		}
	}
	return true
}

// presenceConsumer reports whether what consumes node, through any parentheses around it, only tests
// it: typeof, the left of &&, or any position truthinessOnly names, the right of an && among them.
func presenceConsumer(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	parent := outer.Parent
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindTypeOfExpression:
		return true
	case ast.KindBinaryExpression:
		if parent.AsBinaryExpression().OperatorToken.Kind == ast.KindAmpersandAmpersandToken &&
			parent.AsBinaryExpression().Left == outer {
			return true
		}
	}
	return truthinessOnly(outer)
}

// truthinessOnly reports whether node's value, through any parentheses around it, is used only for its
// truthiness: the test of if, while, do...while, for or ?:, the operand of !, or either operand of an &&
// whose own value is used only so (road P, #p2n17c4: rulings.md:117 applied to one more position, Compiler
// on Nov 13). An && tested that way tests its right for truthiness too, so its right is a presence read,
// and the rule is recursive: if (a && b && h.m) and if (a && (b && h.m)) both qualify. typeof isn't such
// a position, since it names the && value's type, and neither is the left of an && whose value is used:
// its falsy left is that value. So const v = flag && h.m, a return, an argument, typeof (flag && h.m) and
// the right of || all keep the value, and stay refused.
func truthinessOnly(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	parent := outer.Parent
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindPrefixUnaryExpression:
		return parent.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken
	case ast.KindIfStatement:
		return parent.AsIfStatement().Expression == outer
	case ast.KindWhileStatement:
		return parent.AsWhileStatement().Expression == outer
	case ast.KindDoStatement:
		return parent.AsDoStatement().Expression == outer
	case ast.KindForStatement:
		return parent.AsForStatement().Condition == outer
	case ast.KindConditionalExpression:
		return parent.AsConditionalExpression().Condition == outer
	case ast.KindBinaryExpression:
		return parent.AsBinaryExpression().OperatorToken.Kind == ast.KindAmpersandAmpersandToken &&
			truthinessOnly(parent)
	}
	return false
}

// nullishComparisonOnly reports whether === or !== compares node with a literal null or the
// global undefined, through any parentheses on either operand. Loose == and !=, any other
// literal, and a shadowed undefined leave the weak read subject to its declared field type.
func (lowering *lowering) nullishComparisonOnly(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	parent := outer.Parent
	if parent == nil || parent.Kind != ast.KindBinaryExpression {
		return false
	}
	binary := parent.AsBinaryExpression()
	if binary.OperatorToken.Kind != ast.KindEqualsEqualsEqualsToken &&
		binary.OperatorToken.Kind != ast.KindExclamationEqualsEqualsToken {
		return false
	}
	other := binary.Right
	if outer == binary.Right {
		other = binary.Left
	}
	other = ast.SkipParentheses(other)
	return other.Kind == ast.KindNullKeyword ||
		undefinedIdentifier(other) && lowering.valueSymbol(other) == lowering.checker.GetUndefinedSymbol()
}

// methodPresenceRead keeps the receiver's effects and the runtime presence result when needed.
// present is nil when construction has already proved the method is there.
type methodPresenceRead struct {
	effects []ir.Statement
	present ir.Expression
}

// then is result after the receiver's effects.
func (read methodPresenceRead) then(result ir.Expression) ir.Expression {
	if len(read.effects) == 0 {
		return result
	}
	return ir.Effects{Body: read.effects, Result: result}
}

// methodPresenceUnproven is what a presence test stops as where nothing about how the receiver was made
// proves the method there.
const methodPresenceUnproven = "a presence test of a method whose presence the receiver's construction doesn't prove; a view or host value has to read it"

// methodPresence lowers operand's receiver when operand is a method read only to test for it; handled
// is false for any other operand, which its consumer lowers as it always has.
func (lowering *lowering) methodPresence(
	operand *ast.Node,
) (read methodPresenceRead, handled bool, methodPresenceError error) {
	node := ast.SkipParentheses(operand)
	// A required field read through a checked view only to test for it (view_field_presence.go).
	if present, handled, viewFieldPresenceError := lowering.viewFieldPresence(node, false); handled {
		return methodPresenceRead{present: present}, true, viewFieldPresenceError
	}
	if !lowering.methodPresenceTest(node) {
		return methodPresenceRead{}, false, nil
	}
	access := node.AsPropertyAccessExpression()
	receiver := ast.SkipParentheses(access.Expression)
	if access.QuestionDotToken == nil && node.Flags&ast.NodeFlagsOptionalChain != 0 {
		// The rest of a chain after a ?., which short-circuits with it, as property stops it.
		return methodPresenceRead{}, true, lowering.notYet(
			node,
			"a presence test of a method at the end of an optional chain longer than one step",
		)
	}
	if receiver.Kind == ast.KindSuperKeyword {
		return methodPresenceRead{}, true, lowering.notYet(node, "a presence test of a method read through super")
	}
	library := lowering.libraryDeclaredMethod(node)
	if access.QuestionDotToken == nil && lowering.libraryGlobalReceiver(receiver) {
		if !library {
			return methodPresenceRead{}, true, lowering.notYet(node, methodPresenceUnproven)
		}
		// Object, Array, Math: reading a library global has no effects, and Object isn't a value Adamic
		// holds (libraryGlobalValue), so there is nothing to evaluate.
		return methodPresenceRead{}, true, nil
	}
	class := lowering.programClassMethod(node)
	// A method declared on a program's interface is there when every value the receiver can hold is
	// a host object whose registration names it as a method, as a class's is on its instance.
	host := !class && !library && lowering.hostOriginMethod(node)
	if !class && !library && !host {
		if !lowering.requiredStructuralMethod(node) || lowering.objectPrototypeName(access.Name().Text()) {
			return methodPresenceRead{}, true, lowering.notYet(node, methodPresenceUnproven)
		}
		for outer := node; outer.Parent != nil; outer = outer.Parent {
			if outer.Parent.Kind == ast.KindTypeOfExpression {
				return methodPresenceRead{}, true, lowering.notYet(node, methodPresenceUnproven)
			}
			if outer.Parent.Kind != ast.KindParenthesizedExpression {
				break
			}
		}
		value, expressionError := lowering.expression(access.Expression)
		if expressionError != nil {
			return methodPresenceRead{}, true, expressionError
		}
		if value.Type() != ir.Object {
			return methodPresenceRead{}, true, lowering.notYet(node, methodPresenceUnproven)
		}
		return methodPresenceRead{present: ir.Property{
			Object: value, Name: lowering.fieldName(access.Name()), Of: ir.Boolean,
			Optional: lowering.questionDot(node), MethodTruthiness: true,
		}}, true, nil
	}
	value, expressionError := lowering.expression(access.Expression)
	if expressionError != nil {
		return methodPresenceRead{}, true, expressionError
	}
	if !class && !host && value.Type() != ir.Array && value.Type() != ir.String {
		// A library method on an object Adamic didn't build as its own array or string: a Map, a host
		// value, a view. Only the object itself can say whether it has the method.
		return methodPresenceRead{}, true, lowering.notYet(node, methodPresenceUnproven)
	}
	if class {
		lowering.notePrototypeMemberUse(node, value)
	}
	if access.QuestionDotToken == nil {
		return methodPresenceRead{effects: []ir.Statement{ir.Evaluate{Value: value}}}, true, nil
	}
	switch value.Type() {
	case ir.Object, ir.Array:
		// An object or an array is falsy only when it's missing (combine's && says why), so its
		// truthiness is ?.'s nullish test, on the receiver's one evaluation.
		return methodPresenceRead{present: ir.Truthy{Value: value}}, true, nil
	}
	return methodPresenceRead{}, true, lowering.notYet(
		node,
		"a presence test of a method read through ?. on a "+typeName(value.Type()),
	)
}

// requiredStructuralMethod identifies required method signatures in the program.
func (lowering *lowering) requiredStructuralMethod(node *ast.Node) bool {
	symbol := lowering.checker.GetSymbolAtLocation(node)
	if symbol == nil || len(symbol.Declarations) == 0 {
		return false
	}
	for _, declaration := range symbol.Declarations {
		file := ast.GetSourceFileOfNode(declaration)
		if declaration.Kind != ast.KindMethodSignature || ast.HasQuestionToken(declaration) ||
			load.IsLibrary(file) || load.IsNodeLibrary(file) || load.IsPrelude(file) {
			return false
		}
	}
	return true
}

// libraryDeclaredMethod reports whether every declaration of the method node reads is TypeScript's
// bundled library's.
func (lowering *lowering) libraryDeclaredMethod(node *ast.Node) bool {
	symbol := lowering.checker.GetSymbolAtLocation(node)
	if symbol == nil || len(symbol.Declarations) == 0 {
		return false
	}
	for _, declaration := range symbol.Declarations {
		if !load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
			return false
		}
	}
	return true
}

// programClassMethod reports whether node reads, off a receiver whose type is one of the program's own
// classes, a method each declaration of which is a class's method with a body: what callOrMethod calls
// directly on such a receiver, by the class's own method. A value of a class type is never a view (every
// view's target is an object type no class is, interfaceCast to speculation), and a cast to one is
// checked by the class's identity (checkedClassCast), so such a receiver is an instance, and the method
// is on its prototype. this is read as its class, the constraint of its polymorphic this type.
func (lowering *lowering) programClassMethod(node *ast.Node) bool {
	receiver := ast.SkipParentheses(node.AsPropertyAccessExpression().Expression)
	proven := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(receiver)))
	if receiver.Kind == ast.KindThisKeyword && proven.Flags()&checker.TypeFlagsTypeParameter != 0 {
		if constraint := lowering.checker.GetBaseConstraintOfType(proven); constraint != nil {
			proven = constraint
		}
	}
	if !isClassInstance(proven) {
		return false
	}
	symbol := lowering.checker.GetSymbolAtLocation(node)
	if symbol == nil || len(symbol.Declarations) == 0 {
		return false
	}
	for _, declaration := range symbol.Declarations {
		class := declaration.Parent
		if declaration.Kind != ast.KindMethodDeclaration ||
			declaration.Body() == nil ||
			class == nil ||
			class.Name() == nil {
			return false
		}
		if _, known := lowering.classes[lowering.symbol(class.Name())]; !known {
			return false
		}
	}
	return true
}

// tsc's tryGetPerformanceHooks tests `typeof performance.now === "function"` on a local it destructures
// from tryGetPerformance's literal, which holds the routed performance binding or node:perf_hooks'
// export, while the checker types it by tsc's own Performance interface (#q9nfg88). That type proves
// nothing, since any program object can have it, so hostOrigin walks back from the receiver along the
// few roads that can only carry the host object, and every other road is unknown, which keeps
// methodPresenceUnproven. Whether the method is there is read from the model's registration, never
// assumed from the type (hostOriginMethod).
//
// The fold also rests on nothing taking the method off the host object, as the class case rests on its
// stops: a write to now through the binding or any local typed with it is a method read as a value
// (methodValueRefusal), Object.defineProperty on it is refused (objectCallArguments; the one form
// admitted is a record entry's, recordDefineShape), and a write through a structural view stops at
// nodeProcessStorageABI.

// hostOriginMethod reports whether node, a property access, reads off a receiver hostOrigin proves is a
// registered host object a member that object's registration names and that is a method there, with
// call signatures: never a field such as timeOrigin, whose typeof Node answers "number" (Language's
// condition on #q9nfg88). An optional member may be missing, so it isn't one.
func (lowering *lowering) hostOriginMethod(node *ast.Node) bool {
	model := lowering.hostOrigin(node.AsPropertyAccessExpression().Expression, nil, map[*ast.Node]bool{})
	registered, host := lowering.nodeHostObject(model)
	if !host {
		return false
	}
	member := lowering.checker.GetPropertyOfType(model, node.Name().Text())
	return member != nil &&
		member.Flags&ast.SymbolFlagsOptional == 0 &&
		registered(member) &&
		len(
			lowering.checker.GetSignaturesOfType(lowering.checker.GetTypeOfSymbol(member), checker.SignatureKindCall),
		) > 0
}

// hostOrigin is the model export's type every value node can hold is, once the property names in path
// are read off it in turn, or nil, unknown, where the walk can't prove one. It's syntactic and bounded:
// each node is met once (visited), so a cycle through consts or a recursive function answers unknown.
// The roads, each failing closed:
//  1. a name that resolves, by its symbol, to a routed host binding: its model export. A parameter or
//     local of the same name is that, never the binding;
//  2. a namespace import of an ambient module a Node library file declares, read by one name whose
//     export is registered and a host object: node:perf_hooks' performance, through
//     `import * as perfHooks` and `const { performance } = perfHooks` (hostOriginExport);
//  3. a const, or a plain element of a const's object destructuring: its initializer, or that
//     initializer's property by the element's property name, so a rename follows the property
//     (hostOriginBinding);
//  4. an object literal read by a name it writes exactly once, plainly: that property's value
//     (hostOriginProperty);
//  5. a call, read by a name, to a plain function declaration: each of its own returns, nullish or a
//     literal, all agreeing (hostOriginReturned);
//  6. anything else is unknown: a let, a parameter, a cast, a call through a value, an await, a
//     property of a value the walk didn't follow to a literal.
//
// Mutates: visited is the walk's nodes already met, shared through its recursion so a cycle answers unknown.
func (lowering *lowering) hostOrigin(node *ast.Node, path []string, visited map[*ast.Node]bool) *checker.Type {
	unwrapped := ast.SkipParentheses(node)
	if visited[unwrapped] {
		return nil
	}
	visited[unwrapped] = true
	switch unwrapped.Kind {
	case ast.KindIdentifier:
		if row, _ := lowering.hostBindingOf(unwrapped); row != nil && lowering.hostBindingRouted(*row) {
			// The walk never follows a host object's own properties.
			if model := lowering.hostBindingModel(*row); len(path) == 0 {
				if _, host := lowering.nodeHostObject(model); host {
					return model
				}
			}
			break
		}
		if model := lowering.hostOriginExport(unwrapped, path); model != nil {
			return model
		}
		if value, read := lowering.hostOriginBinding(unwrapped, path); value != nil {
			return lowering.hostOrigin(value, read, visited)
		}
	case ast.KindPropertyAccessExpression:
		access := unwrapped.AsPropertyAccessExpression()
		if access.QuestionDotToken == nil && ast.IsIdentifier(access.Name()) {
			return lowering.hostOrigin(access.Expression, append([]string{access.Name().Text()}, path...), visited)
		}
	case ast.KindObjectLiteralExpression:
		if value := hostOriginProperty(unwrapped, path); value != nil {
			return lowering.hostOrigin(value, path[1:], visited)
		}
	case ast.KindCallExpression:
		if model := lowering.hostOriginReturned(unwrapped, path, visited); model != nil {
			return model
		}
	}
	return nil
}

// hostOriginSymbol is the symbol a name reads: for a shorthand property, the value it's written from,
// not the property it writes.
func (lowering *lowering) hostOriginSymbol(node *ast.Node) *ast.Symbol {
	if node.Parent != nil && node.Parent.Kind == ast.KindShorthandPropertyAssignment && node.Parent.Name() == node {
		return lowering.checker.GetShorthandAssignmentValueSymbol(node.Parent)
	}
	return lowering.checker.GetSymbolAtLocation(node)
}

// hostOriginExport is hostOrigin's second road: node names a namespace import of a Node library's
// ambient module, and path is one name, whose export is registered and a host object. It's that
// export's type, or nil.
func (lowering *lowering) hostOriginExport(node *ast.Node, path []string) *checker.Type {
	if len(path) != 1 {
		return nil
	}
	symbol := lowering.hostOriginSymbol(node)
	if symbol == nil ||
		symbol.Flags&ast.SymbolFlagsAlias == 0 ||
		len(symbol.Declarations) != 1 ||
		symbol.Declarations[0].Kind != ast.KindNamespaceImport {
		return nil
	}
	exported := lowering.nodeModuleExport(lowering.checker.GetAliasedSymbol(symbol), path[0])
	if exported == nil || !nodeLibraryMemberImplemented(exported) {
		return nil
	}
	model := lowering.checker.GetTypeOfSymbol(exported)
	if _, host := lowering.nodeHostObject(model); !host {
		return nil
	}
	return model
}

// hostOriginBinding is hostOrigin's third road: what a const's name holds, as the expression it was
// initialized with and the names to read off that, or nil. A let or a var can be written, an element
// with a default can hand over the default instead, and a rest element is a new object, so each is
// unknown.
func (lowering *lowering) hostOriginBinding(node *ast.Node, path []string) (*ast.Node, []string) {
	symbol := lowering.hostOriginSymbol(node)
	if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
		symbol = lowering.checker.GetAliasedSymbol(symbol)
	}
	if symbol == nil || len(symbol.Declarations) != 1 {
		return nil, nil
	}
	declaration := symbol.Declarations[0]
	var value *ast.Node
	read := path
	switch declaration.Kind {
	case ast.KindVariableDeclaration:
		if hostOriginConst(declaration) && ast.IsIdentifier(declaration.Name()) {
			value = declaration.Initializer()
		}
	case ast.KindBindingElement:
		element := declaration.AsBindingElement()
		pattern := declaration.Parent
		key := hostOriginKey(declaration.PropertyNameOrName())
		if element.Initializer == nil &&
			element.DotDotDotToken == nil &&
			ast.IsIdentifier(declaration.Name()) &&
			key != "" &&
			pattern.Kind == ast.KindObjectBindingPattern &&
			hostOriginConst(pattern.Parent) {
			value, read = pattern.Parent.Initializer(), append([]string{key}, path...)
		}
	}
	if value == nil {
		return nil, nil
	}
	// The const guards the binding: nothing writes it, so it holds its initializer's value for good. It
	// doesn't guard a property of what it holds, which another reference to that object could write
	// (Compiler's must on #q9nfg88: `p.performance = own` between the call and the destructuring). The
	// no-escape rule guards that, for every object the walk reads a property off (hostOriginContained).
	// The value the walk ends at is the host object, whose methods its own stops guard (see above).
	if len(path) > 0 && !lowering.hostOriginContained(declaration, symbol) {
		return nil, nil
	}
	return value, read
}

// hostOriginConst reports whether a declaration is a const's with an initializer, in a variable
// statement: not a let's, a var's, a using's or a loop's.
func hostOriginConst(declaration *ast.Node) bool {
	if declaration == nil || declaration.Kind != ast.KindVariableDeclaration || declaration.Initializer() == nil {
		return false
	}
	list := declaration.Parent
	return list != nil &&
		list.Kind == ast.KindVariableDeclarationList &&
		list.Flags&ast.NodeFlagsBlockScoped == ast.NodeFlagsConst &&
		list.Parent != nil &&
		list.Parent.Kind == ast.KindVariableStatement
}

// hostOriginKey is a property name written out, as an identifier or a string, or "" for a computed or
// numeric one, which the walk doesn't read.
func hostOriginKey(name *ast.Node) string {
	if name != nil && (name.Kind == ast.KindIdentifier || name.Kind == ast.KindStringLiteral) {
		return name.Text()
	}
	return ""
}

// hostOriginContained is the no-escape rule (Lower's, for Compiler's must on #q9nfg88): a const holding
// an object the walk reads a property off counts only if every use of it in its file is one that can't
// write that property or hand the object to something that could: a truthiness or nullish test, a
// const's plain object destructuring of it, or a property read that is the whole of a const's
// initializer. Anything else escapes: an argument, a return, an assignment, a property write, a spread,
// an alias, a method call, a template, typeof, a loose ==, for...in, an export, or a capture by a
// closure, which can run when anything has happened to it. Every const the walk reads through is
// fresh from a literal the walk follows, so these are its only references.
func (lowering *lowering) hostOriginContained(declaration *ast.Node, symbol *ast.Symbol) bool {
	if ast.GetCombinedModifierFlags(declaration)&ast.ModifierFlagsExport != 0 {
		return false
	}
	scope := hostOriginScope(declaration)
	name := declaration.Name()
	escaped := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsIdentifier(node) &&
			node != name &&
			node.Text() == name.Text() &&
			!ast.IsPartOfTypeNode(node) &&
			lowering.hostOriginReads(node, symbol) &&
			!hostOriginContainedUse(node, scope) {
			escaped = true
			return true
		}
		return node.ForEachChild(visit)
	}
	ast.GetSourceFileOfNode(declaration).AsNode().ForEachChild(visit)
	return !escaped
}

// hostOriginReads reports whether an identifier reads symbol: by name, as a shorthand property's value,
// or as an export specifier's local.
func (lowering *lowering) hostOriginReads(node *ast.Node, symbol *ast.Symbol) bool {
	if parent := node.Parent; parent != nil &&
		parent.Kind == ast.KindExportSpecifier &&
		lowering.checker.GetExportSpecifierLocalTargetSymbol(parent) == symbol {
		return true
	}
	return lowering.hostOriginSymbol(node) == symbol || lowering.checker.GetSymbolAtLocation(node) == symbol
}

// hostOriginScope is the function a node is in, or its file.
func hostOriginScope(node *ast.Node) *ast.Node {
	scope := node.Parent
	for scope != nil &&
		scope.Kind != ast.KindSourceFile &&
		!ast.IsFunctionLike(scope) &&
		scope.Kind != ast.KindClassStaticBlockDeclaration {
		scope = scope.Parent
	}
	return scope
}

// hostOriginContainedUse reports whether one reference to a const is a use hostOriginContained allows.
func hostOriginContainedUse(reference, scope *ast.Node) bool {
	if hostOriginScope(reference) != scope {
		return false
	}
	use := reference
	for use.Parent != nil && use.Parent.Kind == ast.KindParenthesizedExpression {
		use = use.Parent
	}
	parent := use.Parent
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindPrefixUnaryExpression:
		return parent.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken
	case ast.KindIfStatement:
		return parent.AsIfStatement().Expression == use
	case ast.KindWhileStatement:
		return parent.AsWhileStatement().Expression == use
	case ast.KindConditionalExpression:
		return parent.AsConditionalExpression().Condition == use
	case ast.KindBinaryExpression:
		return comparedWithUndefined(reference)
	case ast.KindVariableDeclaration:
		return parent.Initializer() == use && hostOriginConst(parent) && hostOriginDestructuring(parent.Name())
	case ast.KindPropertyAccessExpression:
		if parent.AsPropertyAccessExpression().Expression != use ||
			parent.AsPropertyAccessExpression().QuestionDotToken != nil {
			return false
		}
		read := parent
		for read.Parent != nil && read.Parent.Kind == ast.KindParenthesizedExpression {
			read = read.Parent
		}
		return read.Parent != nil &&
			read.Parent.Kind == ast.KindVariableDeclaration &&
			read.Parent.Initializer() == read &&
			hostOriginConst(read.Parent) &&
			ast.IsIdentifier(read.Parent.Name())
	}
	return false
}

// hostOriginDestructuring reports whether a binding name is an object pattern each element of which
// reads one property by a name written out, with no default, rest or nested pattern: it only reads.
func hostOriginDestructuring(name *ast.Node) bool {
	if name.Kind != ast.KindObjectBindingPattern {
		return false
	}
	for _, element := range name.Elements() {
		binding := element.AsBindingElement()
		if binding.Initializer != nil ||
			binding.DotDotDotToken != nil ||
			!ast.IsIdentifier(element.Name()) ||
			hostOriginKey(element.PropertyNameOrName()) == "" {
			return false
		}
	}
	return true
}

// hostOriginProperty is hostOrigin's fourth road: the value an object literal writes for path's first
// name, or nil. That property must be written exactly once, as a plain property or a shorthand, since a
// later write of the same name wins. And the literal must hold no spread, which can override it, no
// computed key, which can name it, and no accessor on any property whatever its name: destructuring
// reads properties in order, so a getter on another one runs first and can write this one through this
// (Language's must on #q9nfg88, run on Node). A method is fine: it runs only when called on the object,
// which is an escape.
func hostOriginProperty(literal *ast.Node, path []string) *ast.Node {
	if len(path) == 0 {
		return nil
	}
	var value *ast.Node
	written := 0
	for _, member := range literal.Properties() {
		switch member.Kind {
		case ast.KindSpreadAssignment, ast.KindGetAccessor, ast.KindSetAccessor:
			return nil
		}
		key := hostOriginKey(member.Name())
		if key == "" {
			return nil
		}
		if key != path[0] {
			continue
		}
		written++
		value = nil
		switch member.Kind {
		case ast.KindPropertyAssignment:
			value = member.Initializer()
		case ast.KindShorthandPropertyAssignment:
			if member.AsShorthandPropertyAssignment().ObjectAssignmentInitializer == nil {
				value = member.Name()
			}
		}
	}
	if written != 1 {
		return nil
	}
	return value
}

// hostOriginReturned is hostOrigin's fifth road: a call read by a name, to a plain function declaration
// (hostOriginFunction), is what each of the function's own returns gives, nullish or a literal, all
// agreeing on one model. ForEachReturnStatement doesn't enter a nested function or arrow, whose returns
// are its own, and reads a return in a finally, which overrides the try's. A nullish return is passed
// over because a name is read off the call's result, which throws there. It's nil where any return is
// anything else, or none is a literal.
func (lowering *lowering) hostOriginReturned(node *ast.Node, path []string, visited map[*ast.Node]bool) *checker.Type {
	function := lowering.hostOriginFunction(node)
	if function == nil || len(path) == 0 {
		return nil
	}
	var model *checker.Type
	agreed := true
	ast.ForEachReturnStatement(function.Body(), func(statement *ast.Node) bool {
		returned := statement.Expression()
		if returned == nil || lowering.hostOriginNullish(returned) {
			return false
		}
		var origin *checker.Type
		if ast.SkipParentheses(returned).Kind == ast.KindObjectLiteralExpression {
			origin = lowering.hostOrigin(returned, path, visited)
		}
		if origin == nil || model != nil && origin != model {
			agreed = false
			return true
		}
		model = origin
		return false
	})
	if !agreed {
		return nil
	}
	return model
}

// hostOriginFunction is the declaration a call calls by name when it's a plain function: one
// declaration, so not overloaded, with a body, no type parameters, and neither async, whose result is a
// promise, nor a generator, whose result is an iterator, never its return value. A method, an arrow or a
// function expression is a value, which the walk doesn't follow. Nil for anything else.
func (lowering *lowering) hostOriginFunction(node *ast.Node) *ast.Node {
	call := node.AsCallExpression()
	callee := ast.SkipParentheses(call.Expression)
	if call.QuestionDotToken != nil || call.TypeArguments != nil || !ast.IsIdentifier(callee) {
		return nil
	}
	symbol := lowering.checker.GetSymbolAtLocation(callee)
	if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
		symbol = lowering.checker.GetAliasedSymbol(symbol)
	}
	if symbol == nil || len(symbol.Declarations) != 1 {
		return nil
	}
	function := symbol.Declarations[0]
	if function.Kind != ast.KindFunctionDeclaration ||
		function.Body() == nil ||
		len(function.TypeParameters()) != 0 ||
		ast.GetFunctionFlags(function) != ast.FunctionFlagsNormal {
		return nil
	}
	return function
}

// hostOriginNullish reports whether an expression is null or the global undefined, not a local that
// shadows its name.
func (lowering *lowering) hostOriginNullish(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind == ast.KindNullKeyword {
		return true
	}
	if !ast.IsIdentifier(unwrapped) || unwrapped.Text() != "undefined" {
		return false
	}
	symbol := lowering.checker.GetSymbolAtLocation(unwrapped)
	return symbol == nil || len(symbol.Declarations) == 0
}

// libraryGlobalReceiver reports whether node names a library global, as isLibraryGlobal does for one
// name.
func (lowering *lowering) libraryGlobalReceiver(node *ast.Node) bool {
	if !ast.IsIdentifier(node) {
		return false
	}
	symbol := lowering.checker.GetSymbolAtLocation(node)
	return symbol != nil &&
		len(symbol.Declarations) > 0 &&
		load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations[0]))
}

// methodPresenceTypeOf lowers typeof of a method read only to test for it: "function", or through ?.
// "undefined" where the receiver is missing.
func (lowering *lowering) methodPresenceTypeOf(node *ast.Node) (ir.Expression, bool, error) {
	read, handled, methodPresenceError := lowering.methodPresence(node.AsTypeOfExpression().Expression)
	if !handled || methodPresenceError != nil {
		return nil, handled, methodPresenceError
	}
	function := ir.StringConstant{Index: lowering.constant("function")}
	if read.present == nil {
		return read.then(function), true, nil
	}
	return ir.Conditional{
		Condition: read.present,
		WhenTrue:  function,
		WhenNot:   ir.StringConstant{Index: lowering.constant("undefined")},
	}, true, nil
}

// methodPresenceCondition lowers a condition that tests whether a method is there.
func (lowering *lowering) methodPresenceCondition(node *ast.Node) (ir.Expression, bool, error) {
	read, handled, methodPresenceError := lowering.methodPresence(node)
	if !handled || methodPresenceError != nil {
		return nil, handled, methodPresenceError
	}
	if read.present == nil {
		return read.then(ir.BooleanConstant{Value: true}), true, nil
	}
	return read.present, true, nil
}

// methodPresenceNot lowers ! of a method read only to test for it: false, or through ?. whether the
// receiver is missing.
func (lowering *lowering) methodPresenceNot(operand *ast.Node) (ir.Expression, bool, error) {
	read, handled, methodPresenceError := lowering.methodPresence(operand)
	if !handled || methodPresenceError != nil {
		return nil, handled, methodPresenceError
	}
	if read.present == nil {
		return read.then(ir.BooleanConstant{Value: false}), true, nil
	}
	return ir.Unary{Operator: ir.Not, Operand: read.present}, true, nil
}

// methodPresenceAndRight lowers left && right whose right is a method read only to test for it, which
// presenceConsumer admits only where the && is tested for truthiness alone (truthinessOnly, road P): no
// consumer reads the &&'s value, only whether it's truthy, so it lowers to a boolean, the left's
// truthiness and then, where that holds, the method's presence, with the receiver's effects.
func (lowering *lowering) methodPresenceAndRight(node *ast.Node) (ir.Expression, bool, error) {
	binary := node.AsBinaryExpression()
	right := ast.SkipParentheses(binary.Right)
	if binary.OperatorToken.Kind != ast.KindAmpersandAmpersandToken ||
		!lowering.methodPresenceTest(right) && lowering.viewFieldPresenceOperand(right, false) == nil {
		return nil, false, nil
	}
	if !truthinessOnly(node) {
		// presenceConsumer admits the right only through truthinessOnly, so this is a position a later
		// consumer let in through an && whose value is read: the boolean below would be that value, so it
		// stops instead (Lower's should on road P; mutant 4).
		return nil, true, lowering.notYet(node, "a method's presence test on the right of an && whose value is read")
	}
	// A method on the left too (if (h.m && h.n)) lowers through condition's methodPresenceCondition, which
	// is why this runs before methodPresenceAnd (Compiler's should on road P).
	left, conditionError := lowering.condition(binary.Left)
	if conditionError != nil {
		return nil, true, conditionError
	}
	read, handled, methodPresenceError := lowering.methodPresence(binary.Right)
	if methodPresenceError != nil {
		return nil, true, methodPresenceError
	}
	if !handled {
		return nil, true, lowering.notYet(
			binary.Right,
			"a method read only to test for it, where that test doesn't lower through methodPresence",
		)
	}
	present := read.present
	if present == nil {
		present = read.then(ir.BooleanConstant{Value: true})
	}
	return ir.Conditional{
		Condition: left,
		WhenTrue:  present,
		WhenNot:   ir.BooleanConstant{Value: false},
		Of:        ir.Boolean,
	}, true, nil
}

// methodPresenceAnd lowers left && right whose left is a method read only to test for it: right's
// value, after the receiver's effects.
func (lowering *lowering) methodPresenceAnd(node *ast.Node) (ir.Expression, bool, error) {
	binary := node.AsBinaryExpression()
	if binary.OperatorToken.Kind != ast.KindAmpersandAmpersandToken {
		// || and ?? keep the method value: it is their whole value, never right's.
		return nil, false, nil
	}
	read, handled, methodPresenceError := lowering.methodPresence(binary.Left)
	if !handled || methodPresenceError != nil {
		return nil, handled, methodPresenceError
	}
	if _, structural := read.present.(ir.Property); structural {
		if !truthinessOnly(node) {
			return nil, true, lowering.notYet(binary.Left, methodPresenceUnproven)
		}
		right, conditionError := lowering.condition(binary.Right)
		if conditionError != nil {
			return nil, true, conditionError
		}
		return ir.Conditional{
			Condition: read.present,
			WhenTrue:  right,
			WhenNot:   ir.BooleanConstant{},
			Of:        ir.Boolean,
		}, true, nil
	}
	if read.present != nil {
		// The receiver's undefined would be the whole value, a slot right's representation may not hold.
		return nil, true, lowering.notYet(
			node,
			"the left of && reading a method through ?., whose missing receiver would be the value",
		)
	}
	right, expressionError := lowering.expression(binary.Right)
	if expressionError != nil {
		return nil, true, expressionError
	}
	return read.then(right), true, nil
}
