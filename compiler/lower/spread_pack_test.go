package lower

import (
	"errors"
	"strings"
	"testing"
)

// A call with a spread packs each argument as it's held and its callee reads each slot as its
// parameter's type, so an argument held unlike its slots is made the one type they all read, and
// stops where they read differently (#p9zm9q5, spreadPackFit). A reference read as a union is the
// same pointer and lowers as it is.
func TestSpreadPackStops(test *testing.T) {
	test.Parallel()
	const union = "union of differently held members"
	header := "type A = number | string;\nconst nums: number[] = [1, 2];\nconst strs: string[] = [\"a\"];\n"
	// The closure road judges a spread against the value's signature, which stands in for the target's own
	// slots: sound only because a function value whose parameters are held otherwise than its type is
	// refused where it's made (#2t3h708), so this row has to stop before it runs, never at run time.
	_, lowerSourceError := lowerSource(test, header+
		"const f: (...rest: number[]) => number = (...rest: A[]): number => rest.length;\nconsole.log(String(f(...nums)));\n")
	if lowerSourceError == nil {
		test.Fatal(
			"a rest held as a union behind a number rest type lowered; the spread would be judged against the wrong slot",
		)
	}
	var wide *NotYet
	if errors.As(lowerSourceError, &wide) && strings.HasPrefix(wide.What, "a call with a spread") {
		test.Fatalf("got %v; want the function-value relation's stop, not the spread's", lowerSourceError)
	}
	for _, row := range []struct{ name, source, what string }{
		{
			"number spread into a union rest",
			"function show(...rest: A[]): number { return rest.length; }\nconsole.log(String(show(...nums)));\n",
			"",
		},
		{
			"number beside a spread into a union parameter",
			"function show(first: A, ...rest: number[]): number { return rest.length; }\nconsole.log(String(show(7, ...nums)));\n",
			"",
		},
		{
			"number spread that can land in a union parameter",
			"function show(first: number, second?: A, ...rest: number[]): number { return rest.length; }\nconsole.log(String(show(1, ...nums)));\n",
			"a call with a spread of elements held as a number where the callee's slots read as a " +
				union +
				" and a number",
		},
		// After a spread, 7 can land in first or in rest. Boxed for rest, it isn't what first reads.
		{
			"number after a spread that can land in a maybe number parameter or a union rest",
			"function show(first?: number, ...rest: A[]): number { return rest.length; }\nconsole.log(String(show(...[], 7)));\n",
			"a call with a spread passing a " +
				union +
				" where the callee's slots read as a number | undefined and a " +
				union,
		},
		{
			"number spread through a function value into a union rest",
			"const show = (...rest: A[]): number => rest.length;\nconsole.log(String(show(...nums)));\n",
			"",
		},
		// lead's type admits show, so its layout collects show's union rest from the pack its number spread is in
		// (#wzr4atz), and each tail is copied segment by segment, the numbers boxed into show's (#whe5bdk).
		{
			"number spread through a function value whose layout holds another target's union rest",
			"const show = (...rest: A[]): void => { for (const value of rest) console.log(typeof value + \":\" + String(value)); };\nshow(\"a\", \"b\");\nconst lead = (first: A, ...rest: number[]): void => { console.log(typeof first + \":\" + String(first) + \":\" + String(rest.length)); };\nlead(7, ...nums);\n",
			"",
		},
		// A fixed slot converts nothing, and after a spread where 7 lands is known only at run time.
		{
			"number after a spread through a function value whose layout holds another target's union parameter",
			"const show = (first?: A, ...rest: A[]): void => { console.log(typeof first + \":\" + String(rest.length)); };\nshow(\"a\", \"b\");\nconst lead = (...rest: number[]): void => { console.log(String(rest.length)); };\nlead(...[], 7);\n",
			"a call with a spread through a function value whose layout reads a " +
				union +
				" where the call packs a number",
		},
		// A rest tail is copied segment by segment, but restSlot makes nothing weak or strong, so a weak reference
		// still stops where another target's tail would hold it strongly.
		{
			"weak spread through a function value whose layout holds another target's union rest",
			"import type { Weak } from 'adamic';\ninterface Item {\n\treadonly name: string;\n}\nconst item: Item = { name: \"a\" };\nconst weaks: Weak<Item>[] = [item];\nconst show = (...rest: unknown[]): void => { console.log(String(rest.length)); };\nshow(\"a\");\nconst keep = (...rest: Weak<Item>[]): void => { console.log(String(rest.length)); };\nkeep(...weaks);\n",
			"a call with a spread through a function value whose layout reads a " +
				union +
				" where the call packs a value",
		},
		{
			"string spread through a function value into a union rest",
			"const show = (...rest: A[]): number => rest.length;\nconsole.log(String(show(...strs)));\n",
			"",
		},
		{
			"number beside a spread where another target reads number | undefined",
			"const loose = (first?: number, ...rest: number[]): number => rest.length;\nconst strict = (first: number, ...rest: number[]): number => rest.length + first;\nconsole.log(String(loose(1, ...nums)) + String(strict(2, ...nums)));\n",
			"",
		},
		{
			"string spread into a union rest",
			"function show(...rest: A[]): number { return rest.length; }\nconsole.log(String(show(...strs)));\n",
			"",
		},
		{
			"number spread into a number rest",
			"function show(first: A, ...rest: number[]): number { return rest.length; }\nconsole.log(String(show(\"x\", ...nums)));\n",
			"",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, header+row.source)
			if row.what == "" {
				if lowerSourceError != nil {
					test.Fatalf("got %v; want it lowered", lowerSourceError)
				}
				return
			}
			var gap *NotYet
			if !errors.As(lowerSourceError, &gap) || gap.What != row.what {
				test.Fatalf("got %v; want NotYet %q", lowerSourceError, row.what)
			}
		})
	}
}
