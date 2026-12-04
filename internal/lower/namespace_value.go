package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

// A program namespace whose name is read as a value, tsc's `tracing = tracingEnabled`, has one object
// (#67jk7wq, documentation/rulings.md's namespace value): a global holding a plain object literal with one field
// per exported function, in declaration order, each the function's canonical value (functionValue), so
// N.f === N.f and x.f === N.f. It's assigned once, at the start of the namespace's block, where the
// block's functions already exist, and a read of the name as a value is a read of that global behind
// the namespace's readiness, so no read sees it before the block ran. Only the narrow form is built: one
// block, at a file's top level, exporting functions, types and const enums alone, and seen only as its
// own type, typeof N or typeof N | undefined. Everything else stays NotYet in its own words, and a write
// to a member through the value is refused, since a qualified call is a direct call that wouldn't see it.

// namespaceProgram reports whether a namespace declaration is the program's own executable block, not
// a host's ambient description (process and the like keep main's stop).
func namespaceProgram(declaration *ast.Node) bool {
	return !ambientDeclaration(declaration) && !ast.GetSourceFileOfNode(declaration).IsDeclarationFile
}
