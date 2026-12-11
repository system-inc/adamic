package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"reflect"
)

// Mutability belongs to the array type, independently of whether its containing
// property is readonly. Optional and union fields retain every array arm's rule.
//
// Mutates: seen is the walk's contracts already met, shared through its recursion so each is read once.
func mutableViewArrayContract(program *ir.Program, id ir.ViewContractId, seen map[ir.ViewContractId]bool) bool {
	if id <= 0 || int(id) > len(program.ViewContracts) || seen[id] {
		return false
	}
	seen[id] = true
	contract := program.ViewContracts[id-1]
	if contract.Kind == ir.ViewArray {
		return !contract.ArrayReadonly
	}
	for _, member := range contract.Members {
		if mutableViewArrayContract(program, member, seen) {
			return true
		}
	}
	return false
}

// One inventory of Array* nodes. Only named handouts and operations reading no
// element are admitted. New nodes and library members fail closed.
type viewArrayRoad struct {
	member             string
	handout, noElement bool
}

var viewArrayRoads = map[reflect.Type]viewArrayRoad{
	reflect.TypeFor[ir.Length]():         {member: "length", noElement: true},
	reflect.TypeFor[ir.ArrayIndex]():     {member: "index", handout: true},
	reflect.TypeFor[ir.ViewElement]():    {member: "index", handout: true},
	reflect.TypeFor[ir.ArrayMap]():       {member: "map", handout: true},
	reflect.TypeFor[ir.ArrayVisit]():     {member: "visit", handout: true},
	reflect.TypeFor[ir.ArrayReduce]():    {member: "reduce", handout: true},
	reflect.TypeFor[ir.ForOf]():          {member: "for-of", handout: true},
	reflect.TypeFor[ir.ArrayIsArray]():   {member: "Array.isArray", noElement: true},
	reflect.TypeFor[ir.ArrayLiteral]():   {member: "spread", noElement: true},
	reflect.TypeFor[ir.ParallelMap]():    {member: "parallelMap"},
	reflect.TypeFor[ir.ArrayConcat]():    {member: "concat"},
	reflect.TypeFor[ir.ArrayFill]():      {member: "fill"},
	reflect.TypeFor[ir.ArrayFrom]():      {member: "Array.from"},
	reflect.TypeFor[ir.ArrayJoin]():      {member: "join"},
	reflect.TypeFor[ir.ArrayOfScalars](): {member: "whole-array scalar test"},
	reflect.TypeFor[ir.ArrayPop]():       {member: "pop"},
	reflect.TypeFor[ir.ArrayPush]():      {member: "push"},
	reflect.TypeFor[ir.ArrayReverse]():   {member: "reverse"},
	reflect.TypeFor[ir.ArraySearch]():    {member: "indexOf/includes"},
	reflect.TypeFor[ir.ArraySlice]():     {member: "slice"},
	reflect.TypeFor[ir.ArraySort]():      {member: "sort"},
	reflect.TypeFor[ir.ArraySplice]():    {member: "splice"},
}

func viewArrayRoadOf(node ir.Node) viewArrayRoad {
	road, known := viewArrayRoads[reflect.TypeOf(node)]
	if !known {
		return viewArrayRoad{member: reflect.TypeOf(node).Name()}
	}
	if visit, ok := node.(ir.ArrayVisit); ok {
		road.member = visit.Method
		switch visit.Method {
		case "forEach", "some", "every", "filter", "find", "findIndex", "findLast", "findLastIndex":
		default:
			road.handout = false
		}
	}
	return road
}

// viewElementKey is which element reads get a checked view's element check (Lower's ruling on
// #6wfvfhm): a read of E is checked when E is comparable to the element type of an array some view
// in the program holds, or, where any view holds an array, when E is or holds a type parameter, any
// or unknown. A program whose views hold no array checks no read. Viewed is every such element
// type, collected before any view is made or any read lowers (collectViewedElements). Every checks
// each read, where the pre-pass can't decide. Misses are the array contracts lowering made whose
// element viewed lacks: any one means a read may have gone unchecked, and the program is lowered
// again with every set (lowerCheckedWithCycleTypes).
type viewElementKey struct {
	every   bool
	viewed  map[*checker.Type]bool
	order   []*checker.Type
	related map[*checker.Type]bool
	misses  []string
}

// elementContractCheckable is whether a load can check an element against the contract id, and every contract it
// holds.
//
// Mutates: seen is the walk's contracts already met, shared through its recursion so a contract that holds itself
// ends.
func elementContractCheckable(program *ir.Program, id ir.ViewContractId, seen map[ir.ViewContractId]bool) bool {
	if id <= 0 || int(id) > len(program.ViewContracts) {
		return false
	}
	if seen[id] {
		return true
	}
	seen[id] = true
	contract := program.ViewContracts[id-1]
	if contract.Kind == ir.ViewUnknown && contract.Unsupported == "unknown" {
		return true
	}
	if contract.Unsupported != "" &&
		!(contract.Kind == ir.ViewArray && contract.ArrayReadonly) &&
		contract.Unsupported != "untagged object union" {
		return false
	}
	switch contract.Kind {
	case ir.ViewNull:
		return contract.Of == ir.Union
	case ir.ViewScalar, ir.ViewUndefined:
		return true
	case ir.ViewCallable:
		return contract.ProducerCertified
	case ir.ViewArray:
		return contract.ArrayReadonly && elementContractCheckable(program, contract.Element, seen)
	case ir.ViewUnion:
		// Legacy nullable pointers do not store a separate null tag. The array's
		// reference-storage byte cannot prove which nullish value `NULL` meant.
		if contract.Of.IsReference() && contract.Of != ir.Union {
			for _, member := range contract.Members {
				if program.ViewContracts[member-1].Kind == ir.ViewNull {
					return false
				}
			}
		}
		if len(contract.Members) == 0 {
			return false
		}
		for _, member := range contract.Members {
			if !elementContractCheckable(program, member, seen) {
				return false
			}
		}
		return true
	case ir.ViewObject:
		for _, field := range contract.Fields {
			child := program.ViewContracts[field.Contract-1]
			if !field.Optional && child.Kind == ir.ViewScalar && (field.Name == "kind" || len(child.Allowed) > 0) {
				return true
			}
		}
		for _, field := range contract.Fields {
			child := program.ViewContracts[field.Contract-1]
			// Unknown is raw only as the element itself. This matcher cannot
			// yet certify a plain object by an untagged unknown payload.
			if child.Kind == ir.ViewUnknown {
				return false
			}
			if !elementContractCheckable(program, field.Contract, seen) {
				return false
			}
		}
		return true
	}
	return false
}

// The static checker type is instantiated before this boundary, never keyed by
// an interface's name or by an array allocation's first contents.

// A known boxed primitive cannot carry a viewed allocation. Unknown references
// and mutable aggregates retain the existing fail-closed reach rule.
func viewArrayAggregate(value ir.Expression) bool {
	if boxed, ok := value.(ir.Box); ok {
		return viewArrayAggregate(boxed.Value)
	}
	return viewAggregate(value)
}

// elementReadView is an element read in the program's own words, for its stop, as a field read's is
// (sourceExpression): an index or at read is its own source text, view._children[1]; a handout, which
// has no expression of its own, is its receiver and its road, view._children's element, in map.
func elementReadView(node, source *ast.Node) string {
	switch node.Kind {
	case ast.KindElementAccessExpression:
		return sourceExpression(node)
	case ast.KindForOfStatement:
		return sourceExpression(source) + "'s element, in for...of"
	case ast.KindCallExpression:
		callee := ast.SkipParentheses(node.AsCallExpression().Expression)
		if callee.Kind == ast.KindPropertyAccessExpression {
			name := callee.AsPropertyAccessExpression().Name().Text()
			if name == "at" || name == "values" {
				return sourceExpression(node)
			}
			return sourceExpression(source) + "'s element, in " + name
		}
	}
	return sourceExpression(node)
}
