package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// The cycle finder's relaxation for fresh writes (Adamic.md). The finder refuses every mutable
// slot whose type can reach back to its holder; a slot stands undeclared when every write into it in
// the whole program is proven not to close a cycle (fresh.ProveWrites). Lowering records, for each
// write it makes, the type of what it writes into, so a write the proof can't vouch for keeps every
// slot it could be writing refused, through any view of the holder, as the finder's related matches
// views.

// writeSite is one write lowering made: the type of what it writes into, as the instantiation being
// lowered sees it, and where.
type writeSite struct {
	holder *checker.Type
	node   *ast.Node
}

// writeSite records a write into receiver's slots, and is the IR node's Site.
func (lowering *lowering) writeSite(receiver *ast.Node) int {
	holder := lowering.concrete(lowering.checker.GetTypeAtLocation(receiver))
	if ast.SkipParentheses(receiver).Kind == ast.KindThisKeyword && lowering.classType != nil {
		// this is the polymorphic this type, a type parameter; the instantiation being lowered is what
		// it stands for here.
		holder = lowering.classType
	}
	lowering.writeSites = append(lowering.writeSites, writeSite{holder: holder, node: receiver})
	return len(lowering.writeSites)
}

// writeWheres is where each recorded write stands, by site less one, for ir.Program's WriteWheres.
func (lowering *lowering) writeWheres() []string {
	wheres := make([]string, len(lowering.writeSites))
	for index, site := range lowering.writeSites {
		if site.node != nil {
			wheres[index] = lowering.program.Where(site.node)
		}
	}
	return wheres
}

// writeSiteWhere is where a write lowering recorded with writeSite stands, its receiver's line and
// column, or the file alone for a write with no recorded site (0, a dispatcher made for a read).
func (lowering *lowering) writeSiteWhere(site int) string {
	if site > 0 && site <= len(lowering.writeSites) {
		return lowering.program.Where(lowering.writeSites[site-1].node)
	}
	return lowering.result.Source
}

// functionName is an IR function's name, or the top level's.
func (lowering *lowering) functionName(function int) string {
	if function < 0 {
		return "the top level"
	}
	return lowering.result.Functions[function].Name
}
