package lower

import (
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// The receiver is saved first. Packing expands each spread before the next
// argument runs, including when that argument mutates the spread's source.
func (lowering *lowering) arrayInsertArguments(
	node, receiver *ast.Node,
	name string,
	written []*ast.Node,
) (ir.Expression, bool, error) {
	element, elementTypeError := lowering.elementType(receiver)
	if elementTypeError != nil {
		return nil, true, elementTypeError
	}
	array, expressionError := lowering.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	arguments, spread, callArgumentsError := lowering.callArguments(written)
	if callArgumentsError != nil {
		return nil, true, callArgumentsError
	}
	packed, arrayPackedValuesError := lowering.arrayPackedValues(node, name, element, written, arguments, spread)
	if arrayPackedValuesError != nil {
		return nil, true, arrayPackedValuesError
	}
	builder := lowering.libraryArrayBuilder([]ir.Expression{array, packed})
	target, items := builder.read(builder.parameters[0]), ir.Expression(builder.read(builder.parameters[1]))
	item := builder.local("insert_item", element)
	var insertion ir.Expression = ir.ArrayPush{
		Array:   target,
		Value:   builder.read(item),
		Element: element,
		Site:    lowering.writeSite(receiver),
	}
	if name == "unshift" {
		items = ir.ArrayReverse{Array: items}
		insertion = ir.ArraySplice{
			Array:   target,
			Start:   ir.NumberConstant{Value: 0},
			Count:   ir.NumberConstant{Value: 0},
			Items:   []ir.Expression{builder.read(item)},
			Element: element,
			Site:    lowering.writeSite(receiver),
		}
	}
	builder.body = append(
		builder.body,
		ir.ForOf{Iterable: items, Element: element, Local: item, Body: []ir.Statement{ir.Evaluate{Value: insertion}}},
	)
	return builder.finish("array_"+name+"_arguments", ir.Length{Array: target}), true, nil
}

// arrayPackedValues packs the values a call writes into an array, callArguments' lowering of written,
// into one array literal of the array's elements, each spread in its place: a spread of the same
// elements as it is, one of another representation converted element by element where each fits, and
// a plain value fitted. push, unshift and splice share it, so a spread reads the same in each.
func (lowering *lowering) arrayPackedValues(
	node *ast.Node,
	name string,
	element ir.Type,
	written []*ast.Node,
	arguments []ir.Expression,
	spread []bool,
) (ir.ArrayLiteral, error) {
	elements := slices.Clone(arguments)
	for index, value := range arguments {
		if len(spread) > index && spread[index] {
			source := written[index].AsSpreadElement().Expression
			var from ir.Type
			if literal, ok := value.(ir.ArrayLiteral); ok {
				if len(literal.Elements) == 0 {
					literal.Element = element
					elements[index] = literal
					continue
				}
				from = literal.Element
			} else {
				var elementTypeError error
				from, elementTypeError = lowering.elementType(source)
				if elementTypeError != nil {
					return ir.ArrayLiteral{}, elementTypeError
				}
			}
			if from != element {
				converted, spreadConvertedError := lowering.spreadConverted(
					node,
					source,
					value,
					lowering.spreadItemType(source),
					from,
					element,
					"spreading elements with an incompatible representation into "+
						name+
						" (convert the elements explicitly first)",
				)
				if spreadConvertedError != nil {
					return ir.ArrayLiteral{}, spreadConvertedError
				}
				elements[index] = converted
			}
		} else {
			elements[index] = fit(value, element)
			if elements[index].Type() != element {
				return ir.ArrayLiteral{}, lowering.notYet(
					written[index],
					name+" with an incompatible element representation (convert the value explicitly first)",
				)
			}
		}
	}
	return ir.ArrayLiteral{Element: element, Elements: elements, Spread: spread}, nil
}

// spreadConverted is a spread's elements, held as from, made a new array of element, each fitted on the
// way: an array_spread_convert helper whose for-of pushes fit(item, element), its push's write site at
// site. own is the items' type, which says whether a missing pointer among them is a null (#g5vegy3). Where fit can't
// make an element of one, it stops as NotYet at stop, in what's words.
// arrayPackedValues converts a spread into an array's elements with it, and spreadPackFit a spread into
// the slots its callee reads, so a spread converts the same on both roads.
func (lowering *lowering) spreadConverted(
	site, stop *ast.Node,
	value ir.Expression,
	own *checker.Type,
	from, element ir.Type,
	what string,
) (ir.Expression, error) {
	builder := lowering.libraryArrayBuilder([]ir.Expression{value})
	packed := builder.declare("spread_values", ir.ArrayLiteral{Element: element})
	item := builder.local("spread_item", from)
	fitted := fit(builder.read(item), element)
	if element == ir.Union && lowering.nullHeldBare(builder.read(item), own) {
		// Boxed right here: fitNullable makes a helper, and one can't be made inside another.
		fitted = nullableReferenceBox(builder.read(item))
	}
	if fitted.Type() != element {
		return nil, lowering.notYet(stop, what)
	}
	builder.body = append(
		builder.body,
		ir.ForOf{
			Iterable: builder.read(builder.parameters[0]),
			Element:  from,
			Local:    item,
			Body: []ir.Statement{ir.Evaluate{
				Value: ir.ArrayPush{
					Array:   builder.read(packed),
					Value:   fitted,
					Element: element,
					Site:    lowering.libraryArraySyntheticWriteSite(site),
				},
			}},
		},
	)
	return builder.finish("array_spread_convert", builder.read(packed)), nil
}

// arraySpliceSpreads says whether a splice spreads among its items, the third argument on. tsc's own
// insertStatementsAfterPrologue writes to.splice(statementIndex, 0, ...from) (#p1qw4kf); a splice
// without one keeps arrayMethodArguments' case, as it lowered before.
func arraySpliceSpreads(written []*ast.Node) bool {
	for _, item := range written[min(2, len(written)):] {
		if item.Kind == ast.KindSpreadElement {
			return true
		}
	}
	return false
}

// arraySpliceArguments is splice with a spread among its items (#p1qw4kf). As JavaScript does, the
// receiver, the start, the count and the items, each spread expanded by push's packing, are all
// evaluated before the array changes, so a.splice(1, 0, ...a) inserts a as it was. The helper resolves
// the insertion index from the length before anything is removed, as splice does, removes with one
// plain splice, whose removed elements are the call's result, then inserts each packed item at the
// index plus its position, as unshift inserts. The removal's start is the resolved index, which the
// runtime's clamping leaves as it is.
func (lowering *lowering) arraySpliceArguments(
	node, receiver *ast.Node,
	written []*ast.Node,
) (ir.Expression, bool, error) {
	element, elementTypeError := lowering.elementType(receiver)
	if elementTypeError != nil {
		return nil, true, elementTypeError
	}
	array, expressionError := lowering.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	arguments, spread, callArgumentsError := lowering.callArguments(written)
	if callArgumentsError != nil {
		return nil, true, callArgumentsError
	}
	if spread[0] || spread[1] || arguments[0].Type() != ir.Number || arguments[1].Type() != ir.Number {
		return nil, true, lowering.notYet(node, "splice without a start and a count that are numbers")
	}
	packed, arrayPackedValuesError := lowering.arrayPackedValues(
		node,
		"splice",
		element,
		written[2:],
		arguments[2:],
		spread[2:],
	)
	if arrayPackedValuesError != nil {
		return nil, true, arrayPackedValuesError
	}
	builder := lowering.libraryArrayBuilder([]ir.Expression{array, arguments[0], arguments[1], packed})
	target, start, items := builder.read(
		builder.parameters[0],
	), builder.read(builder.parameters[1]), builder.read(builder.parameters[3])
	zero, one := ir.NumberConstant{Value: 0}, ir.NumberConstant{Value: 1}
	length := builder.declare("length", ir.Length{Array: target})
	integer := builder.declare("integer", ir.Conditional{
		Condition: ir.NumberCall{Function: "isNaN", Arguments: []ir.Expression{start}},
		WhenTrue:  zero,
		WhenNot:   ir.MathCall{Function: "trunc", Arguments: []ir.Expression{start}},
	})
	index := builder.declare("index", ir.Conditional{
		Condition: ir.Binary{Operator: ir.Less, Left: builder.read(integer), Right: zero},
		WhenTrue: ir.MathCall{
			Function: "max",
			Arguments: []ir.Expression{
				ir.Binary{Operator: ir.Add, Left: builder.read(length), Right: builder.read(integer)},
				zero,
			},
		},
		WhenNot: ir.MathCall{Function: "min", Arguments: []ir.Expression{builder.read(integer), builder.read(length)}},
	})
	count := builder.declare("item_count", ir.Length{Array: items})
	position := builder.declare("position", zero)
	removed := builder.local("removed", ir.Array)
	removal := ir.Declare{Local: removed, Value: ir.ArraySplice{
		Array:   target,
		Start:   builder.read(index),
		Count:   builder.read(builder.parameters[2]),
		Element: element,
		Site:    lowering.writeSite(receiver),
	}}
	item := ir.Expression(ir.ArrayIndex{Array: items, Index: builder.read(position), Element: element})
	if item.Type().IsMaybe() && item.Type() != element {
		item = ir.Unwrap{Value: item}
	}
	at := ir.Binary{Operator: ir.Add, Left: builder.read(index), Right: builder.read(position)}
	insert := ir.Evaluate{Value: ir.ArraySplice{
		Array:   target,
		Start:   at,
		Count:   zero,
		Items:   []ir.Expression{item},
		Element: element,
		Site:    lowering.writeSite(receiver),
	}}
	insertion := ir.Loop{
		Condition: ir.Binary{Operator: ir.Less, Left: builder.read(position), Right: builder.read(count)},
		Body:      []ir.Statement{insert},
		Update: []ir.Statement{
			ir.Assign{Local: position, Value: ir.Binary{Operator: ir.Add, Left: builder.read(position), Right: one}},
		},
	}
	builder.body = append(builder.body, removal, insertion)
	return builder.finish("array_splice_arguments", builder.read(removed)), true, nil
}
