package lower

import (
	"errors"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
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
		// A Buffer is a Uint8Array natively, as on Node; typedArrayKind stays Buffer-blind (typed_arrays.go).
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
		// A Set is held as a Map whose values aren't used (set.go).
		return ir.Map, true, ""
	case flags&checker.TypeFlagsObject != 0 && lowering.isLibraryType(concrete, "Promise"):
		return ir.Promise, true, ""
	case flags&checker.TypeFlagsObject != 0 && lowering.isLibraryType(concrete, "WeakMap", "WeakSet"):
		// Its own type, never a Map's, so no Map road reaches one (library_weak_collections.go).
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
		// (range_types.go, #hae423v). checkRangeUnionReads reads the IR only once a type was.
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
		declared := proven.Symbol().Members
		for _, property := range lowering.checker.GetPropertiesOfType(proven) {
			if declared[property.Name] != nil && lowering.checker.GetPropertyOfType(base, property.Name) == nil {
				return "an array type with its own member " + property.Name + ", held as neither an array nor an object"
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
		len(symbol.Declarations) == 0 ||
		!load.IsLibrary(ast.GetSourceFileOfNode(symbol.Declarations[0])) {
		return false
	}
	for _, name := range names {
		if symbol.Name == name {
			return true
		}
	}
	return false
}

// includesUndefined is whether a value of type proven may be undefined at run time. A void member of a
// union counts (#7yt238q): B | null | void is B | null | undefined spelled another way, and tsc folds
// void | undefined to void, so the void is the only undefined it shows. Held as one pointer, its null and
// its undefined were the same `NULL`, and x === undefined folded to false. Void alone isn't asked here: a
// value typed exactly void is a discarded result, whose reads H2 refuses (void_reads.go).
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
// decides between ?? and a NotYet (a parameter's default in functions.go, a destructured field's in
// collections.go). includesNull alone reads unknown as holding no null (Compiler's must on #1mw3c4x, and
// again on #smqr4vn).
func (lowering *lowering) mayHoldNull(proven *checker.Type) bool {
	concrete := lowering.concrete(proven)
	return lowering.includesNull(concrete) ||
		concrete.Flags()&(checker.TypeFlagsUnknown|checker.TypeFlagsAny|checker.TypeFlagsInstantiable) != 0
}

// expression lowers a value. What's kept weakly (a Weak<Target> variable, field, element or map value)
// is read here as its target, so no value of a Weak type goes further; keeping one is fit's WeakOf.
func (lowering *lowering) expression(node *ast.Node) (ir.Expression, error) {
	if lowering.firstLinkTraps {
		// A trapped unit's code never lowers (first_link_units.go).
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
	// collection_views.go), judged member by member instead (collectionViewFits).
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
		// made as an object, never as the slot's map (container_fit.go). And so is a real Map, Set or
		// array where a structural object type is held, unless the slot reads it only by members it's
		// served by (shape_fit.go).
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
			// (element_fit.go), literals included, since a union slot doesn't make one as its own.
			if stop := lowering.elementsHeldOtherwise(skipped, contextual); stop != "" {
				return nil, lowering.notYet(skipped, stop)
			}
			// And so is an async promise where an object is held, which has no object layout to be read
			// through (shape_fit.go's promiseWhereObjectGoes).
			if stop := lowering.promiseWhereObjectGoes(skipped, contextual); stop != "" {
				return nil, lowering.notYet(skipped, stop)
			}
			// And so is a range type's value, held as a Union a NodeArray may stand for, where an object or an
			// array is held, which would take the Union as its own kind unasked (range_types.go).
			if stop := lowering.rangeWhereObjectGoes(skipped, value, contextual); stop != "" {
				return nil, lowering.notYet(skipped, stop)
			}
		}
	}
	if valueError != nil || value.Type() != ir.Weak {
		if valueError == nil {
			value = lowering.nullableObjectBoundary(node, value)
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

// sameKeeping reports whether a value of type from, seen as type to, keeps everything inside it the
// same way through both: every field to has, every element, map key and value, and every parameter
// and result of a function, Weak in both or in neither, all the way down. And no rest is hidden from
// the next view anywhere inside it (restHiddenWithin).
func (lowering *lowering) sameKeeping(from *checker.Type, to *checker.Type, visited map[[2]*checker.Type]bool) bool {
	return lowering.sameKeepingWalk(from, to, visited) &&
		!lowering.restHiddenWithin(from, to, false, map[restHiddenPair]bool{})
}

// sameKeepingWalk is sameKeeping's walk of what each side keeps weakly or strongly, and of each
// function's slots by representation.
func (lowering *lowering) sameKeepingWalk(
	from *checker.Type,
	to *checker.Type,
	visited map[[2]*checker.Type]bool,
) bool {
	return lowering.sameKeepingWalkMode(from, to, visited, false, nil, false, false)
}

// keepingNesting is what a keeping walk carries across its modes. from and to bound growth: a generic
// that instantiates itself deeper is a new type at every level. open bounds repetition: an ordinary
// union block starts a fresh visited, so a lap that comes back to the same storage pair through a
// callable slot (a field or member whose parameter holds its own union) is seen only here (#ttq1599).
type keepingNesting struct {
	from, to typeNesting
	open     map[keepingPair]bool
}

// keepingPair is one storage comparison open on the walk's path.
type keepingPair struct {
	from, to       *checker.Type
	singleCallable bool
}

// Mutates: visited is the walk's set of pairs met, shared with every call the walk makes, so a lap back to a pair
// answers same.
func (lowering *lowering) sameKeepingWalkMode(
	from, to *checker.Type,
	visited map[[2]*checker.Type]bool,
	weakOnly bool,
	nesting *keepingNesting,
	insideSlot, singleCallable bool,
) bool {
	if from == to {
		return true
	}
	// A union holding a Buffer as itself is judged whole, before the union block below splits it into
	// members the storage walk doesn't judge as Buffers: { readonly x: string | Buffer } seen as
	// { readonly x: unknown } handed the Buffer out as an unknown, whose String panics natively where
	// Node decodes it. valueSlotKeeps judges the same pair at the top (nodeBufferUnionSeenAs).
	if lowering.nodeBufferUnionSeenAs(from, to) {
		lowering.keptBufferUnionView = true
		return false
	}
	members := func(subjectType *checker.Type) ([]*checker.Type, int) {
		parts := []*checker.Type{subjectType}
		if subjectType.Flags()&checker.TypeFlagsUnion != 0 {
			parts = subjectType.Types()
		}
		present := 0
		for _, part := range parts {
			if part.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) == 0 {
				present++
			}
		}
		return parts, present
	}
	fromMembers, fromCount := members(from)
	toMembers, toCount := members(to)
	// Compare unions before present erases them, including unions reached through slots.
	// Callable slot comparisons apply to the one-callable-member case below.
	if fromCount > 1 || toCount > 1 {
		if toCount <= 1 && lowering.present(to) == nil {
			// An unreadable side answers same until #77r8j7m: the flat inversion stopped brands, generics and never
			// (measured Nov 16).
			return true
		}
		// A value written into a Weak slot may create a Weak. Below that value's
		// boundary, a view must preserve each stored member's own keeping.
		if insideSlot {
			weakMembers := func(members []*checker.Type) (map[*checker.Type]bool, map[*checker.Type]bool) {
				weak, strong := map[*checker.Type]bool{}, map[*checker.Type]bool{}
				for _, member := range members {
					if target := lowering.weakTarget(member); target != nil {
						weak[target] = true
					} else {
						strong[member] = true
					}
				}
				return weak, strong
			}
			fromWeak, fromStrong := weakMembers(fromMembers)
			toWeak, toStrong := weakMembers(toMembers)
			for target := range fromWeak {
				if !toWeak[target] || toStrong[target] {
					return false
				}
			}
			for target := range toWeak {
				if !fromWeak[target] || fromStrong[target] {
					return false
				}
			}
		}
		// Visited is fresh per ordinary union block; nesting is shared across modes so the bound holds through callable
		// fields.
		unionVisited, unionNesting := visited, nesting
		if !weakOnly {
			unionVisited = map[[2]*checker.Type]bool{}
			if unionNesting == nil {
				unionNesting = &keepingNesting{}
			}
		}
		pair := [2]*checker.Type{from, to}
		// Coinductive same: any false on the cycle fails the whole walk; see TestUnionKeepingRepeatingLapFinishes.
		if unionVisited[pair] {
			return true
		}
		unionVisited[pair] = true
		callableCount := func(members []*checker.Type) int {
			count := 0
			for _, member := range members {
				if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) == 0 &&
					lowering.keepingCallable(member) {
					count++
				}
			}
			return count
		}
		singleCallable := callableCount(fromMembers) == 1 && callableCount(toMembers) == 1
		for _, member := range fromMembers {
			for _, target := range toMembers {
				const nullish = checker.TypeFlagsUndefined | checker.TypeFlagsNull
				// Nullish members store nothing, and the union tag says which member is live.
				if (member.Flags()&nullish != 0) != (target.Flags()&nullish != 0) {
					continue
				}
				if !lowering.sameKeepingWalkMode(
					member,
					target,
					unionVisited,
					true,
					unionNesting,
					insideSlot,
					singleCallable,
				) {
					return false
				}
			}
		}
		return true
	}
	presentFrom, presentTo := lowering.present(from), lowering.present(to)
	// An unreadable side answers same until #77r8j7m: the flat inversion stopped brands, generics and never (measured
	// Nov 16). Coinductive same: any false on the cycle fails the whole walk; see TestUnionKeepingRepeatingLapFinishes.
	if presentFrom == nil ||
		presentTo == nil ||
		presentFrom == presentTo ||
		visited[[2]*checker.Type{presentFrom, presentTo}] {
		return true
	}
	visited[[2]*checker.Type{presentFrom, presentTo}] = true
	if weakOnly {
		return lowering.sameKeepingStorage(presentFrom, presentTo, visited, nesting, singleCallable)
	}
	if fromKind, toKind := lowering.typedArrayKind(
		presentFrom,
	), lowering.typedArrayKind(presentTo); fromKind != 0 || toKind != 0 {
		return fromKind != 0 && fromKind == toKind
	}
	if !lowering.nodeBufferView(presentFrom, presentTo) {
		return false
	}
	if fromElement, toElement := lowering.recordElement(presentFrom), lowering.recordElement(
		presentTo,
	); fromElement != nil && toElement != nil {
		return lowering.sameKeepingWalkMode(fromElement, toElement, visited, false, nesting, true, false)
	}
	same := func(inside, viewed *checker.Type) bool {
		fromKept, _ := lowering.kept(inside)
		toKept, _ := lowering.kept(viewed)
		return (fromKept == ir.Weak) == (toKept == ir.Weak) &&
			lowering.sameKeepingWalkMode(inside, viewed, visited, false, nesting, true, false)
	}
	// Checked before the switch, so the property loop below still runs for these pairs.
	if !lowering.sameLibraryTargetArguments(presentFrom, presentTo, same) {
		return false
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(presentFrom, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(presentTo, checker.SignatureKindCall)
	switch {
	case len(fromSignatures) > 0 && len(toSignatures) > 0:
		sameCallable := func(inside, viewed *checker.Type) bool {
			return lowering.callableKeeping(inside, viewed, toSignatures[0], visited, nesting)
		}
		fromParameters, toParameters := fromSignatures[0].Parameters(), toSignatures[0].Parameters()
		if lowering.censusNeverRestSignature(toSignatures[0]) {
			toParameters = nil
		}
		for index := 0; index < len(fromParameters) && index < len(toParameters); index++ {
			if !sameCallable(
				lowering.checker.GetTypeOfSymbol(fromParameters[index]),
				lowering.checker.GetTypeOfSymbol(toParameters[index]),
			) {
				return false
			}
		}
		// A rest parameter collects every argument at and past its position into its array, each copied
		// from the caller's own slot with no conversion to the element's representation (ClosureArgumentLayout,
		// copyRest). So the rest's element is judged against each view parameter it collects, and against
		// a view rest's element, as a fixed parameter is: (...items: (string | number)[]) seen as
		// (a: string, b: number) packed b's raw double where a boxed union goes, and clang refused the C
		// (#2t3h708). Converting each element at the call is #8q1pjsp.
		if _, _, _, differs := lowering.restCollectedOtherwise(
			fromSignatures[0],
			toSignatures[0],
			sameCallable,
		); differs {
			return false
		}
		return sameCallable(
			lowering.checker.GetReturnTypeOfSignature(fromSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(toSignatures[0]),
		)
	case presentFrom.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		presentTo.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		(lowering.isArrayType(presentFrom) ||
			checker.IsTupleType(presentFrom) ||
			lowering.isLibraryType(presentFrom, "Map", "ReadonlyMap", "Set", "ReadonlySet")):
		fromArguments, toArguments := lowering.typeArguments(presentFrom), lowering.typeArguments(presentTo)
		for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
			if !same(fromArguments[index], toArguments[index]) {
				return false
			}
		}
	default:
		for _, viewed := range lowering.checker.GetPropertiesOfType(presentTo) {
			if viewed.Flags&ast.SymbolFlagsMethod != 0 {
				if inside := lowering.checker.GetPropertyOfType(presentFrom, viewed.Name); inside != nil &&
					!lowering.sameWeakMethodSlots(
						lowering.checker.GetTypeOfSymbol(inside),
						lowering.checker.GetTypeOfSymbol(viewed),
					) {
					return false
				}
				continue
			}
			if inside := lowering.checker.GetPropertyOfType(
				presentFrom,
				viewed.Name,
			); inside != nil &&
				!same(lowering.checker.GetTypeOfSymbol(inside), lowering.checker.GetTypeOfSymbol(viewed)) {
				return false
			}
		}
	}
	return true
}

// sameKeepingStorage compares stored slots, including source methods facing view properties; only view methods stay
// skipped.
// Mutates: nesting is the walk's bound, shared with every call the walk makes, whose open pairs this marks going in
// and deletes coming out.
func (lowering *lowering) sameKeepingStorage(
	from, to *checker.Type,
	visited map[[2]*checker.Type]bool,
	nesting *keepingNesting,
	singleCallable bool,
) bool {
	// A pair already open on this path answers same for now: the walk is a conjunction, so any
	// difference on the cycle fails the whole walk, and this provisional same is never the answer
	// reported (TestUnionKeepingRepeatingLapFinishes). Without it, a repeating lap's types never grow, so the nesting
	// bound never stops it.
	pair := keepingPair{from: from, to: to, singleCallable: singleCallable}
	if nesting.open[pair] {
		return true
	}
	if nesting.open == nil {
		nesting.open = map[keepingPair]bool{}
	}
	nesting.open[pair] = true
	defer delete(nesting.open, pair)
	// Typed arrays and Buffers aren't judged here: under all pairs a typed array meets every other
	// member as a non-twin (Uint8Array beside Box, or beside Uint16Array), so a kind check stops
	// legitimate writes (TestNarrowedUnionTypedArrayTag's write, measured Nov 16). Their twin rule is
	// its own task (#r496zrk, row 14); ordinary mode keeps its top-level checks.
	// Closure slots have no type descriptor, so callable twins must agree on parameter and result representation
	// (#svbn0aj, a1).
	sameCallablePair := func(inside, viewed *checker.Type) bool {
		if !lowering.keepingCallable(inside) || !lowering.keepingCallable(viewed) {
			// One callable side skips only signatures: storage falls through to its index/property comparison below.
			return lowering.sameKeepingWalkMode(inside, viewed, visited, true, nesting, true, false)
		}
		presentInside, presentViewed := lowering.present(inside), lowering.present(viewed)
		fromSignatures := lowering.checker.GetSignaturesOfType(presentInside, checker.SignatureKindCall)
		toSignatures := lowering.checker.GetSignaturesOfType(presentViewed, checker.SignatureKindCall)
		if len(fromSignatures) != 1 || len(toSignatures) != 1 ||
			len(lowering.checker.GetSignaturesOfType(presentInside, checker.SignatureKindConstruct)) != 0 ||
			len(lowering.checker.GetSignaturesOfType(presentViewed, checker.SignatureKindConstruct)) != 0 ||
			len(fromSignatures[0].TypeParameters()) != 0 || len(toSignatures[0].TypeParameters()) != 0 {
			return false
		}
		sameCallable := func(inside, viewed *checker.Type) bool {
			return lowering.callableKeeping(inside, viewed, toSignatures[0], visited, nesting)
		}
		fromThis, toThis := fromSignatures[0].ThisParameter(), toSignatures[0].ThisParameter()
		if (fromThis == nil) != (toThis == nil) {
			return false
		}
		if fromThis != nil &&
			!sameCallable(lowering.checker.GetTypeOfSymbol(fromThis), lowering.checker.GetTypeOfSymbol(toThis)) {
			return false
		}
		fromParameters, toParameters := fromSignatures[0].Parameters(), toSignatures[0].Parameters()
		if lowering.censusNeverRestSignature(toSignatures[0]) {
			toParameters = nil
		}
		// The callee never reads view parameters past its own; restCollectedOtherwise judges a rest.
		for index := 0; index < len(fromParameters) && index < len(toParameters); index++ {
			if !sameCallable(
				lowering.checker.GetTypeOfSymbol(fromParameters[index]),
				lowering.checker.GetTypeOfSymbol(toParameters[index]),
			) {
				return false
			}
		}
		if _, _, _, differs := lowering.restCollectedOtherwise(
			fromSignatures[0],
			toSignatures[0],
			sameCallable,
		); differs {
			return false
		}
		return sameCallable(
			lowering.checker.GetReturnTypeOfSignature(fromSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(toSignatures[0]),
		)
	}
	// Every storage frame enters the bound first, callable ones included: a function member whose
	// parameter holds its own union comes back here through callableKeeping's ordinary walk, whose
	// union block starts a fresh visited, so the bound is all that stops that lap (#ttq1599).
	ok, leave := nesting.from.enter(from)
	defer leave()
	if !ok {
		return false
	}
	ok, leave = nesting.to.enter(to)
	defer leave()
	if !ok {
		return false
	}
	if lowering.keepingCallable(from) && lowering.keepingCallable(to) {
		if singleCallable {
			return sameCallablePair(from, to)
		}
		// Multiple callable members use the callable contract's combined signature, pinned by
		// TestCallableContractP18, TestCallableContractReceiverEvaluatedOnce, TestCallableContractWideProducer
		// and TestCallableContractSpreadRefused; deleting a pin or loosening its contract owes this skip a review.
		// Narrowing to one member stops (TestUnionKeepingSeveralCallableGuardStop, the r6 guard probe);
		// lifting that stop must add row 6's comparison in the same head (#q6wf1bp).
		return true
	}
	// With only one callable side, compare its own properties too. This rests on row 13's reason:
	// optional_widening.go refuses a view property its structural source lacks (Language's w01, #q6wf1bp).
	// If that reason changes, this fall-through must change with it.
	same := func(inside, viewed *checker.Type) bool {
		if lowering.keepingCallable(inside) || lowering.keepingCallable(viewed) {
			return sameCallablePair(inside, viewed)
		}
		fromWeak, fromKnown := lowering.keepsWeak(inside)
		toWeak, toKnown := lowering.keepsWeak(viewed)
		return fromKnown &&
			toKnown &&
			fromWeak == toWeak &&
			lowering.sameKeepingWalkMode(inside, viewed, visited, true, nesting, true, false)
	}
	if from.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		to.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		(lowering.isArrayType(from) ||
			checker.IsTupleType(from) ||
			lowering.isLibraryType(from, "Map", "ReadonlyMap", "Set", "ReadonlySet")) {
		fromArguments, toArguments := lowering.typeArguments(from), lowering.typeArguments(to)
		if checker.IsTupleType(from) && lowering.isArrayType(to) && len(toArguments) == 1 {
			for _, element := range fromArguments {
				if !same(element, toArguments[0]) {
					return false
				}
			}
		} else {
			// Unequal tuple lengths are non-twins in all pairs; fixed longer views are unassignable, and optional extra
			// elements rest on row 13's missing-property rule.
			for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
				if !same(fromArguments[index], toArguments[index]) {
					return false
				}
			}
		}
	}
	if !lowering.sameLibraryTargetArguments(from, to, same) {
		return false
	}
	fromIndexes, toIndexes := lowering.checker.GetIndexInfosOfType(from), lowering.checker.GetIndexInfosOfType(to)
	if len(fromIndexes) == 0 && len(toIndexes) != 0 {
		for _, inside := range lowering.checker.GetPropertiesOfType(from) {
			if inside.Flags&ast.SymbolFlagsMethod != 0 {
				continue
			}
			for _, viewed := range toIndexes {
				if !same(lowering.checker.GetTypeOfSymbol(inside), viewed.ValueType()) {
					return false
				}
			}
		}
	}
	for _, inside := range fromIndexes {
		for _, viewed := range toIndexes {
			if !same(inside.ValueType(), viewed.ValueType()) {
				return false
			}
		}
	}
	for _, viewed := range lowering.checker.GetPropertiesOfType(to) {
		inside := lowering.checker.GetPropertyOfType(from, viewed.Name)
		// The one skip left in storage mode: a view method over a source method isn't compared.
		// Comparing it through sameCallablePair stopped every async program (Promise<T> seen as
		// T | PromiseLike<T>, through then's generic signature) and arrays seen through unions, measured
		// Nov 16. A method holds no slot; what it reads lives in its declaring type's arguments, which
		// sameLibraryTargetArguments compares above for one library target, and Promise seen as
		// PromiseLike keeps the member-typed-any stop that function names (#3h04df3). A view method over a
		// source property is a stored closure called through its own slots, so it's compared like any
		// callable field (Held's read: (x: Weakly) => string seen as read(x: Strong)).
		if viewed.Flags&ast.SymbolFlagsMethod != 0 && (inside == nil || inside.Flags&ast.SymbolFlagsMethod != 0) {
			continue
		}
		// A missing source property is never read through this view: optional_widening.go refuses
		// such a structural widening first (Language's w01, #q6wf1bp); keep that rule and this skip together.
		if inside != nil && !same(lowering.checker.GetTypeOfSymbol(inside), lowering.checker.GetTypeOfSymbol(viewed)) {
			return false
		}
	}
	return true
}

// sameLibraryTargetArguments compares the type arguments of two references to one library-declared
// target. A library method holds no slot, but its declaring type's arguments describe what the value
// holds, and the method skips never compare them: Promise<Strong> seen as Promise<Weakly> lowered and
// read a strong payload as weak, with or without a union around it (#3h04df3, Language's b00 to b07).
// The same-target guard keeps non-twin pairs out, since storage mode pairs every member with every
// member. A target with any program declaration is left alone: that leans on a program augmenting a
// library interface being refused as a global augmentation today (t8 on #3h04df3), so read this again
// if that refusal lifts. Promise seen as PromiseLike is two targets and isn't judged here: t1 and t7 keep the
// member-typed-any stop on then, pinned by TestUnionKeepingPromiseLikeMemberAnyStop. Arrays, tuples,
// Map and Set are left to the walks' own reference comparisons. same is the calling walk's comparison.
func (lowering *lowering) sameLibraryTargetArguments(
	from, to *checker.Type,
	same func(inside, viewed *checker.Type) bool,
) bool {
	if from.ObjectFlags()&checker.ObjectFlagsReference == 0 ||
		to.ObjectFlags()&checker.ObjectFlagsReference == 0 ||
		from.Target() == nil ||
		from.Target() != to.Target() {
		return true
	}
	if lowering.isArrayType(from) ||
		checker.IsTupleType(from) ||
		lowering.isLibraryType(from, "Map", "ReadonlyMap", "Set", "ReadonlySet") {
		return true
	}
	symbol := from.Target().Symbol()
	if symbol == nil || len(symbol.Declarations) == 0 {
		return true
	}
	for _, declaration := range symbol.Declarations {
		if !load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
			return true
		}
	}
	fromArguments, toArguments := lowering.typeArguments(from), lowering.typeArguments(to)
	for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
		if !same(fromArguments[index], toArguments[index]) {
			return false
		}
	}
	return true
}

func (lowering *lowering) keepingCallable(proven *checker.Type) bool {
	present := lowering.present(proven)
	return present != nil && (len(lowering.checker.GetSignaturesOfType(present, checker.SignatureKindCall)) > 0 ||
		len(lowering.checker.GetSignaturesOfType(present, checker.SignatureKindConstruct)) > 0)
}

// callableKeeping is the slot comparison shared by the callable walk and its rest diagnostic.
func (lowering *lowering) callableKeeping(
	inside, viewed *checker.Type,
	signature *checker.Signature,
	visited map[[2]*checker.Type]bool,
	nesting *keepingNesting,
) bool {
	fromKept, _ := lowering.kept(inside)
	toKept, _ := lowering.kept(viewed)
	// A closure's slots have no dynamic type descriptor. Boxed unions and unboxed scalars
	// need an adapter; references share the union pointer `ABI`. Intrinsic callback adapters
	// instead call the source signature, not the library's wider view.
	if declaration := signature.Declaration(); declaration == nil ||
		!load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
		if fromKept == ir.Union && !toKept.IsReference() || toKept == ir.Union && !fromKept.IsReference() {
			return false
		}
	}
	return (fromKept == ir.Weak) == (toKept == ir.Weak) &&
		lowering.sameKeepingWalkMode(inside, viewed, visited, false, nesting, true, false)
}

// restCollectedOtherwise keeps the rest loop's bounds and comparisons in one place.
func (lowering *lowering) restCollectedOtherwise(
	from, to *checker.Signature,
	sameCallable func(*checker.Type, *checker.Type) bool,
) (element, parameter *checker.Type, position int, ok bool) {
	fromParameters, toParameters := from.Parameters(), to.Parameters()
	if len(toParameters) == 0 || !from.HasRestParameter() || lowering.censusNeverRestSignature(to) {
		return nil, nil, 0, false
	}
	rest := len(fromParameters) - 1
	restType := lowering.checker.GetTypeOfSymbol(fromParameters[rest])
	if !lowering.isArrayType(restType) {
		return nil, nil, 0, false
	}
	collected := len(toParameters)
	if to.HasRestParameter() {
		// A view rest before the function's own hands it that rest's element at every position.
		collected = max(collected, len(fromParameters))
	}
	for position := rest; position < collected; position++ {
		element, parameter := lowering.elementTypeOfArray(restType), lowering.checker.GetTypeAtPosition(to, position)
		if !sameCallable(element, parameter) {
			return element, parameter, position, true
		}
	}
	return nil, nil, 0, false
}

// restElementHeldOtherwise names only a top-level rest mismatch. A nested rest keeps
// the existing wording, and overloaded callable views are not described by one signature.
func (lowering *lowering) restElementHeldOtherwise(
	from, to *checker.Type,
) (element, parameter *checker.Type, position int, ok bool) {
	presentFrom, presentTo := lowering.present(from), lowering.present(to)
	if presentFrom == nil || presentTo == nil {
		return nil, nil, 0, false
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(presentFrom, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(presentTo, checker.SignatureKindCall)
	if len(fromSignatures) != 1 || len(toSignatures) != 1 {
		return nil, nil, 0, false
	}
	visited := map[[2]*checker.Type]bool{{presentFrom, presentTo}: true}
	nesting := &keepingNesting{}
	return lowering.restCollectedOtherwise(fromSignatures[0], toSignatures[0], func(inside, viewed *checker.Type) bool {
		return lowering.callableKeeping(inside, viewed, toSignatures[0], visited, nesting)
	})
}

// callableBoxedSplit names the first slot of a callable seen through one call signature that one side holds
// as a boxed union and the other unboxed, the pair callableKeeping turns down before it weighs Weak: a
// parameter in the walk's order, then the result, judged by the view's declaration as callableKeeping
// judges it. A closure's slots carry no type descriptor, so the two need an adapter nobody has built, and
// the weak sentence named the wrong cause for them (#bjtwhg8, five sites in tsc). slot is "result"
// or "parameter <name>", own and viewed that slot's two types.
func (lowering *lowering) callableBoxedSplit(from, to *checker.Type) (slot string, own, viewed *checker.Type, ok bool) {
	presentFrom, presentTo := lowering.present(from), lowering.present(to)
	if presentFrom == nil || presentTo == nil {
		return "", nil, nil, false
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(presentFrom, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(presentTo, checker.SignatureKindCall)
	if len(fromSignatures) != 1 || len(toSignatures) != 1 {
		return "", nil, nil, false
	}
	if declaration := toSignatures[0].Declaration(); declaration != nil &&
		load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
		return "", nil, nil, false
	}
	split := func(inside, viewed *checker.Type) bool {
		fromKept, _ := lowering.kept(inside)
		toKept, _ := lowering.kept(viewed)
		return fromKept == ir.Union && !toKept.IsReference() || toKept == ir.Union && !fromKept.IsReference()
	}
	fromParameters, toParameters := fromSignatures[0].Parameters(), toSignatures[0].Parameters()
	if lowering.censusNeverRestSignature(toSignatures[0]) {
		toParameters = nil
	}
	for index := 0; index < len(fromParameters) && index < len(toParameters); index++ {
		if inside, seen := lowering.checker.GetTypeOfSymbol(
			fromParameters[index],
		), lowering.checker.GetTypeOfSymbol(toParameters[index]); split(inside, seen) {
			return "parameter " + toParameters[index].Name, inside, seen, true
		}
	}
	if inside, seen := lowering.checker.GetReturnTypeOfSignature(
		fromSignatures[0],
	), lowering.checker.GetReturnTypeOfSignature(toSignatures[0]); split(inside, seen) {
		return "result", inside, seen, true
	}
	return "", nil, nil, false
}

// boxedOrNot says how a callable's slot holds a type, for callableBoxedSplit's words.
func (lowering *lowering) boxedOrNot(proven *checker.Type) string {
	if kept, _ := lowering.kept(proven); kept == ir.Union {
		return lowering.checker.TypeToString(proven) + ", held as a boxed union,"
	}
	return lowering.checker.TypeToString(proven) + ", held unboxed,"
}

// restHiddenByView reports whether a function with a rest parameter, seen as viewed through its
// signature to, would be seen through a view with no rest. Every fixed view can be widened by arity in
// the next view, (a: string) => string seen as (a: string, b: number) => string, and that relation no
// longer shows the rest, while the closure underneath still collects every argument raw (copyRest). So
// the rest is judged only while the type still shows it, and a view that hides it is NotYet: Language's
// h1 to h3 on #2t3h708, where h3's zero-parameter view reached the closure through a mismatched function
// pointer. A library view hides it too (a rest function handed to map's callback), and so does a host
// function's own rest. The one road kept is #995spev's: setTimeout or clearTimeout read as a value into
// its ruled view exactly (nodeTimerView), whose forwarder closure stops past the arguments it forwards
// (ir.HostForwardStop), so a later widening stops loudly. Calling through the callee's own layout is
// #8q1pjsp's lift.
func (lowering *lowering) restHiddenByView(from, to *checker.Signature, viewed *checker.Type) bool {
	if !from.HasRestParameter() || to.HasRestParameter() {
		return false
	}
	// bind's result, (...args: B) => R with B a fixed-length tuple ([] or [third: string]), takes a
	// fixed count: its value is lowering's own bound closure over a target with no rest, since bind of a
	// rest function is refused (function_bind.go), and that target drops what a wider view adds. A
	// program closure whose rest is a tuple stays judged: copyRest would still collect the extra raw.
	if declaration := from.Declaration(); declaration != nil && load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
		if parameters := from.Parameters(); len(parameters) > 0 {
			if rest := lowering.checker.GetTypeOfSymbol(parameters[len(parameters)-1]); checker.IsTupleType(rest) &&
				checker.TupleType_combinedFlags(rest.TargetTupleType())&checker.ElementFlagsVariable == 0 {
				return false
			}
		}
	}
	if declaration := from.Declaration(); declaration != nil &&
		declaration.Name() != nil &&
		load.IsNodeLibrary(ast.GetSourceFileOfNode(declaration)) {
		// By the declaration's own name: setTimeout's symbol also holds its __promisify__ namespace.
		name := map[string]string{
			"setTimeout":   nodeSetTimeoutName,
			"clearTimeout": nodeClearTimeoutName,
		}[declaration.Name().Text()]
		if name != "" && lowering.nodeTimerView(viewed, name) {
			return false
		}
	}
	return true
}

// restAdapters is the closed list of intrinsic adapters a rest function literal may be handed to with
// its rest hidden by the callback's type (Adamic's ruling on #2t3h708, Language's premise): each takes
// the literal at a callback parameter the library itself calls, calls it by the function's own
// signature, packing a rest's tail and freeing it at the call's end, and neither returns nor stores it.
// A name joins only with its own witness of that shape, agreeing with Node natively under the sanitizers
// and the leak check, and on the JavaScript backend. Any callback not on the list is judged by
// restHiddenWithin, so it stays NotYet.
var restAdapters = map[string]string{
	"sort": "an array's sort comparator, closureComparator's adapter, witnessed by comparator_rest/rest_sort.a (#kwns2n5)",
}

// restAdapterCallback reports whether node is a function literal written as the callback argument of a
// call to an adapter on restAdapters: an arrow or a function expression, through parentheses only (never
// a cast, satisfies, a conditional or a binding), as the first argument of a method call on an array
// whose resolved signature the library declares. Such a literal has never been seen through any type
// but the library's parameter, and only the adapter calls it.
func (lowering *lowering) restAdapterCallback(node *ast.Node) bool {
	literal := ast.SkipParentheses(node)
	if literal.Kind != ast.KindArrowFunction && literal.Kind != ast.KindFunctionExpression {
		return false
	}
	argument := literal
	for argument.Parent != nil && argument.Parent.Kind == ast.KindParenthesizedExpression {
		argument = argument.Parent
	}
	call := argument.Parent
	if call == nil || call.Kind != ast.KindCallExpression {
		return false
	}
	arguments := call.AsCallExpression().Arguments
	if arguments == nil || len(arguments.Nodes) == 0 || arguments.Nodes[0] != argument {
		return false
	}
	callee := ast.SkipParentheses(call.AsCallExpression().Expression)
	if callee.Kind != ast.KindPropertyAccessExpression || callee.AsPropertyAccessExpression().QuestionDotToken != nil {
		return false
	}
	if _, listed := restAdapters[callee.Name().Text()]; !listed {
		return false
	}
	signature := lowering.checker.GetResolvedSignature(call)
	return lowering.isArrayType(
		lowering.checker.GetNonNullableType(
			lowering.checker.GetTypeAtLocation(callee.AsPropertyAccessExpression().Expression),
		),
	) && signature != nil && librarySignature(signature)
}

// restHiddenPair is a pair restHiddenWithin has judged, at its polarity.
type restHiddenPair struct {
	from, to *checker.Type
	flipped  bool
}

// restHiddenWithin reports whether a value of type from, seen as type to, hides a rest from the next
// view anywhere inside it: a function at the top, a field or method, an element, map key or value, a
// result, or a parameter. A parameter carries its value the other way, so there the view's side is the
// value's (flipped): setTimeout's own callback `(...args) => void` seen as `(label?: unknown) => void`
// takes the program's fixed callback, which is safe, while a source taking `(a: string) => void` seen
// as taking `(...items: string[]) => void` would call a rest closure through a fixed type. Every pair
// of call signatures is judged, overloads included. Only a method the library declares on both sides
// is passed over, its member read off its own object, which the runtime dispatches by name.
// Mutates: visited is the walk's set of pairs judged, shared with every call the walk makes, so each pair is judged
// once.
func (lowering *lowering) restHiddenWithin(from, to *checker.Type, flipped bool, visited map[restHiddenPair]bool) bool {
	if from == nil || to == nil || from == to || visited[restHiddenPair{from, to, flipped}] {
		return false
	}
	visited[restHiddenPair{from, to, flipped}] = true
	// A union or an intersection on either side is judged member by member, undefined and null aside,
	// before present (which answers nil for a union of two values): a value seen as
	// ((a: string) => string) | ((a: number) => number) has no call signature of the whole, but a later
	// view or narrowing reaches each member (Language's e3 on #2t3h708).
	for _, side := range []*checker.Type{from, to} {
		if side.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) == 0 {
			continue
		}
		for _, member := range side.Types() {
			if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0 {
				continue
			}
			if side == from && lowering.restHiddenWithin(member, to, flipped, visited) ||
				side == to && lowering.restHiddenWithin(from, member, flipped, visited) {
				return true
			}
		}
		return false
	}
	presentFrom, presentTo := lowering.present(from), lowering.present(to)
	if presentFrom == nil || presentTo == nil || presentFrom == presentTo {
		return false
	}
	if fromElement, toElement := lowering.recordElement(presentFrom), lowering.recordElement(
		presentTo,
	); fromElement != nil && toElement != nil {
		return lowering.restHiddenWithin(fromElement, toElement, flipped, visited)
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(presentFrom, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(presentTo, checker.SignatureKindCall)
	switch {
	case len(fromSignatures) > 0 && len(toSignatures) > 0:
		for _, source := range fromSignatures {
			for _, view := range toSignatures {
				if flipped && lowering.restHiddenByView(view, source, presentFrom) ||
					!flipped && lowering.restHiddenByView(source, view, presentTo) {
					return true
				}
				sourceParameters, viewParameters := source.Parameters(), view.Parameters()
				for index := 0; index < len(sourceParameters) && index < len(viewParameters); index++ {
					if lowering.restHiddenWithin(
						lowering.checker.GetTypeOfSymbol(sourceParameters[index]),
						lowering.checker.GetTypeOfSymbol(viewParameters[index]),
						!flipped,
						visited,
					) {
						return true
					}
				}
				if lowering.restHiddenWithin(
					lowering.checker.GetReturnTypeOfSignature(source),
					lowering.checker.GetReturnTypeOfSignature(view),
					flipped,
					visited,
				) {
					return true
				}
			}
		}
	case presentFrom.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		presentTo.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		(lowering.isArrayType(presentFrom) ||
			checker.IsTupleType(presentFrom) ||
			lowering.isLibraryType(presentFrom, "Map", "ReadonlyMap", "Set", "ReadonlySet")):
		fromArguments, toArguments := lowering.typeArguments(presentFrom), lowering.typeArguments(presentTo)
		for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
			if lowering.restHiddenWithin(fromArguments[index], toArguments[index], flipped, visited) {
				return true
			}
		}
	default:
		for _, viewed := range lowering.checker.GetPropertiesOfType(presentTo) {
			inside := lowering.checker.GetPropertyOfType(presentFrom, viewed.Name)
			if inside == nil || libraryDeclaredMethod(inside) && libraryDeclaredMethod(viewed) {
				// A method the library declares on both sides is its member read off its own object (an
				// array's splice overloads against a tuple's), which the runtime dispatches by name. A
				// function value is never let through this way, whatever types it was seen through.
				continue
			}
			if lowering.restHiddenWithin(
				lowering.checker.GetTypeOfSymbol(inside),
				lowering.checker.GetTypeOfSymbol(viewed),
				flipped,
				visited,
			) {
				return true
			}
		}
	}
	return false
}

// libraryDeclaredMethod reports whether a property is a method every declaration of which is in TypeScript's
// bundled library.
func libraryDeclaredMethod(property *ast.Symbol) bool {
	if property.Flags&ast.SymbolFlagsMethod == 0 || len(property.Declarations) == 0 {
		return false
	}
	for _, declaration := range property.Declarations {
		if !load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
			return false
		}
	}
	return true
}

// tupleSeenAsArray finds, in a value of type from seen as type to, the first tuple seen as an array:
// at the top, or as an element, field, map key or value, parameter or result, all the way down as
// sameKeeping walks. It returns the tuple's type and the array's, or nils.
// Mutates: visited is the walk's set of pairs met, shared with every call the walk makes, so each pair is met once.
func (lowering *lowering) tupleSeenAsArray(
	from *checker.Type,
	to *checker.Type,
	visited map[[2]*checker.Type]bool,
) (*checker.Type, *checker.Type) {
	presentFrom, presentTo := lowering.present(from), lowering.present(to)
	if presentFrom == nil ||
		presentTo == nil ||
		presentFrom == presentTo ||
		visited[[2]*checker.Type{presentFrom, presentTo}] {
		return nil, nil
	}
	visited[[2]*checker.Type{presentFrom, presentTo}] = true
	if checker.IsTupleType(presentFrom) && !checker.IsTupleType(presentTo) {
		return presentFrom, presentTo
	}
	fromSignatures := lowering.checker.GetSignaturesOfType(presentFrom, checker.SignatureKindCall)
	toSignatures := lowering.checker.GetSignaturesOfType(presentTo, checker.SignatureKindCall)
	switch {
	case len(fromSignatures) > 0 && len(toSignatures) > 0:
		// A function is handed the other's arguments, and its results are seen as the other's.
		fromParameters, toParameters := fromSignatures[0].Parameters(), toSignatures[0].Parameters()
		if lowering.censusNeverRestSignature(toSignatures[0]) {
			toParameters = nil
		}
		for index := 0; index < len(fromParameters) && index < len(toParameters); index++ {
			if tuple, array := lowering.tupleSeenAsArray(
				lowering.checker.GetTypeOfSymbol(toParameters[index]),
				lowering.checker.GetTypeOfSymbol(fromParameters[index]),
				visited,
			); tuple != nil {
				return tuple, array
			}
		}
		return lowering.tupleSeenAsArray(
			lowering.checker.GetReturnTypeOfSignature(fromSignatures[0]),
			lowering.checker.GetReturnTypeOfSignature(toSignatures[0]),
			visited,
		)
	case presentFrom.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		presentTo.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
		(lowering.isArrayType(presentFrom) ||
			checker.IsTupleType(presentFrom) ||
			lowering.isLibraryType(presentFrom, "Map", "ReadonlyMap", "Set", "ReadonlySet")):
		fromArguments, toArguments := lowering.typeArguments(presentFrom), lowering.typeArguments(presentTo)
		if checker.IsTupleType(presentFrom) && lowering.isArrayType(presentTo) {
			return presentFrom, presentTo
		}
		for index := 0; index < len(fromArguments) && index < len(toArguments); index++ {
			if tuple, array := lowering.tupleSeenAsArray(
				fromArguments[index],
				toArguments[index],
				visited,
			); tuple != nil {
				return tuple, array
			}
		}
	default:
		for _, viewed := range lowering.checker.GetPropertiesOfType(presentTo) {
			if viewed.Flags&ast.SymbolFlagsMethod != 0 {
				continue
			}
			if inside := lowering.checker.GetPropertyOfType(presentFrom, viewed.Name); inside != nil {
				if tuple, array := lowering.tupleSeenAsArray(
					lowering.checker.GetTypeOfSymbol(inside),
					lowering.checker.GetTypeOfSymbol(viewed),
					visited,
				); tuple != nil {
					return tuple, array
				}
			}
		}
	}
	return nil, nil
}

// present is a type without undefined, and a Weak's narrowing without its brand: the one object,
// array, map or function type it is, or nil when it's none or several.
func (lowering *lowering) present(proven *checker.Type) *checker.Type {
	defined := proven
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		var only *checker.Type
		for _, member := range proven.Types() {
			if member.Flags()&(checker.TypeFlagsUndefined|checker.TypeFlagsNull) != 0 {
				continue
			}
			if only != nil {
				return nil
			}
			only = member
		}
		if only == nil {
			return nil
		}
		defined = only
	}
	if target := lowering.weakTarget(defined); target != nil {
		defined = target
	}
	if defined.Flags()&checker.TypeFlagsObject == 0 {
		return nil
	}
	return defined
}

// keepsWeak reads retention from Weak brands without representation's checker relations.
func (lowering *lowering) keepsWeak(proven *checker.Type) (weak, known bool) {
	if proven == nil {
		return false, false
	}
	if lowering.weakTarget(proven) != nil {
		return true, true
	}
	concrete := lowering.concrete(proven)
	// concrete preserves nil input and can substitute a nil target from an incomplete mapper.
	if concrete == nil {
		return false, false
	}
	if concrete.Flags()&checker.TypeFlagsTypeParameter != 0 {
		return lowering.substitution[concrete] == ir.Weak, true
	}
	if concrete.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range concrete.Types() {
			if lowering.weakTarget(member) != nil {
				return true, true
			}
		}
	}
	return false, true
}

// kept is how an element or a map's value of a type is kept: as its representation, except that one
// narrowed from a Weak (Node & WeakBrand, as filter(x => x !== undefined) or every leaves an array of
// Weak<Node>) is still a Weak, a handle, since that's what the array holds.
func (lowering *lowering) kept(proven *checker.Type) (ir.Type, bool) {
	if lowering.weakTarget(proven) != nil {
		return ir.Weak, true
	}
	return lowering.representation(proven)
}

// typeArguments is a generic type's arguments, Map<K, V>'s K and V, through a Weak's narrowing
// (Map<K, V> & WeakBrand), or nil for a type that has none.
func (lowering *lowering) typeArguments(proven *checker.Type) []*checker.Type {
	generic := proven
	if target := lowering.weakTarget(proven); target != nil {
		generic = target
	}
	if generic.Flags()&checker.TypeFlagsObject == 0 || generic.ObjectFlags()&checker.ObjectFlagsReference == 0 {
		return nil
	}
	return lowering.checker.GetTypeArguments(generic)
}

// weakTarget is the Target of Target & WeakBrand, the present half of a Weak<Target>, or nil for
// any other type.
func (lowering *lowering) weakTarget(proven *checker.Type) *checker.Type {
	if proven.Flags()&checker.TypeFlagsIntersection == 0 {
		return nil
	}
	var target *checker.Type
	branded := false
	for _, member := range proven.Types() {
		if symbol := member.Symbol(); symbol != nil &&
			symbol.Name == "WeakBrand" &&
			len(symbol.Declarations) > 0 &&
			load.IsPrelude(ast.GetSourceFileOfNode(symbol.Declarations[0])) {
			branded = true
		} else if target == nil {
			target = member
		} else {
			return nil
		}
	}
	if !branded {
		return nil
	}
	return target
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
	// A relation rule 3300 let cross as a checked view (rulings.md:72) is viewed here, every time node is
	// lowered, where a cast's structural view sits relative to programAllocation and graphAllocation.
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
	// An optional chain longer than one step runs its steps under one guard (optional_chain.go), which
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
	// which holds no value (dispatch_lower.go).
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
			// Error.captureStackTrace is read as its identity marker (never_rest_marker.go), before a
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
		// checked closure (predicate_parameter_value.go, #jqf1drp).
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

// fit makes a value fit where a value of type to goes: a number or a boolean, or undefined, where
// number | undefined or boolean | undefined goes, since that is two words and they are one. It also
// unwraps a maybe value the checker narrowed to its present type. Anything else is left as it is.
func fit(value ir.Expression, to ir.Type) ir.Expression {
	if discarded, ok := value.(ir.Void); ok && (to.IsMaybe() || to.IsReference()) {
		discarded.Of = to
		return discarded
	}
	if to == ir.Weak && value != nil && value.Type() != ir.Weak {
		return ir.WeakOf{Value: value}
	}
	if to == ir.Union && value != nil && value.Type() != ir.Union {
		return ir.Box{Value: value}
	}
	if _, isNull := value.(ir.Null); isNull && to.IsReference() && to != ir.Union {
		return ir.Null{Of: to}
	}
	if _, isUndefined := value.(ir.Undefined); isUndefined && to.IsReference() && to != ir.Union {
		// undefined going where a string, an array or a function may be missing is that reference,
		// missing: typed as it, so the C holding it is.
		return ir.Undefined{Of: to}
	}
	if !to.IsMaybe() || value == nil {
		if value != nil && value.Type().IsMaybe() && value.Type().Present() == to {
			return ir.Unwrap{Value: value}
		}
		return value
	}
	if value.Type() == to.Present() {
		return ir.MaybeOf{Value: value, Of: to}
	}
	if _, isUndefined := value.(ir.Undefined); isUndefined {
		return ir.MaybeOf{Of: to}
	}
	return value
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

var arithmetic = map[ast.Kind]ir.Operator{
	ast.KindPlusToken:             ir.Add,
	ast.KindMinusToken:            ir.Subtract,
	ast.KindAsteriskToken:         ir.Multiply,
	ast.KindSlashToken:            ir.Divide,
	ast.KindPercentToken:          ir.Remainder,
	ast.KindAsteriskAsteriskToken: ir.Power,
}

// bitwise are the binary bitwise operators, on two numbers.
var bitwise = map[ast.Kind]ir.Operator{
	ast.KindAmpersandToken:                         ir.BitAnd,
	ast.KindBarToken:                               ir.BitOr,
	ast.KindCaretToken:                             ir.BitXor,
	ast.KindLessThanLessThanToken:                  ir.ShiftLeft,
	ast.KindGreaterThanGreaterThanToken:            ir.ShiftRight,
	ast.KindGreaterThanGreaterThanGreaterThanToken: ir.ShiftRightUnsigned,
}

var comparisons = map[ast.Kind]ir.Operator{
	ast.KindLessThanToken:          ir.Less,
	ast.KindLessThanEqualsToken:    ir.LessOrEqual,
	ast.KindGreaterThanToken:       ir.Greater,
	ast.KindGreaterThanEqualsToken: ir.GreaterOrEqual,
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
				// missing arm runs only if a type was a lie somewhere: it stops there, loud, rather than
				// read as 0 or false. || would keep the left itself, which the result can't hold.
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
					stop := ir.Panic{Message: ir.StringConstant{
						Index: lowering.constant("compiler bug: a left of && proven present was missing"),
					}}
					return ir.Conditional{
						Condition: ir.Truthy{Value: left},
						WhenTrue:  fit(right, of),
						WhenNot:   ir.Effects{Body: []ir.Statement{stop}, Result: unreachable},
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
// addition's default hint, then ToString (#e0cnaa9, rulings.md:200). A union of primitives is itself under
// any hint, so it's written as String writes it. One that may hold an object goes through the program's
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
		return concrete.Flags()&(checker.TypeFlagsIntersection|checker.TypeFlagsNonPrimitive|checker.TypeFlagsUnknown|checker.TypeFlagsAny|checker.TypeFlagsTypeParameter) == 0
	}
	if lowering.isArrayType(concrete) {
		return lowering.concrete(lowering.elementTypeOfArray(concrete)).Flags() == checker.TypeFlagsString
	}
	if len(lowering.checker.GetSignaturesOfType(concrete, checker.SignatureKindCall)) > 0 ||
		len(lowering.checker.GetSignaturesOfType(concrete, checker.SignatureKindConstruct)) > 0 {
		return false
	}
	symbol := lowering.unbranded(concrete).Symbol()
	if symbol == nil || len(symbol.Declarations) == 0 {
		return false
	}
	for _, declaration := range symbol.Declarations {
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

func typeName(valueType ir.Type) string {
	if valueType.IsTypedArray() {
		return typedArrayName(valueType)
	}
	switch valueType {
	case ir.Number:
		return "number"
	case ir.Boolean:
		return "boolean"
	case ir.String:
		return "string"
	case ir.MaybeNumber:
		return "number | undefined"
	case ir.MaybeBoolean:
		return "boolean | undefined"
	case ir.Union:
		return "union of differently held members"
	}
	return "value"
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

// slotless reports whether a value of the type can't yet be held in one word: a field, an element, a
// map's value, a cell, or a function value's argument or result. number | undefined is packed into
// one (a reserved NaN is undefined); boolean | undefined has a tagged byte for object fields
// (censusFieldSlotless) and for a captured local's cell (#fds729j), but remains unsupported in the
// other slot contexts, and a Union has to be boxed on its way in, which stage 0 does only where a
// variable, a parameter, a result or a cell takes one.
func slotless(valueType ir.Type) bool {
	return valueType == ir.MaybeBoolean || valueType == ir.Union
}

// A fitted Union occupies one counted reference. Keep the general slot refusal
// for callers that have not arranged boxing, and optional booleans for Map slots.
func boxedSlot(valueType ir.Type) bool {
	return !slotless(valueType) || valueType == ir.Union
}

// call lowers a call to one of the module's functions, or to a function value.
func (lowering *lowering) call(node *ast.Node) (ir.Expression, error) {
	lowering.inspectorRecordBuiltUse(node)
	lowering.noteOverloadCall(node)
	if overloadCertificateCallError := lowering.overloadCertificateCall(node); overloadCertificateCallError != nil {
		return nil, overloadCertificateCallError
	}
	call := node.AsCallExpression()
	callee := ast.SkipParentheses(call.Expression)
	if function, isNested := lowering.nestedGeneratorCallee(callee); isNested {
		// As a module generator's call below: its consumers lower it before this, and one passed
		// straight into a one-body function's Iterable<T> parameter goes in through IterableOf
		// (#qk8rztp S3a).
		if lowering.iterableArgument(node) {
			return lowering.iterableOfGenerator(node, function)
		}
		return nil, lowering.generatorNotYet(
			node,
			"whose generator is used other than by a for-of over its call or a call as a statement",
		)
	}
	if generatorInPlace(callee) {
		// A generator written in place and called (#qk8rztp S3b): its for-of and its call as a
		// statement lower it before this, and the one-read Iterable<T> parameter takes it here, as a
		// named generator's call. Any other use is a value no slot can hold yet, stopped before its
		// body is lowered.
		if !lowering.iterableArgument(node) {
			return nil, lowering.inPlaceNotYet(node)
		}
		function, inPlaceGeneratorError := lowering.inPlaceGenerator(callee)
		if inPlaceGeneratorError != nil {
			return nil, inPlaceGeneratorError
		}
		return lowering.iterableOfGenerator(node, function)
	}
	if direct := lowering.nestedSibling(callee); direct >= 0 {
		arguments := []ir.Expression{}
		for _, argument := range call.Arguments.Nodes {
			value, expressionError := lowering.expression(argument)
			if expressionError != nil {
				return nil, expressionError
			}
			position := len(arguments)
			if position < len(lowering.result.Functions[direct].Parameters) {
				value = fit(value, lowering.result.Locals[lowering.result.Functions[direct].Parameters[position]].Type)
			}
			arguments = append(arguments, value)
		}
		carrier := ir.Expression(ir.ClosureSelf{})
		if lowering.function.NestedParent != lowering.result.Functions[direct].NestedParent {
			// Anonymous captures have their own layout. Materialize a temporary carrier
			// for the target layout; do not capture a sibling's canonical function value.
			carrier = ir.MakeClosure{Function: direct}
		}
		// A nested overload set is called through its closure, so a narrow overload's result is checked
		// here, as a direct call's is in censusOverloadResult.
		return lowering.overloadResultCheck(node, ir.CallClosure{
			Closure:   carrier,
			Direct:    direct + 1,
			Arguments: arguments,
			Returns:   lowering.result.Functions[direct].Returns,
		})
	}
	qualified := lowering.namespaceMember(callee)
	if declaration, isGeneric := lowering.generics[lowering.symbol(
		callee,
	)]; (ast.IsIdentifier(callee) || qualified) && isGeneric {
		instance, instantiateFunctionError := lowering.instantiateFunction(node, declaration)
		if instantiateFunctionError != nil {
			return nil, instantiateFunctionError
		}
		if lowering.result.Functions[instance].Generator {
			// A generic generator's instance, called anywhere but by a consumer, stops as a
			// non-generic generator's call does below, and goes into an Iterable<T> parameter as
			// one does.
			if lowering.iterableArgument(node) {
				return lowering.iterableOfGenerator(node, instance)
			}
			return nil, lowering.generatorNotYet(
				node,
				"whose generator is used other than by a for-of over its call or a call as a statement",
			)
		}
		if lowering.result.Functions[instance].Closure {
			arguments := []ir.Expression{}
			for position, argument := range call.Arguments.Nodes {
				value, expressionError := lowering.expression(argument)
				if expressionError != nil {
					return nil, expressionError
				}
				if position < len(lowering.result.Functions[instance].Parameters) {
					value = fit(
						value,
						lowering.result.Locals[lowering.result.Functions[instance].Parameters[position]].Type,
					)
				}
				arguments = append(arguments, value)
			}
			value, overloadResultCheckError := lowering.overloadResultCheck(node, ir.CallClosure{
				Closure:   ir.MakeClosure{Function: instance},
				Arguments: arguments,
				Returns:   lowering.result.Functions[instance].Returns,
			})
			if overloadResultCheckError != nil {
				return nil, overloadResultCheckError
			}
			return lowering.namespaceReadyCall(callee, value), nil
		}
		value, callFunctionError := lowering.callFunction(call, instance)
		if callFunctionError == nil {
			value = lowering.namespaceReadyCall(callee, value)
		}
		return value, callFunctionError
	}
	function, isFunction := lowering.functions[lowering.symbol(callee)]
	if (!ast.IsIdentifier(callee) && !qualified) || !isFunction {
		if calleeType, _ := lowering.representation(
			lowering.checker.GetTypeAtLocation(callee),
		); calleeType == ir.Closure {
			return lowering.callClosure(node)
		}
		return nil, lowering.notYet(node, "a call to "+describe(callee))
	}
	if signatureTrapError := lowering.signatureTrap(node, lowering.symbol(callee)); signatureTrapError != nil {
		return nil, signatureTrapError
	}
	if lowering.result.Functions[function].Generator {
		// The two consumers that keep a generator to themselves lower its call before this, and one
		// passed straight into a one-body function's Iterable<T> parameter goes in through
		// IterableOf (#qk8rztp S2c-1); a generator anywhere else is a value no slot can hold yet.
		if lowering.iterableArgument(node) {
			return lowering.iterableOfGenerator(node, function)
		}
		return nil, lowering.generatorNotYet(
			node,
			"whose generator is used other than by a for-of over its call or a call as a statement",
		)
	}
	value, callFunctionError := lowering.callFunction(call, function)
	if callFunctionError == nil {
		value = lowering.namespaceReadyCall(callee, value)
	}
	return value, callFunctionError
}

// callFunction lowers a call's arguments, in order, and the call to function.
func (lowering *lowering) callFunction(call *ast.CallExpression, function int) (ir.Expression, error) {
	lowering.noteOverloadCall(call.AsNode())
	if overloadCertificateCallError := lowering.overloadCertificateCall(
		call.AsNode(),
	); overloadCertificateCallError != nil {
		return nil, overloadCertificateCallError
	}
	if checkNeverArgumentsError := lowering.checkNeverArguments(call, function); checkNeverArgumentsError != nil {
		return nil, checkNeverArgumentsError
	}
	arguments, spread, callArgumentsForError := lowering.callArgumentsFor(call.Arguments.Nodes, call, function)
	if callArgumentsForError != nil {
		return nil, callArgumentsForError
	}
	lowering.fitCallArguments(function, arguments, spread)
	slots, rest := lowering.functionSlots(function)
	if spreadPackFitError := lowering.spreadPackFit(
		call.Arguments.Nodes,
		arguments,
		spread,
		0,
		slots,
		rest,
	); spreadPackFitError != nil {
		return nil, spreadPackFitError
	}
	return lowering.censusOverloadResult(call, ir.Call{
		Function:  function,
		Arguments: arguments,
		Spread:    spread,
		Returns:   lowering.result.Functions[function].Returns,
	})
}

// coalesce lowers value ?? fallback, and value ?? panic('why'), evaluating the right side only when
// the left is missing.
func (lowering *lowering) coalesce(node *ast.Node) (ir.Expression, error) {
	binary := node.AsBinaryExpression()
	value, expressionError := lowering.expression(binary.Left)
	if expressionError != nil {
		return nil, expressionError
	}
	// What ?? makes is the checker's: the left side's present members and the right side's, which
	// may be held differently (text ?? count is string | number, a Union).
	of, typeOfError := lowering.typeOf(node)
	if typeOfError != nil && lowering.placeholderReadOrigin(ast.SkipParentheses(binary.Left)) != "" {
		declared, known := lowering.representation(
			lowering.checker.GetNonNullableType(
				lowering.checker.GetTypeOfSymbol(lowering.symbol(ast.SkipParentheses(binary.Left))),
			),
		)
		fallback, fallbackKnown := lowering.representation(lowering.checker.GetTypeAtLocation(binary.Right))
		if known && fallbackKnown {
			of, typeOfError = declared, nil
			if declared != fallback {
				of = ir.Union
			}
		}
	}
	if typeOfError != nil {
		return nil, typeOfError
	}
	if present := value.Type(); !present.IsMaybe() && !present.IsReference() {
		// A value that can't be missing: ?? never runs its right side.
		return fit(value, of), nil
	}
	right := ast.SkipParentheses(binary.Right)
	if right.Kind == ast.KindCallExpression &&
		lowering.isPreludeFunction(right.AsCallExpression().Expression, "panic") &&
		len(right.AsCallExpression().Arguments.Nodes) == 1 {
		message, expressionError := lowering.expression(right.AsCallExpression().Arguments.Nodes[0])
		if expressionError != nil {
			return nil, expressionError
		}
		return ir.Coalesce{Value: value, Panic: message, Of: of}, nil
	}
	if lowering.isNever(binary.Right) {
		fallback, neverValueError := lowering.neverValue(binary.Right, of)
		if neverValueError != nil {
			return nil, neverValueError
		}
		return ir.Coalesce{Value: value, Fallback: fallback, Of: of}, nil
	}
	fallback, expressionError := lowering.expression(binary.Right)
	if expressionError != nil {
		return nil, expressionError
	}
	fallback = fit(fallback, of)
	if _, isUndefined := fallback.(ir.Undefined); fallback.Type() != of && !(isUndefined && of.IsReference()) {
		return nil, lowering.notYet(node, "?? whose sides have different types")
	}
	return ir.Coalesce{Value: value, Fallback: fallback, Of: of}, nil
}

// closure lowers an arrow function to a function of its own and the closure that captures it.
func (lowering *lowering) closure(node *ast.Node) (ir.Expression, error) {
	index := len(lowering.result.Functions)
	lowering.result.Functions = append(lowering.result.Functions, ir.Function{Name: "closure", Closure: true})
	lowering.closureRecords = append(
		lowering.closureRecords,
		closureRecord{proven: lowering.concrete(lowering.checker.GetTypeAtLocation(node)), function: index, node: node},
	)
	if lowering.instance != nil {
		lowering.instance.templates = append(
			lowering.instance.templates,
			template{closure: index, proven: lowering.checker.GetTypeAtLocation(node), isClosure: true},
		)
	}
	lowering.closures = append(lowering.closures, index)
	lowerFunctionError := lowering.lowerFunction(index, node, -1)
	lowering.closures = lowering.closures[:len(lowering.closures)-1]
	if lowerFunctionError != nil {
		return nil, lowerFunctionError
	}
	return ir.MakeClosure{Function: index}, nil
}

// overloadSetValueStop stops an overload set read as a value. A call through the value resolves to
// the slot's own signature, never to an overload, so a narrow overload's result check would never
// run there (#z5d0jye, Compiler's must on 19ab1c58). functionValue asks it of a module-level set and
// nestedReference of a nested one, so both say the same words. A set with an unserved overload says that
// overload's words first, as its whole set's verdict, at the use (overloadSetStop, #4czdn4q).
func (lowering *lowering) overloadSetValueStop(node *ast.Node, symbol *ast.Symbol) error {
	if symbol == nil {
		return nil
	}
	if callbackOverloadSetStopError := lowering.callbackOverloadSetStop(
		node,
		symbol,
	); callbackOverloadSetStopError != nil {
		return callbackOverloadSetStopError
	}
	for _, declaration := range symbol.Declarations {
		if declaration.Kind == ast.KindFunctionDeclaration &&
			declaration.Body() == nil &&
			lowering.censusImplementation(declaration) != nil {
			return lowering.notYet(node, "an overloaded function as a value")
		}
	}
	return nil
}

// functionValue makes one stable adapter per named function. It binds optional
// and rest parameters and forwards the original count, even though its ordinary
// parameters have been padded or collected before reaching the target.
func (lowering *lowering) functionValue(node *ast.Node, target int) (ir.Expression, error) {
	symbol := lowering.symbol(node)
	if node.Kind == ast.KindShorthandPropertyAssignment {
		symbol = lowering.checker.GetShorthandAssignmentValueSymbol(node)
		if symbol != nil && symbol.Flags&ast.SymbolFlagsAlias != 0 {
			symbol = lowering.checker.GetAliasedSymbol(symbol)
		}
		symbol = lowering.checker.GetExportSymbolOfSymbol(symbol)
	}
	if overloadSetValueStopError := lowering.overloadSetValueStop(node, symbol); overloadSetValueStopError != nil {
		return nil, overloadSetValueStopError
	}
	if lowering.result.Functions[target].Generator {
		return nil, lowering.generatorNotYet(node, "used as a value")
	}
	if held, isMade := lowering.forwarders[target]; isMade {
		return ir.Read{Local: held, Of: ir.Closure}, nil
	}
	for _, parameter := range symbol.Declarations[0].Parameters() {
		if parameter.Name().Text() == "this" {
			return nil, lowering.notYet(
				parameter,
				"a function with a this parameter used as a value; pass the receiver explicitly or use an arrow",
			)
		}
	}
	callee := lowering.result.Functions[target]
	if censusCallableSlotless(callee.Returns) {
		return nil, lowering.notYet(node, "a function value returning "+typeName(callee.Returns))
	}
	index := len(lowering.result.Functions)
	forwarder := ir.Function{
		SourceLength:      callee.SourceLength,
		Name:              callee.Name + "_value",
		Source:            callee.Source,
		Closure:           true,
		Returns:           callee.Returns,
		RestElement:       callee.RestElement,
		ForwardsArguments: target + 1,
	}
	forwarder.Source.Role = "value_adapter"
	forwarder.Source.Declaration = append(append([]string{}, callee.Source.Declaration...), "value_adapter")
	arguments := []ir.Expression{}
	for _, parameter := range callee.Parameters {
		declared := lowering.result.Locals[parameter]
		if censusCallableSlotless(declared.Type) {
			return nil, lowering.notYet(node, "a function value taking "+typeName(declared.Type))
		}
		local := len(lowering.result.Locals)
		lowering.result.Locals = append(
			lowering.result.Locals,
			ir.Local{Name: declared.Name, Type: declared.Type, Function: index},
		)
		forwarder.Parameters = append(forwarder.Parameters, local)
		arguments = append(arguments, ir.Read{Local: local, Of: declared.Type})
	}
	call := ir.Call{
		Function:     target,
		Arguments:    arguments,
		Returns:      callee.Returns,
		ForwardCount: true,
		RestPacked:   true,
	}
	if callee.Returns == 0 {
		forwarder.Body = []ir.Statement{ir.Evaluate{Value: call}}
	} else {
		forwarder.Body = []ir.Statement{ir.Return{Value: call}}
	}
	lowering.result.Functions = append(lowering.result.Functions, forwarder)
	// A checked predicate's value checks its own claim at every call through it (#vdt9f1q).
	checked, isChecked, checkedPredicateForwarderError := lowering.checkedPredicateForwarder(node, symbol, index, call)
	if checkedPredicateForwarderError != nil {
		return nil, checkedPredicateForwarderError
	}
	if isChecked {
		lowering.result.Functions[index].Body = checked
	}
	lowering.closureRecords = append(
		lowering.closureRecords,
		closureRecord{proven: lowering.concrete(lowering.checker.GetTypeAtLocation(node)), function: index, node: node},
	)
	// One function value for the function, made before anything runs and held by a global of its
	// own, so reading the function twice gives the same value, === as JavaScript's.
	held := len(lowering.result.Locals)
	lowering.result.Locals = append(
		lowering.result.Locals,
		ir.Local{Name: "value_adapter", Source: forwarder.Source, Type: ir.Closure, Global: true, Function: -1},
	)
	lowering.forwarderValues = append(
		lowering.forwarderValues,
		ir.Declare{Local: held, Value: ir.MakeClosure{Function: index}},
	)
	if lowering.forwarders == nil {
		lowering.forwarders = map[int]int{}
	}
	lowering.forwarders[target] = held
	return ir.Read{Local: held, Of: ir.Closure}, nil
}

// optionalCall refuses a call in an optional chain that no earlier lowering took: the receiver has to
// be evaluated once and tested before the call, and lowered as a plain call it ran the method on
// undefined. Before it's asked, optionalIntrinsic lowers a library method on an optional receiver,
// text?.trim(), keeping the receiver once and evaluating the call only when it's present, unless the
// chain continues past the call or an argument spreads; and optionalMethodCall lowers an optional
// method's object?.method?.(...) and object.method?.(...). Here, object?.method(...) on a method the
// program declares (a class's, an interface's, or a function value in a field) goes through the
// object's methods, which stop at undefined as JavaScript's chain does (optionalHostCall, ir.Property's
// Method). A call in a chain longer than one step is optionalChain's, which reaches here only with the
// chain guarded, where the call is a plain one. Anything else, a function value called directly as
// run?.() among them, is NotYet.
func (lowering *lowering) optionalCall(call *ast.Node) error {
	if !lowering.inOptionalChain(call) || lowering.isOptionalJoin(call) {
		return nil
	}
	callee := ast.SkipParentheses(call.AsCallExpression().Expression)
	if callee.Kind == ast.KindPropertyAccessExpression &&
		callee.AsPropertyAccessExpression().QuestionDotToken != nil &&
		call.AsCallExpression().QuestionDotToken == nil {
		if method := lowering.checker.GetSymbolAtLocation(callee); method != nil &&
			len(method.Declarations) > 0 &&
			!load.IsLibrary(ast.GetSourceFileOfNode(method.Declarations[0])) {
			return lowering.optionalHostCall(call, method)
		}
	}
	return lowering.notYet(call, optionalCallNotYet)
}

// callClosure lowers a call through a function value.
func (lowering *lowering) callClosure(node *ast.Node) (ir.Expression, error) {
	lowering.inspectorRecordBuiltUse(node)
	lowering.noteOverloadCall(node)
	if overloadCertificateCallError := lowering.overloadCertificateCall(node); overloadCertificateCallError != nil {
		return nil, overloadCertificateCallError
	}
	// In a guarded optional chain the callee is read where its object is there (optional_chain.go).
	signatures := lowering.checker.GetSignaturesOfType(
		lowering.optionalChainOperandType(node.AsCallExpression().Expression),
		checker.SignatureKindCall,
	)
	if len(signatures) == 1 && lowering.censusNeverRestSignature(signatures[0]) {
		// never[] admits a zero-argument call in TypeScript. The erased slot does
		// not retain a source signature to prove its required arguments or `ABI`.
		return nil, lowering.notYet(node, "a call through an erased never-rest callable marker")
	}
	// A forEach through a collection view parameter keeps what its callback is, for the MapForEach it
	// becomes once a Map or a Set is proven to feed the parameter (collection_views.go, #8vcnjma).
	lowering.noteCollectionViewForEach(node)
	// A hand-driven `x.next()` over an Iterable view parameter: property lets its callee past the
	// library-member guard, and handNextView records the call for checkIterableViews to prove.
	hand := lowering.handDrivenNext(node)
	if hand && len(node.AsCallExpression().Arguments.Nodes) != 0 {
		return nil, lowering.notYet(node, "next(x) through a view, whose value is sent in (#qk8rztp S2c-2)")
	}
	if hand {
		lowering.handNext = node.AsCallExpression().Expression
	}
	// A nested overload set called by name resolves to its overload here and is checked, so its
	// callee alone passes nestedReference's value stop.
	enclosingCallee := lowering.nestedCallee
	lowering.nestedCallee = ast.SkipOuterExpressions(node.AsCallExpression().Expression, ast.OEKParentheses)
	closure, expressionError := lowering.expression(node.AsCallExpression().Expression)
	lowering.nestedCallee = enclosingCallee
	lowering.handNext = nil
	if expressionError != nil {
		return nil, expressionError
	}
	if hand {
		if handNextViewError := lowering.handNextView(node, closure); handNextViewError != nil {
			return nil, handNextViewError
		}
	}
	ownField := ast.SkipOuterExpressions(
		node.AsCallExpression().Expression,
		ast.OEKParentheses|ast.OEKAssertions,
	).Kind == ast.KindPropertyAccessExpression
	switch callee := closure.(type) {
	case ir.Property:
		// object.name(...) through an interface: the object may be a class's, whose methods aren't
		// fields (ir.Property's Method).
		callee.Method = true
		closure = callee
		member := ast.SkipParentheses(node.AsCallExpression().Expression)
		if ownField &&
			!callee.Optional &&
			member.Kind == ast.KindPropertyAccessExpression &&
			lowering.requiredStructuralMethod(member) {
			// The base name keeps the build path out of emitted products, as Program.Source does.
			// Files with the same base name, such as compiler/utilities.ts and services/utilities.ts, read alike.
			closure = ir.Defined{
				Value:   callee,
				Message: filepath.Base(lowering.program.Where(member)) + ": method " + callee.Name + " is absent",
			}
		}
	case ir.Defined:
		// The same call where the checker narrowed undefined out of an optional field, if (o.m) o.m():
		// defined (narrowed.go) checks the read, and the call keeps its object, so a host's method or
		// a literal method gets its receiver as JavaScript's does, where the plain road called the
		// value with none (#0bxc4jh). The check stays the Defined's own, made on what the object's
		// lookup finds, in its words (ir.MethodCallee). Only the call's own field read moves: an alias
		// (const f = o.m; if (f) f()) reads a variable, and a computed key, o['m'](), a read through
		// ?. (if (o?.m) o?.m(), whose missing object the Defined's check stops) or a Defined around
		// anything else keeps the plain road.
		if property, isProperty := callee.Value.(ir.Property); isProperty && !property.Optional && ownField {
			property.Method = true
			callee.Value = property
			closure = callee
		}
	case ir.Coalesce:
		// o.m!(): the non-null assertion's check (non_null.go) around the call's own field read, which
		// JavaScript runs as o.m(), with o as this. It moves as the Defined does, on the same terms,
		// and its check stays the assertion's own, its words and its panic, made on what the lookup
		// finds (ir.MethodCallee). A ?? panic(...) and an assertion around anything else keep the
		// plain road.
		if property, isProperty := callee.Value.(ir.Property); isProperty &&
			callee.Panic != nil &&
			callee.Fallback == nil &&
			!property.Optional &&
			ownField {
			property.Method = true
			callee.Value = property
			closure = callee
		}
	}
	arguments, spread, callArgumentsError := lowering.callArguments(node.AsCallExpression().Arguments.Nodes)
	if callArgumentsError != nil {
		return nil, callArgumentsError
	}
	// The native emitter packs a bare field's call through a checked callable view by the view's
	// signature, which has no spread; a narrowed one keeps the plain road's packing (callThrough).
	if property, ok := closure.(ir.Property); ok && property.ViewContract > 0 && len(spread) != 0 {
		contract := lowering.result.ViewContracts[property.ViewContract-1]
		if contract.Of == ir.Closure &&
			contract.Unsupported == "" &&
			(contract.Kind == ir.ViewUnion || contract.Kind == ir.ViewCallable) {
			return nil, lowering.notYet(node, "spread arguments through a checked callable view")
		}
	}
	var returns ir.Type
	if result := lowering.concrete(
		lowering.optionalChainResult(node),
	); result.Flags()&(checker.TypeFlagsVoid|checker.TypeFlagsNever) == 0 {
		var isKnown bool
		if returns, isKnown = lowering.representation(result); !isKnown {
			return nil, lowering.notYet(node, "a call returning "+lowering.checker.TypeToString(result))
		}
	}
	// Each argument is made what the function value takes: a number or undefined where it takes
	// number | undefined is packed as one.
	if signatures := lowering.checker.GetSignaturesOfType(
		lowering.optionalChainOperandType(node.AsCallExpression().Expression),
		checker.SignatureKindCall,
	); len(signatures) == 1 {
		parameters := signatures[0].Parameters()
		position := 0
		expanded := false
		for index := range arguments {
			if len(spread) > index && spread[index] {
				expanded = true
				continue
			}
			if len(parameters) == 0 {
				break
			}
			parameter := parameters[min(position, len(parameters)-1)]
			rest := len(parameter.Declarations) > 0 &&
				parameter.Declarations[0].Kind == ast.KindParameter &&
				parameter.Declarations[0].AsParameterDeclaration().DotDotDotToken != nil
			proven := lowering.checker.GetTypeOfSymbol(parameter)
			if rest {
				// Only a reference has type arguments to read. The checker dereferences nil for a rest
				// parameter typed as anything else, a union of tuples or a type parameter (#egxccg8).
				if proven.Flags()&checker.TypeFlagsObject == 0 ||
					proven.ObjectFlags()&checker.ObjectFlagsReference == 0 {
					return nil, lowering.notYet(
						node,
						"a call through a function value whose rest parameter isn't an array",
					)
				}
				elements := lowering.checker.GetTypeArguments(proven)
				if len(elements) == 1 {
					proven = elements[0]
				}
			} else if expanded || position >= len(parameters) {
				position++
				continue
			}
			if takes, known := lowering.representation(proven); known {
				// The checker describes a defaulted parameter by its present type,
				// but its incoming slot must preserve undefined until the body runs.
				if !rest &&
					len(parameter.Declarations) > 0 &&
					parameter.Declarations[0].Kind == ast.KindParameter &&
					parameter.Declarations[0].AsParameterDeclaration().Initializer != nil {
					takes = ir.Maybe(takes)
				}
				arguments[index] = fit(arguments[index], takes)
			}
			position++
		}
	}
	// A spread through a function value packs as a direct call's does, so it's fitted to the one
	// signature its fixed arguments are fitted by; with more than one there's no single slot to fit
	// to, and it stops (#p9zm9q5).
	if len(spread) != 0 {
		signatures := lowering.checker.GetSignaturesOfType(
			lowering.optionalChainOperandType(node.AsCallExpression().Expression),
			checker.SignatureKindCall,
		)
		if len(signatures) != 1 {
			return nil, lowering.notYet(
				node,
				"a call with a spread through a function value with more than one signature",
			)
		}
		slots, rest, signatureSlotsError := lowering.signatureSlots(node, signatures[0])
		if signatureSlotsError != nil {
			return nil, signatureSlotsError
		}
		if spreadPackFitError := lowering.spreadPackFit(
			node.AsCallExpression().Arguments.Nodes,
			arguments,
			spread,
			0,
			slots,
			rest,
		); spreadPackFitError != nil {
			return nil, spreadPackFitError
		}
	}
	for _, argument := range arguments {
		if censusCallableSlotless(argument.Type()) {
			return nil, lowering.notYet(node, "passing "+typeName(argument.Type())+" to a function value")
		}
	}
	if censusCallableSlotless(returns) {
		return nil, lowering.notYet(node, "a function value returning "+typeName(returns))
	}
	call := ir.CallClosure{
		Closure:   closure,
		Arguments: arguments,
		Spread:    spread,
		FunctionType: int(
			lowering.concrete(lowering.optionalChainOperandType(node.AsCallExpression().Expression)).Id(),
		),
		Returns:         returns,
		ArgumentTypeIDs: lowering.argumentTypeIds(node.AsCallExpression().Arguments.Nodes),
	}
	if len(spread) != 0 {
		// Read last, from the arguments as they're packed (spreadPackFit's conversions among them), and
		// one list for both readers: checkClosureSpreadLayouts judges it and the emitter copies by it.
		call.Packs = lowering.spreadPacks(node.AsCallExpression().Arguments.Nodes, arguments, spread)
	}
	// A call through a checked function-type claim checks it (predicates_function_type.go).
	value, checkedFunctionTypeCallError := lowering.checkedFunctionTypeCall(node, closure, call)
	if checkedFunctionTypeCallError != nil {
		return nil, checkedFunctionTypeCallError
	}
	// Its layout packs for every target its function type admits, known once findCycles has filled
	// FunctionTypeTargets, so the spread is judged against those too then (checkClosureSpreadLayouts,
	// #wzr4atz).
	if len(spread) != 0 {
		lowering.closureSpreadSites = append(
			lowering.closureSpreadSites,
			closureSpreadSite{nodes: node.AsCallExpression().Arguments.Nodes, call: call},
		)
	}
	// A nested overload set that captures is called through its closure value, so a narrow overload's
	// result is checked here too.
	return lowering.overloadResultCheck(node, value)
}

// valueSlotStops is lowering's own judgment of a value seen as the slot it goes into, beside the refusal
// registry's: valueSlotTags, and valueSlotKeeps for a value held by reference. expression runs the two
// halves where it lowers the value, against the value's own slot. A write that can land under a slot it
// isn't lowered against, a computed-key record write under a declared property, runs both against that
// slot too (namedWriteStop, #b6m00y7), so one list of these checks serves both.
func (lowering *lowering) valueSlotStops(node *ast.Node, slot *checker.Type, reference bool) error {
	if valueSlotTagsError := lowering.valueSlotTags(node, slot); valueSlotTagsError != nil {
		return valueSlotTagsError
	}
	if reference {
		return lowering.valueSlotKeeps(node, slot)
	}
	return nil
}

// valueSlotTags is a value's null and undefined tags against the slot's, and an unknown view.
func (lowering *lowering) valueSlotTags(node *ast.Node, slot *checker.Type) error {
	if lowering.nullableObjectViewHazard(node, slot) {
		return lowering.notYet(
			node,
			"sharing nullable object storage with different null/undefined tags; copy values into tagged storage",
		)
	}
	if unknownElementViewError := lowering.unknownElementView(node, slot); unknownElementViewError != nil {
		return unknownElementViewError
	}
	return lowering.unknownView(node, lowering.checker.GetTypeAtLocation(node), slot)
}

// valueSlotKeeps is a value held by reference against the slot it goes into: a Buffer or Hash seen as
// another type, a host object's view (#8k12t4s), a weak or strong keep, a typed array's buffer and a
// tuple seen as an array. A literal is made as its slot, so it's never judged here.
func (lowering *lowering) valueSlotKeeps(node *ast.Node, slot *checker.Type) error {
	if literal := ast.SkipParentheses(
		node,
	).Kind; literal == ast.KindArrayLiteralExpression || literal == ast.KindObjectLiteralExpression {
		return nil
	}
	// The checker lets { v: Box } be seen as { v: Weak<Box> } and back, an array of Box as one of
	// Weak<Box>, and (x: Weak<Box>) => ... as (x: Box) => ...; but one keeps a handle where the
	// other keeps the target, so the same object, array or function can't be both. A tuple is held
	// as an object, so it can't be seen as an array either, here or anywhere inside. A literal is
	// made as the type it's written into, so it never differs.
	// A Buffer goes into a union slot only as nodeBufferSlotView says.
	if own := lowering.checker.GetTypeAtLocation(
		node,
	); !lowering.nodeBufferSlotView(own, slot) &&
		!lowering.nodeBufferReadArgument(node) &&
		!lowering.nodeFileSystemFileBufferArgument(node) {
		return lowering.notYet(node, "Buffer or Hash viewed as another object type (native host internal slots)")
	}
	// Any other host object may be seen through a type only as far as its registration names
	// the members that type reaches (#8k12t4s); Buffer and Hash are refused whole above.
	if own := lowering.checker.GetTypeAtLocation(
		node,
	); !lowering.nodeBufferType(lowering.present(own), "Buffer") &&
		!lowering.nodeBufferType(lowering.present(own), "Hash") {
		if reached := lowering.nodeHostViewAt(own, slot); reached != "" {
			return lowering.nodeHostViewRefusal(node, own, slot, reached)
		}
	}
	// A union holding a Buffer as itself goes only into its own type or another nodeBufferUnion. Seen as
	// unknown, {} or string | object, it could be narrowed by instanceof to a Uint8Array, whose slice
	// copies where the Buffer's shares (must 10). A slot reaching a member no host registration names
	// stops at the host view check above first. The keeping walk below asks the same of every pair
	// inside the value.
	if own := lowering.checker.GetTypeAtLocation(node); lowering.nodeBufferUnionSeenAs(own, slot) {
		return lowering.notYet(node, "Buffer or Hash viewed as another object type (native host internal slots)")
	}
	// A listed adapter's own callback literal is the one rest function that may meet a view hiding its
	// rest: only the adapter calls it, by its own signature (restAdapterCallback).
	keeps := lowering.sameKeeping
	if lowering.restAdapterCallback(node) {
		keeps = lowering.sameKeepingWalk
	}
	lowering.keptBufferUnionView = false
	if own := lowering.contextualGenericType(
		node,
		lowering.checker.GetTypeAtLocation(node),
	); !lowering.typedArraySetArgument(node) &&
		!lowering.nodeBufferReadArgument(node) &&
		!lowering.nodeFileSystemFileBufferArgument(node) &&
		!keeps(own, slot, map[[2]*checker.Type]bool{}) {
		if lowering.keptBufferUnionView {
			return lowering.notYet(node, "Buffer or Hash viewed as another object type (native host internal slots)")
		}
		if lowering.typedArrayKind(lowering.checker.GetNonNullableType(own)) != 0 {
			return lowering.notYet(
				node,
				"a typed array seen through a structural view that loses its buffer representation",
			)
		}
		if !lowering.restAdapterCallback(node) &&
			lowering.restHiddenWithin(own, slot, false, map[restHiddenPair]bool{}) {
			return lowering.notYet(node, "a rest function seen through a view that hides its rest isn't built yet: a "+
				lowering.checker.TypeToString(own)+
				" seen as a "+
				lowering.checker.TypeToString(slot))
		}
		if element, parameter, position, differs := lowering.restElementHeldOtherwise(own, slot); differs {
			elementName := lowering.checker.TypeToString(element)
			signature := lowering.checker.GetSignaturesOfType(lowering.present(own), checker.SignatureKindCall)[0]
			parameters := signature.Parameters()
			restType := lowering.checker.GetTypeOfSymbol(parameters[len(parameters)-1])
			restName := "values"
			viewSignature := lowering.checker.GetSignaturesOfType(lowering.present(slot), checker.SignatureKindCall)[0]
			if viewSignature.HasRestParameter() {
				viewParameters := viewSignature.Parameters()
				restName = viewParameters[len(viewParameters)-1].Name
			}
			return lowering.notYet(node, "a "+
				lowering.checker.TypeToString(own)+
				" seen as a "+
				lowering.checker.TypeToString(slot)+
				", whose rest's element "+
				elementName+
				" is held otherwise than the "+
				lowering.checker.TypeToString(parameter)+
				" the view hands it at parameter "+
				strconv.Itoa(position+1)+
				" (give the view's rest that element, ..."+
				restName+
				": "+
				lowering.checker.TypeToString(restType)+
				", or declare the function's parameters one by one)")
		}
		if where, inside, viewed, split := lowering.callableBoxedSplit(own, slot); split {
			return lowering.notYet(node, "a "+
				lowering.checker.TypeToString(own)+
				" seen as a "+
				lowering.checker.TypeToString(slot)+
				", whose "+
				where+
				" is "+
				lowering.boxedOrNot(inside)+
				" in one and "+
				lowering.boxedOrNot(viewed)+
				" in the other (a callable's boxed and unboxed representations differ, and the adapter between them isn't built)")
		}
		return lowering.notYet(node, "a "+
			lowering.checker.TypeToString(own)+
			" seen as a "+
			lowering.checker.TypeToString(slot)+
			" (one keeps something weakly that the other keeps strongly)")
	} else if tuple, array := lowering.tupleSeenAsArray(own, slot, map[[2]*checker.Type]bool{}); tuple != nil {
		return lowering.notYet(node, "a "+
			lowering.checker.TypeToString(tuple)+
			" seen as a "+
			lowering.checker.TypeToString(array)+
			" (a tuple is held as an object, not an array, so far; write it as an array where it's made, or copy it into one: [pair[0], pair[1]])")
	}
	return nil
}
