package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// viewSiteIndex is every property access, every element access a write targets (judgeViewKeyedWrite,
// #13p3y0c) and every named getter of a program's modules, each in the preorder view's walk visits
// them: ForEachChild over each module node, in module order. It's a function of the program alone, so
// one serves every lowering of a latent run (measure/typescript/census/latent's state_copy shares it); modules is
// the order it was built from, and a different one builds it again.
type viewSiteIndex struct {
	modules  []*ast.SourceFile
	accesses []*ast.Node
	getters  []*ast.Node
}

// sites is the index for modules, built again when it was built from another order.
func (index *viewSiteIndex) sites(modules []*ast.SourceFile) *viewSiteIndex {
	if index.modules != nil && slices.Equal(index.modules, modules) {
		return index
	}
	index.modules, index.accesses, index.getters = modules, nil, nil
	// viewWalkWhole's recursion, without its stop, so the order is its order.
	var visit ast.Visitor
	visit = func(part *ast.Node) bool {
		if part.Kind == ast.KindPropertyAccessExpression ||
			(part.Kind == ast.KindElementAccessExpression && ast.IsAssignmentTarget(part)) {
			index.accesses = append(index.accesses, part)
		}
		if part.Kind == ast.KindGetAccessor && part.Name() != nil {
			index.getters = append(index.getters, part)
		}
		part.ForEachChild(visit)
		return false
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	if counter := viewSiteIndexBuilds.Load(); counter != nil {
		counter.Add(1)
	}
	return index
}
