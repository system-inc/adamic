package oracle

import "testing"

// typeArgumentFitPrograms is how many programs type_argument_fit holds, each as .a and as .ts.
const typeArgumentFitPrograms = 74

// A type argument is judged as an argument passed to a parameter of its bound's type would be, how its fields and
// elements are stored included (#gwy340q). A generic body is typed by the bound, so for
// T extends { readonly v: string | number } it reads from.v as a box, and a caller whose T is { readonly v: number }
// holds a bare number there: native followed the number's own bits as an address, where Node printed 1. Each stop_
// program is honest, and stops at the call or the new that binds the type argument, in a function, a class, through
// another generic, an array, a default and a union bound. Each ok_ program beside them stores what the body reads.
// go/compiler/lower/type-argument-fit.mutants.md has the mutants.
// Ruling: Adamic.md#classes.type-argument-binding.
func TestTypeArgumentFitsItsBound(test *testing.T) {
	test.Parallel()
	stopPrograms(test, "go/tests/oracle/testdata/type_argument_fit", typeArgumentFitPrograms)
}
