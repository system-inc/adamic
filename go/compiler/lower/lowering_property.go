package lower

import (
	"fmt"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// property lowers object.name, array.length, and Math's constants.
func (lowering *lowering) property(node *ast.Node) (ir.Expression, error) {
	lowering.inspectorRecordBuiltUse(node)
	if lowering.methodPresenceTest(node) {
		// Admitted as an observation (lowering_method_presence.go), so its consumer lowers it; one that doesn't
		// isn't built, and reading the method here would detach it.
		return nil, lowering.notYet(
			node,
			"a method read only to test for it, where that test doesn't lower through methodPresence",
		)
	}
	if value, found, nodeStdoutIsTtyReadError := lowering.nodeStdoutIsTtyRead(node); found {
		return value, nodeStdoutIsTtyReadError
	}
	if value, found, nodeRealpathValueError := lowering.nodeRealpathValue(node); found {
		return value, nodeRealpathValueError
	}
	if value, found, nodeEnvironmentReadError := lowering.nodeEnvironmentRead(node); found {
		return value, nodeEnvironmentReadError
	}
	if value, found, nodePlatformReadError := lowering.nodePlatformRead(node); found {
		return value, nodePlatformReadError
	}
	if value, found, nodeStatsFieldReadError := lowering.nodeStatsFieldRead(node); found {
		return value, nodeStatsFieldReadError
	}
	if eepPropertyPresenceError := lowering.eepPropertyPresence(node); eepPropertyPresenceError != nil {
		return nil, eepPropertyPresenceError
	}
	if value, handled, foreignPropertyError := lowering.foreignProperty(node); handled {
		return value, foreignPropertyError
	}
	if staticPropertyError := lowering.staticProperty(node); staticPropertyError != nil {
		return nil, staticPropertyError
	}
	if call, handled, superAccessorError := lowering.superAccessor(node, nil); handled {
		return call, superAccessorError
	}
	access := node.AsPropertyAccessExpression()
	if lowering.entriesStringIndexed(access.Expression) &&
		lowering.checker.GetPropertyOfType(
			lowering.checker.GetTypeAtLocation(access.Expression),
			node.Name().Text(),
		) == nil &&
		lowering.entriesProgramHasRecords() {
		return nil, lowering.notYet(node, "an indexed record field read without a named declared property")
	}
	name := lowering.fieldName(node.Name())
	if lowering.rangeArraysPresent() && lowering.holdsRangeUnion(lowering.checker.GetTypeAtLocation(node)) {
		// A field a range type's value is read from, whatever type declares it, a library mapped type's
		// included, for checkRangeUnionReads to know a Property of its name by (range_unions.go).
		lowering.noteRangeField(name)
	}
	if _, iterator := lowering.libraryIteratorElement(access.Expression); iterator && name != "next" {
		return nil, lowering.notYet(node, "a collection iterator property other than next")
	}
	// The ?. this read tests its object with, unless a guard around its chain has tested the chain's
	// receiver already (lowering_optional_chain.go).
	questionDot := lowering.questionDot(node)
	if access.QuestionDotToken == nil && lowering.inOptionalChain(node) {
		// The rest of a chain after a ?., which short-circuits with it, where optionalChain didn't take the
		// chain.
		return nil, lowering.notYet(node, "an optional chain longer than one step")
	}
	if value, known := lowering.libraryMathNumberProperty(node); known {
		return value, nil
	}
	if lowering.isLibraryGlobal(access.Expression, "Math") {
		switch name {
		case "PI":
			return ir.NumberConstant{Value: 3.141592653589793}, nil
		case "E":
			return ir.NumberConstant{Value: 2.718281828459045}, nil
		case "random":
			return nil, refusedRandom(lowering, node)
		}
		return nil, lowering.notYet(node, "Math."+name)
	}
	if lowering.isLibraryGlobal(access.Expression, "Number") {
		if value, isConstant := numberConstants[name]; isConstant && name != "Infinity" {
			return ir.NumberConstant{Value: value}, nil
		}
		return nil, lowering.notYet(node, "Number."+name)
	}
	// A library declaration proves a prototype member exists, never an own slot. Keep this
	// guard in lowering too, even when the up-front unbound-method pass has already refused it. The
	// one callee it lets by is a hand-driven `x.next()` callClosure marked (handDrivenNext): a
	// direct call keeps its receiver, and checkIterableViews proves the receiver is a runtime-built
	// iterator, whose next is its own closure (Adamic's (a) on #qk8rztp S2c-2).
	if lowering.inheritedLibraryMember(node) &&
		node != lowering.handNext &&
		!lowering.iteratorResultField(access.Expression, lowering.memberSymbol(node)) &&
		!lowering.regexRuntimeProperty(access.Expression, name) &&
		name != "length" &&
		name != "size" &&
		!(lowering.isLibraryType(lowering.checker.GetTypeAtLocation(access.Expression), errorClasses...) &&
			(name == "name" || name == "message")) {
		return nil, lowering.prototypeRead(node, name)
	}
	// A host member read as a value, deferred to checkHostMemberValues, which holds every use of the value
	// to a closed list that never calls a literal's method without its this (host_member_value.go).
	hostValue := lowering.hostMemberValueDeferred(node)
	if !hostValue {
		if erasedLiteralMethodError := lowering.erasedLiteralMethod(node); erasedLiteralMethodError != nil {
			return nil, erasedLiteralMethodError
		}
	}
	if read := lowering.checker.GetSymbolAtLocation(node.Name()); read != nil &&
		len(read.Declarations()) > 0 &&
		read.Declarations()[0].Kind == ast.KindMethodDeclaration &&
		!isCallee(node) {
		// A method read off its object, not called: JavaScript loses its this (unbound-method,
		// Adamic.md). A plain call never comes here, since callOrMethod lowers it; object?.method()
		// reads it as its call's callee, through the object's methods, and keeps its this.
		object := "object"
		if receiver := ast.SkipParentheses(access.Expression); ast.IsIdentifier(receiver) {
			object = receiver.Text()
		} else if receiver.Kind == ast.KindThisKeyword {
			object = "this"
		}
		return nil, &Refused{
			Where: lowering.program.Where(node),
			What:  "a method read off its object, which loses its this when called (unbound-method)",
			Fix: fmt.Sprintf(
				"wrap the call in an arrow function, which keeps its object: (value) => %s.%s(value)",
				object,
				name,
			),
		}
	}
	if receiver := lowering.checker.GetTypeAtLocation(access.Expression); name != "length" &&
		(checker.IsTupleType(receiver) || checker.IsTupleType(lowering.checker.GetNonNullableType(receiver))) {
		// A tuple is held as an object of its elements, "0", "1", ..., read by index; an array's
		// methods aren't fields of it, and reading them as fields would find nothing. Its length is
		// read below (tupleLength).
		return nil, lowering.notYet(node, "."+name+" on a tuple")
	}
	object, expressionError := lowering.expression(access.Expression)
	if expressionError != nil {
		return nil, expressionError
	}
	if hostValue {
		lowering.hostMemberValueRead(node, object)
	}
	if object.Type() == ir.Closure &&
		name == "length" &&
		lowering.boundSource(access.Expression, map[*ast.Symbol]bool{}) {
		return ir.FunctionLength{Function: object, Optional: questionDot}, nil
	}
	return lowering.propertyRead(node, object, name)
}

// propertyRead is property's read of a field once its receiver is lowered, object: whatever the receiver is held
// as, each road below. A range type's dispatch lowers its object arm through it again, with the receiver narrowed
// to an object, so that arm is the read an object-held receiver of its type gets (lowering_range_fields.go).
func (lowering *lowering) propertyRead(node *ast.Node, lowered ir.Expression, name string) (ir.Expression, error) {
	object := lowered
	// A spread copy's accessor name, read where undefined is observed, is lowered as below and recorded, and read by
	// name where a stop would meet it (#vjvcnnj head 3, spreadAccessorReads).
	if read, handled, spreadAccessorReadError := lowering.spreadAccessorRead(node, object, name); handled {
		return read, spreadAccessorReadError
	}
	access := node.AsPropertyAccessExpression()
	// The ?. this read tests its object with, as property reads it (lowering_optional_chain.go).
	questionDot := lowering.questionDot(node)
	if object.Type() == ir.Object || object.Type() == ir.Array {
		if value, handled, factoryFieldReadError := lowering.factoryFieldRead(node, object, name); handled {
			return value, factoryFieldReadError
		}
	}
	if object.Type() == ir.Union && lowering.rangeReceiver(access.Expression) {
		// A closed range type's field, through the Union it's held as where a NodeArray may stand for it
		// (lowering_range_types.go). dynamicProperty would stop on any getter of the name in the program, and tsc has a
		// get pos(), so pos and end are read by kind on their own road; any other read through a range type
		// stops, as range_unions.go classes a Property.
		if !questionDot && lowering.rangeReceiverOnly(access.Expression) && (name == "pos" || name == "end") {
			return lowering.rangeFieldRead(node, object, name)
		}
		return nil, lowering.notYet(
			node,
			"a read of field "+name+" through a range type held as a union, where a NodeArray may stand for it",
		)
	}
	if object.Type() == ir.Union &&
		questionDot &&
		lowering.nullableObjectUnion(lowering.checker.GetTypeAtLocation(access.Expression)) {
		object = lowering.optionalNullableObject(object)
	}
	// A read by run-time key under ?. tests its receiver for null and undefined first, which the key read
	// doesn't (optionalDynamicProperty); a plain read keeps the key read alone.
	keyRead := lowering.dynamicProperty
	if questionDot {
		keyRead = lowering.optionalDynamicProperty
	}
	if object.Type() == ir.Union {
		return keyRead(node, object, name)
	}
	if field := lowering.checker.GetSymbolAtLocation(
		node.Name(),
	); field != nil && lowering.checker.GetTypeOfSymbol(field).Flags()&checker.TypeFlagsUnknown != 0 {
		return keyRead(node, fit(object, ir.Union), name)
	}
	if object.Type() == ir.Object &&
		lowering.isLibraryType(
			lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(access.Expression)),
			"RegExp",
		) {
		switch name {
		case "lastIndex", "source", "flags", "global", "ignoreCase", "multiline", "unicode", "sticky", "hasIndices",
			"unicodeSets", "dotAll":
		default:
			return nil, lowering.notYet(node, "a prototype property on a RegExp")
		}
	}
	if object.Type() == ir.Object && lowering.regexGroups(access.Expression) {
		of, typeOfError := lowering.typeOf(node)
		if typeOfError != nil {
			return nil, typeOfError
		}
		if of != ir.String && of != ir.Object {
			return nil, lowering.notYet(node, "a named-group key with an Object-prototype type")
		}
		return ir.RegExpGroup{Object: object, Name: name, Of: of, Optional: questionDot}, nil
	}
	if object.Type() == ir.Object && name == "done" {
		proven := lowering.checker.GetTypeAtLocation(access.Expression)
		members := []*checker.Type{proven}
		if proven.Flags()&checker.TypeFlagsUnion != 0 {
			members = proven.Types()
		}
		iterator := true
		for _, member := range members {
			iterator = iterator && lowering.isLibraryType(member, "IteratorYieldResult", "IteratorReturnResult")
		}
		if iterator {
			of, typeOfError := lowering.typeOf(node)
			return ir.RegExpCall{Value: object, Method: "iteratorDone", Returns: of}, typeOfError
		}
	}
	object = lowering.privateStaticReceiver(node.Name(), object, false)
	if questionDot && (object.Type() == ir.Array || object.Type() == ir.String) && name == "length" {
		// words?.length and text?.length: undefined where the array or string is, a number | undefined.
		if object.Type() == ir.Array {
			return ir.Length{Array: object, Optional: true}, nil
		}
		return ir.StringLength{Value: object, Optional: true}, nil
	}
	if object.Type() == ir.Array && name != "length" {
		if value, handled, nodeArrayPropertyError := lowering.nodeArrayProperty(node, object, name); handled {
			return value, nodeArrayPropertyError
		}
	}
	if object.Type() == ir.Array && name != "length" && lowering.isLibraryType(
		lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(access.Expression)),
		"RegExpExecArray",
		"RegExpMatchArray",
		"RegExpIndicesArray",
	) {
		of, typeOfError := lowering.typeOf(node)
		if typeOfError != nil {
			return nil, typeOfError
		}
		switch name {
		case "index", "input", "groups", "indices":
		default:
			return nil, lowering.notYet(node, "a prototype property on a RegExp result")
		}
		stored := of
		if name == "index" {
			if lowering.isLibraryType(
				lowering.checker.GetNonNullableType(lowering.checker.GetTypeAtLocation(access.Expression)),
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
		return lowering.optionalSize(object), nil
	}
	if questionDot && object.Type() != ir.Object {
		return nil, lowering.notYet(node, "optional chaining to ."+name+" on a "+typeName(object.Type()))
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
		checker.IsTupleType(lowering.checker.GetTypeAtLocation(access.Expression)):
		// A tuple is an object of fields "0", "1" and on, with no length to read; a fixed one's length
		// is its type's, read here when nothing about reading the tuple itself could be seen.
		return lowering.tupleLength(node, access.Expression)
	case object.Type() == ir.Object:
		if origin := lowering.placeholderReadOrigin(node); origin != "" {
			stored, typeOfSymbolError := lowering.typeOfSymbol(node, lowering.symbol(node))
			if typeOfSymbolError != nil {
				return nil, typeOfSymbolError
			}
			property := ir.Property{
				Object:   object,
				Name:     name,
				Of:       stored,
				Optional: questionDot,
				Class:    lowering.classOf(node),
				Unset:    true,
			}
			property.Absent = lowering.symbol(node).Flags()&ast.SymbolFlagsOptional != 0
			if lowering.placeholderOrigin(node) == "" {
				present, _ := lowering.representation(
					lowering.checker.GetNonNullableType(lowering.checker.GetTypeOfSymbol(lowering.symbol(node))),
				)
				property.UnsetType = present
				if present != ir.Number &&
					present != ir.Boolean &&
					present != ir.String &&
					present != ir.Object &&
					present != ir.Array &&
					present != ir.Map {
					return nil, lowering.notYet(
						node,
						"a placeholder field view without a physical-kind check for this representation",
					)
				}
				property.View = sourceExpression(node)
				property.ViewType = lowering.checker.TypeToString(
					lowering.checker.GetTypeOfSymbol(lowering.symbol(node)),
				)
				property.ViewAllowed = lowering.viewLiterals(lowering.checker.GetTypeOfSymbol(lowering.symbol(node)))
				lowering.result.PlaceholderChecks = append(lowering.result.PlaceholderChecks, ir.PlaceholderCheck{
					Origin: origin,
					Use:    "field representation",
					Path:   sourceExpression(node),
					Where:  lowering.program.Where(node),
					Status: "checked",
				})
			}
			return lowering.placeholderRead(node, property, origin), nil
		}
		if field := lowering.checker.GetSymbolAtLocation(node.Name()); field != nil {
			if declared, _ := lowering.representation(lowering.checker.GetTypeOfSymbol(field)); declared == ir.Weak {
				// The field keeps a handle, whatever the checker narrowed the read to.
				return lowering.readObjectField(
					node,
					ir.Property{Object: object, Name: name, Of: ir.Weak, Optional: questionDot},
				), nil
			}
		}
		if field := lowering.checker.GetSymbolAtLocation(
			node.Name(),
		); field != nil && (accessorSymbol(field) || (lowering.accessorNames[node.Name().Text()] &&
			!isClassInstance(lowering.checker.GetTypeAtLocation(access.Expression)) &&
			ast.SkipParentheses(access.Expression).Kind != ast.KindThisKeyword)) {
			declared := lowering.checker.GetTypeOfSymbol(field)
			observed := lowering.checker.GetTypeAtLocation(node)
			if !lowering.classAssignable(declared, observed) {
				return nil, &Refused{
					Where: lowering.program.Where(node),
					What:  "a narrowed accessor reread, which can return a different value",
					Fix:   "read the getter into a local once, then narrow and use that local",
				}
			}
		}
		// An iterator result's done and value are read through iteratorResultField's one rule, whatever the
		// members' declared storage (#5t28afa).
		if differs := lowering.unionFieldStorageDiffers(
			lowering.checker.GetTypeAtLocation(access.Expression),
			name,
		); differs != "" && !lowering.iteratorResultField(access.Expression, lowering.memberSymbol(node)) {
			return lowering.lowerUnionReferenceRead(node, object, name, differs)
		}
		of, fieldTypeError := lowering.typeOf(node)
		if fieldTypeError != nil && lowering.checker.GetTypeAtLocation(node).Flags()&checker.TypeFlagsUndefined != 0 {
			// Narrowed to undefined (just assigned it): read as the field is declared.
			if field := lowering.checker.GetSymbolAtLocation(node.Name()); field != nil {
				of, fieldTypeError = lowering.typeOfSymbol(node, field)
			}
		}
		if fieldTypeError != nil {
			return nil, fieldTypeError
		}
		optional := questionDot
		if field := lowering.checker.GetSymbolAtLocation(node.Name()); field != nil {
			if lowering.nullableObjectUnion(lowering.checker.GetTypeOfSymbol(field)) &&
				(of == ir.Object || of == ir.Union) {
				read := lowering.readObjectField(
					node,
					ir.Property{
						Object:   object,
						Name:     name,
						Of:       ir.Union,
						Optional: optional,
						Class:    lowering.classOf(node),
					},
				)
				return lowering.checkedNullableObject(node, read), nil
			}
			if declared := lowering.concrete(
				lowering.checker.GetTypeOfSymbol(field),
			); nullableStringUnion(declared) && of == ir.String {
				read := lowering.readObjectField(
					node,
					ir.Property{
						Object:   object,
						Name:     name,
						Of:       ir.Union,
						Optional: optional,
						Class:    lowering.classOf(node),
					},
				)
				return lowering.checkedNullableString(node, read), nil
			}
			if stored, known := lowering.representation(lowering.checker.GetTypeOfSymbol(field)); known &&
				stored == ir.Union &&
				(of.Present() == ir.Number || of.Present() == ir.Boolean || of == ir.String) {
				read := lowering.readObjectField(
					node,
					ir.Property{
						Object:   object,
						Name:     name,
						Of:       ir.Union,
						Optional: optional,
						Class:    lowering.classOf(node),
					},
				)
				return lowering.checkedBoxedScalarField(node, read, of), nil
			}
			if stored, known := lowering.representation(
				lowering.checker.GetTypeOfSymbol(field),
			); known && stored.IsMaybe() && of == stored.Present() {
				// Read the declared representation before trusting the narrowing. A call or an
				// alias write may have restored undefined, just as for a narrowed variable.
				if censusFieldSlotless(stored) {
					return nil, lowering.notYet(
						node,
						"a narrowed boolean | undefined field; copy the field into a local and narrow that local instead",
					)
				}
				read := lowering.readObjectField(
					node,
					ir.Property{
						Object:   object,
						Name:     name,
						Of:       stored,
						Optional: optional,
						Class:    lowering.classOf(node),
					},
				)
				if lowering.acceptsUndefined(node) {
					return read, nil
				}
				return ir.Unwrap{Value: read}, nil
			}
		}
		if (of == ir.Union || of.IsMaybe()) && lowering.entriesProgramHasRecords() {
			receiver := lowering.checker.GetTypeAtLocation(access.Expression)
			if lowering.recordMayReach(receiver) {
				// A .ts read tests its receiver's storage as it runs (weakFieldRead). A .a read stays
				// stopped: .a is to refuse a record seen as a weak type at the relation, so a read that
				// reaches here in .a is a hole in that rule. A name Object.prototype holds is no record's
				// own key to read, so it stays stopped too.
				if !strings.HasSuffix(lowering.program.FileName(ast.GetSourceFileOfNode(node)), ".ts") ||
					recordPrototypeName(name) {
					return nil, lowering.notYet(node, "a union or optional field read in a program with record storage")
				}
				return lowering.weakFieldRead(node, object, name, of, optional)
			}
			// The id the read is checked under, routed as the read is, or a routed read would look
			// unchecked here and fail open (Lower's must on 148e6df3).
			lowering.recordGuardedReads = append(
				lowering.recordGuardedReads,
				recordGuardedRead{
					node:           node,
					receiverTypeId: lowering.viewFieldReceiverTypeId(node, receiver),
					name:           name,
				},
			)
		}
		return lowering.fixedFieldRead(node, object, name, of, optional)
	}
	return nil, lowering.notYet(node, "."+name+" on a "+typeName(object.Type()))
}

// fixedFieldRead is a union, maybe or plain field read of object, a fixed object, from its slot. A
// weak field read (weakFieldRead) reads a fixed object's field through it too.
func (lowering *lowering) fixedFieldRead(
	node *ast.Node,
	object ir.Expression,
	name string,
	of ir.Type,
	optional bool,
) (ir.Expression, error) {
	if of.IsMaybe() && optional {
		// box?.size is number | undefined because box may be; the field itself is what's stored.
		if field := lowering.checker.GetSymbolAtLocation(node.Name()); field != nil {
			if stored, isKnown := lowering.representation(
				lowering.checker.GetTypeOfSymbol(field),
			); isKnown && stored == of.Present() {
				return lowering.readObjectField(
					node,
					ir.Property{Object: object, Name: name, Of: stored, Optional: true, Class: lowering.classOf(node)},
				), nil
			}
		}
	}
	if optional && of == ir.Union {
		// maybe?.list, whose list may be null: the box says undefined for a missing receiver, and the list's own null
		// is the missing pointer, which would read as undefined too.
		if field := lowering.checker.GetSymbolAtLocation(node.Name()); field != nil {
			declared := lowering.checker.GetTypeOfSymbol(field)
			if stored, known := lowering.representation(declared); known && lowering.nullReadAs(declared, stored, of) {
				return nil, lowering.notYet(node, "?. to a field of type "+
					lowering.checker.TypeToString(declared)+
					", whose null reads as the undefined a missing receiver gives")
			}
		}
	}
	if censusFieldSlotless(of) && !lowering.unionReadCertificate(node, of) {
		return nil, lowering.notYet(
			node,
			"a field of type "+lowering.checker.TypeToString(lowering.checker.GetTypeAtLocation(node)),
		)
	}
	if of.IsMaybe() {
		// number | undefined, whether the field holds it or ?. makes it: the packed word, or
		// undefined when the object is.
		return lowering.readObjectField(
			node,
			ir.Property{Object: object, Name: name, Of: of, Optional: optional, Class: lowering.classOf(node)},
		), nil
	}
	if optional && !of.IsReference() {
		if !ir.Maybe(of).IsMaybe() {
			return nil, lowering.notYet(node, "?. to a "+typeName(of)+", which would be "+typeName(of)+" | undefined")
		}
		// The checker calls the result a number or a boolean, since it calls the receiver present, but
		// ?. tests the receiver as it runs, so the result is the maybe it evaluates to (optional_scalar.go).
		// The field is stored as of; Optional makes the read that field's maybe pair.
		read := lowering.readObjectField(
			node,
			ir.Property{Object: object, Name: name, Of: of, Optional: true, Class: lowering.classOf(node)},
		)
		return lowering.optionalScalarRead(node, read, of), nil
	}
	if of != ir.Union &&
		of != ir.Weak &&
		of.IsReference() &&
		lowering.includesNull(lowering.checker.GetTypeAtLocation(node)) {
		// A field kept in a box and narrowed to a reference or null: the box's null isn't that reference's.
		if field := lowering.checker.GetSymbolAtLocation(node.Name()); field != nil {
			if stored, known := lowering.representation(
				lowering.checker.GetTypeOfSymbol(field),
			); known && stored == ir.Union {
				return lowering.unboxNullableReference(lowering.readObjectField(
					node,
					ir.Property{
						Object:   object,
						Name:     name,
						Of:       ir.Union,
						Optional: optional,
						Class:    lowering.classOf(node),
					},
				), of), nil
			}
		}
	}
	return lowering.defined(node, lowering.readObjectField(
		node,
		ir.Property{Object: object, Name: name, Of: of, Optional: optional, Class: lowering.classOf(node)},
	)), nil
}

// readObjectField keeps an optional own field distinct from optional chaining of its receiver.
// Absence is a read result, never a synthetic own field: hasOwnProperty and object spread still see
// the shape that was actually made. A narrowed number checks the declared optional representation.
func (lowering *lowering) readObjectField(node *ast.Node, written ir.Property) ir.Expression {
	written.Readiness = sourceExpression(node)
	property := lowering.viewedField(node, written)
	field := lowering.checker.GetSymbolAtLocation(node.Name())
	if field != nil {
		for _, declaration := range field.Declarations() {
			if declaration.Kind == ast.KindPropertyDeclaration {
				initializer := declaration.AsPropertyDeclaration().Initializer
				if lowering.lazyAssertionInitializer(initializer) && !lowering.uninitializedInitializer(initializer) {
					property.Readiness = sourceExpression(initializer)
				}
			}
		}
	}
	if field == nil || field.Flags()&ast.SymbolFlagsOptional == 0 {
		return property
	}
	property.Absent = true
	if declared, _ := lowering.representation(
		lowering.checker.GetTypeOfSymbol(field),
	); declared.IsMaybe() && property.Of == declared.Present() {
		property.Of = declared
		return fit(property, declared.Present())
	}
	return property
}

// viewedField gives a field read what a checked view of its receiver checks it by. Readiness drops
// all of it again unless lowering ends with the field checked.
func (lowering *lowering) viewedField(node *ast.Node, property ir.Property) ir.Property {
	property.View = sourceExpression(node)
	property.ViewWhere = lowering.program.Where(node)
	var receiver *ast.Node
	if node.Kind == ast.KindPropertyAccessExpression {
		receiver = node.AsPropertyAccessExpression().Expression
		property.ViewReceiverTypeId = lowering.viewFieldReceiverTypeId(
			node,
			lowering.checker.GetTypeAtLocation(receiver),
		)
	}
	if symbol := lowering.checker.GetSymbolAtLocation(node.Name()); symbol != nil {
		if class := lowering.mergedFieldAccess(receiver, symbol).merge; class != nil {
			property.View = mergedFieldView(node, class)
		}
		declared := lowering.checker.GetTypeOfSymbol(symbol)
		if narrowed := lowering.checker.GetTypeAtLocation(node); narrowed.Id() != declared.Id() {
			// A field read the checker narrowed, as a predicate narrows its argument (lowering_view_widened.go).
			lowering.narrowedFields = append(lowering.narrowedFields, narrowed)
		}
		property.ViewTypeId = lowering.viewTypeId(declared)
		property.ViewContract = lowering.result.ViewContractTypes[property.ViewTypeId]
		property.ViewType = lowering.checker.TypeToString(declared)
		property.ViewAllowed = lowering.viewLiterals(declared)
	}
	lowering.recordRegExpServedRead(node, property)
	return property
}

// hasOwnPropertyArguments lowers receiver.hasOwnProperty(key), its key the one of arguments, when the method
// is the library's, not a field the object declares. The checker puts Object's prototype methods on every
// object's type. The shape holds only the object's own fields, and reading hasOwnProperty as one of them
// panics: the field the checker proved is not there.
func (lowering *lowering) hasOwnPropertyArguments(
	node *ast.Node,
	receiver *ast.Node,
	arguments []*ast.Node,
) (ir.Expression, bool, error) {
	callee := ast.SkipParentheses(node.AsCallExpression().Expression)
	symbol := lowering.checker.GetSymbolAtLocation(callee)
	if symbol == nil ||
		len(symbol.Declarations()) == 0 ||
		!load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations()[0])) {
		return nil, false, nil
	}
	if len(arguments) != 1 {
		return nil, true, lowering.notYet(node, "hasOwnProperty with other than one argument")
	}
	if keyType, _ := lowering.representation(lowering.checker.GetTypeAtLocation(arguments[0])); keyType != ir.String {
		return nil, true, lowering.notYet(node, "hasOwnProperty with a key that isn't a string")
	}
	if reason := lowering.privateKeyHazard(receiver, arguments[0]); reason != "" {
		return nil, true, lowering.notYet(arguments[0], "an own-property test when "+reason)
	}
	// JavaScript's order: the object, then the key.
	object, expressionError := lowering.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	key, expressionError := lowering.expression(arguments[0])
	if expressionError != nil {
		return nil, true, expressionError
	}
	return ir.HasOwn{Object: object, Key: key}, true, nil
}

// isLibraryGlobal reports whether a node names one of the library's globals, rather than something
// of the program's that happens to share its name.
func (lowering *lowering) isLibraryGlobal(written *ast.Node, name string) bool {
	node := ast.SkipParentheses(written)
	if !ast.IsIdentifier(node) || node.Text() != name {
		return false
	}
	symbol := lowering.checker.GetSymbolAtLocation(node)
	return symbol != nil &&
		len(symbol.Declarations()) > 0 &&
		load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations()[0]))
}

// builtin lowers a call that a lowering of its own takes ahead of an ordinary call: a host value's
// (process, node:fs, Buffer), a library global's or member's (Math, Object, JSON, Number, Reflect.get,
// Array.isArray and Array.from, Date.now, Intl.Collator's compare, parseInt, parseFloat, isNaN and
// isFinite), a library method on an array, map, set, string or number, a RegExp's, a method the program
// declares (userMethodCall, detachedOwnCall), and input. isBuiltin is false for any call none of them
// take, which its callers lower as an ordinary call.
func (lowering *lowering) builtin(node *ast.Node) (ir.Expression, bool, error) {
	lowering.inspectorRecordBuiltUse(node)
	if value, known, processValueError := lowering.processValue(node); known {
		return value, true, processValueError
	}
	if value, known, reflectGetError := lowering.reflectGet(node); known {
		return value, true, reflectGetError
	}
	if value, known, intlCollatorCompareError := lowering.intlCollatorCompare(node); known {
		return value, true, intlCollatorCompareError
	}
	if value, known, nodeFileSystemDirectoryCallError := lowering.nodeFsDirectoryCall(node); known {
		return value, true, nodeFileSystemDirectoryCallError
	}
	if value, known, arrayIsArrayError := lowering.arrayIsArray(node); known {
		return value, known, arrayIsArrayError
	}
	if lowering.isOptionalJoin(node) {
		value, optionalJoinError := lowering.optionalJoin(node)
		return value, true, optionalJoinError
	}
	if value, handled, libraryNodeBufferError := lowering.libraryNodeBuffer(node); handled {
		return value, handled, libraryNodeBufferError
	}
	if value, handled, foreignCallError := lowering.foreignCall(node); handled {
		return value, true, foreignCallError
	}
	if value, handled, detachedOwnCallError := lowering.detachedOwnCall(node); handled {
		return value, true, detachedOwnCallError
	}
	if value, handled, userMethodCallError := lowering.userMethodCall(node); handled {
		return value, true, userMethodCallError
	}
	if value, known, libraryEmptyMapError := lowering.libraryEmptyMap(node); known {
		return value, true, libraryEmptyMapError
	}
	if value, known, libraryMethodCallError := lowering.libraryMethodCall(node); known {
		return value, true, libraryMethodCallError
	}
	if value, known, libraryMathNumberCallError := lowering.libraryMathNumberCall(node); known {
		return value, true, libraryMathNumberCallError
	}
	if lowered, isString, libraryStringError := lowering.libraryString(node); isString {
		return lowered, true, libraryStringError
	}
	if value, matched, regexBuiltinError := lowering.regexBuiltin(node); matched {
		return value, true, regexBuiltinError
	}
	if value, handled, objectKeysError := lowering.objectKeys(node); handled {
		return value, true, objectKeysError
	}
	if lowered, isInput, inputError := lowering.input(node); isInput {
		return lowered, true, inputError
	}
	callee := ast.SkipParentheses(node.AsCallExpression().Expression)
	if value, known, dateNowError := lowering.dateNow(node, callee); known {
		return value, true, dateNowError
	}
	// The global parseInt and parseFloat are Number's, the same functions.
	if lowering.isLibraryGlobal(callee, "parseInt") || lowering.isLibraryGlobal(callee, "parseFloat") {
		return lowering.numberCall(node, callee.Text())
	}
	// The global isNaN and isFinite are Number's on a number (#8dytqgc). On anything else JavaScript
	// coerces first, as Number(x) does, so isNaN('x') is true where Number.isNaN('x') is false, but no
	// program hands them one: lib types their parameter number, and a value typed any is refused when
	// it's read (refuseAnyValue). numberCall's stop of a non-number argument stands guard all the same.
	if lowering.isLibraryGlobal(callee, "isNaN") || lowering.isLibraryGlobal(callee, "isFinite") {
		return lowering.numberCall(node, callee.Text())
	}
	if callee.Kind != ast.KindPropertyAccessExpression {
		return nil, false, nil
	}
	receiver, name := callee.AsPropertyAccessExpression().Expression, callee.Name().Text()
	if lowering.isLibraryGlobal(receiver, "Object") {
		return lowering.objectCall(node, name)
	}
	if lowered, handled, objectPrototypeCallError := lowering.objectPrototypeCall(node, receiver, name); handled {
		return lowered, true, objectPrototypeCallError
	}
	if lowering.isLibraryGlobal(receiver, "JSON") {
		return lowering.jsonCall(node, name)
	}
	if lowering.isLibraryGlobal(receiver, "Number") {
		return lowering.numberCall(node, name)
	}
	if lowering.isLibraryGlobal(receiver, "Map") && name == "groupBy" {
		return lowering.libraryMapGroupBy(node)
	}
	if lowering.isLibraryGlobal(receiver, "Array") && name == "from" {
		return lowering.arrayFrom(node)
	}
	if lowering.isLibraryGlobal(receiver, "String") && (name == "fromCharCode" || name == "fromCodePoint") {
		return lowering.stringFromCodes(node, name == "fromCodePoint")
	}
	// A receiver in a guarded optional chain is read where it's there (lowering_optional_chain.go), so a number's
	// method is a number's, not a number | undefined's.
	if receiverType, _ := lowering.representation(
		lowering.optionalChainOperandType(receiver),
	); receiverType == ir.Number && name == "toString" && len(node.AsCallExpression().Arguments.Nodes) == 0 {
		value, expressionError := lowering.expression(receiver)
		if expressionError != nil {
			return nil, true, expressionError
		}
		return ir.NumberToString{Value: value}, true, nil
	}
	if receiverType, _ := lowering.representation(
		lowering.optionalChainOperandType(receiver),
	); receiverType == ir.Number && (name == "toExponential" || name == "toPrecision" || name == "toString") {
		return lowering.numberFormat(node, receiver, name)
	}
	isMath := lowering.isLibraryGlobal(receiver, "Math")
	receiverType, _ := lowering.representation(lowering.optionalChainOperandType(receiver))
	if lowering.optionalReceiverCall == node && hasSpread(node) {
		receiverType, _ = lowering.representation(lowering.intrinsicReceiverType(receiver))
	}
	isToFixed := name == "toFixed" && receiverType == ir.Number
	if receiverType == ir.Array && name == "pop" && len(node.AsCallExpression().Arguments.Nodes) == 0 {
		element, elementTypeError := lowering.elementType(receiver)
		if elementTypeError != nil {
			return nil, true, elementTypeError
		}
		array, expressionError := lowering.expression(receiver)
		if expressionError != nil {
			return nil, true, expressionError
		}
		return ir.ArrayPop{Array: array, Element: element}, true, nil
	}
	if receiverType == ir.Array && libraryArrayMethods[name] {
		return lowering.libraryArrayMethod(node, receiver, name)
	}
	if _, isVisit := visits[name]; receiverType == ir.Array && (isVisit || arrayMethods[name]) {
		return lowering.arrayMethod(node, receiver, name)
	}
	if receiverType == ir.WeakCollection {
		return lowering.weakCollectionMethod(node, receiver, name)
	}
	if receiverType == ir.Map && (name == "keys" || name == "values" || name == "entries") {
		return lowering.libraryCollectionIterator(node, receiver, name)
	}
	if receiverType == ir.Map && lowering.isSet(receiver) {
		return lowering.setMethod(node, receiver, name)
	}
	if receiverType == ir.Map && (name == "clear" || name == "forEach") {
		return lowering.clearOrVisit(node, receiver, name, false)
	}
	if receiverType == ir.Map && (name == "get" || name == "set" || name == "has" || name == "delete") {
		return lowering.mapMethod(node, receiver, name)
	}
	if receiverType == ir.String && (name == "trim" || name == "charCodeAt") {
		return lowering.stringMethod(node, receiver, name)
	}
	if _, isKnown := stringMethods[name]; isKnown && receiverType == ir.String {
		return lowering.stringCall(node, receiver, name)
	}
	if receiverType == ir.Object && checker.IsTupleType(lowering.checker.GetTypeAtLocation(receiver)) {
		// A tuple is held as an object: called as an object, an array method would be read as a field.
		return nil, true, lowering.notYet(node, name+
			" on a tuple (a tuple is held as an object, not an array, so far; write it as an array where it's made)")
	}
	if !isMath && !isToFixed {
		return nil, false, nil
	}
	// JavaScript's order: the receiver, then the arguments.
	var value ir.Expression
	if isToFixed {
		var expressionError error
		if value, expressionError = lowering.expression(receiver); expressionError != nil {
			return nil, true, expressionError
		}
	}
	if isMath && (name == "max" || name == "min" || name == "hypot") && hasSpread(node) {
		spread, spreadNumbersError := lowering.spreadNumbers(node)
		if spreadNumbersError != nil {
			return nil, true, spreadNumbersError
		}
		return ir.MathCall{Function: name, Spread: spread}, true, nil
	}
	arguments := []ir.Expression{}
	for _, argument := range node.AsCallExpression().Arguments.Nodes {
		if argument.Kind == ast.KindSpreadElement {
			return nil, true, lowering.notYet(argument, "a spread argument to "+name)
		}
		lowered, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if lowered.Type() != ir.Number {
			return nil, true, lowering.notYet(argument, "a "+typeName(lowered.Type())+" argument to "+name)
		}
		arguments = append(arguments, lowered)
	}
	if isMath {
		count, isKnown := mathFunctions[name]
		if name == "random" {
			return nil, true, refusedRandom(lowering, node)
		}
		if !isKnown {
			return nil, true, lowering.notYet(node, "Math."+name)
		}
		if count >= 0 && len(arguments) != count {
			return nil, true, lowering.notYet(node, "Math."+name+" with other than its arguments")
		}
		return ir.MathCall{Function: name, Arguments: arguments}, true, nil
	}
	if len(arguments) > 1 {
		return nil, true, lowering.notYet(node, "toFixed with more than one argument")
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
func (lowering *lowering) numberFormat(node *ast.Node, receiver *ast.Node, name string) (ir.Expression, bool, error) {
	value, expressionError := lowering.expression(receiver)
	if expressionError != nil {
		return nil, true, expressionError
	}
	arguments := node.AsCallExpression().Arguments.Nodes
	if len(arguments) > 1 {
		return nil, true, lowering.notYet(node, name+" with more than one argument")
	}
	format := ir.NumberFormat{Method: name, Value: value}
	if len(arguments) == 1 {
		argument, expressionError := lowering.expression(arguments[0])
		if expressionError != nil {
			return nil, true, expressionError
		}
		if argument.Type() != ir.Number {
			return nil, true, lowering.notYet(arguments[0], "a "+typeName(argument.Type())+" argument to "+name)
		}
		format.Argument = argument
	}
	return format, true, nil
}

// numberCall lowers Number.parseInt, parseFloat, isNaN, isFinite, isInteger and isSafeInteger.
func (lowering *lowering) numberCall(node *ast.Node, name string) (ir.Expression, bool, error) {
	return lowering.numberCallArguments(node, name, node.AsCallExpression().Arguments.Nodes)
}

func (lowering *lowering) numberCallArguments(
	node *ast.Node,
	name string,
	written []*ast.Node,
) (ir.Expression, bool, error) {
	takes, isKnown := numberFunctions[name]
	if !isKnown {
		return nil, true, lowering.notYet(node, "Number."+name)
	}
	optional := 0
	if name == "parseInt" {
		optional = 1
	}
	if len(written) > len(takes) || len(written) < len(takes)-optional {
		return nil, true, lowering.notYet(node, name+" with these arguments")
	}
	arguments := []ir.Expression{}
	for index, argument := range written {
		lowered, expressionError := lowering.expression(argument)
		if expressionError != nil {
			return nil, true, expressionError
		}
		if lowered.Type() != takes[index] {
			// Number.isNaN('x') is false in JavaScript, and a string there is a mistake 0.1 won't guess at.
			return nil, true, lowering.notYet(argument, "a "+typeName(lowered.Type())+" argument to "+name)
		}
		arguments = append(arguments, lowered)
	}
	return ir.NumberCall{Function: name, Arguments: arguments}, true, nil
}
