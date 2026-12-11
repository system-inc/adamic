package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// A Set is held as a Map whose values aren't used (ir.Map), which is what JavaScript's Set is: the
// same insertion order, the same SameValueZero keys, the same rules for what an iteration sees. What
// tells them apart is the checker's type, so every Set operation is found here, by it, before the
// Map ones. Anything Map-shaped asked of a Set (its key and value types) finds one type argument, not
// two, and stops as not yet.

// isSet reports whether a node is one of the library's Sets.
func (lowering *lowering) isSet(node *ast.Node) bool {
	return lowering.isLibraryType(lowering.intrinsicReceiverType(node), "Set", "ReadonlySet")
}

// setElement is the representation of a Set's elements, strings or numbers in 0.2.
func (lowering *lowering) setElement(node *ast.Node) (ir.Type, error) {
	arguments := lowering.typeArguments(lowering.intrinsicReceiverType(node))
	if len(arguments) != 1 {
		return 0, lowering.notYet(node, "a Set whose element type isn't known")
	}
	element, isKnown := lowering.representation(arguments[0])
	if !isKnown || !lowering.keyableType(arguments[0], element) {
		return 0, lowering.notYet(node, "a Set of "+
			lowering.checker.TypeToString(arguments[0])+
			" (a Set holds strings, numbers, booleans, objects, arrays, maps or functions so far)")
	}
	return element, nil
}

// newSet lowers new Set() and new Set(array).
func (lowering *lowering) newSet(node *ast.Node) (ir.Expression, error) {
	element, setElementError := lowering.setElement(node)
	if setElementError != nil {
		return nil, setElementError
	}
	lowered := ir.SetNew{Element: element}
	arguments := node.AsNewExpression().Arguments
	if arguments == nil || len(arguments.Nodes) == 0 {
		return lowered, nil
	}
	if len(arguments.Nodes) != 1 {
		return nil, lowering.notYet(node, "new Set with more than one argument")
	}
	if ast.SkipParentheses(arguments.Nodes[0]).Kind == ast.KindArrayLiteralExpression {
		if values, known, librarySetLiteralError := lowering.librarySetLiteral(arguments.Nodes[0], element); known {
			lowered.Values = values
			return lowered, librarySetLiteralError
		}
	}
	if lowering.libraryEmptyCollectionArgument(arguments.Nodes[0]) {
		return lowered, nil
	}
	// From anything iterable: an array, a string's code points, a Set, a Map's entries, what keys()
	// and values() give, or a call to a program's generator, collected by its origin (lowering_collections.go).
	values, from, iteratedError := lowering.iterated(arguments.Nodes[0])
	if iteratedError != nil {
		return nil, iteratedError
	}
	if from == ir.Number && element == ir.MaybeNumber {
		values = lowering.libraryOptionalNumbers(arguments.Nodes[0], values)
		from = element
	}
	if from != element {
		return nil, lowering.notYet(arguments.Nodes[0], "new Set from elements held otherwise than the Set's")
	}
	// A Set's reads aren't an array's, so a keyed array's elements stop here (road B, overloadGuardedEscape).
	if overloadGuardedEscapeError := lowering.overloadGuardedEscape(
		arguments.Nodes[0],
		arguments.Nodes[0],
		"the Set constructor",
	); overloadGuardedEscapeError != nil {
		return nil, overloadGuardedEscapeError
	}
	lowering.recordViewArrayUse(arguments.Nodes[0], values, "Set constructor")
	lowered.Values = values
	return lowered, nil
}

// setMethod lowers set.add, set.has and set.delete. isBuiltin is false for any other method, which
// is left to be refused as a call stage 0 doesn't know.
func (lowering *lowering) setMethod(node *ast.Node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	if lowered, known, librarySetMethodError := lowering.librarySetMethod(node, receiver, name); known {
		return lowered, true, librarySetMethodError
	}
	if name == "clear" || name == "forEach" {
		return lowering.clearOrVisit(node, receiver, name, true)
	}
	if name != "add" && name != "has" && name != "delete" {
		return nil, false, nil
	}
	element, setElementError := lowering.setElement(receiver)
	if setElementError != nil {
		return nil, true, setElementError
	}
	set, expressionError := lowering.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) != 1 {
		return nil, true, lowering.notYet(node, "set."+name+" with other than one value")
	}
	value, expressionError := lowering.expression(arguments[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	// set.has(undefined), written out, which the checker allows only where the elements may be
	// undefined: a reference's undefined is its null one, which the set holds as any element.
	_, isUndefined := value.(ir.Undefined)
	if !isUndefined || !element.IsReference() {
		if value = fit(value, element); value.Type() != element {
			return nil, true, lowering.notYet(
				arguments[0],
				"set."+name+" with a value of another type than the elements",
			)
		}
	}
	switch name {
	case "add":
		return ir.SetAdd{Set: set, Value: value, Element: element, Site: lowering.writeSite(receiver)}, true, nil
	case "has":
		return ir.MapHas{Map: set, Key: value, KeyType: element}, true, nil
	}
	return ir.MapDelete{Map: set, Key: value, KeyType: element}, true, nil
}

// forOfSet lowers for (const element of set), and of set.keys() and set.values(), which give the
// same elements. Its steps are a Map's keys.
func (lowering *lowering) forOfSet(
	node *ast.Node,
	iterable ir.Expression,
	iterated *ast.Node,
	part string,
	name *ast.Node,
) ([]ir.Statement, error) {
	element, setElementError := lowering.setElement(iterated)
	if setElementError != nil {
		return nil, setElementError
	}
	lowered := ir.ForOf{Iterable: iterable, MapPart: "keys", Key: element, Value: ir.Number}
	// Each entry is [element, element]: the first name bound takes the element, and any other is
	// declared from it, each its own variable.
	var others []ir.Statement
	switch {
	case part == "entries" && name.Kind == ast.KindArrayBindingPattern:
		bound := false
		elements := name.AsBindingPattern().Elements.Nodes
		if len(elements) > 2 {
			return nil, lowering.notYet(name, "destructuring more than a Set entry's two elements")
		}
		for _, binding := range elements {
			// A hole, [, second], is a binding element with no name.
			if binding.Kind == ast.KindOmittedExpression || binding.Name() == nil {
				continue
			}
			declared := binding.AsBindingElement()
			if !ast.IsIdentifier(binding.Name()) || declared.Initializer != nil || declared.DotDotDotToken != nil {
				return nil, lowering.notYet(binding, "a destructured name that isn't plain")
			}
			local, declareLocalError := lowering.declareLocal(binding.Name())
			if declareLocalError != nil {
				return nil, declareLocalError
			}
			if !bound {
				lowered.Local, bound = local, true
				continue
			}
			others = append(others, ir.Declare{Local: local, Value: ir.Read{Local: lowered.Local, Of: element}})
		}
		if !bound {
			return nil, lowering.notYet(name, "a Set entry destructured into no names")
		}
	case part != "entries" && ast.IsIdentifier(name):
		var declareLocalError error
		if lowered.Local, declareLocalError = lowering.declareLocal(name); declareLocalError != nil {
			return nil, declareLocalError
		}
	default:
		return nil, lowering.notYet(name, "for...of over a Set's "+part+" into this name")
	}
	body, statementError := lowering.statement(node.AsForInOrOfStatement().Statement)
	if statementError != nil {
		return nil, statementError
	}
	lowered.Body = append(others, body...)
	return []ir.Statement{lowered}, nil
}
