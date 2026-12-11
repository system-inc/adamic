package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// intersectionTypes is a kind refined by a field, as tsc writes ClassThisAssignmentBlock and
// `AssignmentExpression<EqualsToken> & { readonly left: GeneratedIdentifier }`.
const intersectionTypes = "interface Node { readonly kind: number; readonly pos: number } " +
	"interface Ident extends Node { readonly text: string } " +
	"interface Assign extends Node { readonly left: Node; readonly right: Node } " +
	"type NamedAssign = Assign & { readonly left: Ident }; "

// A .ts cast to an intersection of plain objects is castRoad's structural view of the checker's merged properties
// (intersectionViewTarget, engine 1's second shape, Adamic's ruling on #db79g62): no CheckedCast, each read checked
// against the merged field. tsc's refined-field shape lowers, and so does an alias of an intersection two deep.
// Optionality comes from the merge in both orders (premise 6): `Opt & Need` and `Need & Opt` both require a. A source
// that holds the field writable, cast to an intersection one of whose members makes it readonly and another writable,
// then written, lowers (Language's pin). Mutants: castRoad without its intersection arm, and structuralViewCast
// refusing an intersection again, each red these rows.
func TestIntersectionTargetLowersAsAStructuralView(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"a kind refined by a field", intersectionTypes +
			"function f(a: Assign): string { return (a as NamedAssign).left.text; } const i: Ident = { kind: 80, pos: 0, text: 'x' }; console.log(f({ kind: 226, pos: 1, left: i, right: i }));"},
		{"an alias of an intersection two deep", intersectionTypes +
			"type Deep = NamedAssign & { readonly right: Ident }; function f(a: Assign): string { return (a as Deep).right.text; } const i: Ident = { kind: 80, pos: 0, text: 'x' }; console.log(f({ kind: 226, pos: 1, left: i, right: i }));"},
		{
			"optionality from the merge, required first",
			"interface Opt { readonly kind: number; readonly a?: number } interface Need { readonly a: number } function f(o: Opt): number { return (o as Need & Opt).a; } console.log(String(f({ kind: 1, a: 4 })));",
		},
		{
			"optionality from the merge, optional first",
			"interface Opt { readonly kind: number; readonly a?: number } interface Need { readonly a: number } function f(o: Opt): number { return (o as Opt & Need).a; } console.log(String(f({ kind: 1, a: 4 })));",
		},
		{
			"a writable source written through readonly and writable members",
			"interface RW { kind: number; a: number } interface RO { readonly a: number } function f(x: RW): void { const v = x as RO & RW; v.a = 2; } const x: RW = { kind: 1, a: 1 }; f(x); console.log(String(x.a));",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			lowered, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			if lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
			for _, function := range lowered.Functions {
				walk(function.Body, func(node any) bool {
					if cast, ok := node.(ir.CheckedCast); ok {
						test.Fatalf(
							"a CheckedCast on %s: an intersection's cast is a view with no test at the cast",
							cast.Field,
						)
					}
					return true
				})
			}
		})
	}
}

// What the intersection arm leaves stopped, or refuses. A source holding a field readonly, cast to an intersection
// whose merge makes it writable, keeps its stop, so no write through the view breaks another holder's readonly claim
// (Language's must: tsc's merge makes a field writable when any member is). A merged field typed never is refused at
// the cast, naming the field (premise 5). Two literal tags that can't meet make an intersection tsc reduces to never
// and lists no property of, so premise 5 can't see it: it keeps main's stop at the cast, in main's words (#4a97jgf). A
// member that's a type parameter keeps its stop (premise 1). In .a the view's checks are refused, as every checked
// downcast is. A row with no words holds only that the cast stays stopped; a stop row with words holds them too.
// Mutants: intersectionViewTarget without its never test reds "a field the members type apart", and without its
// reduced-never test reds "two literal tags that can't meet". The readonly source written through the merge is held
// twice: the view-site rule (castRefusal's 1900) refuses it on its own, so dropping the arm's view-site test alone
// leaves it refused (J-ezyd6v6), and no pin catches that removal alone.
func TestIntersectionTargetKeepsItsStops(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, source, extension string
		refused                 bool
		want                    string
	}{
		{
			"a readonly source written through the merge",
			"interface RO { readonly kind: number; readonly a: number } interface RW { a: number } function f(x: RO): void { const v = x as RO & RW; v.a = 2; }",
			".ts",
			false,
			"",
		},
		{
			"two literal tags that can't meet",
			"interface A { readonly kind: 1; readonly a: string } interface B { readonly kind: 2 } const a: A = { kind: 1, a: 's' }; function f(x: A): A & B { return x as A & B; } f(a); console.log('after');",
			".ts",
			false,
			"a checked view of the intersection never over A",
		},
		{
			"a field the members type apart",
			"interface A { readonly kind: number; readonly a: string } interface B { readonly a: number } function f(x: A): A & B { return x as A & B; }",
			".ts",
			true,
			"whose field a its members type so differently that no value holds it",
		},
		{
			"a member that's a type parameter",
			"interface A { readonly kind: number } function f<T extends object>(x: A): A & T { return x as A & T; }",
			".ts",
			false,
			"",
		},
		{
			"in .a",
			intersectionTypes + "function f(a: Assign): string { return (a as NamedAssign).left.text; }",
			".a",
			false,
			"",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, probe.extension)
			var refused *Refused
			var notYet *NotYet
			switch {
			case lowerSourceAsError == nil:
				test.Fatal("lowered: this cast must stay stopped")
			case !errors.As(lowerSourceAsError, &refused) && !errors.As(lowerSourceAsError, &notYet):
				test.Fatalf("want a stop, got %v", lowerSourceAsError)
			case probe.refused &&
				(!errors.As(lowerSourceAsError, &refused) || !strings.Contains(lowerSourceAsError.Error(), probe.want)):
				test.Fatalf("want a refusal holding %q, got %v", probe.want, lowerSourceAsError)
			case !probe.refused && !strings.Contains(lowerSourceAsError.Error(), probe.want):
				test.Fatalf("want a stop holding %q, got %v", probe.want, lowerSourceAsError)
			}
			test.Logf("stop: %v", lowerSourceAsError)
		})
	}
}
