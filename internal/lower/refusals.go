package lower

import (
	"fmt"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/microsoft/TypeScript/tsc/shim/scanner"
)

// refusal is one construct Adamic 0.1 doesn't allow (docs/0.1.md, "What's refused in 0.1"), and the
// fix to offer for it.
type refusal struct {
	what string
	fix  string
}

// refusals by syntax kind. Each is checked before lowering, so a program learns it has written
// something 0.1 refuses for good, never that stage 0 hasn't got to it yet.
var refusals = map[ast.Kind]refusal{
	ast.KindNonNullExpression: {
		"the non-null assertion !",
		"write ?? panic('why it can't be missing'), or narrow and handle the missing case",
	},
	ast.KindDecorator: {
		"a decorator",
		"write the behavior where it applies; 0.1 doesn't rewrite classes at runtime",
	},
	ast.KindWithStatement:    {"with", "name the object you mean"},
	ast.KindExportAssignment: {"export default", "export by name: one name for one thing"},
}

// refusedOperators are binary operators 0.1 refuses.
var refusedOperators = map[ast.Kind]refusal{
	ast.KindEqualsEqualsToken:      {"==", "use ===, which doesn't coerce"},
	ast.KindExclamationEqualsToken: {"!=", "use !==, which doesn't coerce"},
}

// refuse walks a module for what 0.1 refuses and returns the first, with where it is and the fix.
func (lowering *lowering) refuse(module *ast.SourceFile) error {
	lowering.notePlaceholderSlots()
	// Declared here, ahead of its walk, so a first-link lowering's answer returns through it: the latent
	// census's rewrite of refuse takes found as the walk's one error (stage3/census/latent/refusalrewrite).
	var found error
	if lowering.firstLinkTraps {
		// A first-link lowering traps each refusal's unit and walks on (first_link_refusals.go).
		found = lowering.firstLinkRefuse(module)
		return found
	}
	// Use the parser's directives, which also recognize the block forms honored by the checker.
	// Text in a string or a prose comment never enters this list.
	if len(module.CommentDirectives) > 0 {
		directive := module.CommentDirectives[0]
		name := "@ts-ignore"
		if directive.Kind == ast.CommentDirectiveKindExpectError {
			name = "@ts-expect-error"
		}
		line, column := scanner.GetLineAndCharacterOfPosition(module, directive.Loc.Pos())
		return &Refused{
			Where: fmt.Sprintf("%s:%d:%d", lowering.program.FileName(module), line+1, column+1),
			What:  name + " suppression directive",
			Fix:   "remove it and fix the type error",
		}
	}
	// File-level checking pragmas are separate from line-suppression directives. Use every
	// parsed pragma, including one overridden by a later pragma, rather than just CheckJsDirective.
	for _, pragma := range module.Pragmas {
		if pragma.Name == "ts-nocheck" || pragma.Name == "ts-check" {
			line, column := scanner.GetLineAndCharacterOfPosition(module, pragma.Pos())
			return &Refused{
				Where: fmt.Sprintf("%s:%d:%d", lowering.program.FileName(module), line+1, column+1),
				What:  "@" + pragma.Name + " checking pragma",
				Fix:   "remove it and fix any type errors",
			}
		}
	}
	// After the directives and pragmas, which name a line the checker already honors.
	if referenceRefusalError := lowering.referenceRefusal(module); referenceRefusalError != nil {
		return referenceRefusalError
	}
	if parallelPreflightError := lowering.parallelPreflight(module); parallelPreflightError != nil {
		return parallelPreflightError
	}
	if mergedFieldRulingsError := lowering.mergedFieldRulings(module); mergedFieldRulingsError != nil {
		return mergedFieldRulingsError
	}
	if functionAnnotationsError := lowering.functionAnnotations(module); functionAnnotationsError != nil {
		return functionAnnotationsError
	}
	// Before any call's own contract: a read narrowed on the false side of a call through a
	// predicate value is stopped at the read, naming the call (#vdt9f1q).
	if predicateFalseReadsError := lowering.predicateFalseReads(module); predicateFalseReadsError != nil {
		return predicateFalseReadsError
	}
	// Validate arguments before visiting their annotations, so a failed contract
	// names the actual argument and parameter even for an inline arrow.
	var contractError error
	var contracts ast.Visitor
	contracts = func(node *ast.Node) bool {
		if contractError != nil {
			return true
		}
		if node.Kind == ast.KindCallExpression {
			contractError = lowering.predicateArguments(node)
		}
		if contractError == nil {
			node.ForEachChild(contracts)
		}
		return contractError != nil
	}
	module.AsNode().ForEachChild(contracts)
	if contractError != nil {
		return contractError
	}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if found != nil {
			return true
		}
		if branch := lowering.literalCallableBranch(node); branch != nil {
			return visit(branch)
		}
		// Each rule registers from its own file (refusal_rules.go); the first that refuses a node wins.
		for _, rule := range refusalRules.rules {
			prune, checkError := rule.check(lowering, node)
			if checkError != nil {
				found = checkError
				return true
			}
			if prune {
				return false
			}
		}
		node.ForEachChild(visit)
		return false
	}
	lowering.refusal.deferred = nil
	module.AsNode().ForEachChild(visit)
	if found == nil {
		found = lowering.refusal.deferred
	}
	return found
}

// refuseNode runs refuse's per-node rules over node and everything under it, in refuse's order, and
// returns the first refusal. A deferred stop is left in l.refusal.deferred for the caller. Its walk is a
// copy of refuse's own, which stays whole in refuse because the latent census rewrites refuse's walk
// (stage3/census/latent/refusalrewrite); TestRefuseNodeWalksAsRefuseDoes holds the copy identical.
func (lowering *lowering) refuseNode(root *ast.Node) error {
	var found error
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if found != nil {
			return true
		}
		if branch := lowering.literalCallableBranch(node); branch != nil {
			return visit(branch)
		}
		// Each rule registers from its own file (refusal_rules.go); the first that refuses a node wins.
		for _, rule := range refusalRules.rules {
			prune, checkError := rule.check(lowering, node)
			if checkError != nil {
				found = checkError
				return true
			}
			if prune {
				return false
			}
		}
		node.ForEachChild(visit)
		return false
	}
	visit(root)
	return found
}

// refuseInSlot judges a value written into a slot the checker doesn't give it, such as a delayed Array
// write's element, whose parameter lib types any: the slot is set as the value's (slotType), and the
// whole registry runs over the value as refuse's walk runs it over a value the checker does give one
// (#b6m00y7). It only judges: the slot is unset after, so a caller can judge one value against several
// slots, and lowering builds the value as it did. Before any rule runs, every part of the value is read
// for its slot: a function written in place where the slot reaches is NotYet, since the checker typed
// its parameters by lib's any, and so is any part the slot reaches but Adamic can't read off it, whether
// or not a rule would have asked for that part's slot.
func (lowering *lowering) refuseInSlot(value *ast.Node, slot *checker.Type) error {
	if lowering.slots.explicit == nil {
		lowering.slots.explicit = map[*ast.Node]*checker.Type{}
	}
	previous, had := lowering.slots.explicit[value]
	lowering.slots.explicit[value] = slot
	defer func() {
		if had {
			lowering.slots.explicit[value] = previous
		} else {
			delete(lowering.slots.explicit, value)
		}
	}()
	var stop error
	var read ast.Visitor
	read = func(node *ast.Node) bool {
		_, carried, readable := lowering.carriedSlot(node)
		switch {
		case !carried:
		case node.Kind == ast.KindArrowFunction ||
			node.Kind == ast.KindFunctionExpression ||
			node.Kind == ast.KindClassExpression ||
			node.Kind == ast.KindMethodDeclaration ||
			node.Kind == ast.KindGetAccessor ||
			node.Kind == ast.KindSetAccessor:
			stop = lowering.notYet(
				node,
				"a function written in place in a value written where the checker gives it no slot (lib types it any, so its parameters were typed any); bind it to a typed const first",
			)
			return true
		case !readable && lowering.isExpression(node):
			stop = lowering.notYet(
				node,
				"a part of a value written where the checker gives it no slot, whose own slot can't be read off the one it's written into",
			)
			return true
		}
		return node.ForEachChild(read)
	}
	if read(value) {
		return stop
	}
	deferred := lowering.refusal.deferred
	lowering.refusal.deferred = nil
	refusalError := lowering.refuseNode(value)
	if refusalError == nil {
		refusalError = lowering.refusal.deferred
	}
	lowering.refusal.deferred = deferred
	return refusalError
}

// syntaxRefusal refuses the constructs refusals names by kind.
func (lowering *lowering) syntaxRefusal(node *ast.Node) error {
	// The index signature clause is dead, since refusals names no index signature; it's kept for order.
	if refused, isRefused := refusals[node.Kind]; isRefused &&
		!(node.Kind == ast.KindIndexSignature && lowering.enumerationIndexSignature(node)) &&
		(node.Kind != ast.KindNonNullExpression ||
			!lowering.placeholderDeclaration(node) && !lowering.checkedAssertionSource(node)) {
		return &Refused{Where: lowering.program.Where(node), What: refused.what, Fix: refused.fix}
	}
	return nil
}

func init() { refusalRules.register(1400, "syntaxRefusal", (*lowering).syntaxRefusal) }

// operatorRefusal refuses the binary operators refusedOperators names, at the operator.
func (lowering *lowering) operatorRefusal(node *ast.Node) error {
	if node.Kind == ast.KindBinaryExpression {
		// The in clause is dead, since refusedOperators doesn't name in; it's kept for order.
		if refused, isRefused := refusedOperators[node.AsBinaryExpression().OperatorToken.Kind]; isRefused &&
			!(node.AsBinaryExpression().OperatorToken.Kind == ast.KindInKeyword &&
				lowering.recordElement(lowering.checker.GetTypeAtLocation(node.AsBinaryExpression().Right)) != nil) &&
			!lowering.placeholderNullishTest(node) {
			return &Refused{
				Where: lowering.program.Where(node.AsBinaryExpression().OperatorToken),
				What:  refused.what,
				Fix:   refused.fix,
			}
		}
	}
	return nil
}

func init() { refusalRules.register(2300, "operatorRefusal", (*lowering).operatorRefusal) }

// Async generators have a separate ruling from synchronous generators, and stay refused when
// synchronous generators lower (#yvgst44).
func (lowering *lowering) asyncGeneratorRefusal(node *ast.Node) error {
	if asyncGenerator(node) {
		return &Refused{
			Where: lowering.program.Where(node),
			What:  "an async generator function",
			Fix:   "use synchronous iteration; async generators need a separate ownership and cancellation ruling",
		}
	}
	return nil
}

func init() { refusalRules.register(2400, "asyncGeneratorRefusal", (*lowering).asyncGeneratorRefusal) }

// shorthandLibraryMethodGap stops a shorthand property whose variable holds a library method value.
func (lowering *lowering) shorthandLibraryMethodGap(node *ast.Node) error {
	if node.Kind == ast.KindShorthandPropertyAssignment {
		if symbol := lowering.checker.GetShorthandAssignmentValueSymbol(node); symbol != nil &&
			len(symbol.Declarations) == 1 &&
			symbol.Declarations[0].Kind == ast.KindVariableDeclaration {
			if initializer := symbol.Declarations[0].AsVariableDeclaration().Initializer; initializer != nil {
				if _, known := lowering.libraryMethod(initializer, map[*ast.Symbol]bool{}); known {
					return lowering.notYet(
						node,
						"a library method value outside a const alias (an object field erases its receiver and callable ABI); use an arrow",
					)
				}
			}
		}
	}
	return nil
}

func init() {
	refusalRules.register(2800, "shorthandLibraryMethodGap", (*lowering).shorthandLibraryMethodGap)
}

// methodValueRefusal refuses a method read as a value, which loses its object. A write to a method a
// program's interface declares (hostMemberWritable) is the left side of an assignment, never a read, and its
// refusal waits for checkHostMemberWrites, which gives it back, unchanged, where it can't admit the write.
// A read of such a method as a value (hostMemberReadable) waits for checkHostMemberValues the same way.
func (lowering *lowering) methodValueRefusal(node *ast.Node) error {
	refusal := lowering.methodValueStop(node)
	switch {
	case refusal != nil && lowering.hostMemberWritable(node):
		lowering.deferHostMemberWrite(node, refusal)
		return nil
	case refusal != nil && lowering.hostMemberReadable(node):
		lowering.deferHostMemberValue(node, refusal)
		return nil
	}
	return refusal
}

func init() { refusalRules.register(2900, "methodValueRefusal", (*lowering).methodValueRefusal) }

// methodValueStop is methodValueRefusal's stop for node, the refusal of a method read as a value or nil.
func (lowering *lowering) methodValueStop(node *ast.Node) error {
	// A presence test of an optional member is recorded where it's let through, so every one of them
	// meets checkOptionalMemberPresence whichever road lowers it; a road that doesn't leave it as one
	// field read stops there (Compiler's must on shape 1).
	if lowering.optionalMemberPresenceTest(node) {
		lowering.recordOptionalPresenceRead(node)
	}
	if lowering.directBindMethodRead(node) {
		return nil
	}
	if node.Kind == ast.KindPropertyAccessExpression &&
		!called(node) &&
		!assertedCallee(node) &&
		!lowering.libraryNumberBoundMethod(node) &&
		!lowering.stringMethodObservation(node) &&
		!lowering.libraryArrayObservedMethod(node) &&
		!lowering.libraryMethodReadAllowed(node) &&
		!lowering.detachedOwnMethod(node) &&
		!lowering.nodeProcessMethodObservation(node) &&
		!lowering.methodPresenceTest(node) &&
		!lowering.optionalMemberPresenceTest(node) {
		// A method read as a value loses its object: this is undefined when it's called.
		access := node.AsPropertyAccessExpression()
		if access.Name().Text() == "isPrototypeOf" && lowering.libraryMember(node) {
			return lowering.prototypeRead(node, "isPrototypeOf")
		}
		// Math.random has its own refusal, called or not.
		isRandom := lowering.isLibraryGlobal(access.Expression, "Math") && access.Name().Text() == "random"
		if symbol := lowering.checker.GetSymbolAtLocation(
			node,
		); symbol != nil && symbol.Flags&ast.SymbolFlagsMethod != 0 && !isRandom {
			object := "its object"
			if ast.IsIdentifier(access.Expression) || access.Expression.Kind == ast.KindThisKeyword {
				object = scannedText(access.Expression)
			}
			parameters := "value"
			if signatures := lowering.checker.GetSignaturesOfType(
				lowering.checker.GetTypeOfSymbol(symbol),
				checker.SignatureKindCall,
			); len(signatures) > 0 {
				names := []string{}
				for _, parameter := range signatures[0].Parameters() {
					names = append(names, parameter.Name)
				}
				parameters = strings.Join(names, ", ")
			}
			return &Refused{
				Where: lowering.program.Where(node),
				What:  "a method read as a value (" + symbol.Name + " would lose its object, and this with it)",
				Fix: "call it in an arrow that keeps the object: (" +
					parameters +
					") => " +
					object +
					"." +
					symbol.Name +
					"(" +
					parameters +
					") (unbound-method)",
			}
		}
	}
	return nil
}

// called reports whether a property access is what a call calls, through any parentheses around it:
// a method called on its object, which keeps it.
func called(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	return outer.Parent != nil &&
		outer.Parent.Kind == ast.KindCallExpression &&
		outer.Parent.AsCallExpression().Expression == outer
}

// assertedCallee reports whether a property access is the operand of a non-null assertion that is what a
// call calls, through any parentheses: o.m!(), which JavaScript runs as o.m(), so the call keeps its
// object as a method call does, the assertion's check made on what the lookup finds (callClosure's
// ir.Coalesce arm, ir.MethodCallee, #0bxc4jh).
func assertedCallee(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	return outer.Parent != nil && outer.Parent.Kind == ast.KindNonNullExpression && called(outer.Parent)
}

// scannedText is an identifier's name, or this.
func scannedText(node *ast.Node) string {
	if node.Kind == ast.KindThisKeyword {
		return "this"
	}
	return node.Text()
}

// asyncGenerator recognizes each function form independently of the synchronous generator gate.
func asyncGenerator(node *ast.Node) bool {
	if !ast.HasSyntacticModifier(node, ast.ModifierFlagsAsync) {
		return false
	}
	switch node.Kind {
	case ast.KindFunctionDeclaration:
		return node.AsFunctionDeclaration().AsteriskToken != nil
	case ast.KindFunctionExpression:
		return node.AsFunctionExpression().AsteriskToken != nil
	case ast.KindMethodDeclaration:
		return node.AsMethodDeclaration().AsteriskToken != nil
	}
	return false
}

// dynamicImportGap runs before declaration lowering: the checker can already
// expose types from a dynamically imported module, which has no static route.
func (lowering *lowering) dynamicImportGap(module *ast.SourceFile) error {
	if module.AsNode().Flags&ast.NodeFlagsPossiblyContainsDynamicImport == 0 {
		return nil
	}
	var found error
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindCallExpression && node.AsCallExpression().Expression.Kind == ast.KindImportKeyword {
			found = lowering.notYet(node, "a dynamic import()")
			return true
		}
		return node.ForEachChild(visit)
	}
	module.AsNode().ForEachChild(visit)
	return found
}
