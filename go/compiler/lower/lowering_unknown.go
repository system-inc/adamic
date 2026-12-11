package lower

import (
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

func dynamicObjectType(proven *checker.Type) bool {
	if proven.Flags()&(checker.TypeFlagsUnknown|checker.TypeFlagsNonPrimitive) != 0 {
		return true
	}
	if proven.Flags()&(checker.TypeFlagsIntersection|checker.TypeFlagsUnion) != 0 {
		for _, part := range proven.Types() {
			if dynamicObjectType(part) {
				return true
			}
		}
	}
	return false
}

func (lowering *lowering) inProperty(node *ast.Node) (ir.Expression, error) {
	binary := node.AsBinaryExpression()
	key := ast.SkipParentheses(binary.Left)
	if key.Kind != ast.KindStringLiteral {
		return nil, lowering.notYet(key, "in with a key other than a string literal (dynamic key coercion)")
	}
	if strings.ContainsRune(key.Text(), 0) {
		return nil, lowering.notYet(key, "in with a NUL key (native shape names)")
	}
	if reason := lowering.privateKeyHazard(binary.Right, key); reason != "" {
		return nil, lowering.notYet(key, "in when "+reason)
	}
	// "key" in value narrows a union of object types to the members that declare the key, and any
	// object carrying that key passes, so the narrowed member's fields would be read on trust. The
	// sound use is presence on an unknown or single object type, where reads stay dynamic.
	if right := lowering.checker.GetNonNullableType(
		lowering.checker.GetTypeAtLocation(binary.Right),
	); right.Flags()&checker.TypeFlagsUnion != 0 {
		objects := 0
		for _, member := range right.Types() {
			if member.Flags()&checker.TypeFlagsObject != 0 {
				objects++
			}
		}
		if objects > 1 {
			return nil, &Refused{
				Where: lowering.program.Where(node),
				What:  "in that narrows a union of object types (any object with the key passes)",
				Fix:   "use a discriminant, or a Map",
			}
		}
	}
	if checker.IsTupleType(lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(binary.Right))) {
		return nil, lowering.notYet(binary.Right, "in on a tuple (array presence metadata)")
	}
	if key.Text() == "stack" ||
		key.Text() == "cause" ||
		key.Text() == "errno" ||
		key.Text() == "syscall" ||
		key.Text() == "path" {
		return nil, lowering.notYet(key, "in on an Error internal or optional property (host descriptor metadata)")
	}
	if reason := lowering.presenceHazard(key.Text(), lowering.typedPresenceReceiver(binary.Right)); reason != "" {
		return nil, lowering.notYet(node, "in when "+reason)
	}
	if lowering.classes[lowering.symbol(ast.SkipParentheses(binary.Right))] != nil {
		return nil, lowering.notYet(binary.Right, "in on a class constructor (static property presence descriptors)")
	}
	object, expressionError := lowering.expression(binary.Right)
	if expressionError != nil {
		return nil, expressionError
	}
	if object.Type() != ir.Object && object.Type() != ir.Array && object.Type() != ir.Union {
		return nil, lowering.notYet(binary.Right, "in on this runtime representation")
	}
	return ir.HasProperty{Object: fit(object, ir.Union), Name: key.Text()}, nil
}

func (lowering *lowering) dynamicProperty(node *ast.Node, object ir.Expression, name string) (ir.Expression, error) {
	if strings.ContainsRune(name, 0) {
		return nil, lowering.notYet(node, "a dynamic property name containing NUL (native shape names)")
	}
	if lowering.dynamicReadHazard(name) {
		return nil, lowering.notYet(
			node,
			"a dynamic getter or method read, or a nullable field (runtime dispatch, slot tags and narrowed rereads)",
		)
	}
	// Prototype function values and dynamic array elements need callable and element metadata.
	switch name {
	case "constructor", "__proto__", "toString", "valueOf", "hasOwnProperty", "isPrototypeOf", "propertyIsEnumerable",
		"toLocaleString", "__defineGetter__", "__defineSetter__", "__lookupGetter__", "__lookupSetter__", "map",
		"filter", "push", "pop", "slice", "join", "entries", "values", "keys":
		return nil, lowering.notYet(node, "a dynamic prototype property value (intrinsic identity and ToPrimitive)")
	}
	value := ir.Expression(ir.DynamicProperty{Object: object, Name: name})
	of, typeOfError := lowering.typeOf(node)
	if typeOfError != nil {
		return nil, typeOfError
	}
	if of != ir.Union {
		value = ir.Narrow{Value: value, To: of}
	}
	lowering.graphDynamicSite = node
	return value, nil
}

// A dynamic read can be converted with String only when every program shape's field of that
// name is scalar. This is a conservative closed-program proof, not a promise from unknown.
func (lowering *lowering) dynamicScalarProperty(node *ast.Node) bool {
	read := ast.SkipParentheses(node)
	if ast.IsIdentifier(read) {
		symbol := lowering.symbol(read)
		if symbol != nil &&
			len(symbol.Declarations()) == 1 &&
			symbol.Declarations()[0].Kind == ast.KindVariableDeclaration {
			declaration := symbol.Declarations()[0]
			if declaration.Parent.Flags&ast.NodeFlagsConst != 0 &&
				declaration.AsVariableDeclaration().Initializer != nil {
				read = ast.SkipParentheses(declaration.AsVariableDeclaration().Initializer)
			}
		}
	}
	if read.Kind != ast.KindPropertyAccessExpression {
		return false
	}
	name := read.Name().Text()
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil {
		return false
	}
	known := true
	var visit ast.Visitor
	visit = func(candidate *ast.Node) bool {
		if candidate.Kind == ast.KindObjectLiteralExpression ||
			candidate.Kind == ast.KindNewExpression ||
			candidate.Kind == ast.KindArrayLiteralExpression {
			if field := lowering.checker.GetPropertyOfType(
				lowering.checker.GetTypeAtLocation(candidate),
				name,
			); field != nil {
				proven := lowering.checker.GetTypeOfSymbol(field)
				if !lowering.writable(proven) {
					known = false
				}
			}
		}
		candidate.ForEachChild(visit)
		return false
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return known
}

// Unknown views must preserve runtime tags. Opaque host objects and tuples have additional
// JavaScript properties their native layouts do not yet describe.
func (lowering *lowering) unknownView(node *ast.Node, own, contextual *checker.Type) error {
	if !dynamicObjectType(contextual) {
		return nil
	}
	// Library intrinsics lower their arguments with their own schema or operation. Their
	// declaration's unknown parameter does not create an unknown runtime view.
	outer := node
	for outer.Parent != nil && outer.Parent.Kind == ast.KindParenthesizedExpression {
		outer = outer.Parent
	}
	if outer.Parent != nil && outer.Parent.Kind == ast.KindCallExpression {
		// Array.isArray's builtin reads only its argument's array brand and hands no value out (ir.ArrayIsArray), so
		// the argument is no unknown view. librarySymbol misses it, since its root carries the prelude's merged
		// readonly unknown[] overload; arrayPredicateMember is the test that knows the builtin (#gcec0bx).
		if lowering.isArrayPredicateCall(outer.Parent) && outer.Parent.AsCallExpression().Arguments.Nodes[0] == outer {
			return nil
		}
		callee := outer.Parent.AsCallExpression().Expression
		if lowering.librarySymbol(lowering.memberSymbol(callee)) {
			return nil
		}
		if callee.Kind == ast.KindPropertyAccessExpression &&
			callee.Name().Text() == "stringify" &&
			lowering.isLibraryGlobal(callee.AsPropertyAccessExpression().Expression, "JSON") {
			return nil
		}
	}
	if lowering.includesNull(own) && own.Flags()&checker.TypeFlagsNull == 0 {
		if held, known := lowering.representation(own); known && held != ir.Union {
			return lowering.notYet(
				node,
				"a nullable reference viewed as unknown or object (null and undefined slot tags)",
			)
		}
	}
	present := lowering.checker.GetNonNullableType(own)
	// An Apple object is a box around an Objective-C pointer (foreign.c), with no fields a run-time
	// key read could find: on Node it doesn't exist at all, so no answer is right. The walk follows
	// the reach, as the checks below do, since an unknown hands out what it holds one read at a time.
	if lowering.reaches(present, lowering.appleObject, map[*checker.Type]bool{}) {
		return lowering.notYet(node, "an Apple object viewed as unknown or object (Objective-C property metadata)")
	}
	// A WeakMap or WeakSet holds nothing a run-time read could find, and Node's reads answer from its
	// class (String gives [object WeakSet], `in` gives false), which neither backend's unknown keeps. The
	// walk follows the reach, as the Apple object's does, so a field holding one stops too (Runtime's must
	// on #hcgy751's W1).
	if lowering.reaches(present, lowering.weakCollectionType, map[*checker.Type]bool{}) {
		return lowering.notYet(node, "a WeakMap or WeakSet viewed as unknown or object (weak collection metadata)")
	}
	if held, known := lowering.representation(present); known && held == ir.Closure {
		return lowering.notYet(node, "a function viewed as unknown or object (dynamic function descriptors)")
	}
	for _, name := range []string{"JSON", "Math", "Reflect"} {
		if lowering.isLibraryGlobal(ast.SkipParentheses(node), name) {
			return lowering.notYet(
				node,
				"an intrinsic identity viewed as unknown or object (dynamic object descriptors)",
			)
		}
	}
	for _, field := range lowering.checker.GetPropertiesOfType(present) {
		if lowering.includesNull(lowering.checker.GetTypeOfSymbol(field)) {
			return lowering.notYet(
				node,
				"an object with a nullable field viewed as unknown or object (null and undefined slot tags)",
			)
		}
	}
	if lowering.reaches(present, lowering.nullableReferenceArray, map[*checker.Type]bool{}) {
		return lowering.notYet(
			node,
			"an array with a nullable element viewed as unknown or object (null and undefined element tags)",
		)
	}
	if checker.IsTupleType(present) {
		return lowering.notYet(node, "a tuple viewed as unknown or object (array presence metadata)")
	}
	// A tuple an unknown holds is read by a run-time key as an array (#g187f1e), which natively it
	// isn't: where an element is optional or rest, its shape can't say its length on Node.
	if lowering.reaches(present, variableTuple, map[*checker.Type]bool{}) {
		return lowering.notYet(
			node,
			"a tuple with optional or rest elements viewed as unknown or object (tuple length)",
		)
	}
	if lowering.isLibraryType(
		present,
		"Map",
		"ReadonlyMap",
		"Set",
		"ReadonlySet",
		"RegExp",
		"Date",
		"Stats",
		"Hash",
		"Buffer",
	) {
		return lowering.notYet(
			node,
			"an opaque host or collection value viewed as unknown or object (dynamic property metadata)",
		)
	}
	return nil
}

// unknownElementView judges an array handed to an array whose element is unknown as each of its elements
// viewed as unknown, since the read of an unknown[] element (#v6st7tf) hands each one out as an unknown that
// later reads (JSON.stringify, Array.isArray, a run-time key) take by its own storage. So an element gets the
// checks unknownView gives a value, and a tuple anywhere in an element's reach stops here: natively a tuple is
// an object that can't answer Array.isArray, length or JSON.stringify as Node does (Language's musts on
// #v6st7tf, a JSON of a held object's tuple field stopping at run time). A tuple itself handed where the array
// goes stops for the same reason. The read's run-time backstop (ir.UnknownElementRepresentationStop) stays
// behind this, for any slot the read can't decode.
func (lowering *lowering) unknownElementView(node *ast.Node, slot *checker.Type) error {
	array := lowering.concrete(lowering.checker.GetNonNullableType(slot))
	if !lowering.isArrayType(array) ||
		lowering.concrete(lowering.elementTypeOfArray(array)).Flags()&checker.TypeFlagsUnknown == 0 {
		return nil
	}
	own := lowering.concrete(lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(node)))
	members := []*checker.Type{own}
	if own.Flags()&checker.TypeFlagsUnion != 0 {
		members = own.Types()
	}
	for _, member := range members {
		member = lowering.concrete(member)
		if checker.IsTupleType(member) || !lowering.isArrayType(member) {
			if lowering.reaches(member, checker.IsTupleType, map[*checker.Type]bool{}) {
				return lowering.notYet(
					node,
					"a tuple in an element read out of readonly unknown[] (array presence metadata)",
				)
			}
			continue
		}
		element := lowering.elementTypeOfArray(member)
		if lowering.reaches(element, checker.IsTupleType, map[*checker.Type]bool{}) {
			return lowering.notYet(
				node,
				"a tuple in an element read out of readonly unknown[] (array presence metadata)",
			)
		}
		if unknownViewError := lowering.unknownView(
			node,
			element,
			lowering.elementTypeOfArray(array),
		); unknownViewError != nil {
			return unknownViewError
		}
	}
	return nil
}

// reaches says whether a value of this type is, or reaches through its fields, its index signatures'
// values, its elements or a union's members, an object type found says yes to. The walk follows the
// reach, not only the value's own fields, because an unknown hands out what it holds one read at a
// time: an object's field or a record's value holding such a value passes the nullable-field test
// above.
// Mutates: seen is the walk's record of the types it has met, shared down the recursion so a type that holds
// itself ends the walk.
func (lowering *lowering) reaches(
	proven *checker.Type,
	found func(*checker.Type) bool,
	seen map[*checker.Type]bool,
) bool {
	concreteType := lowering.concrete(proven)
	if seen[concreteType] {
		return false
	}
	seen[concreteType] = true
	if concreteType.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range concreteType.Types() {
			if lowering.reaches(member, found, seen) {
				return true
			}
		}
		return false
	}
	if concreteType.Flags()&checker.TypeFlagsObject == 0 {
		return false
	}
	if found(concreteType) {
		return true
	}
	if lowering.isArrayType(concreteType) {
		return lowering.reaches(lowering.elementTypeOfArray(concreteType), found, seen)
	}
	for _, field := range lowering.checker.GetPropertiesOfType(concreteType) {
		if lowering.reaches(lowering.checker.GetTypeOfSymbol(field), found, seen) {
			return true
		}
	}
	// A record's values, a string or number index signature's, are handed out by a key read as a
	// field's are (Language's z1).
	for _, info := range lowering.checker.GetIndexInfosOfType(concreteType) {
		if lowering.reaches(info.ValueType(), found, seen) {
			return true
		}
	}
	return false
}

// nullableReferenceArray says whether this is an array whose elements may be null and are held as
// references (a Point | null, a number[] | null, a null). Such an array holds null as a null pointer,
// which a run-time key read (union.c's keyed_array_element) can't tell from undefined, so it would
// read a null element as undefined (#ys4naww, Language's k07, k12 and k02). A string | null or a
// Point | null | undefined is boxed as a Union, whose null is its own, and reads right. A tuple, read
// as an array too (#g187f1e), holds such an element's null as a null pointer in its slot, so its
// elements are held to the same test (union.c's keyed_tuple_slot).
func (lowering *lowering) nullableReferenceArray(proven *checker.Type) bool {
	if checker.IsTupleType(proven) {
		return slices.ContainsFunc(lowering.checker.GetTypeArguments(proven), lowering.nullableReference)
	}
	return lowering.isArrayType(proven) && lowering.nullableReference(lowering.elementTypeOfArray(proven))
}

// nullableReference says whether a value of this type may be null and isn't held as a Union, whose
// null is its own. A representation not known says yes too, so the guard doesn't lean on valueType's
// NotYet for an element it can't place.
func (lowering *lowering) nullableReference(element *checker.Type) bool {
	if !lowering.includesNull(element) {
		return false
	}
	held, known := lowering.representation(element)
	return !known || held != ir.Union
}

// appleObject says whether this is an Apple class or protocol, declared in a binding file
// (lowering_foreign.go's isForeign): its values are foreign boxes. A class of an Adamic-written apple/ module
// is the program's own and isn't one.
func (lowering *lowering) appleObject(proven *checker.Type) bool {
	return isForeign(lowering.unbranded(proven).Symbol())
}

// weakCollectionType says whether this is lib's WeakMap or WeakSet, which unknownView stops wherever an
// unknown reaches one.
func (lowering *lowering) weakCollectionType(proven *checker.Type) bool {
	return lowering.isLibraryType(proven, "WeakMap", "WeakSet")
}

// variableTuple says whether this is a tuple with an optional or rest element, whose length on Node
// natively its shape can't say: a left-out optional element is a slot holding undefined (tupleLiteral),
// as one written undefined is, so [1] and [1, undefined] of [number, string?] are alike natively, where
// Node's lengths are 1 and 2. The static read refuses that length too (tupleLength).
func variableTuple(proven *checker.Type) bool {
	return checker.IsTupleType(proven) &&
		checker.CombinedFlagsOfTupleType(proven.TargetTupleType())&checker.ElementFlagsNonRequired != 0
}

// A key that could denote a getter or a prototype method cannot yet be read dynamically.
func (lowering *lowering) dynamicReadHazard(name string) bool {
	if lowering.accessorNames[name] {
		return true
	}
	for _, declaration := range lowering.classes {
		for _, member := range declaration.Members() {
			if text, named := memberKeyText(
				member,
			); named && text == name && member.Kind != ast.KindPropertyDeclaration {
				return true
			}
		}
	}
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil {
		return true
	}
	nullable := false
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindObjectLiteralExpression || node.Kind == ast.KindNewExpression {
			if field := lowering.checker.GetPropertyOfType(
				lowering.checker.GetTypeAtLocation(node),
				name,
			); field != nil && lowering.includesNull(lowering.checker.GetTypeOfSymbol(field)) {
				nullable = true
			}
		}
		node.ForEachChild(visit)
		return false
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return nullable
}

// typedPresenceReceiver says whether an in test's receiver takes family 65's typed road (#2hzryxh): the checker
// proves it one object type that declares fields, an interface's, a class instance's or a literal's, read as the
// instance being lowered makes it (concrete), so a type parameter given one such type takes it. Unknown, object,
// any, Object, {}, a union or an intersection leaves the receiver's origin unresolved, so it keeps presenceHazard's
// whole scan: the unknown half is held (Adamic's ruling on #bbssdcy, Nov 23 03:50Z).
func (lowering *lowering) typedPresenceReceiver(receiver *ast.Node) bool {
	proven := lowering.checker.GetNonNullableType(lowering.concrete(lowering.checker.GetTypeAtLocation(receiver)))
	if proven.Flags()&checker.TypeFlagsObject == 0 || lowering.isLibraryType(proven, "Object", "Function") {
		return false
	}
	return len(lowering.checker.GetPropertiesOfType(proven)) > 0
}

// Native absent-spread slots and ambient class fields are storage, not proof of JS presence. A typed
// receiver (typedPresenceReceiver) sets the spread clause aside, whatever spread made the object it holds: a
// spread copies presence per slot, from its actual source's own keys and never its type, and an absent source
// copies none (reuse.go's spreadCopy), so the in test answers from the copy's bits and then its prototype's
// names (union.c's has_property), as Node does. The class clauses below still judge every receiver.
func (lowering *lowering) presenceHazard(name string, typed bool) string {
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil {
		return "runtime shapes are not known"
	}
	reason := ""
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindObjectLiteralExpression && !typed {
			for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
				if property.Kind == ast.KindSpreadAssignment &&
					lowering.includesUndefined(
						lowering.checker.GetTypeAtLocation(property.AsSpreadAssignment().Expression),
					) {
					reason = "a possibly absent spread has no property presence descriptors"
				}
			}
		}
		if node.Kind == ast.KindClassDeclaration {
			for _, member := range node.Members() {
				text, named := memberKeyText(member)
				if named && member.Kind == ast.KindMethodDeclaration && text == name {
					for _, parameter := range member.Parameters() {
						if held, known := lowering.representation(
							lowering.checker.GetTypeAtLocation(parameter.Name()),
						); known && slotless(held) {
							reason = "a method's presence is not in its native dispatch table"
						}
					}
					for _, signature := range lowering.checker.GetSignaturesOfType(
						lowering.checker.GetTypeAtLocation(member),
						checker.SignatureKindCall,
					) {
						if held, known := lowering.representation(
							lowering.checker.GetReturnTypeOfSignature(signature),
						); known && slotless(held) {
							reason = "a method's presence is not in its native dispatch table"
						}
					}
				}
				if named && text == name && ast.HasSyntacticModifier(member, ast.ModifierFlagsAmbient) {
					reason = "an ambient class field has no JavaScript own property"
				}
			}
		}
		node.ForEachChild(visit)
		return false
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return reason
}
