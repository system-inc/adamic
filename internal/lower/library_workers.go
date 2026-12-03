package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/load"
)

func workersMemberName(symbol *ast.Symbol) string {
	if symbol == nil || symbol.Parent == nil || symbol.Parent.Name != "KvNamespace" {
		return ""
	}
	for _, declaration := range symbol.Declarations {
		if !load.IsPrelude(ast.GetSourceFileOfNode(declaration)) {
			continue
		}
		for node := declaration.Parent; node != nil; node = node.Parent {
			if node.Kind == ast.KindModuleDeclaration && node.Name().Text() == "adamic/workers" {
				return "workers:KvNamespace." + symbol.Name
			}
		}
	}
	return ""
}

// Adamic #bxaz0p1: no calls, promises or return normalization until head 3b.
func (lowering *lowering) workersMemberRefusal(node *ast.Node) error {
	if node.Kind == ast.KindCallExpression {
		node = ast.SkipParentheses(node.AsCallExpression().Expression)
	}
	if node.Kind != ast.KindPropertyAccessExpression && node.Kind != ast.KindElementAccessExpression {
		return nil
	}
	if !load.WorkerKV(lowering.checker, lowering.checker.GetTypeAtLocation(node.Expression())) {
		return nil
	}
	name := "a computed member"
	if node.Kind == ast.KindPropertyAccessExpression {
		name = node.Name().Text()
	} else if key := ast.SkipParentheses(
		node.AsElementAccessExpression().ArgumentExpression,
	); key.Kind == ast.KindStringLiteral {
		name = key.Text()
	}
	return lowering.notYet(node, "workers:KvNamespace."+name+"; a Workers binding's calls wait on head 3b")
}
func init() { refusalRules.register(149, "workersMemberRefusal", (*lowering).workersMemberRefusal) }
