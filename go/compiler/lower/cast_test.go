package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Ruling: Adamic.md#casts.primitive-downcast.
// Ruling: Adamic.md#casts.unchecked-cast-forms.
// Ruling: Adamic.md#casts.object-union-discriminants.
// Ruling: Adamic.md#casts.a-file-checked-downcast.
func TestUncheckableCastsStayRefused(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"unknown interface",
			"interface User { readonly name: string } function read(x: unknown): User { return x as User; }",
		},
		{
			"callback signature",
			"function cast(x: (n: number | string) => number | string): (n: number) => number { return x as (n: number) => number; }",
		},
		{
			"mutable widening",
			"function cast(x: { value: 'dog' }): { value: string } { return x as { value: string }; }",
		},
		{
			"mutable union tag",
			"type A = { kind: 'a'; readonly n: number }; type B = { kind: 'b'; readonly n: number }; function f(x: A | B): A { return x as A; }",
		},
		{
			"mutable union payload",
			"type A = { readonly kind: 'a'; n: 1 }; type B = { readonly kind: 'b'; n: 2 }; function f(x: A | B): A { return x as A; }",
		},
		{"double assertion", "const n = ('wrong' as unknown) as number;"},
		{"related double assertion", "function f(n: number): number { return (n as unknown) as number; }"},
		{"primitive union", "function f(x: number | string | boolean): number { return x as number; }"},
		{"tuple length", "function f(x: readonly [1] | readonly [1, 2]): readonly [1] { return x as readonly [1]; }"},
		{
			"unrelated class",
			"class A { readonly n = 1; } class B { readonly n = 1; } function f(x: A): B { return x as B; }",
		},
		{"structural class", "class A { readonly n = 1; } function f(x: { readonly n: number }): A { return x as A; }"},
		{
			"payload refinement",
			"type A = { readonly kind: 'a'; readonly n: number }; type B = { readonly kind: 'b'; readonly n: number }; function f(x: A | B): { readonly kind: 'a'; readonly n: 1 } { return x as { readonly kind: 'a'; readonly n: 1 }; }",
		},
		{
			"duplicate literal tags",
			"type A = { readonly kind: 'a'; readonly n: number }; type B = { readonly kind: 'a'; readonly s: string }; function f(x: A | B): A { return x as A; }",
		},
		{
			"duplicate enum values",
			"enum K { A = 1, B = 1 } type A = { readonly kind: K.A; readonly n: number }; type B = { readonly kind: K.B; readonly s: string }; function f(x: A | B): A { return x as A; }",
		},
		{
			"different enums same value",
			"enum K { A = 1 } enum L { B = 1 } type A = { readonly kind: K.A; readonly n: number }; type B = { readonly kind: L.B; readonly s: string }; function f(x: A | B): A { return x as A; }",
		},
		{
			"mixed tag representations",
			"enum K { A = 1, B = 'b' } type A = { readonly kind: K.A; readonly n: number }; type B = { readonly kind: K.B; readonly s: string }; function f(x: A | B): A { return x as A; }",
		},
		{
			"erased generic argument",
			"class Base {} class Box<T> extends Base { readonly value: T; constructor(value: T) { super(); this.value = value; } } function f(x: Base): Box<number> { return x as Box<number>; }",
		},
		{
			"incompatible generic arguments",
			"class Box<T> { readonly value: T; constructor(value: T) { this.value = value; } } function f(x: Box<'a'>): Box<string> { return x as Box<string>; }",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			// In .a the fix names the forms .a accepts: it narrows by the tag, since a member cast is refused
			// there too (#m8dvvmf). In .ts each refusal names its own cause and that cause's fix (castStop,
			// pinned by TestCastStopNamesItsCause), and every one stays a refusal.
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".a")
			var refused *Refused
			if !errors.As(lowerSourceAsError, &refused) ||
				!strings.Contains(lowerSourceAsError.Error(), "adamic/no-unchecked-cast") ||
				!strings.Contains(lowerSourceAsError.Error(), "narrow a discriminated union by its tag") ||
				!strings.Contains(lowerSourceAsError.Error(), "nominal class ancestry") {
				test.Fatalf(".a: want unchecked-cast refusal and accepted forms, got %v", lowerSourceAsError)
			}
			// Two class casts are NotYet in .ts, since instanceof decides each at run time (Adamic's principle
			// on #b5w3ycg, Nov 22), and so is a union of tuples cast to one by its length (#53amvnn);
			// TestCastStopNamesItsCause pins their words.
			if probe.name == "unrelated class" || probe.name == "structural class" || probe.name == "tuple length" {
				return
			}
			_, lowerSourceAsError = lowerSourceAs(test, probe.source, ".ts")
			if !errors.As(lowerSourceAsError, &refused) ||
				!strings.Contains(lowerSourceAsError.Error(), "adamic/no-unchecked-cast") {
				test.Fatalf(".ts: want an unchecked-cast refusal, got %v", lowerSourceAsError)
			}
		})
	}
}

// A .ts cast whose only failure is an optional field the source lacks crosses on a checked view of the target
// (Adamic.md#shapes.optional-widening-end-state built for the cast site, #zkp356b): rule 3300 records the view, and
// every read of the absent field is checked there. Both shapes were refusals before: a structural source hiding the
// field, and a union member that lacks it. In .a each stays refused, as every downcast whose checks no proof erases is.
func TestOptionalOnlyCastsCrossOnTheirView(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"hidden optional field",
			"function cast(x: { readonly n: number }): { readonly n: number; readonly hidden?: number } { return x as { readonly n: number; readonly hidden?: number }; }",
		},
		{
			"a union member missing an optional field",
			"enum K { A = 1, B = 2 } interface Named { readonly name: string; readonly extra?: number } interface A { readonly kind: K.A; readonly name: string; readonly extra?: number } interface B { readonly kind: K.B; readonly name: string } function f(x: A | B): Named { return x as Named; }",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts"); lowerSourceAsError != nil {
				test.Fatalf(".ts: want the cast to cross on its view, got %v", lowerSourceAsError)
			}
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".a")
			var refused *Refused
			if !errors.As(lowerSourceAsError, &refused) {
				test.Fatalf(".a: want a refusal, got %v", lowerSourceAsError)
			}
		})
	}
}

// Ruling: Adamic.md#casts.flow-proven-cast-erased.
func TestCheckedCastProofAndElision(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, source string
		checks       int
	}{
		{
			"enum member",
			"enum K { A, B } type A = { readonly kind: K.A; readonly n: number }; type B = { readonly kind: K.B; readonly n: number }; function f(x: A | B): A { return x as A; }",
			1,
		},
		{
			"invariant mutable payload",
			"type A = { readonly kind: 'a'; n: number }; type B = { readonly kind: 'b'; n: number }; function f(x: A | B): A { return x as A; }",
			1,
		},
		{
			"sub-union",
			"enum K { A, B, C } type A = { readonly kind: K.A }; type B = { readonly kind: K.B }; type C = { readonly kind: K.C }; function f(x: A | B | C): A | C { return x as A | C; }",
			1,
		},
		{
			"class downcast",
			"class A { readonly n = 1; } class B extends A { readonly b = 2; } function f(x: A): B { return x as B; }",
			1,
		},
		{"empty subclass", "class A {} class B extends A {} function f(x: A): B { return x as B; }", 1},
		{
			"generic ancestry",
			"class Base<T> { readonly n: T; constructor(n: T) { this.n = n; } } class Derived<T> extends Base<T> {} function f(x: Base<number>): Derived<number> { return x as Derived<number>; }",
			1,
		},
		{
			"class upcast",
			"class A { readonly n = 1; } class B extends A { readonly b = 2; } function f(x: B): A { return x as A; }",
			0,
		},
		{
			"flow narrowing",
			"type A = { readonly kind: 'a' }; type B = { readonly kind: 'b' }; function f(x: A | B): void { if (x.kind === 'a') { const a = x as A; } }",
			0,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			// The tag casts are .ts, where they stay checked casts: in .a a downcast whose checks no proof
			// erases is refused (#m8dvvmf). A class downcast keeps its identity test in .a too.
			extension := ".a"
			switch probe.name {
			case "enum member", "invariant mutable payload", "sub-union":
				extension = ".ts"
			}
			program, lowerSourceAsError := lowerSourceAs(test, probe.source, extension)
			if lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
			checks := 0
			for _, function := range program.Functions {
				if function.Name == "checked_class_cast" {
					checks++
				}
				walk(function.Body, func(node any) bool {
					if _, ok := node.(ir.CheckedCast); ok {
						checks++
					}
					return true
				})
			}
			if checks != probe.checks {
				test.Fatalf("got %d checks, want %d", checks, probe.checks)
			}
		})
	}
}
