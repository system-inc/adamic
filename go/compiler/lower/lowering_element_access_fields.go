package lower

import (
	"fmt"
	"math"
	"reflect"
	"strconv"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// A finite key reads the same own data slots as named access. Ordinary IR calls
// hold the receiver before evaluating the key, including a key that replaces it.
func (lowering *lowering) finiteElementRead(node *ast.Node, object ir.Expression) (ir.Expression, error) {
	access := node.AsElementAccessExpression()
	names, tests, fields, finiteKeyFieldsError := lowering.finiteKeyFields(node)
	if finiteKeyFieldsError != nil {
		return nil, finiteKeyFieldsError
	}
	result, typeOfError := lowering.typeOf(node)
	if typeOfError != nil {
		return nil, typeOfError
	}
	key, expressionError := lowering.expression(access.ArgumentExpression)
	if expressionError != nil {
		return nil, expressionError
	}
	builder := lowering.libraryArrayBuilder([]ir.Expression{object, key})
	heldObject, heldKey := builder.read(builder.parameters[0]), builder.read(builder.parameters[1])
	var read ir.Expression
	for index, name := range names {
		stored, _ := lowering.representation(lowering.checker.GetTypeOfSymbol(fields[index]))
		property := ir.Property{
			Object: heldObject,
			Name:   name,
			Of:     stored,
			Absent: fields[index].Flags()&ast.SymbolFlagsOptional != 0,
		}
		if stored == ir.Union {
			property.HeldWhere = lowering.program.Where(node)
		}
		read = fit(property, result)
		if read.Type() != result {
			return nil, lowering.notYet(node, "a computed field with differently represented alternatives")
		}
		builder.body = append(builder.body, ir.If{
			Condition: ir.Binary{Operator: ir.Equal, Left: heldKey, Right: tests[index]},
			Then:      []ir.Statement{ir.Return{Value: read}},
		})
	}
	builder.body = append(
		builder.body,
		ir.Panic{
			Message: ir.StringConstant{Index: lowering.constant("computed object key outside its proven finite union")},
		},
	)
	value := builder.finish("element_access_fields", read)
	if result.IsReference() &&
		result != ir.Union &&
		!lowering.includesUndefined(lowering.checker.GetTypeAtLocation(node)) &&
		!lowering.acceptsUndefined(node) {
		for _, field := range fields {
			if lowering.includesUndefined(lowering.checker.GetTypeOfSymbol(field)) {
				return lowering.computedFieldPresence(node, value), nil
			}
		}
	}
	return lowering.defined(node, value), nil
}

// finiteKeyFields is the one proof that a computed key names only own data fields of its receiver, which
// the read (finiteElementRead) and the write (finiteElementWrite) both stand on, so neither can admit a
// key the other refuses. Each member of the key's type must be a literal that names a field (literalKeyName)
// held as one data slot, of one representation in every receiver alternative. It gives each field's name,
// the test that matches the run-time key to it, and its symbol, or the NotYet for the first member it
// can't prove.
func (lowering *lowering) finiteKeyFields(node *ast.Node) ([]string, []ir.Expression, []*ast.Symbol, error) {
	access := node.AsElementAccessExpression()
	receiver := lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(access.Expression))
	// A key typed by a type parameter is read as the instance being lowered binds it (concrete), as every
	// type in a generic body is: readPackageJsonField's K extends keyof PackageJson is one field's name in
	// each instance, which this proof serves as any literal key (#e24qsqx). The receiver is read as written,
	// so one generic in the key keeps its stop. Unbound, the key stays the type parameter and stops below.
	keyType := lowering.concrete(lowering.checker.GetTypeAtLocation(access.ArgumentExpression))
	members := []*checker.Type{keyType}
	if keyType.Flags()&checker.TypeFlagsUnion != 0 {
		members = keyType.Types()
	}
	names := []string{}
	tests := []ir.Expression{}
	fields := []*ast.Symbol{}
	for _, member := range members {
		name, named := literalKeyName(member)
		if !named && member.Flags()&checker.TypeFlagsNumberLiteral != 0 {
			return nil, nil, nil, lowering.notYet(node, "a computed numeric key outside exact integer names")
		}
		if !named {
			return nil, nil, nil, lowering.notYet(node, describe(node))
		}
		var test ir.Expression
		if member.Flags()&checker.TypeFlagsNumberLiteral != 0 {
			number, parseError := strconv.ParseFloat(name, 64)
			if parseError != nil {
				// Invariant: literalKeyName spells a number key as an exact integer, which parses back to the
				// number the key holds.
				panic(fmt.Sprintf("the numeric key name %q doesn't parse: %v", name, parseError))
			}
			test = ir.NumberConstant{Value: number}
		} else {
			test = ir.StringConstant{Index: lowering.constant(name)}
		}
		field := lowering.checker.GetPropertyOfType(receiver, name)
		if field == nil ||
			accessorSymbol(field) ||
			(lowering.accessorNames[name] && field.Flags()&ast.SymbolFlagsOptional != 0) ||
			name == "__proto__" {
			return nil, nil, nil, lowering.notYet(node, "a computed key without an own data field")
		}
		for _, declaration := range field.Declarations() {
			if load.IsLibrary(ast.GetSourceFileOfNode(declaration)) || declaration.Kind == ast.KindMethodDeclaration {
				return nil, nil, nil, lowering.notYet(node, "a computed prototype or method read")
			}
		}
		stored, known := lowering.representation(lowering.checker.GetTypeOfSymbol(field))
		if !known ||
			censusFieldSlotless(stored) ||
			stored == ir.Weak ||
			lowering.includesNull(lowering.checker.GetTypeOfSymbol(field)) {
			return nil, nil, nil, lowering.notYet(node, "a computed field with an unsupported representation")
		}
		if receiver.Flags()&checker.TypeFlagsUnion != 0 {
			for _, alternative := range receiver.Types() {
				own := lowering.checker.GetPropertyOfType(alternative, name)
				if own == nil {
					return nil, nil, nil, lowering.notYet(node, "a computed field absent from a receiver alternative")
				}
				held, known := lowering.representation(lowering.checker.GetTypeOfSymbol(own))
				if !known || held != stored {
					return nil, nil, nil, lowering.notYet(
						node,
						"a computed field stored differently across receiver alternatives",
					)
				}
			}
		}
		names = append(names, name)
		tests = append(tests, test)
		fields = append(fields, field)
	}
	if len(names) == 0 {
		return nil, nil, nil, lowering.notYet(node, "a computed key without finite alternatives")
	}
	return names, tests, fields, nil
}

// literalKeyName is the own field name a literal key type names, spelled as the key reads at run time: a
// string literal as written, and a number literal that's an exact integer as String writes it, -0 as 0. A
// number with a fraction or past 2^53, whose spelling this doesn't make, and any other type name none.
func literalKeyName(member *checker.Type) (string, bool) {
	switch {
	case member.Flags()&checker.TypeFlagsStringLiteral != 0:
		name, isName := member.AsLiteralType().Value().(string)
		if !isName {
			// Invariant: the checker holds a string literal type's value as a string.
			panic(fmt.Sprintf("a string literal key type holds a %T", member.AsLiteralType().Value()))
		}
		return name, true
	case member.Flags()&checker.TypeFlagsNumberLiteral != 0:
		number := reflect.ValueOf(member.AsLiteralType().Value()).Float()
		if math.Trunc(number) != number || math.Abs(number) > 9007199254740991 {
			return "", false
		}
		if number == 0 {
			number = 0
		}
		return strconv.FormatFloat(number, 'f', -1, 64), true
	}
	return "", false
}

// finiteElementWrite lowers object[key] = value where object is a fixed object and the key's type is a finite
// union of its own data fields' names, proven as the read proves it (finiteKeyFields): tsc's
// `(customLevels || (customLevels = {}))[level] = Number(customLevel)` (sys.ts:160). JavaScript evaluates
// the receiver, then the key, then the value, and only then stores, so each is held in a local of its own in
// that order, and a value that rebinds the receiver or the key still writes where they were. Each name's arm
// is the store o.name = value makes (fieldStore), so checked views, the cycle finder and Nullish bytes see
// this write as they see that one, and a key outside the union panics loudly, as the read does.
//
// What the read admits and a write can't: an index signature anywhere in the receiver's type is record
// storage's wall, not a fixed object's; a readonly field, which tsc lets a constructor write through this;
// a method a program declares, which setProperty only replaces under its host-member judgment; an optional
// field some producer left out, as absentOptionalWrite judges o.name = value; and a value not held as every
// named field is.
func (lowering *lowering) finiteElementWrite(
	target *ast.Node,
	object ir.Expression,
	valueNode *ast.Node,
) ([]ir.Statement, error) {
	access := target.AsElementAccessExpression()
	receiver := lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(access.Expression))
	alternatives := []*checker.Type{receiver}
	if receiver.Flags()&checker.TypeFlagsUnion != 0 {
		alternatives = append(alternatives, receiver.Types()...)
	}
	for _, alternative := range alternatives {
		if len(lowering.checker.GetIndexInfosOfType(alternative)) != 0 {
			return nil, lowering.notYet(target, "a computed field write to an object with an index signature")
		}
	}
	names, tests, fields, finiteKeyFieldsError := lowering.finiteKeyFields(target)
	if finiteKeyFieldsError != nil {
		return nil, finiteKeyFieldsError
	}
	stored := make([]ir.Type, len(fields))
	for index, field := range fields {
		if lowering.checker.IsReadonlySymbol(field) {
			return nil, lowering.notYet(target, "a computed write to readonly field "+names[index])
		}
		if field.Flags()&ast.SymbolFlagsMethod != 0 {
			return nil, lowering.notYet(target, "replacing a represented method at runtime")
		}
		// A computed access spells no path an if could have tested, so no presence test vouches for it.
		if absentOptionalFieldWriteError := lowering.absentOptionalFieldWrite(
			target,
			access.Expression,
			field,
			names[index],
			false,
		); absentOptionalFieldWriteError != nil {
			return nil, absentOptionalFieldWriteError
		}
		// The registry judges o.name = value against the name's own declared type, where the value's slot
		// here is what tsc writes through a union key, the named fields' types intersected. So each named
		// field is judged as its own slot, the whole registry (refuseInSlot) and lowering's own slot checks
		// (valueSlotStops), as namedWriteStop judges a record's declared property (#b6m00y7). A value whose
		// representation isn't known is judged as a reference, so this never leans on a later stop.
		slot := lowering.checker.GetNonMissingTypeOfSymbol(field)
		if refuseInSlotError := lowering.refuseInSlot(valueNode, slot); refuseInSlotError != nil {
			return nil, refuseInSlotError
		}
		held, known := lowering.representation(lowering.checker.GetTypeAtLocation(valueNode))
		if valueSlotStopsError := lowering.valueSlotStops(
			valueNode,
			slot,
			!known || held.IsReference(),
		); valueSlotStopsError != nil {
			return nil, valueSlotStopsError
		}
		var typeOfSymbolError error
		if stored[index], typeOfSymbolError = lowering.typeOfSymbol(target, field); typeOfSymbolError != nil {
			return nil, typeOfSymbolError
		}
	}
	key, expressionError := lowering.expression(access.ArgumentExpression)
	if expressionError != nil {
		return nil, expressionError
	}
	value, expressionError := lowering.expression(valueNode)
	if expressionError != nil {
		return nil, expressionError
	}
	// Where every named field is held one way, the value takes that form before it's held, so a literal
	// undefined becomes the field's own missing value, as it does for o.name = undefined.
	shared := true
	for _, of := range stored {
		shared = shared && of == stored[0]
	}
	if shared {
		value = fit(value, stored[0])
	}
	objectLocal := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "object", Type: object.Type(), Function: lowering.functionIndex},
	)
	keyLocal := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "key", Type: key.Type(), Function: lowering.functionIndex},
	)
	valueLocal := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "value", Type: value.Type(), Function: lowering.functionIndex},
	)
	heldKey := ir.Read{Local: keyLocal, Of: key.Type()}
	stores := make([]ir.Statement, len(names))
	for index, field := range fields {
		written, of, declared, fieldWriteValueError := lowering.fieldWriteValue(
			target,
			field,
			ir.Read{Local: valueLocal, Of: value.Type()},
		)
		if fieldWriteValueError != nil {
			return nil, fieldWriteValueError
		}
		if written.Type() != of {
			return nil, lowering.notYet(target, "a computed field write whose value isn't held as every named field is")
		}
		stores[index] = lowering.fieldStore(
			target,
			access.Expression,
			valueNode,
			field,
			declared,
			names[index],
			ir.Read{Local: objectLocal, Of: object.Type()},
			written,
		)
	}
	chain := []ir.Statement{
		ir.Panic{
			Message: ir.StringConstant{Index: lowering.constant("computed object key outside its proven finite union")},
		},
	}
	for index := len(stores) - 1; index >= 0; index-- {
		chain = []ir.Statement{ir.If{
			Condition: ir.Binary{Operator: ir.Equal, Left: heldKey, Right: tests[index]},
			Then:      []ir.Statement{stores[index]},
			Else:      chain,
		}}
	}
	body := []ir.Statement{
		ir.Declare{Local: objectLocal, Value: object},
		ir.Declare{Local: keyLocal, Value: key},
		ir.Declare{Local: valueLocal, Value: value},
	}
	return []ir.Statement{ir.Block{Body: append(body, chain...)}}, nil
}

// viewKeyedRead reads a readonly string-index view held as the object it views (readonlyObjectView)
// by a string key, the way tsc's getEnumMembers reads an enum's table, enumObject[name]. It's the
// run-time key read Reflect.get lowers to, ir.DynamicKeyedProperty: an own data slot answers with its
// value, a missing name with undefined and an inherited one as Node's, and the result is a union, so
// typeof value === "number" stays a real check where the view's type says string | number.
func (lowering *lowering) viewKeyedRead(node *ast.Node, object ir.Expression) (ir.Expression, bool, error) {
	access := node.AsElementAccessExpression()
	if !lowering.readonlyObjectView(lowering.checker.GetTypeAtLocation(access.Expression)) {
		return nil, false, nil
	}
	keyType := lowering.checker.GetTypeAtLocation(access.ArgumentExpression)
	if held, known := lowering.representation(
		keyType,
	); !known || held != ir.String || lowering.includesNull(keyType) || lowering.includesUndefined(keyType) {
		return nil, true, lowering.notYet(
			access.ArgumentExpression,
			"a readonly view read by a key that isn't a string (symbol keys and key coercion)",
		)
	}
	key, expressionError := lowering.expression(access.ArgumentExpression)
	if expressionError != nil {
		return nil, true, expressionError
	}
	if key.Type() != ir.String {
		return nil, true, lowering.notYet(
			access.ArgumentExpression,
			"a readonly view read by a key that isn't a string (symbol keys and key coercion)",
		)
	}
	// Keep this road's program-wide syntax guard. A Reflect.get elsewhere does not relax it.
	if checkDynamicKeyedGetterSyntaxError := lowering.checkDynamicKeyedGetterSyntax(
		node,
	); checkDynamicKeyedGetterSyntaxError != nil {
		return nil, true, checkDynamicKeyedGetterSyntaxError
	}
	if lowering.dynamicKeyedSite == nil {
		lowering.dynamicKeyedSite = node
	}
	lowering.graphDynamicSite = node
	return ir.DynamicKeyedProperty{Object: fit(object, ir.Union), Key: key}, true, nil
}

// Indexed narrowing needs the declared field types: a computed access does not
// necessarily have the symbol that the named-read presence helper uses.
func (lowering *lowering) computedFieldPresence(node *ast.Node, value ir.Expression) ir.Expression {
	message := "undefined where the checker narrowed it away: a call since the narrowing put it back"
	at := node
	for at.Parent != nil && at.Parent.Kind == ast.KindParenthesizedExpression {
		at = at.Parent
	}
	if parent := at.Parent; parent != nil &&
		parent.Kind == ast.KindPropertyAccessExpression &&
		parent.AsPropertyAccessExpression().Expression == at {
		if written := parent.Parent; written != nil &&
			written.Kind == ast.KindBinaryExpression &&
			written.AsBinaryExpression().Left == parent &&
			written.AsBinaryExpression().OperatorToken.Kind == ast.KindEqualsToken {
			return value
		}
		message = "TypeError: Cannot read properties of undefined (reading '" + parent.Name().Text() + "')"
	}
	if parent := at.Parent; parent != nil &&
		parent.Kind == ast.KindElementAccessExpression &&
		parent.AsElementAccessExpression().Expression == at {
		key := ast.SkipParentheses(parent.AsElementAccessExpression().ArgumentExpression)
		if key.Kind == ast.KindNumericLiteral || key.Kind == ast.KindStringLiteral {
			message = "TypeError: Cannot read properties of undefined (reading '" + key.Text() + "')"
		}
	}
	return ir.Defined{Value: value, Message: message}
}

// Until finite reads share the checked member boundary, refuse every matching
// object read in the program, including aliases and reads lowered before the cast.
func (lowering *lowering) refuseViewElementReads(fields map[string]bool) error {
	modules, moduleOrderError := lowering.moduleOrder(lowering.program.Files()[0])
	if moduleOrderError != nil {
		return moduleOrderError
	}
	var refused error
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if refused != nil {
			return true
		}
		if node.Kind == ast.KindElementAccessExpression && !ast.IsAssignmentTarget(node) {
			access := node.AsElementAccessExpression()
			key := lowering.checker.GetTypeAtLocation(access.ArgumentExpression)
			if key.Flags()&checker.TypeFlagsStringLiteral != 0 {
				name, isName := key.AsLiteralType().Value().(string)
				if !isName {
					// Invariant: the checker holds a string literal type's value as a string.
					panic(fmt.Sprintf("a string literal key type holds a %T", key.AsLiteralType().Value()))
				}
				if fields[name] {
					if of, _ := lowering.representation(
						lowering.checker.GetTypeAtLocation(access.Expression),
					); of == ir.Object {
						refused = &Refused{
							Where: lowering.program.Where(node),
							What:  "view member read by element access is not yet checked",
							Fix:   "use view." + name,
						}
						return true
					}
				}
			}
		}
		node.ForEachChild(visit)
		return refused != nil
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	return refused
}
