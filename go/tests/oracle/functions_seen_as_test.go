package oracle

import "testing"

// functionsSeenAsPrograms is how many programs functions_seen_as holds, each as .a and as .ts.
const functionsSeenAsPrograms = 46

// What a function takes is read as the function's own type says, whoever hands it over, and what it gives back as its
// caller's type says (#v65r4d9). list.map(show), with show taking { readonly v: string | number }, handed it the
// list's { readonly v: number }, and native followed the bare number as a box's address where Node printed it. Each
// stop_ program is honest, and stops where the function goes into its slot: a library's method, a program's own
// function, a field, a class's method behind an interface, a promise and a type parameter's bound. Each ok_ program
// beside them hands over what's read. go/compiler/lower/functions-seen-as.mutants.md has the mutants.
// Ruling: Adamic.md#shapes.field-stored-otherwise.
func TestFunctionsSeenAsOthersFit(test *testing.T) {
	test.Parallel()
	stopPrograms(test, "go/tests/oracle/testdata/functions_seen_as", functionsSeenAsPrograms)
}
