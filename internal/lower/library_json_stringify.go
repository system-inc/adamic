package lower

import (
	"sort"
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

func (lowering *lowering) jsonCall(node *ast.Node, name string) (ir.Expression, bool, error) {
	if name == "parse" {
		return nil, true, &Refused{
			Where: lowering.program.Where(node),
			What:  "JSON.parse: its result's type can't be proven from the text",
			Fix:   "a checked parse against a declared type is a later design; construct typed values explicitly for now",
		}
	}
	if name != "stringify" {
		return nil, true, lowering.notYet(node, "JSON."+name)
	}
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) > 3 || hasSpread(node) {
		return nil, true, lowering.notYet(node, "JSON.stringify with spread or extra arguments")
	}
	result := ir.JSONStringify{Value: ir.Undefined{}, Schema: &ir.JSONSchema{Kind: "undefined"}}
	var jsonInputError error
	if len(arguments) > 0 {
		result.Value, result.Schema, jsonInputError = lowering.jsonInput(arguments[0])
		if jsonInputError != nil {
			return nil, true, jsonInputError
		}
	}
	if len(arguments) > 1 {
		if subjectType := lowering.checker.GetTypeAtLocation(
			arguments[1],
		); len(lowering.checker.GetSignaturesOfType(subjectType, checker.SignatureKindCall)) != 0 {
			return nil, true, lowering.notYet(
				arguments[1],
				"JSON.stringify replacer functions (the callback must have a proven type for every visited value and its holder)",
			)
		}
		result.Replacer, result.ReplacerSchema, jsonInputError = lowering.jsonInput(arguments[1])
		if jsonInputError != nil {
			return nil, true, jsonInputError
		}
		replacerKind := result.ReplacerSchema.Kind
		if replacerKind != "array" && replacerKind != "tuple" && replacerKind != "null" && replacerKind != "undefined" {
			return nil, true, lowering.notYet(
				arguments[1],
				"JSON.stringify replacer other than a key array, null or undefined",
			)
		}
		// Only scalar keys: objects could run coercion code, which this slice does not invoke.
		if replacerKind == "tuple" {
			for _, field := range result.ReplacerSchema.Fields {
				if !jsonScalar(field.Schema) {
					return nil, true, lowering.notYet(arguments[1], "JSON.stringify replacer keys with object coercion")
				}
			}
		}
		if replacerKind == "array" && !jsonScalar(result.ReplacerSchema.Element) {
			return nil, true, lowering.notYet(arguments[1], "JSON.stringify replacer keys with object coercion")
		}
	}
	if len(arguments) > 2 {
		result.Space, result.SpaceSchema, jsonInputError = lowering.jsonInput(arguments[2])
		if jsonInputError != nil {
			return nil, true, jsonInputError
		}
		if !jsonScalar(result.SpaceSchema) {
			return nil, true, lowering.notYet(arguments[2], "JSON.stringify space requiring object coercion")
		}
	}
	lowering.recordWholeViewArrayUse(node, result.Value)
	return result, true, nil
}
func jsonScalar(schema *ir.JSONSchema) bool {
	return schema.Kind == "number" ||
		schema.Kind == "boolean" ||
		schema.Kind == "string" ||
		schema.Kind == "undefined" ||
		schema.Kind == "null" ||
		schema.Kind == "union" ||
		schema.Kind == "maybe_number" ||
		schema.Kind == "maybe_boolean"
}

// Direct literals establish their complete shape, and preserve evaluation order. Anything read
// through an object type is printed from its allocation at run time (jsonReference): that type can
// hide additional fields, and a cast can make it lie about the ones it shows.
func (lowering *lowering) jsonInput(node *ast.Node) (ir.Expression, *ir.JSONSchema, error) {
	unwrapped := ast.SkipParentheses(node)
	if lowering.uninitializedInitializer(unwrapped) && lowering.placeholderDeclaration(unwrapped) {
		// This temporary field has a known nullish arm and never escapes the serializer.
		if _, null := lowering.placeholderInitialValue(unwrapped, ir.Union).(ir.Box); null {
			return ir.JSONNull{}, &ir.JSONSchema{Kind: "null"}, nil
		}
		return ir.Undefined{}, &ir.JSONSchema{Kind: "undefined"}, nil
	}
	if unwrapped.Kind == ast.KindNullKeyword {
		return ir.JSONNull{}, &ir.JSONSchema{Kind: "null"}, nil
	}
	if unwrapped.Kind == ast.KindObjectLiteralExpression && lowering.recordLiteralElement(unwrapped) != nil {
		value, expressionError := lowering.expression(unwrapped)
		if expressionError != nil {
			return nil, nil, expressionError
		}
		proven := lowering.slotType(unwrapped)
		if lowering.recordElement(proven) == nil {
			proven = lowering.checker.GetTypeAtLocation(unwrapped)
		}
		schema, jsonTypeError := lowering.jsonType(node, proven, 0)
		return value, schema, jsonTypeError
	}
	if unwrapped.Kind == ast.KindArrayLiteralExpression || unwrapped.Kind == ast.KindObjectLiteralExpression {
		literal := ir.ObjectLiteral{Tuple: unwrapped.Kind == ast.KindArrayLiteralExpression}
		schema := &ir.JSONSchema{Kind: "object"}
		if literal.Tuple {
			schema.Kind = "tuple"
		}
		add := func(name string, node *ast.Node) error {
			if name == "toJSON" || name == "__proto__" {
				return lowering.notYet(node, "JSON.stringify a literal with "+name+" semantics")
			}
			for _, field := range literal.Fields {
				if field.Name == name {
					return lowering.notYet(node, "JSON.stringify duplicate literal keys")
				}
			}
			value, child, jsonLiteralFieldError := lowering.jsonLiteralField(node)
			if jsonLiteralFieldError != nil {
				return jsonLiteralFieldError
			}
			if value.Type() == ir.MaybeBoolean {
				return lowering.notYet(node, "JSON.stringify a literal field with a two-word representation")
			}
			schema.Fields = append(
				schema.Fields,
				ir.JSONField{Name: lowering.constant(name), Slot: len(literal.Fields), Schema: child},
			)
			literal.Fields = append(literal.Fields, ir.Field{
				Name:          name,
				Value:         value,
				Nullish:       lowering.fieldNullish(node, value),
				Uninitialized: lowering.uninitializedInitializer(node),
				Unset:         lowering.uninitializedInitializer(node),
			})
			return nil
		}
		if literal.Tuple {
			for index, element := range unwrapped.AsArrayLiteralExpression().Elements.Nodes {
				if element.Kind == ast.KindSpreadElement || element.Kind == ast.KindOmittedExpression {
					return nil, nil, lowering.notYet(element, "JSON.stringify a spread or hole in a literal")
				}
				if addError := add(strconv.Itoa(index), element); addError != nil {
					return nil, nil, addError
				}
			}
		} else {
			for _, property := range unwrapped.AsObjectLiteralExpression().Properties.Nodes {
				if property.Kind != ast.KindPropertyAssignment && property.Kind != ast.KindShorthandPropertyAssignment {
					return nil, nil, lowering.notYet(property, "JSON.stringify a literal with spread or methods")
				}
				key := property.Name()
				if !ast.IsIdentifier(key) && key.Kind != ast.KindStringLiteral && key.Kind != ast.KindNumericLiteral {
					return nil, nil, lowering.notYet(key, "JSON.stringify computed keys")
				}
				name := key.Text()
				if key.Kind == ast.KindNumericLiteral {
					number, parseError := strconv.ParseFloat(name, 64)
					if parseError != nil {
						return nil, nil, lowering.notYet(key, "JSON.stringify this numeric key")
					}
					name = strconv.FormatFloat(number, 'f', -1, 64)
					if _, ok := jsonIndex(name); !ok {
						return nil, nil, lowering.notYet(
							key,
							"JSON.stringify a numeric key outside the array-index range (spell it as a string)",
						)
					}
				}
				value := property
				if property.Kind == ast.KindPropertyAssignment {
					value = property.AsPropertyAssignment().Initializer
				}
				if addError := add(name, value); addError != nil {
					return nil, nil, addError
				}
			}
			// Integer indexes precede other strings, whose order is their insertion order.
			sort.SliceStable(schema.Fields, func(left, right int) bool {
				leftIndex, leftIndexed := jsonIndex(lowering.result.Strings[schema.Fields[left].Name])
				rightIndex, rightIndexed := jsonIndex(lowering.result.Strings[schema.Fields[right].Name])
				if leftIndexed != rightIndexed {
					return leftIndexed
				}
				return leftIndexed && leftIndex < rightIndex
			})
		}
		return literal, schema, nil
	}
	if schema, known := lowering.constructionJson(unwrapped); known {
		value, expressionError := lowering.expression(node)
		return value, schema, expressionError
	}
	proven := lowering.checker.GetTypeAtLocation(node)
	schema, jsonTypeError := lowering.jsonType(node, proven, 0)
	if jsonTypeError != nil {
		return nil, nil, jsonTypeError
	}
	value, expressionError := lowering.expression(node)
	if expressionError != nil {
		return nil, nil, expressionError
	}
	return lowering.jsonReferenceValue(value, proven, schema), schema, nil
}
func jsonIndex(name string) (uint64, bool) {
	number, parseError := strconv.ParseUint(name, 10, 32)
	return number, parseError == nil && number < 4294967295 && strconv.FormatUint(number, 10) == name
}
func (lowering *lowering) jsonType(node *ast.Node, subjectType *checker.Type, depth int) (*ir.JSONSchema, error) {
	if depth == 0 && lowering.censusCallReturnsUndefined(node) {
		return &ir.JSONSchema{Kind: "undefined"}, nil
	}
	if depth > 64 {
		return nil, lowering.notYet(node, "JSON.stringify recursive array types")
	}
	if subjectType.Flags()&checker.TypeFlagsUndefined != 0 {
		return &ir.JSONSchema{Kind: "undefined"}, nil
	}
	if subjectType.Flags()&checker.TypeFlagsNever != 0 {
		return &ir.JSONSchema{Kind: "undefined"}, nil
	}
	if subjectType.Flags()&checker.TypeFlagsNull != 0 {
		return &ir.JSONSchema{Kind: "null"}, nil
	}
	of, known := lowering.representation(subjectType)
	if !known {
		return nil, lowering.notYet(node, "JSON.stringify a value of type "+lowering.checker.TypeToString(subjectType))
	}
	kinds := map[ir.Type]string{
		ir.Number:       "number",
		ir.Boolean:      "boolean",
		ir.String:       "string",
		ir.Map:          "map",
		ir.Closure:      "function",
		ir.MaybeNumber:  "maybe_number",
		ir.MaybeBoolean: "maybe_boolean",
		ir.Union:        "union",
	}
	if of == ir.Record {
		child, jsonTypeError := lowering.jsonType(
			node,
			lowering.recordElement(lowering.checker.GetNonNullableType(subjectType)),
			depth+1,
		)
		if jsonTypeError != nil {
			return nil, jsonTypeError
		}
		if child.Kind == "function" || child.Kind == "union" {
			return nil, lowering.notYet(node, "JSON.stringify record values that may provide a callable toJSON")
		}
		return &ir.JSONSchema{Kind: "record", Element: child}, nil
	}
	if of == ir.Array {
		element := lowering.elementTypeOfArray(lowering.checker.GetNonNullableType(subjectType))
		if _, extraElement, known := lowering.nodeArrayLayoutOf(
			lowering.checker.GetNonNullableType(subjectType),
		); known {
			element = extraElement
		}
		if element == nil {
			return nil, lowering.notYet(node, "JSON.stringify an array without a proven element type")
		}
		child, jsonTypeError := lowering.jsonType(node, element, depth+1)
		return &ir.JSONSchema{Kind: "array", Element: child}, jsonTypeError
	}
	if of == ir.Object || of == ir.Weak {
		return lowering.jsonReference(node, subjectType, of)
	}
	reference := false
	if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
		for _, memberType := range subjectType.Types() {
			child, jsonTypeError := lowering.jsonType(node, memberType, depth+1)
			if jsonTypeError != nil {
				return nil, jsonTypeError
			}
			if of == ir.Union &&
				(child.Kind == "array" || child.Kind == "object" || child.Kind == "tuple" || child.Kind == "record") {
				return nil, lowering.notYet(
					node,
					"JSON.stringify a union containing containers without runtime element metadata",
				)
			}
			reference = reference || child.Kind == "reference"
		}
	}
	if of == ir.Union && reference {
		// A union holding an object reference is read by its heap header like any union, and the
		// object it holds is described from its allocation.
		return &ir.JSONSchema{Kind: "reference"}, nil
	}
	kind, ok := kinds[of]
	if !ok {
		return nil, lowering.notYet(node, "JSON.stringify this representation")
	}
	return &ir.JSONSchema{Kind: kind}, nil
}

// A shorthand name is a property symbol, not the binding it reads. Resolve
// the value symbol just as ordinary object-literal lowering does. Its declared
// type describes the stored representation even when the occurrence is narrowed.
func (lowering *lowering) jsonLiteralField(node *ast.Node) (ir.Expression, *ir.JSONSchema, error) {
	if node.Kind != ast.KindShorthandPropertyAssignment {
		return lowering.jsonInput(node)
	}
	value, shorthandError := lowering.shorthand(node)
	if shorthandError != nil {
		return nil, nil, shorthandError
	}
	symbol := lowering.checker.GetShorthandAssignmentValueSymbol(node)
	if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
		symbol = lowering.checker.GetAliasedSymbol(symbol)
	}
	if symbol == nil {
		return nil, nil, lowering.notYet(node, "JSON.stringify shorthand without a value binding")
	}
	proven := lowering.checker.GetTypeOfSymbol(symbol)
	schema, jsonTypeError := lowering.jsonType(node.Name(), proven, 0)
	if jsonTypeError != nil {
		return nil, nil, jsonTypeError
	}
	return lowering.jsonReferenceValue(value, proven, schema), schema, nil
}

// jsonReferenceRead is an object reference JSON.stringify prints, and the type it was proven at,
// judged by jsonReferenceReach once every shape the program makes is known.
type jsonReferenceRead struct {
	node   *ast.Node
	proven *checker.Type
}

// jsonReference admits an object reference, which json_objects.c prints from its allocation at run
// time: its actual names in Node's order, each slot by the representation byte its last write left,
// never by this type, which a cast can make lie. What the type can reach is judged after lowering
// (jsonReferenceReach), when the shapes it may really be are all known.
func (lowering *lowering) jsonReference(node *ast.Node, subjectType *checker.Type, of ir.Type) (*ir.JSONSchema, error) {
	if of == ir.Weak {
		return nil, lowering.notYet(
			node,
			"JSON.stringify a Weak reference (Node follows it, so what it reaches could close a cycle)",
		)
	}
	present := lowering.checker.GetNonNullableType(subjectType)
	members := []*checker.Type{present}
	if present.Flags()&checker.TypeFlagsUnion != 0 {
		members = present.Types()
	}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsObject == 0 || checker.IsTupleType(member) {
			return nil, lowering.notYet(
				node,
				"JSON.stringify a value of type "+
					lowering.checker.TypeToString(subjectType)+
					" held as an object reference",
			)
		}
	}
	lowering.jsonReferenceReads = append(
		lowering.jsonReferenceReads,
		jsonReferenceRead{node: node, proven: subjectType},
	)
	return &ir.JSONSchema{Kind: "reference"}, nil
}

// jsonReferenceValue holds an object reference where the encoder reads a union. An object held as
// T | null keeps null as a null pointer (representation), which a union reads as undefined, so that
// one becomes the union's null; T and T | undefined are the union as they are.
func (lowering *lowering) jsonReferenceValue(
	value ir.Expression,
	proven *checker.Type,
	schema *ir.JSONSchema,
) ir.Expression {
	if schema.Kind != "reference" || value.Type() != ir.Object {
		return value
	}
	if lowering.includesNull(proven) {
		return ir.Logical{Left: value, Right: ir.Box{Value: ir.Null{Of: ir.Object}}, Of: ir.Union, KeepTruthy: true}
	}
	return fit(value, ir.Union)
}

// jsonReferenceReach refuses what an object reference JSON.stringify prints can reach and the
// runtime can't print as Node does, judged as the cycle finder judges reach: through every field,
// element and value, and every object type the program makes that can be seen as a type reached,
// with fields that type doesn't show. A function is left, as Node omits it. It runs after
// graphTypes, so a graph type is known; json_objects.c stops at run time on what a type can't show.
// A first-link lowering's run gathers each read's stop and judges the next read (cycleFinder.stop): a
// read stops at most once, so the reads are judged to the end and ask no run again of their own.
func (finder *cycleFinder) jsonReferenceReach() error {
	for _, read := range finder.l.jsonReferenceReads {
		// A first-link lowering passes over a read inside a trapped unit: the unit's stub replaced its code, so it
		// never prints what the value can reach. A live read still stops here, which traps it, and the run again
		// passes over it, where it met the read again, a Gap that abandoned findCycles' judgment (#wavembw, wall 9).
		if finder.l.firstLinkSkips(read.node) {
			continue
		}
		seen := map[*checker.Type]bool{}
		queue := []*checker.Type{read.proven}
		for len(queue) != 0 {
			proven := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			if proven == nil || seen[proven] {
				continue
			}
			seen[proven] = true
			reason, next := finder.jsonReach(proven)
			if reason != "" {
				stop := finder.l.notYet(read.node, "JSON.stringify "+reason)
				if finder.stop(stop, false) {
					return stop
				}
				break
			}
			queue = append(queue, next...)
		}
	}
	return nil
}

// jsonReach is why JSON.stringify can't print what holds a value of this type, or else the types
// it holds.
func (finder *cycleFinder) jsonReach(proven *checker.Type) (string, []*checker.Type) {
	lowering := finder.l
	name := lowering.checker.TypeToString(proven)
	if finder.weak(proven) {
		return "a value that can reach a Weak reference, " +
			name +
			" (Node follows it, so what it reaches could close a cycle)", nil
	}
	if lowering.result.GraphTypes[int(proven.Id())] {
		return "a value that can reach " + name + ", a graph type whose values may form a cycle", nil
	}
	if proven.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		return "", proven.Types()
	}
	if proven.Flags()&checker.TypeFlagsObject == 0 {
		return "", nil
	}
	if len(lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) != 0 {
		return "a value that can reach " + name + ", a class itself", nil
	}
	if finder.isFunction(proven) {
		return "", nil
	}
	if element := lowering.recordElement(proven); element != nil {
		return "", []*checker.Type{element}
	}
	if lowering.isArrayType(proven) || checker.IsTupleType(proven) {
		return "", lowering.checker.GetTypeArguments(proven)
	}
	if lowering.jsonLibrary(proven, map[*checker.Type]bool{}) && !lowering.isLibraryType(proven, errorClasses...) {
		return "a value that can reach " + name + ", a library value whose own fields aren't what Node prints", nil
	}
	// The checker's properties of a class include what its bases declare: a toJSON a base declares is
	// on the prototype chain, and Node calls it as it calls the leaf's own.
	if lowering.checker.GetPropertyOfType(proven, "toJSON") != nil {
		return "a value that can reach " + name + ", which has a toJSON member", nil
	}
	next := []*checker.Type{}
	for _, property := range lowering.checker.GetPropertiesOfType(proven) {
		if accessorSymbol(property) && literalAccessor(property) {
			return "a value that can reach " + name + ", whose own getter Node calls", nil
		}
	}
	for _, field := range finder.fields(proven) {
		next = append(next, lowering.checker.GetTypeOfSymbol(field))
	}
	for _, shape := range finder.shapeCandidates(proven) {
		if shape != proven && lowering.checker.IsTypeAssignableTo(lowering.relatedShape(shape), proven) {
			next = append(next, shape)
		}
	}
	return "", next
}

// jsonLibrary reports whether a type is the library's, the prelude's or Node's, or a class extending one:
// such a value's storage is its own (a Date's, an Error's, a Map's), never the own fields Node prints. An
// interface extending one declares no storage; the allocation behind it is judged as its own shape.
// Mutates: seen is the walk's record of the types it has judged, shared down the recursion so a type that
// holds itself ends the walk.
func (lowering *lowering) jsonLibrary(proven *checker.Type, seen map[*checker.Type]bool) bool {
	if seen[proven] {
		return false
	}
	seen[proven] = true
	if symbol := lowering.unbranded(proven).Symbol(); symbol != nil && libraryDeclared(symbol) {
		return true
	}
	if !isClassInstance(proven) {
		return false
	}
	for _, base := range lowering.classBases(proven) {
		if lowering.jsonLibrary(base, seen) {
			return true
		}
	}
	return false
}

// literalAccessor reports whether an accessor is an object literal's own, which Node calls when it
// prints the object; a class's is on its prototype, which Node leaves.
func literalAccessor(property *ast.Symbol) bool {
	for _, declaration := range property.Declarations {
		if declaration.Parent != nil && declaration.Parent.Kind == ast.KindObjectLiteralExpression {
			return true
		}
	}
	return false
}
