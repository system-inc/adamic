package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// clockGenericReturnsT01 proves only an optional plain-object intersection. The
// checker retains every field (including refinements and readonly declarations);
// no constituent or type argument is erased to choose the pointer representation.
// Undefined uses the existing missing object pointer; null is never admitted.
func (lowering *lowering) clockGenericReturnsT01(result *checker.Type) (ir.Type, bool) {
	optional := lowering.concrete(result)
	if optional.Flags()&checker.TypeFlagsUnion == 0 || len(optional.Types()) != 2 {
		return 0, false
	}
	var object *checker.Type
	missing := false
	for _, member := range optional.Types() {
		member = lowering.concrete(member)
		if member.Flags()&checker.TypeFlagsUndefined != 0 {
			missing = true
		} else {
			object = member
		}
	}
	if !missing || object == nil || object.Flags()&checker.TypeFlagsIntersection == 0 {
		return 0, false
	}
	// This hand-off owns the generic object plus refinement signature, not the
	// other optional nongeneric intersection briefs.
	if len(object.Types()) != 2 {
		return 0, false
	}
	generic := false
	for _, part := range object.Types() {
		// Only a type reference has type arguments; the checker dereferences nil for anything
		// else, such as the string in a branded string & { __brand: void }.
		part = lowering.concrete(part)
		generic = generic || part.Flags()&checker.TypeFlagsObject != 0 &&
			part.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
			len(lowering.checker.GetTypeArguments(part)) != 0
	}
	if !generic {
		return 0, false
	}
	if !lowering.clockGenericReturnsT01Shape(object, map[*checker.Type]bool{}) {
		return 0, false
	}
	return ir.Object, true
}

// clockGenericReturnsT01Shape is whether proven is a plain object, nested, whose fields are all strings, numbers,
// booleans or string arrays. active holds the types the walk is inside, so a recursive type is refused.
// Mutates: active marks a type while its fields are walked, and the deferred delete takes the mark off again, so
// the caller's set comes back as it went in.
func (lowering *lowering) clockGenericReturnsT01Shape(proven *checker.Type, active map[*checker.Type]bool) bool {
	shape := lowering.concrete(proven)
	if shape == nil || active[shape] {
		return false
	}
	flags := shape.Flags()
	if flags&(checker.TypeFlagsStringLike|checker.TypeFlagsNumberLike|checker.TypeFlagsBooleanLike) != 0 {
		return true
	}
	if flags&(checker.TypeFlagsObject|checker.TypeFlagsIntersection) == 0 {
		return false
	}
	active[shape] = true
	defer delete(active, shape)
	// Arrays are admitted only as nested string fields, using the existing string
	// array representation. Intersections of containers never pass this check.
	if lowering.isArrayType(shape) {
		arguments := lowering.checker.GetTypeArguments(shape)
		return len(arguments) == 1 && lowering.concrete(arguments[0]).Flags()&checker.TypeFlagsStringLike != 0
	}
	if checker.IsTupleType(shape) || isClassInstance(shape) ||
		len(lowering.checker.GetSignaturesOfType(shape, checker.SignatureKindCall)) != 0 ||
		len(lowering.checker.GetSignaturesOfType(shape, checker.SignatureKindConstruct)) != 0 ||
		len(lowering.checker.GetIndexInfosOfType(shape)) != 0 {
		return false
	}
	if symbol := shape.Symbol(); symbol != nil {
		for _, declaration := range symbol.Declarations() {
			if load.IsLibrary(ast.GetSourceFileOfNode(declaration)) {
				return false
			}
		}
	}
	if flags&checker.TypeFlagsIntersection != 0 {
		for _, part := range shape.Types() {
			part = lowering.concrete(part)
			if part.Flags()&checker.TypeFlagsObject == 0 ||
				lowering.isArrayType(part) ||
				!lowering.clockGenericReturnsT01Shape(part, active) {
				return false
			}
		}
	}
	fields := lowering.checker.GetPropertiesOfType(shape)
	if len(fields) == 0 {
		return false
	}
	for _, field := range fields {
		if !lowering.clockGenericReturnsT01Shape(lowering.checker.GetTypeOfSymbol(field), active) {
			return false
		}
	}
	return true
}
