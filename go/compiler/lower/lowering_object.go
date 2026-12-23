package lower

import (
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// objectLiteral lowers { name: value, ... }, and the one spread 0.1 allows: { ...source, fields }. A field
// that can't land in the slot the spread brings for it (spreadOverwrite) makes the literal a SpreadWith one,
// whose result's shape is built at run time.
func (lowering *lowering) objectLiteral(node *ast.Node) (ir.Expression, error) {
	if spreadError := lowering.callerPartSpread(node); spreadError != nil {
		return nil, spreadError
	}
	if mappedError := lowering.callerPartMapped(node); mappedError != nil {
		return nil, mappedError
	}
	if element := lowering.recordLiteralElement(node); element != nil {
		return lowering.recordLiteral(node, element)
	}
	if literal, handled, accessorLiteralError := lowering.accessorLiteral(node); handled {
		return literal, accessorLiteralError
	}
	literal := ir.ObjectLiteral{SpreadReadiness: sourceExpression(node), Record: lowering.entriesRecordLiteral(node)}
	for index, property := range node.AsObjectLiteralExpression().Properties.Nodes {
		switch property.Kind {
		case ast.KindSpreadAssignment:
			if index != 0 {
				return nil, &Refused{
					Where: lowering.program.Where(property),
					What:  "a spread after the first field",
					Fix:   "spread once, first: { ...source, field: value } (adamic/single-spread)",
				}
			}
			spread, expressionError := lowering.expression(property.AsSpreadAssignment().Expression)
			if expressionError != nil {
				return nil, expressionError
			}
			if spread.Type() != ir.Object {
				modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
				if moduleOrderError != nil {
					return nil, moduleOrderError
				}
				if librarySpreadRefusalError := lowering.librarySpreadRefusal(librarySpread{
					node: property,
					view: lowering.concrete(
						lowering.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression),
					),
				}, lowering.librarySpreadCandidates(modules)); librarySpreadRefusalError != nil {
					return nil, librarySpreadRefusalError
				}
				return nil, lowering.notYet(property, "spreading a "+typeName(spread.Type()))
			}
			literal.NoReuse = lowering.hasPrivateStorage(
				lowering.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression),
			) || lowering.hasAccessorStorage(
				lowering.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression),
			)
			literal.Spread = spread
			lowering.spreadSources = append(
				lowering.spreadSources,
				lowering.concrete(lowering.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression)),
			)
			lowering.spreadNodes = append(lowering.spreadNodes, property)
			literal.SpreadSite = len(lowering.spreadSources)
			lowering.noteGenericSpread(property.AsSpreadAssignment().Expression, literal.SpreadSite)
			held, heldInContext, heldOwnToo := lowering.spreadHeld(node)
			lowering.librarySpreads = append(lowering.librarySpreads, librarySpread{
				node:   property,
				source: spread,
				view: lowering.concrete(
					lowering.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression),
				),
				written:       lowering.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression),
				mapper:        lowering.typeMapper,
				held:          held,
				heldInContext: heldInContext,
				heldOwnToo:    heldOwnToo,
			})
			lowering.wholeObjectCopies = append(lowering.wholeObjectCopies, wholeObjectCopy{
				node:   property,
				source: spread,
				copied: lowering.concrete(lowering.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression)),
			})
			literal.SpreadMaybeUndefined = lowering.includesUndefined(
				lowering.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression),
			)
		case ast.KindMethodDeclaration:
			name, known := lowering.methodName(property)
			if !known {
				return nil, lowering.notYet(property, "an unsupported computed method")
			}
			value, objectMethodError := lowering.objectMethod(property)
			if objectMethodError != nil {
				return nil, objectMethodError
			}
			if literal.Spread != nil {
				var reason string
				var spreadOverwriteError error
				if value, reason, spreadOverwriteError = lowering.spreadOverwrite(
					node,
					name,
					value,
				); spreadOverwriteError != nil {
					return nil, spreadOverwriteError
				}
				lowering.spreadWith(&literal, reason)
			}
			literal.Fields = append(literal.Fields, ir.Field{Name: name, Value: value})
		case ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment:
			name := property.Name()
			if (ast.IsIdentifier(name) || name.Kind == ast.KindStringLiteral) && name.Text() == iteratorSlot {
				return nil, lowering.notYet(property, "a string field with the reserved iterator slot name")
			}
			fieldName, known := lowering.methodName(property)
			// keyRead is the key's enum member read, run before the field's value: a numeric key's
			// (numericKeyRead, #kgngvxj) or an ordinary enum key's in enumeration order (road 2).
			var keyRead ir.Expression
			numericKey := false
			if !known {
				fieldName, known = lowering.numericFieldName(node, property)
				if known {
					numericKey = true
					var numericKeyReadError error
					if keyRead, numericKeyReadError = lowering.numericKeyRead(property); numericKeyReadError != nil {
						return nil, numericKeyReadError
					}
				}
			}
			if !known {
				fieldName, known = lowering.orderedEnumFieldName(node, property)
				if !known {
					return nil, lowering.notYet(name, "a computed field name")
				}
				// Evaluate the ordinary enum read at the key, before its initializer.
				var expressionError error
				keyRead, expressionError = lowering.expression(name.AsComputedPropertyName().Expression)
				if expressionError != nil {
					return nil, expressionError
				}
			}
			if property.Kind == ast.KindPropertyAssignment && fieldName == "__proto__" {
				return nil, &Refused{
					Where: lowering.program.Where(property),
					What:  "__proto__ in an object literal",
					Fix:   "JavaScript changes the prototype instead of making an own field; Adamic objects have fixed shapes and no prototype mutation",
				}
			}
			if property.Kind == ast.KindPropertyAssignment &&
				lowering.uninitializedInitializer(property.AsPropertyAssignment().Initializer) {
				if numericKey && keyRead != nil {
					// A numeric key's placeholder field stops (#kgngvxj): no fixture holds its read to Node yet.
					// Road 2's ordinary enum key runs its read before the placeholder below, as both backends
					// evaluate an unset field's value.
					return nil, lowering.notYet(
						property,
						"an uninitialized object field whose computed key reads an enum member",
					)
				}
				declared := lowering.declaredField(node, fieldName)
				initializer := ast.SkipParentheses(property.AsPropertyAssignment().Initializer)
				if declared == 0 && initializer.Kind == ast.KindAsExpression {
					// An annotated placeholder reserves the annotation's storage even
					// when the object literal has no contextual type.
					declared, _ = lowering.representation(lowering.checker.GetTypeAtLocation(initializer))
				}
				declared = placeholderStorage(declared)
				if declared == 0 {
					return nil, lowering.notYet(
						property,
						"an uninitialized object field without a supported declared slot type",
					)
				}
				// A placeholder keeps the stop a SpreadWith literal would lift (#k7g6f9h's first cut): its slot's
				// readiness is the literal's to say, and adamic_object_spread_with makes every overwrite ready.
				if literal.Spread != nil && !lowering.hasProperty(
					node.AsObjectLiteralExpression().Properties.Nodes[0].AsSpreadAssignment().Expression,
					fieldName,
				) {
					return nil, lowering.notYet(property, spreadAddsField)
				}
				value := lowering.placeholderInitialValue(property.AsPropertyAssignment().Initializer, declared)
				if keyRead != nil {
					value = ir.Comma{Left: keyRead, Right: value}
				}
				if literal.Spread != nil {
					var reason string
					var spreadOverwriteError error
					if value, reason, spreadOverwriteError = lowering.spreadOverwrite(
						node,
						fieldName,
						value,
					); spreadOverwriteError != nil {
						return nil, spreadOverwriteError
					}
					if reason != "" {
						return nil, lowering.notYet(property, reason)
					}
				}
				literal.Fields = append(
					literal.Fields,
					ir.Field{Name: fieldName, Value: value, Uninitialized: true, Unset: true},
				)
				continue
			}
			var value ir.Expression
			var valueError error
			if property.Kind == ast.KindPropertyAssignment {
				value, valueError = lowering.expression(property.AsPropertyAssignment().Initializer)
			} else {
				value, valueError = lowering.shorthand(property)
			}
			if valueError != nil {
				return nil, valueError
			}
			if literal.Spread != nil && !lowering.hasProperty(
				node.AsObjectLiteralExpression().Properties.Nodes[0].AsSpreadAssignment().Expression,
				fieldName,
			) {
				lowering.spreadWith(&literal, spreadAddsField)
			}
			if lowering.placeholderOrigin(property.Name()) != "" {
				value = fit(value, placeholderStorage(value.Type()))
			}
			if declared := lowering.declaredField(node, fieldName); declared != 0 && !censusFieldSlotless(declared) {
				// Store the value as the member's slot holds it, rather than the initializer's type.
				value = fit(value, declared)
			}
			if literal.Spread != nil {
				var reason string
				var spreadOverwriteError error
				if value, reason, spreadOverwriteError = lowering.spreadOverwrite(
					node,
					fieldName,
					value,
				); spreadOverwriteError != nil {
					return nil, spreadOverwriteError
				}
				lowering.spreadWith(&literal, reason)
			}
			if censusFieldSlotless(value.Type()) {
				return nil, lowering.notYet(property, "a field holding "+typeName(value.Type()))
			}
			nullish := lowering.fieldNullish(property, value)
			if keyRead != nil {
				// Node evaluates the key, and so its enum's readiness, before the value.
				value = ir.Comma{Left: keyRead, Right: value}
			}
			literal.Fields = append(literal.Fields, ir.Field{Name: fieldName, Value: value, Nullish: nullish})
		default:
			return nil, lowering.notYet(property, describe(property)+" in an object literal")
		}
	}
	if literal.Record {
		if literal.Spread != nil {
			return nil, lowering.notYet(node, "a spread into record storage")
		}
		for index := range literal.Fields {
			field := &literal.Fields[index]
			if field.Value.Type() != ir.Number &&
				field.Value.Type() != ir.Boolean &&
				field.Value.Type() != ir.String &&
				field.Value.Type() != ir.Union {
				return nil, lowering.notYet(node, "record allocation outside scalar storage")
			}
			field.Value = fit(field.Value, ir.Union)
		}
	}
	if literal.SpreadMaybeUndefined && !literal.SpreadWith {
		empty, emptySpreadError := lowering.emptySpread(node, literal.Fields)
		if emptySpreadError != nil {
			return nil, emptySpreadError
		}
		literal.Empty = empty
	}
	return lowering.reserveFactoryFields(node, literal)
}

// spreadWith makes literal a SpreadWith one when a field's reason, from spreadOverwrite, says the field can't
// land in the slot its spread brings for it: the result is built by adamic_object_spread_with, a fresh object
// whose shape is the actual source's own keys plus every field the literal writes, so it's never the source
// taken over (NoReuse). A source that may be undefined needs no Empty layout, since the primitive makes an
// undefined source an empty one, as Node's { ...undefined } is. An empty reason changes nothing.
//
// Mutates: literal is the object literal being lowered, which this marks SpreadWith in place.
func (lowering *lowering) spreadWith(literal *ir.ObjectLiteral, reason string) {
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
func (lowering *lowering) emptySpread(node *ast.Node, own []ir.Field) ([]ir.Field, error) {
	spread := node.AsObjectLiteralExpression().Properties.Nodes[0]
	given := map[string]bool{}
	for _, field := range own {
		given[field.Name] = true
	}
	empty := []ir.Field{}
	source := lowering.checker.GetNonNullableType(
		lowering.checker.GetTypeAtLocation(spread.AsSpreadAssignment().Expression),
	)
	for _, property := range lowering.checker.GetPropertiesOfType(source) {
		if given[property.Name()] {
			continue
		}
		fieldType, _ := lowering.representation(lowering.checker.GetTypeOfSymbol(property))
		switch fieldType {
		case ir.Number, ir.MaybeNumber:
			empty = append(empty, ir.Field{Name: property.Name(), Value: ir.MaybeOf{Of: ir.MaybeNumber}})
		case ir.String, ir.Object, ir.Array, ir.Map, ir.Closure:
			empty = append(empty, ir.Field{Name: property.Name(), Value: ir.Undefined{}})
		default:
			return nil, lowering.notYet(
				spread,
				"spreading a value that may be undefined, whose field "+property.Name()+" can't be left undefined yet",
			)
		}
	}
	return empty, nil
}

// typeOfSymbol is what's left at runtime of a symbol's declared type, or NotYet at node.
func (lowering *lowering) typeOfSymbol(node *ast.Node, symbol *ast.Symbol) (ir.Type, error) {
	declared := lowering.checker.GetTypeOfSymbol(symbol)
	if lowering.placeholderSymbolOrigin(symbol) != "" ||
		lowering.result.PlaceholderViews[lowering.placeholderKey(symbol)] != "" {
		if stored, _ := lowering.representation(declared); stored == ir.Weak {
			return 0, lowering.notYet(
				node,
				"a placeholder slot holding Weak; its target-read semantics need a separate checked boundary",
			)
		}
		if held, known := lowering.representation(lowering.checker.GetNonNullableType(declared)); known {
			if held == ir.Weak {
				return 0, lowering.notYet(
					node,
					"a placeholder slot holding Weak; its target-read semantics need a separate checked boundary",
				)
			}
			return placeholderStorage(held), nil
		}
	}
	valueType, isKnown, reason := lowering.representationReason(declared)
	if isKnown {
		if lowering.placeholderSymbolOrigin(symbol) != "" ||
			lowering.result.PlaceholderViews[lowering.placeholderKey(symbol)] != "" {
			valueType = placeholderStorage(valueType)
		}
		return valueType, nil
	}
	if declared.Flags()&checker.TypeFlagsAny != 0 {
		return 0, lowering.refuseAnyValue(node)
	}
	return 0, lowering.notYet(node, "a value of type "+lowering.checker.TypeToString(declared)+", "+reason)
}

// declaredField is the representation of a field as the type an object literal is written into
// declares it, or 0 when there is no such type to say.
func (lowering *lowering) declaredField(literal *ast.Node, name string) ir.Type {
	contextual := lowering.slotType(literal)
	if contextual == nil {
		return 0
	}
	if contextual.Flags()&checker.TypeFlagsUnion != 0 {
		// The union's combined property can hold unrelated types. The literal belongs to a
		// member, whose fields are what reads after discriminant narrowing expect.
		made := lowering.checker.GetTypeAtLocation(literal)
		var shared ir.Type
		for _, member := range contextual.Types() {
			if !lowering.checker.IsTypeAssignableTo(made, member) {
				continue
			}
			field := lowering.checker.GetPropertyOfType(member, name)
			if field == nil {
				continue
			}
			declared, typeOfSymbolError := lowering.typeOfSymbol(literal, field)
			if typeOfSymbolError != nil {
				// A member field whose type has no representation declares none: it disagrees with a member
				// that does, and leaves the others to say.
				if shared != 0 {
					return 0
				}
				continue
			}
			if shared != 0 && shared != declared {
				return 0
			}
			shared = declared
		}
		return shared
	}
	field := lowering.checker.GetPropertyOfType(contextual, name)
	if field == nil {
		return 0
	}
	declared, typeOfSymbolError := lowering.typeOfSymbol(literal, field)
	if typeOfSymbolError != nil {
		// A field whose type has no representation declares none to say; the literal's own lowering of the
		// field meets that stop where it reads the value.
		return 0
	}
	return declared
}

// hasProperty reports whether a value's type has a field of that name.
func (lowering *lowering) hasProperty(node *ast.Node, name string) bool {
	// A source that may be undefined has its fields where it's there.
	for _, property := range lowering.checker.GetPropertiesOfType(
		lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(node)),
	) {
		if property.Name() == name {
			return true
		}
	}
	return false
}

func (lowering *lowering) arrayLiteral(node *ast.Node) (ir.Expression, error) {
	if tuple := lowering.tupleType(node); tuple != nil {
		return lowering.tupleLiteral(node, tuple)
	}
	element, elementTypeError := lowering.elementType(node)
	if elementTypeError != nil {
		return nil, elementTypeError
	}
	literal := ir.ArrayLiteral{Element: element}
	items := node.AsArrayLiteralExpression().Elements.Nodes
	if contextual := lowering.slotType(node); contextual != nil && lowering.isArrayType(contextual) {
		declared, known := lowering.representation(lowering.elementTypeOfArray(contextual))
		if !known || declared != element {
			for _, item := range items {
				if item.Kind == ast.KindSpreadElement {
					if function, isGenerator, generatorCalleeError := lowering.generatorCallee(
						item.AsSpreadElement().Expression,
					); generatorCalleeError != nil {
						return nil, generatorCalleeError
					} else if isGenerator {
						if lowering.result.Functions[function].Yields != declared {
							return nil, lowering.generatorNotYet(
								item,
								"spread into an array held differently from what it yields",
							)
						}
					} else if plan, planIterationError := lowering.planIteration(
						item.AsSpreadElement().Expression,
					); planIterationError != nil {
						return nil, planIterationError
					} else if plan != nil {
						return nil, lowering.notYet(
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
		!lowering.isArrayType(lowering.checker.GetTypeAtLocation(items[0].AsSpreadElement().Expression)) {
		// [...text] is the text's code points, [...set] its elements, [...map] its entries, and
		// [...map.keys()] and the rest what they give (lowering_collections.go).
		spread, given, iteratedError := lowering.iterated(items[0].AsSpreadElement().Expression)
		if iteratedError == nil && given != element {
			return nil, lowering.notYet(node, "a spread whose element representation differs from its destination")
		}
		return spread, iteratedError
	}
	spreads := false
	for _, item := range items {
		if item.Kind == ast.KindOmittedExpression {
			return nil, lowering.notYet(item, describe(item)+" in an array literal")
		}
		spread := item.Kind == ast.KindSpreadElement
		if spread {
			item = item.AsSpreadElement().Expression
		}
		var value ir.Expression
		var valueError error
		if spread {
			value, _, valueError = lowering.iterated(item)
		} else {
			value, valueError = lowering.expression(item)
		}
		if valueError != nil {
			return nil, valueError
		}
		if spread {
			if value.Type() != ir.Array {
				return nil, lowering.notYet(item, "spreading a "+typeName(value.Type())+" among other elements")
			}
			if _, other, iteratedTypeError := lowering.iteratedType(
				item,
			); iteratedTypeError != nil || other != element {
				return nil, lowering.notYet(item, "spreading an array of other elements")
			}
			spreads = true
			// The spread is a read of the whole array, so a viewed one stops here, at the spread's own
			// line and column, before checkViewArrays' fallback can name only the file.
			lowering.recordViewArrayUse(item, value, "spread")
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
func (lowering *lowering) elementType(node *ast.Node) (ir.Type, error) {
	return lowering.arrayElementType(node, false)
}

func (lowering *lowering) arrayElementType(node *ast.Node, readUnknown bool) (ir.Type, error) {
	arrayType := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(node)))
	if lowering.isLibraryType(arrayType, "RegExpExecArray", "RegExpMatchArray") {
		return ir.String, nil
	}
	if lowering.isLibraryType(arrayType, "RegExpIndicesArray") {
		return ir.Object, nil
	}
	if literal := ast.SkipParentheses(node); literal.Kind == ast.KindArrayLiteralExpression {
		// A fresh [] has no slots yet. Use the same contextual element path as
		// generic returns; nested literals also have a best-common destination.
		if len(literal.AsArrayLiteralExpression().Elements.Nodes) == 0 {
			contexts := []*checker.Type{lowering.slotType(literal)}
			child := literal
			for child.Parent != nil && child.Parent.Kind == ast.KindParenthesizedExpression {
				child = child.Parent
			}
			if parent := child.Parent; parent != nil && parent.Kind == ast.KindArrayLiteralExpression {
				// The checker can leave the inner literal as never[] even when
				// the enclosing array has an explicit union-of-arrays destination.
				contexts = append(contexts, lowering.literalArrayElement(lowering.slotType(parent)))
			}
			contexts = append(contexts, lowering.impliedTarget(literal))
			for _, contextual := range contexts {
				if element := lowering.literalArrayElement(contextual); element != nil {
					if held, known := lowering.kept(element); known && boxedSlot(held) {
						return held, nil
					}
				}
			}
		} else if contextual := lowering.slotType(literal); contextual != nil && lowering.isArrayType(contextual) {
			// Layout must follow the destination, even when the literal infers narrower elements.
			if declared, known := lowering.representation(
				lowering.elementTypeOfArray(contextual),
			); known && declared == ir.Union {
				if inferred, known := lowering.kept(
					lowering.elementTypeOfArray(arrayType),
				); known && inferred != ir.Union {
					return 0, &Refused{
						Where: lowering.program.Where(literal),
						What:  "union-typed array built from a narrower literal",
						Fix:   "declare the literal's element type explicitly, or build the array with a mixed literal",
					}
				}
			}
			// Keep every proven nonempty contextual element representation, including weak handles.
			if declared, _ := lowering.representation(
				lowering.elementTypeOfArray(contextual),
			); declared != 0 && boxedSlot(declared) {
				arrayType = contextual
			}
		}
	}
	if target := lowering.weakTarget(arrayType); target != nil {
		// A Weak<Node[]> narrowed to present is the array.
		arrayType = target
	}
	if picked := lowering.pickedArray(arrayType); picked != nil {
		// A Pick of an array's methods is held as that array (unbranded.go's pickedArray).
		arrayType = picked
	}
	if _, element, known := lowering.nodeArrayLayoutOf(arrayType); known {
		held, _ := lowering.representation(element)
		return held, nil
	}
	if !lowering.isArrayType(arrayType) {
		return 0, lowering.notYet(
			node,
			"a value of type "+lowering.checker.TypeToString(arrayType)+" where an array goes",
		)
	}
	element := lowering.elementTypeOfArray(arrayType)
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
		return 0, lowering.notYet(
			node,
			"an array of unknown with erased element storage (retain its declared element type before reading elements)",
		)
	}
	valueType, isKnown := lowering.kept(element)
	if !isKnown || (slotless(valueType) && valueType != ir.Union) {
		// An element is one adamic_value, and number | undefined needs two words.
		return 0, lowering.notYet(node, "an array of "+lowering.checker.TypeToString(element))
	}
	return valueType, nil
}

// readElementType admits unions only at element reads. Other elementType callers include
// writes and mutating methods, which must still require one array type.
func (lowering *lowering) readElementType(node *ast.Node) (ir.Type, error) {
	array := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(node)))
	if array.Flags()&checker.TypeFlagsUnion == 0 {
		return lowering.arrayElementType(node, true)
	}
	elements := make([]*checker.Type, 0, len(array.Types()))
	for _, arm := range array.Types() {
		if !lowering.isArrayType(arm) {
			return 0, lowering.notYet(
				node,
				"an array union read with non-array arm "+lowering.checker.TypeToString(arm),
			)
		}
		elements = append(elements, lowering.elementTypeOfArray(arm))
	}
	result, known := lowering.kept(lowering.checker.GetUnionType(elements))
	if !known || !boxedSlot(result) {
		return 0, lowering.notYet(node, "an array union read with unsupported result element representation")
	}
	for _, element := range elements {
		held, known := lowering.kept(element)
		// Fitting a reference to Union only casts its pointer. Scalars need boxes,
		// and Weak holds a handle rather than the target that Union would observe.
		if element.Flags()&checker.TypeFlagsUnknown != 0 ||
			!known ||
			!boxedSlot(held) ||
			!(held == result || result == ir.Union && held.IsReference() && held != ir.Weak) {
			return 0, lowering.notYet(node, "an array union read whose arm element "+
				lowering.checker.TypeToString(element)+
				" has a different slot representation from the union element")
		}
	}
	return result, nil
}

// elementAccess lowers array[index], string[index], and tuple[index] with a constant index: the
// tuple's field of that name.
func (lowering *lowering) elementAccess(node *ast.Node) (ir.Expression, error) {
	lowering.inspectorRecordBuiltUse(node)
	if value, found, nodeEnvironmentReadError := lowering.nodeEnvironmentRead(node); found {
		return value, nodeEnvironmentReadError
	}
	if value, found, nodePlatformReadError := lowering.nodePlatformRead(node); found {
		return value, nodePlatformReadError
	}
	access := node.AsElementAccessExpression()
	index := ast.SkipParentheses(access.ArgumentExpression)
	if lowering.inheritedLibraryMember(node) &&
		!lowering.iteratorResultField(access.Expression, lowering.memberSymbol(node)) &&
		!lowering.regexRuntimeProperty(access.Expression, index.Text()) {
		return nil, lowering.prototypeRead(node, index.Text())
	}
	// A guarded chain's root indexes as a plain read: its guard tested the receiver (lowering_optional_chain.go).
	optional := lowering.questionDot(node)
	if !optional && lowering.inOptionalChain(node) {
		return lowering.optionalIndexContinuation(node)
	}
	object, expressionError := lowering.expression(access.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if object.Type() == ir.Object && lowering.regexGroups(access.Expression) {
		if index.Kind != ast.KindStringLiteral {
			return nil, lowering.notYet(node, "a computed named-group key")
		}
		of, typeOfError := lowering.typeOf(node)
		if typeOfError != nil {
			return nil, typeOfError
		}
		if of != ir.String && of != ir.Object {
			return nil, lowering.notYet(node, "a named-group key with an Object-prototype type")
		}
		return ir.RegExpGroup{Object: object, Name: index.Text(), Of: of, Optional: optional}, nil
	}
	if value, handled, nodeArrayTupleReadError := lowering.nodeArrayTupleRead(node, object, optional); handled {
		return value, nodeArrayTupleReadError
	}
	if optional && (object.Type() == ir.Array || object.Type() == ir.String || object.Type().IsTypedArray()) {
		return lowering.optionalIndex(node, object)
	}
	if optional && object.Type() != ir.Object {
		return nil, lowering.notYet(node, "?.[] on a "+typeName(object.Type()))
	}
	if object.Type() == ir.String {
		position, expressionError := lowering.expression(access.ArgumentExpression)
		if expressionError != nil {
			return nil, expressionError
		}
		if position.Type() != ir.Number {
			return nil, lowering.notYet(node, "a string index that isn't a number")
		}
		return ir.StringIndex{Value: object, Index: position}, nil
	}
	if object.Type() == ir.Array {
		element, readElementTypeError := lowering.readElementType(access.Expression)
		if readElementTypeError != nil {
			return nil, readElementTypeError
		}
		position, expressionError := lowering.expression(access.ArgumentExpression)
		if expressionError != nil {
			return nil, expressionError
		}
		if position.Type() != ir.Number {
			return nil, lowering.notYet(node, "an array index that isn't a number")
		}
		read, viewArrayIndexError := lowering.viewArrayIndex(
			node,
			access.Expression,
			ir.ArrayIndex{Array: object, Index: position, Element: element, Optional: optional},
		)
		if viewArrayIndexError != nil {
			return nil, viewArrayIndexError
		}
		return lowering.defined(node, read), nil
	}
	if object.Type() == ir.Object {
		if value, handled, indexedTupleReadError := lowering.indexedTupleRead(node, object); handled {
			return value, indexedTupleReadError
		}
	}
	// A guarded optional chain's receiver is the tuple or object that's there (lowering_optional_chain.go).
	if object.Type() == ir.Object &&
		!optional &&
		!checker.IsTupleType(lowering.optionalChainOperandType(access.Expression)) {
		if value, handled, viewKeyedReadError := lowering.viewKeyedRead(node, object); handled {
			return value, viewKeyedReadError
		}
		return lowering.finiteElementRead(node, object)
	}
	// pairs[0]?.[0]: the tuple may be missing, and the read is undefined then (lowering_collections.go).
	if optional {
		return lowering.optionalTupleElement(node, object, index)
	}
	if object.Type() != ir.Object ||
		index.Kind != ast.KindNumericLiteral ||
		!checker.IsTupleType(lowering.optionalChainOperandType(access.Expression)) {
		return nil, lowering.notYet(node, describe(node))
	}
	of, typeOfError := lowering.typeOf(node)
	stored := of
	if elements := lowering.typeArguments(lowering.optionalChainOperandType(access.Expression)); typeOfError == nil {
		if position, convertError := strconv.Atoi(
			index.Text(),
		); convertError == nil && position >= 0 && position < len(elements) {
			if declared, known := lowering.representation(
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
		return nil, lowering.notYet(node, "a tuple element of type "+typeName(stored))
	}
	property := ir.Property{Object: object, Name: index.Text(), Of: stored}
	receiver := lowering.optionalChainOperandType(access.Expression)
	if position, parseError := strconv.Atoi(index.Text()); parseError == nil {
		elements := lowering.typeArguments(receiver)
		if position >= 0 && position < len(elements) {
			property.ViewTypeId = lowering.viewTypeId(elements[position])
			property.ViewContract = lowering.result.ViewContractTypes[property.ViewTypeId]
			property.ViewReceiverTypeId = lowering.viewFieldReceiverTypeId(node, receiver)
			property.ViewType = lowering.checker.TypeToString(elements[position])
			property.ViewAllowed = lowering.viewLiterals(elements[position])
			property.View = sourceExpression(node)
			property.ViewWhere = lowering.program.Where(node)
		}
	}
	if stored == ir.Union && of != stored {
		if lowering.includesNull(lowering.checker.GetTypeAtLocation(node)) {
			return lowering.unboxNullableReference(property, of), nil
		}
		return ir.Narrow{Value: property, To: of}, nil
	}
	return property, nil
}

// setIndex lowers array[index] = value, as a statement, and object[key] = value with a finite key, a
// fixed object's field (finiteElementWrite). A tuple's element keeps its stop: it's held as the read
// path holds it (elementAccess), not as a declared field.
func (lowering *lowering) setIndex(target *ast.Node, valueNode *ast.Node) ([]ir.Statement, error) {
	if body, handled, entriesRecordWriteError := lowering.entriesRecordWrite(target, valueNode); handled {
		return body, entriesRecordWriteError
	}
	access := target.AsElementAccessExpression()
	array, expressionError := lowering.expression(access.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if array.Type() == ir.Object && !checker.IsTupleType(lowering.checker.GetTypeAtLocation(access.Expression)) {
		return lowering.finiteElementWrite(target, array, valueNode)
	}
	// A Buffer is held as a Uint8Array, but its write isn't a typed SetIndex, which panics out of bounds:
	// buffer_set drops it silently, as Node does.
	if lowering.nodeBufferType(lowering.checker.GetTypeAtLocation(access.Expression), "Buffer") {
		index, expressionError := lowering.expression(access.ArgumentExpression)
		if expressionError != nil {
			return nil, expressionError
		}
		if index.Type() != ir.Number {
			return nil, lowering.notYet(target, "an array index that isn't a number")
		}
		value, expressionError := lowering.expression(valueNode)
		if expressionError != nil {
			return nil, expressionError
		}
		if value.Type() != ir.Number {
			return nil, lowering.notYet(valueNode, "a Buffer write of a non-number")
		}
		return []ir.Statement{ir.Evaluate{Value: ir.NodeBufferCall{
			Function:  "buffer_set",
			Arguments: []ir.Expression{array, index, value},
			Returns:   ir.Number,
		}}}, nil
	}
	if array.Type() != ir.Array {
		return nil, lowering.notYet(target, "assigning an element of a "+typeName(array.Type()))
	}
	element, elementTypeError := lowering.elementType(access.Expression)
	if elementTypeError != nil {
		return nil, elementTypeError
	}
	index, expressionError := lowering.expression(access.ArgumentExpression)
	if expressionError != nil {
		return nil, expressionError
	}
	if index.Type() != ir.Number {
		return nil, lowering.notYet(target, "an array index that isn't a number")
	}
	value, expressionError := lowering.expression(valueNode)
	if expressionError != nil {
		return nil, expressionError
	}
	return []ir.Statement{ir.SetIndex{
		Array:   array,
		Index:   index,
		Value:   fit(value, element),
		Element: element,
		Site:    lowering.writeSite(access.Expression),
	}}, nil
}

// stringFromCodes lowers String.fromCharCode(...) and String.fromCodePoint(...), each argument a
// number, evaluated in order.
func (lowering *lowering) stringFromCodes(node *ast.Node, codePoints bool) (ir.Expression, bool, error) {
	return lowering.stringFromCodesArguments(node, codePoints, node.AsCallExpression().Arguments.Nodes)
}

func (lowering *lowering) stringFromCodesArguments(
	node *ast.Node,
	codePoints bool,
	written []*ast.Node,
) (ir.Expression, bool, error) {
	lowered := ir.StringFromCodes{CodePoints: codePoints}
	if hasSpread(node) {
		spread, spreadNumbersError := lowering.spreadNumbers(node)
		if spreadNumbersError != nil {
			return nil, true, spreadNumbersError
		}
		lowered.Spread = spread
		return lowered, true, nil
	}
	for _, argument := range written {
		if argument.Kind == ast.KindSpreadElement {
			return nil, true, lowering.notYet(
				argument,
				"a spread argument to String."+node.AsCallExpression().Expression.Name().Text(),
			)
		}
		value, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if value.Type() != ir.Number {
			return nil, true, lowering.notYet(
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
func (lowering *lowering) tupleType(node *ast.Node) *checker.Type {
	// The tuple it's written into first: [5] written into [number, string?] is that tuple, with its
	// second element undefined, though the literal's own type is [number].
	if contextual := lowering.slotType(
		node,
	); contextual != nil &&
		checker.IsTupleType(contextual) &&
		lowering.everyKnown(lowering.checker.GetTypeArguments(contextual)) {
		// (Under as const the contextual tuple's elements are any, and the literal's own type says
		// how they're held.)
		return contextual
	}
	if made := lowering.checker.GetTypeAtLocation(node); checker.IsTupleType(made) {
		return made
	}
	return nil
}

// tupleLiteral lowers [a, b] where it makes a tuple: an object whose fields are named "0", "1", ...,
// as a tuple's elements are read (elementAccess) and destructured (destructure, and for...of), each
// made what its element's type holds. A literal with as many elements as its tuple has is lowered;
// one leaving out an optional element, or spreading, is not yet.
func (lowering *lowering) tupleLiteral(node *ast.Node, tuple *checker.Type) (ir.Expression, error) {
	items := node.AsArrayLiteralExpression().Elements.Nodes
	elements := lowering.checker.GetTypeArguments(tuple)
	if len(items) > len(elements) {
		return nil, lowering.notYet(node, "a tuple literal with more values than its tuple has elements")
	}
	literal := ir.ObjectLiteral{Tuple: true}
	// An optional element left out is undefined, a field of its own, as tuple[index] reads it.
	missing := []ir.Field{}
	for index := len(items); index < len(elements); index++ {
		of, isKnown := lowering.representation(elements[index])
		if !isKnown ||
			!boxedSlot(of) ||
			!lowering.includesUndefined(elements[index]) ||
			!(of.IsMaybe() || of.IsReference()) {
			return nil, lowering.notYet(
				node,
				"a tuple literal leaving out an element of type "+lowering.checker.TypeToString(elements[index]),
			)
		}
		missing = append(missing, ir.Field{Name: strconv.Itoa(index), Value: fit(ir.Undefined{}, of)})
	}
	for index, item := range items {
		if item.Kind == ast.KindSpreadElement || item.Kind == ast.KindOmittedExpression {
			return nil, lowering.notYet(item, describe(item)+" in a tuple literal")
		}
		of, isKnown := lowering.representation(elements[index])
		if !isKnown || !boxedSlot(of) {
			return nil, lowering.notYet(item, "a tuple element of type "+lowering.checker.TypeToString(elements[index]))
		}
		value, expressionError := lowering.expression(item)
		if expressionError != nil {
			return nil, expressionError
		}
		if value = fit(value, of); value.Type() != of {
			if _, isUndefined := value.(ir.Undefined); !isUndefined || !of.IsReference() {
				return nil, lowering.notYet(item, "a tuple element of another type than its tuple's")
			}
		}
		literal.Fields = append(
			literal.Fields,
			ir.Field{Name: strconv.Itoa(index), Value: value, Nullish: lowering.fieldNullish(item, value)},
		)
	}
	literal.Fields = append(literal.Fields, missing...)
	return literal, nil
}

// spreadNumbers lowers a call's arguments, some of them spread, as the array of numbers they spell,
// evaluated in order, as [a, ...values, b] is.
func (lowering *lowering) spreadNumbers(call *ast.Node) (ir.Expression, error) {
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
					return nil, lowering.notYet(element, describe(element)+" in an array spread into a call")
				}
				value, expressionError := lowering.expression(element)
				if expressionError != nil {
					return nil, expressionError
				}
				if value.Type() != ir.Number {
					return nil, lowering.notYet(element, "a "+typeName(value.Type())+" argument where numbers go")
				}
				literal.Elements = append(literal.Elements, value)
				literal.Spread = append(literal.Spread, false)
			}
			continue
		}
		value, expressionError := lowering.expression(item)
		if expressionError != nil {
			return nil, expressionError
		}
		if spread {
			if element, elementTypeError := lowering.elementType(
				item,
			); elementTypeError != nil || value.Type() != ir.Array || element != ir.Number {
				return nil, lowering.notYet(argument, "spreading other than an array of numbers into a call")
			}
		} else if value.Type() != ir.Number {
			return nil, lowering.notYet(argument, "a "+typeName(value.Type())+" argument where numbers go")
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
func (lowering *lowering) tupleWhereArrayGoes(value *checker.Type, target *checker.Type, depth int) bool {
	if value == nil || target == nil || value == target || depth > 4 {
		return false
	}
	if target.Flags()&checker.TypeFlagsUnion != 0 {
		// Into a union: fine if any member takes it as it is.
		for _, member := range target.Types() {
			if !lowering.tupleWhereArrayGoes(value, member, depth+1) {
				return false
			}
		}
		return true
	}
	if value.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range value.Types() {
			if lowering.tupleWhereArrayGoes(member, target, depth+1) {
				return true
			}
		}
		return false
	}
	valueTuple, targetTuple := checker.IsTupleType(value), checker.IsTupleType(target)
	switch {
	case valueTuple && !targetTuple && lowering.isArrayType(target):
		return true
	case valueTuple && targetTuple:
		return lowering.pairwiseTupleWhereArrayGoes(
			lowering.checker.GetTypeArguments(value),
			lowering.checker.GetTypeArguments(target),
			depth,
		)
	case lowering.isArrayType(value) && lowering.isArrayType(target):
		return lowering.pairwiseTupleWhereArrayGoes(
			lowering.checker.GetTypeArguments(value),
			lowering.checker.GetTypeArguments(target),
			depth,
		)
	case lowering.isLibraryType(value, "Map", "ReadonlyMap") && lowering.isLibraryType(target, "Map", "ReadonlyMap"):
		return lowering.pairwiseTupleWhereArrayGoes(
			lowering.checker.GetTypeArguments(value),
			lowering.checker.GetTypeArguments(target),
			depth,
		)
	}
	if value.Flags()&checker.TypeFlagsObject == 0 || target.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	valueSignatures := lowering.checker.GetSignaturesOfType(value, checker.SignatureKindCall)
	targetSignatures := lowering.checker.GetSignaturesOfType(target, checker.SignatureKindCall)
	if len(valueSignatures) == 1 && len(targetSignatures) == 1 {
		// A function: what it returns goes where the target's result goes, and what the target is
		// called with goes to its parameters.
		if lowering.tupleWhereArrayGoes(
			lowering.checker.GetReturnTypeOfSignature(valueSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(targetSignatures[0]),
			depth+1,
		) {
			return true
		}
		valueParameters, targetParameters := valueSignatures[0].Parameters(), targetSignatures[0].Parameters()
		if lowering.censusNeverRestSignature(targetSignatures[0]) {
			targetParameters = nil
		}
		for index := range valueParameters {
			if index < len(targetParameters) && lowering.tupleWhereArrayGoes(
				lowering.checker.GetTypeOfSymbol(targetParameters[index]),
				lowering.checker.GetTypeOfSymbol(valueParameters[index]),
				depth+1,
			) {
				return true
			}
		}
		return false
	}
	for _, field := range lowering.checker.GetPropertiesOfType(target) {
		if lowering.tupleWhereArrayGoes(
			lowering.checker.GetTypeOfPropertyOfType(value, field.Name()),
			lowering.checker.GetTypeOfSymbol(field),
			depth+1,
		) {
			return true
		}
	}
	return false
}

func (lowering *lowering) pairwiseTupleWhereArrayGoes(values []*checker.Type, targets []*checker.Type, depth int) bool {
	for index := range values {
		if index < len(targets) && lowering.tupleWhereArrayGoes(values[index], targets[index], depth+1) {
			return true
		}
	}
	return false
}

// updateIndex lowers array[index] op= value. The array and index are held before the element is
// read, and that read is held before the right side runs, exactly once each and in JavaScript's
// order. The final SetIndex uses those same held values even when the right side changes their source.
func (lowering *lowering) updateIndex(
	node *ast.Node,
	target *ast.Node,
	operator ast.Kind,
	valueNode *ast.Node,
) ([]ir.Statement, error) {
	if lowering.nodeBufferType(
		lowering.checker.GetTypeAtLocation(target.AsElementAccessExpression().Expression),
		"Buffer",
	) {
		return nil, lowering.notYet(node, "a compound Buffer write outside the census")
	}
	access := target.AsElementAccessExpression()
	array, expressionError := lowering.expression(access.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if array.Type() != ir.Array {
		return nil, lowering.notYet(target, "assigning an element of a "+typeName(array.Type()))
	}
	element, elementTypeError := lowering.elementType(access.Expression)
	if elementTypeError != nil {
		return nil, elementTypeError
	}
	if element != ir.Number {
		return nil, lowering.notYet(target, "updating an array element of type "+typeName(element))
	}
	index, expressionError := lowering.expression(access.ArgumentExpression)
	if expressionError != nil {
		return nil, expressionError
	}
	if index.Type() != ir.Number {
		return nil, lowering.notYet(target, "an array index that isn't a number")
	}

	arrayLocal := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "array", Type: ir.Array, Function: lowering.functionIndex},
	)
	indexLocal := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "index", Type: ir.Number, Function: lowering.functionIndex},
	)
	currentLocal := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "element", Type: ir.Number, Function: lowering.functionIndex},
	)
	arrayRead := ir.Read{Local: arrayLocal, Of: ir.Array}
	indexRead := ir.Read{Local: indexLocal, Of: ir.Number}
	current := ir.Unwrap{Value: ir.ArrayIndex{Array: arrayRead, Index: indexRead, Element: ir.Number}}
	right, expressionError := lowering.expression(valueNode)
	if expressionError != nil {
		return nil, expressionError
	}
	updated, combineError := lowering.combine(node, operator, ir.Read{Local: currentLocal, Of: ir.Number}, right)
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
			Site:    lowering.writeSite(access.Expression),
		},
	}}}, nil
}
