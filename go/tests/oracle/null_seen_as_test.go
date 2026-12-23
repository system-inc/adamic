package oracle

import "testing"

// nullSeenAsPrograms is how many programs null_seen_as holds, each as .a and as .ts.
const nullSeenAsPrograms = 68

// A reference that may be null is kept as its pointer, null the missing one, and in a box the missing pointer is
// undefined and null has a tag of its own (#54r9nhp). Shared as it was, a list's null read as undefined on native, and
// a box's null handed back as a list was followed as the list's address. Each stop_ program is honest, and stops where
// a value that holds such a null goes into a slot that reads it as a box. Each ok_ program hands over the null itself,
// which is converted on its way, either way round. go/compiler/lower/null-seen-as.mutants.md has the mutants.
// Ruling: Adamic.md#shapes.field-stored-otherwise.
func TestNullSeenAsItself(test *testing.T) {
	test.Parallel()
	stopPrograms(test, "go/tests/oracle/testdata/null_seen_as", nullSeenAsPrograms)
}
