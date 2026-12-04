package lower

import (
	"sort"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// Library storage is not a list of own enumerable properties. Until library
// layouts describe enumerability, a structural view must not copy that storage.
// The closed world includes library values returned by calls and read from
// fields, not just explicit constructors. Declaration identity also covers new
// library shapes without maintaining a list of built-in class names here.
func (lowering *lowering) checkLibrarySpreads(modules []*ast.SourceFile) error {
	if len(lowering.librarySpreads) == 0 {
		return nil
	}
	candidates := lowering.librarySpreadCandidates(modules)
	graph := lowering.flowGraph(lowering.result)
	for _, spread := range lowering.librarySpreads {
		if lowering.firstLinkSkips(spread.node) {
			continue
		}
		// A complete producer proof preserves ordinary record and Adamic class
		// spreads even when an unrelated compatible library object exists elsewhere.
		if graph.plainSpreadSources(spread.source, map[int]bool{}, everyClassPlain) {
			continue
		}
		if librarySpreadRefusalError := lowering.librarySpreadRefusal(
			spread,
			candidates,
		); librarySpreadRefusalError != nil {
			return librarySpreadRefusalError
		}
	}
	return nil
}

func (lowering *lowering) librarySpreadCandidates(modules []*ast.SourceFile) map[*checker.Type]string {
	candidates := map[*checker.Type]string{}
	var note func(*checker.Type)
	note = func(proven *checker.Type) {
		if proven == nil {
			return
		}
		if proven.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
			for _, member := range proven.Types() {
				note(member)
			}
			return
		}
		symbol := proven.Symbol()
		if proven.Flags()&checker.TypeFlagsObject == 0 || symbol == nil {
			return
		}
		// Constructor functions have no instance storage. Their uses have separate guards.
		if len(lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) != 0 {
			return
		}
		if libraryDeclared(symbol) {
			candidates[proven] = symbol.Name()
		}
	}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if ast.IsExpression(node) {
			note(lowering.checker.GetTypeAtLocation(node))
		}
		return node.ForEachChild(visit)
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return candidates
}

func (lowering *lowering) librarySpreadRefusal(spread librarySpread, candidates map[*checker.Type]string) error {
	names := []string{}
	for candidate, name := range candidates {
		if lowering.checker.IsTypeAssignableTo(candidate, spread.view) {
			names = append(names, name)
		}
	}
	if len(names) != 0 {
		sort.Strings(names)
		return &Refused{
			Where: lowering.program.Where(spread.node),
			What: "an object spread through a view that may hold library class " +
				names[0] +
				" (its internal fields are not own enumerable properties)",
			Fix: "copy the fields you mean by name",
		}
	}
	return nil
}
