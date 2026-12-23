package lower

import (
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// forOf lowers for (const element of array).
func (lowering *lowering) forOf(node *ast.Node) ([]ir.Statement, error) {
	if statements, known, libraryArrayForOfError := lowering.libraryArrayForOf(node); known {
		return statements, libraryArrayForOfError
	}
	statement := node.AsForInOrOfStatement()
	if statement.AwaitModifier != nil {
		return nil, lowering.notYet(node, "for await")
	}
	// A call to a program's generator is stepped as the generator it is, whatever iterator type it
	// is declared to return (#qk8rztp, Compiler's risk 2).
	if function, isGenerator, generatorCalleeError := lowering.generatorCallee(
		statement.Expression,
	); generatorCalleeError != nil {
		return nil, generatorCalleeError
	} else if _, stored, isStored := lowering.storedGeneratorLocal(statement.Expression); isGenerator || isStored {
		if isStored {
			// A for-of over a stored generator's local, its one read (#qk8rztp S2c-4-1).
			function = stored
		}
		initializer := statement.Initializer
		if initializer.Kind != ast.KindVariableDeclarationList ||
			initializer.Flags&ast.NodeFlagsBlockScoped == 0 ||
			len(initializer.AsVariableDeclarationList().Declarations.Nodes) != 1 {
			return nil, lowering.generatorNotYet(
				initializer,
				"consumed by a for-of that doesn't declare one variable with const or let",
			)
		}
		return lowering.forOfGenerator(
			node,
			function,
			initializer.AsVariableDeclarationList().Declarations.Nodes[0].Name(),
		)
	}
	initializer := statement.Initializer
	// A field as the target, for (o.a of values), may be a frozen object's: a lowering of that write
	// must count ir.Program's FrozenWriteMayThrow and test the pending word after each one
	// (checkThrown), as writeProperty does (pinned by library_object_throws/stop_for_of_target.a, #c3bk0fp).
	if initializer.Kind != ast.KindVariableDeclarationList || initializer.Flags&ast.NodeFlagsBlockScoped == 0 {
		return nil, lowering.notYet(initializer, "a for...of that doesn't declare its variable with const or let")
	}
	declarations := initializer.AsVariableDeclarationList().Declarations.Nodes
	if len(declarations) != 1 {
		return nil, lowering.notYet(initializer, "a for...of declaring more than one variable")
	}
	name := declarations[0].Name()
	// An object pattern is admitted on the plain array road alone, where the element is held once per step and the
	// pattern destructures it as a declaration does (#rm22wzv); every other road still stops at it by this name.
	objectPattern := name.Kind == ast.KindObjectBindingPattern
	objectPatternStop := func() error { return lowering.notYet(initializer, "a for...of destructuring an object") }
	if plan, planIterationError := lowering.planIteration(statement.Expression); planIterationError != nil {
		return nil, planIterationError
	} else if plan != nil {
		if objectPattern {
			return nil, objectPatternStop()
		}
		return lowering.forOfUser(node, plan, name)
	}
	// map.entries(), map.keys() and map.values() are the map itself, iterated for that part.
	iterated, mapPart := statement.Expression, ""
	if call := ast.SkipParentheses(iterated); call.Kind == ast.KindCallExpression {
		if optionalCallError := lowering.optionalCall(call); optionalCallError != nil {
			return nil, optionalCallError
		}
	}
	if call := ast.SkipParentheses(
		iterated,
	); call.Kind == ast.KindCallExpression && len(call.AsCallExpression().Arguments.Nodes) == 0 {
		if callee := ast.SkipParentheses(
			call.AsCallExpression().Expression,
		); callee.Kind == ast.KindPropertyAccessExpression {
			receiver := callee.AsPropertyAccessExpression().Expression
			if receiverType, _ := lowering.representation(
				lowering.checker.GetTypeAtLocation(receiver),
			); receiverType == ir.Map {
				switch part := callee.Name().Text(); part {
				case "entries", "keys", "values":
					iterated, mapPart = receiver, part
				}
			}
		}
	}
	iterable, expressionError := lowering.expression(iterated)
	if expressionError != nil {
		return nil, expressionError
	}
	if element, iterator := lowering.libraryIteratorElement(iterated); iterator {
		if objectPattern {
			return nil, objectPatternStop()
		}
		return lowering.libraryForOfIterator(node, iterable, element, name)
	}
	if objectPattern && iterable.Type() != ir.Array {
		return nil, objectPatternStop()
	}
	var element ir.Type
	switch iterable.Type() {
	case ir.Array:
		var arrayElementTypeError error
		if element, arrayElementTypeError = lowering.arrayElementType(
			statement.Expression,
			ast.IsIdentifier(name),
		); arrayElementTypeError != nil {
			return nil, arrayElementTypeError
		}
	case ir.String:
		// A string's elements are its code points, each a string.
		element = ir.String
	case ir.Map:
		if ast.IsIdentifier(name) && (mapPart == "entries" || (mapPart == "" && !lowering.isSet(iterated))) {
			var key ir.Type
			var value ir.Type
			var typesError error
			if lowering.isSet(iterated) {
				key, typesError = lowering.setElement(iterated)
				value = key
			} else {
				key, value, typesError = lowering.mapTypes(iterated)
			}
			if typesError != nil {
				return nil, typesError
			}
			iterator := lowering.collectionIterator(
				iterated,
				iterated,
				iterable,
				"entries",
				key,
				value,
				lowering.isSet(iterated),
			)
			return lowering.libraryForOfIterator(node, iterator, ir.Object, name)
		}
		return lowering.forOfMap(node, iterable, iterated, mapPart, name)
	case ir.Object:
		if held, isView := lowering.iterableViewElement(iterated); isView {
			// One kind is listed for a view today, a collection's library iterator, so there is no
			// dispatch and no default arm (Lower's condition 5 on #qk8rztp comes with a second kind):
			// the view runs that iterator's own loop, and checkIterableViews proves, once every call
			// is lowered, that nothing else reaches it.
			lowering.iterableViews = append(
				lowering.iterableViews,
				iterableView{where: iterated, iterated: iterable, held: held},
			)
			view := len(lowering.iterableViews) - 1
			statements, libraryForOfIteratorError := lowering.libraryForOfIterator(node, iterable, held.element, name)
			return lowering.viewLoop(view, statements, libraryForOfIteratorError)
		}
		if !lowering.isLibraryType(
			lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(iterated)),
			"RegExpStringIterator",
		) {
			return nil, lowering.notYet(iterated, "for...of over an object")
		}
		element = ir.Array
	case ir.Union:
		held, isView := lowering.iterableViewElement(iterated)
		if !isView {
			return nil, lowering.notYet(statement.Expression, "for...of over a "+typeName(iterable.Type()))
		}
		// Iterable<string> is held as a union, since a string fits it too. The same proof admits it
		// (Lower's ruling on #qk8rztp), and the loop reads the slot as the iterator through the checked
		// unbox, whose tag test stops the program if the proof is ever wrong. A string origin is a second
		// kind, unproven until a dispatch exists.
		lowering.iterableViews = append(
			lowering.iterableViews,
			iterableView{where: iterated, iterated: iterable, held: held},
		)
		view := len(lowering.iterableViews) - 1
		unboxed := ir.Narrow{
			Value:   iterable,
			To:      ir.Object,
			Checked: true,
			Message: "a view over an iterable held something other than a collection's iterator at " +
				lowering.program.Where(iterated),
		}
		statements, libraryForOfIteratorError := lowering.libraryForOfIterator(node, unboxed, held.element, name)
		return lowering.viewLoop(view, statements, libraryForOfIteratorError)
	default:
		return nil, lowering.notYet(statement.Expression, "for...of over a "+typeName(iterable.Type()))
	}
	lowered := ir.ForOf{Iterable: iterable, Element: element, RegexIterator: iterable.Type() == ir.Object}
	if iterable.Type() == ir.Array {
		var viewArrayElementCheckError error
		lowered.ElementCheck, viewArrayElementCheckError = lowering.viewArrayElementCheck(node, iterated)
		// An object pattern reads the element as the identifier road does, so a viewed array with no element check
		// is recorded for it too, and checkViewArrays stops it before destructureFrom reads the fields (#rm22wzv).
		if viewArrayElementCheckError == nil &&
			lowered.ElementCheck == nil &&
			(ast.IsIdentifier(name) || objectPattern) {
			lowering.recordViewArrayUse(node, iterable, "for-of")
		}
		if viewArrayElementCheckError != nil {
			return nil, viewArrayElementCheckError
		}
	}
	if ast.IsIdentifier(name) {
		var declareLocalError error
		if lowered.Local, declareLocalError = lowering.declareLocal(name); declareLocalError != nil {
			return nil, declareLocalError
		}
		if element == ir.Weak {
			// An array of Weak<Node> narrowed to present (by filter) still holds handles, so the
			// variable holds one too, and each read of it is the target.
			lowering.result.Locals[lowered.Local].Type = ir.Weak
		}
	} else if objectPattern {
		// for (const { a, b } of items): the element is held in one local, read once per step, and the pattern
		// destructures that local at the top of the body by destructureFrom, the declaration road, so every check
		// a destructuring declaration makes runs here each step (#rm22wzv). A loop element has no producer
		// refuseIncompatibleDestructuredView could follow, so its runtime boundary stands, as for any unknown one.
		held := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: "destructured", Type: element, Function: lowering.functionIndex},
		)
		lowered.Local = held
		declared, destructureFromError := lowering.destructureFrom(
			name,
			lowering.checker.GetTypeAtLocation(name),
			element,
			held,
		)
		if destructureFromError != nil {
			return nil, destructureFromError
		}
		body, statementError := lowering.statement(statement.Statement)
		if statementError != nil {
			return nil, statementError
		}
		lowered.Body = append(declared, body...)
		return []ir.Statement{lowered}, nil
	} else {
		// for (const [a, b] of pairs): each name reads a field of the tuple, "0", "1", ...
		if element != ir.Object {
			return nil, lowering.notYet(name, "destructuring a "+typeName(element))
		}
		for index, binding := range name.AsBindingPattern().Elements.Nodes {
			if skipped(binding) {
				continue
			}
			bound := binding.AsBindingElement()
			if !ast.IsIdentifier(binding.Name()) || bound.Initializer != nil || bound.DotDotDotToken != nil {
				return nil, lowering.notYet(binding, "a destructured name that isn't plain")
			}
			local, declareLocalError := lowering.declareLocal(binding.Name())
			if declareLocalError != nil {
				return nil, declareLocalError
			}
			if of := lowering.result.Locals[local].Type; slotless(of) &&
				!(of == ir.Union && lowering.writable(lowering.checker.GetTypeAtLocation(binding.Name()))) {
				return nil, lowering.notYet(binding, "a tuple element of type "+typeName(of))
			}
			read := ir.Binding{Local: local, Field: strconv.Itoa(index)}
			if of := lowering.result.Locals[local].Type; of == ir.Union {
				read.Where = lowering.program.Where(binding)
			}
			lowered.Pattern = append(lowered.Pattern, read)
		}
	}
	var statementError error
	if lowered.Body, statementError = lowering.statement(statement.Statement); statementError != nil {
		return nil, statementError
	}
	return []ir.Statement{lowered}, nil
}

// forOfMap lowers for...of over a map: for (const [key, value] of map), and over map.keys() or
// map.values() into one name. An entry as one name would be a tuple made each step, which stage 0
// doesn't do yet.
func (lowering *lowering) forOfMap(
	node *ast.Node,
	iterable ir.Expression,
	iterated *ast.Node,
	part string,
	name *ast.Node,
) ([]ir.Statement, error) {
	if lowering.isSet(iterated) {
		return lowering.forOfSet(node, iterable, iterated, part, name)
	}
	key, value, mapTypesError := lowering.mapTypes(iterated)
	if mapTypesError != nil {
		return nil, mapTypesError
	}
	iteratedPart := part
	if part == "" {
		iteratedPart = "entries"
	}
	lowered := ir.ForOf{Iterable: iterable, MapPart: iteratedPart, Key: key, Value: value}
	switch {
	case iteratedPart == "entries" && name.Kind == ast.KindArrayBindingPattern:
		elements := name.AsBindingPattern().Elements.Nodes
		if len(elements) > 2 {
			return nil, lowering.notYet(name, "destructuring more than a key and a value")
		}
		for index, binding := range elements {
			if skipped(binding) {
				continue
			}
			bound := binding.AsBindingElement()
			if !ast.IsIdentifier(binding.Name()) || bound.Initializer != nil || bound.DotDotDotToken != nil {
				return nil, lowering.notYet(binding, "a destructured name that isn't plain")
			}
			local, declareLocalError := lowering.declareLocal(binding.Name())
			if declareLocalError != nil {
				return nil, declareLocalError
			}
			lowered.Pattern = append(lowered.Pattern, ir.Binding{Local: local, Field: strconv.Itoa(index)})
		}
	case iteratedPart != "entries" && ast.IsIdentifier(name):
		var declareLocalError error
		if lowered.Local, declareLocalError = lowering.declareLocal(name); declareLocalError != nil {
			return nil, declareLocalError
		}
	default:
		return nil, lowering.notYet(
			name,
			"for...of over a map's "+iteratedPart+" into this name (write [key, value], or iterate keys() or values())",
		)
	}
	var statementError error
	if lowered.Body, statementError = lowering.statement(node.AsForInOrOfStatement().Statement); statementError != nil {
		return nil, statementError
	}
	return []ir.Statement{lowered}, nil
}
