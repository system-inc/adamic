package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// A built-in Map, Set or array may be handed where a program function's Iterable<T> parameter is held
// (Adamic's ruling on #8vcnjma, wave 1): tsc's getSpellingSuggestion(name, candidates: Iterable<T>,
// getName), whose one use is `for (const candidate of candidates)`, is handed a Set at scanner.ts:3602
// and arrays elsewhere, and arrayFrom<T>(iterator: Iterable<T>) a Set at checker.ts:1986. Anywhere
// else such a value goes where a structural type is held, it stops (shape_fit.go).
//
// It goes in through the generator's door, IterableOf, with Of saying what it is, and under the same
// rules (iterableArgument at the call, generatorParameter after lowering): the parameter belongs to the
// one body the call calls, and is read exactly once, by a for-of over it. Its origin is a named one in
// checkIterableViews' proof, and the for-of's dispatch steps it by what the object is at run time,
// never by its static type (dispatchView): an array by index, reading its length again before each
// step as Node's array iterator does, and a Map or a Set by a collection iterator made over it as the
// loop starts, as a for-of over it calls its [Symbol.iterator](), so a key a Map gains in the loop is
// visited and a value a Set loses before it's reached is not. A Map and a Set share one heap kind
// natively, so which iterator a view makes, entries() or values(), is its proof's to say: the static
// type at each call that hands one in names it, and a view handed both stops.

// iterableBuiltin reports whether a value held as a map (a Map or a Set) or an array is an argument
// passed straight into a program function's Iterable<T> parameter (iterableArgument), where it goes in
// through IterableOf (iterableOfBuiltin).
func (lowering *lowering) iterableBuiltin(node *ast.Node, value ir.Expression) bool {
	if value == nil || (value.Type() != ir.Map && value.Type() != ir.Array) {
		return false
	}
	return lowering.iterableArgument(node)
}

// iterableBuiltinFits judges what a Map, a Set or an array handed into an Iterable<T> parameter steps
// against the T its for-of reads, as containerWhereOtherGoes judges any value against its slot: an
// array's element, a Set's, or a Map's [key, value] pair as entries() gives it. The top isn't judged
// there, since the view's proof is what admits a container into the slot, but a container inside a
// step still meets its slot's rule. A slot or a value whose steps it can't name stops.
func (lowering *lowering) iterableBuiltinFits(node *ast.Node, contextual *checker.Type) string {
	slot := lowering.checker.GetNonNullableType(lowering.concrete(contextual))
	slotArguments := lowering.typeArguments(slot)
	if !lowering.isLibraryType(slot, "Iterable", "IterableIterator") || len(slotArguments) == 0 {
		return "a Map, a Set or an array handed where no Iterable<T> names what it steps (#8vcnjma)"
	}
	value := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(node)))
	var steps *checker.Type
	switch {
	case lowering.isArrayType(value):
		if elements := lowering.typeArguments(value); len(elements) == 1 {
			steps = elements[0]
		}
	case lowering.isSet(node):
		if elements := lowering.typeArguments(lowering.intrinsicReceiverType(node)); len(elements) == 1 {
			steps = elements[0]
		}
	case lowering.isLibraryType(lowering.intrinsicReceiverType(node), "Map", "ReadonlyMap"):
		steps = lowering.mapPairType(value)
	}
	if steps == nil {
		return "a Map, a Set or an array whose steps' type isn't known, handed into an Iterable<T> parameter (#8vcnjma)"
	}
	return lowering.containerWhereOtherGoes(steps, slotArguments[0], false)
}

// iterableOfBuiltin hands a Map, a Set or an array into an Iterable<T> parameter (iterableBuiltin):
// IterableOf holds it, and its site keeps what a for-of over it steps, read from its own static type at
// this call, for checkIterableViews to prove and to name. An array's use is recorded as a for-of's is,
// so a viewed array whose elements are read unchecked stops as it would there (checkViewArrays). view
// says the parameter is a collection view's (collectionViewArgument) rather than an Iterable<T>'s.
func (lowering *lowering) iterableOfBuiltin(node *ast.Node, value ir.Expression, view bool) (ir.Expression, error) {
	argument := generatorArgument{node: node, generator: -1, builtin: value.Type(), view: view}
	_, argument.nullable = lowering.iterableParameter(node)
	switch {
	case value.Type() == ir.Array:
		element, elementTypeError := lowering.elementType(node)
		if elementTypeError != nil {
			return nil, elementTypeError
		}
		argument.held = iterableElement{element: element}
		lowering.recordViewArrayUse(node, value, "for-of")
	case lowering.isSet(node):
		element, setElementError := lowering.setElement(node)
		if setElementError != nil {
			return nil, setElementError
		}
		argument.set = true
		argument.held = iterableElement{element: element}
	case lowering.isLibraryType(lowering.intrinsicReceiverType(node), "Map", "ReadonlyMap"):
		key, kept, mapTypesError := lowering.mapTypes(node)
		if mapTypesError != nil {
			return nil, mapTypesError
		}
		argument.held = iterableElement{element: ir.Object, pair: true, key: key, value: kept}
		argument.pairGraphTypes = lowering.pairGraphTypes(node, node)
	default:
		return nil, lowering.notYet(
			node,
			"a Map or a Set whose type doesn't say which, handed into an Iterable<T> parameter (#8vcnjma)",
		)
	}
	lowering.generatorArguments = append(lowering.generatorArguments, argument)
	return ir.IterableOf{Value: value, Of: value.Type(), Site: len(lowering.generatorArguments)}, nil
}

// builtinName names what a built-in argument is, for a stop.
func builtinName(argument generatorArgument) string {
	switch {
	case argument.builtin == ir.Array:
		return "an array"
	case argument.set:
		return "a Set"
	}
	return "a Map"
}

// iterableArgumentNotYet is generatorParameter's stop for an argument: a generator's in
// generatorNotYet's words, or a built-in's, naming what it is (#8vcnjma).
func (lowering *lowering) iterableArgumentNotYet(argument generatorArgument, what string) error {
	if argument.builtin == 0 {
		return lowering.generatorNotYet(argument.node, what)
	}
	return lowering.notYet(argument.node, builtinName(argument)+" "+what+" (#8vcnjma)")
}

// builtinOrigin is how a Map, a Set or an array handed in through IterableOf holds what a for-of over
// it steps, as its call's site recorded it (iterableOfBuiltin).
func (lowering *lowering) builtinOrigin(of ir.IterableOf) iterableOrigin {
	if of.Site < 1 ||
		of.Site > len(lowering.generatorArguments) ||
		lowering.generatorArguments[of.Site-1].builtin != of.Of {
		return iterableOrigin{name: "a Map, a Set or an array seen as an object other than at its own call"}
	}
	argument := lowering.generatorArguments[of.Site-1]
	return iterableOrigin{
		name:    builtinName(argument) + " handed in at " + lowering.program.Where(argument.node),
		builtin: argument.builtin,
		set:     argument.set,
		site:    of.Site,
		held:    argument.held,
	}
}

// builtinDispatch is what a view's dispatch adds for the built-ins its proof found feeding it: arrays,
// stepped by index, and Maps or Sets, never both (builtinDispatchOf), each stepped by a collection
// iterator made over it at the loop's start, of the part a for-of over it steps: a Set's values(), or a
// Map's entries(), whose pairs pairGraphTypes plan.
type builtinDispatch struct {
	arrays, collections, set bool
	pairGraphTypes           []int
}

// builtinDispatchOf is the dispatch a view's built-in origins need, or the stop for origins the runtime
// can't tell apart: a Set and a Map, which share one heap kind natively, or two Maps whose pairs are
// planned by different tuple types.
func (lowering *lowering) builtinDispatchOf(view iterableView, builtins []iterableOrigin) (builtinDispatch, error) {
	var dispatch builtinDispatch
	maps := false
	for _, origin := range builtins {
		if origin.builtin == ir.Array {
			dispatch.arrays = true
			continue
		}
		argument := lowering.generatorArguments[origin.site-1]
		switch {
		case argument.set:
			dispatch.set = true
		case !maps:
			maps = true
			dispatch.pairGraphTypes = argument.pairGraphTypes
		case !slices.Equal(dispatch.pairGraphTypes, argument.pairGraphTypes):
			return builtinDispatch{}, lowering.notYet(
				view.where,
				"a view that Maps whose pairs are planned by different tuple types feed (#8vcnjma)",
			)
		}
		dispatch.collections = true
	}
	if dispatch.set && maps {
		return builtinDispatch{}, lowering.notYet(
			view.where,
			"a view that both a Set and a Map feed, which the runtime holds alike, so its dispatch can't tell which it steps (#8vcnjma)",
		)
	}
	return dispatch, nil
}

// collectionStart is the statement a view's dispatch runs as its loop starts when a Map or a Set feeds
// it: if what the view holds is one, read from its heap kind (ir.IsMapOrSet), the view holds instead
// a collection iterator made over it, which the dispatch's collection arm then steps live, as a for-of
// over the collection itself does. The iterator holds the collection while it is held.
func (dispatch builtinDispatch) collectionStart(holder int, held ir.Read, view iterableElement) ir.Statement {
	iterator := ir.CollectionIterator{
		Collection:     ir.Narrow{Value: ir.Box{Value: held}, To: ir.Map},
		Part:           "entries",
		Key:            view.key,
		Value:          view.value,
		PairGraphTypes: dispatch.pairGraphTypes,
	}
	if dispatch.set {
		iterator = ir.CollectionIterator{
			Collection: iterator.Collection,
			Part:       "values",
			Key:        view.element,
			Value:      view.element,
			Set:        true,
		}
	}
	return ir.If{Condition: ir.IsMapOrSet{Value: held}, Then: []ir.Statement{ir.Assign{Local: holder, Value: iterator}}}
}

// builtinArrayArm is the dispatch's arm for an array, which ir.ArrayIsArray says the view holds, read
// from its heap kind: past its length, read again at each step, the loop ends, and otherwise the step
// is the element at index, read as the array holds it, and index moves on.
func builtinArrayArm(held ir.Read, index ir.Read, item int, of ir.Type) []ir.Statement {
	array := ir.Narrow{Value: ir.Box{Value: held}, To: ir.Array}
	element := ir.Expression(ir.ArrayIndex{Array: array, Index: index, Element: of})
	if element.Type() != of {
		// A number or a boolean element comes back as its Maybe pair, which the length test has just
		// proven present.
		element = ir.Unwrap{Value: element, Proven: true}
	}
	return []ir.Statement{
		ir.If{
			Condition: ir.Binary{Operator: ir.GreaterOrEqual, Left: index, Right: ir.Length{Array: array}},
			Then:      []ir.Statement{ir.Break{}},
		},
		ir.Assign{Local: item, Value: element},
		ir.Assign{
			Local: index.Local,
			Value: ir.Binary{Operator: ir.Add, Left: index, Right: ir.NumberConstant{Value: 1}},
		},
	}
}
