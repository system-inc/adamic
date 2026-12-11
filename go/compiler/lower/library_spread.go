package lower

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

type librarySpread struct {
	node   *ast.Node
	source ir.Expression
	view   *checker.Type
	// written is the view as the source writes it, before the instantiation being lowered replaces its
	// type parameters (l.concrete), so a spread of a T is known as one (lowering_spread_prototype_members.go), and
	// mapper is that instantiation's, since a pass after lowering has no instantiation in force.
	written *checker.Type
	mapper  *typeMapper
	// held is the type the spread's copy is held as, as the source writes it, and heldInContext whether
	// that is the literal's contextual type rather than its own (spreadHeld).
	held          *checker.Type
	heldInContext bool
	// heldOwnToo is the literal's own type where the program holds the copy as that beside held, and nil
	// otherwise (spreadHeld).
	heldOwnToo *checker.Type
}

// everyClassPlain counts every Adamic class instance as a plain spread source, as the library rule
// does: its concern is library storage, which no Adamic class holds.
func everyClassPlain(int) bool {
	return true
}

// libraryDeclared reports whether a symbol is declared by the library, the prelude or Node's types,
// whose values' storage isn't a list of own enumerable properties.
func libraryDeclared(symbol *ast.Symbol) bool {
	for _, declaration := range symbol.Declarations() {
		source := ast.GetSourceFileOfNode(declaration)
		if load.IsLibrary(source) || load.IsPrelude(source) || (source != nil &&
			strings.Contains(strings.ReplaceAll(source.FileName().AsString(), "\\", "/"), "/@types/node/")) {
			return true
		}
	}
	return false
}
