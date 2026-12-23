package lower

import (
	"fmt"
	"math"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// arrayMethod lowers array.push(value) and array.join(separator).
func (lowering *lowering) arrayMethod(node *ast.Node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	if name == "splice" && arraySpliceSpreads(node.AsCallExpression().Arguments.Nodes) {
		return lowering.arraySpliceArguments(node, receiver, node.AsCallExpression().Arguments.Nodes)
	}
	return lowering.arrayMethodArguments(node, receiver, name, node.AsCallExpression().Arguments.Nodes)
}

func (lowering *lowering) arrayMethodArguments(
	node *ast.Node,
	receiver *ast.Node,
	name string,
	written []*ast.Node,
) (ir.Expression, bool, error) {
	if created := ast.SkipParentheses(receiver); name == "fill" &&
		created.Kind == ast.KindNewExpression &&
		lowering.isLibraryGlobal(created.AsNewExpression().Expression, "Array") {
		return lowering.newArrayFilled(node, created)
	}
	readUnknown := name == "map" || name == "every" || name == "forEach"
	element, arrayElementTypeError := lowering.arrayElementType(receiver, readUnknown)
	if arrayElementTypeError != nil {
		return nil, true, arrayElementTypeError
	}
	array, expressionError := lowering.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	if name == "sort" {
		return lowering.arraySort(node, array, element)
	}
	if name == "map" {
		arguments := written
		if len(arguments) != 1 {
			return nil, true, lowering.notYet(node, "map with other than one callback")
		}
		callback, known, callbackError := lowering.libraryMapCallback(arguments[0], receiver, element)
		if !known {
			callback, callbackError = lowering.expression(arguments[0])
		}
		if callbackError != nil {
			return nil, true, callbackError
		}
		if callback.Type() != ir.Closure {
			return nil, true, lowering.notYet(arguments[0], "map with a callback that isn't a function")
		}
		result, elementTypeError := lowering.elementType(node)
		if elementTypeError != nil {
			return nil, true, elementTypeError
		}
		callbackType := int(lowering.concrete(lowering.checker.GetTypeAtLocation(arguments[0])).Id())
		if !known {
			var adaptArrayCallbackError error
			callback, callbackType, adaptArrayCallbackError = lowering.adaptArrayCallback(
				arguments[0],
				callback,
				[]ir.Type{element, ir.Number, ir.Array},
			)
			if adaptArrayCallbackError != nil {
				return nil, true, adaptArrayCallbackError
			}
		}
		check, viewArrayElementCheckError := lowering.viewArrayElementCheck(node, receiver)
		if viewArrayElementCheckError == nil && check == nil {
			lowering.recordViewArrayUse(node, array, "map")
		}
		return ir.ArrayMap{
			Array:        array,
			Callback:     callback,
			Element:      element,
			Result:       result,
			CallbackType: callbackType,
			ElementCheck: check,
		}, true, viewArrayElementCheckError
	}
	if _, isVisit := visits[name]; isVisit {
		return lowering.arrayVisit(node, array, element, name)
	}
	if name == "reduce" {
		return lowering.arrayReduce(node, array, element)
	}
	if name == "concat" && element == ir.Array {
		// TypeScript says grid.concat(row) appends row as one element; JavaScript spreads any array it's
		// given, so the types and the program would disagree.
		return nil, true, lowering.notYet(node, "concat on an array of arrays")
	}
	arguments := []ir.Expression{}
	for _, argument := range written {
		lowered, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		arguments = append(arguments, lowered)
	}
	if name == "slice" {
		// An absent bound is the start's 0 or the end's length, which +Infinity clamps to (array.c's
		// adamic_array_slice), as string slice reads one (library_string.go). A bound held as maybe a number is
		// evaluated once, in its place, and only a missing one takes its default.
		for index, argument := range arguments {
			fallback := ir.NumberConstant{Value: 0}
			if index == 1 {
				fallback.Value = math.Inf(1)
			}
			if _, absent := argument.(ir.Undefined); absent {
				arguments[index] = fallback
			} else if argument.Type() == ir.MaybeNumber {
				arguments[index] = ir.Coalesce{Value: argument, Fallback: fallback, Of: ir.Number}
			}
		}
		for _, argument := range arguments {
			if argument.Type() != ir.Number {
				return nil, true, lowering.notYet(node, "slice with an index that isn't a number")
			}
		}
		if len(arguments) > 2 {
			return nil, true, lowering.notYet(node, "slice with more than two arguments")
		}
		lowering.recordViewArrayUse(node, array, "slice")
		return ir.ArraySlice{Array: array, Arguments: arguments, Element: element}, true, nil
	}
	if name == "push" {
		if len(arguments) != 1 {
			return nil, true, lowering.notYet(node, "push with other than one value")
		}
		return ir.ArrayPush{
			Array:   array,
			Value:   fit(arguments[0], element),
			Element: element,
			Site:    lowering.writeSite(receiver),
		}, true, nil
	}
	switch name {
	case "includes", "indexOf":
		if element == ir.Union {
			return nil, true, lowering.notYet(node, "searching boxed union array elements")
		}
		if len(arguments) != 1 {
			return nil, true, lowering.notYet(node, name+" with a starting index")
		}
		if arguments[0] = fit(arguments[0], element); arguments[0].Type() != element {
			return nil, true, lowering.notYet(node, name+" with a value of another type than the elements")
		}
		return ir.ArraySearch{
			Array:    array,
			Value:    arguments[0],
			Element:  element,
			Includes: name == "includes",
		}, true, nil
	case "at":
		if len(arguments) != 1 || arguments[0].Type() != ir.Number {
			return nil, true, lowering.notYet(node, "at with other than one number")
		}
		read, viewArrayIndexError := lowering.viewArrayIndex(
			node,
			receiver,
			ir.ArrayIndex{Array: array, Index: arguments[0], Element: element, Relative: true},
		)
		return read, true, viewArrayIndexError
	case "reverse":
		return ir.ArrayReverse{Array: array}, true, nil
	case "fill":
		if len(arguments) > 0 {
			arguments[0] = fit(arguments[0], element)
		}
		if len(arguments) == 0 || len(arguments) > 3 || arguments[0].Type() != element {
			return nil, true, lowering.notYet(node, "fill with other than a value of the elements' type")
		}
		fill := ir.ArrayFill{Array: array, Value: arguments[0], Element: element, Site: lowering.writeSite(receiver)}
		for index, bound := range arguments[1:] {
			if bound.Type() != ir.Number {
				return nil, true, lowering.notYet(node, "fill with a bound that isn't a number")
			}
			if index == 0 {
				fill.Start = bound
			} else {
				fill.End = bound
			}
		}
		return fill, true, nil
	case "splice":
		if len(arguments) == 0 ||
			arguments[0].Type() != ir.Number ||
			(len(arguments) > 1 && arguments[1].Type() != ir.Number) {
			return nil, true, lowering.notYet(node, "splice without a start and a count that are numbers")
		}
		splice := ir.ArraySplice{
			Array:   array,
			Start:   arguments[0],
			Element: element,
			Site:    lowering.writeSite(receiver),
		}
		if len(arguments) > 1 {
			splice.Count = arguments[1]
			for _, item := range arguments[2:] {
				if item = fit(item, element); item.Type() != element {
					return nil, true, lowering.notYet(
						node,
						"splice inserting a value of another type than the elements",
					)
				}
				splice.Items = append(splice.Items, item)
			}
		}
		return splice, true, nil
	case "concat":
		for index, argument := range arguments {
			if argument.Type() != ir.Array {
				return nil, true, lowering.notYet(
					node,
					"concat with a value that isn't an array (JavaScript appends it)",
				)
			}
			if other, elementTypeError := lowering.elementType(
				written[index],
			); elementTypeError != nil || other != element {
				return nil, true, lowering.notYet(node, "concat of arrays of different elements")
			}
		}
		for _, argument := range arguments {
			lowering.recordViewArrayUse(node, argument, "concat")
		}
		return ir.ArrayConcat{Array: array, Others: arguments, Element: element}, true, nil
	}
	if element != ir.Number && element != ir.Boolean && element != ir.String && element != ir.MaybeNumber {
		// JavaScript writes an object as "[object Object]", a function as its source, and an array as
		// its own join, flattened; 0.1 has no use for any of that.
		return nil, true, lowering.notYet(node, "join on an array of objects, arrays, maps or functions")
	}
	separator := ir.Expression(ir.StringConstant{Index: lowering.constant(",")})
	if len(arguments) == 1 {
		arguments[0] = lowering.orDefault(written[0], arguments[0], ",")
		if arguments[0].Type() != ir.String {
			return nil, true, lowering.notYet(node, "join with a separator that isn't a string")
		}
		separator = arguments[0]
	} else if len(arguments) > 1 {
		return nil, true, lowering.notYet(node, "join with more than one argument")
	}
	return ir.ArrayJoin{Array: array, Separator: separator, Element: element}, true, nil
}

// newArrayFilled lowers new Array(length).fill(value). new Array(length) alone is an array of holes,
// which 0.1 can't hold, so it lowers only filled, and filled whole.
func (lowering *lowering) newArrayFilled(node *ast.Node, created *ast.Node) (ir.Expression, bool, error) {
	element, elementTypeError := lowering.elementType(node)
	if elementTypeError != nil {
		return nil, true, elementTypeError
	}
	constructed := created.AsNewExpression().Arguments
	filled := node.AsCallExpression().Arguments.Nodes
	if constructed == nil || len(constructed.Nodes) != 1 || len(filled) != 1 {
		return nil, true, lowering.notYet(
			node,
			"new Array filled with other than one length and one value (a part left unfilled is a hole)",
		)
	}
	length, expressionError := lowering.expression(constructed.Nodes[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	value, expressionError := lowering.expression(filled[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	if value = fit(value, element); length.Type() != ir.Number || value.Type() != element {
		return nil, true, lowering.notYet(
			node,
			"new Array(length).fill(value) with a length that isn't a number or a value of another type",
		)
	}
	return ir.ArrayFill{Length: length, Value: value, Element: element}, true, nil
}

// arrayVisit lowers forEach, filter, some, every, find, findIndex, findLast and findLastIndex.
// All but forEach decide by what the callback returns, which 0.1 requires to be a boolean:
// JavaScript would take any value's truthiness there, and 0.1 has none.
func (lowering *lowering) arrayVisit(
	node *ast.Node,
	array ir.Expression,
	element ir.Type,
	name string,
) (ir.Expression, bool, error) {
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) != 1 {
		return nil, true, lowering.notYet(node, name+" with other than one callback")
	}
	callback, expressionError := lowering.expression(arguments[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	if callback.Type() != ir.Closure {
		return nil, true, lowering.notYet(arguments[0], name+" with a callback that isn't a function")
	}
	signatures := lowering.checker.GetSignaturesOfType(
		lowering.checker.GetTypeAtLocation(arguments[0]),
		checker.SignatureKindCall,
	)
	if len(signatures) != 1 {
		return nil, true, lowering.notYet(arguments[0], name+" with an overloaded callback")
	}
	claim := predicateOfSignature(lowering.checker, signatures[0])
	if claim != nil && claim.Type() != nil {
		// A predicate changes the receiver's flow type, never its stored elements.
		// Optional numbers and references keep their storage; boxed unions cannot become S[].
		if name == "every" && element == ir.Union {
			target, known := lowering.kept(lowering.concrete(claim.Type()))
			if known && target != element {
				return nil, true, &Refused{
					Where: lowering.program.Where(node),
					What:  "array element narrowing across a union layout is not yet sound",
					Fix:   "read the elements through the union type, or copy them into a new S[]",
				}
			}
		}
		if name == "filter" && element == ir.Union {
			target, known := lowering.kept(lowering.concrete(claim.Type()))
			if known && target != element {
				return nil, true, lowering.notYet(
					node,
					"filter predicate element representation conversion from boxed union to "+
						typeName(target)+
						"; use a loop with an explicit narrowed copy",
				)
			}
		}
		// An undefined result already fits packed optional-number storage.
		// Heap-backed and boxed sources cannot be reused as that result slot.
		if (name == "find" || name == "findLast") &&
			!(element == ir.MaybeNumber && claim.Type().Flags()&checker.TypeFlagsUndefined != 0) {
			result, typeOfError := lowering.typeOf(node)
			if typeOfError != nil || result != ir.Maybe(element) {
				return nil, true, lowering.notYet(node, name+
					" predicate result representation conversion from "+
					typeName(ir.Maybe(element))+
					" to "+
					lowering.checker.TypeToString(lowering.checker.GetTypeAtLocation(node))+
					"; use a loop with an explicit narrowed result")
			}
		}
	}
	var returns ir.Type
	if result := lowering.checker.GetReturnTypeOfSignature(signatures[0]); result.Flags()&checker.TypeFlagsVoid == 0 {
		var isKnown bool
		if returns, isKnown = lowering.representation(result); !isKnown {
			return nil, true, lowering.notYet(
				arguments[0],
				name+" with a callback returning "+lowering.checker.TypeToString(result),
			)
		}
	}
	if name != "forEach" && returns != ir.Boolean {
		return nil, true, &Refused{
			Where: lowering.program.Where(arguments[0]),
			What:  "a " + name + " callback that doesn't return a boolean",
			Fix:   "return a comparison, like word.length > 0: 0.1 has no truthiness",
		}
	}
	contract, _, arraySearchContractError := lowering.arraySearchContract(
		node,
		signatures[0],
		ir.ArrayVisit{Method: name, Array: array, Callback: callback, Element: element, Returns: returns},
	)
	if arraySearchContractError != nil {
		return nil, true, arraySearchContractError
	}
	visit, isVisit := contract.(ir.ArrayVisit)
	if !isVisit {
		// Invariant: arraySearchContract hands back the ir.ArrayVisit it was given on every road that returns
		// no error.
		panic(fmt.Sprintf("lower: arraySearchContract gave back %T for an ir.ArrayVisit", contract))
	}
	first := element
	if visit.SearchFirst != 0 {
		first = visit.SearchFirst
	}
	callback, callbackType, adaptArrayCallbackError := lowering.adaptArrayCallback(
		arguments[0],
		callback,
		[]ir.Type{first, ir.Number, ir.Array},
	)
	if adaptArrayCallbackError != nil {
		return nil, true, adaptArrayCallbackError
	}
	visit.Callback, visit.CallbackType = callback, callbackType
	var viewArrayElementCheckError error
	// The receiver as the dispatch found it, past parentheses: (xs.forEach)(f) is xs.forEach(f).
	visit.ElementCheck, viewArrayElementCheckError = lowering.viewArrayElementCheck(
		node,
		ast.SkipParentheses(node.AsCallExpression().Expression).AsPropertyAccessExpression().Expression,
	)
	if viewArrayElementCheckError == nil && visit.ElementCheck == nil {
		lowering.recordViewArrayUse(node, array, name)
	}
	if viewArrayElementCheckError != nil {
		return nil, true, viewArrayElementCheckError
	}
	return visit, true, nil
}

// arrayReduce lowers array.reduce(callback, initial). 0.1 requires the initial value (Adamic.md):
// without one, an empty array throws and a one-element array returns it without a call.
func (lowering *lowering) arrayReduce(
	node *ast.Node,
	array ir.Expression,
	element ir.Type,
) (ir.Expression, bool, error) {
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) == 1 {
		return nil, true, &Refused{
			Where: lowering.program.Where(node),
			What:  "reduce without an initial value",
			Fix:   "pass one, like reduce((sum, value) => sum + value, 0): without it, an empty array throws",
		}
	}
	if len(arguments) != 2 {
		return nil, true, lowering.notYet(node, "reduce with other than a callback and an initial value")
	}
	callback, expressionError := lowering.expression(arguments[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	if callback.Type() != ir.Closure {
		return nil, true, lowering.notYet(arguments[0], "reduce with a callback that isn't a function")
	}
	initial, expressionError := lowering.expression(arguments[1])
	if expressionError != nil {
		return nil, true, expressionError
	}
	result, typeOfError := lowering.typeOf(node)
	if typeOfError != nil {
		return nil, true, typeOfError
	}
	initial = fit(initial, result)
	if result != initial.Type() || slotless(result) {
		return nil, true, lowering.notYet(
			node,
			"reduce to a "+lowering.checker.TypeToString(lowering.checker.GetTypeAtLocation(node)),
		)
	}
	callback, callbackType, adaptArrayCallbackError := lowering.adaptArrayCallback(
		arguments[0],
		callback,
		[]ir.Type{result, element, ir.Number, ir.Array},
	)
	if adaptArrayCallbackError != nil {
		return nil, true, adaptArrayCallbackError
	}
	// The receiver as the dispatch found it, past parentheses: (xs.reduce)(f, 0) is xs.reduce(f, 0).
	receiver := ast.SkipParentheses(node.AsCallExpression().Expression).AsPropertyAccessExpression().Expression
	check, viewArrayElementCheckError := lowering.viewArrayElementCheck(node, receiver)
	if viewArrayElementCheckError == nil && check == nil {
		lowering.recordViewArrayUse(node, array, "reduce")
	}
	// What the callback is handed, for graphFlows to judge when its targets are Unknown: Initial as the
	// accumulator, the reduce's own type, and the array (#x490w4a).
	initialTypeId := lowering.argumentTypeId(arguments[1], lowering.checker.GetTypeAtLocation(node))
	arrayTypeId := lowering.argumentTypeId(receiver)
	return ir.ArrayReduce{
		Array:         array,
		Callback:      callback,
		Initial:       initial,
		Element:       element,
		Result:        result,
		CallbackType:  callbackType,
		ElementCheck:  check,
		InitialTypeId: initialTypeId,
		ArrayTypeId:   arrayTypeId,
	}, true, viewArrayElementCheckError
}

// mapTypes is a Map's key and value representations. 0.1's maps have string or number keys.
func (lowering *lowering) mapTypes(node *ast.Node) (ir.Type, ir.Type, error) {
	arguments := lowering.typeArguments(lowering.intrinsicReceiverType(node))
	if len(arguments) != 2 {
		return 0, 0, lowering.notYet(node, "a Map whose key and value types aren't known")
	}
	key, keyKnown := lowering.representation(arguments[0])
	value, valueKnown := lowering.kept(arguments[1])
	// never has no inhabitant to store. Empty maps can still be observed through
	// size or a readonly wider view; an unused object slot supplies storage only.
	if arguments[0].Flags()&checker.TypeFlagsNever != 0 {
		key, keyKnown = ir.Object, true
	}
	if arguments[1].Flags()&checker.TypeFlagsNever != 0 {
		value, valueKnown = ir.Object, true
	}
	if !keyKnown || !lowering.mapKeyableType(arguments[0], key) {
		return 0, 0, lowering.notYet(
			node,
			"a Map whose keys aren't strings, numbers, booleans, objects, arrays, maps or functions",
		)
	}
	// number | undefined is held in a value's one slot packed (native/slots.go).
	// Box mixed unions, including null and undefined, in the existing Union slot.
	// Reference arms use ordinary Map ownership. Keep erased and Weak arms
	// outside the nullable extension, since a Union cannot hold a weak slot.
	boxed := value == ir.Union && arguments[1].Flags()&(checker.TypeFlagsUnknown|checker.TypeFlagsNonPrimitive) == 0
	if boxed && lowering.includesNull(arguments[1]) {
		weak, _ := lowering.keepsWeak(arguments[1])
		boxed = !weak && !dynamicObjectType(arguments[1])
	}
	if !valueKnown || (slotless(value) && !boxed) {
		return 0, 0, lowering.notYet(node, "a Map of "+lowering.checker.TypeToString(arguments[1]))
	}
	return key, value, nil
}

// newExpression lowers new Map(), and new Map([[key, value], ...]) with its pairs written out, which
// is what the array of pairs means.
func (lowering *lowering) newExpression(node *ast.Node) (ir.Expression, error) {
	lowering.inspectorRecordBuiltUse(node)
	if value, found, nodeFileSystemFileDateError := lowering.nodeFileSystemFileDate(node); found {
		return value, nodeFileSystemFileDateError
	}
	if value, handled, foreignNewError := lowering.foreignNew(node); handled {
		return value, foreignNewError
	}
	if lowering.isLibraryGlobal(node.AsNewExpression().Expression, "RegExp") {
		return lowering.regexConstant(node)
	}
	if lowering.isIntlCollator(node.AsNewExpression().Expression) {
		return lowering.intlCollatorNew(node)
	}
	created := node.AsNewExpression()
	if declaration, isClass := lowering.classes[lowering.symbol(ast.SkipParentheses(created.Expression))]; isClass {
		return lowering.construct(node, declaration)
	}
	if lowering.isLibraryGlobal(created.Expression, "Set") {
		return lowering.newSet(node)
	}
	if lowering.isLibraryGlobal(created.Expression, "WeakSet") ||
		lowering.isLibraryGlobal(created.Expression, "WeakMap") {
		return lowering.newWeakCollection(node)
	}
	if lowering.errorClass(node) != "" {
		return lowering.newError(node)
	}
	if !lowering.isLibraryGlobal(created.Expression, "Map") {
		if value, handled, newClassValueError := lowering.newClassValue(node); handled {
			return value, newClassValueError
		}
		return nil, lowering.notYet(node, "new "+describe(created.Expression))
	}
	key, value, mapTypesError := lowering.mapTypes(node)
	if mapTypesError != nil {
		return nil, mapTypesError
	}
	lowered := ir.MapNew{Key: key, Value: value}
	if created.Arguments == nil || len(created.Arguments.Nodes) == 0 {
		return lowered, nil
	}
	if len(created.Arguments.Nodes) != 1 {
		return nil, lowering.notYet(node, "new Map with more than one argument")
	}
	pairs := ast.SkipParentheses(created.Arguments.Nodes[0])
	if lowering.libraryEmptyCollectionArgument(pairs) {
		return lowered, nil
	}
	if !writtenOut(pairs) {
		// Pairs from anywhere else: an array of them, another Map, its entries() (lowering_collections.go).
		return lowering.newMapFrom(node, pairs, key, value)
	}
	for _, pair := range pairs.AsArrayLiteralExpression().Elements.Nodes {
		pair = ast.SkipParentheses(pair)
		if pair.Kind != ast.KindArrayLiteralExpression || len(pair.AsArrayLiteralExpression().Elements.Nodes) != 2 {
			return nil, lowering.notYet(pair, "a Map entry that isn't [key, value] written out")
		}
		elements := pair.AsArrayLiteralExpression().Elements.Nodes
		entryKey, expressionError := lowering.expression(elements[0])
		if expressionError != nil {
			return nil, expressionError
		}
		entryValue, expressionError := lowering.expression(elements[1])
		if expressionError != nil {
			return nil, expressionError
		}
		// A number, or undefined, where number | undefined goes is made that pair.
		entryKey = fit(entryKey, key)
		entryValue = lowering.fitMapValue(elements[1], entryValue, value)
		if entryKey.Type() != key || entryValue.Type() != value {
			return nil, lowering.notYet(pair, "a Map entry whose key or value is of another type than the Map's")
		}
		lowered.Entries = append(lowered.Entries, [2]ir.Expression{entryKey, entryValue})
	}
	return lowered, nil
}

// fitMapValue preserves null when a legacy nullable reference enters a boxed Map slot.
func (lowering *lowering) fitMapValue(node *ast.Node, value ir.Expression, to ir.Type) ir.Expression {
	if _, literalNull := value.(ir.Null); !literalNull &&
		to == ir.Union &&
		value != nil &&
		value.Type() != ir.Union &&
		value.Type().IsReference() {
		proven := lowering.concrete(lowering.checker.GetTypeAtLocation(node))
		if lowering.includesNull(proven) && !lowering.includesUndefined(proven) {
			return lowering.boxNullableReference(value)
		}
	}
	return fit(value, to)
}

// mapMethod lowers map.get, set, has and delete.
func (lowering *lowering) mapMethod(node *ast.Node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	key, value, mapTypesError := lowering.mapTypes(receiver)
	if mapTypesError != nil {
		return nil, true, mapTypesError
	}
	object, expressionError := lowering.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	written := node.AsCallExpression().Arguments.Nodes
	arguments := []ir.Expression{}
	for _, argument := range written {
		lowered, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		arguments = append(arguments, lowered)
	}
	if len(arguments) > 0 {
		arguments[0] = fit(arguments[0], key)
	}
	want := 1
	if name == "set" {
		want = 2
	}
	if name == "set" && len(arguments) == 2 {
		arguments[1] = lowering.fitMapValue(written[1], arguments[1], value)
	}
	if len(arguments) != want || arguments[0].Type() != key || (name == "set" && arguments[1].Type() != value) {
		return nil, true, lowering.notYet(node, "map."+name+" with arguments of other types")
	}
	switch name {
	case "get":
		return ir.MapGet{Map: object, Key: arguments[0], KeyType: key, ValueType: value}, true, nil
	case "set":
		return ir.MapSet{
			Map:       object,
			Key:       arguments[0],
			Value:     arguments[1],
			KeyType:   key,
			ValueType: value,
			Site:      lowering.writeSite(receiver),
		}, true, nil
	case "has":
		return ir.MapHas{Map: object, Key: arguments[0], KeyType: key}, true, nil
	}
	return ir.MapDelete{Map: object, Key: arguments[0], KeyType: key}, true, nil
}

// stringMethod lowers string.trim() and string.charCodeAt(index).
func (lowering *lowering) stringMethod(node *ast.Node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	value, expressionError := lowering.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	arguments := node.AsCallExpression().Arguments.Nodes
	if name == "trim" {
		if len(arguments) != 0 {
			return nil, true, lowering.notYet(node, "trim with arguments")
		}
		return ir.Trim{Value: value}, true, nil
	}
	index := ir.Expression(ir.NumberConstant{Value: 0})
	if len(arguments) > 1 {
		return nil, true, lowering.notYet(node, "charCodeAt with more than one argument")
	}
	if len(arguments) == 1 {
		if index, expressionError = lowering.expression(arguments[0]); expressionError != nil {
			return nil, true, expressionError
		}
		if index.Type() != ir.Number {
			return nil, true, lowering.notYet(node, "charCodeAt with an index that isn't a number")
		}
	}
	return ir.CharacterCodeAt{Value: value, Index: index}, true, nil
}

// shorthand lowers the value of { value }. The name there is the field's, and asked for its symbol
// the checker gives the field; the variable it reads is a separate question.
//
// It reads the name as a local and never passes value, so a relation rule 3300 let cross as a view at the
// name (lowering_relation_views.go) would cross here raw. It refuses in that rule's words instead, on every
// lowering, so no other lowering's view of the same name can stand for this one (Compiler's gate on
// #0b9xqhh, relation_views.mutants.md).
func (lowering *lowering) shorthand(property *ast.Node) (ir.Expression, error) {
	if entry, recorded := lowering.relationViews[property.Name()]; recorded {
		return nil, lowering.optionalWideningRefusal(entry.refused, &entry.hidden)
	}
	if value, known, nodeProcessValueError := lowering.nodeProcessValue(property.Name()); known {
		return value, nodeProcessValueError
	}
	if value, known, nodeTimerValueError := lowering.nodeTimerValue(property.Name()); known {
		return value, nodeTimerValueError
	}
	symbol := lowering.checker.GetShorthandAssignmentValueSymbol(property)
	if symbol != nil && symbol.Flags()&ast.SymbolFlagsAlias != 0 {
		symbol = lowering.checker.GetAliasedSymbol(symbol)
	}
	if symbol != nil {
		symbol = lowering.checker.GetExportSymbolOfSymbol(symbol)
	}
	// A nested declaration's value goes the way its name written alone goes: a nested generator, a
	// generic function or an overload set stops (#z5d0jye), and a read from another function takes
	// the group's canonical closure.
	if value, handled, nestedReferenceOfError := lowering.nestedReferenceOf(property, symbol); handled {
		return value, nestedReferenceOfError
	}
	local, isLocal := lowering.locals[symbol]
	if !isLocal {
		if target, isFunction := lowering.functions[symbol]; isFunction {
			if signatureTrapError := lowering.signatureTrap(property, symbol); signatureTrapError != nil {
				return nil, signatureTrapError
			}
			return lowering.functionValue(property, target)
		}
		return nil, lowering.notYet(property, "reading "+property.Name().Text())
	}
	lowering.touch(local)
	if lowering.unsetLets[local] {
		return lowering.localRead(property.Name(), local)
	}
	of := lowering.result.Locals[local].Type
	if censusFieldSlotless(of) {
		return nil, lowering.notYet(property, "a field from a "+typeName(of)+" variable")
	}
	read := ir.Read{Local: local, Of: of, Checked: lowering.checked(local)}
	if identity := lowering.enumNeverIdentity(property.Name(), map[*ast.Node]bool{}); identity != nil {
		if enumNeverReadGapError := lowering.enumNeverReadGap(property.Name()); enumNeverReadGapError != nil {
			return nil, enumNeverReadGapError
		}
		return lowering.enumNeverCheck(property.Name(), read, identity), nil
	}
	making, neverReadError := lowering.neverRead(property.Name())
	if neverReadError != nil {
		return nil, neverReadError
	}
	if making != nil {
		return lowering.neverReadTrap(property.Name(), read, making), nil
	}
	return lowering.nullableObjectBoundary(property.Name(), read), nil
}

func (lowering *lowering) stringCall(node *ast.Node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	shape := stringMethods[name]
	value, expressionError := lowering.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	written := node.AsCallExpression().Arguments.Nodes
	if name == "slice" || name == "lastIndexOf" {
		return lowering.libraryStringMethod(node, value, name, written)
	}
	if len(written) > len(shape.arguments) || len(written) < len(shape.arguments)-shape.optional {
		return nil, true, lowering.notYet(node, name+" with these arguments")
	}
	arguments := []ir.Expression{}
	for index, argument := range written {
		lowered, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if fallback, isOptional := optionalStrings[name][index]; isOptional {
			lowered = lowering.orDefault(argument, lowered, fallback)
		}
		if lowered.Type() != shape.arguments[index] {
			return nil, true, lowering.notYet(argument, "a "+typeName(lowered.Type())+" argument to "+name)
		}
		arguments = append(arguments, lowered)
	}
	// JavaScript's defaults: codePointAt() is position 0, and padStart's fill is a space. slice's end
	// stays missing, which is different from any number, so the emitter is told how many were given.
	switch {
	case name == "codePointAt" && len(arguments) == 0:
		arguments = append(arguments, ir.NumberConstant{Value: 0})
	case (name == "padStart" || name == "padEnd") && len(arguments) == 1:
		arguments = append(arguments, ir.StringConstant{Index: lowering.constant(" ")})
	case name == "normalize" && len(arguments) == 0:
		arguments = append(arguments, ir.StringConstant{Index: lowering.constant("NFC")})
	}
	return ir.StringCall{Method: name, Value: value, Arguments: arguments}, true, nil
}

// arraySort lowers array.sort(comparator). 0.1 requires the comparator (the default sorts numbers as
// strings), and stage 0 takes one of the module's functions by name.
func (lowering *lowering) arraySort(node *ast.Node, array ir.Expression, element ir.Type) (ir.Expression, bool, error) {
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) == 0 {
		return nil, true, &Refused{
			Where: lowering.program.Where(node),
			What:  "sort without a comparator",
			Fix:   "pass one: the default compares numbers as strings, so [10, 9, 1].sort() is [1, 10, 9]",
		}
	}
	// The comparator is handed elements no read checks, so a keyed receiver stops (road B,
	// overloadGuardedEscape). toSorted's comparator comes here too.
	if callee := ast.SkipParentheses(
		node.AsCallExpression().Expression,
	); callee.Kind == ast.KindPropertyAccessExpression {
		if overloadGuardedEscapeError := lowering.overloadGuardedEscape(
			node,
			callee.AsPropertyAccessExpression().Expression,
			"a comparator",
		); overloadGuardedEscapeError != nil {
			return nil, true, overloadGuardedEscapeError
		}
	}
	comparator := ast.SkipParentheses(arguments[0])
	function, isFunction := lowering.functions[lowering.symbol(comparator)]
	if signatureTrapError := lowering.signatureTrap(
		comparator,
		lowering.symbol(comparator),
	); ast.IsIdentifier(comparator) && isFunction && signatureTrapError != nil {
		return nil, true, signatureTrapError
	}
	if !ast.IsIdentifier(comparator) || !isFunction {
		// A function value: an arrow, or a variable holding one.
		callback, expressionError := lowering.expression(comparator)
		if expressionError != nil {
			return nil, true, expressionError
		}
		proven := lowering.checker.GetTypeAtLocation(comparator)
		optional := false
		// Only a written array.sort, never the builtin toSorted, whose comparator rules are its own (library_array.go).
		callee := ast.SkipParentheses(node.AsCallExpression().Expression)
		sorting := ast.IsPropertyAccessExpression(callee) && callee.AsPropertyAccessExpression().Name().Text() == "sort"
		if sorting && proven.Flags()&checker.TypeFlagsUnion != 0 && len(proven.Types()) == 2 {
			undefined, _, present, plain := lowering.plainNullish(proven)
			if plain && undefined && len(present) == 1 {
				proven, optional = present[0], true
			}
		}
		signatures := lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall)
		if callback.Type() != ir.Closure || len(signatures) != 1 {
			return nil, true, lowering.notYet(comparator, "a comparator that isn't a function")
		}
		if returns, _ := lowering.representation(
			lowering.checker.GetReturnTypeOfSignature(signatures[0]),
		); returns != ir.Number {
			return nil, true, lowering.notYet(comparator, "a comparator that doesn't return a number")
		}
		// sorted is the array the sort reads: the receiver, or the local an optional comparator's stop saves it in.
		sorted := array
		var body []ir.Statement
		if optional {
			// Keep receiver evaluation before the comparator, even on the stop path.
			receiver := lowering.libraryLocal(lowering.functionIndex, "sort_receiver", ir.Array)
			read := lowering.libraryLocal(lowering.functionIndex, "sort_comparator", ir.Closure)
			body = []ir.Statement{
				ir.Declare{Local: receiver.Local, Value: array},
				ir.Declare{Local: read.Local, Value: callback},
				ir.If{Condition: ir.IsUndefined{Value: read}, Then: []ir.Statement{
					ir.Panic{Message: ir.StringConstant{Index: lowering.constant(ir.SortWithoutComparatorStop)}},
				}},
			}
			sorted, callback = receiver, read
		}
		callback, callbackType, adaptArrayCallbackForTypeError := lowering.adaptArrayCallbackForType(
			comparator,
			callback,
			[]ir.Type{element, element},
			proven,
		)
		if adaptArrayCallbackForTypeError != nil {
			return nil, true, adaptArrayCallbackForTypeError
		}
		result := ir.ArraySort{Array: sorted, Callback: callback, Element: element, CallbackType: callbackType}
		if optional {
			return ir.Effects{Body: body, Result: result}, true, nil
		}
		return result, true, nil
	}
	// A comparator taken by name is its set as a value, never a call the checker resolved to one overload,
	// so an overload set with an unserved overload stops here in its whole set's words (#4czdn4q).
	if callbackOverloadSetStopError := lowering.callbackOverloadSetStop(
		comparator,
		lowering.symbol(comparator),
	); callbackOverloadSetStopError != nil {
		return nil, true, callbackOverloadSetStopError
	}
	// Taken by name it's never lowered as a value, so what it reads of an element is judged here.
	if slot := lowering.slotType(comparator); slot != nil {
		if stop := lowering.elementsHeldOtherwise(comparator, slot); stop != "" {
			return nil, true, lowering.notYet(comparator, stop)
		}
	}
	declared := lowering.result.Functions[function]
	if declared.Returns == ir.Number &&
		len(declared.Parameters) == 2 &&
		(lowering.result.Locals[declared.Parameters[0]].Type != element ||
			lowering.result.Locals[declared.Parameters[1]].Type != element) {
		callback, expressionError := lowering.expression(comparator)
		if expressionError != nil {
			return nil, true, expressionError
		}
		callback, callbackType, adaptArrayCallbackError := lowering.adaptArrayCallback(
			comparator,
			callback,
			[]ir.Type{element, element},
		)
		if adaptArrayCallbackError != nil {
			return nil, true, adaptArrayCallbackError
		}
		return ir.ArraySort{Array: array, Callback: callback, Element: element, CallbackType: callbackType}, true, nil
	}
	if declared.Returns != ir.Number ||
		len(declared.Parameters) != 2 ||
		lowering.result.Locals[declared.Parameters[0]].Type != element ||
		lowering.result.Locals[declared.Parameters[1]].Type != element {
		return nil, true, lowering.notYet(comparator, "a comparator that doesn't take two elements and return a number")
	}
	return ir.ArraySort{Array: array, Comparator: function, Element: element}, true, nil
}
