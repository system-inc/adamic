package lower

import (
	"fmt"
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"strings"
)

// This is a per-program fact, not an admission proof. Inspect the checker's whole
// resolved graph once: Files lists only named roots. Filter the literal before
// the ordinary require-form check so unrelated calls need no member lookup.
// A let's require comes only from a doomed-binding write rooted at a const
// require call this scan accepts; outside-arm-only writes leave require nil,
// which inspectorDoomedUse drops.
func (lowering *lowering) inspectorProgramHasRequire() bool {
	if !lowering.inspectorRequireKnown {
		// A partial analysis without a program cannot establish absence.
		if lowering.program == nil {
			return true
		}
		lowering.inspectorRequireKnown = true
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if node.Kind == ast.KindCallExpression &&
				nodeInspectorRequireThrows(node) &&
				lowering.nodeCommonJSRequireRoot(node) == node {
				return true
			}
			return node.ForEachChild(visit)
		}
		for _, file := range lowering.program.CompilerProgram().GetSourceFiles() {
			if !file.IsDeclarationFile && file.AsNode().ForEachChild(visit) {
				lowering.inspectorRequirePresent = true
				break
			}
		}
	}
	return lowering.inspectorRequirePresent
}

// A const roots at the throwing require. A function-local let also qualifies
// when every write is either rooted there or typed undefined or a string literal.
// The second result records let provenance through const aliases as well.
// Mutates: seen holds the aliases on the walk's path, each marked going in and deleted coming out, so the caller's
// set comes back as it went in.
func (lowering *lowering) inspectorDoomedBinding(node *ast.Node, seen map[*ast.Symbol]bool) (*ast.Node, bool) {
	bare := ast.SkipOuterExpressions(node, ast.OEKAll)
	if !ast.IsIdentifier(bare) {
		return nil, false
	}
	symbol := lowering.symbol(bare)
	if symbol == nil || seen[symbol] || len(symbol.Declarations) != 1 {
		return nil, false
	}
	seen[symbol] = true
	defer delete(seen, symbol)
	declaration := symbol.Declarations[0]
	if declaration.Kind != ast.KindVariableDeclaration ||
		!ast.IsIdentifier(declaration.Name()) ||
		declaration.Parent == nil ||
		declaration.Parent.Kind != ast.KindVariableDeclarationList {
		return nil, false
	}
	list := declaration.Parent
	initializer := declaration.Initializer()
	if list.Flags&ast.NodeFlagsConst != 0 {
		if initializer == nil {
			return nil, false
		}
		initializer = ast.SkipOuterExpressions(initializer, ast.OEKAll)
		if initializer.Kind == ast.KindCallExpression &&
			lowering.nodeLibraryMember(initializer) == nodeRequireMember &&
			nodeInspectorRequireThrows(initializer) {
			return lowering.nodeCommonJSRequireRoot(initializer), false
		}
		if root := inspectorReceiverRoot(initializer); root != nil {
			return lowering.inspectorDoomedBinding(root, seen)
		}
		return nil, false
	}
	function := ast.GetContainingFunction(declaration)
	if list.Flags&ast.NodeFlagsLet == 0 ||
		ast.IsAssignmentTarget(list) ||
		function == nil ||
		function.Body() == nil ||
		ast.HasSyntacticModifier(list.Parent, ast.ModifierFlagsExport) {
		return nil, false
	}
	// A bare declaration writes undefined only when its declared type includes it.
	if initializer == nil && !inspectorDeclaredUndefined(lowering.checker.GetTypeOfSymbol(symbol)) {
		return nil, false
	}
	var require *ast.Node
	// An alias of a doomed let carries only that let's non-Session values.
	// A derived value is judged by its type; const-rooted chains still throw.
	classify := func(value *ast.Node) bool {
		if root := inspectorReceiverRoot(value); root != nil {
			if doomed, viaLet := lowering.inspectorDoomedBinding(
				root,
				seen,
			); doomed != nil && (!viaLet || ast.IsIdentifier(ast.SkipOuterExpressions(value, ast.OEKAll))) {
				require = doomed
				return true
			}
		}
		return inspectorOutsideArm(lowering.checker.GetTypeAtLocation(value))
	}
	if initializer != nil && !classify(initializer) {
		return nil, false
	}
	valid := true
	var visit ast.Visitor
	visit = func(reference *ast.Node) bool {
		if !valid {
			return true
		}
		if reference.Kind == ast.KindIdentifier &&
			reference != declaration.Name() &&
			ast.IsAssignmentTarget(reference) {
			targetSymbol := lowering.symbol(reference)
			// Shorthand names have property symbols; the assignment writes their value
			// symbol, as in the existing realpath reference walk.
			if reference.Parent != nil && ast.IsShorthandPropertyAssignment(reference.Parent) {
				targetSymbol = lowering.checker.GetShorthandAssignmentValueSymbol(reference.Parent)
			}
			if targetSymbol != symbol {
				return reference.ForEachChild(visit)
			}
			// Count references, including nested functions and generators. Only a plain
			// identifier on the left of = supplies a right side we can classify.
			target := reference
			for target.Parent != nil && target.Parent.Kind == ast.KindParenthesizedExpression {
				target = target.Parent
			}
			assignment := target.Parent
			if assignment == nil ||
				assignment.Kind != ast.KindBinaryExpression ||
				assignment.AsBinaryExpression().Left != target ||
				assignment.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsToken ||
				ast.IsAssignmentTarget(assignment) {
				valid = false
			} else {
				valid = classify(assignment.AsBinaryExpression().Right)
			}
		}
		return !valid || reference.ForEachChild(visit)
	}
	function.Body().ForEachChild(visit)
	if !valid {
		return nil, false
	}
	return require, true
}

func inspectorDeclaredUndefined(of *checker.Type) bool {
	if of.Flags()&checker.TypeFlagsUndefined != 0 {
		return true
	}
	if of.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range of.Types() {
			if inspectorDeclaredUndefined(member) {
				return true
			}
		}
	}
	return false
}

// Exactly undefined and string literal types are outside this inspector arm.
// Unions count only when every member is one of those types. Null, void, never,
// broad string, any, unknown and all object types are deliberately unclassified.
func inspectorOutsideArm(of *checker.Type) bool {
	if of.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range of.Types() {
			if !inspectorOutsideArm(member) {
				return false
			}
		}
		return len(of.Types()) != 0
	}
	return of.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsStringLiteral) != 0
}

func inspectorReceiverRoot(node *ast.Node) *ast.Node {
	for receiver := node; receiver != nil; {
		receiver = ast.SkipOuterExpressions(receiver, ast.OEKAll)
		switch receiver.Kind {
		case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression, ast.KindCallExpression, ast.KindNewExpression:
			receiver = receiver.Expression()
		default:
			if ast.IsIdentifier(receiver) {
				return receiver
			}
			return nil
		}
	}
	return nil
}

// One admission predicate, shared by rule 800, merged-field contracts, and the
// trap builder. Registered profile data and every other library stay unchanged.
func (lowering *lowering) inspectorDoomedUse(node *ast.Node) (root, require *ast.Node) {
	contract := inspectorContractNode(node)
	if contract == nil {
		return nil, nil
	}
	switch contract.Kind {
	case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression, ast.KindCallExpression, ast.KindNewExpression:
	default:
		return nil, nil
	}
	if !strings.HasPrefix(lowering.nodeLibraryMember(contract), "node:inspector.") ||
		nodeLibraryMemberImplemented(lowering.nodeLibrarySymbol(contract)) {
		return nil, nil
	}
	root = inspectorReceiverRoot(contract)
	if root == nil {
		return nil, nil
	}
	var viaLet bool
	require, viaLet = lowering.inspectorDoomedBinding(root, map[*ast.Symbol]bool{})
	if require == nil {
		return nil, nil
	}
	if viaLet {
		receiver := contract
		for {
			core := ast.SkipOuterExpressions(receiver, ast.OEKAll)
			if ast.IsOptionalChain(core) {
				return nil, nil
			}
			switch core.Kind {
			case ast.KindPropertyAccessExpression, ast.KindElementAccessExpression, ast.KindCallExpression, ast.KindNewExpression:
				receiver = core.Expression()
			default:
				// The checker must have narrowed the receiver to its inspector object arm.
				// Keep casts and non-null assertions in the ordinary read, so their own
				// checks run before the trap rather than reading through an erased hatch.
				if lowering.checker.GetTypeAtLocation(receiver).Flags()&checker.TypeFlagsObject == 0 {
					return nil, nil
				}
				if inspectorReceiverRoot(receiver) == root {
					root = receiver
				}
				return root, require
			}
		}
	}
	return root, require
}

// A refusal can name a property access or its name. Both identify the same
// member operation. Calls/new stay themselves; the trap cover walk visits the
// callee property beneath them, so every recorded key is an exact AST descendant.
func inspectorContractNode(node *ast.Node) *ast.Node {
	if node != nil &&
		node.Parent != nil &&
		node.Parent.Kind == ast.KindPropertyAccessExpression &&
		node.Parent.Name() == node {
		return node.Parent
	}
	return node
}

// Scans admit syntax, including deferred generic bodies that may never be built.
// Only a lowering entry records an obligation. The same helper is used by the
// trap and by direct member/call/builtin roads that could bypass it.
func (lowering *lowering) inspectorRecordBuiltUse(node *ast.Node) (root, require *ast.Node) {
	if !lowering.inspectorProgramHasRequire() {
		return nil, nil
	}
	contract := inspectorContractNode(node)
	root, require = lowering.inspectorDoomedUse(contract)
	if root == nil {
		return nil, nil
	}
	if lowering.inspectorSkippedContracts == nil {
		lowering.inspectorSkippedContracts = map[*ast.Node]int{}
	}
	if _, known := lowering.inspectorSkippedContracts[contract]; !known {
		lowering.inspectorSkippedContracts[contract] = 0
	}
	return root, require
}

// Every admitted expression goes through this constructor. Its ordinary read
// may refuse, or throw the caught TDZ ReferenceError, before the terminal Panic.
func (lowering *lowering) inspectorDoomedValue(node *ast.Node) (ir.Expression, bool, error) {
	if !lowering.inspectorProgramHasRequire() {
		return nil, false, nil
	}
	contract := inspectorContractNode(node)
	root, require := lowering.inspectorRecordBuiltUse(contract)
	if root == nil {
		return nil, false, nil
	}
	read, expressionError := lowering.expression(root)
	if expressionError != nil {
		return nil, true, expressionError
	}
	of := ir.Object
	if held, known := lowering.representation(lowering.checker.GetTypeAtLocation(contract)); known {
		of = held
	}
	// The read retains hatches; the diagnostic names only the binding identifier.
	name := inspectorReceiverRoot(root)
	message := lowering.nodeLibraryMember(contract) +
		" was reached through " +
		name.Text() +
		", whose require(\"" +
		nodeCommonJsRequireArgument(require).Text() +
		"\") throws on every host Adamic targets"
	// A fresh string slot identifies this actual construction, not just its text.
	index := len(lowering.result.Strings)
	lowering.result.Strings = append(lowering.result.Strings, message)
	value := ir.Effects{
		Body:   []ir.Statement{ir.Evaluate{Value: read}, ir.Panic{Message: ir.StringConstant{Index: index}}},
		Result: unreachablePlaceholder(of),
	}
	// The trap dominates the entire expression, including callbacks in arguments
	// which are never constructed. Separately declared callbacks are not children.
	var cover ast.Visitor
	cover = func(child *ast.Node) bool {
		if key := inspectorContractNode(child); key != nil {
			if _, skipped := lowering.inspectorSkippedContracts[key]; skipped {
				lowering.inspectorSkippedContracts[key] = index + 1
			}
		}
		return child.ForEachChild(cover)
	}
	cover(contract)
	return value, true, nil
}

// Fail closed unless every skipped contract has its trap in the actual final
// IR. The marker map is owned by the paired lowering snapshot, not carried as a
// program fact into a different IR. Falling through cannot admit an ordinary call.
func (lowering *lowering) checkInspectorDoomedContracts() error {
	if len(lowering.inspectorSkippedContracts) == 0 {
		return nil
	}
	present := map[int]bool{}
	scan := func(node any) bool {
		if panic, ok := node.(ir.Panic); ok {
			if message, ok := panic.Message.(ir.StringConstant); ok {
				present[message.Index+1] = true
			}
		}
		return true
	}
	walk(lowering.result.Main, scan)
	for _, function := range lowering.result.Functions {
		walk(function.Body, scan)
	}
	for node, marker := range lowering.inspectorSkippedContracts {
		if lowering.firstLinkSkips(node) {
			continue
		}
		if marker == 0 || !present[marker] {
			return fmt.Errorf(
				"compiler bug: skipped inspector contract without its doomed-use Panic at %s",
				lowering.program.Where(node),
			)
		}
	}
	return nil
}
