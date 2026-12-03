package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// Registration is the trust gate, not the interface's spelling (Adamic #bxaz0p1).
func (rules *workerEnvironmentRules) kv(subjectType *checker.Type) bool {
	if !load.WorkerKV(rules.l.checker, subjectType) {
		return false
	}
	_, registered := rules.l.nodeHostObject(subjectType)
	return registered
}
func (rules *workerEnvironmentRules) kvRefused(node *ast.Node, form string) error {
	return &Refused{
		Where: rules.l.program.Where(node),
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
				return rules.exact(rules.l.checker.GetTypeAtLocation(ancestor))
			}
			if ancestor.Kind == ast.KindVariableDeclaration {
				return ancestor.Name().Kind == ast.KindObjectBindingPattern &&
					ancestor.Initializer() != nil &&
					rules.environmentValue(rules.l.checker.GetTypeAtLocation(ancestor.Initializer())) &&
					ancestor.Parent.Flags&ast.NodeFlagsConst != 0 &&
					workerEnvironmentFunction(ancestor) != nil
			}
		}
	case ast.KindPropertySignature:
		if rules.environment != nil {
			for _, symbol := range rules.l.checker.GetPropertiesOfType(rules.environment) {
				for _, declaration := range symbol.Declarations {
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
		rules.environmentValue(rules.l.checker.GetTypeAtLocation(unwrapped.Expression())) &&
		rules.declared(unwrapped) {
		return true
	}
	if unwrapped.Kind != ast.KindIdentifier {
		return false
	}
	symbol := rules.l.checker.GetSymbolAtLocation(unwrapped)
	if symbol == nil {
		return false
	}
	for _, declaration := range symbol.Declarations {
		if rules.kvSlot(declaration, rules.l.checker.GetTypeOfSymbol(symbol)) {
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
	if symbol.Flags&ast.SymbolFlagsAlias != 0 {
		resolved = rules.l.checker.GetAliasedSymbol(symbol)
	}
	for _, declaration := range resolved.Declarations {
		if !ast.IsFunctionLike(declaration) {
			continue
		}
		for _, parameter := range declaration.Parameters() {
			if subjectType := rules.l.checker.GetTypeAtLocation(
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
		if symbol := rules.l.checker.GetSymbolAtLocation(name); symbol != nil {
			functions = append(functions, symbol.Declarations...)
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
			File:   rules.l.program.FileName(file),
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
	symbol := rules.l.checker.GetSymbolAtLocation(unwrapped)
	if symbol == nil || !rules.exact(rules.l.checker.GetTypeOfSymbol(symbol)) {
		return false
	}
	for _, declaration := range symbol.Declarations {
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
// subject of a for-of. The call is judged, never its callee: an async IIFE, a
// conditional callee and a method all meet the same test. Keeping a Promise or a
// Generator is a valid program, so anything else waits, never refuses.
func (rules *workerEnvironmentRules) kvSuspended(node *ast.Node) error {
	if node.Kind != ast.KindCallExpression && node.Kind != ast.KindNewExpression {
		return nil
	}
	handsBinding := false
	if arguments := node.Arguments(); arguments != nil {
		for _, argument := range arguments {
			if rules.holds(rules.l.checker.GetTypeAtLocation(argument), map[*checker.Type]bool{}, 0, false) {
				handsBinding = true
			}
		}
	}
	if !handsBinding || !rules.suspendedResult(rules.l.checker.GetTypeAtLocation(node)) {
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
	return rules.l.notYet(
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
	return rules.l.isLibraryType(subjectType, append([]string{"Promise", "PromiseLike"}, looseIterators...)...)
}

func (rules *workerEnvironmentRules) kvUse(node *ast.Node) error {
	if kvSuspendedError := rules.kvSuspended(node); kvSuspendedError != nil {
		return kvSuspendedError
	}
	// Rule 1 includes inferred generic bindings; judgeBinding's inventory supplies them.
	if typeArgumentBindingsError := rules.l.typeArgumentBindings(node, func(binding typeArgumentBinding) error {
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
		!rules.l.isExpression(node) ||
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
		rules.kv(rules.l.checker.GetTypeAtLocation(field)) &&
		rules.environmentValue(rules.l.checker.GetTypeAtLocation(field.Expression())) &&
		rules.declared(field) {
		return rules.kvRefused(field, "a write to an environment field")
	}
	if node.Kind == ast.KindBinaryExpression &&
		ast.IsAssignmentTarget(node.AsBinaryExpression().Left) &&
		node.Parent != nil &&
		node.Parent.Kind == ast.KindExpressionStatement {
		return nil
	}
	if ast.IsAssignmentTarget(node) && rules.kv(rules.l.checker.GetTypeAtLocation(node)) && rules.parameterField(node) {
		return rules.kvRefused(node, "a write to a destructured parameter binding")
	}
	if node.Kind == ast.KindIdentifier {
		// valueSymbol, never GetSymbolAtLocation: a shorthand { f } names the property to the checker,
		// and rule 3 and the capture check ask about the variable it reads (Lower, #3sdynvn).
		symbol := rules.l.valueSymbol(node)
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
			declared := rules.l.checker.GetTypeOfSymbol(symbol)
			if rules.kv(declared) || rules.exact(declared) && rules.holds(declared, map[*checker.Type]bool{}, 0, true) {
				for _, declaration := range symbol.Declarations {
					if owner := workerEnvironmentFunction(
						declaration,
					); owner != nil && owner != workerEnvironmentFunction(node) {
						return rules.kvRefused(node, "a closure capture")
					}
				}
			}
		}
	}
	name, source, target := rules.l.relationSite(node)
	// Lower rule 2: every value into an admitted KV slot is an admitted read.
	// relationSite owns defaults, initializers, arguments, assignments and assertions.
	if rules.exact(target) && rules.holds(target, map[*checker.Type]bool{}, 0, true) && !rules.envOrigin(node) {
		return rules.kvRefused(node, "a program-created environment holding a binding")
	}
	if (node.Kind == ast.KindArrayLiteralExpression || node.Kind == ast.KindObjectLiteralExpression) &&
		rules.holds(rules.l.checker.GetTypeAtLocation(node), map[*checker.Type]bool{}, 0, true) &&
		!rules.kv(rules.l.checker.GetTypeAtLocation(node)) {
		return rules.kvRefused(node, "a container value")
	}
	if rules.kv(target) {
		if name == "assertion" || !rules.kvOrigin(node) {
			return rules.kvRefused(node, name+" from a program value")
		}
		return nil
	}
	if !rules.kv(rules.l.checker.GetTypeAtLocation(node)) {
		return nil
	}
	if target != nil {
		if reached := rules.l.nodeHostViewAt(source, target); reached != "" {
			return rules.l.nodeHostViewRefusal(node, source, target, reached)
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
