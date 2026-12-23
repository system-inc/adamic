package oracle

import "testing"

// callerPartPrograms is how many programs caller_part holds, each road twice, as .a and as .ts.
const callerPartPrograms = 322

// A caller's part, T[K] over a type parameter, is given only by the caller's own value (#sh592b6). tsc takes any
// value of the constraint into it, so a body could put 4660 where the caller reads a string, and native read
// address 4660 as one. Each program under caller_part is there as .a and as .ts. A lie_ program puts a number where
// the caller's string is promised, by one road each: in a function written for a generic slot, handed to one,
// returned, or stored; in the parts of what it returns; through a callback; by a class; and in a function or a
// class that declares T itself. An ok_ program is an honest one beside them, giving back the caller's own value.
// Each .stop file holds the stop whole, or "lowers", and a program that lowers is held to Node on release, sanitized
// native and JavaScript. go/compiler/lower/caller-part.mutants.md has the mutants.
// Ruling: Adamic.md#classes.generic-body-proof.
func TestCallerPartIsTheCallersOwn(test *testing.T) {
	test.Parallel()
	stopPrograms(test, "go/tests/oracle/testdata/caller_part", callerPartPrograms)
}
