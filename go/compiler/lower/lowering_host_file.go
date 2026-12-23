package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
)

// File is adamic:file-system/File's object, as nexus's File is. It has no value of its own at run time:
// a call of one of its members, on File itself, lowers to the member's host intrinsic (input), and every
// other use of File is refused.
//
// A call is recognized by its receiver, an identifier whose symbol, through its import, is the
// prelude's File. It is never recognized by where the member was declared, which a program's own value
// of type typeof File shares, and which has to run its own function.

// hostFileModule is File's home.
const hostFileModule = "adamic:file-system/File"

// hostFileMembers are File's members that lower to an intrinsic.
var hostFileMembers = []string{"readText", "readBytes", "write"}

// isHostFile reports whether an expression names the prelude's File.
func (lowering *lowering) isHostFile(written *ast.Node) bool {
	named := ast.SkipParentheses(written)
	if !ast.IsIdentifier(named) {
		return false
	}
	symbol := lowering.valueSymbol(named)
	return symbol != nil &&
		symbol.Name() == "File" &&
		len(symbol.Declarations()) > 0 &&
		load.IsPrelude(ast.GetSourceFileOfNode(symbol.Declarations()[0]))
}

// hostFileCall is the member a call's callee names on the prelude's File, or "" for any other callee.
// input, its spread check and the parallel proof all ask here, so the three can't drift.
func (lowering *lowering) hostFileCall(callee *ast.Node) string {
	called := ast.SkipParentheses(callee)
	if called.Kind != ast.KindPropertyAccessExpression {
		return ""
	}
	access := called.AsPropertyAccessExpression()
	if lowering.inOptionalChain(called) || !lowering.isHostFile(access.Expression) {
		return ""
	}
	if name := called.Name().Text(); slices.Contains(hostFileMembers, name) {
		return name
	}
	return ""
}

// namesHostFile says whether a file of the program imports or re-exports from File's module, so the value
// rule looks up no symbol in a program that never does. Every program lowers through that rule, tsc's own
// among them. It reads the parsed specifiers, so an escaped spelling counts, and it's asked once.
//
// A dynamic import('adamic:file-system/File') reaches File too, and is missed here. That's safe only while
// every dynamic import is NotYet, so whoever lowers dynamic imports has to count them here.
func (lowering *lowering) namesHostFile() bool {
	if lowering.hostFileNamedKnown {
		return lowering.hostFileNamed
	}
	lowering.hostFileNamedKnown = true
	for _, file := range lowering.program.SourceFiles() {
		for _, statement := range file.Statements.Nodes {
			if statement.Kind != ast.KindImportDeclaration && statement.Kind != ast.KindExportDeclaration {
				continue
			}
			if specifier := statement.ModuleSpecifier(); specifier != nil && specifier.Text() == hostFileModule {
				lowering.hostFileNamed = true
				return true
			}
		}
	}
	return false
}

// hostFileValueRefusal stops File anywhere but as the receiver of a direct call of a member: as a
// value, destructured, with a member read and not called, indexed, or called through ?., call or bind.
// It's NotYet, as a host function used as a value is (lowering_library_node_host.go).
func (lowering *lowering) hostFileValueRefusal(node *ast.Node) error {
	if node.Kind != ast.KindIdentifier ||
		!lowering.namesHostFile() ||
		!lowering.isHostFile(node) ||
		lowering.isHostFileName(node) {
		return nil
	}
	receiver := node
	for receiver.Parent.Kind == ast.KindParenthesizedExpression {
		receiver = receiver.Parent
	}
	access := receiver.Parent
	if access.Kind == ast.KindPropertyAccessExpression && access.Expression() == receiver {
		callee := access
		for callee.Parent.Kind == ast.KindParenthesizedExpression {
			callee = callee.Parent
		}
		call := callee.Parent
		if call.Kind == ast.KindCallExpression &&
			call.Expression() == callee &&
			!lowering.inOptionalChain(call) &&
			lowering.hostFileCall(access) != "" {
			return nil
		}
	}
	return lowering.notYet(node, "File used as a value")
}

// isHostFileName reports whether an identifier names File without reading it: in an import or an export,
// or in a type, typeof File among them.
func (lowering *lowering) isHostFileName(node *ast.Node) bool {
	switch node.Parent.Kind {
	case ast.KindImportSpecifier, ast.KindExportSpecifier:
		return true
	}
	for above := node.Parent; above != nil; above = above.Parent {
		if above.Kind == ast.KindTypeQuery {
			return true
		}
	}
	return false
}

func init() {
	refusalRules.register(148, "hostFileValueRefusal", (*lowering).hostFileValueRefusal)
}
