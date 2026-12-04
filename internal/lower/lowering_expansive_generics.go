package lower

import (
	"path/filepath"
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
)

// A generic whose own members instantiate it deeper (Own<T> { next: Own<Own<T>> }, Own<[T, T]>,
// Own<T[]>, Own<{ v: T }>) is a new type at every level, so any walk over it whose only stop is a set
// of the types it has seen never ends. Four walks met it one at a time (collectViewedElements on
// #k031ey0, sameRecordStorage on #fzx0j5z, the cycle finder's use, holdsVoidWalk), and a fifth would
// too, so the program is refused once, where the generic is declared, before lowering walks any type
// (#ykd89v9). This is the expansive-cycle check of ECMA-335 II.9.2, Kennedy and Pierce's finitary rule.
//
// The graph's nodes are the type parameters the program declares. A reference G<..., A_j, ...> gives
// an edge from every type parameter P written inside A_j to G's j-th parameter: instantiating the
// generic that owns P instantiates G with something built from P. An edge is plain when A_j is P
// itself, or an indexed access rooted at P (P[K], P[K][L]): G gets P's own value or a member of it,
// never anything larger. Every other occurrence is expanding: inside another reference's arguments,
// a tuple, an array, an object type, a union, an intersection, a function type, G gets a type that
// holds P and so is larger than it. Instantiation is finite exactly when no expanding edge lies on a
// cycle, so an expanding edge whose two ends are in one strongly connected component (a self-loop
// included) is a generic that grows without end, and the first one in source order is the stop. It's
// refused, not NotYet: generics compile by monomorphization, one copy per instantiation, and documentation/0.1.md
// refuses a generic that would instantiate itself without bound, the rule lowering_class.go and lowering_generic.go
// already keep for classes and functions in the same words, which this keeps for every program generic.
//
// It reads only syntax and asks the checker only for symbols, never for a type, so it instantiates
// nothing itself. That's why it ends: the graph is as large as the program's type parameters, however
// deep the types the program describes would go.
//
// expansiveGenerics runs it, or takes the stop a latent census run already walked to over the same
// checker and program (expansive_generics_cache.go, #bmqm0k1).
func (lowering *lowering) walkExpansiveGenerics(modules []*ast.SourceFile) error {
	if counter := expansiveGenericsWalks.Load(); counter != nil {
		counter.Add(1)
	}
	graph := &expansiveGraph{
		lowering:   lowering,
		walked:     map[*ast.SourceFile]bool{},
		successors: map[expansiveParameter][]expansiveParameter{},
	}
	for _, module := range modules {
		graph.enqueue(module)
	}
	// A generic a module only type-imports is declared in a file moduleOrder doesn't run, since it has
	// no body to run, so each file that declares a reference's target is walked too, after the
	// modules, in the order it was first met.
	for index := 0; index < len(graph.files); index++ {
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			switch {
			case node.Kind == ast.KindTypeReference:
				graph.reference(node, node.AsTypeReferenceNode().TypeName)
			case node.Kind == ast.KindExpressionWithTypeArguments &&
				node.Parent != nil &&
				node.Parent.Kind == ast.KindHeritageClause:
				// interface A<T> extends B<A<T>>: a base is instantiated as surely as a member's type is.
				graph.reference(node, node.AsExpressionWithTypeArguments().Expression)
			}
			return node.ForEachChild(visit)
		}
		graph.files[index].AsNode().ForEachChild(visit)
	}
	if !slices.ContainsFunc(graph.edges, func(edge expansiveEdge) bool { return edge.expanding }) {
		return nil
	}
	component := expansiveComponents(graph.order, graph.successors)
	for _, edge := range graph.edges {
		if edge.expanding && component[edge.from] == component[edge.to] {
			return &Refused{
				Where: lowering.program.Where(edge.reference),
				What: "a generic instantiated without end (polymorphic recursion): " +
					sourceExpression(edge.reference) +
					" in " +
					lowering.expansiveOwnerName(edge.reference) +
					" instantiates it deeper at each level",
				Fix: "keep recursive type arguments unchanged, or write a type per instantiation",
			}
		}
	}
	return nil
}

// expansiveOwnerName is the name of the nearest named declaration around a reference, as the stop
// names where the generic grows, or the file's name.
func (lowering *lowering) expansiveOwnerName(reference *ast.Node) string {
	for ancestor := reference.Parent; ancestor != nil; ancestor = ancestor.Parent {
		switch ancestor.Kind {
		case ast.KindInterfaceDeclaration, ast.KindClassDeclaration, ast.KindClassExpression,
			ast.KindTypeAliasDeclaration, ast.KindFunctionDeclaration, ast.KindMethodDeclaration,
			ast.KindMethodSignature, ast.KindVariableDeclaration:
			if name := ancestor.Name(); name != nil && ast.IsIdentifier(name) {
				return name.Text()
			}
		}
	}
	return filepath.Base(lowering.program.FileName(ast.GetSourceFileOfNode(reference)))
}
