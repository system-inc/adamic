package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/internal/ir"
)

// A program namespace whose name is read as a value, tsc's `tracing = tracingEnabled`, has one object
// (#67jk7wq, docs/rulings.md's namespace value): a global holding a plain object literal with one field
// per exported function, in declaration order, each the function's canonical value (functionValue), so
// N.f === N.f and x.f === N.f. It's assigned once, at the start of the namespace's block, where the
// block's functions already exist, and a read of the name as a value is a read of that global behind
// the namespace's readiness, so no read sees it before the block ran. Only the narrow form is built: one
// block, at a file's top level, exporting functions, types and const enums alone, and seen only as its
// own type, typeof N or typeof N | undefined. Everything else stays NotYet in its own words, and a write
// to a member through the value is refused, since a qualified call is a direct call that wouldn't see it.

// noteNamespaceValues finds every program namespace whose name is read as a value, before the refusal
// pass and before any namespace block is lowered, since the block makes the object.
func (lowering *lowering) noteNamespaceValues(modules []*ast.SourceFile) {
	lowering.namespaceValues = map[*ast.Symbol]bool{}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsIdentifier(node) && !lowering.namespaceQualifiedReceiver(node) && lowering.namespaceValueNode(node) {
			if declaration := lowering.namespaceDeclaration(
				node,
			); declaration != nil && namespaceProgram(declaration) && !lowering.namespaceMergedFunction(node) {
				lowering.namespaceValues[lowering.symbol(declaration.Name())] = true
			}
		}
		return node.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
}

// namespaceProgram reports whether a namespace declaration is the program's own executable block, not
// a host's ambient description (process and the like keep main's stop).
func namespaceProgram(declaration *ast.Node) bool {
	return !ambientDeclaration(declaration) && !ast.GetSourceFileOfNode(declaration).IsDeclarationFile
}

// namespaceQualifiedReceiver reports whether node is written as the receiver of a qualified read, N.f,
// with nothing between them; (N).f reads the namespace as a value.
func (lowering *lowering) namespaceQualifiedReceiver(node *ast.Node) bool {
	parent := node.Parent
	return parent != nil &&
		parent.Kind == ast.KindPropertyAccessExpression &&
		parent.AsPropertyAccessExpression().Expression == node
}

// namespaceHasValue reports whether a namespace declaration's object is built.
func (lowering *lowering) namespaceHasValue(declaration *ast.Node) bool {
	return lowering.namespaceValues[lowering.symbol(declaration.Name())]
}

// namespaceContainer is the global holding a namespace's object, declared undefined before anything runs.
func (lowering *lowering) namespaceContainer(declaration *ast.Node) int {
	symbol := lowering.symbol(declaration.Name())
	if local, found := lowering.namespaceContainers[symbol]; found {
		return local
	}
	if lowering.namespaceContainers == nil {
		lowering.namespaceContainers = map[*ast.Symbol]int{}
	}
	local := len(lowering.result.Locals)
	lowering.namespaceContainers[symbol] = local
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: declaration.Name().Text() + "_namespace", Type: ir.Object, Global: true, Function: -1},
	)
	lowering.forwarderValues = append(
		lowering.forwarderValues,
		ir.Declare{Local: local, Value: ir.Undefined{Of: ir.Object}},
	)
	return local
}

// namespaceContainerLiteral is a namespace's object: each exported function's canonical value, in
// declaration order. namespaceValueAdmission has already stopped every other export that has a value.
func (lowering *lowering) namespaceContainerLiteral(declaration *ast.Node) (ir.Expression, error) {
	fields := []ir.Field{}
	for _, statement := range namespaceStatements(declaration) {
		if statement.Kind != ast.KindFunctionDeclaration ||
			statement.Body() == nil ||
			!ast.HasSyntacticModifier(statement, ast.ModifierFlagsExport) {
			continue
		}
		function, found := lowering.functions[lowering.symbol(statement.Name())]
		if !found {
			return nil, lowering.notYet(
				statement,
				"an exported function in a namespace used as a value, without a lowered function",
			)
		}
		if signatureTrapError := lowering.signatureTrap(
			statement.Name(),
			lowering.symbol(statement.Name()),
		); signatureTrapError != nil {
			return nil, signatureTrapError
		}
		value, functionValueError := lowering.functionValue(statement.Name(), function)
		if functionValueError != nil {
			return nil, functionValueError
		}
		fields = append(fields, ir.Field{Name: statement.Name().Text(), Value: value})
	}
	return ir.ObjectLiteral{Fields: fields}, nil
}

// namespaceContainerStatements make a namespace's object at the start of its block, when its name is
// read as a value anywhere.
func (lowering *lowering) namespaceContainerStatements(declaration *ast.Node) ([]ir.Statement, error) {
	if !lowering.namespaceHasValue(declaration) {
		return nil, nil
	}
	literal, namespaceContainerLiteralError := lowering.namespaceContainerLiteral(declaration)
	if namespaceContainerLiteralError != nil {
		return nil, namespaceContainerLiteralError
	}
	return []ir.Statement{ir.Assign{Local: lowering.namespaceContainer(declaration), Value: literal}}, nil
}

// namespaceValueRead is the namespace's name read as a value: its object, behind the namespace's
// readiness, which turns true only once the block has run. namespaceInitialization stops a read it can
// prove comes first; a read reached through an edge it can't follow is checked here as it runs.
func (lowering *lowering) namespaceValueRead(declaration *ast.Node) ir.Expression {
	value := ir.Expression(ir.Read{Local: lowering.namespaceContainer(declaration), Of: ir.Object})
	check := lowering.namespaceReadyCheck(
		declaration,
		"namespace "+declaration.Name().Text()+" read as a value before its block ran",
	)
	builder := lowering.libraryArrayBuilder([]ir.Expression{check, value})
	return builder.finish("namespace_value", builder.read(builder.parameters[1]))
}

// namespaceValueAdmission judges a program namespace's name read as a value, node, other than as a
// qualified read's receiver. A host namespace, and any lowering that didn't note the program's namespace
// values first, keeps main's stop.
func (lowering *lowering) namespaceValueAdmission(node, declaration *ast.Node) error {
	if !ast.IsIdentifier(node) ||
		!namespaceProgram(declaration) ||
		lowering.namespaceValues == nil ||
		!lowering.namespaceHasValue(declaration) {
		return lowering.notYet(
			node,
			"a namespace object used as a value; no runtime container is emitted, so identity, receiver behavior, live export aliases and staged properties are not represented; use qualified members or named module imports",
		)
	}
	// A namespace merged across blocks stops at its first block (namespaceRefusal), before any read.
	if body := declaration.AsModuleDeclaration().Body; declaration.Parent.Kind != ast.KindSourceFile ||
		body == nil ||
		body.Kind != ast.KindModuleBlock {
		return lowering.notYet(node, "a nested or dotted namespace used as a value")
	}
	for _, member := range namespaceStatements(declaration) {
		if namespaceValueExportError := lowering.namespaceValueExport(member); namespaceValueExportError != nil {
			return namespaceValueExportError
		}
	}
	return nil
}

// namespaceBlocks counts the namespace blocks declaring a namespace's symbol.
func (lowering *lowering) namespaceBlocks(declaration *ast.Node) int {
	blocks := 0
	for _, other := range lowering.symbol(declaration.Name()).Declarations {
		if other.Kind == ast.KindModuleDeclaration {
			blocks++
		}
	}
	return blocks
}

// namespaceValueExport stops an export the object doesn't hold: anything with a value but a non-generic
// function with a body and one declaration. Private statements aren't on the object.
func (lowering *lowering) namespaceValueExport(member *ast.Node) error {
	if !ast.HasSyntacticModifier(member, ast.ModifierFlagsExport) {
		return nil
	}
	switch member.Kind {
	case ast.KindInterfaceDeclaration, ast.KindTypeAliasDeclaration:
		return nil
	case ast.KindEnumDeclaration:
		if ast.HasSyntacticModifier(member, ast.ModifierFlagsConst) {
			return nil
		}
		return lowering.notYet(member, "an exported runtime enum in a namespace used as a value")
	case ast.KindVariableStatement:
		return lowering.notYet(member, "an exported variable in a namespace used as a value")
	case ast.KindClassDeclaration:
		return lowering.notYet(member, "an exported class in a namespace used as a value")
	case ast.KindModuleDeclaration:
		if namespaceRuntime(member) {
			return lowering.notYet(member, "an exported runtime namespace in a namespace used as a value")
		}
		return nil
	case ast.KindFunctionDeclaration:
		if member.Body() == nil || len(lowering.symbol(member.Name()).Declarations) != 1 {
			return lowering.notYet(member, "an exported overloaded or bodiless function in a namespace used as a value")
		}
		if len(member.TypeParameters()) > 0 || generatorDeclaration(member) {
			return lowering.notYet(member, "an exported generic or generator function in a namespace used as a value")
		}
		if member.Name().Text() == "__proto__" {
			return lowering.notYet(member, "an exported function named __proto__ in a namespace used as a value")
		}
		return nil
	}
	return lowering.notYet(member, "an export, "+describe(member)+", in a namespace used as a value")
}

// namespaceOfType is the program namespace whose object a value of the type is, undefined aside, or nil.
func (lowering *lowering) namespaceOfType(proven *checker.Type) *ast.Node {
	present := lowering.checker.GetNonNullableType(proven)
	if present.Flags()&checker.TypeFlagsObject == 0 {
		return nil
	}
	symbol := present.Symbol()
	if symbol == nil ||
		symbol.Flags&ast.SymbolFlagsValueModule == 0 ||
		symbol.Flags&(ast.SymbolFlagsFunction|ast.SymbolFlagsClass|ast.SymbolFlagsEnum) != 0 ||
		lowering.checker.GetTypeOfSymbol(symbol) != present {
		return nil
	}
	for _, declaration := range symbol.Declarations {
		if declaration.Kind == ast.KindModuleDeclaration &&
			ast.IsIdentifier(declaration.Name()) &&
			namespaceProgram(declaration) {
			return declaration
		}
	}
	return nil
}

// namespaceSlotKept reports whether a slot holds a namespace's object as its own type: typeof N, or
// typeof N | undefined, whose undefined is an Object slot's missing reference. null is another tag, and
// any other member is a view of the object.
func (lowering *lowering) namespaceSlotKept(declaration *ast.Node, slot *checker.Type) bool {
	if slot == nil {
		return false
	}
	members := []*checker.Type{slot}
	if slot.Flags()&checker.TypeFlagsUnion != 0 {
		members = slot.Types()
	}
	kept := false
	for _, member := range members {
		switch {
		case member.Flags()&checker.TypeFlagsUndefined != 0:
		case lowering.namespaceOfType(member) == declaration && member.Flags()&checker.TypeFlagsObject != 0:
			kept = true
		default:
			return false
		}
	}
	return kept
}

// namespaceValueUse judges where a value of a program namespace's type goes. It may be read through,
// compared, tested and held in a variable, parameter or return of its own type; anything else that could
// see the object as another shape, reflect on it, or write to it stops here, failing closed, so the
// object is only ever read for its fixed fields. A qualified read's receiver is main's namespace road.
func (lowering *lowering) namespaceValueUse(node *ast.Node) error {
	// Only a namespace whose name is read as a value has an object; a value of another namespace's type
	// is always undefined.
	if len(lowering.namespaceValues) == 0 {
		return nil
	}
	// { N } reads N through a name namespaceValueNode counts as a declaration's.
	if node.Kind == ast.KindShorthandPropertyAssignment {
		value := lowering.checker.GetShorthandAssignmentValueSymbol(node)
		if value != nil && value.Flags&ast.SymbolFlagsAlias != 0 {
			value = lowering.checker.GetAliasedSymbol(value)
		}
		if value != nil && value.Flags&ast.SymbolFlagsValueModule != 0 {
			for _, declaration := range value.Declarations {
				if declaration.Kind == ast.KindModuleDeclaration && namespaceProgram(declaration) {
					return lowering.notYet(node, "a namespace value seen as a field or an element")
				}
			}
		}
		return nil
	}
	if node.Kind == ast.KindParenthesizedExpression ||
		!lowering.namespaceValueNode(node) ||
		ast.IsAssignmentTarget(node) {
		return nil
	}
	declaration := lowering.namespaceOfType(lowering.checker.GetTypeAtLocation(node))
	if declaration == nil ||
		!lowering.namespaceHasValue(declaration) ||
		lowering.namespaceDeclaration(node) != nil && lowering.namespaceQualifiedReceiver(node) {
		return nil
	}
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	parent := outer.Parent
	if parent == nil {
		return nil
	}
	seen := func(what string) error {
		return lowering.notYet(node, "a namespace value seen as "+what)
	}
	kept := func(slot *checker.Type) error {
		if lowering.namespaceSlotKept(declaration, slot) {
			return nil
		}
		if slot == nil {
			return seen("a value with no declared type to keep it as its own")
		}
		return seen(lowering.checker.TypeToString(slot))
	}
	// The whole of a logical or a conditional holding the value is judged as its own value where its
	// type is the namespace's; where it isn't, only a test may read it.
	whole := func(holder *ast.Node) error {
		if lowering.namespaceOfType(lowering.checker.GetTypeAtLocation(holder)) == declaration ||
			lowering.namespaceTestOnly(holder) {
			return nil
		}
		return seen(lowering.checker.TypeToString(lowering.checker.GetTypeAtLocation(holder)))
	}
	switch parent.Kind {
	case ast.KindPropertyAccessExpression:
		return lowering.namespaceValueMember(outer, parent)
	case ast.KindElementAccessExpression:
		return seen("a receiver read by a computed name")
	case ast.KindBinaryExpression:
		binary := parent.AsBinaryExpression()
		switch binary.OperatorToken.Kind {
		case ast.KindEqualsEqualsEqualsToken, ast.KindExclamationEqualsEqualsToken:
			return nil
		case ast.KindAmpersandAmpersandToken:
			if binary.Left == outer {
				return nil
			}
			return whole(parent)
		case ast.KindBarBarToken, ast.KindQuestionQuestionToken:
			return whole(parent)
		case ast.KindCommaToken:
			if binary.Left == outer {
				return nil
			}
			return whole(parent)
		case ast.KindEqualsToken:
			target := ast.SkipParentheses(binary.Left)
			if binary.Right != outer || !ast.IsIdentifier(target) {
				return seen("a field or an element")
			}
			return kept(lowering.checker.GetTypeOfSymbol(lowering.symbol(target)))
		case ast.KindInKeyword:
			return seen("the right side of in")
		}
		return seen("an operand of " + scanner.TokenToString(binary.OperatorToken.Kind))
	case ast.KindPrefixUnaryExpression:
		if parent.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {
			return nil
		}
		return seen("an operand of " + scanner.TokenToString(parent.AsPrefixUnaryExpression().Operator))
	case ast.KindTypeOfExpression, ast.KindVoidExpression, ast.KindExpressionStatement, ast.KindIfStatement, ast.KindWhileStatement, ast.KindDoStatement, ast.KindForStatement, ast.KindSatisfiesExpression, ast.KindNonNullExpression:
		return nil
	case ast.KindConditionalExpression:
		if parent.AsConditionalExpression().Condition == outer {
			return nil
		}
		return whole(parent)
	case ast.KindVariableDeclaration:
		if !ast.IsIdentifier(parent.Name()) {
			return seen("a destructuring pattern")
		}
		return kept(lowering.checker.GetTypeOfSymbol(lowering.symbol(parent.Name())))
	case ast.KindCallExpression, ast.KindNewExpression:
		return lowering.namespaceValueArgument(node, outer, parent, declaration)
	case ast.KindReturnStatement, ast.KindArrowFunction:
		return kept(lowering.slotType(outer))
	case ast.KindAsExpression, ast.KindTypeAssertionExpression:
		return kept(lowering.checker.GetTypeAtLocation(parent))
	case ast.KindSpreadElement, ast.KindSpreadAssignment:
		return seen("a spread source")
	case ast.KindTemplateSpan:
		return seen("a string")
	case ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment, ast.KindArrayLiteralExpression, ast.KindPropertyDeclaration:
		return seen("a field or an element")
	}
	return seen("part of " + describe(parent))
}

// namespaceValueArgument judges a namespace value passed to a call. It's kept only as an argument to a
// direct call of one program FunctionDeclaration, named by the callee identifier, with one declaration, a
// body and no type parameters, whose own parameter at that place is declared typeof N or typeof N |
// undefined with no type parameter in it. That's the body that runs, so every use of the value inside it is
// judged by this pass as its own. Anything else could run a body that sees the value as a wider type, where
// a write through it would lower unjudged: an overload (the chosen signature isn't the body), a function
// value, a method (an override or implementation may widen its parameter), a generic class's method or an
// interface reached through I<typeof N>, and a constructor, whose argument may become a field (Lower's and
// Compiler's musts, the rule for the third shape rather than a fourth case).
func (lowering *lowering) namespaceValueArgument(node, outer, call, declaration *ast.Node) error {
	seen := func(what string) error {
		return lowering.notYet(node, "a namespace value seen as "+what)
	}
	if call.Expression() == outer {
		return seen("a callee")
	}
	if call.Kind == ast.KindNewExpression {
		return seen("a constructor argument")
	}
	// A value a caller set a slot for (refuseInSlot) is written into a slot this can't follow, so it stops.
	if lowering.slotSet(outer) {
		return seen("a value written into a slot a caller set")
	}
	callee := ast.SkipParentheses(call.Expression())
	if callee.Kind == ast.KindPropertyAccessExpression && lowering.isLibraryGlobal(callee.Expression(), "Object") {
		return seen("an argument to Object." + callee.Name().Text())
	}
	function := lowering.namespaceDirectCallee(callee)
	if function == nil {
		return seen("an argument to a callee whose body can't be named")
	}
	declared := lowering.namespaceDeclaredParameter(call, outer, function)
	if declared == nil {
		return seen("an argument with no declared parameter of its own type")
	}
	if lowering.mentionsTypeParameter(declared, map[*checker.Type]bool{}) {
		return seen("an argument to a parameter declared with a type parameter")
	}
	if lowering.namespaceSlotKept(declaration, declared) {
		return nil
	}
	return seen(lowering.checker.TypeToString(declared))
}

// namespaceDirectCallee is the one program FunctionDeclaration a callee identifier names, through an import
// alias, when it has exactly one declaration, a body and no type parameters, or nil.
func (lowering *lowering) namespaceDirectCallee(callee *ast.Node) *ast.Node {
	if !ast.IsIdentifier(callee) {
		return nil
	}
	symbol := lowering.symbol(callee)
	if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
		symbol = lowering.checker.GetAliasedSymbol(symbol)
	}
	if symbol == nil || len(symbol.Declarations) != 1 {
		return nil
	}
	function := symbol.Declarations[0]
	if function.Kind != ast.KindFunctionDeclaration ||
		function.Body() == nil ||
		len(function.TypeParameters()) > 0 ||
		ast.GetSourceFileOfNode(function).IsDeclarationFile {
		return nil
	}
	return function
}

// namespaceDeclaredParameter is the type function declares its parameter for a call's argument with,
// uninstantiated, or nil when there's no one plain parameter for it (a rest or destructured parameter, or
// more arguments than parameters).
func (lowering *lowering) namespaceDeclaredParameter(call, argument, function *ast.Node) *checker.Type {
	index := -1
	for position, written := range call.Arguments() {
		if written == argument {
			index = position
		}
	}
	parameters := []*ast.Node{}
	for _, parameter := range function.Parameters() {
		if ast.IsIdentifier(parameter.Name()) && parameter.Name().Text() == "this" {
			continue
		}
		parameters = append(parameters, parameter)
	}
	if index < 0 ||
		index >= len(parameters) ||
		parameters[index].AsParameterDeclaration().DotDotDotToken != nil ||
		!ast.IsIdentifier(parameters[index].Name()) {
		return nil
	}
	symbol := lowering.symbol(parameters[index].Name())
	if symbol == nil {
		return nil
	}
	return lowering.checker.GetTypeOfSymbol(symbol)
}

// namespaceValueMember judges a read through a namespace value, receiver.name. A write is refused: the
// exported functions have fixed identity, and a qualified call, a direct call, wouldn't see it. An exported
// const enum is read only as Enum.Member through a chain of names, which lowering inlines as tsc's emit
// does; the object holds no enum.
func (lowering *lowering) namespaceValueMember(receiver, access *ast.Node) error {
	if ast.IsAssignmentTarget(access) {
		return &Refused{
			Where: lowering.program.Where(access),
			What:  "a write to a namespace member through the namespace's value; its exported functions have fixed identity",
			Fix:   "keep the function to replace in a variable of its own, and call through that",
		}
	}
	member := lowering.symbol(access)
	if member == nil || member.Flags&ast.SymbolFlagsConstEnum == 0 {
		return nil
	}
	read := access.Parent
	if access.AsPropertyAccessExpression().QuestionDotToken != nil ||
		access.Flags&ast.NodeFlagsOptionalChain != 0 ||
		read == nil ||
		read.Kind != ast.KindPropertyAccessExpression ||
		read.AsPropertyAccessExpression().Expression != access ||
		read.Flags&ast.NodeFlagsOptionalChain != 0 ||
		lowering.enumMember(read) == nil ||
		!lowering.namespaceValueNamed(receiver) {
		return lowering.notYet(
			access,
			"a const enum read through a namespace value other than as receiver.Enum.Member through names alone",
		)
	}
	return nil
}

// namespaceValueNamed reports whether a receiver is names and plain property reads alone, which an
// inlined const enum member may skip evaluating: no call, no optional link, no accessor.
func (lowering *lowering) namespaceValueNamed(node *ast.Node) bool {
	bare := ast.SkipParentheses(node)
	switch bare.Kind {
	case ast.KindIdentifier:
		return true
	case ast.KindPropertyAccessExpression:
		if bare.AsPropertyAccessExpression().QuestionDotToken != nil || bare.Flags&ast.NodeFlagsOptionalChain != 0 {
			return false
		}
		if member := lowering.checker.GetSymbolAtLocation(bare.Name()); member == nil || accessorSymbol(member) {
			return false
		}
		return lowering.namespaceValueNamed(bare.Expression())
	}
	return false
}

// namespaceTestOnly reports whether a value is only tested for truthiness: a condition, the operand of !,
// or an operand of a logical that is itself only tested.
func (lowering *lowering) namespaceTestOnly(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	parent := outer.Parent
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindIfStatement, ast.KindWhileStatement, ast.KindDoStatement:
		return true
	case ast.KindForStatement:
		return parent.AsForStatement().Condition == outer
	case ast.KindConditionalExpression:
		return parent.AsConditionalExpression().Condition == outer
	case ast.KindPrefixUnaryExpression:
		return parent.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken
	case ast.KindBinaryExpression:
		switch parent.AsBinaryExpression().OperatorToken.Kind {
		case ast.KindAmpersandAmpersandToken:
			return parent.AsBinaryExpression().Left == outer || lowering.namespaceTestOnly(parent)
		case ast.KindBarBarToken, ast.KindQuestionQuestionToken:
			return lowering.namespaceTestOnly(parent)
		}
	}
	return false
}
