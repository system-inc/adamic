package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
)

// expansiveParameter is one type parameter the program declares: its owner and its position in the
// owner's type parameters. The owner is the symbol of a generic a reference can name (an interface,
// a class, a type alias), so the declarations of one merged interface share their parameters, and
// otherwise the declaring node (a function, a method, a function or constructor type, a mapped type,
// an infer), which nothing names: symbol holds the first, node the second (expansiveOwned).
type expansiveParameter struct {
	symbol *ast.Symbol
	node   *ast.Node
	index  int
}

// expansiveEdge is one occurrence of from in the argument a reference passes to to's position.
type expansiveEdge struct {
	from      expansiveParameter
	to        expansiveParameter
	expanding bool
	reference *ast.Node
}

type expansiveGraph struct {
	lowering *lowering

	// files is every program file walked, in order: the modules first, as moduleOrder gives them.
	files  []*ast.SourceFile
	walked map[*ast.SourceFile]bool

	// edges are in source order, which makes the stop the same on every run; order is every parameter
	// in the order first met, and successors each one's edges' ends.
	edges      []expansiveEdge
	order      []expansiveParameter
	successors map[expansiveParameter][]expansiveParameter
}

// enqueue adds a file to the walk once. The library, the prelude and Node's declarations aren't the
// program's: their generics are tsc's and Adamic's, and nothing the program writes can make them grow.
func (graph *expansiveGraph) enqueue(file *ast.SourceFile) {
	if file == nil || graph.walked[file] || load.IsLibrary(file) || load.IsPrelude(file) || load.IsNodeLibrary(file) {
		return
	}
	graph.walked[file] = true
	graph.files = append(graph.files, file)
}

// expansiveExposure is how what a reference's argument holds stands in it.
type expansiveExposure int

const (
	// expansivePlain is the argument itself, through parentheses and the object of an indexed access.
	expansivePlain expansiveExposure = iota
	// expansiveExpanding is inside anything the argument builds around it.
	expansiveExpanding
)

// reference adds the edges a reference to a program-declared generic makes, one for each type
// parameter written in each of its arguments.
func (graph *expansiveGraph) reference(reference, name *ast.Node) {
	arguments := reference.TypeArguments()
	if len(arguments) == 0 {
		return
	}
	declaration := graph.generic(name)
	if declaration == nil {
		return
	}
	parameters := declaration.TypeParameters()
	for position, argument := range arguments {
		if position >= len(parameters) {
			break
		}
		to := graph.expansiveOwned(declaration, position)
		graph.occurrences(argument, expansivePlain, func(from expansiveParameter, expanding bool) {
			graph.edge(expansiveEdge{from: from, to: to, expanding: expanding, reference: reference})
		})
	}
}

func (graph *expansiveGraph) edge(edge expansiveEdge) {
	graph.meet(edge.from)
	graph.meet(edge.to)
	graph.edges = append(graph.edges, edge)
	graph.successors[edge.from] = append(graph.successors[edge.from], edge.to)
}

func (graph *expansiveGraph) meet(parameter expansiveParameter) {
	if _, met := graph.successors[parameter]; !met {
		graph.successors[parameter] = nil
		graph.order = append(graph.order, parameter)
	}
}

// generic is the declaration of the generic a reference's name resolves to, through import aliases,
// when the program declares it, or nil.
func (graph *expansiveGraph) generic(name *ast.Node) *ast.Node {
	identifier := name
	switch name.Kind {
	case ast.KindQualifiedName:
		identifier = name.AsQualifiedName().Right
	case ast.KindPropertyAccessExpression:
		identifier = name.Name()
	}
	if identifier == nil || !ast.IsIdentifier(identifier) {
		return nil
	}
	symbol := graph.lowering.symbol(identifier)
	if symbol == nil || symbol.Flags()&(ast.SymbolFlagsInterface|ast.SymbolFlagsClass|ast.SymbolFlagsTypeAlias) == 0 {
		return nil
	}
	for _, declaration := range symbol.Declarations() {
		switch declaration.Kind {
		case ast.KindInterfaceDeclaration, ast.KindClassDeclaration, ast.KindClassExpression,
			ast.KindTypeAliasDeclaration:
			file := ast.GetSourceFileOfNode(declaration)
			if file == nil ||
				load.IsLibrary(file) ||
				load.IsPrelude(file) ||
				load.IsNodeLibrary(file) ||
				len(declaration.TypeParameters()) == 0 {
				return nil
			}
			graph.enqueue(file)
			return declaration
		}
	}
	return nil
}

// expansiveOwned is the parameter at index of a declaring node, keyed by its owner: the merged symbol of a
// generic a reference can name, which a reference resolves to from any of its declarations, or the node.
func (graph *expansiveGraph) expansiveOwned(owner *ast.Node, index int) expansiveParameter {
	switch owner.Kind {
	case ast.KindInterfaceDeclaration, ast.KindClassDeclaration, ast.KindClassExpression, ast.KindTypeAliasDeclaration:
		if symbol := owner.Symbol(); symbol != nil {
			return expansiveParameter{symbol: graph.lowering.checker.GetExportSymbolOfSymbol(symbol), index: index}
		}
	}
	return expansiveParameter{node: owner, index: index}
}

// parameter is the type parameter a type reference names, when it names one.
func (graph *expansiveGraph) parameter(reference *ast.Node) (expansiveParameter, bool) {
	name := reference.AsTypeReferenceNode().TypeName
	if !ast.IsIdentifier(name) {
		return expansiveParameter{}, false
	}
	symbol := graph.lowering.symbol(name)
	if symbol == nil || symbol.Flags()&ast.SymbolFlagsTypeParameter == 0 {
		return expansiveParameter{}, false
	}
	for _, declaration := range symbol.Declarations() {
		if declaration.Kind != ast.KindTypeParameter || declaration.Parent == nil {
			continue
		}
		owner := declaration.Parent
		switch owner.Kind {
		case ast.KindMappedType, ast.KindInferType:
			// Each declares its one parameter: [K in keyof T], infer U.
			return expansiveParameter{node: owner, index: 0}, true
		case ast.KindInterfaceDeclaration, ast.KindClassDeclaration, ast.KindClassExpression,
			ast.KindTypeAliasDeclaration:
		default:
			if owner.FunctionLikeData() == nil {
				// No other node declares a type parameter in a program's TypeScript.
				continue
			}
		}
		if index := slices.Index(owner.TypeParameters(), declaration); index >= 0 {
			return graph.expansiveOwned(owner, index), true
		}
	}
	return expansiveParameter{}, false
}

// occurrences calls each for every program type parameter written in node, as exposure says it
// stands, and whether that makes the edge expanding.
func (graph *expansiveGraph) occurrences(
	node *ast.Node,
	exposure expansiveExposure,
	each func(parameter expansiveParameter, expanding bool),
) {
	if node == nil {
		return
	}
	switch node.Kind {
	case ast.KindParenthesizedType:
		graph.occurrences(node.AsParenthesizedTypeNode().Type, exposure, each)
		return
	case ast.KindIndexedAccessType:
		// T[K] is one of T's members, held inside T, so it's no larger than T: the object keeps its
		// exposure. K only picks which member, and a key is drawn from what T already has, so its
		// occurrences make no edge.
		graph.occurrences(node.AsIndexedAccessTypeNode().ObjectType, exposure, each)
		return
	case ast.KindTypeOperator:
		if node.AsTypeOperatorNode().Operator == ast.KindKeyOfKeyword {
			// keyof T is a union of the property names T declares, drawn from the program's finite
			// set of names, never a type that holds T, so it bounds the instantiation and makes no
			// edge.
			return
		}
	case ast.KindConditionalType:
		// A conditional's check type is only tested against its extends type; what the conditional
		// becomes is one of its branches, whose occurrences are counted where they're written, so the
		// check type's make no edge.
		conditional := node.AsConditionalTypeNode()
		graph.occurrences(conditional.ExtendsType, expansiveExpanding, each)
		graph.occurrences(conditional.TrueType, expansiveExpanding, each)
		graph.occurrences(conditional.FalseType, expansiveExpanding, each)
		return
	case ast.KindTypeReference:
		if parameter, ok := graph.parameter(node); ok {
			each(parameter, exposure == expansiveExpanding)
			return
		}
	}
	// Everything else builds a type around what it holds: another reference's arguments, a tuple, an
	// array, an object type, a union, an intersection, a function type.
	node.ForEachChild(func(child *ast.Node) bool {
		graph.occurrences(child, expansiveExpanding, each)
		return false
	})
}

// expansiveComponents numbers each parameter's strongly connected component by Tarjan's algorithm:
// two parameters share a number exactly when each reaches the other.
func expansiveComponents(
	order []expansiveParameter,
	successors map[expansiveParameter][]expansiveParameter,
) map[expansiveParameter]int {
	index := map[expansiveParameter]int{}
	low := map[expansiveParameter]int{}
	onStack := map[expansiveParameter]bool{}
	component := map[expansiveParameter]int{}
	var stack []expansiveParameter
	visits, components := 0, 0
	var connect func(parameter expansiveParameter)
	connect = func(parameter expansiveParameter) {
		index[parameter], low[parameter] = visits, visits
		visits++
		stack = append(stack, parameter)
		onStack[parameter] = true
		for _, successor := range successors[parameter] {
			if _, visited := index[successor]; !visited {
				connect(successor)
				low[parameter] = min(low[parameter], low[successor])
			} else if onStack[successor] {
				low[parameter] = min(low[parameter], index[successor])
			}
		}
		if low[parameter] != index[parameter] {
			return
		}
		for {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[top] = false
			component[top] = components
			if top == parameter {
				break
			}
		}
		components++
	}
	for _, parameter := range order {
		if _, visited := index[parameter]; !visited {
			connect(parameter)
		}
	}
	return component
}
