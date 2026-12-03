package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// #s8gy89r U2 applies #00rd54t only to a complete, pure helper body. Eight
// simultaneously active helpers are allowed; depth exhaustion or a back edge
// invalidates the whole outer predicate, never a partially collected set.
const kindHelperMaxDepth = 8

func (setBody *kindSetBody) kindHelperCall(node *ast.Node) bool {
	call := node.AsCallExpression()
	callee := ast.SkipParentheses(call.Expression)
	if callee.Kind != ast.KindIdentifier ||
		call.QuestionDotToken != nil ||
		node.Flags&ast.NodeFlagsOptionalChain != 0 ||
		len(call.Arguments.Nodes) != 1 ||
		(call.TypeArguments != nil && len(call.TypeArguments.Nodes) != 0) {
		return false
	}
	// The ruling names p.f, or the helper parameter itself, not a saved alias.
	if setBody.alias != nil {
		return false
	}
	if !setBody.read(call.Arguments.Nodes[0]) {
		return false
	}
	symbol := setBody.l.symbol(callee)
	if symbol == nil || len(symbol.Declarations) != 1 {
		return false
	}
	function := symbol.Declarations[0]
	if function.Kind == ast.KindVariableDeclaration {
		declaration := function.AsVariableDeclaration()
		if function.Parent == nil ||
			function.Parent.Flags&ast.NodeFlagsConst == 0 ||
			declaration.Type != nil ||
			declaration.Initializer == nil {
			return false
		}
		function = ast.SkipParentheses(declaration.Initializer)
		if function.Kind != ast.KindArrowFunction {
			return false
		}
	} else if function.Kind != ast.KindFunctionDeclaration {
		return false
	}
	if function.Body() == nil ||
		generatorDeclaration(function) ||
		ast.HasSyntacticModifier(function, ast.ModifierFlagsAsync) ||
		len(function.TypeParameters()) != 0 ||
		setBody.kindHelperReassigned(symbol) {
		return false
	}
	parameters := function.Parameters()
	if len(parameters) > 0 && ast.IsIdentifier(parameters[0].Name()) && parameters[0].Name().Text() == "this" {
		parameters = parameters[1:]
	}
	if len(parameters) != 1 || !ast.IsIdentifier(parameters[0].Name()) {
		return false
	}
	declaration := parameters[0].AsParameterDeclaration()
	if declaration.Initializer != nil || declaration.QuestionToken != nil || declaration.DotDotDotToken != nil {
		return false
	}
	if setBody.depth >= kindHelperMaxDepth {
		return false
	}
	if setBody.active == nil {
		setBody.active = map[*ast.Node]bool{}
	}
	if setBody.active[function] {
		return false
	}
	setBody.active[function] = true
	defer delete(setBody.active, function)
	child := &kindSetBody{
		l:         setBody.l,
		parameter: setBody.l.symbol(parameters[0].Name()),
		enum:      setBody.enum,
		scalar:    true,
		depth:     setBody.depth + 1,
		active:    setBody.active,
	}
	// Only plain parameter reads exist in this grammar. A write, including one
	// hidden among statements before a return, makes the complete body fail.
	if !child.kindHelperBody(function.Body()) {
		return false
	}
	setBody.enum = child.enum
	for _, kind := range child.members {
		setBody.add(kind)
	}
	return true
}

// A function declaration can be rebound even though a const arrow cannot. Read
// value symbols at assignment targets, including shorthand/destructuring writes.
func (setBody *kindSetBody) kindHelperReassigned(symbol *ast.Symbol) bool {
	changed := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsIdentifier(node) && ast.IsAssignmentTarget(node) && setBody.l.valueSymbol(node) == symbol {
			changed = true
		}
		if changed {
			return true
		}
		return node.ForEachChild(visit)
	}
	for _, file := range setBody.l.program.SourceFiles() {
		if visit(file.AsNode()) {
			break
		}
	}
	return changed
}

func (setBody *kindSetBody) kindHelperBody(body *ast.Node) bool {
	if body.Kind != ast.KindBlock {
		return setBody.comparisons(body)
	}
	statements := body.AsBlock().Statements.Nodes
	if len(statements) == 1 && kindSetFalse(statements[0]) {
		return true
	}
	if len(statements) > 0 && statements[0].Kind == ast.KindSwitchStatement {
		var tail []*checker.Type
		if len(statements) == 2 {
			value := statements[1]
			if !kindSetFalse(value) {
				if value.Kind != ast.KindReturnStatement || value.AsReturnStatement().Expression == nil {
					return false
				}
				expression := ast.SkipParentheses(value.AsReturnStatement().Expression)
				if expression.Kind != ast.KindCallExpression {
					return false
				}
				fork := *setBody
				fork.members = nil
				if !fork.kindHelperCall(expression) {
					return false
				}
				setBody.enum = fork.enum
				tail = fork.members
			}
		} else if len(statements) != 1 {
			return false
		}
		return setBody.kindHelperSwitch(statements[0], len(statements) == 2, tail)
	}
	return setBody.body(body)
}

// A default helper is evaluated only after every explicit label failed. Its
// true set therefore excludes all labels, including explicit false cases.
func (setBody *kindSetBody) kindHelperSwitch(node *ast.Node, tail bool, tailSet []*checker.Type) bool {
	statement := node.AsSwitchStatement()
	if !setBody.read(statement.Expression) {
		return false
	}
	clauses := statement.CaseBlock.AsCaseBlock().Clauses.Nodes
	var seen []*checker.Type
	fallback := tailSet
	outcome := false
	dynamic := tailSet
	falls := !tail
	hasDefault := false
	for index := len(clauses) - 1; index >= 0; index-- {
		clause := clauses[index]
		var kind *checker.Type
		if clause.Kind == ast.KindCaseClause {
			kind = setBody.member(clause.AsCaseOrDefaultClause().Expression)
			if kind == nil {
				return false
			}
			for _, held := range seen {
				if checker.Checker_isTypeIdenticalTo(setBody.l.checker, held, kind) {
					return false
				}
			}
			seen = append(seen, kind)
		} else if clause.Kind == ast.KindDefaultClause {
			if hasDefault {
				return false
			}
			hasDefault = true
		} else {
			return false
		}
		statements := clause.AsCaseOrDefaultClause().Statements.Nodes
		if len(statements) > 0 {
			if len(statements) != 1 ||
				statements[0].Kind != ast.KindReturnStatement ||
				statements[0].AsReturnStatement().Expression == nil {
				return false
			}
			expression := ast.SkipParentheses(statements[0].AsReturnStatement().Expression)
			dynamic = nil
			if expression.Kind == ast.KindTrueKeyword || expression.Kind == ast.KindFalseKeyword {
				outcome = expression.Kind == ast.KindTrueKeyword
				if clause.Kind == ast.KindDefaultClause {
					if outcome {
						return false
					}
					fallback = nil
				}
			} else if clause.Kind == ast.KindDefaultClause && expression.Kind == ast.KindCallExpression {
				fork := *setBody
				fork.members = nil
				if !fork.kindHelperCall(expression) {
					return false
				}
				setBody.enum = fork.enum
				dynamic = fork.members
				fallback = dynamic
				outcome = false
			} else {
				return false
			}
			falls = false
		}
		if clause.Kind == ast.KindDefaultClause {
			fallback = dynamic // An empty default inherits its successor, not the tail.
		}
		if falls || clause.Kind == ast.KindDefaultClause && outcome {
			return false
		}
		if kind != nil && (outcome || setBody.l.kindSetInside(kind, dynamic)) {
			setBody.add(kind)
		}
	}
	if !hasDefault && !tail {
		return false
	}
	for _, kind := range fallback {
		excluded := false
		for _, label := range seen {
			if checker.Checker_isTypeIdenticalTo(setBody.l.checker, label, kind) {
				excluded = true
				break
			}
		}
		if !excluded {
			setBody.add(kind)
		}
	}
	return true
}
