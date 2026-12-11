package lower

import (
	"errors"
	"strings"
	"testing"
)

// valueIdentityVisitor is an interface of two generic call signatures, as tsc's NodeVisitor is, and an
// overload set that can be one, which stays NotYet where it's handed over as a value (a polymorphic
// function value needs dispatch, Adamic's ruling on #3zvr9mq).
const valueIdentityVisitor = `interface Visitor<A> {
	<T extends number>(x: T, tag: A): T;
	<T extends string>(x: T, tag: A): T;
}
function id<T extends number>(x: T, tag: number): T;
function id<T extends string>(x: T, tag: number): T;
function id(x: number | string, tag: number): number | string { return x; }
function apply(v: Visitor<number>): number { return v(3, 1); }
`

// A value whose type is its slot's own binds nothing at the value (#3zvr9mq, tsc's 22 visitor forwards): a
// Visitor<number> parameter forwarded into a Visitor<number> parameter passes, so the program's first stop
// is the overload set handed over as a value on the line below it (10). A Visitor<number> forwarded into a
// Visitor<1> parameter, types that differ by a type argument, still stops at the forward (10), where its
// binding can't be read. Mutant: the identity test dropped from valueTypeArgumentBindings, and the forward
// row stops at its forward, line 9. Inside a generic body (Compiler's ask): a Visitor<A> written into a
// Visitor<A> slot is the same type, so the first stop moves to line 10, and the mutant brings it back to
// 9; a V constrained to Visitor<number>, forwarded into a Visitor<number> parameter, is a type that only
// relates, and stops at its forward, line 9, both ways. The rule's neighbor (Language's should): an
// overload set written into a slot typed as itself is identity at the value's own creation, so nothing
// binds there, and what stops it is the overloaded-function-value NotYet at the value. Pinned by its
// words, so the day that stop lifts, this row goes red here and not in a program.
func TestValueOfItsSlotsTypeBindsNothing(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name, source, at, what string
	}{
		{
			"overload_set_into_its_own_type",
			valueIdentityVisitor + "const g: typeof id = id;\nconsole.log(String(g(3, 1)));\n",
			"main.ts:9:",
			"overloaded function as a value",
		},
		{
			"forward",
			valueIdentityVisitor +
				"function forward(v: Visitor<number>): number { return apply(v); }\nconst made: Visitor<number> = id;\nconsole.log(String(forward(made)));\n",
			"main.ts:10:",
			"can't be read",
		},
		{
			"generic_own_type",
			valueIdentityVisitor +
				"function forward<A extends number>(v: Visitor<A>): number { const w: Visitor<A> = v; return 1; }\nconst made: Visitor<number> = id;\nconsole.log(String(forward(made)));\n",
			"main.ts:10:",
			"can't be read",
		},
		{
			"generic_constrained",
			valueIdentityVisitor +
				"function forward<V extends Visitor<number>>(v: V): number { return apply(v); }\nconst made: Visitor<number> = id;\nconsole.log(String(forward(made)));\n",
			"main.ts:9:",
			"can't be read",
		},
		{
			"forward_differs",
			valueIdentityVisitor +
				"function applyOne(v: Visitor<1>): number { return v(3, 1); }\nfunction forward(v: Visitor<number>): number { return applyOne(v); }\nconst made: Visitor<number> = id;\nconsole.log(String(forward(made)));\n",
			"main.ts:10:",
			"can't be read",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, row.source, ".ts")
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) {
				test.Fatalf("got %v, want NotYet at %s", lowerSourceAsError, row.at)
			}
			test.Logf("%s: %s: %s", row.name, notYet.Where, notYet.What)
			if !strings.Contains(notYet.Where, row.at) || !strings.Contains(notYet.What, row.what) {
				test.Fatalf("NotYet at %s: %q, want it at %s, saying %q", notYet.Where, notYet.What, row.at, row.what)
			}
		})
	}
}
