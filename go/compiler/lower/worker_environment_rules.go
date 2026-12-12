package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

type workerEnvironmentRules struct {
	lowering        *lowering
	environment     *checker.Type
	exhausted       bool
	capabilitySites map[ir.SourcePosition]bool
}

func (rules *workerEnvironmentRules) exact(subjectType *checker.Type) bool {
	return rules.environment != nil &&
		subjectType != nil &&
		subjectType.Symbol() != nil &&
		subjectType.Symbol() == rules.environment.Symbol() &&
		subjectType.Flags()&checker.TypeFlagsObject != 0
}

// A predicate or assertion can narrow the environment to an intersection without
// its own symbol. Such a value still observes the projected environment. Unions
// are deliberately excluded here: the declaration slot rule refuses them.
func (rules *workerEnvironmentRules) environmentValue(subjectType *checker.Type) bool {
	if rules.exact(subjectType) {
		return true
	}
	if subjectType != nil && subjectType.Flags()&checker.TypeFlagsIntersection != 0 {
		for _, part := range subjectType.Types() {
			if rules.environmentValue(part) {
				return true
			}
		}
	}
	return false
}

// Lower's #bxaz0p1 slot rule: the environment interface is admitted only as the
// handler's parameter, a const local or a parameter of that exact interface.
// A class field or a this holding it refuses. Walk every type position, not names
// of bindings: aliases, unions, containers and callable views cannot hide it.
// Mutates: seen is the walk's set of types met, shared with every call the walk makes, so each type is walked once.
func (rules *workerEnvironmentRules) holds(
	subjectType *checker.Type,
	seen map[*checker.Type]bool,
	depth int,
	kvOnly bool,
) bool {
	if subjectType == nil || seen[subjectType] {
		return false
	}
	if (!kvOnly && rules.exact(subjectType)) || rules.kv(subjectType) {
		return true
	}
	seen[subjectType] = true
	if depth >= 64 {
		rules.exhausted = true
		return true
	}
	if alias := subjectType.Alias(); alias != nil {
		for _, argument := range alias.TypeArguments() {
			if rules.holds(argument, seen, depth+1, kvOnly) {
				return true
			}
		}
	}
	var next []*checker.Type
	switch {
	case subjectType.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0:
		next = subjectType.Types()
	case subjectType.Flags()&checker.TypeFlagsInstantiableNonPrimitive != 0:
		next = append(next, rules.lowering.checker.GetBaseConstraintOfType(subjectType))
	case subjectType.Flags()&checker.TypeFlagsObject != 0:
		if subjectType.ObjectFlags()&checker.ObjectFlagsReference != 0 {
			next = append(next, rules.lowering.checker.GetTypeArguments(subjectType)...)
		}
		// As the host-view walk does, inspect a library container's payloads,
		// not Promise.then's recursively instantiated library signatures.
		if !rules.lowering.nodeLibraryContainer(subjectType) {
			for _, field := range rules.lowering.checker.GetPropertiesOfType(subjectType) {
				next = append(next, rules.lowering.checker.GetTypeOfSymbol(field))
			}
			for _, index := range rules.lowering.checker.GetIndexInfosOfType(subjectType) {
				next = append(next, index.ValueType())
			}
			for _, kind := range []checker.SignatureKind{checker.SignatureKindCall, checker.SignatureKindConstruct} {
				for _, signature := range rules.lowering.checker.GetSignaturesOfType(subjectType, kind) {
					next = append(next, rules.lowering.checker.GetReturnTypeOfSignature(signature))
					for _, parameter := range signature.Parameters() {
						next = append(next, rules.lowering.checker.GetTypeOfSymbol(parameter))
					}
				}
			}
		}
	}
	for _, inside := range next {
		if rules.holds(inside, seen, depth+1, kvOnly) {
			return true
		}
	}
	return false
}

func (rules *workerEnvironmentRules) refused(node *ast.Node, form string) error {
	return &Refused{Where: rules.lowering.program.Where(node), What: "a worker environment in " + form,
		Fix: "keep the exact environment interface in a const local or parameter and read its declared fields"}
}

func (rules *workerEnvironmentRules) observation(node *ast.Node, form string) error {
	return rules.lowering.notYet(node, "worker environment "+form+workerEnvironmentLift)
}

func (rules *workerEnvironmentRules) slot(node *ast.Node) error {
	var subjectType *checker.Type
	allowed := false
	if (node.Kind == ast.KindVariableDeclaration || node.Kind == ast.KindParameter) &&
		node.Name().Kind == ast.KindObjectBindingPattern &&
		rules.exact(rules.lowering.checker.GetTypeAtLocation(node)) {
		for _, element := range node.Name().AsBindingPattern().Elements.Nodes {
			if element.AsBindingElement().DotDotDotToken != nil {
				return rules.observation(element, "spread")
			}
		}
	}
	switch node.Kind {
	case ast.KindVariableDeclaration:
		if node.Name().Kind != ast.KindIdentifier {
			return nil
		} // Destructuring reads fields; it holds no environment slot.
		subjectType = rules.lowering.checker.GetTypeAtLocation(node.Name())
		allowed = node.Parent.Flags&ast.NodeFlagsConst != 0 &&
			workerEnvironmentFunction(node) != nil &&
			rules.exact(subjectType)
	case ast.KindParameter:
		subjectType = rules.lowering.checker.GetTypeAtLocation(node)
		allowed = rules.exact(subjectType) &&
			!ast.IsThisIdentifier(node.Name()) &&
			node.AsParameterDeclaration().QuestionToken == nil &&
			node.AsParameterDeclaration().DotDotDotToken == nil &&
			!ast.HasSyntacticModifier(node, ast.ModifierFlagsParameterPropertyModifier)
	case ast.KindPropertyDeclaration, ast.KindPropertySignature, ast.KindBindingElement:
		subjectType = rules.lowering.checker.GetTypeAtLocation(node)
	case ast.KindFunctionDeclaration, ast.KindFunctionExpression, ast.KindArrowFunction, ast.KindMethodDeclaration,
		ast.KindGetAccessor, ast.KindCallSignature, ast.KindConstructSignature, ast.KindFunctionType,
		ast.KindConstructorType:
		if signature := rules.lowering.checker.GetSignatureFromDeclaration(node); signature != nil {
			subjectType = rules.lowering.checker.GetReturnTypeOfSignature(signature)
		}
	case ast.KindThisKeyword:
		subjectType = rules.lowering.checker.GetTypeAtLocation(node)
	}
	// Lower #bxaz0p1 rule 1: the environment remains its designated container;
	// only its declared KV field, an exact const local or an exact parameter adds
	// another KV slot. The same holds walk judges both symbols.
	allowed = allowed || rules.kvSlot(node, subjectType)
	rules.noteCapability(node, subjectType)
	rules.exhausted = false
	if subjectType != nil && !allowed && rules.holds(subjectType, map[*checker.Type]bool{}, 0, false) {
		if rules.exhausted {
			return rules.lowering.notYet(
				node,
				"proving a worker environment slot free of its interface beyond 64 type positions",
			)
		}
		if rules.holds(subjectType, map[*checker.Type]bool{}, 0, true) {
			return rules.kvRefused(node, node.Kind.String()+" slot")
		}
		return rules.refused(node, node.Kind.String()+" slot")
	}
	return nil
}

func (rules *workerEnvironmentRules) parameterField(node *ast.Node) bool {
	if node.Kind != ast.KindIdentifier {
		return false
	}
	symbol := rules.lowering.valueSymbol(node)
	if symbol == nil {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind != ast.KindBindingElement {
			continue
		}
		for parent := declaration.Parent; parent != nil; parent = parent.Parent {
			if parent.Kind == ast.KindParameter {
				return rules.exact(rules.lowering.checker.GetTypeAtLocation(parent))
			}
			if ast.IsFunctionLike(parent) {
				break
			}
		}
	}
	return false
}

// CheckSignature admits only required readonly data properties of type exactly
// string or the registered KV namespace. A declared name can therefore never be a method such as hasOwnProperty
// or a constructor: Function field (Language's e03/e04).
func (rules *workerEnvironmentRules) declared(access *ast.Node) bool {
	var name string
	switch access.Kind {
	case ast.KindPropertyAccessExpression:
		name = access.Name().Text()
	case ast.KindElementAccessExpression:
		key := ast.SkipParentheses(access.AsElementAccessExpression().ArgumentExpression)
		if key.Kind != ast.KindStringLiteral {
			return false
		}
		name = key.Text()
	default:
		return false
	}
	for _, field := range rules.lowering.checker.GetPropertiesOfType(rules.environment) {
		if field.Name() == name {
			return true
		}
	}
	return false
}

func (rules *workerEnvironmentRules) workerEnvironmentCheck(node *ast.Node) error {
	if slotError := rules.slot(node); slotError != nil {
		return slotError
	}
	if kvUseError := rules.kvUse(node); kvUseError != nil {
		return kvUseError
	}
	if ast.IsAssignmentTarget(node) && rules.parameterField(node) {
		return rules.refused(node, "a write to a destructured parameter field")
	}
	if node.Kind == ast.KindParenthesizedExpression ||
		!rules.lowering.isExpression(node) ||
		ast.IsDeclarationName(node) ||
		hasTypeAncestor(node) {
		return nil
	}
	if node.Parent != nil && node.Parent.Kind == ast.KindPropertyAccessExpression && node.Parent.Name() == node {
		return nil
	}
	name, source, target := rules.lowering.relationSite(node)
	if rules.environmentValue(source) && target != nil && !rules.exact(target) {
		return rules.observation(
			node,
			"widening at "+name+" to "+rules.lowering.checker.TypeToString(target)+
				" ("+workerEnvironmentUse(node.Parent)+")",
		)
	}
	// Literal elements and fields are slots too, even with no binding declaration.
	if rules.exact(source) && (name == "array element" || name == "object field") {
		return rules.refused(node, name+" slot")
	}
	if !rules.environmentValue(rules.lowering.checker.GetTypeAtLocation(node)) {
		return nil
	}
	site := node
	for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {
		site = site.Parent
	}
	parent := site.Parent
	if parent == nil {
		return rules.observation(node, "value")
	}
	if (parent.Kind == ast.KindPropertyAccessExpression || parent.Kind == ast.KindElementAccessExpression) &&
		parent.Expression() == site {
		if rules.declared(parent) {
			if ast.IsAssignmentTarget(parent) {
				return rules.refused(parent, "a write to a declared field")
			}
			// Lower, 14:49Z: ?. is admitted on a non-optional environment. The
			// optional slot itself is refused above, before a narrowed read can hide it.
			return nil
		}
		if parent.Kind == ast.KindPropertyAccessExpression {
			return rules.observation(node, "member "+parent.Name().Text())
		}
		return rules.observation(node, "computed field read")
	}
	if target != nil && rules.exact(target) {
		if parent.Kind == ast.KindCallExpression || parent.Kind == ast.KindNewExpression {
			// The value's slot was read through relationSite above (including
			// slotSet). This lookup finds the original declaration's nominal
			// contract only; an instantiated T is not that declared interface.
			signature := rules.lowering.checker.GetResolvedSignature(parent)
			if signature != nil {
				parameters := signature.Parameters()
				var arguments []*ast.Node
				if parent.Kind == ast.KindCallExpression {
					arguments = parent.AsCallExpression().Arguments.Nodes
				} else if parent.AsNewExpression().Arguments != nil {
					arguments = parent.AsNewExpression().Arguments.Nodes
				}
				for index, argument := range arguments {
					if argument != site || len(parameters) == 0 {
						continue
					}
					parameter := parameters[min(index, len(parameters)-1)]
					if len(parameter.Declarations()) == 0 {
						return rules.observation(node, "an argument whose original parameter cannot be read")
					}
					for _, declaration := range parameter.Declarations() {
						if declaration.Kind == ast.KindParameter &&
							!rules.exact(rules.lowering.checker.GetTypeAtLocation(declaration)) {
							return rules.observation(node, "widening through a generic argument")
						}
					}
				}
			}
		}
		return nil
	}
	// A destructuring binding's initializer is a field read, as is a handler's
	// parameter pattern. Rest elements observe shape and are not destructuring reads.
	if parent.Kind == ast.KindVariableDeclaration && parent.Name().Kind == ast.KindObjectBindingPattern {
		for _, element := range parent.Name().AsBindingPattern().Elements.Nodes {
			if element.AsBindingElement().DotDotDotToken != nil {
				return rules.observation(element, "spread")
			}
		}
		return nil
	}
	return rules.observation(node, workerEnvironmentUse(parent))
}

// Registration is the trust gate, not the interface's spelling (Adamic #bxaz0p1).
func (rules *workerEnvironmentRules) kv(subjectType *checker.Type) bool {
	if !load.WorkerKv(rules.lowering.checker, subjectType) {
		return false
	}
	_, registered := rules.lowering.nodeHostObject(subjectType)
	return registered
}

func (rules *workerEnvironmentRules) kvRefused(node *ast.Node, form string) error {
	return &Refused{
		Where: rules.lowering.program.Where(node),
		What:  "workers:KvNamespace in " + form,
		Fix:   "read a declared environment binding and keep it in an exact const local or parameter",
	}
}

func (rules *workerEnvironmentRules) kvSlot(slot *ast.Node, subjectType *checker.Type) bool {
	if !rules.kv(subjectType) {
		return false
	}
	switch slot.Kind {
	case ast.KindParameter:
		declaration := slot.AsParameterDeclaration()
		return !ast.IsThisIdentifier(slot.Name()) &&
			declaration.QuestionToken == nil &&
			declaration.DotDotDotToken == nil &&
			!ast.HasSyntacticModifier(slot, ast.ModifierFlagsParameterPropertyModifier)
	case ast.KindVariableDeclaration:
		return slot.Parent.Flags&ast.NodeFlagsConst != 0 && workerEnvironmentFunction(slot) != nil
	case ast.KindBindingElement:
		for ancestor := slot.Parent; ancestor != nil && !ast.IsFunctionLike(ancestor); ancestor = ancestor.Parent {
			if ancestor.Kind == ast.KindParameter {
				return rules.exact(rules.lowering.checker.GetTypeAtLocation(ancestor))
			}
			if ancestor.Kind == ast.KindVariableDeclaration {
				return ancestor.Name().Kind == ast.KindObjectBindingPattern &&
					ancestor.Initializer() != nil &&
					rules.environmentValue(rules.lowering.checker.GetTypeAtLocation(ancestor.Initializer())) &&
					ancestor.Parent.Flags&ast.NodeFlagsConst != 0 &&
					workerEnvironmentFunction(ancestor) != nil
			}
		}
	case ast.KindPropertySignature:
		if rules.environment != nil {
			for _, symbol := range rules.lowering.checker.GetPropertiesOfType(rules.environment) {
				for _, declaration := range symbol.Declarations() {
					if declaration == slot {
						return true
					}
				}
			}
		}
	}
	return false
}

func (rules *workerEnvironmentRules) kvOrigin(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	if (unwrapped.Kind == ast.KindPropertyAccessExpression || unwrapped.Kind == ast.KindElementAccessExpression) &&
		rules.environmentValue(rules.lowering.checker.GetTypeAtLocation(unwrapped.Expression())) &&
		rules.declared(unwrapped) {
		return true
	}
	if unwrapped.Kind != ast.KindIdentifier {
		return false
	}
	symbol := rules.lowering.checker.GetSymbolAtLocation(unwrapped)
	if symbol == nil {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		if rules.kvSlot(declaration, rules.lowering.checker.GetTypeOfSymbol(symbol)) {
			return true
		}
	}
	return false
}

// Lower #bxaz0p1 rule 3: a function with a KV parameter is only a direct callee.
func (rules *workerEnvironmentRules) kvFunction(symbol *ast.Symbol) bool {
	if symbol == nil {
		return false
	}
	resolved := symbol
	if symbol.Flags()&ast.SymbolFlagsAlias != 0 {
		resolved = rules.lowering.checker.GetAliasedSymbol(symbol)
	}
	for _, declaration := range resolved.Declarations() {
		if !ast.IsFunctionLike(declaration) {
			continue
		}
		for _, parameter := range declaration.Parameters() {
			if subjectType := rules.lowering.checker.GetTypeAtLocation(
				parameter,
			); rules.kvSlot(parameter, subjectType) && rules.holds(subjectType, map[*checker.Type]bool{}, 0, true) {
				return true
			}
		}
	}
	return false
}

// KV purity facts use existing function source positions, never new IR fields.
func (rules *workerEnvironmentRules) noteCapability(node *ast.Node, subjectType *checker.Type) {
	if rules.capabilitySites == nil ||
		subjectType == nil ||
		!rules.holds(subjectType, map[*checker.Type]bool{}, 0, true) {
		return
	}
	function := workerEnvironmentFunction(node)
	if ast.IsFunctionLike(node) {
		function = node
	}
	if function == nil {
		return
	}
	functions := []*ast.Node{function}
	if name := function.Name(); name != nil {
		if symbol := rules.lowering.checker.GetSymbolAtLocation(name); symbol != nil {
			functions = append(functions, symbol.Declarations()...)
		}
	}
	for _, declaration := range functions {
		if !ast.IsFunctionLike(declaration) {
			continue
		}
		name := declaration.Name()
		if name == nil {
			name = declaration
		}
		file := ast.GetSourceFileOfNode(name)
		line, column := scanner.GetLineAndCharacterOfPosition(file, scanner.GetTokenPosOfNode(name, file, false))
		rules.capabilitySites[ir.SourcePosition{
			File:   rules.lowering.program.FileName(file),
			Line:   line + 1,
			Column: column + 1,
		}] = true
	}
}

func (rules *workerEnvironmentRules) envOrigin(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind != ast.KindIdentifier {
		return false
	}
	symbol := rules.lowering.checker.GetSymbolAtLocation(unwrapped)
	if symbol == nil || !rules.exact(rules.lowering.checker.GetTypeOfSymbol(symbol)) {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind == ast.KindParameter {
			return true
		}
		if declaration.Kind == ast.KindVariableDeclaration &&
			declaration.Parent.Flags&ast.NodeFlagsConst != 0 &&
			workerEnvironmentFunction(declaration) != nil {
			return true
		}
	}
	return false
}

// Language and Lower on #bxaz0p1: a call that hands the environment or a KV binding
// to something whose result is a Promise, a generator or an iterator can keep that
// binding alive in the result, an async frame or a suspended generator, past the
// request, and the result's type holds no binding for rules 1 to 3 to see. So such a
// call is consumed in the handler's own frame: it is the operand of await, or the
// subject of a for-of. The call is judged, never its callee: an async immediately invoked
// function expression, a conditional callee and a method all meet the same test. Keeping a Promise or a
// Generator is a valid program, so anything else waits, never refuses.
func (rules *workerEnvironmentRules) kvSuspended(node *ast.Node) error {
	if node.Kind != ast.KindCallExpression && node.Kind != ast.KindNewExpression {
		return nil
	}
	handsBinding := false
	if arguments := node.Arguments(); arguments != nil {
		for _, argument := range arguments {
			if rules.holds(rules.lowering.checker.GetTypeAtLocation(argument), map[*checker.Type]bool{}, 0, false) {
				handsBinding = true
			}
		}
	}
	if !handsBinding || !rules.suspendedResult(rules.lowering.checker.GetTypeAtLocation(node)) {
		return nil
	}
	site := node
	for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {
		site = site.Parent
	}
	if parent := site.Parent; parent != nil && (parent.Kind == ast.KindAwaitExpression && parent.Expression() == site ||
		parent.Kind == ast.KindForOfStatement && parent.AsForInOrOfStatement().Expression == site) {
		return nil
	}
	return rules.lowering.notYet(
		node,
		"a call handing a Worker binding to an async or generator result that isn't awaited or iterated by a for-of in the same frame; kept, it would hold the binding past the request",
	)
}

// suspendedResult reports whether a result type, or any member of its union, is a
// library Promise, PromiseLike, generator or iterator: the results that can run on
// after the call returns.
func (rules *workerEnvironmentRules) suspendedResult(subjectType *checker.Type) bool {
	if subjectType == nil {
		return false
	}
	if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range subjectType.Types() {
			if rules.suspendedResult(member) {
				return true
			}
		}
		return false
	}
	return rules.lowering.isLibraryType(subjectType, append([]string{"Promise", "PromiseLike"}, looseIterators...)...)
}

func (rules *workerEnvironmentRules) kvUse(node *ast.Node) error {
	if kvSuspendedError := rules.kvSuspended(node); kvSuspendedError != nil {
		return kvSuspendedError
	}
	// Rule 1 includes inferred generic bindings; judgeBinding's inventory supplies them.
	if typeArgumentBindingsError := rules.lowering.typeArgumentBindings(node, func(binding typeArgumentBinding) error {
		if rules.holds(binding.argument, map[*checker.Type]bool{}, 0, true) {
			site := binding.written
			if site == nil {
				site = binding.site
			}
			return rules.kvRefused(site, "a generic binding")
		}
		return nil
	}); typeArgumentBindingsError != nil {
		return typeArgumentBindingsError
	}
	if node.Kind == ast.KindParenthesizedExpression ||
		!rules.lowering.isExpression(node) ||
		ast.IsDeclarationName(node) ||
		hasTypeAncestor(node) {
		return nil
	}
	if node.Parent != nil && node.Parent.Kind == ast.KindPropertyAccessExpression && node.Parent.Name() == node {
		return nil
	}
	// Rule 4 precedes the write's result and right-hand value.
	field := node
	if node.Kind == ast.KindBinaryExpression && ast.IsAssignmentTarget(node.AsBinaryExpression().Left) {
		field = ast.SkipParentheses(node.AsBinaryExpression().Left)
	}
	if (field.Kind == ast.KindPropertyAccessExpression || field.Kind == ast.KindElementAccessExpression) &&
		ast.IsAssignmentTarget(field) &&
		rules.kv(rules.lowering.checker.GetTypeAtLocation(field)) &&
		rules.environmentValue(rules.lowering.checker.GetTypeAtLocation(field.Expression())) &&
		rules.declared(field) {
		return rules.kvRefused(field, "a write to an environment field")
	}
	if node.Kind == ast.KindBinaryExpression &&
		ast.IsAssignmentTarget(node.AsBinaryExpression().Left) &&
		node.Parent != nil &&
		node.Parent.Kind == ast.KindExpressionStatement {
		return nil
	}
	if ast.IsAssignmentTarget(node) && rules.kv(rules.lowering.checker.GetTypeAtLocation(node)) &&
		rules.parameterField(node) {
		return rules.kvRefused(node, "a write to a destructured parameter binding")
	}
	if node.Kind == ast.KindIdentifier {
		// valueSymbol, never GetSymbolAtLocation: a shorthand { f } names the property to the checker,
		// and rule 3 and the capture check ask about the variable it reads (Lower, #3sdynvn).
		symbol := rules.lowering.valueSymbol(node)
		if rules.kvFunction(symbol) {
			site := node
			for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {
				site = site.Parent
			}
			if site.Parent == nil ||
				site.Parent.Kind != ast.KindCallExpression ||
				site.Parent.AsCallExpression().Expression != site {
				return rules.kvRefused(node, "a function used as a value instead of a direct callee")
			}
		}
		if symbol != nil {
			declared := rules.lowering.checker.GetTypeOfSymbol(symbol)
			if rules.kv(declared) || rules.exact(declared) && rules.holds(declared, map[*checker.Type]bool{}, 0, true) {
				for _, declaration := range symbol.Declarations() {
					if owner := workerEnvironmentFunction(
						declaration,
					); owner != nil && owner != workerEnvironmentFunction(node) {
						return rules.kvRefused(node, "a closure capture")
					}
				}
			}
		}
	}
	name, source, target := rules.lowering.relationSite(node)
	// Lower rule 2: every value into an admitted KV slot is an admitted read.
	// relationSite owns defaults, initializers, arguments, assignments and assertions.
	if rules.exact(target) && rules.holds(target, map[*checker.Type]bool{}, 0, true) && !rules.envOrigin(node) {
		return rules.kvRefused(node, "a program-created environment holding a binding")
	}
	if (node.Kind == ast.KindArrayLiteralExpression || node.Kind == ast.KindObjectLiteralExpression) &&
		rules.holds(rules.lowering.checker.GetTypeAtLocation(node), map[*checker.Type]bool{}, 0, true) &&
		!rules.kv(rules.lowering.checker.GetTypeAtLocation(node)) {
		return rules.kvRefused(node, "a container value")
	}
	if rules.kv(target) {
		if name == "assertion" || !rules.kvOrigin(node) {
			return rules.kvRefused(node, name+" from a program value")
		}
		return nil
	}
	if !rules.kv(rules.lowering.checker.GetTypeAtLocation(node)) {
		return nil
	}
	if target != nil {
		if reached := rules.lowering.nodeHostViewAt(source, target); reached != "" {
			return rules.lowering.nodeHostViewRefusal(node, source, target, reached)
		}
	}
	site := node
	for site.Parent != nil && site.Parent.Kind == ast.KindParenthesizedExpression {
		site = site.Parent
	}
	if parent := site.Parent; parent != nil &&
		(parent.Kind == ast.KindPropertyAccessExpression || parent.Kind == ast.KindElementAccessExpression) &&
		parent.Expression() == site &&
		rules.kvOrigin(node) {
		return nil
	}
	return rules.kvRefused(node, "a value outside an admitted KV slot")
}
