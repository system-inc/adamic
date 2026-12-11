package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

func (lowering *lowering) parallelMap(node *ast.Node) (ir.Expression, error) {
	if checkParallelMapError := lowering.checkParallelMap(node); checkParallelMapError != nil {
		return nil, checkParallelMapError
	}
	arguments := node.AsCallExpression().Arguments.Nodes
	moved := lowering.parallelMoves(node)
	items, expressionError := lowering.expression(arguments[0])
	if expressionError != nil {
		return nil, expressionError
	}
	work, expressionError := lowering.expression(arguments[1])
	if expressionError != nil {
		return nil, expressionError
	}
	if items.Type() != ir.Array || work.Type() != ir.Closure {
		return nil, lowering.notYet(node, "parallelMap operands without array and closure representations")
	}
	result, elementTypeError := lowering.elementType(node)
	if elementTypeError != nil {
		return nil, elementTypeError
	}
	// Globals are ordinarily direct loads, not closure cells. Carry every reference
	// the task's transitive call graph reads so runtime marking reaches them too.
	proof := &parallelProof{
		lowering:           lowering,
		active:             map[*ast.Node]bool{},
		checked:            map[*ast.Node]bool{},
		shareableFunctions: map[*ast.Node]bool{},
	}
	body := proof.functionValue(arguments[1], map[*ast.Symbol]bool{})
	if !moved {
		if functionError := proof.function(body, nil); functionError != nil {
			return nil, functionError
		}
	}
	shared := []ir.Expression{}
	seen := map[*ast.Symbol]bool{}
	for _, global := range proof.globals {
		symbol := proof.symbol(global)
		if seen[symbol] {
			continue
		}
		seen[symbol] = true
		value, expressionError := lowering.expression(global)
		if expressionError != nil {
			return nil, expressionError
		}
		if !value.Type().IsReference() {
			continue
		}
		if read, ok := value.(ir.Read); ok {
			// Zero before initialization is safe to mark. A task's actual read still
			// checks the TDZ; pre-marking must not observe a branch the task never takes.
			read.Checked = false
			value = read
		}
		shared = append(shared, value)
	}
	lowering.hasMovedParallelMap = lowering.hasMovedParallelMap || moved
	lowering.moveSites = append(lowering.moveSites, node)
	return ir.ParallelMap{
		Site:   len(lowering.moveSites),
		Items:  items,
		Work:   work,
		Shared: shared,
		Result: result,
		Moved:  moved,
	}, nil
}

// Run before general refusals, so async work gets its concurrency diagnostic even
// when its declaration appears before the call. No safety check is bypassed here.
func (lowering *lowering) parallelPreflight(module *ast.SourceFile) error {
	var found error
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if found != nil || ast.IsPartOfTypeNode(node) {
			return false
		}
		if lowering.firstLinkTrapped[node] {
			// A first-link lowering's trapped unit is past judging (first_link_refusals.go).
			return false
		}
		if node.Kind == ast.KindCallExpression &&
			lowering.isPreludeFunction(node.AsCallExpression().Expression, "parallelMap") {
			found = lowering.checkParallelMap(node)
			if found != nil {
				return false
			}
		}
		return node.ForEachChild(visit)
	}
	module.AsNode().ForEachChild(visit)
	return found
}

func (lowering *lowering) checkParallelMap(node *ast.Node) error {
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) != 2 {
		return lowering.notYet(node, "parallelMap with other than items and work")
	}
	items := lowering.concrete(lowering.checker.GetTypeAtLocation(arguments[0]))
	if !lowering.isArrayType(items) {
		return &Refused{
			Where: lowering.program.Where(arguments[0]),
			What:  "parallelMap items must be an array",
			Fix:   parallelMoveFix,
		}
	}
	if lowering.parallelMoves(node) {
		return lowering.checkMove(node)
	}
	// Even primitive elements need an immutable array: every task can capture the array itself.
	if !lowering.isLibraryType(items, "ReadonlyArray") {
		return &Refused{
			Where: lowering.program.Where(arguments[0]),
			What:  "parallelMap items are not shareable: items is a mutable " + lowering.checker.TypeToString(items),
			Fix:   parallelMoveFix,
		}
	}
	for _, element := range lowering.checker.GetTypeArguments(items) {
		path := lowering.checker.TypeToString(element)
		if why := lowering.shareable(element, path, arguments[0]); why != "" {
			return &Refused{
				Where: lowering.program.Where(arguments[0]),
				What:  "parallelMap items are not shareable: " + why,
				Fix:   parallelMoveFix,
			}
		}
	}
	proof := &parallelProof{
		lowering:           lowering,
		active:             map[*ast.Node]bool{},
		checked:            map[*ast.Node]bool{},
		shareableFunctions: map[*ast.Node]bool{},
	}
	work := proof.functionValue(arguments[1], map[*ast.Symbol]bool{})
	if work == nil {
		return proof.effect(arguments[1], []string{"work"}, "calls a closure whose body isn't known")
	}
	if ast.IsIdentifier(ast.SkipParentheses(arguments[1])) {
		declaration := proof.declaration(ast.SkipParentheses(arguments[1]))
		if declaration != nil && !proof.immutable(declaration) {
			return proof.capture(arguments[1], nil, nil)
		}
	}
	return proof.function(work, nil)
}
