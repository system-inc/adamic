package lower

import (
	"context"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// The write-site index skips reads. Ask the literal proof directly on the
// oracle's read fixture so a permissive assignment test cannot go unnoticed.
func TestKindUnionSourceAssignmentReadUsesWideProof(test *testing.T) {
	test.Parallel()
	program, loadError := load.Load([]string{"../../tests/oracle/testdata/kind_union_sources/read-right.ts"})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	check, release := program.Checker(context.Background(), file)
	defer release()
	lowering := &lowering{
		checker:   check,
		program:   program,
		result:    &ir.Program{},
		viewSites: (&viewSiteIndex{}).sites([]*ast.SourceFile{file}),
	}
	var wide *kindUnion
	var read *ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindAsExpression && wide == nil {
			wide = lowering.kindUnionExpressionCast(node)
		}
		if node.Kind == ast.KindBinaryExpression {
			assignment := node.AsBinaryExpression()
			if ast.IsAssignmentOperator(assignment.OperatorToken.Kind) &&
				assignment.Right.Kind == ast.KindPropertyAccessExpression {
				read = assignment.Right
			}
		}
		node.ForEachChild(visit)
		return false
	}
	file.AsNode().ForEachChild(visit)
	if wide == nil || len(wide.literals) != 3 || read == nil {
		test.Fatalf("fixture needs a three-tag proof and an assignment-side read")
	}
	if got := lowering.kindUnionWriteLiterals(read, wide); len(got) != len(wide.literals) {
		test.Fatalf("assignment-side read used %d tags, want the wide proof's %d", len(got), len(wide.literals))
	}
}
