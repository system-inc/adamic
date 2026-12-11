package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

func (lowering *lowering) labeled(node *ast.Node) ([]ir.Statement, error) {
	statement := node.AsLabeledStatement()
	body, statementError := lowering.statement(statement.Statement)
	if statementError != nil {
		return nil, statementError
	}
	name := statement.Label.Text()
	target := statement.Statement
	for target.Kind == ast.KindLabeledStatement {
		target = target.AsLabeledStatement().Statement
	}
	switch target.Kind {
	case ast.KindForStatement, ast.KindWhileStatement, ast.KindDoStatement, ast.KindForOfStatement,
		ast.KindForInStatement:
		labelIteration(body, name)
	}
	return []ir.Statement{ir.Labeled{Name: name, Body: body}}, nil
}
