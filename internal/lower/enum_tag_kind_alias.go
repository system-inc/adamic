package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// #s8gy89r U7 applies #00rd54t to tsc's checkExpressionWorker, which saves `const kind = node.kind;`
// and then switches on kind. The checker narrows node by that switch as it does by
// `switch (node.kind)`: getCandidateDiscriminantPropertyAccess takes a const's initializer as the
// access. The walk reads such a switch as the field the alias saved, judged by the same hazard and
// accessor checks as a direct switch on it, only where the saved value is still the reference's own
// field when the switch runs. Rule 3350 still judges every read, and an if over the alias is unchanged.

// kindAliasRunsFirst is whether alias, a variable statement, is an earlier statement of a list on the
// switch's own road out to its function, with only blocks, ifs, switches, case clauses, labels, try
// and catch between: it has run, once, whenever the switch runs. A function or a class between runs
// the switch at another time, and a loop could run it again after a write later in its body.
func kindAliasRunsFirst(alias, statement *ast.Node) bool {
	if alias.End() > statement.Pos() {
		return false
	}
	for node := statement.Parent; node != nil; node = node.Parent {
		if node == alias.Parent {
			return true
		}
		switch node.Kind {
		case ast.KindBlock, ast.KindIfStatement, ast.KindSwitchStatement, ast.KindCaseBlock, ast.KindCaseClause,
			ast.KindDefaultClause, ast.KindLabeledStatement, ast.KindTryStatement, ast.KindCatchClause:
		default:
			return false
		}
	}
	return false
}
