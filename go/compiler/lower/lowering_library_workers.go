package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
)

func workersMemberName(symbol *ast.Symbol) string {
	if symbol == nil || symbol.Parent() == nil || symbol.Parent().Name() != "KvNamespace" {
		return ""
	}
	for _, declaration := range symbol.Declarations() {
		if !load.IsPrelude(ast.GetSourceFileOfNode(declaration)) {
			continue
		}
		for node := declaration.Parent; node != nil; node = node.Parent {
			if node.Kind == ast.KindModuleDeclaration && node.Name().Text() == load.WorkersModule {
				return "workers:KvNamespace." + symbol.Name()
			}
		}
	}
	return ""
}

// Adamic #bxaz0p1: no calls, promises or return normalization until head 3b.
func (lowering *lowering) workersMemberRefusal(node *ast.Node) error {
	member := node
	if member.Kind == ast.KindCallExpression {
		member = ast.SkipParentheses(member.AsCallExpression().Expression)
	}
	if member.Kind != ast.KindPropertyAccessExpression && member.Kind != ast.KindElementAccessExpression {
		return nil
	}
	if !load.WorkerKv(lowering.checker, lowering.checker.GetTypeAtLocation(member.Expression())) {
		return nil
	}
	name := "a computed member"
	if member.Kind == ast.KindPropertyAccessExpression {
		name = member.Name().Text()
	} else if key := ast.SkipParentheses(
		member.AsElementAccessExpression().ArgumentExpression,
	); key.Kind == ast.KindStringLiteral {
		name = key.Text()
	}
	return lowering.notYet(member, "workers:KvNamespace."+name+"; a Workers binding's calls wait on head 3b")
}
func init() { refusalRules.register(149, "workersMemberRefusal", (*lowering).workersMemberRefusal) }
