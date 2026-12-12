package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
	"strings"
)

// The merged Buffer unit implements these members. Register them with the shared
// declaration guard so byte reads can be consumed by sys.ts's actual byte order mark decoder.
func init() {
	RegisterNodeLibraryMembers(
		"node:buffer.Buffer",
		"node:buffer.BufferConstructor.from",
		"node:buffer.BufferConstructor.allocUnsafe",
		"node:buffer.Buffer.toString",
		"node:buffer.Buffer.slice",
		"node:buffer.Buffer.subarray",
		"node:buffer.Buffer.indexOf",
		"node:crypto.createHash",
		"node:crypto.Hash.update",
		"node:crypto.Hash.digest",
	)
}

// The readSync generic constraint is ArrayBufferView. Its proven Buffer argument
// is synchronously borrowed as bytes, never exposed as a different object view.
func (lowering *lowering) nodeFileSystemFileBufferArgument(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent == nil || outer.Parent.Kind != ast.KindCallExpression {
		return false
	}
	call := outer.Parent.AsCallExpression()
	if len(call.Arguments.Nodes) < 2 ||
		call.Arguments.Nodes[1] != outer ||
		!lowering.nodeBufferType(lowering.checker.GetTypeAtLocation(node), "Buffer") {
		return false
	}
	symbol := lowering.symbol(ast.SkipParentheses(call.Expression))
	if symbol == nil || (symbol.Name() != "readSync" && symbol.Name() != "writeFileSync") {
		return false
	}
	if symbol.Name() == "readSync" && len(call.Arguments.Nodes) != 5 {
		return false
	}
	if symbol.Name() == "writeFileSync" && len(call.Arguments.Nodes) > 3 {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		file := ast.GetSourceFileOfNode(declaration)
		if load.IsNodeLibrary(file) && strings.HasSuffix(file.FileName().AsString(), "/fs.d.ts") {
			return true
		}
	}
	return false
}
