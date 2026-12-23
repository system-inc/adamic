package lower

import (
	"fmt"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/go/compiler/load"
)

// tagWriteScanner reads every effect of the program for a write that could change one tag field (tagFixed). The index
// holds one with the facts every question shares, and each question asks a copy of it with its own tag.
type tagWriteScanner struct {
	newOnly    map[*ast.Symbol]bool
	tagType    *checker.Type
	reachCache map[*ast.Node]tagFixedReachResult
	stops      []tagFixedStop

	builtinUse    *ast.Node
	reach         *tagScanReach
	files         map[*ast.SourceFile]bool
	carriers      map[*checker.Type]*checker.Type
	receiverCache map[*checker.Type]bool
	tag           string
	checker       *checker.Checker
}

func (scan *tagWriteScanner) receiverReach(node *ast.Node) tagFixedReachResult {
	if cached, found := scan.reachCache[node]; found {
		return cached
	}
	reason, producers := scan.reach.reason(node)
	result := tagFixedReachResult{reason, producers}
	scan.reachCache[node] = result
	return result
}

func tagScanWalk(node *ast.Node, visit func(*ast.Node)) {
	visit(node)
	node.ForEachChild(func(child *ast.Node) bool {
		tagScanWalk(child, visit)
		return false
	})
}

func (scan *tagWriteScanner) collectCarrier(node *ast.Node) {
	var declared *checker.Type
	switch node.Kind {
	case ast.KindInterfaceDeclaration,
		ast.KindClassDeclaration,
		ast.KindClassExpression,
		ast.KindTypeAliasDeclaration:
		if symbol := scan.checker.GetSymbolOfDeclaration(node); symbol != nil {
			declared = scan.checker.GetDeclaredTypeOfSymbol(symbol)
		}
	case ast.KindTypeLiteral:
		declared = scan.checker.GetTypeFromTypeNode(node)
	case ast.KindObjectLiteralExpression, ast.KindNewExpression:
		declared = scan.checker.GetTypeAtLocation(node)
	}
	if declared == nil {
		return
	}
	for _, member := range castMembers(declared) {
		if member.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 || scan.carriers[member] != nil {
			continue
		}
		if property := scan.checker.GetPropertyOfType(member, scan.tag); property != nil {
			tagType := scan.checker.GetTypeOfSymbol(property)
			if scan.tagBelongs(tagType) {
				scan.carriers[member] = tagType
			}
		}
	}
}

func (scan *tagWriteScanner) mayReceiveTag(received *checker.Type) bool {
	if result, found := scan.receiverCache[received]; found {
		return result
	}
	result := scan.checkReceiver(received)
	scan.receiverCache[received] = result
	return result
}

func (scan *tagWriteScanner) checkReceiver(received *checker.Type) bool {
	if received.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
		return true
	}
	if received.Flags()&checker.TypeFlagsTypeParameter != 0 {
		constraint := scan.checker.GetBaseConstraintOfType(received)
		return constraint == nil || constraint == received || scan.mayReceiveTag(constraint)
	}
	if received.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range received.Types() {
			if scan.mayReceiveTag(member) {
				return true
			}
		}
		return false
	}
	if received.Flags()&(checker.TypeFlagsObject|checker.TypeFlagsIntersection|checker.TypeFlagsNonPrimitive) == 0 {
		return false
	}
	for carrier := range scan.carriers {
		if scan.checker.IsTypeAssignableTo(carrier, received) {
			return true
		}
	}
	return false
}

// Sources can introduce a property even when the destination is not currently
// a carrier. Check an explicit property or an applicable index on the source.
func (scan *tagWriteScanner) maySupplyTag(source *checker.Type) bool {
	if source.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsTypeParameter) != 0 {
		return true
	}
	if source.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range source.Types() {
			if scan.maySupplyTag(member) {
				return true
			}
		}
	}
	return scan.checker.GetPropertyOfType(source, scan.tag) != nil ||
		scan.checker.GetIndexTypeOfType(source, scan.checker.GetStringType()) != nil ||
		scan.mayReceiveTag(source)
}

func (scan *tagWriteScanner) tagBelongs(held *checker.Type) bool {
	if held.Flags()&checker.TypeFlagsUnion != 0 {
		for _, literal := range held.Types() {
			if scan.tagBelongs(literal) {
				return true
			}
		}
		return false
	}
	if !tagScanLiteralType(held) {
		return false
	}
	if scan.tagType.Flags()&checker.TypeFlagsUnion != 0 && tagScanLiteralType(scan.tagType) {
		for _, member := range scan.tagType.Types() {
			if checker.CheckerIsTypeIdenticalTo(scan.checker, held, member) {
				return true
			}
		}
		return false
	}
	return scan.checker.IsTypeAssignableTo(held, scan.tagType)
}

func tagScanLiteralType(held *checker.Type) bool {
	if held.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range held.Types() {
			if !tagScanLiteralType(member) {
				return false
			}
		}
		return true
	}
	return held.Flags()&(checker.TypeFlagsStringLiteral|
		checker.TypeFlagsNumberLiteral|
		checker.TypeFlagsBigIntLiteral|
		checker.TypeFlagsBooleanLiteral|
		checker.TypeFlagsNull|
		checker.TypeFlagsUndefined|
		checker.TypeFlagsEnumLiteral) != 0
}

func (scan *tagWriteScanner) visit(node *ast.Node) {
	switch node.Kind {
	case ast.KindBinaryExpression:
		binary := node.AsBinaryExpression()
		if ast.IsAssignmentOperator(binary.OperatorToken.Kind) {
			// Defaulted destructuring targets are visited as their own assignment.
			scan.target(node, binary.Left)
		}
	case ast.KindPrefixUnaryExpression:
		unary := node.AsPrefixUnaryExpression()
		if unary.Operator == ast.KindPlusPlusToken || unary.Operator == ast.KindMinusMinusToken {
			scan.target(node, unary.Operand)
		}
	case ast.KindPostfixUnaryExpression:
		scan.target(node, node.AsPostfixUnaryExpression().Operand)
	case ast.KindDeleteExpression:
		scan.target(node, node.AsDeleteExpression().Expression)
	case ast.KindForInStatement, ast.KindForOfStatement:
		scan.target(node, node.AsForInOrOfStatement().Initializer)
	case ast.KindCallExpression, ast.KindNewExpression:
		scan.call(node)
	}
}

func (scan *tagWriteScanner) target(where, written *ast.Node) {
	if written == nil {
		return
	}
	unwrapped := tagScanUnwrap(written)
	switch unwrapped.Kind {
	case ast.KindPropertyAccessExpression:
		if unwrapped.Name().Text() == scan.tag {
			scan.write(where, unwrapped.Expression(), nil, 1, scan.tag)
		}
	case ast.KindElementAccessExpression:
		access := unwrapped.AsElementAccessExpression()
		scan.write(where, access.Expression, access.ArgumentExpression, 2, "[]")
	case ast.KindObjectLiteralExpression:
		for _, property := range unwrapped.AsObjectLiteralExpression().Properties.Nodes {
			switch property.Kind {
			case ast.KindPropertyAssignment:
				scan.target(where, property.AsPropertyAssignment().Initializer)
			case ast.KindSpreadAssignment:
				scan.target(where, property.AsSpreadAssignment().Expression)
			}
		}
	case ast.KindArrayLiteralExpression:
		for _, element := range unwrapped.AsArrayLiteralExpression().Elements.Nodes {
			if element.Kind == ast.KindSpreadElement {
				scan.target(where, element.AsSpreadElement().Expression)
				continue
			}
			scan.target(where, element)
		}
	}
}

// write judges one write at where, into receiver, by key where the write names one by an expression. rule says what
// kind of write it is: 1 a named one, 2 a computed or reflective one, 3 a copy or a change of an existing object.
func (scan *tagWriteScanner) write(where, receiver, key *ast.Node, rule int, form string) {
	described := form
	var named *ast.Node
	if key != nil {
		named = ast.SkipParentheses(key)
		if named.Kind == ast.KindStringLiteral || named.Kind == ast.KindNoSubstitutionTemplateLiteral {
			if named.Text() != scan.tag {
				return
			}
			described += fmt.Sprintf(" %q", named.Text())
		}
	}
	received := scan.checker.GetTypeAtLocation(receiver)
	if !scan.mayReceiveTag(received) {
		return
	}
	if named != nil {
		if loop := scan.forInKeyLoop(where, named); loop != nil && scan.guardedForInKey(where, named, loop) {
			return
		}
	}
	if scan.inWindow(where, receiver) {
		return
	}

	reason := "tag write outside construction window"
	if rule == 2 {
		reason = "key may name tag and write can change it"
	}
	if rule == 3 {
		reason = "source may supply tag to existing target"
	}
	switch form {
	case "Object.setPrototypeOf", "Reflect.setPrototypeOf":
		reason = "prototype change on a possibly tagged target"
	case "Error.captureStackTrace":
		reason = "stack write on a possibly tagged target"
	}
	if received.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 && rule != 3 {
		reason = "receiver is any or unknown"
		if named != nil {
			described += fmt.Sprintf(" receiver=%q", scan.nodeText(receiver))
		}
	}
	// A definite non-carrier allocation can clear any kind of write, not
	// just an indexed write. Unknown producers never clear it.
	reached := scan.receiverReach(receiver)
	if reached.reason == "no tagged allocation reaches" {
		return
	}
	scan.report(where, described, reason+". "+reached.reason, reached.producers...)
}

func (scan *tagWriteScanner) nodeText(node *ast.Node) string {
	file := ast.GetSourceFileOfNode(node)
	return file.Text()[scanner.GetTokenPosOfNode(node, file, false):node.End()]
}

func (scan *tagWriteScanner) report(where *ast.Node, form, reason string, producers ...tagScanProducer) {
	scan.stops = append(scan.stops, tagFixedStop{
		node:      where,
		reason:    fmt.Sprintf("%s: %s", form, reason),
		producers: producers,
	})
}

func (scan *tagWriteScanner) location(where *ast.Node) string {
	file := ast.GetSourceFileOfNode(where)
	line, column := scanner.GetLineAndCharacterOfPosition(file, scanner.GetTokenPosOfNode(where, file, false))
	return fmt.Sprintf("%s:%d:%d", file.FileName().AsString(), line+1, column+1)
}

func (scan *tagWriteScanner) call(where *ast.Node) {
	callee := ast.SkipParentheses(where.Expression())
	arguments := where.Arguments()

	var receiver *ast.Node
	access := tagScanUnwrap(callee)
	if access.Kind == ast.KindPropertyAccessExpression || access.Kind == ast.KindElementAccessExpression {
		receiver = access.Expression()
	}
	apply := false
	if name := tagScanAccessName(access); name != nil {
		if (name.Text() == "call" || name.Text() == "apply") && scan.libraryGlobal(name) {
			callee = ast.SkipParentheses(receiver)
			receiver = nil
			apply = name.Text() == "apply"
		}
	}
	if where.Kind == ast.KindCallExpression {
		written := arguments
		if callee != ast.SkipParentheses(where.Expression()) && len(arguments) != 0 {
			written = arguments[1:]
			if apply {
				written = nil
				if len(arguments) >= 2 {
					list := ast.SkipParentheses(arguments[1])
					if list.Kind == ast.KindArrayLiteralExpression {
						written = list.AsArrayLiteralExpression().Elements.Nodes
					}
				}
			}
		}
		if scan.builtinWrite(where, callee, written) {
			return
		}
		if tagScanWritingBuiltin(scan.reflectiveCall(where, callee)) {
			if received, form := scan.callReceiver(receiver, arguments, apply, true); received != nil {
				scan.report(where, form, "writing builtin has untracked target or key arguments")
			}
			return
		}
	}
	if scan.nonWritingHostCall(callee) {
		return
	}
	if received, _ := scan.callReceiver(receiver, arguments, apply, false); received != nil {
		// The expression's type includes assertions. Optional and non-null
		// syntax leave the same callable after removing null and undefined.
		calleeType := scan.checker.GetTypeAtLocation(callee)
		opaque := scan.opaqueCallee(calleeType)
		if scan.resolvedProgramCall(where, callee) {
			return
		}
		checkerError := calleeType.Flags()&checker.TypeFlagsAny != 0 &&
			calleeType.AsIntrinsicType().IntrinsicName() == "error"
		if (!opaque || checkerError) && scan.optionalLibraryCallee(where, callee) {
			return
		}
		// A function handed in from outside the program (a host callback or an
		// API caller's transformer) that writes kind is outside the contract,
		// since kind is readonly in the public .d.ts. Such a function counts as
		// non-writing. Within the program, this proof holds only while no
		// writing builtin is used as a value.
		if !opaque &&
			where.Kind == ast.KindCallExpression &&
			scan.functionValue(callee, scan.checker.GetNonNullableType(calleeType)) {
			if scan.builtinUse != nil {
				if valued, form := scan.callReceiver(receiver, arguments, apply, true); valued != nil {
					scan.report(where, form+fmt.Sprintf(" callee=%q", scan.nodeText(callee)),
						"writing builtin used as a value at "+scan.location(scan.builtinUse))
				}
			}
			return
		}
		if !opaque && scan.hasKnownCallee(where, callee) {
			return
		}
		reason := "possibly tagged value reaches unresolved callee"
		if opaque {
			reason = "possibly tagged value reaches an any, unknown or Function callee"
		}
		if reaching, form := scan.callReceiver(receiver, arguments, apply, true); reaching != nil {
			scan.report(where, form+fmt.Sprintf(" callee=%q", scan.nodeText(callee)), reason)
		}
	}
}

// A selected program declaration is evidence even when the optional
// continuation's expression type is a union or its member symbol is missing.
func (scan *tagWriteScanner) resolvedProgramCall(where, callee *ast.Node) bool {
	if where.Kind != ast.KindCallExpression || callee != ast.SkipParentheses(where.Expression()) {
		return false
	}
	signature := scan.checker.GetResolvedSignature(where)
	if signature == nil || signature.Declaration() == nil {
		return false
	}
	declaration := signature.Declaration()
	switch declaration.Kind {
	case ast.KindFunctionDeclaration,
		ast.KindMethodDeclaration,
		ast.KindFunctionExpression,
		ast.KindArrowFunction:
		return scan.declarationHasBody(declaration)
	}
	return false
}

// A continuation may carry the checker's optional marker on its receiver.
// Resolve each member on the non-nullish arm before looking up its library signature.
func (scan *tagWriteScanner) optionalLibraryCallee(where, callee *ast.Node) bool {
	reference := tagScanUnwrap(callee)
	if where.Kind != ast.KindCallExpression || callee != ast.SkipParentheses(where.Expression()) ||
		(!ast.IsOptionalChain(where) && !tagScanOptionalMemberChain(reference)) {
		return false
	}
	if signature := scan.checker.GetResolvedSignature(where); signature != nil && tagScanLibrarySignature(signature) {
		return true
	}
	continuation := scan.optionalContinuationType(reference)
	if scan.libraryCallableType(continuation) {
		return true
	}
	// The checker can see only a nullish arm for a captured receiver. Look
	// up the member on its declared arm to recover the inherited signature.
	return scan.libraryCallableType(scan.optionalDeclaredContinuationType(reference))
}

func tagScanOptionalMemberChain(node *ast.Node) bool {
	for step := tagScanUnwrap(node); step != nil; step = tagScanUnwrap(step.Expression()) {
		if ast.IsOptionalChain(step) {
			return true
		}
		if tagScanAccessName(step) == nil {
			break
		}
	}
	return false
}

func (scan *tagWriteScanner) libraryCallableType(callable *checker.Type) bool {
	if callable == nil || scan.opaqueCallee(callable) {
		return false
	}
	signatures := scan.checker.GetSignaturesOfType(
		scan.checker.GetNonNullableType(callable),
		checker.SignatureKindCall,
	)
	if len(signatures) == 0 {
		return false
	}
	for _, signature := range signatures {
		if !tagScanLibrarySignature(signature) {
			return false
		}
	}
	return true
}

func (scan *tagWriteScanner) optionalDeclaredContinuationType(node *ast.Node) *checker.Type {
	if name := tagScanAccessName(node); name != nil {
		owner := scan.optionalDeclaredContinuationType(tagScanUnwrap(node.Expression()))
		if owner == nil || scan.opaqueCallee(owner) {
			return nil
		}
		return scan.checker.GetTypeOfPropertyOfType(scan.checker.GetNonNullableType(owner), name.Text())
	}
	flow := scan.checker.GetTypeAtLocation(node)
	if node.Kind == ast.KindIdentifier && !scan.opaqueCallee(flow) &&
		scan.checker.GetNonNullableType(flow).Flags()&checker.TypeFlagsNever != 0 {
		if symbol := scan.tagValueSymbol(node); symbol != nil {
			return scan.checker.GetTypeOfSymbol(symbol)
		}
	}
	return flow
}

func tagScanStandardLibrary(file *ast.SourceFile) bool {
	return load.IsLibrary(file) || load.IsNodeLibrary(file)
}

func tagScanLibrarySignature(signature *checker.Signature) bool {
	declaration := signature.Declaration()
	return declaration != nil && tagScanStandardLibrary(ast.GetSourceFileOfNode(declaration))
}

func (scan *tagWriteScanner) optionalContinuationType(node *ast.Node) *checker.Type {
	if ast.IsOptionalChain(node) {
		if name := tagScanAccessName(node); name != nil {
			owner := scan.optionalContinuationType(tagScanUnwrap(node.Expression()))
			if owner != nil && !scan.opaqueCallee(owner) {
				return scan.checker.GetTypeOfPropertyOfType(scan.checker.GetNonNullableType(owner), name.Text())
			}
		}
	}
	return scan.checker.GetTypeAtLocation(node)
}

func (scan *tagWriteScanner) functionValue(callee *ast.Node, callable *checker.Type) bool {
	if len(scan.checker.GetSignaturesOfType(callable, checker.SignatureKindCall)) == 0 {
		return false
	}
	// Only a direct reference to a declaration with a scanned body is a
	// direct function or method call. A callable expression can otherwise be
	// a local, property, assertion, logical expression or another call.
	reference := tagScanUnwrap(callee)
	switch reference.Kind {
	case ast.KindIdentifier, ast.KindPropertyAccessExpression, ast.KindElementAccessExpression:
		symbol := scan.checker.GetSymbolAtLocation(reference)
		if symbol != nil && symbol.Flags()&ast.SymbolFlagsAlias != 0 {
			symbol = scan.checker.GetAliasedSymbol(symbol)
		}
		if symbol != nil {
			for _, declaration := range symbol.Declarations() {
				if (declaration.Kind == ast.KindFunctionDeclaration || declaration.Kind == ast.KindMethodDeclaration) &&
					scan.declarationHasBody(declaration) {
					return false
				}
			}
		}
	}
	return true
}

func (scan *tagWriteScanner) findWritingBuiltinUse(node *ast.Node) {
	if scan.builtinUse != nil || tagScanAmbient(node) {
		return
	}
	if node.Kind == ast.KindBindingElement && node.Parent.Kind == ast.KindObjectBindingPattern {
		binding := node.AsBindingElement()
		owner := node.Parent.Parent
		if binding.DotDotDotToken == nil &&
			(owner.Kind == ast.KindVariableDeclaration || owner.Kind == ast.KindParameter) {
			if scan.destructuresWritingBuiltin(owner.Initializer(), binding.PropertyName, node.Name()) {
				scan.builtinUse = node
			}
		}
		return
	}
	if node.Kind == ast.KindBinaryExpression {
		binary := node.AsBinaryExpression()
		left := ast.SkipParentheses(binary.Left)
		if binary.OperatorToken.Kind == ast.KindEqualsToken && left.Kind == ast.KindObjectLiteralExpression {
			for _, property := range left.AsObjectLiteralExpression().Properties.Nodes {
				if scan.destructuresWritingBuiltin(binary.Right, property.Name(), nil) {
					scan.builtinUse = property
					return
				}
			}
		}
		return
	}
	name := tagScanAccessName(node)
	if name == nil ||
		(!tagScanWritingBuiltin("Object."+name.Text()) &&
			!tagScanWritingBuiltin("Reflect."+name.Text()) &&
			!tagScanWritingBuiltin("Error."+name.Text())) {
		return
	}
	builtin := scan.builtinMember(node, name)
	if !tagScanWritingBuiltin(builtin) {
		return
	}
	reference := node
	for reference.Parent != nil &&
		(reference.Parent.Kind == ast.KindParenthesizedExpression ||
			reference.Parent.Kind == ast.KindNonNullExpression) {
		reference = reference.Parent
	}
	parent := reference.Parent
	// V8's optional stack hook is presence-tested in debug.ts. That
	// condition consumes a boolean and cannot pass the function onward.
	if builtin == "Error.captureStackTrace" && parent != nil && parent.Kind == ast.KindIfStatement &&
		parent.AsIfStatement().Expression == reference {
		return
	}
	if parent == nil || parent.Kind != ast.KindCallExpression || parent.Expression() != reference {
		scan.builtinUse = node
	}
}

func (scan *tagWriteScanner) destructuresWritingBuiltin(value, property, fallback *ast.Node) bool {
	owner := tagScanUnwrap(value)
	if owner == nil || owner.Kind != ast.KindIdentifier ||
		(owner.Text() != "Object" && owner.Text() != "Reflect" && owner.Text() != "Error") ||
		!scan.libraryGlobal(owner) {
		return false
	}
	named := property
	if named == nil {
		named = fallback
	}
	if named != nil && named.Kind == ast.KindComputedPropertyName {
		named = tagScanUnwrap(named.Expression())
		if named.Kind != ast.KindStringLiteral && named.Kind != ast.KindNoSubstitutionTemplateLiteral {
			return false
		}
	}
	return named != nil && tagScanWritingBuiltin(owner.Text()+"."+named.Text())
}

func tagScanWritingBuiltin(name string) bool {
	switch name {
	case "Object.assign",
		"Object.defineProperty",
		"Object.defineProperties",
		"Reflect.set",
		"Reflect.defineProperty",
		"Object.setPrototypeOf",
		"Reflect.setPrototypeOf",
		"Reflect.deleteProperty",
		"Error.captureStackTrace":
		return true
	}
	return false
}

func (scan *tagWriteScanner) builtinWrite(where, callee *ast.Node, arguments []*ast.Node) bool {
	form := scan.reflectiveCall(where, callee)
	switch form {
	case "Object.assign", "Object.defineProperties":
		// Object literal spread creates a fresh object. A literal with
		// spread used as an assign source is checked here by its type.
		if len(arguments) != 0 && arguments[0].Kind != ast.KindSpreadElement {
			target := ast.SkipOuterExpressions(arguments[0], ast.OEKParentheses|ast.OEKAssertions)
			if target.Kind == ast.KindObjectLiteralExpression || target.Kind == ast.KindArrayLiteralExpression {
				return true
			}
			for _, source := range arguments[1:] {
				if source.Kind == ast.KindSpreadElement || scan.maySupplyTag(scan.checker.GetTypeAtLocation(source)) {
					scan.write(where, arguments[0], nil, 3, form)
					return true
				}
			}

			return true
		}
	case "Error.captureStackTrace":
		if len(arguments) > 0 && arguments[0].Kind != ast.KindSpreadElement {
			scan.write(where, arguments[0], nil, 3, form)
			return true
		}
	case "Object.setPrototypeOf", "Reflect.setPrototypeOf":
		if len(arguments) >= 2 && arguments[0].Kind != ast.KindSpreadElement {
			scan.write(where, arguments[0], nil, 3, form)
			return true
		}
	case "Object.defineProperty", "Reflect.set", "Reflect.defineProperty", "Reflect.deleteProperty":
		if len(arguments) >= 2 &&
			arguments[0].Kind != ast.KindSpreadElement &&
			arguments[1].Kind != ast.KindSpreadElement {
			scan.write(where, arguments[0], arguments[1], 2, form)
			return true
		}
	}

	return false
}

func (scan *tagWriteScanner) callReceiver(
	receiver *ast.Node,
	arguments []*ast.Node,
	apply, useReach bool,
) (*checker.Type, string) {
	if receiver != nil {
		received := scan.checker.GetTypeAtLocation(receiver)
		if scan.callValueMayCarry(receiver, received, useReach) {
			return received, "call"
		}
	}
	for index, argument := range arguments {
		if argument.Kind == ast.KindSpreadElement {
			spread := scan.checker.GetTypeAtLocation(argument.AsSpreadElement().Expression)
			element := scan.checker.GetIndexTypeOfType(spread, scan.checker.GetNumberType())
			if element == nil || scan.mayReceiveTag(element) {
				return spread, "call spread"
			}
			continue
		}
		passed := scan.checker.GetTypeAtLocation(argument)
		if apply && index == 1 {
			element := scan.checker.GetIndexTypeOfType(passed, scan.checker.GetNumberType())
			if element != nil && scan.mayReceiveTag(element) ||
				passed.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
				return passed, "apply arguments"
			}
		} else if scan.callValueMayCarry(argument, passed, useReach) {
			return passed, "call"
		}
	}
	return nil, ""
}

func (scan *tagWriteScanner) callValueMayCarry(node *ast.Node, carried *checker.Type, useReach bool) bool {
	if !scan.mayReceiveTag(carried) {
		return false
	}
	return !useReach || scan.receiverReach(node).reason != "no tagged allocation reaches"
}

func (scan *tagWriteScanner) opaqueCallee(callable *checker.Type) bool {
	if callable.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown) != 0 {
		return true
	}
	if callable.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range callable.Types() {
			if scan.opaqueCallee(member) {
				return true
			}
		}
	}
	if symbol := callable.Symbol(); symbol != nil && symbol.Name() == "Function" {
		for _, declaration := range symbol.Declarations() {
			if load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
				return true
			}
		}
	}
	return false
}

func tagScanAmbient(node *ast.Node) bool {
	if node == nil {
		return false
	}
	file := ast.GetSourceFileOfNode(node)
	return node.Flags&ast.NodeFlagsAmbient != 0 || file != nil && file.IsDeclarationFile
}

func (scan *tagWriteScanner) ambientBinding(callee *ast.Node) bool {
	for node := callee; node != nil; {
		symbol := scan.checker.GetSymbolAtLocation(node)
		if symbol != nil && symbol.Flags()&ast.SymbolFlagsAlias != 0 {
			symbol = scan.checker.GetAliasedSymbol(symbol)
		}
		if symbol != nil && tagScanAmbient(symbol.ValueDeclaration()) {
			return true
		}
		if node.Kind != ast.KindPropertyAccessExpression && node.Kind != ast.KindElementAccessExpression {
			break
		}
		node = ast.SkipParentheses(node.Expression())
	}
	return false
}

func (scan *tagWriteScanner) hasKnownCallee(where, callee *ast.Node) bool {
	callable := scan.checker.GetTypeAtLocation(callee)
	if callable.Flags()&checker.TypeFlagsUnion == 0 {
		if callee == ast.SkipParentheses(where.Expression()) {
			if signature := scan.checker.GetResolvedSignature(where); signature != nil &&
				(scan.declarationHasBody(signature.Declaration()) || tagScanAmbient(signature.Declaration())) {
				return true
			}
		}
		symbol := scan.checker.GetSymbolAtLocation(callee)
		if symbol != nil && symbol.Flags()&ast.SymbolFlagsAlias != 0 {
			symbol = scan.checker.GetAliasedSymbol(symbol)
		}
		if symbol != nil && symbol.ValueDeclaration() != nil {
			declaration := symbol.ValueDeclaration()
			if scan.declarationHasBody(declaration) {
				return true
			}
			if declaration.Kind == ast.KindVariableDeclaration && declaration.Parent.Flags&ast.NodeFlagsConst != 0 {
				initializer := declaration.AsVariableDeclaration().Initializer
				if initializer != nil {
					initializer = ast.SkipOuterExpressions(initializer, ast.OEKParentheses|ast.OEKAssertions)
					if ast.IsFunctionLike(initializer) && scan.declarationHasBody(initializer) {
						return true
					}
				}
			}
		}
	}
	kind := checker.SignatureKindCall
	if where.Kind == ast.KindNewExpression {
		kind = checker.SignatureKindConstruct
	}
	return scan.typeHasKnownCallee(callable, kind) || scan.ambientBinding(callee)
}

func (scan *tagWriteScanner) typeHasKnownCallee(callable *checker.Type, kind checker.SignatureKind) bool {
	if callable.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range callable.Types() {
			if !scan.typeHasKnownCallee(member, kind) {
				return false
			}
		}
		return true
	}
	signatures := scan.checker.GetSignaturesOfType(callable, kind)
	if len(signatures) == 0 {
		return false
	}
	for _, signature := range signatures {
		if !scan.declarationHasBody(signature.Declaration()) && !tagScanAmbient(signature.Declaration()) {
			return false
		}
	}
	return true
}

func (scan *tagWriteScanner) declarationHasBody(node *ast.Node) bool {
	if node == nil || !scan.files[ast.GetSourceFileOfNode(node)] {
		return false
	}
	if node.Body() != nil {
		return true
	}
	// An overload's selected signature has no body. Its symbol can still
	// name an implementation in the program.
	if symbol := scan.checker.GetSymbolOfDeclaration(node); symbol != nil {
		for _, declaration := range symbol.Declarations() {
			if declaration.Body() != nil && scan.files[ast.GetSourceFileOfNode(declaration)] {
				return true
			}
		}
	}
	return false
}

func tagScanAccessName(callee *ast.Node) *ast.Node {
	switch callee.Kind {
	case ast.KindPropertyAccessExpression:
		return callee.Name()
	case ast.KindElementAccessExpression:
		key := ast.SkipParentheses(callee.AsElementAccessExpression().ArgumentExpression)
		if key.Kind == ast.KindStringLiteral || key.Kind == ast.KindNoSubstitutionTemplateLiteral {
			return key
		}
	}
	return nil
}

func (scan *tagWriteScanner) builtinMember(access, name *ast.Node) string {
	owner := ast.SkipParentheses(access.Expression())
	if owner.Kind == ast.KindIdentifier &&
		(owner.Text() == "Object" || owner.Text() == "Reflect" || owner.Text() == "Error") &&
		scan.libraryGlobal(owner) {
		return owner.Text() + "." + name.Text()
	}
	if symbol := scan.checker.GetSymbolAtLocation(name); symbol != nil {
		for _, declaration := range symbol.Declarations() {
			if builtin := tagScanBuiltinDeclaration(declaration); builtin != "" {
				return builtin
			}
		}
	}
	return ""
}

func tagScanBuiltinDeclaration(declaration *ast.Node) string {
	if declaration == nil || declaration.Name() == nil ||
		!tagScanStandardLibrary(ast.GetSourceFileOfNode(declaration)) {
		return ""
	}
	owner := declaration.Parent
	if owner.Kind == ast.KindInterfaceDeclaration {
		switch owner.Name().Text() {
		case "ObjectConstructor":
			return "Object." + declaration.Name().Text()
		case "ErrorConstructor":
			return "Error." + declaration.Name().Text()
		}
	}
	if owner.Kind == ast.KindModuleBlock && owner.Parent.Name().Text() == "Reflect" {
		return "Reflect." + declaration.Name().Text()
	}
	return ""
}

func (scan *tagWriteScanner) reflectiveCall(where, callee *ast.Node) string {
	if name := tagScanAccessName(callee); name != nil {
		if builtin := scan.builtinMember(callee, name); builtin != "" {
			return builtin
		}
	}
	// A typed alias of a builtin retains its declaration on the signature.
	if len(where.Arguments()) >= 2 && callee == ast.SkipParentheses(where.Expression()) {
		if signature := scan.checker.GetResolvedSignature(where); signature != nil {
			return tagScanBuiltinDeclaration(signature.Declaration())
		}
	}
	return ""
}

func (scan *tagWriteScanner) libraryGlobal(node *ast.Node) bool {
	symbol := scan.checker.GetSymbolAtLocation(node)
	if symbol != nil {
		for _, declaration := range symbol.Declarations() {
			if file := ast.GetSourceFileOfNode(declaration); file != nil && load.IsLibrary(file) {
				return true
			}
		}
	}
	return false
}

// A shorthand names the property to GetSymbolAtLocation. For a value read
// or write, including a destructuring target, follow the binding it refers to.
func (scan *tagWriteScanner) valueSymbol(node *ast.Node) *ast.Symbol {
	if parent := node.Parent; parent != nil &&
		parent.Kind == ast.KindShorthandPropertyAssignment &&
		parent.Name() == node {
		return scan.checker.GetShorthandAssignmentValueSymbol(parent)
	}
	return scan.checker.GetSymbolAtLocation(node)
}

// A for-in key gets the clone-loop certificate only from its own loop's
// leading guard. The general expression guards do not certify these writes.
func (scan *tagWriteScanner) forInKeyLoop(where, key *ast.Node) *ast.Node {
	if key.Kind != ast.KindIdentifier {
		return nil
	}
	symbol := scan.valueSymbol(key)
	if symbol == nil {
		return nil
	}
	for child := where; child.Parent != nil; child = child.Parent {
		owner := child.Parent
		if ast.IsFunctionLike(owner) {
			break
		}
		if owner.Kind != ast.KindForInStatement || owner.AsForInOrOfStatement().Statement != child {
			continue
		}
		initializer := owner.Initializer()
		if initializer.Kind == ast.KindVariableDeclarationList {
			declarations := initializer.AsVariableDeclarationList().Declarations.Nodes
			if len(declarations) == 1 && scan.valueSymbol(declarations[0].Name()) == symbol {
				return owner
			}
		} else if initializer.Kind == ast.KindIdentifier && scan.valueSymbol(initializer) == symbol {
			return owner
		}
	}
	return nil
}

func (scan *tagWriteScanner) guardedForInKey(where, key, loop *ast.Node) bool {
	initializer, body := loop.Initializer(), loop.AsForInOrOfStatement().Statement
	if initializer.Kind != ast.KindVariableDeclarationList ||
		initializer.Flags&ast.NodeFlagsConst == 0 ||
		body.Kind != ast.KindBlock {
		return false
	}
	statements := body.AsBlock().Statements.Nodes
	if len(statements) == 0 || statements[0].Kind != ast.KindIfStatement {
		return false
	}
	guard := statements[0].AsIfStatement()
	condition := ast.SkipParentheses(guard.Expression)
	if condition.Kind != ast.KindBinaryExpression {
		return false
	}
	binary := condition.AsBinaryExpression()
	left, right := ast.SkipParentheses(binary.Left), ast.SkipParentheses(binary.Right)
	if left.Kind == ast.KindStringLiteral {
		left, right = right, left
	}
	symbol := scan.valueSymbol(key)
	if left.Kind != ast.KindIdentifier || scan.valueSymbol(left) != symbol ||
		right.Kind != ast.KindStringLiteral || right.Text() != scan.tag {
		return false
	}
	child := where
	for child.Parent != body && child.Parent != statements[0] {
		child = child.Parent
	}
	switch binary.OperatorToken.Kind {
	case ast.KindEqualsEqualsEqualsToken:
		if child == statements[0] || child.Parent == statements[0] || guard.ElseStatement != nil ||
			!tagScanContinue(guard.ThenStatement) {
			return false
		}
	case ast.KindExclamationEqualsEqualsToken:
		if child != guard.ThenStatement &&
			(child == statements[0] || child.Parent == statements[0] || !tagScanContinue(guard.ElseStatement)) {
			return false
		}
	default:
		return false
	}
	assigned := false
	tagScanWalk(body, func(node *ast.Node) {
		if !assigned && node.Kind == ast.KindIdentifier && ast.IsAssignmentTarget(node) {
			assigned = scan.valueSymbol(node) == symbol
		}
	})
	return !assigned
}

func tagScanContinue(node *ast.Node) bool {
	statement := node
	if statement != nil && statement.Kind == ast.KindBlock && len(statement.AsBlock().Statements.Nodes) == 1 {
		statement = statement.AsBlock().Statements.Nodes[0]
	}
	return statement != nil &&
		statement.Kind == ast.KindContinueStatement &&
		statement.AsContinueStatement().Label == nil
}

func (scan *tagWriteScanner) inWindow(where, receiver *ast.Node) bool {
	if ast.SkipParentheses(receiver).Kind != ast.KindThisKeyword || where.Kind != ast.KindBinaryExpression {
		return false
	}
	binary := where.AsBinaryExpression()
	if binary.OperatorToken.Kind != ast.KindEqualsToken ||
		(binary.Left.Kind != ast.KindPropertyAccessExpression &&
			binary.Left.Kind != ast.KindElementAccessExpression) {
		return false
	}
	if where.Parent.Kind != ast.KindExpressionStatement ||
		!tagScanWithoutThis(binary.Right) ||
		!scan.constructionField(binary.Left) {
		return false
	}
	// Only follow straight-line blocks and conditional branches. A loop could
	// execute an escape after the write and then revisit it.
	for child := where.Parent; child.Parent != nil; child = child.Parent {
		parent := child.Parent
		switch parent.Kind {
		case ast.KindBlock:
			for _, previous := range parent.AsBlock().Statements.Nodes {
				if previous == child {
					break
				}
				if !scan.beforeEscape(previous) {
					return false
				}
			}
		case ast.KindIfStatement:
			if !tagScanWithoutThis(parent.AsIfStatement().Expression) {
				return false
			}
		case ast.KindConstructor, ast.KindFunctionDeclaration:
			return child == parent.Body() && scan.startsWithFreshThis(parent)
		default:
			return false
		}
	}
	return false
}

func (scan *tagWriteScanner) startsWithFreshThis(owner *ast.Node) bool {
	if owner.Kind == ast.KindConstructor {
		for _, member := range owner.Parent.Members() {
			if member.Kind == ast.KindPropertyDeclaration {
				initializer := member.AsPropertyDeclaration().Initializer
				if initializer != nil && !tagScanWithoutThis(initializer) {
					return false
				}
			}
		}
	} else {
		symbol := scan.checker.GetSymbolOfDeclaration(owner)
		if !closedKindDeclaresThis(owner) || symbol == nil || tagFixedHasOutsideCallers(owner) ||
			!scan.newOnly[scan.checker.GetExportSymbolOfSymbol(symbol)] {
			return false
		}
	}
	for _, parameter := range owner.Parameters() {
		initializer := parameter.AsParameterDeclaration().Initializer
		if initializer != nil && !tagScanWithoutThis(initializer) {
			return false
		}
	}
	return true
}

func (scan *tagWriteScanner) constructionField(target *ast.Node) bool {
	receiver := target.Expression()
	var name string
	if target.Kind == ast.KindPropertyAccessExpression {
		name = target.Name().Text()
	} else {
		key := ast.SkipParentheses(target.AsElementAccessExpression().ArgumentExpression)
		if key.Kind != ast.KindStringLiteral && key.Kind != ast.KindNoSubstitutionTemplateLiteral {
			return false
		}
		name = key.Text()
	}
	property := scan.checker.GetPropertyOfType(scan.checker.GetTypeAtLocation(receiver), name)
	return property != nil && property.Flags()&(ast.SymbolFlagsGetAccessor|ast.SymbolFlagsSetAccessor) == 0
}

func (scan *tagWriteScanner) beforeEscape(statement *ast.Node) bool {
	if tagScanWithoutThis(statement) {
		return true
	}
	if statement.Kind != ast.KindExpressionStatement || statement.Expression().Kind != ast.KindBinaryExpression {
		return false
	}
	assignment := statement.Expression().AsBinaryExpression()
	return assignment.OperatorToken.Kind == ast.KindEqualsToken &&
		(assignment.Left.Kind == ast.KindPropertyAccessExpression ||
			assignment.Left.Kind == ast.KindElementAccessExpression) &&
		assignment.Left.Expression().Kind == ast.KindThisKeyword &&
		tagScanWithoutThis(assignment.Right) &&
		scan.constructionField(assignment.Left)
}

func tagScanWithoutThis(expression *ast.Node) bool {
	free := true
	tagScanWalk(expression, func(node *ast.Node) {
		free = free && node.Kind != ast.KindThisKeyword && node.Kind != ast.KindSuperKeyword
	})
	return free
}

func isTagScanCalleeWrapper(parent, child *ast.Node) bool {
	switch parent.Kind {
	case ast.KindParenthesizedExpression,
		ast.KindNonNullExpression,
		ast.KindAsExpression,
		ast.KindTypeAssertionExpression,
		ast.KindSatisfiesExpression:
		return parent.Expression() == child
	}
	return false
}

func (scan *tagWriteScanner) tagValueSymbol(reference *ast.Node) *ast.Symbol {
	symbol := scan.checker.GetSymbolAtLocation(reference)
	if symbol == nil {
		if name := tagScanAccessName(reference); name != nil {
			symbol = scan.checker.GetSymbolAtLocation(name)
		}
	}
	if reference.Kind == ast.KindIdentifier && reference.Parent.Kind == ast.KindShorthandPropertyAssignment {
		symbol = scan.checker.GetShorthandAssignmentValueSymbol(reference.Parent)
	}
	if symbol != nil && symbol.Flags()&ast.SymbolFlagsAlias != 0 {
		symbol = scan.checker.GetAliasedSymbol(symbol)
	}
	return symbol
}

// Match the actual Node require binding, not a program function that happens
// to have the same spelling or an arbitrary object's install property.
func (scan *tagWriteScanner) nonWritingHostCall(callee *ast.Node) bool {
	access := tagScanUnwrap(callee)
	name := tagScanAccessName(access)
	if name == nil {
		return false
	}
	receiver := tagScanUnwrap(access.Expression())
	if receiver == nil || receiver.Kind != ast.KindCallExpression {
		return false
	}
	require := tagScanUnwrap(receiver.Expression())
	arguments := receiver.Arguments()
	if require.Kind != ast.KindIdentifier || require.Text() != "require" || len(arguments) != 1 ||
		arguments[0].Kind != ast.KindStringLiteral {
		return false
	}
	if _, named := hostBindingNonWritingCalls[arguments[0].Text()+"."+name.Text()]; !named {
		return false
	}
	symbol := scan.tagValueSymbol(require)
	if symbol != nil {
		for _, declaration := range symbol.Declarations() {
			if load.IsNodeLibrary(ast.GetSourceFileOfNode(declaration)) {
				return true
			}
		}
	}
	return false
}
