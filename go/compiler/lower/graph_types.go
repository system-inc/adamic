package lower

import (
	"errors"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// graphSeed accepts only the slot-cycle proof; unrelated errors keep their identity.
func graphSeed(sourceError error) (bool, error) {
	var refused *Refused
	if errors.As(sourceError, &refused) && refused != nil && refused.cycle {
		return true, nil
	}
	return false, sourceError
}

// viewPairFailure is how a view's pair fails viewPairGuard: the fields it went through to the pair
// that failed, outermost first, and function, the function-typed field the view writes what its
// source's field can't hold, or empty when that pair is one the cycle finder doesn't relate.
type viewPairFailure struct {
	through  []viewPairStep
	function string
	// member is a writable view field whose source member is a method or an accessor, which the
	// cycle finder's fields leave out (deriveFields), so a value written through it lands where the
	// finder doesn't walk.
	member string
}

// viewPairStep is one step a view's pair was followed through ("its field inner", "its elements",
// "its index values", "an arm"), with the source's and the view's types for it.
type viewPairStep struct {
	name           string
	source, target *checker.Type
}

// viewPairLiterals is the values of a type made only of unit types (literals, undefined and null),
// one type each, and whether it is one.
func viewPairLiterals(proven *checker.Type) ([]*checker.Type, bool) {
	values := []*checker.Type{proven}
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		values = proven.Types()
	}
	for _, value := range values {
		if value.Flags()&checker.TypeFlagsUnit == 0 {
			return nil, false
		}
	}
	return values, true
}

// viewPairScalar is whether every value of a type is a primitive, undefined and null included,
// which holds nothing a cycle could close through. An intersection holding one, a branded
// primitive, is one too.
func viewPairScalar(proven *checker.Type) bool {
	switch {
	case proven.Flags()&checker.TypeFlagsUnion != 0:
		for _, member := range proven.Types() {
			if !viewPairScalar(member) {
				return false
			}
		}
		return true
	case proven.Flags()&checker.TypeFlagsIntersection != 0:
		for _, member := range proven.Types() {
			if viewPairScalar(member) {
				return true
			}
		}
		return false
	}
	return proven.Flags()&(checker.TypeFlagsPrimitive|checker.TypeFlagsNever) != 0
}

// viewPairScalarField is whether a field held as of is safe in a view with no source: a number, a
// boolean or a string, or a number or boolean that may be missing. Anything else, a union, unknown,
// an object, an array, a map or a closure, is a reference the cycle finder can't follow from here,
// and so is a representation lowering doesn't know.
func viewPairScalarField(of ir.Type, known bool) bool {
	switch of {
	case ir.Number, ir.Boolean, ir.String, ir.MaybeNumber, ir.MaybeBoolean:
		return known
	}
	return false
}
