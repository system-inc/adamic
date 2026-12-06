package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

const (
	superUninitialized uint8 = 1
	superInitialized   uint8 = 2
)

// constructorSuperFlow follows normal paths. A this use must have an initialized binding
// on every path reaching it; a deferred capture before initialization stays conservative.
type constructorSuperFlow struct {
	lowering  *lowering
	instance  *instance
	breaks    []uint8
	continues []uint8
}

func (flow *constructorSuperFlow) reads(node *ast.Node, state uint8) error {
	if node == nil {
		return nil
	}
	var failed error
	var visit ast.Visitor
	visit = func(child *ast.Node) bool {
		if (child.Kind == ast.KindThisKeyword || (child.Kind == ast.KindSuperKeyword &&
			child.Parent != nil &&
			child.Parent.Kind == ast.KindPropertyAccessExpression)) && state&superUninitialized != 0 {
			flow.instance.unreadyThis[child] = true
		}
		if child.Kind == ast.KindCallExpression &&
			ast.SkipParentheses(child.AsCallExpression().Expression).Kind == ast.KindSuperKeyword {
			failed = flow.lowering.notYet(
				child,
				"super used as a value or in a deferred function; call it as a statement in each branch",
			)
			return true
		}
		return child.ForEachChild(visit)
	}
	visit(node)
	return failed
}

func (flow *constructorSuperFlow) list(nodes []*ast.Node, state uint8) (uint8, error) {
	current := state
	for _, node := range nodes {
		next, statementError := flow.statement(node, current)
		if statementError != nil {
			return 0, statementError
		}
		current = next
	}
	return current, nil
}

func (flow *constructorSuperFlow) expression(node *ast.Node, state uint8) (uint8, error) {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind == ast.KindCallExpression &&
		ast.SkipParentheses(unwrapped.AsCallExpression().Expression).Kind == ast.KindSuperKeyword {
		for _, argument := range nodesOf(unwrapped.AsCallExpression().Arguments) {
			if readsError := flow.reads(argument, state); readsError != nil {
				return 0, readsError
			}
		}
		flow.instance.superStates[unwrapped] |= state
		if state == 0 {
			return 0, nil
		}
		// A second call throws after the base runs; it has no normal continuation.
		if state&superUninitialized == 0 {
			return 0, nil
		}
		return superInitialized, nil
	}
	if unwrapped.Kind == ast.KindConditionalExpression {
		expression := unwrapped.AsConditionalExpression()
		if readsError := flow.reads(expression.Condition, state); readsError != nil {
			return 0, readsError
		}
		left, expressionError := flow.expression(expression.WhenTrue, state)
		if expressionError != nil {
			return 0, expressionError
		}
		right, expressionError := flow.expression(expression.WhenFalse, state)
		return left | right, expressionError
	}
	return state, flow.reads(unwrapped, state)
}

func (flow *constructorSuperFlow) statement(node *ast.Node, state uint8) (uint8, error) {
	if node == nil {
		return state, nil
	}
	switch node.Kind {
	case ast.KindBlock:
		return flow.list(node.AsBlock().Statements.Nodes, state)
	case ast.KindExpressionStatement:
		return flow.expression(node.AsExpressionStatement().Expression, state)
	case ast.KindIfStatement:
		branch := node.AsIfStatement()
		if readsError := flow.reads(branch.Expression, state); readsError != nil {
			return 0, readsError
		}
		left, statementError := flow.statement(branch.ThenStatement, state)
		if statementError != nil {
			return 0, statementError
		}
		right, statementError := flow.statement(branch.ElseStatement, state)
		return left | right, statementError
	case ast.KindThrowStatement:
		return 0, flow.reads(node.AsThrowStatement().Expression, state)
	case ast.KindReturnStatement:
		return 0, flow.lowering.notYet(node, "an explicit return from a derived constructor")
	case ast.KindTryStatement:
		tried := node.AsTryStatement()
		normal, statementError := flow.statement(tried.TryBlock, state)
		if statementError != nil {
			return 0, statementError
		}
		if tried.CatchClause != nil {
			// A failure may occur on either side of super returning. The runtime flag
			// distinguishes a retry from a second successful initialization.
			caught, statementError := flow.statement(tried.CatchClause.AsCatchClause().Block, state|superInitialized)
			if statementError != nil {
				return 0, statementError
			}
			normal |= caught
		}
		if tried.FinallyBlock != nil {
			// Finally also runs on exceptional exits, before this might be initialized.
			if _, statementError := flow.statement(tried.FinallyBlock, state|normal); statementError != nil {
				return 0, statementError
			}
			normal, statementError = flow.statement(tried.FinallyBlock, normal)
		}
		return normal, statementError
	case ast.KindBreakStatement:
		if len(flow.breaks) > 0 {
			flow.breaks[len(flow.breaks)-1] |= state
		}
		return 0, nil
	case ast.KindContinueStatement:
		if len(flow.continues) > 0 {
			flow.continues[len(flow.continues)-1] |= state
		}
		return 0, nil
	case ast.KindForStatement, ast.KindWhileStatement, ast.KindDoStatement, ast.KindForOfStatement:
		return flow.loop(node, state)
	case ast.KindSwitchStatement:
		return flow.switchCases(node, state)
	}
	return state, flow.reads(node, state)
}

// Backedges may arrive with an initialized binding. Preserve zero-iteration and
// break paths too; the flag checks missing or repeated initialization at runtime.
func (flow *constructorSuperFlow) loop(node *ast.Node, state uint8) (uint8, error) {
	var body *ast.Node
	var condition *ast.Node
	var increment *ast.Node
	// entered is the state the loop starts in, past a for's initializer.
	entered := state
	switch node.Kind {
	case ast.KindForStatement:
		loop := node.AsForStatement()
		body, condition, increment = loop.Statement, loop.Condition, loop.Incrementor
		if loop.Initializer != nil {
			if loop.Initializer.Kind == ast.KindVariableDeclarationList {
				if readsError := flow.reads(loop.Initializer, state); readsError != nil {
					return 0, readsError
				}
			} else {
				initialized, expressionError := flow.expression(loop.Initializer, state)
				if expressionError != nil {
					return 0, expressionError
				}
				entered = initialized
			}
		}
	case ast.KindWhileStatement:
		body, condition = node.AsWhileStatement().Statement, node.AsWhileStatement().Expression
	case ast.KindDoStatement:
		body, condition = node.AsDoStatement().Statement, node.AsDoStatement().Expression
	case ast.KindForOfStatement:
		loop := node.AsForInOrOfStatement()
		body = loop.Statement
		if readsError := flow.reads(loop.Expression, entered); readsError != nil {
			return 0, readsError
		}
	}
	entry := entered | superInitialized
	if entered == 0 {
		entry = 0
	}
	if node.Kind != ast.KindDoStatement {
		if readsError := flow.reads(condition, entry); readsError != nil {
			return 0, readsError
		}
	}
	flow.breaks = append(flow.breaks, 0)
	flow.continues = append(flow.continues, 0)
	normal, statementError := flow.statement(body, entry)
	broken := flow.breaks[len(flow.breaks)-1]
	continued := flow.continues[len(flow.continues)-1]
	flow.breaks = flow.breaks[:len(flow.breaks)-1]
	flow.continues = flow.continues[:len(flow.continues)-1]
	if statementError != nil {
		return 0, statementError
	}
	normal |= continued
	if increment != nil {
		var expressionError error
		normal, expressionError = flow.expression(increment, normal)
		if expressionError != nil {
			return 0, expressionError
		}
	}
	if node.Kind == ast.KindDoStatement {
		if readsError := flow.reads(condition, normal); readsError != nil {
			return 0, readsError
		}
	}
	result := normal | broken
	if node.Kind != ast.KindDoStatement {
		result |= entered
	}
	return result, nil
}

func (flow *constructorSuperFlow) switchCases(node *ast.Node, state uint8) (uint8, error) {
	switched := node.AsSwitchStatement()
	if readsError := flow.reads(switched.Expression, state); readsError != nil {
		return 0, readsError
	}
	flow.breaks = append(flow.breaks, 0)
	fallback, fallthroughState := false, uint8(0)
	clauses := switched.CaseBlock.AsCaseBlock().Clauses.Nodes
	for _, clause := range clauses {
		if clause.Kind == ast.KindDefaultClause {
			fallback = true
		} else if readsError := flow.reads(clause.AsCaseClause().Expression, state); readsError != nil {
			flow.breaks = flow.breaks[:len(flow.breaks)-1]
			return 0, readsError
		}
		normal, listError := flow.list(clause.CaseOrDefaultClauseData().Statements.Nodes, state|fallthroughState)
		if listError != nil {
			flow.breaks = flow.breaks[:len(flow.breaks)-1]
			return 0, listError
		}
		fallthroughState = normal
	}
	result := fallthroughState | flow.breaks[len(flow.breaks)-1]
	flow.breaks = flow.breaks[:len(flow.breaks)-1]
	if !fallback {
		result |= state
	}
	return result, nil
}
