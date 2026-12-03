package lower

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// objectLiteral lowers { name: value, ... }, and the one spread 0.1 allows: { ...source, fields }. A field
// that can't land in the slot the spread brings for it (spreadOverwrite) makes the literal a SpreadWith one,
// whose result's shape is built at run time.
func (l *lowering) objectLiteral(node *ast.Node) (ir.Expression, error) {
	if element := l.recordLiteralElement(node); element != nil {
		return l.recordLiteral(node, element)
	}
	if literal, handled, accessorLiteralError := l.accessorLiteral(node); handled {
		return literal, accessorLiteralError
	}
	literal := ir.ObjectLiteral{SpreadReadiness: sourceExpression(node), Record: l.entriesRecordLiteral(node)}
	for index, property := range node.AsObjectLiteralExpression().Properties.Nodes {
		switch property.Kind {
		case ast.KindSpreadAssignment:
			if index != 0 {
				return nil, &Refused{
					Where: l.program.Where(property),
					What:  "a spread after the first field",
					Fix:   "spread once, first: { ...source, field: value } (adamic/single-spread)",
				}
			}
			spread, expressionError := l.expression(property.AsSpreadAssignment().Expression)
			if expressionError != nil {
				return nil, expressionError
			}
			if spread.Type() != ir.Object {
				modules, moduleOrderError := l.moduleOrder(l.program.Files()[0])
				if moduleOrderError != nil {
					return nil, moduleOrderError
				}
				if librarySpreadRefusalError := l.librarySpreadRefusal(librarySpread{
					node: property,
					view: l.concrete(l.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression)),
				}, l.librarySpreadCandidates(modules)); librarySpreadRefusalError != nil {
					return nil, librarySpreadRefusalError
				}
				return nil, l.notYet(property, "spreading a "+typeName(spread.Type()))
			}
			literal.NoReuse = l.hasPrivateStorage(
				l.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression),
			) || l.hasAccessorStorage(l.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression))
			literal.Spread = spread
			l.spreadSources = append(
				l.spreadSources,
				l.concrete(l.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression)),
			)
			l.spreadNodes = append(l.spreadNodes, property)
			literal.SpreadSite = len(l.spreadSources)
			l.noteGenericSpread(property.AsSpreadAssignment().Expression, literal.SpreadSite)
			held, heldInContext, heldOwnToo := l.spreadHeld(node)
			l.librarySpreads = append(l.librarySpreads, librarySpread{
				node:          property,
				source:        spread,
				view:          l.concrete(l.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression)),
				written:       l.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression),
				mapper:        l.typeMapper,
				held:          held,
				heldInContext: heldInContext,
				heldOwnToo:    heldOwnToo,
			})
			l.wholeObjectCopies = append(l.wholeObjectCopies, wholeObjectCopy{
				node:   property,
				source: spread,
				copied: l.concrete(l.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression)),
			})
			literal.SpreadMaybeUndefined = l.includesUndefined(
				l.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression),
			)
		case ast.KindMethodDeclaration:
			name, known := l.methodName(property)
			if !known {
				return nil, l.notYet(property, "an unsupported computed method")
			}
			value, objectMethodError := l.objectMethod(property)
			if objectMethodError != nil {
				return nil, objectMethodError
			}
			if literal.Spread != nil {
				var reason string
				var spreadOverwriteError error
				if value, reason, spreadOverwriteError = l.spreadOverwrite(
					node,
					name,
					value,
				); spreadOverwriteError != nil {
					return nil, spreadOverwriteError
				}
				l.spreadWith(&literal, reason)
			}
			literal.Fields = append(literal.Fields, ir.Field{Name: name, Value: value})
		case ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment:
			name := property.Name()
			if (ast.IsIdentifier(name) || name.Kind == ast.KindStringLiteral) && name.Text() == iteratorSlot {
				return nil, l.notYet(property, "a string field with the reserved iterator slot name")
			}
			fieldName, known := l.methodName(property)
			// keyRead is the key's enum member read, run before the field's value: a numeric key's
			// (numericKeyRead, #kgngvxj) or an ordinary enum key's in enumeration order (road 2).
			var keyRead ir.Expression
			numericKey := false
			if !known {
				fieldName, known = l.numericFieldName(node, property)
				if known {
					numericKey = true
					var numericKeyReadError error
					if keyRead, numericKeyReadError = l.numericKeyRead(property); numericKeyReadError != nil {
						return nil, numericKeyReadError
					}
				}
			}
			if !known {
				fieldName, known = l.orderedEnumFieldName(node, property)
				if !known {
					return nil, l.notYet(name, "a computed field name")
				}
				// Evaluate the ordinary enum read at the key, before its initializer.
				var expressionError error
				keyRead, expressionError = l.expression(name.AsComputedPropertyName().Expression)
				if expressionError != nil {
					return nil, expressionError
				}
			}
			if property.Kind == ast.KindPropertyAssignment && fieldName == "__proto__" {
				return nil, &Refused{
					Where: l.program.Where(property),
					What:  "__proto__ in an object literal",
					Fix:   "JavaScript changes the prototype instead of making an own field; Adamic objects have fixed shapes and no prototype mutation",
				}
			}
			if property.Kind == ast.KindPropertyAssignment &&
				l.uninitializedInitializer(property.AsPropertyAssignment().Initializer) {
				if numericKey && keyRead != nil {
					// A numeric key's placeholder field stops (#kgngvxj): no fixture holds its read to Node yet.
					// Road 2's ordinary enum key runs its read before the placeholder below, as both backends
					// evaluate an unset field's value.
					return nil, l.notYet(
						property,
						"an uninitialized object field whose computed key reads an enum member",
					)
				}
				declared := l.declaredField(node, fieldName)
				initializer := ast.SkipParentheses(property.AsPropertyAssignment().Initializer)
				if declared == 0 && initializer.Kind == ast.KindAsExpression {
					// An annotated placeholder reserves the annotation's storage even
					// when the object literal has no contextual type.
					declared, _ = l.representation(l.checker.GetTypeAtLocation(initializer))
				}
				declared = placeholderStorage(declared)
				if declared == 0 {
					return nil, l.notYet(
						property,
						"an uninitialized object field without a supported declared slot type",
					)
				}
				// A placeholder keeps the stop a SpreadWith literal would lift (#k7g6f9h's first cut): its slot's
				// readiness is the literal's to say, and adamic_object_spread_with makes every overwrite ready.
				if literal.Spread != nil && !l.hasProperty(
					node.AsObjectLiteralExpression().Properties.Nodes[0].AsSpreadAssignment().Expression,
					fieldName,
				) {
					return nil, l.notYet(property, spreadAddsField)
				}
				value := ir.Expression(zeroValue(declared))
				if declared.IsReference() {
					value = ir.Undefined{Of: declared}
				}
				value = l.placeholderInitialValue(property.AsPropertyAssignment().Initializer, declared)
				if keyRead != nil {
					value = ir.Comma{Left: keyRead, Right: value}
				}
				if literal.Spread != nil {
					var reason string
					var spreadOverwriteError error
					if value, reason, spreadOverwriteError = l.spreadOverwrite(
						node,
						fieldName,
						value,
					); spreadOverwriteError != nil {
						return nil, spreadOverwriteError
					}
					if reason != "" {
						return nil, l.notYet(property, reason)
					}
				}
				literal.Fields = append(
					literal.Fields,
					ir.Field{Name: fieldName, Value: value, Uninitialized: true, Unset: true},
				)
				continue
			}
			var value ir.Expression
			var err error
			if property.Kind == ast.KindPropertyAssignment {
				value, err = l.expression(property.AsPropertyAssignment().Initializer)
			} else {
				value, err = l.shorthand(property)
			}
			if err != nil {
				return nil, err
			}
			if literal.Spread != nil && !l.hasProperty(
				node.AsObjectLiteralExpression().Properties.Nodes[0].AsSpreadAssignment().Expression,
				fieldName,
			) {
				l.spreadWith(&literal, spreadAddsField)
			}
			if l.placeholderOrigin(property.Name()) != "" {
				value = fit(value, placeholderStorage(value.Type()))
			}
			if declared := l.declaredField(node, fieldName); declared != 0 && !censusFieldSlotless(declared) {
				// Store the value as the member's slot holds it, rather than the initializer's type.
				value = fit(value, declared)
			}
			if literal.Spread != nil {
				var reason string
				var spreadOverwriteError error
				if value, reason, spreadOverwriteError = l.spreadOverwrite(
					node,
					fieldName,
					value,
				); spreadOverwriteError != nil {
					return nil, spreadOverwriteError
				}
				l.spreadWith(&literal, reason)
			}
			if censusFieldSlotless(value.Type()) {
				return nil, l.notYet(property, "a field holding "+typeName(value.Type()))
			}
			nullish := l.fieldNullish(property, value)
			if keyRead != nil {
				// Node evaluates the key, and so its enum's readiness, before the value.
				value = ir.Comma{Left: keyRead, Right: value}
			}
			literal.Fields = append(literal.Fields, ir.Field{Name: fieldName, Value: value, Nullish: nullish})
		default:
			return nil, l.notYet(property, describe(property)+" in an object literal")
		}
	}
	if literal.Record {
		if literal.Spread != nil {
			return nil, l.notYet(node, "a spread into record storage")
		}
		for index := range literal.Fields {
			field := &literal.Fields[index]
			if field.Value.Type() != ir.Number &&
				field.Value.Type() != ir.Boolean &&
				field.Value.Type() != ir.String &&
				field.Value.Type() != ir.Union {
				return nil, l.notYet(node, "record allocation outside scalar storage")
			}
			field.Value = fit(field.Value, ir.Union)
		}
	}
	if literal.SpreadMaybeUndefined && !literal.SpreadWith {
		empty, emptySpreadError := l.emptySpread(node, literal.Fields)
		if emptySpreadError != nil {
			return nil, emptySpreadError
		}
		literal.Empty = empty
	}
	return l.reserveFactoryFields(node, literal)
}

// spreadWith makes literal a SpreadWith one when a field's reason, from spreadOverwrite, says the field can't
// land in the slot its spread brings for it: the result is built by adamic_object_spread_with, a fresh object
// whose shape is the actual source's own keys plus every field the literal writes, so it's never the source
// taken over (NoReuse). A source that may be undefined needs no Empty layout, since the primitive makes an
// undefined source an empty one, as Node's { ...undefined } is. An empty reason changes nothing.
func (l *lowering) spreadWith(literal *ir.ObjectLiteral, reason string) {
	if reason == "" {
		return
	}
	literal.SpreadWith = true
	literal.NoReuse = true
}

// emptySpread is the object { ...source, fields } makes when source is undefined: JavaScript's is
// only the literal's own fields, and a read of any other field the source's type has is undefined,
// so each of those is there, undefined. A field that can hold undefined only as a pair (a boolean),
// or that keeps a handle (a Weak), says NotYet.
func (l *lowering) emptySpread(node *ast.Node, own []ir.Field) ([]ir.Field, error) {
	spread := node.AsObjectLiteralExpression().Properties.Nodes[0]
	given := map[string]bool{}
	for _, field := range own {
		given[field.Name] = true
	}
	empty := []ir.Field{}
	source := l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(spread.AsSpreadAssignment().Expression))
	for _, property := range l.checker.GetPropertiesOfType(source) {
		if given[property.Name] {
			continue
		}
		fieldType, _ := l.representation(l.checker.GetTypeOfSymbol(property))
		switch fieldType {
		case ir.Number, ir.MaybeNumber:
			empty = append(empty, ir.Field{Name: property.Name, Value: ir.MaybeOf{Of: ir.MaybeNumber}})
		case ir.String, ir.Object, ir.Array, ir.Map, ir.Closure:
			empty = append(empty, ir.Field{Name: property.Name, Value: ir.Undefined{}})
		default:
			return nil, l.notYet(
				spread,
				"spreading a value that may be undefined, whose field "+property.Name+" can't be left undefined yet",
			)
		}
	}
	return empty, nil
}

// typeOfSymbol is what's left at runtime of a symbol's declared type, or NotYet at node.
func (l *lowering) typeOfSymbol(node *ast.Node, symbol *ast.Symbol) (ir.Type, error) {
	declared := l.checker.GetTypeOfSymbol(symbol)
	if l.placeholderSymbolOrigin(symbol) != "" || l.result.PlaceholderViews[l.placeholderKey(symbol)] != "" {
		if stored, _ := l.representation(declared); stored == ir.Weak {
			return 0, l.notYet(
				node,
				"a placeholder slot holding Weak; its target-read semantics need a separate checked boundary",
			)
		}
		if held, known := l.representation(l.checker.GetNonNullableType(declared)); known {
			if held == ir.Weak {
				return 0, l.notYet(
					node,
					"a placeholder slot holding Weak; its target-read semantics need a separate checked boundary",
				)
			}
			return placeholderStorage(held), nil
		}
	}
	valueType, isKnown, reason := l.representationReason(declared)
	if isKnown {
		if l.placeholderSymbolOrigin(symbol) != "" || l.result.PlaceholderViews[l.placeholderKey(symbol)] != "" {
			valueType = placeholderStorage(valueType)
		}
		return valueType, nil
	}
	if declared.Flags()&checker.TypeFlagsAny != 0 {
		return 0, l.refuseAnyValue(node)
	}
	return 0, l.notYet(node, "a value of type "+l.checker.TypeToString(declared)+", "+reason)
}

// declaredField is the representation of a field as the type an object literal is written into
// declares it, or 0 when there is no such type to say.
func (l *lowering) declaredField(literal *ast.Node, name string) ir.Type {
	contextual := l.slotType(literal)
	if contextual == nil {
		return 0
	}
	if contextual.Flags()&checker.TypeFlagsUnion != 0 {
		// The union's combined property can hold unrelated types. The literal belongs to a
		// member, whose fields are what reads after discriminant narrowing expect.
		made := l.checker.GetTypeAtLocation(literal)
		var shared ir.Type
		for _, member := range contextual.Types() {
			if !l.checker.IsTypeAssignableTo(made, member) {
				continue
			}
			field := l.checker.GetPropertyOfType(member, name)
			if field == nil {
				continue
			}
			declared, _ := l.typeOfSymbol(literal, field)
			if shared != 0 && shared != declared {
				return 0
			}
			shared = declared
		}
		return shared
	}
	field := l.checker.GetPropertyOfType(contextual, name)
	if field == nil {
		return 0
	}
	declared, _ := l.typeOfSymbol(literal, field)
	return declared
}

// hasProperty reports whether a value's type has a field of that name.
func (l *lowering) hasProperty(node *ast.Node, name string) bool {
	// A source that may be undefined has its fields where it's there.
	for _, property := range l.checker.GetPropertiesOfType(
		l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(node)),
	) {
		if property.Name == name {
			return true
		}
	}
	return false
}

func (l *lowering) arrayLiteral(node *ast.Node) (ir.Expression, error) {
	if tuple := l.tupleType(node); tuple != nil {
		return l.tupleLiteral(node, tuple)
	}
	element, elementTypeError := l.elementType(node)
	if elementTypeError != nil {
		return nil, elementTypeError
	}
	literal := ir.ArrayLiteral{Element: element}
	items := node.AsArrayLiteralExpression().Elements.Nodes
	if contextual := l.slotType(node); contextual != nil && l.isArrayType(contextual) {
		declared, known := l.representation(l.elementTypeOfArray(contextual))
		if !known || declared != element {
			for _, item := range items {
				if item.Kind == ast.KindSpreadElement {
					if function, isGenerator, generatorCalleeError := l.generatorCallee(
						item.AsSpreadElement().Expression,
					); generatorCalleeError != nil {
						return nil, generatorCalleeError
					} else if isGenerator {
						if l.result.Functions[function].Yields != declared {
							return nil, l.generatorNotYet(
								item,
								"spread into an array held differently from what it yields",
							)
						}
					} else if plan, planIterationError := l.planIteration(
						item.AsSpreadElement().Expression,
					); planIterationError != nil {
						return nil, planIterationError
					} else if plan != nil {
						return nil, l.notYet(
							node,
							"a custom spread whose element representation differs from its destination",
						)
					}
				}
			}
		}
	}

	if len(items) == 1 &&
		items[0].Kind == ast.KindSpreadElement &&
		!l.isArrayType(l.checker.GetTypeAtLocation(items[0].AsSpreadElement().Expression)) {
		// [...text] is the text's code points, [...set] its elements, [...map] its entries, and
		// [...map.keys()] and the rest what they give (collections.go).
		spread, given, iteratedError := l.iterated(items[0].AsSpreadElement().Expression)
		if iteratedError == nil && given != element {
			return nil, l.notYet(node, "a spread whose element representation differs from its destination")
		}
		return spread, iteratedError
	}
	spreads := false
	for _, item := range items {
		if item.Kind == ast.KindOmittedExpression {
			return nil, l.notYet(item, describe(item)+" in an array literal")
		}
		spread := item.Kind == ast.KindSpreadElement
		if spread {
			item = item.AsSpreadElement().Expression
		}
		var value ir.Expression
		var err error
		if spread {
			value, _, err = l.iterated(item)
		} else {
			value, err = l.expression(item)
		}
		if err != nil {
			return nil, err
		}
		if spread {
			if value.Type() != ir.Array {
				return nil, l.notYet(item, "spreading a "+typeName(value.Type())+" among other elements")
			}
			if _, other, iteratedTypeError := l.iteratedType(item); iteratedTypeError != nil || other != element {
				return nil, l.notYet(item, "spreading an array of other elements")
			}
			spreads = true
			// The spread is a read of the whole array, so a viewed one stops here, at the spread's own
			// line and column, before checkViewArrays' fallback can name only the file.
			l.recordViewArrayUse(item, value, "spread")
		} else {
			// An element of number | undefined is a packed word: a number or undefined is made one.
			value = fit(value, element)
		}
		literal.Elements = append(literal.Elements, value)
		literal.Spread = append(literal.Spread, spread)
	}
	if !spreads {
		literal.Spread = nil
	}
	return literal, nil
}

// elementType is the representation of an array's elements, from the checker's type for the node.
func (l *lowering) elementType(node *ast.Node) (ir.Type, error) {
	return l.arrayElementType(node, false)
}

func (l *lowering) arrayElementType(node *ast.Node, readUnknown bool) (ir.Type, error) {
	arrayType := l.checker.GetNonNullableType(l.concrete(l.checker.GetTypeAtLocation(node)))
	if l.isLibraryType(arrayType, "RegExpExecArray", "RegExpMatchArray") {
		return ir.String, nil
	}
	if l.isLibraryType(arrayType, "RegExpIndicesArray") {
		return ir.Object, nil
	}
	if literal := ast.SkipParentheses(node); literal.Kind == ast.KindArrayLiteralExpression {
		// A fresh [] has no slots yet. Use the same contextual element path as
		// generic returns; nested literals also have a best-common destination.
		if len(literal.AsArrayLiteralExpression().Elements.Nodes) == 0 {
			contexts := []*checker.Type{l.slotType(literal)}
			child := literal
			for child.Parent != nil && child.Parent.Kind == ast.KindParenthesizedExpression {
				child = child.Parent
			}
			if parent := child.Parent; parent != nil && parent.Kind == ast.KindArrayLiteralExpression {
				// The checker can leave the inner literal as never[] even when
				// the enclosing array has an explicit union-of-arrays destination.
				contexts = append(contexts, l.literalArrayElement(l.slotType(parent)))
			}
			contexts = append(contexts, l.impliedTarget(literal))
			for _, contextual := range contexts {
				if element := l.literalArrayElement(contextual); element != nil {
					if held, known := l.kept(element); known && boxedSlot(held) {
						return held, nil
					}
				}
			}
		} else if contextual := l.slotType(literal); contextual != nil && l.isArrayType(contextual) {
			// Layout must follow the destination, even when the literal infers narrower elements.
			if declared, known := l.representation(l.elementTypeOfArray(contextual)); known && declared == ir.Union {
				if inferred, known := l.kept(l.elementTypeOfArray(arrayType)); known && inferred != ir.Union {
					return 0, &Refused{
						Where: l.program.Where(literal),
						What:  "union-typed array built from a narrower literal",
						Fix:   "declare the literal's element type explicitly, or build the array with a mixed literal",
					}
				}
			}
			// Keep every proven nonempty contextual element representation, including weak handles.
			if declared, _ := l.representation(l.elementTypeOfArray(contextual)); declared != 0 && boxedSlot(declared) {
				arrayType = contextual
			}
		}
	}
	if target := l.weakTarget(arrayType); target != nil {
		// A Weak<Node[]> narrowed to present is the array.
		arrayType = target
	}
	if picked := l.pickedArray(arrayType); picked != nil {
		// A Pick of an array's methods is held as that array (unbranded.go's pickedArray).
		arrayType = picked
	}
	if _, element, known := l.nodeArrayLayoutOf(arrayType); known {
		held, _ := l.representation(element)
		return held, nil
	}
	if !l.isArrayType(arrayType) {
		return 0, l.notYet(node, "a value of type "+l.checker.TypeToString(arrayType)+" where an array goes")
	}
	element := l.elementTypeOfArray(arrayType)
	if literal := ast.SkipParentheses(node); element.Flags()&checker.TypeFlagsNever != 0 &&
		literal.Kind == ast.KindArrayLiteralExpression &&
		len(literal.AsArrayLiteralExpression().Elements.Nodes) == 0 {
		return ir.Number, nil
	}
	if element.Flags()&checker.TypeFlagsUnknown != 0 {
		if readUnknown {
			// A read with no target decodes the element by the array's own storage and holds it boxed, as
			// an honest unknown (Adamic's ruling on #v6st7tf). Writes, copies and construction keep the stop.
			return ir.Union, nil
		}
		return 0, l.notYet(
			node,
			"an array of unknown with erased element storage (retain its declared element type before reading elements)",
		)
	}
	valueType, isKnown := l.kept(element)
	if !isKnown || (slotless(valueType) && valueType != ir.Union) {
		// An element is one adamic_value, and number | undefined needs two words.
		return 0, l.notYet(node, "an array of "+l.checker.TypeToString(element))
	}
	return valueType, nil
}

// readElementType admits unions only at element reads. Other elementType callers include
// writes and mutating methods, which must still require one array type.
func (l *lowering) readElementType(node *ast.Node) (ir.Type, error) {
	array := l.checker.GetNonNullableType(l.concrete(l.checker.GetTypeAtLocation(node)))
	if array.Flags()&checker.TypeFlagsUnion == 0 {
		return l.arrayElementType(node, true)
	}
	elements := make([]*checker.Type, 0, len(array.Types()))
	for _, arm := range array.Types() {
		if !l.isArrayType(arm) {
			return 0, l.notYet(node, "an array union read with non-array arm "+l.checker.TypeToString(arm))
		}
		elements = append(elements, l.elementTypeOfArray(arm))
	}
	result, known := l.kept(l.checker.GetUnionType(elements))
	if !known || !boxedSlot(result) {
		return 0, l.notYet(node, "an array union read with unsupported result element representation")
	}
	for _, element := range elements {
		held, known := l.kept(element)
		// Fitting a reference to Union only casts its pointer. Scalars need boxes,
		// and Weak holds a handle rather than the target that Union would observe.
		if element.Flags()&checker.TypeFlagsUnknown != 0 ||
			!known ||
			!boxedSlot(held) ||
			!(held == result || result == ir.Union && held.IsReference() && held != ir.Weak) {
			return 0, l.notYet(node, "an array union read whose arm element "+
				l.checker.TypeToString(element)+
				" has a different slot representation from the union element")
		}
	}
	return result, nil
}

// property lowers object.name, array.length, and Math's constants.
func (l *lowering) property(node *ast.Node) (ir.Expression, error) {
	l.inspectorRecordBuiltUse(node)
	if l.methodPresenceTest(node) {
		// Admitted as an observation (method_presence.go), so its consumer lowers it; one that doesn't
		// isn't built, and reading the method here would detach it.
		return nil, l.notYet(
			node,
			"a method read only to test for it, where that test doesn't lower through methodPresence",
		)
	}
	if value, found, nodeStdoutIsTtyReadError := l.nodeStdoutIsTTYRead(node); found {
		return value, nodeStdoutIsTtyReadError
	}
	if value, found, nodeRealpathValueError := l.nodeRealpathValue(node); found {
		return value, nodeRealpathValueError
	}
	if value, found, nodeEnvironmentReadError := l.nodeEnvironmentRead(node); found {
		return value, nodeEnvironmentReadError
	}
	if value, found, nodePlatformReadError := l.nodePlatformRead(node); found {
		return value, nodePlatformReadError
	}
	if value, found, nodeStatsFieldReadError := l.nodeStatsFieldRead(node); found {
		return value, nodeStatsFieldReadError
	}
	if eepPropertyPresenceError := l.eepPropertyPresence(node); eepPropertyPresenceError != nil {
		return nil, eepPropertyPresenceError
	}
	if value, handled, foreignPropertyError := l.foreignProperty(node); handled {
		return value, foreignPropertyError
	}
	if staticPropertyError := l.staticProperty(node); staticPropertyError != nil {
		return nil, staticPropertyError
	}
	if call, handled, superAccessorError := l.superAccessor(node, nil); handled {
		return call, superAccessorError
	}
	access := node.AsPropertyAccessExpression()
	if l.entriesStringIndexed(access.Expression) &&
		l.checker.GetPropertyOfType(l.checker.GetTypeAtLocation(access.Expression), node.Name().Text()) == nil &&
		l.entriesProgramHasRecords() {
		return nil, l.notYet(node, "an indexed record field read without a named declared property")
	}
	name := l.fieldName(node.Name())
	if l.rangeArraysPresent() && l.holdsRangeUnion(l.checker.GetTypeAtLocation(node)) {
		// A field a range type's value is read from, whatever type declares it, a library mapped type's
		// included, for checkRangeUnionReads to know a Property of its name by (range_unions.go).
		l.noteRangeField(name)
	}
	if _, iterator := l.libraryIteratorElement(access.Expression); iterator && name != "next" {
		return nil, l.notYet(node, "a collection iterator property other than next")
	}
	// The ?. this read tests its object with, unless a guard around its chain has tested the chain's
	// receiver already (optional_chain.go).
	questionDot := l.questionDot(node)
	if access.QuestionDotToken == nil && l.inOptionalChain(node) {
		// The rest of a chain after a ?., which short-circuits with it, where optionalChain didn't take the
		// chain.
		return nil, l.notYet(node, "an optional chain longer than one step")
	}
	if value, known := l.libraryMathNumberProperty(node); known {
		return value, nil
	}
	if l.isLibraryGlobal(access.Expression, "Math") {
		switch name {
		case "PI":
			return ir.NumberConstant{Value: 3.141592653589793}, nil
		case "E":
			return ir.NumberConstant{Value: 2.718281828459045}, nil
		case "random":
			return nil, refusedRandom(l, node)
		}
		return nil, l.notYet(node, "Math."+name)
	}
	if l.isLibraryGlobal(access.Expression, "Number") {
		if value, isConstant := numberConstants[name]; isConstant && name != "Infinity" {
			return ir.NumberConstant{Value: value}, nil
		}
		return nil, l.notYet(node, "Number."+name)
	}
	// A library declaration proves a prototype member exists, never an own slot. Keep this
	// guard in lowering too, even when the up-front unbound-method pass has already refused it. The
	// one callee it lets by is a hand-driven `x.next()` callClosure marked (handDrivenNext): a
	// direct call keeps its receiver, and checkIterableViews proves the receiver is a runtime-built
	// iterator, whose next is its own closure (Adamic's (a) on #qk8rztp S2c-2).
	if l.inheritedLibraryMember(node) &&
		node != l.handNext &&
		!l.iteratorResultField(access.Expression, l.memberSymbol(node)) &&
		!l.regexRuntimeProperty(access.Expression, name) &&
		name != "length" &&
		name != "size" &&
		!(l.isLibraryType(l.checker.GetTypeAtLocation(access.Expression), errorClasses...) &&
			(name == "name" || name == "message")) {
		return nil, l.prototypeRead(node, name)
	}
	// A host member read as a value, deferred to checkHostMemberValues, which holds every use of the value
	// to a closed list that never calls a literal's method without its this (host_member_value.go).
	hostValue := l.hostMemberValueDeferred(node)
	if !hostValue {
		if erasedLiteralMethodError := l.erasedLiteralMethod(node); erasedLiteralMethodError != nil {
			return nil, erasedLiteralMethodError
		}
	}
	if read := l.checker.GetSymbolAtLocation(node.Name()); read != nil &&
		len(read.Declarations) > 0 &&
		read.Declarations[0].Kind == ast.KindMethodDeclaration &&
		!isCallee(node) {
		// A method read off its object, not called: JavaScript loses its this (unbound-method,
		// docs/0.1.md). A plain call never comes here, since callOrMethod lowers it; object?.method()
		// reads it as its call's callee, through the object's methods, and keeps its this.
		object := "object"
		if receiver := ast.SkipParentheses(access.Expression); ast.IsIdentifier(receiver) {
			object = receiver.Text()
		} else if receiver.Kind == ast.KindThisKeyword {
			object = "this"
		}
		return nil, &Refused{
			Where: l.program.Where(node),
			What:  "a method read off its object, which loses its this when called (unbound-method)",
			Fix: fmt.Sprintf(
				"wrap the call in an arrow function, which keeps its object: (value) => %s.%s(value)",
				object,
				name,
			),
		}
	}
	if receiver := l.checker.GetTypeAtLocation(access.Expression); name != "length" &&
		(checker.IsTupleType(receiver) || checker.IsTupleType(l.checker.GetNonNullableType(receiver))) {
		// A tuple is held as an object of its elements, "0", "1", ..., read by index; an array's
		// methods aren't fields of it, and reading them as fields would find nothing. Its length is
		// read below (tupleLength).
		return nil, l.notYet(node, "."+name+" on a tuple")
	}
	object, expressionError := l.expression(access.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if hostValue {
		l.hostMemberValueRead(node, object)
	}
	if object.Type() == ir.Closure && name == "length" && l.boundSource(access.Expression, map[*ast.Symbol]bool{}) {
		return ir.FunctionLength{Function: object, Optional: questionDot}, nil
	}
	return l.propertyRead(node, object, name)
}

// propertyRead is property's read of a field once its receiver is lowered, object: whatever the receiver is held
// as, each road below. A range type's dispatch lowers its object arm through it again, with the receiver narrowed
// to an object, so that arm is the read an object-held receiver of its type gets (range_fields.go).
func (l *lowering) propertyRead(node *ast.Node, object ir.Expression, name string) (ir.Expression, error) {
	// A spread copy's accessor name, read where undefined is observed, is lowered as below and recorded, and read by
	// name where a stop would meet it (#vjvcnnj head 3, spreadAccessorReads).
	if read, handled, spreadAccessorReadError := l.spreadAccessorRead(node, object, name); handled {
		return read, spreadAccessorReadError
	}
	access := node.AsPropertyAccessExpression()
	// The ?. this read tests its object with, as property reads it (optional_chain.go).
	questionDot := l.questionDot(node)
	if object.Type() == ir.Object || object.Type() == ir.Array {
		if value, handled, factoryFieldReadError := l.factoryFieldRead(node, object, name); handled {
			return value, factoryFieldReadError
		}
	}
	if object.Type() == ir.Union && l.rangeReceiver(access.Expression) {
		// A closed range type's field, through the Union it's held as where a NodeArray may stand for it
		// (range_types.go). dynamicProperty would stop on any getter of the name in the program, and tsc has a
		// get pos(), so pos and end are read by kind on their own road; any other read through a range type
		// stops, as range_unions.go classes a Property.
		if !questionDot && l.rangeReceiverOnly(access.Expression) && (name == "pos" || name == "end") {
			return l.rangeFieldRead(node, object, name)
		}
		return nil, l.notYet(
			node,
			"a read of field "+name+" through a range type held as a union, where a NodeArray may stand for it",
		)
	}
	if object.Type() == ir.Union &&
		questionDot &&
		l.nullableObjectUnion(l.checker.GetTypeAtLocation(access.Expression)) {
		object = l.optionalNullableObject(object)
	}
	// A read by run-time key under ?. tests its receiver for null and undefined first, which the key read
	// doesn't (optionalDynamicProperty); a plain read keeps the key read alone.
	keyRead := l.dynamicProperty
	if questionDot {
		keyRead = l.optionalDynamicProperty
	}
	if object.Type() == ir.Union {
		return keyRead(node, object, name)
	}
	if field := l.checker.GetSymbolAtLocation(
		node.Name(),
	); field != nil && l.checker.GetTypeOfSymbol(field).Flags()&checker.TypeFlagsUnknown != 0 {
		return keyRead(node, fit(object, ir.Union), name)
	}
	if object.Type() == ir.Object &&
		l.isLibraryType(l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(access.Expression)), "RegExp") {
		switch name {
		case "lastIndex", "source", "flags", "global", "ignoreCase", "multiline", "unicode", "sticky", "hasIndices", "unicodeSets", "dotAll":
		default:
			return nil, l.notYet(node, "a prototype property on a RegExp")
		}
	}
	if object.Type() == ir.Object && l.regexGroups(access.Expression) {
		of, typeOfError := l.typeOf(node)
		if typeOfError != nil {
			return nil, typeOfError
		}
		if of != ir.String && of != ir.Object {
			return nil, l.notYet(node, "a named-group key with an Object-prototype type")
		}
		return ir.RegExpGroup{Object: object, Name: name, Of: of, Optional: questionDot}, nil
	}
	if object.Type() == ir.Object && name == "done" {
		proven := l.checker.GetTypeAtLocation(access.Expression)
		members := []*checker.Type{proven}
		if proven.Flags()&checker.TypeFlagsUnion != 0 {
			members = proven.Types()
		}
		iterator := true
		for _, member := range members {
			iterator = iterator && l.isLibraryType(member, "IteratorYieldResult", "IteratorReturnResult")
		}
		if iterator {
			of, typeOfError := l.typeOf(node)
			return ir.RegExpCall{Value: object, Method: "iteratorDone", Returns: of}, typeOfError
		}
	}
	object = l.privateStaticReceiver(node.Name(), object, false)
	if questionDot && (object.Type() == ir.Array || object.Type() == ir.String) && name == "length" {
		// words?.length and text?.length: undefined where the array or string is, a number | undefined.
		if object.Type() == ir.Array {
			return ir.Length{Array: object, Optional: true}, nil
		}
		return ir.StringLength{Value: object, Optional: true}, nil
	}
	if object.Type() == ir.Array && name != "length" {
		if value, handled, nodeArrayPropertyError := l.nodeArrayProperty(node, object, name); handled {
			return value, nodeArrayPropertyError
		}
	}
	if object.Type() == ir.Array && name != "length" && l.isLibraryType(
		l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(access.Expression)),
		"RegExpExecArray",
		"RegExpMatchArray",
		"RegExpIndicesArray",
	) {
		of, typeOfError := l.typeOf(node)
		if typeOfError != nil {
			return nil, typeOfError
		}
		switch name {
		case "index", "input", "groups", "indices":
		default:
			return nil, l.notYet(node, "a prototype property on a RegExp result")
		}
		stored := of
		if name == "index" {
			if l.isLibraryType(
				l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(access.Expression)),
				"RegExpMatchArray",
			) {
				stored = ir.MaybeNumber
			} else {
				stored = ir.Number
			}
		}
		result := ir.Expression(ir.RegExpProperty{Array: object, Name: name, Of: stored, Optional: questionDot})
		if stored == ir.MaybeNumber && of == ir.Number {
			result = ir.Unwrap{Value: result}
		}
		return result, nil
	}
	if questionDot && object.Type() == ir.Map && name == "size" {
		// m?.size on a Map or a Set, undefined where it is (optionalSize).
		return l.optionalSize(object), nil
	}
	if questionDot && object.Type() != ir.Object {
		return nil, l.notYet(node, "optional chaining to ."+name+" on a "+typeName(object.Type()))
	}
	switch {
	case object.Type() == ir.Array && name == "length":
		return ir.Length{Array: object}, nil
	case object.Type() == ir.String && name == "length":
		return ir.StringLength{Value: object}, nil
	case object.Type() == ir.Map && name == "size":
		return ir.MapSize{Map: object}, nil
	case object.Type() == ir.Object &&
		name == "length" &&
		checker.IsTupleType(l.checker.GetTypeAtLocation(access.Expression)):
		// A tuple is an object of fields "0", "1" and on, with no length to read; a fixed one's length
		// is its type's, read here when nothing about reading the tuple itself could be seen.
		return l.tupleLength(node, access.Expression)
	case object.Type() == ir.Object:
		if origin := l.placeholderReadOrigin(node); origin != "" {
			stored, typeOfSymbolError := l.typeOfSymbol(node, l.symbol(node))
			if typeOfSymbolError != nil {
				return nil, typeOfSymbolError
			}
			property := ir.Property{
				Object:   object,
				Name:     name,
				Of:       stored,
				Optional: questionDot,
				Class:    l.classOf(node),
				Unset:    true,
			}
			property.Absent = l.symbol(node).Flags&ast.SymbolFlagsOptional != 0
			if l.placeholderOrigin(node) == "" {
				present, _ := l.representation(l.checker.GetNonNullableType(l.checker.GetTypeOfSymbol(l.symbol(node))))
				property.UnsetType = present
				if present != ir.Number &&
					present != ir.Boolean &&
					present != ir.String &&
					present != ir.Object &&
					present != ir.Array &&
					present != ir.Map {
					return nil, l.notYet(
						node,
						"a placeholder field view without a physical-kind check for this representation",
					)
				}
				property.View = sourceExpression(node)
				property.ViewType = l.checker.TypeToString(l.checker.GetTypeOfSymbol(l.symbol(node)))
				property.ViewAllowed = l.viewLiterals(l.checker.GetTypeOfSymbol(l.symbol(node)))
				l.result.PlaceholderChecks = append(l.result.PlaceholderChecks, ir.PlaceholderCheck{
					Origin: origin,
					Use:    "field representation",
					Path:   sourceExpression(node),
					Where:  l.program.Where(node),
					Status: "checked",
				})
			}
			return l.placeholderRead(node, property, origin), nil
		}
		if field := l.checker.GetSymbolAtLocation(node.Name()); field != nil {
			if declared, _ := l.representation(l.checker.GetTypeOfSymbol(field)); declared == ir.Weak {
				// The field keeps a handle, whatever the checker narrowed the read to.
				return l.readObjectField(
					node,
					ir.Property{Object: object, Name: name, Of: ir.Weak, Optional: questionDot},
				), nil
			}
		}
		if field := l.checker.GetSymbolAtLocation(
			node.Name(),
		); field != nil && (accessorSymbol(field) || (l.accessorNames[node.Name().Text()] &&
			!isClassInstance(l.checker.GetTypeAtLocation(access.Expression)) &&
			ast.SkipParentheses(access.Expression).Kind != ast.KindThisKeyword)) {
			declared := l.checker.GetTypeOfSymbol(field)
			observed := l.checker.GetTypeAtLocation(node)
			if !l.classAssignable(declared, observed) {
				return nil, &Refused{
					Where: l.program.Where(node),
					What:  "a narrowed accessor reread, which can return a different value",
					Fix:   "read the getter into a local once, then narrow and use that local",
				}
			}
		}
		// An iterator result's done and value are read through iteratorResultField's one rule, whatever the
		// members' declared storage (#5t28afa).
		if differs := l.unionFieldStorageDiffers(
			l.checker.GetTypeAtLocation(access.Expression),
			name,
		); differs != "" && !l.iteratorResultField(access.Expression, l.memberSymbol(node)) {
			return l.lowerUnionReferenceRead(node, object, name, differs)
		}
		of, err := l.typeOf(node)
		if err != nil && l.checker.GetTypeAtLocation(node).Flags()&checker.TypeFlagsUndefined != 0 {
			// Narrowed to undefined (just assigned it): read as the field is declared.
			if field := l.checker.GetSymbolAtLocation(node.Name()); field != nil {
				of, err = l.typeOfSymbol(node, field)
			}
		}
		if err != nil {
			return nil, err
		}
		optional := questionDot
		if field := l.checker.GetSymbolAtLocation(node.Name()); field != nil {
			if l.nullableObjectUnion(l.checker.GetTypeOfSymbol(field)) && (of == ir.Object || of == ir.Union) {
				read := l.readObjectField(
					node,
					ir.Property{Object: object, Name: name, Of: ir.Union, Optional: optional, Class: l.classOf(node)},
				)
				return l.checkedNullableObject(node, read), nil
			}
			if declared := l.concrete(
				l.checker.GetTypeOfSymbol(field),
			); nullableStringUnion(declared) && of == ir.String {
				read := l.readObjectField(
					node,
					ir.Property{Object: object, Name: name, Of: ir.Union, Optional: optional, Class: l.classOf(node)},
				)
				return l.checkedNullableString(node, read), nil
			}
			if stored, known := l.representation(l.checker.GetTypeOfSymbol(field)); known &&
				stored == ir.Union &&
				(of.Present() == ir.Number || of.Present() == ir.Boolean || of == ir.String) {
				read := l.readObjectField(
					node,
					ir.Property{Object: object, Name: name, Of: ir.Union, Optional: optional, Class: l.classOf(node)},
				)
				return l.checkedBoxedScalarField(node, read, of), nil
			}
			if stored, known := l.representation(
				l.checker.GetTypeOfSymbol(field),
			); known && stored.IsMaybe() && of == stored.Present() {
				// Read the declared representation before trusting the narrowing. A call or an
				// alias write may have restored undefined, just as for a narrowed variable.
				if censusFieldSlotless(stored) {
					return nil, l.notYet(
						node,
						"a narrowed boolean | undefined field; copy the field into a local and narrow that local instead",
					)
				}
				read := l.readObjectField(
					node,
					ir.Property{Object: object, Name: name, Of: stored, Optional: optional, Class: l.classOf(node)},
				)
				if l.acceptsUndefined(node) {
					return read, nil
				}
				return ir.Unwrap{Value: read}, nil
			}
		}
		if (of == ir.Union || of.IsMaybe()) && l.entriesProgramHasRecords() {
			receiver := l.checker.GetTypeAtLocation(access.Expression)
			if l.recordMayReach(receiver) {
				// A .ts read tests its receiver's storage as it runs (weakFieldRead). A .a read stays
				// stopped: .a is to refuse a record seen as a weak type at the relation, so a read that
				// reaches here in .a is a hole in that rule. A name Object.prototype holds is no record's
				// own key to read, so it stays stopped too.
				if !strings.HasSuffix(l.program.FileName(ast.GetSourceFileOfNode(node)), ".ts") ||
					recordPrototypeName(name) {
					return nil, l.notYet(node, "a union or optional field read in a program with record storage")
				}
				return l.weakFieldRead(node, object, name, of, optional)
			}
			// The id the read is checked under, routed as the read is, or a routed read would look
			// unchecked here and fail open (Lower's must on 148e6df3).
			l.recordGuardedReads = append(
				l.recordGuardedReads,
				recordGuardedRead{node: node, receiverTypeID: l.viewFieldReceiverTypeID(node, receiver), name: name},
			)
		}
		return l.fixedFieldRead(node, object, name, of, optional)
	}
	return nil, l.notYet(node, "."+name+" on a "+typeName(object.Type()))
}

// fixedFieldRead is a union, maybe or plain field read of object, a fixed object, from its slot. A
// weak field read (weakFieldRead) reads a fixed object's field through it too.
func (l *lowering) fixedFieldRead(
	node *ast.Node,
	object ir.Expression,
	name string,
	of ir.Type,
	optional bool,
) (ir.Expression, error) {
	if of.IsMaybe() && optional {
		// box?.size is number | undefined because box may be; the field itself is what's stored.
		if field := l.checker.GetSymbolAtLocation(node.Name()); field != nil {
			if stored, isKnown := l.representation(
				l.checker.GetTypeOfSymbol(field),
			); isKnown && stored == of.Present() {
				return l.readObjectField(
					node,
					ir.Property{Object: object, Name: name, Of: stored, Optional: true, Class: l.classOf(node)},
				), nil
			}
		}
	}
	if censusFieldSlotless(of) && !l.unionReadCertificate(node, of) {
		return nil, l.notYet(node, "a field of type "+l.checker.TypeToString(l.checker.GetTypeAtLocation(node)))
	}
	if of.IsMaybe() {
		// number | undefined, whether the field holds it or ?. makes it: the packed word, or
		// undefined when the object is.
		return l.readObjectField(
			node,
			ir.Property{Object: object, Name: name, Of: of, Optional: optional, Class: l.classOf(node)},
		), nil
	}
	if optional && !of.IsReference() {
		if !ir.Maybe(of).IsMaybe() {
			return nil, l.notYet(node, "?. to a "+typeName(of)+", which would be "+typeName(of)+" | undefined")
		}
		// The checker calls the result a number or a boolean, since it calls the receiver present, but
		// ?. tests the receiver as it runs, so the result is the maybe it evaluates to (optional_scalar.go).
		// The field is stored as of; Optional makes the read that field's maybe pair.
		read := l.readObjectField(
			node,
			ir.Property{Object: object, Name: name, Of: of, Optional: true, Class: l.classOf(node)},
		)
		return l.optionalScalarRead(node, read, of), nil
	}
	return l.defined(node, l.readObjectField(
		node,
		ir.Property{Object: object, Name: name, Of: of, Optional: optional, Class: l.classOf(node)},
	)), nil
}

// readObjectField keeps an optional own field distinct from optional chaining of its receiver.
// Absence is a read result, never a synthetic own field: hasOwnProperty and object spread still see
// the shape that was actually made. A narrowed number checks the declared optional representation.
func (l *lowering) readObjectField(node *ast.Node, property ir.Property) ir.Expression {
	property.Readiness = sourceExpression(node)
	property = l.viewedField(node, property)
	field := l.checker.GetSymbolAtLocation(node.Name())
	if field != nil {
		for _, declaration := range field.Declarations {
			if declaration.Kind == ast.KindPropertyDeclaration {
				initializer := declaration.AsPropertyDeclaration().Initializer
				if l.lazyAssertionInitializer(initializer) && !l.uninitializedInitializer(initializer) {
					property.Readiness = sourceExpression(initializer)
				}
			}
		}
	}
	if field == nil || field.Flags&ast.SymbolFlagsOptional == 0 {
		return property
	}
	property.Absent = true
	if declared, _ := l.representation(
		l.checker.GetTypeOfSymbol(field),
	); declared.IsMaybe() && property.Of == declared.Present() {
		property.Of = declared
		return fit(property, declared.Present())
	}
	return property
}

// viewedField gives a field read what a checked view of its receiver checks it by. Readiness drops
// all of it again unless lowering ends with the field checked.
func (l *lowering) viewedField(node *ast.Node, property ir.Property) ir.Property {
	property.View = sourceExpression(node)
	property.ViewWhere = l.program.Where(node)
	var receiver *ast.Node
	if node.Kind == ast.KindPropertyAccessExpression {
		receiver = node.AsPropertyAccessExpression().Expression
		property.ViewReceiverTypeID = l.viewFieldReceiverTypeID(node, l.checker.GetTypeAtLocation(receiver))
	}
	if symbol := l.checker.GetSymbolAtLocation(node.Name()); symbol != nil {
		if class := l.mergedFieldAccess(receiver, symbol).merge; class != nil {
			property.View = mergedFieldView(node, class)
		}
		declared := l.checker.GetTypeOfSymbol(symbol)
		if narrowed := l.checker.GetTypeAtLocation(node); narrowed.Id() != declared.Id() {
			// A field read the checker narrowed, as a predicate narrows its argument (view_widened.go).
			l.narrowedFields = append(l.narrowedFields, narrowed)
		}
		property.ViewTypeID = l.viewTypeID(declared)
		property.ViewContract = l.result.ViewContractTypes[property.ViewTypeID]
		property.ViewType = l.checker.TypeToString(declared)
		property.ViewAllowed = l.viewLiterals(declared)
	}
	l.recordRegExpServedRead(node, property)
	return property
}

// hasOwnProperty lowers object.hasOwnProperty(key) when the method is the library's, not a field the
// object declares. The checker puts Object's prototype methods on every object's type. The shape
// holds only the object's own fields, and reading hasOwnProperty as one of them panics: the field
// the checker proved is not there.
func (l *lowering) hasOwnProperty(node *ast.Node, receiver *ast.Node) (ir.Expression, bool, error) {
	return l.hasOwnPropertyArguments(node, receiver, node.AsCallExpression().Arguments.Nodes)
}

func (l *lowering) hasOwnPropertyArguments(
	node *ast.Node,
	receiver *ast.Node,
	arguments []*ast.Node,
) (ir.Expression, bool, error) {
	callee := ast.SkipParentheses(node.AsCallExpression().Expression)
	symbol := l.checker.GetSymbolAtLocation(callee)
	if symbol == nil ||
		len(symbol.Declarations) == 0 ||
		!load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations[0])) {
		return nil, false, nil
	}
	if len(arguments) != 1 {
		return nil, true, l.notYet(node, "hasOwnProperty with other than one argument")
	}
	if keyType, _ := l.representation(l.checker.GetTypeAtLocation(arguments[0])); keyType != ir.String {
		return nil, true, l.notYet(node, "hasOwnProperty with a key that isn't a string")
	}
	if reason := l.privateKeyHazard(receiver, arguments[0]); reason != "" {
		return nil, true, l.notYet(arguments[0], "an own-property test when "+reason)
	}
	// JavaScript's order: the object, then the key.
	object, expressionError := l.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	key, expressionError := l.expression(arguments[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	return ir.HasOwn{Object: object, Key: key}, true, nil
}

// isLibraryGlobal reports whether a node names one of the library's globals, rather than something
// of the program's that happens to share its name.
func (l *lowering) isLibraryGlobal(node *ast.Node, name string) bool {
	node = ast.SkipParentheses(node)
	if !ast.IsIdentifier(node) || node.Text() != name {
		return false
	}
	symbol := l.checker.GetSymbolAtLocation(node)
	return symbol != nil &&
		len(symbol.Declarations) > 0 &&
		load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations[0]))
}

// mathFunctions are the Math functions 0.1 has (docs/0.1.md), with how many arguments each takes;
// -1 is any number.
var mathFunctions = map[string]int{
	"abs": 1, "ceil": 1, "floor": 1, "round": 1, "trunc": 1, "sign": 1, "sqrt": 1,
	"pow": 2, "max": -1, "min": -1,
	// V8's fdlibm, ported bit for bit (runtime/ieee754.c), and its hypot (runtime/hypot.c).
	"sin": 1, "cos": 1, "tan": 1, "asin": 1, "acos": 1, "atan": 1, "atan2": 2,
	"sinh": 1, "cosh": 1, "tanh": 1, "asinh": 1, "acosh": 1, "atanh": 1,
	"exp": 1, "expm1": 1, "log": 1, "log1p": 1, "log2": 1, "log10": 1, "cbrt": 1, "hypot": -1,
}

// refusedRandom stops Math.random until it's built: from the OS's entropy, with V8's range, under the
// oracle discipline the current time follows (a fixture prints facts about it, never the value). Ruled
// November 1, 2026: determinism is how we test, not what the language is, so this is not yet, not a
// refusal (docs/0.1.md).
func refusedRandom(l *lowering, node *ast.Node) error {
	return l.notYet(node, "Math.random")
}

// builtin lowers a call that a lowering of its own takes ahead of an ordinary call: a host value's
// (process, node:fs, Buffer), a library global's or member's (Math, Object, JSON, Number, Reflect.get,
// Array.isArray and Array.from, Date.now, Intl.Collator's compare, parseInt, parseFloat, isNaN and
// isFinite), a library method on an array, map, set, string or number, a RegExp's, a method the program
// declares (userMethodCall, detachedOwnCall), and input. isBuiltin is false for any call none of them
// take, which its callers lower as an ordinary call.
func (l *lowering) builtin(node *ast.Node) (ir.Expression, bool, error) {
	l.inspectorRecordBuiltUse(node)
	if value, known, processValueError := l.processValue(node); known {
		return value, true, processValueError
	}
	if value, known, reflectGetError := l.reflectGet(node); known {
		return value, true, reflectGetError
	}
	if value, known, intlCollatorCompareError := l.intlCollatorCompare(node); known {
		return value, true, intlCollatorCompareError
	}
	if value, known, nodeFsDirectoryCallError := l.nodeFSDirectoryCall(node); known {
		return value, true, nodeFsDirectoryCallError
	}
	if value, known, arrayIsArrayError := l.arrayIsArray(node); known {
		return value, known, arrayIsArrayError
	}
	if l.isOptionalJoin(node) {
		value, optionalJoinError := l.optionalJoin(node)
		return value, true, optionalJoinError
	}
	if value, handled, libraryNodeBufferError := l.libraryNodeBuffer(node); handled {
		return value, handled, libraryNodeBufferError
	}
	if value, handled, foreignCallError := l.foreignCall(node); handled {
		return value, true, foreignCallError
	}
	if value, handled, detachedOwnCallError := l.detachedOwnCall(node); handled {
		return value, true, detachedOwnCallError
	}
	if value, handled, userMethodCallError := l.userMethodCall(node); handled {
		return value, true, userMethodCallError
	}
	if value, known, libraryEmptyMapError := l.libraryEmptyMap(node); known {
		return value, true, libraryEmptyMapError
	}
	if value, known, libraryMethodCallError := l.libraryMethodCall(node); known {
		return value, true, libraryMethodCallError
	}
	if value, known, libraryMathNumberCallError := l.libraryMathNumberCall(node); known {
		return value, true, libraryMathNumberCallError
	}
	if lowered, isString, libraryStringError := l.libraryString(node); isString {
		return lowered, true, libraryStringError
	}
	if value, matched, regexBuiltinError := l.regexBuiltin(node); matched {
		return value, true, regexBuiltinError
	}
	if value, handled, objectKeysError := l.objectKeys(node); handled {
		return value, true, objectKeysError
	}
	if lowered, isInput, inputError := l.input(node); isInput {
		return lowered, true, inputError
	}
	callee := ast.SkipParentheses(node.AsCallExpression().Expression)
	if value, known, dateNowError := l.dateNow(node, callee); known {
		return value, true, dateNowError
	}
	// The global parseInt and parseFloat are Number's, the same functions.
	if l.isLibraryGlobal(callee, "parseInt") || l.isLibraryGlobal(callee, "parseFloat") {
		return l.numberCall(node, callee.Text())
	}
	// The global isNaN and isFinite are Number's on a number (#8dytqgc). On anything else JavaScript
	// coerces first, as Number(x) does, so isNaN('x') is true where Number.isNaN('x') is false, but no
	// program hands them one: lib types their parameter number, and a value typed any is refused when
	// it's read (refuseAnyValue). numberCall's stop of a non-number argument stands guard all the same.
	if l.isLibraryGlobal(callee, "isNaN") || l.isLibraryGlobal(callee, "isFinite") {
		return l.numberCall(node, callee.Text())
	}
	if callee.Kind != ast.KindPropertyAccessExpression {
		return nil, false, nil
	}
	receiver, name := callee.AsPropertyAccessExpression().Expression, callee.Name().Text()
	if l.isLibraryGlobal(receiver, "Object") {
		return l.objectCall(node, name)
	}
	if lowered, handled, objectPrototypeCallError := l.objectPrototypeCall(node, receiver, name); handled {
		return lowered, true, objectPrototypeCallError
	}
	if l.isLibraryGlobal(receiver, "JSON") {
		return l.jsonCall(node, name)
	}
	if l.isLibraryGlobal(receiver, "Number") {
		return l.numberCall(node, name)
	}
	if l.isLibraryGlobal(receiver, "Map") && name == "groupBy" {
		return l.libraryMapGroupBy(node)
	}
	if l.isLibraryGlobal(receiver, "Array") && name == "from" {
		return l.arrayFrom(node)
	}
	if l.isLibraryGlobal(receiver, "String") && (name == "fromCharCode" || name == "fromCodePoint") {
		return l.stringFromCodes(node, name == "fromCodePoint")
	}
	// A receiver in a guarded optional chain is read where it's there (optional_chain.go), so a number's
	// method is a number's, not a number | undefined's.
	if receiverType, _ := l.representation(
		l.optionalChainOperandType(receiver),
	); receiverType == ir.Number && name == "toString" && len(node.AsCallExpression().Arguments.Nodes) == 0 {
		value, expressionError := l.expression(receiver)
		if expressionError != nil {
			return nil, true, expressionError
		}
		return ir.NumberToString{Value: value}, true, nil
	}
	if receiverType, _ := l.representation(
		l.optionalChainOperandType(receiver),
	); receiverType == ir.Number && (name == "toExponential" || name == "toPrecision" || name == "toString") {
		return l.numberFormat(node, receiver, name)
	}
	isMath := l.isLibraryGlobal(receiver, "Math")
	receiverType, _ := l.representation(l.optionalChainOperandType(receiver))
	if l.optionalReceiverCall == node && hasSpread(node) {
		receiverType, _ = l.representation(l.intrinsicReceiverType(receiver))
	}
	isToFixed := name == "toFixed" && receiverType == ir.Number
	if receiverType == ir.Array && name == "pop" && len(node.AsCallExpression().Arguments.Nodes) == 0 {
		element, elementTypeError := l.elementType(receiver)
		if elementTypeError != nil {
			return nil, true, elementTypeError
		}
		array, expressionError := l.expression(receiver)
		if expressionError != nil {
			return nil, true, expressionError
		}
		return ir.ArrayPop{Array: array, Element: element}, true, nil
	}
	if receiverType == ir.Array && libraryArrayMethods[name] {
		return l.libraryArrayMethod(node, receiver, name)
	}
	if _, isVisit := visits[name]; receiverType == ir.Array && (isVisit || arrayMethods[name]) {
		return l.arrayMethod(node, receiver, name)
	}
	if receiverType == ir.WeakCollection {
		return l.weakCollectionMethod(node, receiver, name)
	}
	if receiverType == ir.Map && (name == "keys" || name == "values" || name == "entries") {
		return l.libraryCollectionIterator(node, receiver, name)
	}
	if receiverType == ir.Map && l.isSet(receiver) {
		return l.setMethod(node, receiver, name)
	}
	if receiverType == ir.Map && (name == "clear" || name == "forEach") {
		return l.clearOrVisit(node, receiver, name, false)
	}
	if receiverType == ir.Map && (name == "get" || name == "set" || name == "has" || name == "delete") {
		return l.mapMethod(node, receiver, name)
	}
	if receiverType == ir.String && (name == "trim" || name == "charCodeAt") {
		return l.stringMethod(node, receiver, name)
	}
	if _, isKnown := stringMethods[name]; isKnown && receiverType == ir.String {
		return l.stringCall(node, receiver, name)
	}
	if receiverType == ir.Object && checker.IsTupleType(l.checker.GetTypeAtLocation(receiver)) {
		// A tuple is held as an object: called as an object, an array method would be read as a field.
		return nil, true, l.notYet(node, name+
			" on a tuple (a tuple is held as an object, not an array, so far; write it as an array where it's made)")
	}
	if !isMath && !isToFixed {
		return nil, false, nil
	}
	// JavaScript's order: the receiver, then the arguments.
	var value ir.Expression
	if isToFixed {
		var expressionError error
		if value, expressionError = l.expression(receiver); expressionError != nil {
			return nil, true, expressionError
		}
	}
	if isMath && (name == "max" || name == "min" || name == "hypot") && hasSpread(node) {
		spread, spreadNumbersError := l.spreadNumbers(node)
		if spreadNumbersError != nil {
			return nil, true, spreadNumbersError
		}
		return ir.MathCall{Function: name, Spread: spread}, true, nil
	}
	arguments := []ir.Expression{}
	for _, argument := range node.AsCallExpression().Arguments.Nodes {
		if argument.Kind == ast.KindSpreadElement {
			return nil, true, l.notYet(argument, "a spread argument to "+name)
		}
		lowered, expressionError := l.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if lowered.Type() != ir.Number {
			return nil, true, l.notYet(argument, "a "+typeName(lowered.Type())+" argument to "+name)
		}
		arguments = append(arguments, lowered)
	}
	if isMath {
		count, isKnown := mathFunctions[name]
		if name == "random" {
			return nil, true, refusedRandom(l, node)
		}
		if !isKnown {
			return nil, true, l.notYet(node, "Math."+name)
		}
		if count >= 0 && len(arguments) != count {
			return nil, true, l.notYet(node, "Math."+name+" with other than its arguments")
		}
		return ir.MathCall{Function: name, Arguments: arguments}, true, nil
	}
	if len(arguments) > 1 {
		return nil, true, l.notYet(node, "toFixed with more than one argument")
	}
	digits := ir.Expression(ir.NumberConstant{Value: 0})
	if len(arguments) == 1 {
		digits = arguments[0]
	}
	return ir.ToFixed{Value: value, Digits: digits}, true, nil
}

// numberFormat lowers value.toExponential(digits), value.toPrecision(digits) and
// value.toString(radix), the argument perhaps left out: the receiver first, then the argument, as
// JavaScript evaluates them.
func (l *lowering) numberFormat(node *ast.Node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	value, expressionError := l.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) > 1 {
		return nil, true, l.notYet(node, name+" with more than one argument")
	}
	format := ir.NumberFormat{Method: name, Value: value}
	if len(arguments) == 1 {
		argument, expressionError := l.expression(arguments[0])
		if expressionError != nil {
			return nil, true, expressionError
		}
		if argument.Type() != ir.Number {
			return nil, true, l.notYet(arguments[0], "a "+typeName(argument.Type())+" argument to "+name)
		}
		format.Argument = argument
	}
	return format, true, nil
}

// numberFunctions are the functions of Number that 0.1 has (docs/0.1.md), with what each takes; the
// last of parseInt's, the radix, may be left out.
var numberFunctions = map[string][]ir.Type{
	"parseInt": {ir.String, ir.Number}, "parseFloat": {ir.String},
	"isNaN": {ir.Number}, "isFinite": {ir.Number}, "isInteger": {ir.Number}, "isSafeInteger": {ir.Number},
}

// numberCall lowers Number.parseInt, parseFloat, isNaN, isFinite, isInteger and isSafeInteger.
func (l *lowering) numberCall(node *ast.Node, name string) (ir.Expression, bool, error) {
	return l.numberCallArguments(node, name, node.AsCallExpression().Arguments.Nodes)
}

func (l *lowering) numberCallArguments(node *ast.Node, name string, written []*ast.Node) (ir.Expression, bool, error) {
	takes, isKnown := numberFunctions[name]
	if !isKnown {
		return nil, true, l.notYet(node, "Number."+name)
	}
	optional := 0
	if name == "parseInt" {
		optional = 1
	}
	if len(written) > len(takes) || len(written) < len(takes)-optional {
		return nil, true, l.notYet(node, name+" with these arguments")
	}
	arguments := []ir.Expression{}
	for index, argument := range written {
		lowered, expressionError := l.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if lowered.Type() != takes[index] {
			// Number.isNaN('x') is false in JavaScript, and a string there is a mistake 0.1 won't guess at.
			return nil, true, l.notYet(argument, "a "+typeName(lowered.Type())+" argument to "+name)
		}
		arguments = append(arguments, lowered)
	}
	return ir.NumberCall{Function: name, Arguments: arguments}, true, nil
}

// numberConstants are Number's constants, and the globals NaN and Infinity.
var numberConstants = map[string]float64{
	"MAX_SAFE_INTEGER": 9007199254740991, "MIN_SAFE_INTEGER": -9007199254740991,
	"EPSILON": 2.220446049250313e-16, "MAX_VALUE": math.MaxFloat64, "MIN_VALUE": math.SmallestNonzeroFloat64,
	"POSITIVE_INFINITY": math.Inf(1), "NEGATIVE_INFINITY": math.Inf(-1), "NaN": math.NaN(), "Infinity": math.Inf(1),
}

// forOf lowers for (const element of array).
func (l *lowering) forOf(node *ast.Node) ([]ir.Statement, error) {
	if statements, known, libraryArrayForOfError := l.libraryArrayForOf(node); known {
		return statements, libraryArrayForOfError
	}
	statement := node.AsForInOrOfStatement()
	if statement.AwaitModifier != nil {
		return nil, l.notYet(node, "for await")
	}
	// A call to a program's generator is stepped as the generator it is, whatever iterator type it
	// is declared to return (#qk8rztp, Compiler's risk 2).
	if function, isGenerator, generatorCalleeError := l.generatorCallee(
		statement.Expression,
	); generatorCalleeError != nil {
		return nil, generatorCalleeError
	} else if _, stored, isStored := l.storedGeneratorLocal(statement.Expression); isGenerator || isStored {
		if isStored {
			// A for-of over a stored generator's local, its one read (#qk8rztp S2c-4-1).
			function = stored
		}
		initializer := statement.Initializer
		if initializer.Kind != ast.KindVariableDeclarationList ||
			initializer.Flags&ast.NodeFlagsBlockScoped == 0 ||
			len(initializer.AsVariableDeclarationList().Declarations.Nodes) != 1 {
			return nil, l.generatorNotYet(
				initializer,
				"consumed by a for-of that doesn't declare one variable with const or let",
			)
		}
		return l.forOfGenerator(node, function, initializer.AsVariableDeclarationList().Declarations.Nodes[0].Name())
	}
	initializer := statement.Initializer
	// A field as the target, for (o.a of values), may be a frozen object's: a lowering of that write
	// must count ir.Program's FrozenWriteMayThrow and test the pending word after each one
	// (checkThrown), as writeProperty does (pinned by library_object_throws/stop_for_of_target.a, #c3bk0fp).
	if initializer.Kind != ast.KindVariableDeclarationList || initializer.Flags&ast.NodeFlagsBlockScoped == 0 {
		return nil, l.notYet(initializer, "a for...of that doesn't declare its variable with const or let")
	}
	declarations := initializer.AsVariableDeclarationList().Declarations.Nodes
	if len(declarations) != 1 {
		return nil, l.notYet(initializer, "a for...of declaring more than one variable")
	}
	name := declarations[0].Name()
	// An object pattern is admitted on the plain array road alone, where the element is held once per step and the
	// pattern destructures it as a declaration does (#rm22wzv); every other road still stops at it by this name.
	objectPattern := name.Kind == ast.KindObjectBindingPattern
	objectPatternStop := func() error { return l.notYet(initializer, "a for...of destructuring an object") }
	if plan, planIterationError := l.planIteration(statement.Expression); planIterationError != nil {
		return nil, planIterationError
	} else if plan != nil {
		if objectPattern {
			return nil, objectPatternStop()
		}
		return l.forOfUser(node, plan, name)
	}
	// map.entries(), map.keys() and map.values() are the map itself, iterated for that part.
	iterated, mapPart := statement.Expression, ""
	if call := ast.SkipParentheses(iterated); call.Kind == ast.KindCallExpression {
		if optionalCallError := l.optionalCall(call); optionalCallError != nil {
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
			if receiverType, _ := l.representation(l.checker.GetTypeAtLocation(receiver)); receiverType == ir.Map {
				switch part := callee.Name().Text(); part {
				case "entries", "keys", "values":
					iterated, mapPart = receiver, part
				}
			}
		}
	}
	iterable, expressionError := l.expression(iterated)
	if expressionError != nil {
		return nil, expressionError
	}
	if element, iterator := l.libraryIteratorElement(iterated); iterator {
		if objectPattern {
			return nil, objectPatternStop()
		}
		return l.libraryForOfIterator(node, iterable, element, name)
	}
	if objectPattern && iterable.Type() != ir.Array {
		return nil, objectPatternStop()
	}
	var element ir.Type
	switch iterable.Type() {
	case ir.Array:
		var arrayElementTypeError error
		if element, arrayElementTypeError = l.arrayElementType(
			statement.Expression,
			ast.IsIdentifier(name),
		); arrayElementTypeError != nil {
			return nil, arrayElementTypeError
		}
	case ir.String:
		// A string's elements are its code points, each a string.
		element = ir.String
	case ir.Map:
		if ast.IsIdentifier(name) && (mapPart == "entries" || (mapPart == "" && !l.isSet(iterated))) {
			var key, value ir.Type
			var err error
			if l.isSet(iterated) {
				key, err = l.setElement(iterated)
				value = key
			} else {
				key, value, err = l.mapTypes(iterated)
			}
			if err != nil {
				return nil, err
			}
			iterator := l.collectionIterator(iterated, iterated, iterable, "entries", key, value, l.isSet(iterated))
			return l.libraryForOfIterator(node, iterator, ir.Object, name)
		}
		return l.forOfMap(node, iterable, iterated, mapPart, name)
	case ir.Object:
		if held, isView := l.iterableViewElement(iterated); isView {
			// One kind is listed for a view today, a collection's library iterator, so there is no
			// dispatch and no default arm (Lower's condition 5 on #qk8rztp comes with a second kind):
			// the view runs that iterator's own loop, and checkIterableViews proves, once every call
			// is lowered, that nothing else reaches it.
			l.iterableViews = append(l.iterableViews, iterableView{where: iterated, iterated: iterable, held: held})
			view := len(l.iterableViews) - 1
			statements, libraryForOfIteratorError := l.libraryForOfIterator(node, iterable, held.element, name)
			return l.viewLoop(view, statements, libraryForOfIteratorError)
		}
		if !l.isLibraryType(
			l.checker.GetNonNullableType(l.checker.GetTypeAtLocation(iterated)),
			"RegExpStringIterator",
		) {
			return nil, l.notYet(iterated, "for...of over an object")
		}
		element = ir.Array
	case ir.Union:
		held, isView := l.iterableViewElement(iterated)
		if !isView {
			return nil, l.notYet(statement.Expression, "for...of over a "+typeName(iterable.Type()))
		}
		// Iterable<string> is held as a union, since a string fits it too. The same proof admits it
		// (Lower's ruling on #qk8rztp), and the loop reads the slot as the iterator through the checked
		// unbox, whose tag test stops the program if the proof is ever wrong. A string origin is a second
		// kind, unproven until a dispatch exists.
		l.iterableViews = append(l.iterableViews, iterableView{where: iterated, iterated: iterable, held: held})
		view := len(l.iterableViews) - 1
		unboxed := ir.Narrow{
			Value:   iterable,
			To:      ir.Object,
			Checked: true,
			Message: "a view over an iterable held something other than a collection's iterator at " +
				l.program.Where(iterated),
		}
		statements, libraryForOfIteratorError := l.libraryForOfIterator(node, unboxed, held.element, name)
		return l.viewLoop(view, statements, libraryForOfIteratorError)
	default:
		return nil, l.notYet(statement.Expression, "for...of over a "+typeName(iterable.Type()))
	}
	lowered := ir.ForOf{Iterable: iterable, Element: element, RegexIterator: iterable.Type() == ir.Object}
	if iterable.Type() == ir.Array {
		var viewArrayElementCheckError error
		lowered.ElementCheck, viewArrayElementCheckError = l.viewArrayElementCheck(node, iterated)
		// An object pattern reads the element as the identifier road does, so a viewed array with no element check
		// is recorded for it too, and checkViewArrays stops it before destructureFrom reads the fields (#rm22wzv).
		if viewArrayElementCheckError == nil &&
			lowered.ElementCheck == nil &&
			(ast.IsIdentifier(name) || objectPattern) {
			l.recordViewArrayUse(node, iterable, "for-of")
		}
		if viewArrayElementCheckError != nil {
			return nil, viewArrayElementCheckError
		}
	}
	if ast.IsIdentifier(name) {
		var declareLocalError error
		if lowered.Local, declareLocalError = l.declareLocal(name); declareLocalError != nil {
			return nil, declareLocalError
		}
		if element == ir.Weak {
			// An array of Weak<Node> narrowed to present (by filter) still holds handles, so the
			// variable holds one too, and each read of it is the target.
			l.result.Locals[lowered.Local].Type = ir.Weak
		}
	} else if objectPattern {
		// for (const { a, b } of items): the element is held in one local, read once per step, and the pattern
		// destructures that local at the top of the body by destructureFrom, the declaration road, so every check
		// a destructuring declaration makes runs here each step (#rm22wzv). A loop element has no producer
		// refuseIncompatibleDestructuredView could follow, so its runtime boundary stands, as for any unknown one.
		held := len(l.result.Locals)
		l.result.Locals = append(
			l.result.Locals,
			ir.Local{Name: "destructured", Type: element, Function: l.functionIndex},
		)
		lowered.Local = held
		declared, destructureFromError := l.destructureFrom(name, l.checker.GetTypeAtLocation(name), element, held)
		if destructureFromError != nil {
			return nil, destructureFromError
		}
		body, statementError := l.statement(statement.Statement)
		if statementError != nil {
			return nil, statementError
		}
		lowered.Body = append(declared, body...)
		return []ir.Statement{lowered}, nil
	} else {
		// for (const [a, b] of pairs): each name reads a field of the tuple, "0", "1", ...
		if element != ir.Object {
			return nil, l.notYet(name, "destructuring a "+typeName(element))
		}
		for index, binding := range name.AsBindingPattern().Elements.Nodes {
			if skipped(binding) {
				continue
			}
			bound := binding.AsBindingElement()
			if !ast.IsIdentifier(binding.Name()) || bound.Initializer != nil || bound.DotDotDotToken != nil {
				return nil, l.notYet(binding, "a destructured name that isn't plain")
			}
			local, declareLocalError := l.declareLocal(binding.Name())
			if declareLocalError != nil {
				return nil, declareLocalError
			}
			if of := l.result.Locals[local].Type; slotless(of) &&
				!(of == ir.Union && l.writable(l.checker.GetTypeAtLocation(binding.Name()))) {
				return nil, l.notYet(binding, "a tuple element of type "+typeName(of))
			}
			lowered.Pattern = append(lowered.Pattern, ir.Binding{Local: local, Field: strconv.Itoa(index)})
		}
	}
	var statementError error
	if lowered.Body, statementError = l.statement(statement.Statement); statementError != nil {
		return nil, statementError
	}
	return []ir.Statement{lowered}, nil
}

// forOfMap lowers for...of over a map: for (const [key, value] of map), and over map.keys() or
// map.values() into one name. An entry as one name would be a tuple made each step, which stage 0
// doesn't do yet.
func (l *lowering) forOfMap(
	node *ast.Node,
	iterable ir.Expression,
	iterated *ast.Node,
	part string,
	name *ast.Node,
) ([]ir.Statement, error) {
	if l.isSet(iterated) {
		return l.forOfSet(node, iterable, iterated, part, name)
	}
	key, value, mapTypesError := l.mapTypes(iterated)
	if mapTypesError != nil {
		return nil, mapTypesError
	}
	if part == "" {
		part = "entries"
	}
	lowered := ir.ForOf{Iterable: iterable, MapPart: part, Key: key, Value: value}
	switch {
	case part == "entries" && name.Kind == ast.KindArrayBindingPattern:
		elements := name.AsBindingPattern().Elements.Nodes
		if len(elements) > 2 {
			return nil, l.notYet(name, "destructuring more than a key and a value")
		}
		for index, binding := range elements {
			if skipped(binding) {
				continue
			}
			bound := binding.AsBindingElement()
			if !ast.IsIdentifier(binding.Name()) || bound.Initializer != nil || bound.DotDotDotToken != nil {
				return nil, l.notYet(binding, "a destructured name that isn't plain")
			}
			local, declareLocalError := l.declareLocal(binding.Name())
			if declareLocalError != nil {
				return nil, declareLocalError
			}
			lowered.Pattern = append(lowered.Pattern, ir.Binding{Local: local, Field: strconv.Itoa(index)})
		}
	case part != "entries" && ast.IsIdentifier(name):
		var declareLocalError error
		if lowered.Local, declareLocalError = l.declareLocal(name); declareLocalError != nil {
			return nil, declareLocalError
		}
	default:
		return nil, l.notYet(
			name,
			"for...of over a map's "+part+" into this name (write [key, value], or iterate keys() or values())",
		)
	}
	var statementError error
	if lowered.Body, statementError = l.statement(node.AsForInOrOfStatement().Statement); statementError != nil {
		return nil, statementError
	}
	return []ir.Statement{lowered}, nil
}

// switchStatement preserves ordered case expression evaluation.
func (l *lowering) switchStatement(node *ast.Node) ([]ir.Statement, error) {
	statement := node.AsSwitchStatement()
	if enumSwitchError := l.enumSwitch(node); enumSwitchError != nil {
		return nil, enumSwitchError
	}
	value, expressionError := l.expression(statement.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	nullishNumeric := l.nullishNumericSwitch(statement, value.Type())
	storage, switchBindingsError := l.switchBindings(statement.CaseBlock)
	if switchBindingsError != nil {
		return nil, switchBindingsError
	}
	original := value
	held := -1
	if len(storage) > 0 || nullishNumeric {
		// The discriminant runs outside the case block's lexical environment.
		held = len(l.result.Locals)
		l.result.Locals = append(
			l.result.Locals,
			ir.Local{Name: "switch_value", Type: value.Type(), Function: l.functionIndex},
		)
		value = ir.Read{Local: held, Of: value.Type()}
	}
	lowered := ir.Switch{Value: value}
	groups := []switchGroup{}
	prefix := []ir.Statement{}
	identity := l.enumIdentity(l.checker.GetTypeAtLocation(statement.Expression))
	checkedDefault := l.numericEnum(identity) && l.enumSwitchCovered(node) && !l.enumDefaultUnreachable(node)
	var neverCheck ir.Statement
	if checkedDefault {
		if enumSwitchScrutineeGapError := l.enumSwitchScrutineeGap(
			statement.Expression,
		); enumSwitchScrutineeGapError != nil {
			return nil, enumSwitchScrutineeGapError
		}
		// The unmatched edge is never to the checker, including an implicit default. Hold the
		// scrutinee once so the check names the original value without repeating its effects.
		local := len(l.result.Locals)
		l.result.Locals = append(
			l.result.Locals,
			ir.Local{Name: "enum_switch_value", Type: value.Type(), Function: l.functionIndex},
		)
		prefix = append(prefix, ir.Declare{Local: local, Value: value})
		value = ir.Read{Local: local, Of: value.Type()}
		lowered.Value = value
		neverCheck = ir.Evaluate{Value: l.enumNeverCheck(statement.Expression, value, identity)}
		lowered.Default = []ir.Statement{neverCheck}
	}
	tests := []ir.Expression{}
	defaultPending := false
	for _, clause := range statement.CaseBlock.AsCaseBlock().Clauses.Nodes {
		isDefault := clause.Kind == ast.KindDefaultClause
		if isDefault &&
			len(tests) == 0 &&
			l.enumDefaultUnreachable(node) &&
			(len(groups) == 0 || switchBodyLeaves(groups[len(groups)-1].body)) {
			continue
		}
		if !isDefault {
			test, caseLabelError := l.caseLabel(clause.AsCaseOrDefaultClause().Expression)
			if caseLabelError != nil {
				return nil, caseLabelError
			}

			// Adamic, Nov 24 2026, #bbssdcy item 15: numeric switches may hold nullish
			// values and use numeric constants or undefined as labels. Other mixed storage stays out.
			compatible := test.Type() == value.Type()
			if nullishNumeric {
				compatible = nullishNumericLabel(test)
			}
			if !compatible {
				return nil, l.notYet(clause, "a case whose type differs from the switch's")
			}
			tests = append(tests, test)
		}
		body, statementsError := l.statements(clause.AsCaseOrDefaultClause().Statements.Nodes)
		if statementsError != nil {
			return nil, statementsError
		}
		defaultPending = defaultPending || isDefault
		if len(body) == 0 {
			// Empty labels enter the next body, including labels on either side of default.
			continue
		}
		groups = append(groups, switchGroup{tests: tests, body: body, isDefault: defaultPending})
		if defaultPending {
			lowered.Default = body
		}
		if len(tests) > 0 {
			// Default is a fallback position, but its grouped tests still compete in source order.
			lowered.Cases = append(lowered.Cases, ir.Case{Tests: tests, Body: body})
		}
		tests = []ir.Expression{}
		defaultPending = false
	}
	if len(tests) > 0 {
		// A trailing empty label matches and leaves the switch without running default.
		lowered.Cases = append(lowered.Cases, ir.Case{Tests: tests})
	}
	if len(tests) > 0 || defaultPending {
		groups = append(groups, switchGroup{tests: tests, isDefault: defaultPending})
	}
	result := []ir.Statement{lowered}
	if nullishNumeric {
		guard := len(l.result.Locals)
		l.result.Locals = append(
			l.result.Locals,
			ir.Local{Name: "switch_nullish", Type: ir.Boolean, Function: l.functionIndex},
		)
		prefix = append(prefix, ir.Declare{Local: guard, Value: ir.Binary{
			Operator: ir.Or, Left: ir.IsNull{Value: value}, Right: ir.IsUndefined{Value: value},
		}})
		nullish := ir.Read{Local: guard, Of: ir.Boolean}
		for _, group := range groups {
			for index, label := range group.tests {
				group.tests[index] = nullishNumericTest(value, nullish, label)
			}
		}
		result = l.fallthroughSwitch(ir.BooleanConstant{Value: true}, groups, neverCheck)
	} else if checkedDefault {
		result = l.fallthroughSwitch(value, groups, neverCheck)
	} else {
		for index, group := range groups {
			if (group.isDefault && len(group.tests) > 0) ||
				(index+1 < len(groups) && len(group.body) > 0 && !switchBodyLeaves(group.body)) {
				result = l.fallthroughSwitch(value, groups, nil)
				break
			}
		}
	}
	result = append(prefix, result...)
	if held >= 0 {
		body := []ir.Statement{ir.Declare{Local: held, Value: original}}
		body = append(body, storage...)
		body = append(body, result...)
		result = []ir.Statement{ir.Block{Body: body}}
	}
	return result, nil
}

// arrayMethod lowers array.push(value) and array.join(separator).
func (l *lowering) arrayMethod(node *ast.Node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	if name == "splice" && arraySpliceSpreads(node.AsCallExpression().Arguments.Nodes) {
		return l.arraySpliceArguments(node, receiver, node.AsCallExpression().Arguments.Nodes)
	}
	return l.arrayMethodArguments(node, receiver, name, node.AsCallExpression().Arguments.Nodes)
}

func (l *lowering) arrayMethodArguments(
	node *ast.Node,
	receiver *ast.Node,
	name string,
	written []*ast.Node,
) (ir.Expression, bool, error) {
	if created := ast.SkipParentheses(receiver); name == "fill" &&
		created.Kind == ast.KindNewExpression &&
		l.isLibraryGlobal(created.AsNewExpression().Expression, "Array") {
		return l.newArrayFilled(node, created)
	}
	readUnknown := name == "map" || name == "every" || name == "forEach"
	element, arrayElementTypeError := l.arrayElementType(receiver, readUnknown)
	if arrayElementTypeError != nil {
		return nil, true, arrayElementTypeError
	}
	array, expressionError := l.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	if name == "sort" {
		return l.arraySort(node, array, element)
	}
	if name == "map" {
		arguments := written
		if len(arguments) != 1 {
			return nil, true, l.notYet(node, "map with other than one callback")
		}
		callback, known, err := l.libraryMapCallback(arguments[0], receiver, element)
		if !known {
			callback, err = l.expression(arguments[0])
		}
		if err != nil {
			return nil, true, err
		}
		if callback.Type() != ir.Closure {
			return nil, true, l.notYet(arguments[0], "map with a callback that isn't a function")
		}
		result, elementTypeError := l.elementType(node)
		if elementTypeError != nil {
			return nil, true, elementTypeError
		}
		callbackType := int(l.concrete(l.checker.GetTypeAtLocation(arguments[0])).Id())
		if !known {
			var adaptArrayCallbackError error
			callback, callbackType, adaptArrayCallbackError = l.adaptArrayCallback(
				arguments[0],
				callback,
				[]ir.Type{element, ir.Number, ir.Array},
			)
			if adaptArrayCallbackError != nil {
				return nil, true, adaptArrayCallbackError
			}
		}
		check, viewArrayElementCheckError := l.viewArrayElementCheck(node, receiver)
		if viewArrayElementCheckError == nil && check == nil {
			l.recordViewArrayUse(node, array, "map")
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
		return l.arrayVisit(node, array, element, name)
	}
	if name == "reduce" {
		return l.arrayReduce(node, array, element)
	}
	if name == "concat" && element == ir.Array {
		// TypeScript says grid.concat(row) appends row as one element; JavaScript spreads any array it's
		// given, so the types and the program would disagree.
		return nil, true, l.notYet(node, "concat on an array of arrays")
	}
	arguments := []ir.Expression{}
	for _, argument := range written {
		lowered, expressionError := l.expression(argument)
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
				return nil, true, l.notYet(node, "slice with an index that isn't a number")
			}
		}
		if len(arguments) > 2 {
			return nil, true, l.notYet(node, "slice with more than two arguments")
		}
		l.recordViewArrayUse(node, array, "slice")
		return ir.ArraySlice{Array: array, Arguments: arguments, Element: element}, true, nil
	}
	if name == "push" {
		if len(arguments) != 1 {
			return nil, true, l.notYet(node, "push with other than one value")
		}
		return ir.ArrayPush{
			Array:   array,
			Value:   fit(arguments[0], element),
			Element: element,
			Site:    l.writeSite(receiver),
		}, true, nil
	}
	switch name {
	case "includes", "indexOf":
		if element == ir.Union {
			return nil, true, l.notYet(node, "searching boxed union array elements")
		}
		if len(arguments) != 1 {
			return nil, true, l.notYet(node, name+" with a starting index")
		}
		if arguments[0] = fit(arguments[0], element); arguments[0].Type() != element {
			return nil, true, l.notYet(node, name+" with a value of another type than the elements")
		}
		return ir.ArraySearch{
			Array:    array,
			Value:    arguments[0],
			Element:  element,
			Includes: name == "includes",
		}, true, nil
	case "at":
		if len(arguments) != 1 || arguments[0].Type() != ir.Number {
			return nil, true, l.notYet(node, "at with other than one number")
		}
		read, viewArrayIndexError := l.viewArrayIndex(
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
			return nil, true, l.notYet(node, "fill with other than a value of the elements' type")
		}
		fill := ir.ArrayFill{Array: array, Value: arguments[0], Element: element, Site: l.writeSite(receiver)}
		for index, bound := range arguments[1:] {
			if bound.Type() != ir.Number {
				return nil, true, l.notYet(node, "fill with a bound that isn't a number")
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
			return nil, true, l.notYet(node, "splice without a start and a count that are numbers")
		}
		splice := ir.ArraySplice{Array: array, Start: arguments[0], Element: element, Site: l.writeSite(receiver)}
		if len(arguments) > 1 {
			splice.Count = arguments[1]
			for _, item := range arguments[2:] {
				if item = fit(item, element); item.Type() != element {
					return nil, true, l.notYet(node, "splice inserting a value of another type than the elements")
				}
				splice.Items = append(splice.Items, item)
			}
		}
		return splice, true, nil
	case "concat":
		for index, argument := range arguments {
			if argument.Type() != ir.Array {
				return nil, true, l.notYet(node, "concat with a value that isn't an array (JavaScript appends it)")
			}
			if other, elementTypeError := l.elementType(written[index]); elementTypeError != nil || other != element {
				return nil, true, l.notYet(node, "concat of arrays of different elements")
			}
		}
		for _, argument := range arguments {
			l.recordViewArrayUse(node, argument, "concat")
		}
		return ir.ArrayConcat{Array: array, Others: arguments, Element: element}, true, nil
	}
	if element != ir.Number && element != ir.Boolean && element != ir.String && element != ir.MaybeNumber {
		// JavaScript writes an object as "[object Object]", a function as its source, and an array as
		// its own join, flattened; 0.1 has no use for any of that.
		return nil, true, l.notYet(node, "join on an array of objects, arrays, maps or functions")
	}
	separator := ir.Expression(ir.StringConstant{Index: l.constant(",")})
	if len(arguments) == 1 {
		arguments[0] = l.orDefault(written[0], arguments[0], ",")
		if arguments[0].Type() != ir.String {
			return nil, true, l.notYet(node, "join with a separator that isn't a string")
		}
		separator = arguments[0]
	} else if len(arguments) > 1 {
		return nil, true, l.notYet(node, "join with more than one argument")
	}
	return ir.ArrayJoin{Array: array, Separator: separator, Element: element}, true, nil
}

// arrayMethods are the array methods arrayMethod lowers, beside the visits.
var arrayMethods = map[string]bool{
	"push": true, "join": true, "slice": true, "sort": true, "map": true, "reduce": true,
	"includes": true, "indexOf": true, "at": true, "reverse": true, "concat": true, "splice": true,
	"fill": true,
}

// newArrayFilled lowers new Array(length).fill(value). new Array(length) alone is an array of holes,
// which 0.1 can't hold, so it lowers only filled, and filled whole.
func (l *lowering) newArrayFilled(node *ast.Node, created *ast.Node) (ir.Expression, bool, error) {
	element, elementTypeError := l.elementType(node)
	if elementTypeError != nil {
		return nil, true, elementTypeError
	}
	constructed := created.AsNewExpression().Arguments
	filled := node.AsCallExpression().Arguments.Nodes
	if constructed == nil || len(constructed.Nodes) != 1 || len(filled) != 1 {
		return nil, true, l.notYet(
			node,
			"new Array filled with other than one length and one value (a part left unfilled is a hole)",
		)
	}
	length, expressionError := l.expression(constructed.Nodes[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	value, expressionError := l.expression(filled[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	if value = fit(value, element); length.Type() != ir.Number || value.Type() != element {
		return nil, true, l.notYet(
			node,
			"new Array(length).fill(value) with a length that isn't a number or a value of another type",
		)
	}
	return ir.ArrayFill{Length: length, Value: value, Element: element}, true, nil
}

// visits are the array methods that call a function per element and look at what it returns.
var visits = map[string]struct{}{"forEach": {}, "filter": {}, "some": {}, "every": {}, "find": {}, "findIndex": {}}

// arrayVisit lowers forEach, filter, some, every, find, findIndex, findLast and findLastIndex.
// All but forEach decide by what the callback returns, which 0.1 requires to be a boolean:
// JavaScript would take any value's truthiness there, and 0.1 has none.
func (l *lowering) arrayVisit(
	node *ast.Node,
	array ir.Expression,
	element ir.Type,
	name string,
) (ir.Expression, bool, error) {
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) != 1 {
		return nil, true, l.notYet(node, name+" with other than one callback")
	}
	callback, expressionError := l.expression(arguments[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	if callback.Type() != ir.Closure {
		return nil, true, l.notYet(arguments[0], name+" with a callback that isn't a function")
	}
	signatures := l.checker.GetSignaturesOfType(l.checker.GetTypeAtLocation(arguments[0]), checker.SignatureKindCall)
	if len(signatures) != 1 {
		return nil, true, l.notYet(arguments[0], name+" with an overloaded callback")
	}
	claim := predicateOfSignature(l.checker, signatures[0])
	if claim != nil && claim.Type() != nil {
		// A predicate changes the receiver's flow type, never its stored elements.
		// Optional numbers and references keep their storage; boxed unions cannot become S[].
		if name == "every" && element == ir.Union {
			target, known := l.kept(l.concrete(claim.Type()))
			if known && target != element {
				return nil, true, &Refused{
					Where: l.program.Where(node),
					What:  "array element narrowing across a union layout is not yet sound",
					Fix:   "read the elements through the union type, or copy them into a new S[]",
				}
			}
		}
		if name == "filter" && element == ir.Union {
			target, known := l.kept(l.concrete(claim.Type()))
			if known && target != element {
				return nil, true, l.notYet(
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
			result, typeOfError := l.typeOf(node)
			if typeOfError != nil || result != ir.Maybe(element) {
				return nil, true, l.notYet(node, name+
					" predicate result representation conversion from "+
					typeName(ir.Maybe(element))+
					" to "+
					l.checker.TypeToString(l.checker.GetTypeAtLocation(node))+
					"; use a loop with an explicit narrowed result")
			}
		}
	}
	var returns ir.Type
	if result := l.checker.GetReturnTypeOfSignature(signatures[0]); result.Flags()&checker.TypeFlagsVoid == 0 {
		var isKnown bool
		if returns, isKnown = l.representation(result); !isKnown {
			return nil, true, l.notYet(arguments[0], name+" with a callback returning "+l.checker.TypeToString(result))
		}
	}
	if name != "forEach" && returns != ir.Boolean {
		return nil, true, &Refused{
			Where: l.program.Where(arguments[0]),
			What:  "a " + name + " callback that doesn't return a boolean",
			Fix:   "return a comparison, like word.length > 0: 0.1 has no truthiness",
		}
	}
	contract, _, arraySearchContractError := l.arraySearchContract(
		node,
		signatures[0],
		ir.ArrayVisit{Method: name, Array: array, Callback: callback, Element: element, Returns: returns},
	)
	if arraySearchContractError != nil {
		return nil, true, arraySearchContractError
	}
	visit := contract.(ir.ArrayVisit)
	first := element
	if visit.SearchFirst != 0 {
		first = visit.SearchFirst
	}
	callback, callbackType, adaptArrayCallbackError := l.adaptArrayCallback(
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
	visit.ElementCheck, viewArrayElementCheckError = l.viewArrayElementCheck(
		node,
		ast.SkipParentheses(node.AsCallExpression().Expression).AsPropertyAccessExpression().Expression,
	)
	if viewArrayElementCheckError == nil && visit.ElementCheck == nil {
		l.recordViewArrayUse(node, array, name)
	}
	if viewArrayElementCheckError != nil {
		return nil, true, viewArrayElementCheckError
	}
	return visit, true, nil
}

// arrayReduce lowers array.reduce(callback, initial). 0.1 requires the initial value (docs/0.1.md):
// without one, an empty array throws and a one-element array returns it without a call.
func (l *lowering) arrayReduce(node *ast.Node, array ir.Expression, element ir.Type) (ir.Expression, bool, error) {
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) == 1 {
		return nil, true, &Refused{
			Where: l.program.Where(node),
			What:  "reduce without an initial value",
			Fix:   "pass one, like reduce((sum, value) => sum + value, 0): without it, an empty array throws",
		}
	}
	if len(arguments) != 2 {
		return nil, true, l.notYet(node, "reduce with other than a callback and an initial value")
	}
	callback, expressionError := l.expression(arguments[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	if callback.Type() != ir.Closure {
		return nil, true, l.notYet(arguments[0], "reduce with a callback that isn't a function")
	}
	initial, expressionError := l.expression(arguments[1])
	if expressionError != nil {
		return nil, true, expressionError
	}
	result, typeOfError := l.typeOf(node)
	if typeOfError != nil {
		return nil, true, typeOfError
	}
	initial = fit(initial, result)
	if result != initial.Type() || slotless(result) {
		return nil, true, l.notYet(node, "reduce to a "+l.checker.TypeToString(l.checker.GetTypeAtLocation(node)))
	}
	callback, callbackType, adaptArrayCallbackError := l.adaptArrayCallback(
		arguments[0],
		callback,
		[]ir.Type{result, element, ir.Number, ir.Array},
	)
	if adaptArrayCallbackError != nil {
		return nil, true, adaptArrayCallbackError
	}
	// The receiver as the dispatch found it, past parentheses: (xs.reduce)(f, 0) is xs.reduce(f, 0).
	receiver := ast.SkipParentheses(node.AsCallExpression().Expression).AsPropertyAccessExpression().Expression
	check, viewArrayElementCheckError := l.viewArrayElementCheck(node, receiver)
	if viewArrayElementCheckError == nil && check == nil {
		l.recordViewArrayUse(node, array, "reduce")
	}
	// What the callback is handed, for graphFlows to judge when its targets are Unknown: Initial as the
	// accumulator, the reduce's own type, and the array (#x490w4a).
	initialTypeID := l.argumentTypeID(arguments[1], l.checker.GetTypeAtLocation(node))
	arrayTypeID := l.argumentTypeID(receiver)
	return ir.ArrayReduce{
		Array:         array,
		Callback:      callback,
		Initial:       initial,
		Element:       element,
		Result:        result,
		CallbackType:  callbackType,
		ElementCheck:  check,
		InitialTypeID: initialTypeID,
		ArrayTypeID:   arrayTypeID,
	}, true, viewArrayElementCheckError
}

// mapTypes is a Map's key and value representations. 0.1's maps have string or number keys.
func (l *lowering) mapTypes(node *ast.Node) (ir.Type, ir.Type, error) {
	arguments := l.typeArguments(l.intrinsicReceiverType(node))
	if len(arguments) != 2 {
		return 0, 0, l.notYet(node, "a Map whose key and value types aren't known")
	}
	key, keyKnown := l.representation(arguments[0])
	value, valueKnown := l.kept(arguments[1])
	// never has no inhabitant to store. Empty maps can still be observed through
	// size or a readonly wider view; an unused object slot supplies storage only.
	if arguments[0].Flags()&checker.TypeFlagsNever != 0 {
		key, keyKnown = ir.Object, true
	}
	if arguments[1].Flags()&checker.TypeFlagsNever != 0 {
		value, valueKnown = ir.Object, true
	}
	if !keyKnown || !l.mapKeyableType(arguments[0], key) {
		return 0, 0, l.notYet(
			node,
			"a Map whose keys aren't strings, numbers, booleans, objects, arrays, maps or functions",
		)
	}
	// number | undefined is held in a value's one slot packed (native/slots.go).
	// Box mixed unions, including null and undefined, in the existing Union slot.
	// Reference arms use ordinary Map ownership. Keep erased and Weak arms
	// outside the nullable extension, since a Union cannot hold a weak slot.
	boxed := value == ir.Union && arguments[1].Flags()&(checker.TypeFlagsUnknown|checker.TypeFlagsNonPrimitive) == 0
	if boxed && l.includesNull(arguments[1]) {
		weak, _ := l.keepsWeak(arguments[1])
		boxed = !weak && !dynamicObjectType(arguments[1])
	}
	if !valueKnown || (slotless(value) && !boxed) {
		return 0, 0, l.notYet(node, "a Map of "+l.checker.TypeToString(arguments[1]))
	}
	return key, value, nil
}

// newExpression lowers new Map(), and new Map([[key, value], ...]) with its pairs written out, which
// is what the array of pairs means.
func (l *lowering) newExpression(node *ast.Node) (ir.Expression, error) {
	l.inspectorRecordBuiltUse(node)
	if value, found, nodeFsFileDateError := l.nodeFSFileDate(node); found {
		return value, nodeFsFileDateError
	}
	if value, handled, foreignNewError := l.foreignNew(node); handled {
		return value, foreignNewError
	}
	if l.isLibraryGlobal(node.AsNewExpression().Expression, "RegExp") {
		return l.regexConstant(node)
	}
	if l.isIntlCollator(node.AsNewExpression().Expression) {
		return l.intlCollatorNew(node)
	}
	created := node.AsNewExpression()
	if declaration, isClass := l.classes[l.symbol(ast.SkipParentheses(created.Expression))]; isClass {
		return l.construct(node, declaration)
	}
	if l.isLibraryGlobal(created.Expression, "Set") {
		return l.newSet(node)
	}
	if l.isLibraryGlobal(created.Expression, "WeakSet") || l.isLibraryGlobal(created.Expression, "WeakMap") {
		return l.newWeakCollection(node)
	}
	if l.errorClass(node) != "" {
		return l.newError(node)
	}
	if !l.isLibraryGlobal(created.Expression, "Map") {
		if value, handled, newClassValueError := l.newClassValue(node); handled {
			return value, newClassValueError
		}
		return nil, l.notYet(node, "new "+describe(created.Expression))
	}
	key, value, mapTypesError := l.mapTypes(node)
	if mapTypesError != nil {
		return nil, mapTypesError
	}
	lowered := ir.MapNew{Key: key, Value: value}
	if created.Arguments == nil || len(created.Arguments.Nodes) == 0 {
		return lowered, nil
	}
	if len(created.Arguments.Nodes) != 1 {
		return nil, l.notYet(node, "new Map with more than one argument")
	}
	pairs := ast.SkipParentheses(created.Arguments.Nodes[0])
	if l.libraryEmptyCollectionArgument(pairs) {
		return lowered, nil
	}
	if !writtenOut(pairs) {
		// Pairs from anywhere else: an array of them, another Map, its entries() (collections.go).
		return l.newMapFrom(node, pairs, key, value)
	}
	for _, pair := range pairs.AsArrayLiteralExpression().Elements.Nodes {
		pair = ast.SkipParentheses(pair)
		if pair.Kind != ast.KindArrayLiteralExpression || len(pair.AsArrayLiteralExpression().Elements.Nodes) != 2 {
			return nil, l.notYet(pair, "a Map entry that isn't [key, value] written out")
		}
		elements := pair.AsArrayLiteralExpression().Elements.Nodes
		entryKey, expressionError := l.expression(elements[0])
		if expressionError != nil {
			return nil, expressionError
		}
		entryValue, expressionError := l.expression(elements[1])
		if expressionError != nil {
			return nil, expressionError
		}
		// A number, or undefined, where number | undefined goes is made that pair.
		entryKey = fit(entryKey, key)
		entryValue = l.fitMapValue(elements[1], entryValue, value)
		if entryKey.Type() != key || entryValue.Type() != value {
			return nil, l.notYet(pair, "a Map entry whose key or value is of another type than the Map's")
		}
		lowered.Entries = append(lowered.Entries, [2]ir.Expression{entryKey, entryValue})
	}
	return lowered, nil
}

// fitMapValue preserves null when a legacy nullable reference enters a boxed Map slot.
func (l *lowering) fitMapValue(node *ast.Node, value ir.Expression, to ir.Type) ir.Expression {
	if _, literalNull := value.(ir.Null); !literalNull &&
		to == ir.Union &&
		value != nil &&
		value.Type() != ir.Union &&
		value.Type().IsReference() {
		proven := l.concrete(l.checker.GetTypeAtLocation(node))
		if l.includesNull(proven) && !l.includesUndefined(proven) {
			return l.boxNullableReference(value)
		}
	}
	return fit(value, to)
}

// writtenOut reports whether a new Map's argument is its pairs written out: an array literal of
// [key, value] literals, each set in order as written.
func writtenOut(pairs *ast.Node) bool {
	if pairs.Kind != ast.KindArrayLiteralExpression {
		return false
	}
	for _, pair := range pairs.AsArrayLiteralExpression().Elements.Nodes {
		pair = ast.SkipParentheses(pair)
		if pair.Kind != ast.KindArrayLiteralExpression || len(pair.AsArrayLiteralExpression().Elements.Nodes) != 2 {
			return false
		}
		for _, element := range pair.AsArrayLiteralExpression().Elements.Nodes {
			if element.Kind == ast.KindSpreadElement || element.Kind == ast.KindOmittedExpression {
				return false
			}
		}
	}
	return true
}

// mapMethod lowers map.get, set, has and delete.
func (l *lowering) mapMethod(node *ast.Node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	key, value, mapTypesError := l.mapTypes(receiver)
	if mapTypesError != nil {
		return nil, true, mapTypesError
	}
	object, expressionError := l.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	written := node.AsCallExpression().Arguments.Nodes
	arguments := []ir.Expression{}
	for _, argument := range written {
		lowered, expressionError := l.expression(argument)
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
		arguments[1] = l.fitMapValue(written[1], arguments[1], value)
	}
	if len(arguments) != want || arguments[0].Type() != key || (name == "set" && arguments[1].Type() != value) {
		return nil, true, l.notYet(node, "map."+name+" with arguments of other types")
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
			Site:      l.writeSite(receiver),
		}, true, nil
	case "has":
		return ir.MapHas{Map: object, Key: arguments[0], KeyType: key}, true, nil
	}
	return ir.MapDelete{Map: object, Key: arguments[0], KeyType: key}, true, nil
}

// stringMethod lowers string.trim() and string.charCodeAt(index).
func (l *lowering) stringMethod(node *ast.Node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	value, expressionError := l.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	arguments := node.AsCallExpression().Arguments.Nodes
	if name == "trim" {
		if len(arguments) != 0 {
			return nil, true, l.notYet(node, "trim with arguments")
		}
		return ir.Trim{Value: value}, true, nil
	}
	index := ir.Expression(ir.NumberConstant{Value: 0})
	if len(arguments) > 1 {
		return nil, true, l.notYet(node, "charCodeAt with more than one argument")
	}
	if len(arguments) == 1 {
		if index, expressionError = l.expression(arguments[0]); expressionError != nil {
			return nil, true, expressionError
		}
		if index.Type() != ir.Number {
			return nil, true, l.notYet(node, "charCodeAt with an index that isn't a number")
		}
	}
	return ir.CharCodeAt{Value: value, Index: index}, true, nil
}

// shorthand lowers the value of { value }. The name there is the field's, and asked for its symbol
// the checker gives the field; the variable it reads is a separate question.
//
// It reads the name as a local and never passes value, so a relation rule 3300 let cross as a view at the
// name (relation_views.go) would cross here raw. It refuses in that rule's words instead, on every
// lowering, so no other lowering's view of the same name can stand for this one (Compiler's gate on
// #0b9xqhh, relation_views.mutants.md).
func (l *lowering) shorthand(property *ast.Node) (ir.Expression, error) {
	if entry, recorded := l.relationViews[property.Name()]; recorded {
		return nil, l.optionalWideningRefusal(entry.refused, &entry.hidden)
	}
	if value, known, nodeProcessValueError := l.nodeProcessValue(property.Name()); known {
		return value, nodeProcessValueError
	}
	if value, known, nodeTimerValueError := l.nodeTimerValue(property.Name()); known {
		return value, nodeTimerValueError
	}
	symbol := l.checker.GetShorthandAssignmentValueSymbol(property)
	if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
		symbol = l.checker.GetAliasedSymbol(symbol)
	}
	if symbol != nil {
		symbol = l.checker.GetExportSymbolOfSymbol(symbol)
	}
	// A nested declaration's value goes the way its name written alone goes: a nested generator, a
	// generic function or an overload set stops (#z5d0jye), and a read from another function takes
	// the group's canonical closure.
	if value, handled, nestedReferenceOfError := l.nestedReferenceOf(property, symbol); handled {
		return value, nestedReferenceOfError
	}
	local, isLocal := l.locals[symbol]
	if !isLocal {
		if target, isFunction := l.functions[symbol]; isFunction {
			if signatureTrapError := l.signatureTrap(property, symbol); signatureTrapError != nil {
				return nil, signatureTrapError
			}
			return l.functionValue(property, target)
		}
		return nil, l.notYet(property, "reading "+property.Name().Text())
	}
	l.touch(local)
	of := l.result.Locals[local].Type
	if censusFieldSlotless(of) {
		return nil, l.notYet(property, "a field from a "+typeName(of)+" variable")
	}
	read := ir.Read{Local: local, Of: of, Checked: l.checked(local)}
	if identity := l.enumNeverIdentity(property.Name(), map[*ast.Node]bool{}); identity != nil {
		if enumNeverReadGapError := l.enumNeverReadGap(property.Name()); enumNeverReadGapError != nil {
			return nil, enumNeverReadGapError
		}
		return l.enumNeverCheck(property.Name(), read, identity), nil
	}
	making, neverReadError := l.neverRead(property.Name())
	if neverReadError != nil {
		return nil, neverReadError
	}
	if making != nil {
		return l.neverReadTrap(property.Name(), read, making), nil
	}
	return read, nil
}

// stringMethods are the string methods stringCall lowers: the types of their arguments, and how many
// may be left out, each filled in with JavaScript's default.
var stringMethods = map[string]struct {
	arguments []ir.Type
	optional  int
}{
	"slice":       {[]ir.Type{ir.Number, ir.Number}, 2},
	"codePointAt": {[]ir.Type{ir.Number}, 1},
	"padStart":    {[]ir.Type{ir.Number, ir.String}, 1},
	"padEnd":      {[]ir.Type{ir.Number, ir.String}, 1},
	"repeat":      {[]ir.Type{ir.Number}, 0},
	"indexOf":     {[]ir.Type{ir.String, ir.Number}, 1},
	"includes":    {[]ir.Type{ir.String, ir.Number}, 1},
	"startsWith":  {[]ir.Type{ir.String}, 0},
	"endsWith":    {[]ir.Type{ir.String}, 0},
	"split":       {[]ir.Type{ir.String}, 0},
	"lastIndexOf": {[]ir.Type{ir.String}, 0},
	"trimStart":   {nil, 0},
	"trimEnd":     {nil, 0},
	"toUpperCase": {nil, 0},
	"toLowerCase": {nil, 0},
	"normalize":   {[]ir.Type{ir.String}, 1},
	"at":          {[]ir.Type{ir.Number}, 0},
	// A pattern that's a string, and a replacement that's a string: a regular expression or a
	// function there isn't a string, and stays not yet.
	"replace":    {[]ir.Type{ir.String, ir.String}, 0},
	"replaceAll": {[]ir.Type{ir.String, ir.String}, 0},
}

func (l *lowering) stringCall(node *ast.Node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	shape := stringMethods[name]
	value, expressionError := l.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	written := node.AsCallExpression().Arguments.Nodes
	if name == "slice" || name == "lastIndexOf" {
		return l.libraryStringMethod(node, value, name, written)
	}
	if len(written) > len(shape.arguments) || len(written) < len(shape.arguments)-shape.optional {
		return nil, true, l.notYet(node, name+" with these arguments")
	}
	arguments := []ir.Expression{}
	for index, argument := range written {
		lowered, expressionError := l.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if fallback, isOptional := optionalStrings[name][index]; isOptional {
			lowered = l.orDefault(argument, lowered, fallback)
		}
		if lowered.Type() != shape.arguments[index] {
			return nil, true, l.notYet(argument, "a "+typeName(lowered.Type())+" argument to "+name)
		}
		arguments = append(arguments, lowered)
	}
	// JavaScript's defaults: codePointAt() is position 0, and padStart's fill is a space. slice's end
	// stays missing, which is different from any number, so the emitter is told how many were given.
	switch {
	case name == "codePointAt" && len(arguments) == 0:
		arguments = append(arguments, ir.NumberConstant{Value: 0})
	case (name == "padStart" || name == "padEnd") && len(arguments) == 1:
		arguments = append(arguments, ir.StringConstant{Index: l.constant(" ")})
	case name == "normalize" && len(arguments) == 0:
		arguments = append(arguments, ir.StringConstant{Index: l.constant("NFC")})
	}
	return ir.StringCall{Method: name, Value: value, Arguments: arguments}, true, nil
}

// arraySort lowers array.sort(comparator). 0.1 requires the comparator (the default sorts numbers as
// strings), and stage 0 takes one of the module's functions by name.
func (l *lowering) arraySort(node *ast.Node, array ir.Expression, element ir.Type) (ir.Expression, bool, error) {
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) == 0 {
		return nil, true, &Refused{
			Where: l.program.Where(node),
			What:  "sort without a comparator",
			Fix:   "pass one: the default compares numbers as strings, so [10, 9, 1].sort() is [1, 10, 9]",
		}
	}
	// The comparator is handed elements no read checks, so a keyed receiver stops (road B,
	// overloadGuardedEscape). toSorted's comparator comes here too.
	if callee := ast.SkipParentheses(
		node.AsCallExpression().Expression,
	); callee.Kind == ast.KindPropertyAccessExpression {
		if overloadGuardedEscapeError := l.overloadGuardedEscape(
			node,
			callee.AsPropertyAccessExpression().Expression,
			"a comparator",
		); overloadGuardedEscapeError != nil {
			return nil, true, overloadGuardedEscapeError
		}
	}
	comparator := ast.SkipParentheses(arguments[0])
	function, isFunction := l.functions[l.symbol(comparator)]
	if signatureTrapError := l.signatureTrap(
		comparator,
		l.symbol(comparator),
	); ast.IsIdentifier(comparator) && isFunction && signatureTrapError != nil {
		return nil, true, signatureTrapError
	}
	if !ast.IsIdentifier(comparator) || !isFunction {
		// A function value: an arrow, or a variable holding one.
		callback, expressionError := l.expression(comparator)
		if expressionError != nil {
			return nil, true, expressionError
		}
		proven := l.checker.GetTypeAtLocation(comparator)
		optional := false
		// Only a written array.sort, never the builtin toSorted, whose comparator rules are its own (library_array.go).
		callee := ast.SkipParentheses(node.AsCallExpression().Expression)
		sorting := ast.IsPropertyAccessExpression(callee) && callee.AsPropertyAccessExpression().Name().Text() == "sort"
		if sorting && proven.Flags()&checker.TypeFlagsUnion != 0 && len(proven.Types()) == 2 {
			undefined, _, present, plain := l.plainNullish(proven)
			if plain && undefined && len(present) == 1 {
				proven, optional = present[0], true
			}
		}
		signatures := l.checker.GetSignaturesOfType(proven, checker.SignatureKindCall)
		if callback.Type() != ir.Closure || len(signatures) != 1 {
			return nil, true, l.notYet(comparator, "a comparator that isn't a function")
		}
		if returns, _ := l.representation(l.checker.GetReturnTypeOfSignature(signatures[0])); returns != ir.Number {
			return nil, true, l.notYet(comparator, "a comparator that doesn't return a number")
		}
		var body []ir.Statement
		if optional {
			// Keep receiver evaluation before the comparator, even on the stop path.
			receiver := l.libraryLocal(l.functionIndex, "sort_receiver", ir.Array)
			read := l.libraryLocal(l.functionIndex, "sort_comparator", ir.Closure)
			body = []ir.Statement{
				ir.Declare{Local: receiver.Local, Value: array},
				ir.Declare{Local: read.Local, Value: callback},
				ir.If{Condition: ir.IsUndefined{Value: read}, Then: []ir.Statement{
					ir.Panic{Message: ir.StringConstant{Index: l.constant(ir.SortWithoutComparatorStop)}},
				}},
			}
			array, callback = receiver, read
		}
		callback, callbackType, adaptArrayCallbackForTypeError := l.adaptArrayCallbackForType(
			comparator,
			callback,
			[]ir.Type{element, element},
			proven,
		)
		if adaptArrayCallbackForTypeError != nil {
			return nil, true, adaptArrayCallbackForTypeError
		}
		result := ir.ArraySort{Array: array, Callback: callback, Element: element, CallbackType: callbackType}
		if optional {
			return ir.Effects{Body: body, Result: result}, true, nil
		}
		return result, true, nil
	}
	// A comparator taken by name is its set as a value, never a call the checker resolved to one overload,
	// so an overload set with an unserved overload stops here in its whole set's words (#4czdn4q).
	if callbackOverloadSetStopError := l.callbackOverloadSetStop(
		comparator,
		l.symbol(comparator),
	); callbackOverloadSetStopError != nil {
		return nil, true, callbackOverloadSetStopError
	}
	declared := l.result.Functions[function]
	if declared.Returns == ir.Number &&
		len(declared.Parameters) == 2 &&
		(l.result.Locals[declared.Parameters[0]].Type != element ||
			l.result.Locals[declared.Parameters[1]].Type != element) {
		callback, expressionError := l.expression(comparator)
		if expressionError != nil {
			return nil, true, expressionError
		}
		callback, callbackType, adaptArrayCallbackError := l.adaptArrayCallback(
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
		l.result.Locals[declared.Parameters[0]].Type != element ||
		l.result.Locals[declared.Parameters[1]].Type != element {
		return nil, true, l.notYet(comparator, "a comparator that doesn't take two elements and return a number")
	}
	return ir.ArraySort{Array: array, Comparator: function, Element: element}, true, nil
}

// elementAccess lowers array[index], string[index], and tuple[index] with a constant index: the
// tuple's field of that name.
func (l *lowering) elementAccess(node *ast.Node) (ir.Expression, error) {
	l.inspectorRecordBuiltUse(node)
	if value, found, nodeEnvironmentReadError := l.nodeEnvironmentRead(node); found {
		return value, nodeEnvironmentReadError
	}
	if value, found, nodePlatformReadError := l.nodePlatformRead(node); found {
		return value, nodePlatformReadError
	}
	access := node.AsElementAccessExpression()
	index := ast.SkipParentheses(access.ArgumentExpression)
	if l.inheritedLibraryMember(node) &&
		!l.iteratorResultField(access.Expression, l.memberSymbol(node)) &&
		!l.regexRuntimeProperty(access.Expression, index.Text()) {
		return nil, l.prototypeRead(node, index.Text())
	}
	// A guarded chain's root indexes as a plain read: its guard tested the receiver (optional_chain.go).
	optional := l.questionDot(node)
	if !optional && l.inOptionalChain(node) {
		return l.optionalIndexContinuation(node)
	}
	object, expressionError := l.expression(access.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if object.Type() == ir.Object && l.regexGroups(access.Expression) {
		if index.Kind != ast.KindStringLiteral {
			return nil, l.notYet(node, "a computed named-group key")
		}
		of, typeOfError := l.typeOf(node)
		if typeOfError != nil {
			return nil, typeOfError
		}
		if of != ir.String && of != ir.Object {
			return nil, l.notYet(node, "a named-group key with an Object-prototype type")
		}
		return ir.RegExpGroup{Object: object, Name: index.Text(), Of: of, Optional: optional}, nil
	}
	if value, handled, nodeArrayTupleReadError := l.nodeArrayTupleRead(node, object, optional); handled {
		return value, nodeArrayTupleReadError
	}
	if optional && (object.Type() == ir.Array || object.Type() == ir.String || object.Type().IsTypedArray()) {
		return l.optionalIndex(node, object)
	}
	if optional && object.Type() != ir.Object {
		return nil, l.notYet(node, "?.[] on a "+typeName(object.Type()))
	}
	if object.Type() == ir.String {
		position, expressionError := l.expression(access.ArgumentExpression)
		if expressionError != nil {
			return nil, expressionError
		}
		if position.Type() != ir.Number {
			return nil, l.notYet(node, "a string index that isn't a number")
		}
		return ir.StringIndex{Value: object, Index: position}, nil
	}
	if object.Type() == ir.Array {
		element, readElementTypeError := l.readElementType(access.Expression)
		if readElementTypeError != nil {
			return nil, readElementTypeError
		}
		position, expressionError := l.expression(access.ArgumentExpression)
		if expressionError != nil {
			return nil, expressionError
		}
		if position.Type() != ir.Number {
			return nil, l.notYet(node, "an array index that isn't a number")
		}
		read, viewArrayIndexError := l.viewArrayIndex(
			node,
			access.Expression,
			ir.ArrayIndex{Array: object, Index: position, Element: element, Optional: optional},
		)
		if viewArrayIndexError != nil {
			return nil, viewArrayIndexError
		}
		return l.defined(node, read), nil
	}
	if object.Type() == ir.Object {
		if value, handled, indexedTupleReadError := l.indexedTupleRead(node, object); handled {
			return value, indexedTupleReadError
		}
	}
	// A guarded optional chain's receiver is the tuple or object that's there (optional_chain.go).
	if object.Type() == ir.Object && !optional && !checker.IsTupleType(l.optionalChainOperandType(access.Expression)) {
		if value, handled, viewKeyedReadError := l.viewKeyedRead(node, object); handled {
			return value, viewKeyedReadError
		}
		return l.finiteElementRead(node, object)
	}
	// pairs[0]?.[0]: the tuple may be missing, and the read is undefined then (collections.go).
	if optional {
		return l.optionalTupleElement(node, object, index)
	}
	if object.Type() != ir.Object ||
		index.Kind != ast.KindNumericLiteral ||
		!checker.IsTupleType(l.optionalChainOperandType(access.Expression)) {
		return nil, l.notYet(node, describe(node))
	}
	of, typeOfError := l.typeOf(node)
	stored := of
	if elements := l.typeArguments(l.optionalChainOperandType(access.Expression)); typeOfError == nil {
		if position, convertError := strconv.Atoi(
			index.Text(),
		); convertError == nil && position >= 0 && position < len(elements) {
			if declared, known := l.representation(
				elements[position],
			); known && (declared == ir.Weak || declared == ir.Union) {
				stored = declared
			}
		}
	}
	if typeOfError != nil {
		return nil, typeOfError
	}
	if !boxedSlot(stored) {
		return nil, l.notYet(node, "a tuple element of type "+typeName(stored))
	}
	property := ir.Property{Object: object, Name: index.Text(), Of: stored}
	receiver := l.optionalChainOperandType(access.Expression)
	if position, parseError := strconv.Atoi(index.Text()); parseError == nil {
		elements := l.typeArguments(receiver)
		if position >= 0 && position < len(elements) {
			property.ViewTypeID = l.viewTypeID(elements[position])
			property.ViewContract = l.result.ViewContractTypes[property.ViewTypeID]
			property.ViewReceiverTypeID = l.viewFieldReceiverTypeID(node, receiver)
			property.ViewType = l.checker.TypeToString(elements[position])
			property.ViewAllowed = l.viewLiterals(elements[position])
			property.View = sourceExpression(node)
			property.ViewWhere = l.program.Where(node)
		}
	}
	if stored == ir.Union && of != stored {
		return ir.Narrow{Value: property, To: of}, nil
	}
	return property, nil
}

// setIndex lowers array[index] = value, as a statement, and object[key] = value with a finite key, a
// fixed object's field (finiteElementWrite). A tuple's element keeps its stop: it's held as the read
// path holds it (elementAccess), not as a declared field.
func (l *lowering) setIndex(target *ast.Node, valueNode *ast.Node) ([]ir.Statement, error) {
	if body, handled, entriesRecordWriteError := l.entriesRecordWrite(target, valueNode); handled {
		return body, entriesRecordWriteError
	}
	access := target.AsElementAccessExpression()
	array, expressionError := l.expression(access.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if array.Type() == ir.Object && !checker.IsTupleType(l.checker.GetTypeAtLocation(access.Expression)) {
		return l.finiteElementWrite(target, array, valueNode)
	}
	// A Buffer is held as a Uint8Array, but its write isn't a typed SetIndex, which panics out of bounds:
	// buffer_set drops it silently, as Node does.
	if l.nodeBufferType(l.checker.GetTypeAtLocation(access.Expression), "Buffer") {
		index, expressionError := l.expression(access.ArgumentExpression)
		if expressionError != nil {
			return nil, expressionError
		}
		if index.Type() != ir.Number {
			return nil, l.notYet(target, "an array index that isn't a number")
		}
		value, expressionError := l.expression(valueNode)
		if expressionError != nil {
			return nil, expressionError
		}
		if value.Type() != ir.Number {
			return nil, l.notYet(valueNode, "a Buffer write of a non-number")
		}
		return []ir.Statement{ir.Evaluate{Value: ir.NodeBufferCall{
			Function:  "buffer_set",
			Arguments: []ir.Expression{array, index, value},
			Returns:   ir.Number,
		}}}, nil
	}
	if array.Type() != ir.Array {
		return nil, l.notYet(target, "assigning an element of a "+typeName(array.Type()))
	}
	element, elementTypeError := l.elementType(access.Expression)
	if elementTypeError != nil {
		return nil, elementTypeError
	}
	index, expressionError := l.expression(access.ArgumentExpression)
	if expressionError != nil {
		return nil, expressionError
	}
	if index.Type() != ir.Number {
		return nil, l.notYet(target, "an array index that isn't a number")
	}
	value, expressionError := l.expression(valueNode)
	if expressionError != nil {
		return nil, expressionError
	}
	return []ir.Statement{ir.SetIndex{
		Array:   array,
		Index:   index,
		Value:   fit(value, element),
		Element: element,
		Site:    l.writeSite(access.Expression),
	}}, nil
}

// stringFromCodes lowers String.fromCharCode(...) and String.fromCodePoint(...), each argument a
// number, evaluated in order.
func (l *lowering) stringFromCodes(node *ast.Node, codePoints bool) (ir.Expression, bool, error) {
	return l.stringFromCodesArguments(node, codePoints, node.AsCallExpression().Arguments.Nodes)
}

func (l *lowering) stringFromCodesArguments(
	node *ast.Node,
	codePoints bool,
	written []*ast.Node,
) (ir.Expression, bool, error) {
	lowered := ir.StringFromCodes{CodePoints: codePoints}
	if hasSpread(node) {
		spread, spreadNumbersError := l.spreadNumbers(node)
		if spreadNumbersError != nil {
			return nil, true, spreadNumbersError
		}
		lowered.Spread = spread
		return lowered, true, nil
	}
	for _, argument := range written {
		if argument.Kind == ast.KindSpreadElement {
			return nil, true, l.notYet(
				argument,
				"a spread argument to String."+node.AsCallExpression().Expression.Name().Text(),
			)
		}
		value, expressionError := l.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if value.Type() != ir.Number {
			return nil, true, l.notYet(
				argument,
				"a "+typeName(value.Type())+" argument to String."+node.AsCallExpression().Expression.Name().Text(),
			)
		}
		lowered.Codes = append(lowered.Codes, value)
	}
	return lowered, true, nil
}

// tupleType is the tuple type an array literal makes, from the checker or from where it's written
// (return ['a', 1] in a function returning [string, number]), or nil when it makes an array.
func (l *lowering) tupleType(node *ast.Node) *checker.Type {
	// The tuple it's written into first: [5] written into [number, string?] is that tuple, with its
	// second element undefined, though the literal's own type is [number].
	if contextual := l.slotType(
		node,
	); contextual != nil && checker.IsTupleType(contextual) && l.everyKnown(l.checker.GetTypeArguments(contextual)) {
		// (Under as const the contextual tuple's elements are any, and the literal's own type says
		// how they're held.)
		return contextual
	}
	if made := l.checker.GetTypeAtLocation(node); checker.IsTupleType(made) {
		return made
	}
	return nil
}

// tupleLiteral lowers [a, b] where it makes a tuple: an object whose fields are named "0", "1", ...,
// as a tuple's elements are read (elementAccess) and destructured (destructure, and for...of), each
// made what its element's type holds. A literal with as many elements as its tuple has is lowered;
// one leaving out an optional element, or spreading, is not yet.
func (l *lowering) tupleLiteral(node *ast.Node, tuple *checker.Type) (ir.Expression, error) {
	items := node.AsArrayLiteralExpression().Elements.Nodes
	elements := l.checker.GetTypeArguments(tuple)
	if len(items) > len(elements) {
		return nil, l.notYet(node, "a tuple literal with more values than its tuple has elements")
	}
	literal := ir.ObjectLiteral{Tuple: true}
	// An optional element left out is undefined, a field of its own, as tuple[index] reads it.
	missing := []ir.Field{}
	for index := len(items); index < len(elements); index++ {
		of, isKnown := l.representation(elements[index])
		if !isKnown || !boxedSlot(of) || !l.includesUndefined(elements[index]) || !(of.IsMaybe() || of.IsReference()) {
			return nil, l.notYet(
				node,
				"a tuple literal leaving out an element of type "+l.checker.TypeToString(elements[index]),
			)
		}
		missing = append(missing, ir.Field{Name: strconv.Itoa(index), Value: fit(ir.Undefined{}, of)})
	}
	for index, item := range items {
		if item.Kind == ast.KindSpreadElement || item.Kind == ast.KindOmittedExpression {
			return nil, l.notYet(item, describe(item)+" in a tuple literal")
		}
		of, isKnown := l.representation(elements[index])
		if !isKnown || !boxedSlot(of) {
			return nil, l.notYet(item, "a tuple element of type "+l.checker.TypeToString(elements[index]))
		}
		value, expressionError := l.expression(item)
		if expressionError != nil {
			return nil, expressionError
		}
		if value = fit(value, of); value.Type() != of {
			if _, isUndefined := value.(ir.Undefined); !isUndefined || !of.IsReference() {
				return nil, l.notYet(item, "a tuple element of another type than its tuple's")
			}
		}
		literal.Fields = append(
			literal.Fields,
			ir.Field{Name: strconv.Itoa(index), Value: value, Nullish: l.fieldNullish(item, value)},
		)
	}
	literal.Fields = append(literal.Fields, missing...)
	return literal, nil
}

// hasSpread reports whether a call spreads an argument: Math.max(...values).
func hasSpread(call *ast.Node) bool {
	for _, argument := range call.AsCallExpression().Arguments.Nodes {
		if argument.Kind == ast.KindSpreadElement {
			return true
		}
	}
	return false
}

// spreadNumbers lowers a call's arguments, some of them spread, as the array of numbers they spell,
// evaluated in order, as [a, ...values, b] is.
func (l *lowering) spreadNumbers(call *ast.Node) (ir.Expression, error) {
	literal := ir.ArrayLiteral{Element: ir.Number}
	for _, argument := range call.AsCallExpression().Arguments.Nodes {
		spread := argument.Kind == ast.KindSpreadElement
		item := argument
		if spread {
			item = ast.SkipParentheses(argument.AsSpreadElement().Expression)
		}
		if spread && item.Kind == ast.KindArrayLiteralExpression {
			// ...[3, 4] is its elements, each an argument (the checker may type the literal a tuple).
			for _, element := range item.AsArrayLiteralExpression().Elements.Nodes {
				if element.Kind == ast.KindSpreadElement || element.Kind == ast.KindOmittedExpression {
					return nil, l.notYet(element, describe(element)+" in an array spread into a call")
				}
				value, expressionError := l.expression(element)
				if expressionError != nil {
					return nil, expressionError
				}
				if value.Type() != ir.Number {
					return nil, l.notYet(element, "a "+typeName(value.Type())+" argument where numbers go")
				}
				literal.Elements = append(literal.Elements, value)
				literal.Spread = append(literal.Spread, false)
			}
			continue
		}
		value, expressionError := l.expression(item)
		if expressionError != nil {
			return nil, expressionError
		}
		if spread {
			if element, elementTypeError := l.elementType(
				item,
			); elementTypeError != nil || value.Type() != ir.Array || element != ir.Number {
				return nil, l.notYet(argument, "spreading other than an array of numbers into a call")
			}
		} else if value.Type() != ir.Number {
			return nil, l.notYet(argument, "a "+typeName(value.Type())+" argument where numbers go")
		}
		literal.Elements = append(literal.Elements, value)
		literal.Spread = append(literal.Spread, spread)
	}
	return literal, nil
}

// tupleWhereArrayGoes reports whether a value of type value, going where target is expected, carries a
// tuple to where an array is: directly, as an array's elements, as a Map's keys or values, as a field
// of an object, or as a function's result, or the other way round for a function's parameters (a
// function taking arrays called with tuples). A tuple is held as an object of its elements, so array
// code would read it as something it isn't; until a tuple can be one, it's refused there.
func (l *lowering) tupleWhereArrayGoes(value *checker.Type, target *checker.Type, depth int) bool {
	if value == nil || target == nil || value == target || depth > 4 {
		return false
	}
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		// Into a union: fine if any member takes it as it is.
		for _, member := range target.Types() {
			if !l.tupleWhereArrayGoes(value, member, depth+1) {
				return false
			}
		}
		return true
	}
	if value.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range value.Types() {
			if l.tupleWhereArrayGoes(member, target, depth+1) {
				return true
			}
		}
		return false
	}
	valueTuple, targetTuple := checker.IsTupleType(value), checker.IsTupleType(target)
	switch {
	case valueTuple && !targetTuple && l.isArrayType(target):
		return true
	case valueTuple && targetTuple:
		return l.pairwiseTupleWhereArrayGoes(
			l.checker.GetTypeArguments(value),
			l.checker.GetTypeArguments(target),
			depth,
		)
	case l.isArrayType(value) && l.isArrayType(target):
		return l.pairwiseTupleWhereArrayGoes(
			l.checker.GetTypeArguments(value),
			l.checker.GetTypeArguments(target),
			depth,
		)
	case l.isLibraryType(value, "Map", "ReadonlyMap") && l.isLibraryType(target, "Map", "ReadonlyMap"):
		return l.pairwiseTupleWhereArrayGoes(
			l.checker.GetTypeArguments(value),
			l.checker.GetTypeArguments(target),
			depth,
		)
	}
	if value.Flags()&checker.TypeFlagsObject == 0 || target.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	valueSignatures := l.checker.GetSignaturesOfType(value, checker.SignatureKindCall)
	targetSignatures := l.checker.GetSignaturesOfType(target, checker.SignatureKindCall)
	if len(valueSignatures) == 1 && len(targetSignatures) == 1 {
		// A function: what it returns goes where the target's result goes, and what the target is
		// called with goes to its parameters.
		if l.tupleWhereArrayGoes(
			l.checker.GetReturnTypeOfSignature(valueSignatures[0]),
			l.checker.GetReturnTypeOfSignature(targetSignatures[0]),
			depth+1,
		) {
			return true
		}
		valueParameters, targetParameters := valueSignatures[0].Parameters(), targetSignatures[0].Parameters()
		if l.censusNeverRestSignature(targetSignatures[0]) {
			targetParameters = nil
		}
		for index := range valueParameters {
			if index < len(targetParameters) && l.tupleWhereArrayGoes(
				l.checker.GetTypeOfSymbol(targetParameters[index]),
				l.checker.GetTypeOfSymbol(valueParameters[index]),
				depth+1,
			) {
				return true
			}
		}
		return false
	}
	for _, field := range l.checker.GetPropertiesOfType(target) {
		if l.tupleWhereArrayGoes(
			l.checker.GetTypeOfPropertyOfType(value, field.Name),
			l.checker.GetTypeOfSymbol(field),
			depth+1,
		) {
			return true
		}
	}
	return false
}

func (l *lowering) pairwiseTupleWhereArrayGoes(values []*checker.Type, targets []*checker.Type, depth int) bool {
	for index := range values {
		if index < len(targets) && l.tupleWhereArrayGoes(values[index], targets[index], depth+1) {
			return true
		}
	}
	return false
}

// updateIndex lowers array[index] op= value. The array and index are held before the element is
// read, and that read is held before the right side runs, exactly once each and in JavaScript's
// order. The final SetIndex uses those same held values even when the right side changes their source.
func (l *lowering) updateIndex(
	node *ast.Node,
	target *ast.Node,
	operator ast.Kind,
	valueNode *ast.Node,
) ([]ir.Statement, error) {
	if l.nodeBufferType(l.checker.GetTypeAtLocation(target.AsElementAccessExpression().Expression), "Buffer") {
		return nil, l.notYet(node, "a compound Buffer write outside the census")
	}
	access := target.AsElementAccessExpression()
	array, expressionError := l.expression(access.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if array.Type() != ir.Array {
		return nil, l.notYet(target, "assigning an element of a "+typeName(array.Type()))
	}
	element, elementTypeError := l.elementType(access.Expression)
	if elementTypeError != nil {
		return nil, elementTypeError
	}
	if element != ir.Number {
		return nil, l.notYet(target, "updating an array element of type "+typeName(element))
	}
	index, expressionError := l.expression(access.ArgumentExpression)
	if expressionError != nil {
		return nil, expressionError
	}
	if index.Type() != ir.Number {
		return nil, l.notYet(target, "an array index that isn't a number")
	}

	arrayLocal := len(l.result.Locals)
	l.result.Locals = append(l.result.Locals, ir.Local{Name: "array", Type: ir.Array, Function: l.functionIndex})
	indexLocal := len(l.result.Locals)
	l.result.Locals = append(l.result.Locals, ir.Local{Name: "index", Type: ir.Number, Function: l.functionIndex})
	currentLocal := len(l.result.Locals)
	l.result.Locals = append(l.result.Locals, ir.Local{Name: "element", Type: ir.Number, Function: l.functionIndex})
	arrayRead := ir.Read{Local: arrayLocal, Of: ir.Array}
	indexRead := ir.Read{Local: indexLocal, Of: ir.Number}
	current := ir.Unwrap{Value: ir.ArrayIndex{Array: arrayRead, Index: indexRead, Element: ir.Number}}
	right, expressionError := l.expression(valueNode)
	if expressionError != nil {
		return nil, expressionError
	}
	updated, combineError := l.combine(node, operator, ir.Read{Local: currentLocal, Of: ir.Number}, right)
	if combineError != nil {
		return nil, combineError
	}
	return []ir.Statement{ir.Block{Body: []ir.Statement{
		ir.Declare{Local: arrayLocal, Value: array},
		ir.Declare{Local: indexLocal, Value: index},
		ir.Declare{Local: currentLocal, Value: current},
		ir.SetIndex{
			Array:   arrayRead,
			Index:   indexRead,
			Value:   updated,
			Element: ir.Number,
			Site:    l.writeSite(access.Expression),
		},
	}}}, nil
}

// isCallee reports whether a property read is the expression a call calls, parentheses aside, or the
// operand of a non-null assertion that is (assertedCallee).
func isCallee(node *ast.Node) bool {
	for node.Parent != nil && node.Parent.Kind == ast.KindParenthesizedExpression {
		node = node.Parent
	}
	return node.Parent != nil &&
		node.Parent.Kind == ast.KindCallExpression &&
		node.Parent.AsCallExpression().Expression == node || assertedCallee(node)
}
