package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

// firstLinkStop is a stop the registry's walk met at a node, kept to place once the walk is done.
type firstLinkStop struct {
	node *ast.Node
	stop error
}
