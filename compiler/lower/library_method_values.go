package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

// Intrinsic aliases are specialized at their uses. Their token is deliberately opaque: it may
// only be copied to another const, called with a proven receiver, or used by a supported callback
// adapter. It cannot escape into a slot whose callable `ABI` would erase the receiver's type.
type libraryMethod struct {
	family, name string
	source       *ast.Node
}

func constMethodInitializer(node *ast.Node) bool {
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	parent := outer.Parent
	return parent != nil &&
		parent.Kind == ast.KindVariableDeclaration &&
		parent.AsVariableDeclaration().Initializer == outer &&
		parent.Parent != nil &&
		parent.Parent.Flags&ast.NodeFlagsConst != 0
}

// delayedArrayWriters and delayedArrayReaders classify every Array method a delayed call reaches an adapter
// for: a writer stores values into its receiver, and a reader stores none. delayedArrayWritesFit refuses a
// name in neither, so an adapter added later is checked or NotYet, never unchecked by default (Compiler's
// change on c8f64485).
var delayedArrayWriters = map[string]bool{"push": true, "fill": true, "splice": true, "concat": true}
var delayedArrayReaders = map[string]bool{
	"slice":       true,
	"join":        true,
	"at":          true,
	"reverse":     true,
	"indexOf":     true,
	"includes":    true,
	"lastIndexOf": true,
}

// delayedArrayLeavesReceiver names the delayed Array methods that leave their receiver as it was: concat and
// slice make a new array, and the rest only read. Every other name changes its receiver in place (push, fill,
// splice, reverse, and whatever adapter is added later), so none may be called on a readonly view
// (delayedReadonlyReceiver). The list is of what's safe, so a mutator it forgets fails closed.
var delayedArrayLeavesReceiver = map[string]bool{
	"concat":      true,
	"slice":       true,
	"join":        true,
	"at":          true,
	"indexOf":     true,
	"includes":    true,
	"lastIndexOf": true,
}
