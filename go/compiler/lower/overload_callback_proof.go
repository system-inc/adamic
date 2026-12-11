package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

// overloadCallbackProof carries the overload's rigid array types across direct
// forwards. Array confinement is checked independently of callback uses so an
// array-only hand-off cannot establish a new way to invoke the callback.
type overloadCallbackProof struct {
	lowering *lowering
	root     *ast.Node
	promised *checker.Signature
	visiting map[*ast.Node]bool
	reads    []overloadCallbackRead
	moved    bool
}

func (proof *overloadCallbackProof) body(frame overloadCallbackFrame) bool {
	lowering := proof.lowering
	function := frame.function
	if proof.visiting[function] || !overloadCertificateFunction(function) ||
		overloadThisParameter(function) || overloadCallbackReadsArguments(function) {
		return false
	}
	proof.visiting[function] = true
	defer delete(proof.visiting, function)
	var visit func(*ast.Node, bool) bool
	visit = func(node *ast.Node, nested bool) bool {
		if ast.IsPartOfTypeNode(node) {
			return false
		}
		if ast.IsIdentifier(node) && lowering.valueSymbol(node) == frame.callback {
			if lowering.overloadCallbackPresenceTest(node) {
				return false
			}
			if lowering.overloadCallbackTruthiness(frame.callback, node) {
				proof.moved = true
				return false
			}
			if nested {
				return true
			}
			if lowering.overloadCallbackCall(function, proof.root, node, proof.promised, func(
				argument *ast.Node,
				expected *checker.Type,
			) *checker.Type {
				if element := proof.element(frame, argument, expected); element != nil {
					proof.moved = true
					return element
				}
				if function == lowering.censusImplementation(proof.root) {
					return lowering.overloadCallbackArgument(function, proof.root, argument)
				}
				return lowering.concrete(lowering.checker.GetTypeAtLocation(argument))
			}) {
				return false
			}
			return !proof.forward(frame, node)
		}
		inner := nested || ast.IsFunctionLike(node) || ast.IsClassLike(node)
		return node.ForEachChild(func(child *ast.Node) bool { return visit(child, inner) })
	}
	for _, parameter := range function.Parameters() {
		if initializer := parameter.Initializer(); initializer != nil && visit(initializer, true) {
			return false
		}
	}
	return !visit(function.Body(), false)
}

func (proof *overloadCallbackProof) element(
	frame overloadCallbackFrame,
	argument *ast.Node,
	expected *checker.Type,
) *checker.Type {
	lowering := proof.lowering
	read := overloadCallbackUnwrap(argument)
	declared := (*checker.Type)(nil)
	if ast.IsIdentifier(read) {
		symbol := lowering.valueSymbol(read)
		if symbol == nil {
			return nil
		}
		binding := symbol.ValueDeclaration()
		if binding == nil || binding.Kind != ast.KindVariableDeclaration || !ast.IsIdentifier(binding.Name()) ||
			!ast.IsVarConst(binding) || ast.GetContainingFunction(binding) != frame.function {
			return nil
		}
		if frame.function.Body().ForEachChild(func(node *ast.Node) bool {
			return proof.captured(node, frame.function, symbol)
		}) {
			return nil
		}
		declared = lowering.concrete(lowering.checker.GetTypeAtLocation(binding.Name()))
		read = overloadCallbackUnwrap(binding.Initializer())
		if read == nil {
			// Keep the existing own-body for-of road and its allowlist intact.
			// A forwarded body instead uses the carried array at the new position.
			if frame.function == lowering.censusImplementation(proof.root) || binding.Parent == nil ||
				binding.Parent.Kind != ast.KindVariableDeclarationList || binding.Parent.Parent == nil ||
				binding.Parent.Parent.Kind != ast.KindForOfStatement ||
				len(binding.Parent.AsVariableDeclarationList().Declarations.Nodes) != 1 {
				return nil
			}
			loop := binding.Parent.Parent.AsForInOrOfStatement()
			if loop.AwaitModifier != nil || loop.Initializer != binding.Parent {
				return nil
			}
			read = loop.AsNode()
		}
	}
	if read == nil || (read.Kind != ast.KindElementAccessExpression && read.Kind != ast.KindForOfStatement) {
		return nil
	}
	receiver := ast.SkipParentheses(read.Expression())
	if !ast.IsIdentifier(receiver) {
		return nil
	}
	symbol := lowering.valueSymbol(receiver)
	admitted := frame.arrays[symbol]
	if admitted == nil ||
		(read.Kind == ast.KindElementAccessExpression && !lowering.overloadFilterElementAccess(read, symbol)) {
		return nil
	}
	element := lowering.checker.GetIndexTypeOfType(
		lowering.checker.GetNonNullableType(admitted),
		lowering.checker.GetNumberType(),
	)
	if element == nil {
		return nil
	}
	if declared == nil {
		own := lowering.checker.GetNonNullableType(lowering.checker.GetTypeOfSymbol(symbol))
		declared = lowering.concrete(lowering.checker.GetIndexTypeOfType(own, lowering.checker.GetNumberType()))
		if declared == nil {
			return nil
		}
		// A plain unchecked indexed read may yield undefined. Retain that arm.
		if lowering.censusHasUndefined(lowering.checker.GetTypeAtLocation(read)) {
			declared = lowering.checker.GetUnionType([]*checker.Type{declared, lowering.checker.GetUndefinedType()})
			element = lowering.checker.GetUnionType([]*checker.Type{element, lowering.checker.GetUndefinedType()})
		}
	} else if lowering.censusHasUndefined(declared) {
		element = lowering.checker.GetUnionType([]*checker.Type{element, lowering.checker.GetUndefinedType()})
	}
	flow := lowering.concrete(lowering.checker.GetTypeAtLocation(argument))
	switch flow {
	case declared:
	case lowering.checker.GetNonNullableType(declared):
		element = lowering.checker.GetNonNullableType(element)
	default:
		return nil
	}
	checked := len(proof.reads)
	if !lowering.censusRelated(element, expected) ||
		!proof.array(frame.function, symbol, frame.callback, true, map[*ast.Node]bool{}) {
		proof.reads = proof.reads[:checked]
		return nil
	}
	return element
}

func (proof *overloadCallbackProof) captured(node, function *ast.Node, symbol *ast.Symbol) bool {
	if ast.IsPartOfTypeNode(node) {
		return false
	}
	return (ast.IsIdentifier(node) && proof.lowering.valueSymbol(node) == symbol &&
		ast.GetContainingFunction(node) != function) ||
		node.ForEachChild(func(child *ast.Node) bool { return proof.captured(child, function, symbol) })
}

func (proof *overloadCallbackProof) target(reference *ast.Node) (*ast.CallExpression, *ast.Node, int) {
	lowering := proof.lowering
	child, parent := reference, reference.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		child, parent = parent, parent.Parent
	}
	if parent == nil || parent.Kind != ast.KindCallExpression {
		return nil, nil, -1
	}
	call := parent.AsCallExpression()
	if call.QuestionDotToken != nil || parent.Flags&ast.NodeFlagsOptionalChain != 0 {
		return nil, nil, -1
	}
	position := -1
	for index, argument := range call.Arguments.Nodes {
		if argument.Kind == ast.KindSpreadElement {
			return nil, nil, -1
		}
		if argument == child {
			position = index
			break
		}
	}
	if position < 0 {
		return nil, nil, -1
	}
	callee := ast.SkipParentheses(call.Expression)
	switch callee.Kind {
	case ast.KindIdentifier:
	case ast.KindPropertyAccessExpression:
		// A structural object with the same type is not that binding.
		if callee.Flags&ast.NodeFlagsOptionalChain != 0 ||
			!ast.IsIdentifier(callee.Expression()) || !lowering.namespaceMember(callee) {
			return nil, nil, -1
		}
	default:
		return nil, nil, -1
	}
	symbol := lowering.symbol(callee)
	if symbol == nil || lowering.assignedSymbol(symbol) {
		return nil, nil, -1
	}
	var target *ast.Node
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind != ast.KindFunctionDeclaration {
			return nil, nil, -1
		}
		if declaration.Body() == nil {
			continue
		}
		file := ast.GetSourceFileOfNode(declaration)
		if target != nil || file == nil || load.IsLibrary(file) || load.IsPrelude(file) ||
			!overloadCertificateFunction(declaration) || overloadThisParameter(declaration) ||
			overloadCallbackReadsArguments(declaration) {
			return nil, nil, -1
		}
		target = declaration
	}
	if target == nil || position >= len(target.Parameters()) ||
		!overloadCallbackPlainParameter(target.Parameters()[position]) {
		return nil, nil, -1
	}
	return call, target, position
}

func (proof *overloadCallbackProof) forward(frame overloadCallbackFrame, reference *ast.Node) bool {
	lowering := proof.lowering
	call, target, position := proof.target(reference)
	if target == nil {
		return false
	}
	destination := overloadCallbackFrame{function: target,
		callback: lowering.symbol(target.Parameters()[position].Name()), arrays: map[*ast.Symbol]*checker.Type{}}
	if destination.callback == nil {
		return false
	}
	for index, argument := range call.Arguments.Nodes {
		if argument.Kind == ast.KindSpreadElement {
			break
		}
		value := ast.SkipParentheses(argument)
		if !ast.IsIdentifier(value) {
			continue
		}
		symbol := lowering.valueSymbol(value)
		if frame.arrays[symbol] == nil {
			continue
		}
		if index >= len(target.Parameters()) || !overloadCallbackPlainParameter(target.Parameters()[index]) ||
			!proof.array(frame.function, symbol, frame.callback, true, map[*ast.Node]bool{}) {
			return false
		}
		destination.arrays[lowering.valueSymbol(target.Parameters()[index].Name())] = frame.arrays[symbol]
	}
	if len(destination.arrays) == 0 {
		return false
	}
	proof.moved = true
	return proof.body(destination)
}

// Mutates: visiting holds the functions on the walk's path, each marked going in and deleted coming out, so the
// caller's set comes back as it went in.
func (proof *overloadCallbackProof) array(
	function *ast.Node,
	symbol, callback *ast.Symbol,
	mayReturn bool,
	visiting map[*ast.Node]bool,
) bool {
	lowering := proof.lowering
	if symbol == nil || visiting[function] || overloadCallbackReadsArguments(function) ||
		lowering.overloadCallbackAssigned(function, symbol) {
		return false
	}
	position := -1
	for index, parameter := range function.Parameters() {
		if lowering.valueSymbol(parameter.Name()) == symbol {
			position = index
			break
		}
	}
	if position < 0 || !overloadCallbackPlainParameter(function.Parameters()[position]) {
		return false
	}
	visiting[function] = true
	defer delete(visiting, function)
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsPartOfTypeNode(node) {
			return false
		}
		if ast.IsIdentifier(node) &&
			lowering.valueSymbol(node) == symbol &&
			node != function.Parameters()[position].Name() {
			if ast.GetContainingFunction(node) != function {
				return true
			}
			return !proof.arrayUse(function, symbol, callback, position, node, mayReturn, visiting)
		}
		return node.ForEachChild(visit)
	}
	return !function.ForEachChild(visit)
}

func (proof *overloadCallbackProof) arrayUse(
	function *ast.Node,
	symbol, callback *ast.Symbol,
	position int,
	reference *ast.Node,
	mayReturn bool,
	visiting map[*ast.Node]bool,
) bool {
	lowering := proof.lowering
	if lowering.overloadCallbackPresenceTest(reference) {
		return true
	}
	child, parent := reference, reference.Parent
	for parent != nil && parent.Kind == ast.KindParenthesizedExpression {
		child, parent = parent, parent.Parent
	}
	if parent == nil {
		return false
	}
	switch parent.Kind {
	case ast.KindElementAccessExpression, ast.KindPropertyAccessExpression:
		if parent.Expression() != child || parent.Flags&ast.NodeFlagsOptionalChain != 0 {
			return false
		}
		for access := parent; access.Parent != nil; access = access.Parent {
			if ast.IsAssignmentTarget(access) || access.Parent.Kind == ast.KindDeleteExpression {
				return false
			}
			switch access.Parent.Kind {
			case ast.KindParenthesizedExpression, ast.KindNonNullExpression, ast.KindAsExpression,
				ast.KindTypeAssertionExpression, ast.KindSatisfiesExpression:
				continue
			}
			break
		}
		if parent.Kind == ast.KindElementAccessExpression {
			return lowering.overloadFilterElementAccess(parent, symbol)
		}
		name := parent.Name().Text()
		use := parent
		for use.Parent != nil && use.Parent.Kind == ast.KindParenthesizedExpression {
			use = use.Parent
		}
		if use.Parent != nil && use.Parent.Kind == ast.KindCallExpression && use.Parent.Expression() == use {
			return name == "slice" && !lowering.overloadCallbackOwnSlice() &&
				lowering.overloadFilterSlice(use.Parent, symbol)
		}
		if use.Parent != nil && use.Parent.Kind == ast.KindTaggedTemplateExpression {
			return false
		}
		proof.reads = append(proof.reads, overloadCallbackRead{function, position, name})
		return true
	case ast.KindForOfStatement:
		loop := parent.AsForInOrOfStatement()
		return loop.Expression == child && loop.AwaitModifier == nil
	}
	// These wrappers preserve the array's identity. They never authorize using
	// a cast array as the destination of a forward.
	for parent != nil && (parent.Kind == ast.KindParenthesizedExpression ||
		parent.Kind == ast.KindAsExpression || parent.Kind == ast.KindTypeAssertionExpression) {
		child, parent = parent, parent.Parent
	}
	if parent == nil {
		return false
	}
	if parent.Kind == ast.KindBinaryExpression {
		binary := parent.AsBinaryExpression()
		return (binary.Left == child || binary.Right == child) &&
			(binary.OperatorToken.Kind == ast.KindEqualsEqualsEqualsToken ||
				binary.OperatorToken.Kind == ast.KindExclamationEqualsEqualsToken)
	}
	if parent.Kind == ast.KindReturnStatement {
		// An array-only callee would give the caller a new name for the array.
		return parent.Expression() == child && mayReturn
	}
	call, target, index := proof.target(reference)
	if target == nil {
		return false
	}
	var forwarded *ast.Symbol
	for destination, argument := range call.Arguments.Nodes {
		value := ast.SkipParentheses(argument)
		if callback != nil && ast.IsIdentifier(value) && lowering.valueSymbol(value) == callback {
			if destination >= len(target.Parameters()) ||
				!overloadCallbackPlainParameter(target.Parameters()[destination]) {
				return false
			}
			forwarded = lowering.symbol(target.Parameters()[destination].Name())
		}
	}
	// The entire callback body walk checks every mention of the callback.
	// Stores and unproved passes fail there, as do captures other than
	// presence tests. The hand-off cannot obtain the callback through them.
	return proof.array(target, lowering.symbol(target.Parameters()[index].Name()), forwarded,
		forwarded != nil && proof.terminalForward(function, call.AsNode(), callback), visiting)
}

// Returning the array from a forward can create an alias in the caller.
// Follow that return only when the forward is a direct body statement or
// initializer and the caller never uses the callback again.
func (proof *overloadCallbackProof) terminalForward(function, call *ast.Node, callback *ast.Symbol) bool {
	parent := call.Parent
	if parent == nil {
		return false
	}
	if parent.Kind == ast.KindVariableDeclaration && parent.Initializer() == call && parent.Parent != nil {
		parent = parent.Parent.Parent
	}
	if parent == nil || parent.Parent != function.Body() {
		return false
	}
	var later ast.Visitor
	later = func(node *ast.Node) bool {
		if ast.IsPartOfTypeNode(node) {
			return false
		}
		return ast.IsIdentifier(node) && node.Pos() >= call.End() && proof.lowering.valueSymbol(node) == callback ||
			node.ForEachChild(later)
	}
	return !function.Body().ForEachChild(later)
}
