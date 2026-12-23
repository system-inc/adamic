package lower

import (
	"errors"
	"reflect"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// typeOf is what's left at runtime of the type the checker proved for a node: a number, a boolean or
// a string. A union counts when every member is the same one ('Fizz' | 'Buzz' is a string).
func (lowering *lowering) typeOf(node *ast.Node) (ir.Type, error) {
	if ast.IsDeclarationName(node) && lowering.placeholderOrigin(node) != "" {
		if declared, _ := lowering.representation(
			lowering.checker.GetTypeOfSymbol(lowering.symbol(node)),
		); declared == ir.Weak {
			return 0, lowering.notYet(
				node,
				"a placeholder slot holding Weak; its target-read semantics need a separate checked boundary",
			)
		}
		if stored, known := lowering.representation(
			lowering.checker.GetNonNullableType(lowering.checker.GetTypeOfSymbol(lowering.symbol(node))),
		); known {
			if stored == ir.Weak {
				return 0, lowering.notYet(
					node,
					"a placeholder slot holding Weak; its target-read semantics need a separate checked boundary",
				)
			}
			return placeholderStorage(stored), nil
		}
	}

	if lowering.enumNeverIdentity(node, map[*ast.Node]bool{}) != nil {
		if symbol := lowering.flagValueSymbol(ast.SkipParentheses(node)); symbol != nil {
			if stored, known := lowering.representation(lowering.checker.GetTypeOfSymbol(symbol)); known {
				return stored, nil
			}
		}
		return ir.Number, nil
	}
	if ast.IsIdentifier(node) && lowering.exactPlainObject(node) {
		return ir.Object, nil
	}
	if stepType := lowering.optionalChainStepType(node); stepType != nil {
		// A step of a chain optionalChain guards is lowered in the chain's present arm, where only the
		// undefined the chain adds is gone: a field declared optional is still one.
		if valueType, isKnown := lowering.representation(stepType); isKnown {
			return valueType, nil
		}
	}
	if node.Kind == ast.KindPropertyAccessExpression &&
		lowering.checker.GetTypeAtLocation(node).Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0 {
		// A field narrowed to a nullish value still occupies its declared slot, which may
		// hold a packed optional scalar or a tagged reference. Read that representation.
		if field := lowering.checker.GetSymbolAtLocation(node.Name()); field != nil {
			return lowering.typeOfSymbol(node, field)
		}
	}
	if lowering.checker.GetTypeAtLocation(node).Flags()&checker.TypeFlagsUndefined != 0 &&
		(node.Kind == ast.KindVoidExpression || voidInitializer(node)) {
		return ir.Object, nil
	}
	proven := lowering.checker.GetTypeAtLocation(node)
	valueType, isKnown, reason := lowering.representationReason(proven)
	if isKnown {
		return valueType, nil
	}
	if proven.Flags()&checker.TypeFlagsAny != 0 {
		// An allocator getter's admitted cast holds its function constructor's identity object (#837zjkt).
		if lowering.allocatorGetterCast(ast.SkipParentheses(node)) != nil {
			return ir.Object, nil
		}
		return 0, lowering.refuseAnyValue(node)
	}
	return 0, lowering.notYet(node, "a value of type "+lowering.checker.TypeToString(proven)+", "+reason)
}

func (lowering *lowering) representation(proven *checker.Type) (ir.Type, bool) {
	of, known, _ := lowering.representationReason(proven)
	return of, known
}

func (lowering *lowering) representationReason(proven *checker.Type) (ir.Type, bool, string) {
	concrete := lowering.concrete(proven)
	if _, _, known := lowering.nodeArrayLayoutOf(concrete); known {
		return ir.Array, true, ""
	}
	if kind := lowering.typedArrayKind(concrete); kind != 0 {
		return kind, true, ""
	}
	if lowering.isLibraryType(concrete, "Function") {
		// Opaque callable values keep closure storage; the refusal pass forbids invocation.
		return ir.Closure, true, ""
	}
	flags := concrete.Flags()
	if flags&(checker.TypeFlagsUnknown|checker.TypeFlagsNonPrimitive) != 0 {
		return ir.Union, true, ""
	}
	if flags&checker.TypeFlagsIntersection != 0 {
		for _, part := range concrete.Types() {
			if part.Flags()&checker.TypeFlagsNonPrimitive != 0 {
				return ir.Union, true, ""
			}
		}
	}
	if lowering.nodeBufferType(concrete, "Buffer") {
		// A Buffer is a Uint8Array natively, as on Node; typedArrayKind stays Buffer-blind (lowering_typed_arrays.go).
		return ir.Uint8Array, true, ""
	}
	if flags&checker.TypeFlagsObject != 0 &&
		(lowering.enumerationRecordStorageType(concrete) || lowering.enumerationReadonlyType(concrete)) {
		return ir.Object, true, ""
	}
	if lowering.finitePartialRecordElement(concrete) != nil {
		return ir.Record, true, ""
	}
	if flags&checker.TypeFlagsObject != 0 &&
		enumObjectSymbol(concrete) == nil &&
		len(lowering.checker.GetIndexInfosOfType(concrete)) > 0 &&
		!lowering.isArrayType(concrete) &&
		!checker.IsTupleType(concrete) &&
		!lowering.isLibraryType(concrete, "RegExpExecArray", "RegExpMatchArray", "RegExpIndicesArray") {
		if lowering.recordElement(concrete) != nil {
			return ir.Record, true, ""
		}
		regex := false
		for _, info := range lowering.checker.GetIndexInfosOfType(concrete) {
			if declaration := info.Declaration(); declaration != nil {
				file := ast.GetSourceFileOfNode(declaration)
				if load.IsLibrary(file) && strings.Contains(string(file.AsSourceFile().FileName()), ".regexp.") {
					regex = true
				}
			}
		}
		if !regex {
			return 0, false, lowering.indexSignatureRepresentationReason(concrete)
		}
	}
	if flags&checker.TypeFlagsTypeParameter != 0 {
		// Inside a generic class, a type parameter is what this instantiation made it.
		substituted, isKnown := lowering.substitution[concrete]
		if !isKnown {
			return substituted, false, "a type parameter this instantiation doesn't fix"
		}
		return substituted, true, ""
	}
	if flags&checker.TypeFlagsIntersection != 0 {
		// Target & WeakBrand is what a Weak<Target> reads as where it's present: the target.
		if target := lowering.weakTarget(concrete); target != nil {
			return lowering.representationReason(target)
		}
		if primitive := lowering.phantomBase(concrete); primitive != nil {
			if lowering.phantomUndefined(concrete) {
				return ir.Object, true, ""
			}
			return lowering.representationReason(primitive)
		}
		// NodeArray<E> & readonly [T1..Tn] is its NodeArray part, in that part's layout (ruling 3, nodeArrayTuple).
		if _, isTuple := lowering.nodeArrayTuple(concrete); isTuple {
			return ir.Array, true, ""
		}
		return lowering.objectIntersection(concrete)
	}
	switch {
	case flags&(checker.TypeFlagsNull|checker.TypeFlagsUndefined|checker.TypeFlagsVoid) != 0:
		return ir.Object, true, ""
	case flags&checker.TypeFlagsNumberLike != 0:
		return ir.Number, true, ""
	case flags&checker.TypeFlagsStringLike != 0:
		return ir.String, true, ""
	case flags&checker.TypeFlagsBooleanLike != 0:
		return ir.Boolean, true, ""
	case flags&checker.TypeFlagsObject != 0 && (lowering.isArrayType(concrete) ||
		lowering.pickedArray(concrete) != nil ||
		lowering.isLibraryType(concrete, "RegExpExecArray", "RegExpMatchArray", "RegExpIndicesArray")):
		return ir.Array, true, ""
	case flags&checker.TypeFlagsObject != 0 &&
		lowering.isLibraryType(concrete, "Map", "ReadonlyMap", "Set", "ReadonlySet"):
		// A Set is held as a Map whose values aren't used (lowering_set.go).
		return ir.Map, true, ""
	case flags&checker.TypeFlagsObject != 0 && lowering.isLibraryType(concrete, "Promise"):
		return ir.Promise, true, ""
	case flags&checker.TypeFlagsObject != 0 && lowering.isLibraryType(concrete, "WeakMap", "WeakSet"):
		// Its own type, never a Map's, so no Map road reaches one (lowering_library_weak_collections.go).
		return ir.WeakCollection, true, ""
	case flags&checker.TypeFlagsObject != 0 &&
		!isClassInstance(concrete) &&
		(lowering.checker.IsTypeAssignableTo(lowering.checker.GetNumberType(), concrete) ||
			lowering.checker.IsTypeAssignableTo(lowering.checker.GetStringType(), concrete) ||
			lowering.checker.IsTypeAssignableTo(lowering.checker.GetBooleanType(), concrete)):
		// Structural types such as {} admit primitives. Their slots must preserve
		// the runtime brand with the same boxes used for scalar/reference unions.
		return ir.Union, true, ""
	case flags&checker.TypeFlagsObject != 0 && lowering.rangeHeldAsUnion(concrete):
		// A closed range type in a program with the NodeArray layout: a NodeArray may stand for it, so it's
		// held as a union of an object and the array, since ir.Object promises an adamic object
		// (lowering_range_types.go, #hae423v). checkRangeUnionReads reads the IR only once a type was.
		lowering.rangeUnionsHeld = true
		return ir.Union, true, ""
	case flags&checker.TypeFlagsObject != 0 &&
		len(lowering.checker.GetSignaturesOfType(concrete, checker.SignatureKindCall)) == 0:
		return ir.Object, true, ""
	case flags&checker.TypeFlagsObject != 0:
		// An object with call signatures is a function, held as a closure.
		return ir.Closure, true, ""
	case flags&checker.TypeFlagsUnion != 0:
		if lowering.includesNull(concrete) && !dynamicObjectType(concrete) {
			// Preserve the area's nullable reference and RegExp protocols. Only
			// differently stored members need the boxed union representation.
			boxed := lowering.includesUndefined(concrete)
			for _, member := range concrete.Types() {
				if member.Flags()&(checker.TypeFlagsNull|checker.TypeFlagsUndefined) != 0 {
					continue
				}
				of, known, reason := lowering.representationReason(member)
				if !known {
					return 0, false, "a union whose member " +
						lowering.checker.TypeToString(member) +
						" has no representation: " +
						reason
				}
				// A dictionary is boxed too: a bare record pointer has no null of its own.
				boxed = boxed || !of.IsReference() || of == ir.String || of == ir.Union || of == ir.Record
			}
			if boxed {
				return ir.Union, true, ""
			}
		}
		var shared ir.Type
		mixed, weak := false, false
		for _, member := range concrete.Types() {
			if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0 ||
				lowering.phantomUndefined(member) {
				// undefined joins a union of references as a null pointer; it's checked below that
				// the rest are references.
				continue
			}
			if lowering.weakTarget(member) != nil {
				// Weak<Target> is (Target & WeakBrand) | undefined: kept weakly.
				weak = true
				continue
			}
			memberType, isKnown, reason := lowering.representationReason(member)
			if !isKnown {
				return 0, false, "a union whose member " +
					lowering.checker.TypeToString(member) +
					" has no representation: " +
					reason
			}
			if shared != 0 && memberType != shared {
				mixed = true
			}
			shared = memberType
		}
		if weak {
			if shared != 0 {
				return ir.Weak, false, "a union of a weak reference and other members"
			}
			return ir.Weak, true, ""
		}
		if mixed {
			// Members held differently (string | number) are one Union, which holds undefined too.
			return ir.Union, true, ""
		}
		if shared != 0 && !shared.IsReference() && lowering.includesUndefined(concrete) {
			// number | undefined and boolean | undefined are each a present-and-value pair.
			if maybe := ir.Maybe(shared); maybe.IsMaybe() {
				return maybe, true, ""
			}
			return 0, false, lowering.scalarUndefinedRepresentationReason(concrete)
		}
		if shared == 0 {
			return shared, false, "a union with no member that holds a value"
		}
		return shared, true, ""
	}
	switch {
	case flags&checker.TypeFlagsNever != 0:
		return 0, false, "never (no value has it)"
	case flags&checker.TypeFlagsESSymbolLike != 0:
		return 0, false, "a symbol"
	case flags&checker.TypeFlagsBigIntLike != 0:
		return 0, false, "a bigint"
	case flags&checker.TypeFlagsIndexedAccess != 0:
		return 0, false, "an unresolved indexed access"
	case flags&checker.TypeFlagsConditional != 0:
		return 0, false, "an unresolved conditional type"
	case flags&checker.TypeFlagsIndex != 0:
		return 0, false, "an unresolved keyof"
	default:
		return 0, false, "a type no storage is defined for"
	}
}

func (lowering *lowering) indexSignatureRepresentationReason(proven *checker.Type) string {
	if base := lowering.nodeArrayBase(proven, map[*checker.Type]bool{}); base != nil && proven.Symbol() != nil {
		declared := proven.Symbol().Members()
		for _, property := range lowering.checker.GetPropertiesOfType(proven) {
			if declared.Get(property.Name()) != nil &&
				lowering.checker.GetPropertyOfType(base, property.Name()) == nil {
				return "an array type with its own member " + property.Name() +
					", held as neither an array nor an object"
			}
		}
	}
	return "a type with an index signature that isn't a string record"
}

func (lowering *lowering) scalarUndefinedRepresentationReason(proven *checker.Type) string {
	var values []string
	for _, member := range proven.Types() {
		if member.Flags()&(checker.TypeFlagsNull|checker.TypeFlagsUndefined) == 0 &&
			!lowering.phantomUndefined(member) {
			values = append(values, lowering.checker.TypeToString(member))
		}
	}
	return strings.Join(values, " | ") + " | undefined, which has no present-and-value pair"
}

// isLibraryType reports whether a type is one of the library's, by name: Map, not a program's own
// interface that happens to be called Map. A phantom extension is judged as its base (unbranded.go), so
// tsc's SortedReadonlyArray<T> is a ReadonlyArray wherever lowering asks.
func (lowering *lowering) isLibraryType(proven *checker.Type, names ...string) bool {
	symbol := lowering.unbranded(proven).Symbol()
	if symbol == nil ||
		len(symbol.Declarations()) == 0 ||
		!load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations()[0])) {
		return false
	}
	for _, name := range names {
		if symbol.Name() == name {
			return true
		}
	}
	return false
}

// includesUndefined is whether a value of type proven may be undefined at run time. A void member of a
// union counts (#7yt238q): B | null | void is B | null | undefined spelled another way, and tsc folds
// void | undefined to void, so the void is the only undefined it shows. Held as one pointer, its null and
// its undefined were the same `NULL`, and x === undefined folded to false. Void alone isn't asked here: a
// value typed exactly void is a discarded result, whose reads H2 refuses (lowering_void_reads.go).
// The type is read as the instance being lowered makes it (concrete), as mayHoldNull reads it: inside a
// generic instance a value's own type is its type parameter T, and T given string | undefined holds
// undefined though T itself carries no undefined flag (#sq84qqh).
func (lowering *lowering) includesUndefined(proven *checker.Type) bool {
	concrete := lowering.concrete(proven)
	if concrete.Flags()&checker.TypeFlagsUnion == 0 {
		return concrete.Flags()&checker.TypeFlagsUndefined != 0 || lowering.phantomUndefined(concrete)
	}
	for _, member := range concrete.Types() {
		if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsVoid) != 0 || lowering.phantomUndefined(member) {
			return true
		}
	}
	return false
}

// includesNull reads the type as the instance makes it, as includesUndefined does (#sq84qqh).
func (lowering *lowering) includesNull(proven *checker.Type) bool {
	concrete := lowering.concrete(proven)
	if concrete.Flags()&checker.TypeFlagsUnion == 0 {
		return concrete.Flags()&checker.TypeFlagsNull != 0
	}
	for _, member := range concrete.Types() {
		if lowering.includesNull(member) {
			return true
		}
	}
	return false
}

// mayHoldNull reports whether a value of type proven may be null, failing closed: a null member, or a type
// that could be anything at all, unknown, any, or one still open after concrete. A default is taken only
// for undefined, never for a present null, so wherever null and undefined would be held alike this answer
// decides between ?? and a NotYet (a parameter's default in lowering_functions.go, a destructured field's in
// lowering_collections.go). includesNull alone reads unknown as holding no null (Compiler's must on #1mw3c4x, and
// again on #smqr4vn).
func (lowering *lowering) mayHoldNull(proven *checker.Type) bool {
	concrete := lowering.concrete(proven)
	return lowering.includesNull(concrete) ||
		concrete.Flags()&(checker.TypeFlagsUnknown|checker.TypeFlagsAny|checker.TypeFlagsInstantiable) != 0
}

// expression lowers a value (expressionValue). A read a narrowing view was registered for is where the view's
// value enters it, so what it lowers to is that view's origin, and a read narrowed by a literal tag has its value
// tested for the tag there (lowering_narrowing_view_origins.go, #ga8cxre).
func (lowering *lowering) expression(node *ast.Node) (ir.Expression, error) {
	lowered, expressionValueError := lowering.expressionValue(node)
	if _, site := lowering.narrowingOrigins.keys[node]; site && expressionValueError == nil {
		lowering.narrowingOrigin(node, lowered)
	}
	if _, tagged := lowering.narrowingOrigins.tags[node]; tagged && expressionValueError == nil {
		return lowering.narrowingTagCheck(node, lowered)
	}
	return lowered, expressionValueError
}

// expressionValue lowers a value. What's kept weakly (a Weak<Target> variable, field, element or map value)
// is read here as its target, so no value of a Weak type goes further; keeping one is fit's WeakOf.
func (lowering *lowering) expressionValue(node *ast.Node) (ir.Expression, error) {
	if lowering.firstLinkTraps {
		// A trapped unit's code never lowers (lowering_first_link_units.go).
		if firstLinkInsideError := lowering.firstLinkInside(node); firstLinkInsideError != nil {
			return nil, firstLinkInsideError
		}
	}
	// An allocator getter's admitted cast is its function constructor's identity object, before any slot
	// judgment reads the any it's typed (#837zjkt, function_constructor.go).
	if node.Kind == ast.KindAsExpression || node.Kind == ast.KindParenthesizedExpression {
		if constructor := lowering.allocatorGetterCast(ast.SkipParentheses(node)); constructor != nil {
			return lowering.functionConstructorIdentity(constructor)
		}
	}
	if neverExpressionError := lowering.neverExpression(node); neverExpressionError != nil {
		return nil, neverExpressionError
	}
	lowering.inspectorRecordBuiltUse(node)
	if binding := &lowering.optionalReceiverBinding; binding.receiver == node &&
		binding.call == lowering.optionalReceiverCall {
		binding.uses++
		return binding.read, nil
	}
	if read, bound := lowering.optionalChainReceiver(node); bound {
		return read, nil
	}
	if nodeHostCallbackArgumentError := lowering.nodeHostCallbackArgument(node); nodeHostCallbackArgumentError != nil {
		return nil, nodeHostCallbackArgumentError
	}
	if weakArrayCallbackError := lowering.weakArrayCallback(node); weakArrayCallbackError != nil {
		return nil, weakArrayCallbackError
	}
	if libraryIteratorUnsupportedUseError := lowering.libraryIteratorUnsupportedUse(
		node,
	); libraryIteratorUnsupportedUseError != nil {
		return nil, libraryIteratorUnsupportedUseError
	}
	if nodeBufferUnsupportedUseError := lowering.nodeBufferUnsupportedUse(node); nodeBufferUnsupportedUseError != nil {
		return nil, nodeBufferUnsupportedUseError
	}
	if regexUnsupportedUseError := lowering.regexUnsupportedUse(node); regexUnsupportedUseError != nil {
		return nil, regexUnsupportedUseError
	}
	lowering.noteOverloadCall(node)
	if overloadCertificateCallError := lowering.overloadCertificateCall(node); overloadCertificateCallError != nil {
		return nil, overloadCertificateCallError
	}
	value, valueError := lowering.value(node)
	lowering.recordRegExpServedRead(node, value)
	if valueError == nil {
		value = lowering.graphAllocation(value, node)
		lowering.noteLooseInit(node)
		if noteViewArrayStorageError := lowering.noteViewArrayStorage(node, value); noteViewArrayStorageError != nil {
			return nil, noteViewArrayStorageError
		}
	}
	if valueError == nil {
		if lowering.nullableBareLookup(node, value) && !nullableObjectLookupTypeOf(node, value) {
			return nil, lowering.notYet(node, "a nullable object lookup without separate null/undefined tags")
		}
		if contextual := lowering.slotType(node); contextual != nil {
			if valueSlotTagsError := lowering.valueSlotTags(node, contextual); valueSlotTagsError != nil {
				return nil, valueSlotTagsError
			}
		}
	}
	if valueError == nil &&
		value.Type() != ir.Weak &&
		lowering.checker.GetTypeAtLocation(node).Flags()&checker.TypeFlagsUndefined != 0 {
		if _, constant := value.(ir.Undefined); !constant {
			if contextual := lowering.slotType(node); contextual != nil {
				if to, known := lowering.representation(
					contextual,
				); known && to != value.Type() && to != ir.Union && (to.IsMaybe() || to.IsReference()) {
					// Keep the read or call's effects when converting its only possible value.
					value = ir.Narrow{Value: ir.Box{Value: value}, To: to}
				}
			}
		}
	}
	if literal := ast.SkipParentheses(node).Kind; valueError == nil &&
		value.Type().IsReference() &&
		literal != ast.KindArrayLiteralExpression &&
		literal != ast.KindObjectLiteralExpression {
		if contextual := lowering.slotType(node); contextual != nil {
			if valueSlotKeepsError := lowering.valueSlotKeeps(node, contextual); valueSlotKeepsError != nil {
				return nil, valueSlotKeepsError
			}
		}
	}
	// A generic body names its parameter's constraint, not what the call infers, so an argument is
	// judged against the parameter as declared too, a literal made right there included (#8k12t4s).
	if valueError == nil && value.Type().IsReference() {
		if declared := lowering.nodeHostDeclaredArgument(node); declared != nil {
			if own := lowering.checker.GetTypeAtLocation(
				node,
			); !lowering.nodeBufferType(lowering.present(own), "Buffer") &&
				!lowering.nodeBufferType(lowering.present(own), "Hash") {
				if reached := lowering.nodeHostViewAt(own, declared); reached != "" {
					return nil, lowering.nodeHostViewRefusal(node, own, declared, reached)
				}
			}
		}
	}
	// A Map, a Set or an array handed straight into a program function's Iterable<T> parameter goes in
	// through IterableOf (#8vcnjma), so the slot isn't judged as a structural type at the top, as a
	// library call's own argument's isn't; what it steps is judged instead (iterableBuiltinFits).
	handed := valueError == nil && lowering.iterableBuiltin(ast.SkipParentheses(node), value)
	// So does a Map or a Set handed straight into a parameter declared as a collection view (#8vcnjma,
	// lowering_collection_views.go), judged member by member instead (collectionViewFits).
	handedView := valueError == nil && !handed && lowering.collectionViewArgument(ast.SkipParentheses(node), value)
	// Anything the check above doesn't see (a tuple inside a literal, or a union around it) is still
	// not yet: wherever a tuple flows into an array slot, at any depth.
	if skipped := ast.SkipParentheses(node); valueError == nil && skipped.Kind != ast.KindSpreadElement {
		if contextual := lowering.slotType(
			skipped,
		); contextual != nil &&
			lowering.tupleWhereArrayGoes(lowering.checker.GetTypeAtLocation(skipped), contextual, 0) {
			return nil, lowering.notYet(
				skipped,
				"a tuple where an array goes (as "+lowering.checker.TypeToString(contextual)+")",
			)
		}
		// So is a value held other than as a map where a map is held, literals included: a literal is
		// made as an object, never as the slot's map (lowering_container_fit.go). And so is a real Map, Set or
		// array where a structural object type is held, unless the slot reads it only by members it's
		// served by (lowering_shape_fit.go).
		if contextual := lowering.slotType(skipped); contextual != nil {
			// The operand of a cast to the object side that Array.isArray decides is judged without its arrays,
			// which the cast's test stops before they reach the slot (arrayArmOperandType, #9z2ksv7).
			if handedView {
				if stop := lowering.collectionViewFits(skipped, contextual); stop != "" {
					return nil, lowering.notYet(skipped, stop)
				}
			} else if stop := lowering.containerWhereOtherGoes(
				lowering.arrayArmOperandType(skipped),
				contextual,
				lowering.libraryCallArgument(skipped) || handed,
			); stop != "" {
				return nil, lowering.notYet(skipped, stop)
			}
			if handed {
				if stop := lowering.iterableBuiltinFits(skipped, contextual); stop != "" {
					return nil, lowering.notYet(skipped, stop)
				}
			}
			// And so is a container whose elements are stored otherwise than the slot reads them
			// (lowering_element_fit.go), literals included, since a union slot doesn't make one as its own.
			if stop := lowering.elementsHeldOtherwise(skipped, contextual); stop != "" {
				return nil, lowering.notYet(skipped, stop)
			}
			// And so is an async promise where an object is held, which has no object layout to be read
			// through (lowering_shape_fit.go's promiseWhereObjectGoes).
			if stop := lowering.promiseWhereObjectGoes(skipped, contextual); stop != "" {
				return nil, lowering.notYet(skipped, stop)
			}
			// And so is a range type's value, held as a Union a NodeArray may stand for, where an object or an
			// array is held, which would take the Union as its own kind unasked (lowering_range_types.go).
			if stop := lowering.rangeWhereObjectGoes(skipped, value, contextual); stop != "" {
				return nil, lowering.notYet(skipped, stop)
			}
		}
	}
	if valueError != nil || value.Type() != ir.Weak {
		if valueError == nil {
			value, valueError = lowering.callerPartUnboxed(node, lowering.nullableObjectBoundary(node, value))
		}
		// Wrapped once, where the argument itself is lowered: a parenthesized argument's inner
		// expression is lowered first, and its parent is the parentheses.
		if valueError == nil &&
			(handed || handedView) &&
			node.Parent != nil &&
			node.Parent.Kind == ast.KindCallExpression {
			return lowering.iterableOfBuiltin(ast.SkipParentheses(node), value, handedView)
		}
		return value, valueError
	}
	read := lowering.checker.GetTypeAtLocation(node)
	to, present := ir.Object, false
	if target, isKnown := lowering.representation(
		read,
	); isKnown && target != ir.Weak && read.Flags()&checker.TypeFlagsUndefined == 0 {
		// The checker narrowed it to present (Target & WeakBrand).
		to, present = target, true
	} else if read.Flags()&checker.TypeFlagsUnion != 0 {
		// A union of branded targets stays represented as Weak after narrowing.
		// Absence, not that representation, decides whether its read needs liveness.
		present = !lowering.includesUndefined(read)
		for _, member := range read.Types() {
			if target := lowering.weakTarget(member); target != nil {
				if to, isKnown = lowering.representation(target); !isKnown {
					return nil, lowering.notYet(node, "a Weak of "+lowering.checker.TypeToString(target))
				}
			}
		}
	}
	if !to.IsReference() {
		return nil, lowering.notYet(node, "a Weak of "+lowering.checker.TypeToString(read))
	}
	return ir.WeakTarget{Value: value, To: to, Present: present}, nil
}

// value lowers a value, as expression does, but leaves a Weak as it's kept.
func (lowering *lowering) value(node *ast.Node) (ir.Expression, error) {
	lowering.inspectorRecordBuiltUse(node)
	if value, handled, inspectorDoomedValueError := lowering.inspectorDoomedValue(node); handled {
		return value, inspectorDoomedValueError
	}
	if identity := lowering.enumNeverIdentity(node, map[*ast.Node]bool{}); identity != nil {
		if enumNeverReadGapError := lowering.enumNeverReadGap(node); enumNeverReadGapError != nil {
			return nil, enumNeverReadGapError
		}
		value, enumNeverValueError := lowering.enumNeverValue(node)
		if enumNeverValueError != nil {
			return nil, enumNeverValueError
		}
		return lowering.enumNeverCheck(node, value, identity), nil
	}
	making, neverReadError := lowering.neverRead(node)
	if neverReadError != nil {
		return nil, neverReadError
	}
	if making != nil {
		evaluated, neverReadEvaluatedError := lowering.neverReadEvaluated(node)
		if neverReadEvaluatedError != nil {
			return nil, neverReadEvaluatedError
		}
		return lowering.neverReadTrap(node, evaluated, making), nil
	}
	value, enumNeverValueError := lowering.enumNeverValue(node)
	if enumNeverValueError != nil {
		return nil, enumNeverValueError
	}
	// A relation rule 3300 let cross as a checked view (Adamic.md#shapes.optional-widening-end-state) is viewed here,
	// every time node is lowered, where a cast's structural view sits relative to programAllocation and
	// graphAllocation.
	value, relationViewValueError := lowering.relationViewValue(node, value)
	if relationViewValueError != nil {
		return nil, relationViewValueError
	}
	return lowering.programAllocation(node, value)
}

func (lowering *lowering) enumNeverValue(node *ast.Node) (ir.Expression, error) {
	if value, known, processValueError := lowering.processValue(node); known {
		return value, processValueError
	}
	if value, known, nodeFileSystemDirectoryValueError := lowering.nodeFileSystemDirectoryValue(node); known {
		return value, nodeFileSystemDirectoryValueError
	}
	bare := ast.SkipParentheses(node)
	// An optional chain longer than one step runs its steps under one guard (lowering_optional_chain.go), which
	// lowers its last step again through unparenthesizedValue with the receiver held.
	if lowering.optionalChainEntry(bare) {
		return lowering.optionalChain(bare)
	}
	return lowering.unparenthesizedValue(bare)
}

// unparenthesizedValue is enumNeverValue's lowering of a node its parentheses are gone from, which
// optionalChain asks for a chain's last step once its receiver is held.
func (lowering *lowering) unparenthesizedValue(node *ast.Node) (ir.Expression, error) {
	// Ruling 17's admitted dispatch: fn's presence tests and calls read the kind its declaration held, and never fn,
	// which holds no value (lowering_dispatch.go).
	if value, handled, dispatchValueError := lowering.dispatchValue(node); handled {
		return value, dispatchValueError
	}
	if value, handled, functionObservationError := lowering.functionObservation(node); handled {
		return value, functionObservationError
	}
	if value, handled, mergedComputedReadError := lowering.mergedComputedRead(node); handled {
		return value, mergedComputedReadError
	}
	if member, handled, phantomMemberError := lowering.phantomMember(node); handled {
		return member, phantomMemberError
	}
	if value, handled, typedArrayExpressionError := lowering.typedArrayExpression(node); handled {
		return value, typedArrayExpressionError
	}
	if value, known, nodeRealpathValueError := lowering.nodeRealpathValue(node); known {
		return value, nodeRealpathValueError
	}
	if value, known, nodeTimerValueError := lowering.nodeTimerValue(node); known {
		return value, nodeTimerValueError
	}
	if value, known, namespaceExpressionError := lowering.namespaceExpression(node); known {
		return value, namespaceExpressionError
	}
	if value, known, libraryMethodValueError := lowering.libraryMethodValue(node); known {
		return value, libraryMethodValueError
	}
	if lowering.isArgumentsLength(node) {
		return lowering.readArgumentsCount(), nil
	}
	if value, known, enumExpressionError := lowering.enumExpression(node); known {
		return value, enumExpressionError
	}
	if value, handled, recordExpressionError := lowering.recordExpression(node); handled {
		return value, recordExpressionError
	}
	if observed, known := lowering.libraryArrayObservation(node); known {
		return observed, nil
	}
	switch node.Kind {
	case ast.KindAwaitExpression:
		return lowering.awaitExpression(node)
	case ast.KindNullKeyword:
		return ir.Null{}, nil
	case ast.KindRegularExpressionLiteral:
		return lowering.regexConstant(node)
	case ast.KindNumericLiteral:
		return lowering.numericLiteral(node)
	case ast.KindStringLiteral, ast.KindNoSubstitutionTemplateLiteral:
		return ir.StringConstant{Index: lowering.constant(node.Text())}, nil
	case ast.KindTrueKeyword, ast.KindFalseKeyword:
		return ir.BooleanConstant{Value: node.Kind == ast.KindTrueKeyword}, nil
	case ast.KindIdentifier:
		if _, function, isStored := lowering.storedGeneratorLocal(node); isStored {
			// A stored generator's one read (#qk8rztp S2c-4-1). A for-of over it is lowered before
			// this (forOf), so the one-read Iterable<T> argument is the only read that reaches here,
			// which storedGeneratorRead proved before it admitted the local; anything else stops.
			if !lowering.iterableArgument(node) {
				return nil, lowering.storedGeneratorNotYet(node)
			}
			return lowering.iterableOfGenerator(node, function)
		}
		if row, _ := lowering.hostBindingOf(node); row != nil {
			// hostBindingRefusal admits only a typeof or a read its guard proves dead, and neither reaches here;
			// a Provided row's read is processValue's, through its model (nodeProcessPath).
			return nil, errors.New("lower: compiler bug: " +
				lowering.program.Where(node) +
				": a read of the host binding " +
				row.Name +
				" reached lowering")
		}
		if value, known, libraryGlobalValueError := lowering.libraryGlobalValue(node); known {
			return value, libraryGlobalValueError
		}
		if value, handled := lowering.staticClassRead(node); handled {
			return value, nil
		}
		if value, handled, nestedReferenceError := lowering.nestedReference(node); handled {
			return value, nestedReferenceError
		}
		local, isLocal := lowering.local(node)
		if !isLocal && node.Text() == "undefined" {
			return ir.Undefined{}, nil
		}
		if !isLocal && (lowering.isLibraryGlobal(node, "NaN") || lowering.isLibraryGlobal(node, "Infinity")) {
			return ir.NumberConstant{Value: numberConstants[node.Text()]}, nil
		}
		if !isLocal && lowering.neverRestOnly(lowering.symbol(node)) {
			// A function whose every value only goes into never-rest slots, is compared, or is handed to
			// Error.captureStackTrace is read as its identity marker (lowering_never_rest_marker.go), before a
			// forwarder or a generic instance is asked for: debug.ts's `stackCrawlMark ||
			// assertEachIsDefined`, an overload set, has neither (#avqasqt). The proof admits only bare
			// identifier reads as values, so every value read of such a function comes here, and its
			// direct calls never do. A marker is the set as a value, so an overload set with an unserved
			// overload stops here in its whole set's words (#4czdn4q).
			if callbackOverloadSetStopError := lowering.callbackOverloadSetStop(
				node,
				lowering.symbol(node),
			); callbackOverloadSetStopError != nil {
				return nil, callbackOverloadSetStopError
			}
			return lowering.neverRestMarker(node, lowering.symbol(node)), nil
		}
		if function, isFunction := lowering.functions[lowering.symbol(node)]; !isLocal && isFunction {
			if signatureTrapError := lowering.signatureTrap(node, lowering.symbol(node)); signatureTrapError != nil {
				return nil, signatureTrapError
			}
			return lowering.functionValue(node, function)
		}
		if declaration, isGeneric := lowering.generics[lowering.symbol(node)]; !isLocal && isGeneric {
			if generatorDeclaration(declaration) {
				// As functionValue stops a non-generic generator, before any instance is asked for.
				return nil, lowering.generatorNotYet(node, "used as a value")
			}
			return lowering.genericFunctionValue(node, declaration)
		}
		if !isLocal && lowering.isLibraryGlobal(node, "String") {
			return nil, lowering.notYet(
				node,
				"reading String as a first-class constructor (its any-typed call signature, construction and static members need an intrinsic value representation)",
			)
		}
		if !isLocal {
			return nil, lowering.notYet(node, "reading "+node.Text())
		}
		read, localReadError := lowering.localRead(node, local)
		if localReadError != nil {
			return nil, localReadError
		}
		// A predicate parameter passed where the program takes a narrowing predicate is passed as its
		// checked closure (lowering_predicate_parameter_value.go, #jqf1drp).
		return lowering.checkedPredicateParameterValue(node, read)
	case ast.KindVoidExpression:
		operand, discardedValueError := lowering.discardedValue(node.AsVoidExpression().Expression)
		if discardedValueError != nil {
			return nil, discardedValueError
		}
		if operand.Type() == ir.Promise {
			return nil, &Refused{
				Where: lowering.program.Where(node),
				What:  "an unawaited async task through the void operator",
				Fix:   "await the call or keep its Promise",
			}
		}
		return ir.Void{Value: operand}, nil
	case ast.KindPrefixUnaryExpression:
		return lowering.prefix(node)
	case ast.KindPostfixUnaryExpression:
		return lowering.postfix(node)
	case ast.KindTypeOfExpression:
		if value, handled, hostBindingTypeOfError := lowering.hostBindingTypeOf(node); handled {
			return value, hostBindingTypeOfError
		}
		if lowering.isLibraryGlobal(node.AsTypeOfExpression().Expression, "Number") {
			return ir.StringConstant{Index: lowering.constant("function")}, nil
		}
		if value, intrinsic := lowering.stringTypeOf(node); intrinsic {
			return value, nil
		}
		if value, handled, methodPresenceTypeOfError := lowering.methodPresenceTypeOf(node); handled {
			return value, methodPresenceTypeOfError
		}
		operand, expressionError := lowering.expression(node.AsTypeOfExpression().Expression)
		if expressionError != nil {
			return nil, expressionError
		}
		written := node.AsTypeOfExpression().Expression
		null := lowering.typeOfNull(written)
		if operand.Type() == ir.Union {
			null = false
		}
		if null && lowering.includesUndefined(lowering.concrete(lowering.checker.GetTypeAtLocation(written))) {
			switch operand.(type) {
			case ir.ArrayIndex, ir.ViewElement, ir.MapGet, ir.ArrayPop:
				// The lookup still has a presence slot, so typeof can distinguish null from undefined.
			default:
				return nil, lowering.notYet(
					node,
					"typeof a value holding both null and undefined without a presence slot",
				)
			}
		}
		return ir.TypeOf{Value: operand, Null: null}, nil
	case ast.KindBinaryExpression:
		binary := node.AsBinaryExpression()
		if _, compound := compoundAssignments[binary.OperatorToken.Kind]; compound ||
			binary.OperatorToken.Kind == ast.KindEqualsToken {
			return lowering.assignmentValue(node)
		}
		if binary.OperatorToken.Kind == ast.KindCommaToken {
			return lowering.comma(node)
		}
		if logicalAssignment(binary.OperatorToken.Kind) {
			return lowering.logicalAssignment(node)
		}
		if binary.OperatorToken.Kind == ast.KindInKeyword {
			return lowering.inProperty(node)
		}
		if binary.OperatorToken.Kind == ast.KindQuestionQuestionToken {
			return lowering.coalesce(node)
		}
		// All arrays are truthy, including []; only undefined takes this fallback.
		if binary.OperatorToken.Kind == ast.KindBarBarToken &&
			lowering.arrayOrUndefined(lowering.checker.GetTypeAtLocation(binary.Left)) {
			return lowering.coalesce(node)
		}
		if binary.OperatorToken.Kind == ast.KindInstanceOfKeyword {
			if lowered, isCaught := lowering.caughtInstanceOfError(node); isCaught {
				return lowered, nil
			}
			return lowering.classInstanceOf(node)
		}
		if value, handled, hostBindingAndError := lowering.hostBindingAnd(node); handled {
			return value, hostBindingAndError
		}
		if value, handled, methodPresenceAndRightError := lowering.methodPresenceAndRight(node); handled {
			return value, methodPresenceAndRightError
		}
		if value, handled, methodPresenceAndError := lowering.methodPresenceAnd(node); handled {
			return value, methodPresenceAndError
		}
		if value, handled, viewFieldDefinedError := lowering.viewFieldDefined(node); handled {
			return value, viewFieldDefinedError
		}
		// A flow-narrowed never expression still reads its declared boolean slots.
		// Only a live result needs a placeholder for a non-returning arm.
		if (binary.OperatorToken.Kind == ast.KindBarBarToken ||
			binary.OperatorToken.Kind == ast.KindAmpersandAmpersandToken) &&
			lowering.isNever(binary.Right) &&
			!lowering.isNever(node) {
			return lowering.logicalNever(node)
		}
		left, expressionError := lowering.expression(binary.Left)
		if expressionError != nil {
			return nil, expressionError
		}
		right, expressionError := lowering.expression(binary.Right)
		if expressionError != nil {
			return nil, expressionError
		}
		if binary.OperatorToken.Kind == ast.KindPlusToken {
			left, right = lowering.spelled(binary.Left, left), lowering.spelled(binary.Right, right)
		}
		return lowering.combine(node, binary.OperatorToken.Kind, left, right)
	case ast.KindTaggedTemplateExpression:
		return lowering.stringRawTemplate(node)
	case ast.KindTemplateExpression:
		return lowering.template(node)
	case ast.KindConditionalExpression:
		return lowering.conditional(node)
	case ast.KindObjectLiteralExpression:
		return lowering.objectLiteral(node)
	case ast.KindArrayLiteralExpression:
		return lowering.arrayLiteral(node)
	case ast.KindPropertyAccessExpression:
		return lowering.property(node)
	case ast.KindElementAccessExpression:
		return lowering.elementAccess(node)
	case ast.KindNewExpression:
		if lowering.isLibraryGlobal(node.AsNewExpression().Expression, "Promise") {
			return nil, lowering.notYet(node, "Promise executors and pending-I/O cancellation")
		}
		if genericFunctionIdentityNewError := lowering.genericFunctionIdentityNew(
			node,
		); genericFunctionIdentityNewError != nil {
			return nil, genericFunctionIdentityNewError
		}
		return lowering.newExpression(node)
	case ast.KindThisKeyword:
		if lowering.this < 0 {
			return nil, lowering.notYet(node, "this outside a method")
		}
		if useOfThisError := lowering.useOfThis(node); useOfThisError != nil {
			return nil, useOfThisError
		}
		lowering.touch(lowering.this)
		return ir.Read{Local: lowering.this, Of: ir.Object}, nil
	case ast.KindArrowFunction:
		return lowering.closure(node)
	case ast.KindNonNullExpression:
		return lowering.nonNull(node)
	case ast.KindAsExpression:
		return lowering.cast(node)
	case ast.KindSatisfiesExpression:
		satisfies := node.AsSatisfiesExpression()
		if provenRelationError := lowering.provenRelation(
			node,
			satisfies.Expression,
			lowering.checker.GetTypeAtLocation(satisfies.Type),
		); provenRelationError != nil {
			return nil, provenRelationError
		}
		return lowering.expression(satisfies.Expression)
	case ast.KindFunctionExpression:
		return lowering.functionExpression(node)
	case ast.KindYieldExpression:
		// A yield's result is what next(x) sends in, which isn't built (#qk8rztp S5).
		return nil, lowering.generatorNotYet(node, "using a yield's result as a value")
	case ast.KindCallExpression:
		if value, handled, functionBindError := lowering.functionBind(node); handled {
			return value, functionBindError
		}
		if value, handled, hostMemberValueCallThroughError := lowering.hostMemberValueCallThrough(node); handled {
			if hostMemberValueCallThroughError == nil && value.Type() == 0 {
				return ir.Effects{Body: []ir.Statement{ir.Evaluate{Value: value}}, Result: ir.Undefined{}}, nil
			}
			return value, hostMemberValueCallThroughError
		}
		if value, handled, promiseValueError := lowering.promiseValue(node); handled {
			return value, promiseValueError
		}
		if genericFunctionIdentityCallError := lowering.genericFunctionIdentityCall(
			node,
		); genericFunctionIdentityCallError != nil {
			return nil, genericFunctionIdentityCallError
		}
		if value, known, optionalIntrinsicError := lowering.optionalIntrinsic(node); known {
			return value, optionalIntrinsicError
		}
		if optional, handled, optionalMethodCallError := lowering.optionalMethodCall(node); handled {
			if optionalMethodCallError != nil {
				return nil, optionalMethodCallError
			}
			return optional.value(), nil
		}
		if optionalCallError := lowering.optionalCall(node); optionalCallError != nil {
			return nil, optionalCallError
		}
		if lowered, isBuiltin, builtinError := lowering.builtin(node); isBuiltin {
			if builtinError == nil && lowered.Type() == 0 {
				return ir.Effects{Body: []ir.Statement{ir.Evaluate{Value: lowered}}, Result: ir.Undefined{}}, nil
			}
			return lowered, builtinError
		}
		call, callOrMethodError := lowering.callOrMethod(node)
		if callOrMethodError != nil {
			return nil, callOrMethodError
		}
		if call.Type() == 0 {
			return ir.Effects{Body: []ir.Statement{ir.Evaluate{Value: call}}, Result: ir.Undefined{}}, nil
		}
		return call, nil
	}
	return nil, lowering.notYet(node, describe(node))
}

// numericLiteral is the value the checker read from the literal, so 0x1F, 1_000 and 1e3 all mean
// what JavaScript says they mean without a second parser here.
func (lowering *lowering) numericLiteral(node *ast.Node) (ir.Expression, error) {
	literal := lowering.checker.GetTypeAtLocation(node)
	if literal.Flags()&checker.TypeFlagsNumberLiteral == 0 {
		return nil, errors.New("lower: " +
			lowering.program.Where(node) +
			": the checker gave a numeric literal a type that isn't a number literal")
	}
	value := reflect.ValueOf(literal.AsLiteralType().Value())
	if value.Kind() != reflect.Float64 {
		return nil, errors.New("lower: " + lowering.program.Where(node) + ": a numeric literal's value isn't a float64")
	}
	return ir.NumberConstant{Value: value.Float()}, nil
}

func (lowering *lowering) prefix(node *ast.Node) (ir.Expression, error) {
	prefix := node.AsPrefixUnaryExpression()
	if prefix.Operator == ast.KindPlusPlusToken || prefix.Operator == ast.KindMinusMinusToken {
		return lowering.updateValue(node, prefix.Operand, "prefix")
	}
	if prefix.Operator == ast.KindPlusToken ||
		prefix.Operator == ast.KindMinusToken ||
		prefix.Operator == ast.KindTildeToken {
		operand, libraryNumberError := lowering.libraryNumber(prefix.Operand)
		if libraryNumberError != nil {
			return nil, libraryNumberError
		}
		operator := ir.Plus
		if prefix.Operator == ast.KindMinusToken {
			operator = ir.Negate
		}
		if prefix.Operator == ast.KindTildeToken {
			operator = ir.BitNot
		}
		return ir.Unary{Operator: operator, Operand: operand}, nil
	}
	if prefix.Operator == ast.KindExclamationToken {
		if negated, handled, methodPresenceNotError := lowering.methodPresenceNot(prefix.Operand); handled {
			return negated, methodPresenceNotError
		}
	}
	operand, expressionError := lowering.expression(prefix.Operand)
	if expressionError != nil {
		return nil, expressionError
	}
	if prefix.Operator == ast.KindExclamationToken {
		return ir.Unary{Operator: ir.Not, Operand: censusCondition(operand)}, nil
	}
	return nil, lowering.notYet(node, describe(node)+" on a "+typeName(operand.Type()))
}

// combine lowers a binary operator on two lowered operands.
func (lowering *lowering) combine(
	node *ast.Node,
	operator ast.Kind,
	leftOperand ir.Expression,
	rightOperand ir.Expression,
) (ir.Expression, error) {
	// left and right are the operands as the steps below fit them to each other's representation.
	left, right := leftOperand, rightOperand
	if (operator == ast.KindEqualsEqualsToken || operator == ast.KindExclamationEqualsToken) &&
		lowering.placeholderNullishTest(node) {
		value := left
		if _, isNull := left.(ir.Null); isNull {
			value = right
		}
		test := ir.Expression(
			ir.Binary{Operator: ir.Or, Left: ir.IsNull{Value: value}, Right: ir.IsUndefined{Value: value}},
		)
		if _, simple := value.(ir.Read); !simple {
			// Hold effectful receivers once before testing both nullish tags.
			builder := lowering.libraryArrayBuilder([]ir.Expression{value})
			held := builder.read(builder.parameters[0])
			test = ir.Binary{Operator: ir.Or, Left: ir.IsNull{Value: held}, Right: ir.IsUndefined{Value: held}}
			if operator == ast.KindExclamationEqualsToken {
				test = ir.Unary{Operator: ir.Not, Operand: test}
			}
			return builder.finish("placeholder_nullish_test", test), nil
		}
		if operator == ast.KindExclamationEqualsToken {
			test = ir.Unary{Operator: ir.Not, Operand: test}
		}
		return test, nil
	}
	both := func(want ir.Type) bool { return left.Type() == want && right.Type() == want }
	if operator == ast.KindPlusToken && (left.Type() == ir.String || right.Type() == ir.String) {
		left, right = lowering.concatenated(left), lowering.concatenated(right)
		if node.Kind == ast.KindBinaryExpression && node.AsBinaryExpression().OperatorToken.Kind == ast.KindPlusToken {
			left, right = lowering.addedUnion(
				node.AsBinaryExpression().Left,
				left,
			), lowering.addedUnion(node.AsBinaryExpression().Right, right)
		}
	}
	if operator == ast.KindPlusToken && both(ir.String) {
		return ir.Concat{Parts: []ir.Expression{left, right}, Site: lowering.stringSite(node)}, nil
	}
	if lowered, isArithmetic := arithmetic[operator]; isArithmetic && both(ir.Number) {
		return ir.Binary{Operator: lowered, Left: left, Right: right}, nil
	}
	if lowered, isBitwise := bitwise[operator]; isBitwise && both(ir.Number) {
		return ir.Binary{Operator: lowered, Left: left, Right: right}, nil
	}
	if lowered, isComparison := comparisons[operator]; isComparison && (both(ir.Number) || both(ir.String)) {
		// Strings compare in UTF-16 code unit order, as JavaScript's do.
		return ir.Binary{Operator: lowered, Left: left, Right: right}, nil
	}
	if operator == ast.KindEqualsEqualsEqualsToken || operator == ast.KindExclamationEqualsEqualsToken {
		_, leftNull := left.(ir.Null)
		_, rightNull := right.(ir.Null)
		if leftNull != rightNull {
			value := left
			if leftNull {
				value = right
			}
			if !value.Type().IsReference() {
				return nil, lowering.notYet(node, "null comparison with a scalar")
			}
			operand := node.AsBinaryExpression().Left
			if leftNull {
				operand = node.AsBinaryExpression().Right
			}
			test := ir.Expression(ir.IsNull{
				Value: value,
				AlwaysFalse: value.Type() != ir.Union &&
					!lowering.includesNull(lowering.checker.GetTypeAtLocation(operand)),
			})
			if operator == ast.KindExclamationEqualsEqualsToken {
				test = ir.Unary{Operator: ir.Not, Operand: test}
			}
			return test, nil
		}
		// x === undefined tests for a missing reference, whatever x's type.
		_, leftUndefined := left.(ir.Undefined)
		_, rightUndefined := right.(ir.Undefined)
		if leftUndefined != rightUndefined {
			value := left
			if leftUndefined {
				value = right
			}
			if pair := ir.Maybe(value.Type()); pair.IsMaybe() {
				// A number or a boolean the checker narrowed to present: still evaluated, and never
				// undefined.
				value = fit(value, pair)
			}
			if !value.Type().IsReference() && !value.Type().IsMaybe() {
				return nil, lowering.notYet(node, "comparing a "+typeName(value.Type())+" with undefined")
			}
			test := ir.Expression(ir.IsUndefined{Value: value})
			operand := node.AsBinaryExpression().Left
			if leftUndefined {
				operand = node.AsBinaryExpression().Right
			}
			if value.Type() != ir.Union && lowering.includesNull(lowering.checker.GetTypeAtLocation(operand)) {
				test = ir.IsNull{Value: value, AlwaysFalse: true}
			}
			if operator == ast.KindExclamationEqualsEqualsToken {
				test = ir.Unary{Operator: ir.Not, Operand: test}
			}
			return test, nil
		}
	}
	if operator == ast.KindEqualsEqualsEqualsToken || operator == ast.KindExclamationEqualsEqualsToken {
		leftType := lowering.checker.GetTypeAtLocation(node.AsBinaryExpression().Left)
		rightType := lowering.checker.GetTypeAtLocation(node.AsBinaryExpression().Right)
		if left.Type() == ir.Union || right.Type() == ir.Union ||
			lowering.nullHeldBare(left, leftType) && lowering.includesUndefined(rightType) ||
			lowering.nullHeldBare(right, rightType) && lowering.includesUndefined(leftType) {
			// A reference's null is its missing pointer, which is undefined in a box, and in a reference that may
			// be only undefined, so both are compared as boxes (#54r9nhp).
			left = lowering.fitNullable(left, leftType, ir.Union)
			right = lowering.fitNullable(right, rightType, ir.Union)
		}
	}
	if (operator == ast.KindEqualsEqualsEqualsToken || operator == ast.KindExclamationEqualsEqualsToken) &&
		left.Type() != right.Type() {
		// A pair against what it holds, or against another pair: each made a pair, and compared as one.
		if pair := left.Type(); pair.IsMaybe() && right.Type() == pair.Present() {
			right = fit(right, pair)
		} else if pair := right.Type(); pair.IsMaybe() && left.Type() == pair.Present() {
			left = fit(left, pair)
		} else if left.Type() == ir.Union || right.Type() == ir.Union {
			// A union against anything: both as unions, compared by member and value.
			left, right = fit(left, ir.Union), fit(right, ir.Union)
		}
	}
	if (operator == ast.KindEqualsEqualsEqualsToken || operator == ast.KindExclamationEqualsEqualsToken) &&
		left.Type() == right.Type() {
		if (lowering.functionIdentityType(lowering.checker.GetTypeAtLocation(node.AsBinaryExpression().Left)) ||
			lowering.functionIdentityType(
				lowering.checker.GetTypeAtLocation(node.AsBinaryExpression().Right),
			)) && lowering.hasGenericFunctionValues() {
			return nil, lowering.notYet(
				node,
				"function identity comparison in a program with specialized generic function values",
			)
		}
		lowered := ir.Equal
		if operator == ast.KindExclamationEqualsEqualsToken {
			lowered = ir.NotEqual
		}
		return ir.Binary{Operator: lowered, Left: left, Right: right}, nil
	}
	if value, known := lowering.censusBooleanLogical(node, operator, left, right); known {
		return value, nil
	}
	if operator == ast.KindAmpersandAmpersandToken || operator == ast.KindBarBarToken {
		if !both(ir.Boolean) {
			of, typeOfError := lowering.typeOf(node)
			if typeOfError != nil {
				return nil, typeOfError
			}
			if from := left.Type(); from.IsReference() &&
				from != ir.String &&
				from != ir.Union &&
				from != ir.Weak &&
				of != from &&
				of != ir.Union &&
				!of.IsMaybe() {
				// An object, array, Map or record is falsy only when it's missing, and a bare pointer to
				// one is never null (one | null is boxed as a union). So left && x is x where the left
				// is present and undefined where it isn't, which a reference result holds as its null
				// pointer (holder.item && holder.item.name, a string | undefined). A number or boolean
				// result says the checker proved the left present (node && node.kind === 1), so the
				// missing arm runs only if a type was a lie somewhere or a let is still unset. In a test,
				// if (held && held.value > 2), only its truth is seen, and that's false, as in Node. As a
				// value it stops there, loud, rather than read as 0 or false. || would keep the left
				// itself, which the result can't hold.
				leftNode := node.AsBinaryExpression().Left
				if operator == ast.KindAmpersandAmpersandToken && of.IsReference() && of != ir.Weak {
					return ir.Conditional{
						Condition: ir.Truthy{Value: left},
						WhenTrue:  fit(right, of),
						WhenNot:   ir.Undefined{Of: of},
						Of:        of,
					}, nil
				}
				if operator == ast.KindAmpersandAmpersandToken &&
					(of == ir.Number || of == ir.Boolean) &&
					!lowering.mayBeUndefined(leftNode) &&
					!lowering.includesNull(lowering.checker.GetTypeAtLocation(leftNode)) {
					var unreachable ir.Expression = ir.NumberConstant{}
					if of == ir.Boolean {
						unreachable = ir.BooleanConstant{}
					}
					missing := unreachable
					if !lowering.truthTested(node) {
						message := "compiler bug: a left of && proven present was missing"
						if unset := lowering.unsetLetNamed(leftNode); unset != "" {
							message = unset
						}
						stop := ir.Panic{Message: ir.StringConstant{Index: lowering.constant(message)}}
						missing = ir.Effects{Body: []ir.Statement{stop}, Result: unreachable}
					}
					return ir.Conditional{
						Condition: ir.Truthy{Value: left},
						WhenTrue:  fit(right, of),
						WhenNot:   missing,
						Of:        of,
					}, nil
				}
				return nil, lowering.notYet(node, "a logical "+
					typeName(from)+
					" operand converted to "+
					typeName(of)+
					" without a proven result representation")
			}
			if left.Type() == ir.String && of != ir.String && of != ir.Union {
				// A falsy string is "" (or undefined), which only a string or a union result can hold.
				// The checker types string && x as x alone where a brand hides the string's falsy part
				// (tsc's __String), so Node's "" would reach a slot that can't say it.
				return nil, lowering.notYet(
					node,
					"a logical string operand converted to "+typeName(of)+", whose falsy \"\" the result can't hold",
				)
			}
			if operator == ast.KindAmpersandAmpersandToken && of == ir.Union {
				if missing, logicalNullLeftError := lowering.logicalNullLeft(
					node.AsBinaryExpression().Left,
					left,
				); missing != nil || logicalNullLeftError != nil {
					if logicalNullLeftError != nil {
						return nil, logicalNullLeftError
					}
					return ir.Conditional{
						Condition: ir.Truthy{Value: left},
						WhenTrue:  fit(right, of),
						WhenNot:   missing,
						Of:        of,
					}, nil
				}
			}
			fitted := fit(right, of)
			if fitted.Type() != of {
				// fit leaves a value it can't convert as it is, so a number | undefined field the checker
				// narrowed to undefined would reach a boolean | undefined result still held as its number
				// pair, which C refuses to assign (#thwgcax). The emitter assigns the right to the result
				// as it is (native's logicalValue), so any result it isn't held as would be C that clang
				// refuses or, worse, one it converts silently: each stops here, named, before C. The left
				// goes through the emitter's converted, which panics on a pair it has no rule for.
				return nil, lowering.notYet(
					node,
					"a logical operand held as "+typeName(fitted.Type())+" where its result is held as "+typeName(of),
				)
			}
			return ir.Logical{Left: left, Right: fitted, Of: of, KeepTruthy: operator == ast.KindBarBarToken}, nil
		}
		lowered := ir.And
		if operator == ast.KindBarBarToken {
			lowered = ir.Or
		}
		return ir.Binary{Operator: lowered, Left: left, Right: right}, nil
	}

	return nil, lowering.notYet(node, describe(node)+" with a "+typeName(left.Type())+" and a "+typeName(right.Type()))
}

// concatenated writes the primitive operands of string addition as JavaScript does.
// Objects retain their representation, so unsupported ToPrimitive remains NotYet.
func (lowering *lowering) concatenated(value ir.Expression) ir.Expression {
	switch value.(type) {
	case ir.Null:
		return ir.StringConstant{Index: lowering.constant("null")}
	case ir.Undefined:
		return ir.StringConstant{Index: lowering.constant("undefined")}
	default:
		// Every other value is converted by its type below.
	}
	switch value.Type() {
	case ir.Number:
		return ir.NumberToString{Value: value}
	case ir.Boolean:
		return ir.BooleanToString{Value: value}
	case ir.MaybeNumber, ir.MaybeBoolean:
		return ir.MaybeToString{Value: value}
	}
	return value
}

// addedUnion is a union operand of string addition, "" + value, written as + writes it: ToPrimitive with
// addition's default hint, then ToString (#e0cnaa9, Adamic.md#control.ordinary-to-primitive). A union of primitives is
// itself under any hint, so it's written as String writes it. One that may hold an object goes through the program's
// ToPrimitive helper with the default hint, which asks an object's valueOf before its toString, by
// #09dvwny's closed-world dispatch, when the union is an unknown or an object, as String's is, or holds
// neither null nor undefined and only objects the helper converts (addedObjectsConvert): a union holding a
// nullable reference may not tell its null from its undefined (logical_and_reference_null.a), and a
// library object (a Map, a Date, a Buffer) has no conversion the helper knows, so each keeps its NotYet at
// compile time rather than a stop at run time. The judgment is the operand's type, and the helper's arms
// read the object itself, so an object a program interface admits only structurally reaches its own arm:
// a Map or a Set is refused where it goes to a plain object type (J-6y49hh0), and an object the helper
// would stop on is kept out by programClassesConvert. Anything else is left as it was, and combine's
// NotYet names it.
func (lowering *lowering) addedUnion(operand *ast.Node, value ir.Expression) ir.Expression {
	if value.Type() != ir.Union {
		return value
	}
	observed := lowering.checker.GetTypeAtLocation(operand)
	if lowering.writable(observed) || lowering.dynamicScalarProperty(operand) {
		return ir.UnionToString{Value: value}
	}
	nullish := lowering.includesUndefined(observed) ||
		lowering.includesNull(observed) ||
		lowering.typeOfNull(operand) ||
		observed.Flags()&checker.TypeFlagsVoid != 0
	if (dynamicObjectType(observed) || !nullish && lowering.addedObjectsConvert(observed, map[*checker.Type]bool{})) &&
		lowering.programClassesConvert() {
		return lowering.toDefaultHint(value)
	}
	return value
}

// programClassesConvert is whether the helper answers for an object of every class the program writes, under
// either hint, without the stops classToString makes. The helper dispatches on the object's own class, never
// the operand's type, so a class seen through an interface that names neither method still reaches its arm
// (Language's p02 and p17 on #e0cnaa9): a toString or valueOf accessor, an instance field of either name (a
// constructor's parameter property included), such a method taking a parameter, or any computed member name
// (Symbol.toPrimitive among them, which Node asks first) keeps combine's NotYet at compile time rather than
// a stop at run time in words no ruling lists. An object literal with an accessor is lowered as a class of
// its own, so a literal's toString or valueOf accessor, or one with a computed name, is judged the same way
// (Lower's question, J-6y49hh0). It reads the program as written, every program file, since lowering hasn't
// met every class yet when + is lowered; it's the program's, so it's kept once.
func (lowering *lowering) programClassesConvert() bool {
	if lowering.programClassesKnown {
		return lowering.programClassesAnswer
	}
	lowering.programClassesKnown, lowering.programClassesAnswer = true, true
	if lowering.program == nil {
		lowering.programClassesAnswer = false
		return false
	}
	converts := func(member *ast.Node) bool {
		name := member.Name()
		if name == nil || ast.IsPrivateIdentifier(name) || ast.HasStaticModifier(member) {
			return true
		}
		if name.Kind == ast.KindComputedPropertyName {
			return false
		}
		if text := name.Text(); text != "toString" && text != "valueOf" {
			return true
		}
		switch member.Kind {
		case ast.KindGetAccessor, ast.KindSetAccessor, ast.KindPropertyDeclaration:
			return false
		case ast.KindMethodDeclaration:
			return len(member.Parameters()) == 0
		}
		return true
	}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindObjectLiteralExpression {
			for _, property := range node.AsObjectLiteralExpression().Properties.Nodes {
				if (property.Kind == ast.KindGetAccessor || property.Kind == ast.KindSetAccessor) &&
					!converts(property) {
					return true
				}
			}
		}
		if node.Kind == ast.KindClassDeclaration || node.Kind == ast.KindClassExpression {
			for _, member := range node.Members() {
				if !converts(member) {
					return true
				}
				if member.Kind == ast.KindConstructor {
					for _, parameter := range member.Parameters() {
						if ast.IsParameterPropertyDeclaration(parameter, member) &&
							ast.IsIdentifier(parameter.Name()) &&
							(parameter.Name().Text() == "toString" || parameter.Name().Text() == "valueOf") {
							return true
						}
					}
				}
			}
		}
		return node.ForEachChild(visit)
	}
	for _, file := range lowering.program.CompilerProgram().GetSourceFiles() {
		if !file.IsDeclarationFile && file.AsNode().ForEachChild(visit) {
			lowering.programClassesAnswer = false
			break
		}
	}
	return lowering.programClassesAnswer
}

// addedObjectsConvert is whether every object a value of type proven can be is one the ToPrimitive helper
// converts as Node does: an object the program declares, a class instance or an interface or type literal,
// with no call or construct signature, or an array whose element type is string, mutable or readonly. A
// function, a class object, any other array (whose join stops on one of only numbers or booleans,
// arrayToString) and an object of a type a declaration file declares (a Map, a Set, a Date, node:buffer's
// Buffer, a typed array) aren't, since the helper stops on each at run time. An array of strings joins
// its elements through ToString, as Array.prototype.toString does, and never reaches that stop: its
// elements are strings, held as references, so ArrayOfScalars is false for it, and an empty one joins as
// "". That's row 205 and Adamic's ruling on + over a union (Nov 22, family 69), taken for tsc's diagnostic
// arguments, `"" + args[i]` over `string | number | boolean | readonly string[] | SourceFile` (family 86).
// Mutates: visited is the walk's set of types met, shared with every call the walk makes, so each type is met once.
func (lowering *lowering) addedObjectsConvert(proven *checker.Type, visited map[*checker.Type]bool) bool {
	concrete := lowering.concrete(proven)
	if visited[concrete] {
		return true
	}
	visited[concrete] = true
	if concrete.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range concrete.Types() {
			if !lowering.addedObjectsConvert(member, visited) {
				return false
			}
		}
		return true
	}
	if concrete.Flags()&checker.TypeFlagsObject == 0 {
		return concrete.Flags()&(checker.TypeFlagsIntersection|checker.TypeFlagsNonPrimitive|checker.TypeFlagsUnknown|
			checker.TypeFlagsAny|checker.TypeFlagsTypeParameter) == 0
	}
	if lowering.isArrayType(concrete) {
		return lowering.concrete(lowering.elementTypeOfArray(concrete)).Flags() == checker.TypeFlagsString
	}
	if len(lowering.checker.GetSignaturesOfType(concrete, checker.SignatureKindCall)) > 0 ||
		len(lowering.checker.GetSignaturesOfType(concrete, checker.SignatureKindConstruct)) > 0 {
		return false
	}
	symbol := lowering.unbranded(concrete).Symbol()
	if symbol == nil || len(symbol.Declarations()) == 0 {
		return false
	}
	for _, declaration := range symbol.Declarations() {
		// A type any declaration file declares is a host's object, never one the program builds: lib's, the
		// prelude's, @types/node's (node:buffer's Buffer) and a program's own .d.ts alike, and Apple's
		// bindings too.
		if file := ast.GetSourceFileOfNode(declaration); file == nil || file.IsDeclarationFile || load.IsApple(file) {
			return false
		}
	}
	return true
}

// spelled is a string as + and a template write it: one that may be missing (a null reference) is
// written "undefined", as JavaScript writes it.
func (lowering *lowering) spelled(node *ast.Node, value ir.Expression) ir.Expression {
	if value.Type() != ir.String ||
		!(lowering.includesUndefined(lowering.checker.GetTypeAtLocation(node)) ||
			lowering.narrowedAway(ast.SkipParentheses(node))) {
		return value
	}
	return ir.Coalesce{Value: value, Fallback: ir.StringConstant{Index: lowering.constant("undefined")}, Of: ir.String}
}

// template lowers a template literal to a Concat, writing each value as String() would.
func (lowering *lowering) template(node *ast.Node) (ir.Expression, error) {
	template := node.AsTemplateExpression()
	parts := []ir.Expression{}
	if head := template.Head.Text(); head != "" {
		parts = append(parts, ir.StringConstant{Index: lowering.constant(head)})
	}
	for _, span := range template.TemplateSpans.Nodes {
		value, expressionError := lowering.expression(span.AsTemplateSpan().Expression)
		if expressionError != nil {
			return nil, expressionError
		}
		switch value.Type() {
		case ir.Number:
			value = ir.NumberToString{Value: value}
		case ir.Boolean:
			value = ir.BooleanToString{Value: value}
		case ir.MaybeNumber, ir.MaybeBoolean:
			value = ir.MaybeToString{Value: value}
		case ir.Union:
			observed := lowering.checker.GetTypeAtLocation(span.AsTemplateSpan().Expression)
			switch {
			case lowering.writable(observed):
				value = ir.UnionToString{Value: value}
			case dynamicObjectType(observed):
				// As String's: only an unknown or an object (stringConversion).
				value = lowering.toStringHint(value)
			default:
				return nil, lowering.notYet(
					span,
					"a template interpolating a union with an object, an array, a map or a function in it",
				)
			}
		case ir.String:
			value = lowering.spelled(span.AsTemplateSpan().Expression, value)
		default:
			flags := lowering.checker.GetTypeAtLocation(span.AsTemplateSpan().Expression).Flags()
			spelling := ""
			if flags == checker.TypeFlagsNull {
				spelling = "null"
			} else if flags&(checker.TypeFlagsUndefined|checker.TypeFlagsVoid) != 0 &&
				flags & ^(checker.TypeFlagsUndefined|checker.TypeFlagsVoid) == 0 {
				spelling = "undefined"
			}
			if spelling == "" {
				return nil, lowering.notYet(
					span,
					"a template interpolating an object, an array, a map, a function or undefined",
				)
			}
			value = ir.Effects{
				Body:   []ir.Statement{ir.Evaluate{Value: value}},
				Result: ir.StringConstant{Index: lowering.constant(spelling)},
			}
		}
		parts = append(parts, value)
		if literal := span.AsTemplateSpan().Literal.Text(); literal != "" {
			parts = append(parts, ir.StringConstant{Index: lowering.constant(literal)})
		}
	}
	return ir.Concat{Parts: parts, Site: lowering.stringSite(node)}, nil
}

func (lowering *lowering) conditional(node *ast.Node) (ir.Expression, error) {
	if branch := lowering.literalCallableBranch(node); branch != nil {
		return lowering.expression(branch)
	}
	conditional := node.AsConditionalExpression()
	condition, conditionError := lowering.condition(conditional.Condition)
	if conditionError != nil {
		return nil, conditionError
	}
	if symbol := lowering.hostBindingGuard(conditional.Condition); symbol != nil {
		return lowering.hostBindingConditional(node, condition, symbol)
	}
	if lowering.isNever(conditional.WhenTrue) || lowering.isNever(conditional.WhenFalse) {
		return lowering.conditionalNever(node, condition)
	}
	whenTrue, expressionError := lowering.expression(conditional.WhenTrue)
	if expressionError != nil {
		return nil, expressionError
	}
	whenNot, expressionError := lowering.expression(conditional.WhenFalse)
	if expressionError != nil {
		return nil, expressionError
	}
	if whenTrue.Type() != whenNot.Type() && (lowering.acceptsUndefined(node) || lowering.placeholderAllowsUnset(node)) {
		// A stale narrowing in either branch may still hold undefined. Keep that representation
		// when the whole conditional is observed or written into a slot that accepts it.
		if pair := whenTrue.Type(); pair.IsMaybe() && whenNot.Type() == pair.Present() {
			whenNot = fit(whenNot, pair)
		} else if pair := whenNot.Type(); pair.IsMaybe() && whenTrue.Type() == pair.Present() {
			whenTrue = fit(whenTrue, pair)
		}
	}
	if whenTrue.Type() != whenNot.Type() {
		// flag ? 1 : undefined is number | undefined, and flag ? 1 : 'one' a union: each branch made
		// one.
		if of, typeOfError := lowering.typeOf(
			node,
		); typeOfError == nil && (of.IsMaybe() || of == ir.Union || of.IsReference()) {
			whenTrue, whenNot = fit(whenTrue, of), fit(whenNot, of)
		}
	}
	if whenTrue.Type() != whenNot.Type() {
		// flag ? text : undefined is a reference that may be missing, held as text is, with undefined
		// the null one: the checker's type for the whole says which.
		_, trueUndefined := whenTrue.(ir.Undefined)
		_, notUndefined := whenNot.(ir.Undefined)
		present, presentNode := whenTrue, conditional.WhenTrue
		if trueUndefined {
			present, presentNode = whenNot, conditional.WhenFalse
		}
		// flag ? {} : undefined in a record slot builds its literal as the record (recordLiteralElement),
		// where the checker's own type for the whole is {} | undefined: the record is what it holds.
		builtAsRecord := ast.SkipParentheses(presentNode).Kind == ast.KindObjectLiteralExpression &&
			lowering.recordLiteralElement(ast.SkipParentheses(presentNode)) != nil
		if of, typeOfError := lowering.typeOf(node); typeOfError == nil &&
			trueUndefined != notUndefined &&
			present.Type().IsReference() &&
			(of == present.Type() || builtAsRecord) {
			if builtAsRecord {
				of = present.Type()
			}
			return ir.Conditional{Condition: condition, WhenTrue: whenTrue, WhenNot: whenNot, Of: of}, nil
		}
		return nil, lowering.notYet(node, "a conditional whose branches have different types")
	}
	return ir.Conditional{Condition: condition, WhenTrue: whenTrue, WhenNot: whenNot}, nil
}

// writable reports whether every member of a union is one a template writes: a number, a boolean, a
// string or undefined.
func (lowering *lowering) writable(proven *checker.Type) bool {
	// Judge the members this instantiation stores, rather than the generic binder.
	concrete := lowering.concrete(proven)
	members := []*checker.Type{concrete}
	if concrete.Flags()&checker.TypeFlagsUnion != 0 {
		members = concrete.Types()
	}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsUndefined != 0 {
			continue
		}
		memberType, isKnown := lowering.representation(member)
		if !isKnown || (memberType != ir.Number && memberType != ir.Boolean && memberType != ir.String) {
			return false
		}
	}
	return true
}
