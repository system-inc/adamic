package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// #s8gy89r U1 applies #00rd54t: a predicate's call is only the kind comparisons
// its complete body makes. This parser has no partial answer: an unrecognized
// statement, operand or disjunct invalidates the whole body. The flow walk still
// judges hazards, the checker's narrowing and accessor names at the call.
type kindSetBody struct {
	lowering         *lowering
	parameter, alias *ast.Symbol
	field            string
	enum             *ast.Symbol
	members          []*checker.Type
	scalar           bool
	depth            int
	active           map[*ast.Node]bool
}

func (setBody *kindSetBody) parameterRead(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	return unwrapped.Kind == ast.KindIdentifier &&
		setBody.lowering.checker.GetSymbolAtLocation(unwrapped) == setBody.parameter
}

func (setBody *kindSetBody) read(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	if setBody.alias != nil {
		return unwrapped.Kind == ast.KindIdentifier &&
			setBody.lowering.checker.GetSymbolAtLocation(unwrapped) == setBody.alias
	}
	if setBody.scalar {
		return setBody.parameterRead(unwrapped)
	}
	if unwrapped.Kind != ast.KindPropertyAccessExpression || unwrapped.Flags&ast.NodeFlagsOptionalChain != 0 {
		return false
	}
	expression := unwrapped.AsPropertyAccessExpression()
	if expression.QuestionDotToken != nil || !setBody.parameterRead(expression.Expression) {
		return false
	}
	name := expression.Name().Text()
	if setBody.field != "" && setBody.field != name {
		return false
	}
	setBody.field = name
	return true
}

func (setBody *kindSetBody) member(node *ast.Node) *checker.Type {
	unwrapped := ast.SkipParentheses(node)
	symbol := setBody.lowering.symbol(unwrapped)
	if symbol == nil || symbol.Flags&ast.SymbolFlagsEnumMember == 0 {
		return nil
	}
	subjectType := setBody.lowering.checker.GetTypeAtLocation(unwrapped)
	identity := setBody.lowering.enumIdentity(subjectType)
	if identity == nil || setBody.enum != nil && setBody.enum != identity {
		return nil
	}
	setBody.enum = identity
	return subjectType
}

func (setBody *kindSetBody) add(subjectType *checker.Type) {
	for _, held := range setBody.members {
		if checker.Checker_isTypeIdenticalTo(setBody.lowering.checker, held, subjectType) {
			return
		}
	}
	setBody.members = append(setBody.members, subjectType)
}

// Only object-or-nullish parameters make p and !!p nullish guards. A primitive
// truthiness test could exclude 0, false or an empty string as well.
func (setBody *kindSetBody) guard(node *ast.Node) bool {
	tested := ast.SkipParentheses(node)
	if tested.Kind == ast.KindPrefixUnaryExpression &&
		tested.AsPrefixUnaryExpression().Operator == ast.KindExclamationToken {
		negated := ast.SkipParentheses(tested.AsPrefixUnaryExpression().Operand)
		if negated.Kind != ast.KindPrefixUnaryExpression ||
			negated.AsPrefixUnaryExpression().Operator != ast.KindExclamationToken {
			return false
		}
		tested = ast.SkipParentheses(negated.AsPrefixUnaryExpression().Operand)
	}
	if !setBody.parameterRead(tested) {
		return false
	}
	subjectType := setBody.lowering.checker.GetTypeOfSymbol(setBody.parameter)
	parts := []*checker.Type{subjectType}
	if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
		parts = subjectType.Types()
	}
	for _, part := range parts {
		if part.Flags()&checker.TypeFlagsPrimitive != 0 &&
			part.Flags()&(checker.TypeFlagsNull|checker.TypeFlagsUndefined) == 0 {
			return false
		}
	}
	return true
}

func (setBody *kindSetBody) comparisons(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind == ast.KindCallExpression {
		return setBody.kindHelperCall(unwrapped)
	}
	if unwrapped.Kind != ast.KindBinaryExpression {
		return false
	}
	expression := unwrapped.AsBinaryExpression()
	if expression.OperatorToken.Kind == ast.KindBarBarToken {
		return setBody.comparisons(expression.Left) && setBody.comparisons(expression.Right)
	}
	if expression.OperatorToken.Kind != ast.KindEqualsEqualsEqualsToken {
		return false
	}
	// Probe the member before the field, so reversing the operands cannot leave
	// behind a field name from an unsuccessful interpretation.
	if subjectType := setBody.member(expression.Right); subjectType != nil && setBody.read(expression.Left) {
		setBody.add(subjectType)
		return true
	}
	if subjectType := setBody.member(expression.Left); subjectType != nil && setBody.read(expression.Right) {
		setBody.add(subjectType)
		return true
	}
	return false
}

func (setBody *kindSetBody) expression(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	if unwrapped.Kind == ast.KindBinaryExpression &&
		unwrapped.AsBinaryExpression().OperatorToken.Kind == ast.KindAmpersandAmpersandToken {
		expression := unwrapped.AsBinaryExpression()
		return setBody.guard(expression.Left) && setBody.comparisons(expression.Right)
	}
	return setBody.comparisons(unwrapped)
}

func (setBody *kindSetBody) body(node *ast.Node) bool {
	if node.Kind != ast.KindBlock {
		return setBody.expression(node)
	}
	statements := node.AsBlock().Statements.Nodes
	if len(statements) == 0 {
		return false
	}
	// The alias is local to this grammar: exactly one const and no other write or
	// statement can appear before its use. A let or an assignment is never read.
	if statements[0].Kind == ast.KindVariableStatement {
		list := statements[0].AsVariableStatement().DeclarationList
		declarations := list.AsVariableDeclarationList().Declarations.Nodes
		if list.Flags&ast.NodeFlagsConst == 0 || len(declarations) != 1 {
			return false
		}
		declaration := declarations[0]
		if declaration.Name().Kind != ast.KindIdentifier ||
			declaration.Initializer() == nil ||
			!setBody.read(declaration.Initializer()) {
			return false
		}
		setBody.alias = setBody.lowering.checker.GetSymbolAtLocation(declaration.Name())
		if setBody.alias == nil {
			return false
		}
		statements = statements[1:]
		if len(statements) != 1 || statements[0].Kind != ast.KindReturnStatement {
			return false
		}
	}
	if len(statements) == 1 && statements[0].Kind == ast.KindReturnStatement {
		value := statements[0].AsReturnStatement().Expression
		return value != nil && setBody.expression(value)
	}
	if len(statements) == 2 && statements[0].Kind == ast.KindIfStatement && kindSetFalse(statements[1]) {
		test := statements[0].AsIfStatement()
		return test.ElseStatement == nil &&
			test.ThenStatement.Kind == ast.KindBlock &&
			setBody.guard(test.Expression) &&
			setBody.body(test.ThenStatement)
	}
	if len(statements) == 1 || len(statements) == 2 && kindSetFalse(statements[1]) {
		if statements[0].Kind == ast.KindSwitchStatement {
			return setBody.switchBody(statements[0], len(statements) == 2)
		}
	}
	return false
}

func (setBody *kindSetBody) switchBody(node *ast.Node, tailFalse bool) bool {
	statement := node.AsSwitchStatement()
	if !setBody.read(statement.Expression) {
		return false
	}
	clauses := statement.CaseBlock.AsCaseBlock().Clauses.Nodes
	outcome := false
	falls := !tailFalse
	hasDefault := false
	var seen []*checker.Type
	// Empty cases inherit the next clause's literal return. No break, call or
	// other expression is ignored, even in a case that returns false.
	for index := len(clauses) - 1; index >= 0; index-- {
		clause := clauses[index]
		var statements []*ast.Node
		var value *checker.Type
		if clause.Kind == ast.KindCaseClause {
			value = setBody.member(clause.AsCaseOrDefaultClause().Expression)
			if value == nil {
				return false
			}
			// Duplicate labels are legal TypeScript, but the first wins at runtime.
			// Reading backwards must never let a later true case replace it.
			for _, earlier := range seen {
				if checker.Checker_isTypeIdenticalTo(setBody.lowering.checker, earlier, value) {
					return false
				}
			}
			seen = append(seen, value)
			statements = clause.AsCaseOrDefaultClause().Statements.Nodes
		} else if clause.Kind == ast.KindDefaultClause {
			if hasDefault {
				return false
			}
			hasDefault = true
			statements = clause.AsCaseOrDefaultClause().Statements.Nodes
		} else {
			return false
		}
		if len(statements) != 0 {
			if len(statements) != 1 || statements[0].Kind != ast.KindReturnStatement {
				return false
			}
			expression := statements[0].AsReturnStatement().Expression
			if expression == nil {
				return false
			}
			expression = ast.SkipParentheses(expression)
			if expression.Kind != ast.KindTrueKeyword && expression.Kind != ast.KindFalseKeyword {
				return false
			}
			outcome = expression.Kind == ast.KindTrueKeyword
			falls = false
		}
		if falls || clause.Kind == ast.KindDefaultClause && outcome {
			return false
		}
		if value != nil && outcome {
			setBody.add(value)
		}
	}
	return hasDefault || tailFalse
}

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
	symbol := setBody.lowering.symbol(callee)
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
		lowering:  setBody.lowering,
		parameter: setBody.lowering.symbol(parameters[0].Name()),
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
		if ast.IsIdentifier(node) && ast.IsAssignmentTarget(node) && setBody.lowering.valueSymbol(node) == symbol {
			changed = true
		}
		if changed {
			return true
		}
		return node.ForEachChild(visit)
	}
	for _, file := range setBody.lowering.program.SourceFiles() {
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
				if checker.Checker_isTypeIdenticalTo(setBody.lowering.checker, held, kind) {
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
		if kind != nil && (outcome || setBody.lowering.kindSetInside(kind, dynamic)) {
			setBody.add(kind)
		}
	}
	if !hasDefault && !tail {
		return false
	}
	for _, kind := range fallback {
		excluded := false
		for _, label := range seen {
			if checker.Checker_isTypeIdenticalTo(setBody.lowering.checker, label, kind) {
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
