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
	l                *lowering
	parameter, alias *ast.Symbol
	field            string
	enum             *ast.Symbol
	members          []*checker.Type
	scalar           bool
	depth            int
	active           map[*ast.Node]bool
}

func (lowering *lowering) kindPredicateBody(body, parameter *ast.Node) (string, []*checker.Type, bool) {
	setBody := &kindSetBody{l: lowering, parameter: lowering.checker.GetSymbolAtLocation(parameter)}
	if body == nil || setBody.parameter == nil {
		return "", nil, false
	}
	if !setBody.body(body) || setBody.field == "" || len(setBody.members) == 0 {
		return "", nil, false
	}
	return setBody.field, setBody.members, true
}

func (setBody *kindSetBody) parameterRead(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	return unwrapped.Kind == ast.KindIdentifier && setBody.l.checker.GetSymbolAtLocation(unwrapped) == setBody.parameter
}
func (setBody *kindSetBody) read(node *ast.Node) bool {
	unwrapped := ast.SkipParentheses(node)
	if setBody.alias != nil {
		return unwrapped.Kind == ast.KindIdentifier && setBody.l.checker.GetSymbolAtLocation(unwrapped) == setBody.alias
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
	symbol := setBody.l.symbol(unwrapped)
	if symbol == nil || symbol.Flags&ast.SymbolFlagsEnumMember == 0 {
		return nil
	}
	subjectType := setBody.l.checker.GetTypeAtLocation(unwrapped)
	identity := setBody.l.enumIdentity(subjectType)
	if identity == nil || setBody.enum != nil && setBody.enum != identity {
		return nil
	}
	setBody.enum = identity
	return subjectType
}
func (setBody *kindSetBody) add(subjectType *checker.Type) {
	for _, held := range setBody.members {
		if checker.Checker_isTypeIdenticalTo(setBody.l.checker, held, subjectType) {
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
	subjectType := setBody.l.checker.GetTypeOfSymbol(setBody.parameter)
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
func kindSetFalse(node *ast.Node) bool {
	return node.Kind == ast.KindReturnStatement &&
		node.AsReturnStatement().Expression != nil &&
		ast.SkipParentheses(node.AsReturnStatement().Expression).Kind == ast.KindFalseKeyword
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
		setBody.alias = setBody.l.checker.GetSymbolAtLocation(declaration.Name())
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
				if checker.Checker_isTypeIdenticalTo(setBody.l.checker, earlier, value) {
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

func (lowering *lowering) kindSetMeets(tag *checker.Type, set []*checker.Type) bool {
	for _, kind := range set {
		if checker.Checker_isTypeAssignableTo(lowering.checker, kind, tag) {
			return true
		}
	}
	return false
}
func (lowering *lowering) kindSetInside(tag *checker.Type, set []*checker.Type) bool {
	// Preserve the singleton rule exactly, including never (an empty K(S)).
	parts := []*checker.Type{tag}
	if tag.Flags()&checker.TypeFlagsUnion != 0 {
		parts = tag.Types()
	}
	for _, part := range parts {
		found := false
		for _, kind := range set {
			if checker.Checker_isTypeIdenticalTo(lowering.checker, part, kind) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
