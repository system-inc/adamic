package lower

import (
	"errors"
	"strings"
	"testing"
)

// castStopProbes is one program per castCause a small program reaches, each with the words its stop says in
// .ts and whether that stop is a refusal the ledger makes or a check nobody has built (#b5w3ycg, Nov 22).
var castStopProbes = []struct {
	name, source string
	refused      bool
	words        string
}{
	{"double", "function f(n: number): string { return (n as unknown) as string; }", true,
		"a cast the runtime can't check: an `as unknown as` pair from number to string proves nothing about the value; write a checked view"},
	{
		"from unknown",
		"interface User { readonly name: string } function read(x: unknown): User { return x as User; }",
		true,
		"a cast the runtime can't check: a cast from unknown to User; narrow it first",
	},
	{"primitive", "function f(x: number | string | boolean): number { return x as number; }", true,
		"a cast the runtime can't check: a cast from string | number | boolean to number, which holds a primitive no view can check; compare the primitive's typeof first"},
	{
		"class arguments",
		"class Base {} class Box<T> extends Base { readonly value: T; constructor(value: T) { super(); this.value = value; } } function f(x: Base): Box<number> { return x as Box<number>; }",
		true,
		"a cast the runtime can't check: a downcast from Base to Box<number> whose type arguments Base's class ancestry doesn't fix",
	},
	{
		"class ancestry",
		"class A { readonly n: number = 1; } class B { readonly n: number = 1; readonly m: number = 2; } function f(x: A): B { return x as B; }",
		false,
		"stage 0 can't lower a checked class cast from A to B by instanceof yet",
	},
	{"class target", "class A { readonly n = 1; } function f(x: { readonly n: number }): A { return x as A; }", false,
		"stage 0 can't lower a checked class cast from { readonly n: number; } to A by instanceof yet"},
	{
		"refinement",
		"type A = { readonly kind: 'a'; readonly n: number }; type B = { readonly kind: 'b'; readonly n: number }; function f(x: A | B): { readonly kind: 'a'; readonly n: 1 } { return x as { readonly kind: 'a'; readonly n: 1 }; }",
		true,
		"which is narrower than a member of A | B without being one",
	},
	{
		"union write",
		"type A = { kind: 'a'; readonly n: number }; type B = { kind: 'b'; readonly n: number }; function f(x: A | B): A { return x as A; }",
		true,
		"a cast the runtime can't check: a cast over A | B, whose writable field kind some member can't hold every value of",
	},
	{
		"ambiguous tag",
		"type A = { readonly kind: 'a'; readonly n: number }; type B = { readonly kind: 'a'; readonly s: string }; function f(x: A | B): A { return x as A; }",
		true,
		"whose tag field kind holds a literal in every member but doesn't tell each apart",
	},
	{
		"callable",
		"function cast(x: (n: number | string) => number | string): (n: number) => number { return x as (n: number) => number; }",
		true,
		"which asserts a call signature; prove the callable body",
	},
	{"index signature", "function f(x: object): Record<string, number> { return x as Record<string, number>; }", false,
		"stage 0 can't lower a checked dictionary view of Record<string, number> over object yet"},
	// An interface extending ReadonlyArray isn't IsArrayType, so its number index read as an index signature, and
	// tsc's NodeArray and MissingList casts were dictionary views where Node runs them over arrays (#2v3xtgm,
	// Compiler's ruling). Its base-type chain makes it an array's cast, main's sentence until arrays have a cause.
	// Pinned on a source that is no array to the checker either, as tsc's createNodeArray(...) as MissingList<T>
	// is: a `T[]` source is already an array's cast, and couldn't tell the mutant (castExtendsArray false) apart.
	// MissingList extends NodeArray, as tsc's types.ts declares it, so the checker takes the cast as a downcast
	// instead of refusing it with TS2352 before the classifier is reached.
	{
		"missing list",
		"interface NodeArray<T> extends ReadonlyArray<T> { readonly end: number } interface MissingList<T> extends NodeArray<T> { readonly isMissingList: true } function f(x: NodeArray<number>): MissingList<number> { return x as MissingList<number>; }",
		true,
		"Adamic 0.1 refuses a cast the runtime can't check; use a proven upcast",
	},
	// parser.ts:10072's shape, a union source holding the array interface, through unionCastCause.
	{
		"node or node array",
		"interface Node { readonly kind: number } interface NodeArray<T> extends ReadonlyArray<T> { readonly end: number } function f(x: Node | NodeArray<Node>): NodeArray<Node> { return x as NodeArray<Node>; }",
		true,
		"Adamic 0.1 refuses a cast the runtime can't check; use a proven upcast",
	},
	// A real array beside other members, cast to an interface extending an array (Diagnostics' should on #2v3xtgm):
	// arrayCastCause counts one array and one other member under a target castArrayLike doesn't see, so it names
	// castArrayArm, a NotYet, and these words are chosen here rather than inherited.
	{
		"node or real array",
		"interface Node { readonly kind: number } interface NodeArray<T> extends ReadonlyArray<T> { readonly end?: number } function f(x: Node | readonly Node[]): NodeArray<Node> { return x as NodeArray<Node>; }",
		false,
		"a checked cast from Node | readonly Node[] to NodeArray<Node>, which needs Array.isArray to tell Node | readonly Node[]'s arrays from its other members",
	},
	// A real dictionary, an interface with no base, keeps the dictionary view: the array test isn't so wide it
	// takes every index signature. Its values are numbers, since a MapLike<unknown> over object is the view that's
	// built now (cast_dictionary_view_test.go).
	{
		"map-like dictionary",
		"interface MapLike<T> { [index: string]: T } function f(x: object): MapLike<number> { return x as MapLike<number>; }",
		false,
		"stage 0 can't lower a checked dictionary view of MapLike<number> over object yet",
	},
	// An intersection of plain objects lowers as their merged view (cast_intersection_target_test.go, engine 1's second
	// shape); one whose member isn't a plain object, a type parameter here, keeps this stop.
	{
		"intersection",
		"interface A { readonly a: number } function f<T extends object>(x: A): A & T { return x as A & T; }",
		false,
		"stage 0 can't lower a checked view of the intersection A & T over A yet",
	},
	{
		"intersection with a callable",
		"interface A { readonly a: number } function f(x: A): A & (() => void) { return x as A & (() => void); }",
		true,
		"a cast the runtime can't check: a cast from A to () => void, which asserts a call signature; prove the callable body",
	},
	{
		"constrained type parameter",
		"interface A { readonly a: number } function f<T extends { readonly n: number }>(x: T): A & T { return x as A & T; }",
		false,
		"stage 0 can't lower a checked view of A & T over the type parameter T, constrained to { readonly n: number; } yet",
	},
	{
		"unconstrained type parameter",
		"interface A { readonly a: number } function f<T>(x: T): A & T { return x as A & T; }",
		true,
		"a cast the runtime can't check: a cast from the type parameter T to A & T, which nothing at run time can test, since T may be any type; constrain T to an object type",
	},
	// To one member or to a union of members, an untagged union's cast lowers as a checked view (#axqgdck and
	// #b5w3ycg's union target (a), untaggedUnionArm); to a union of members a literal tag tells apart, the tag road's,
	// it keeps this stop.
	{
		"untagged union",
		"interface A { readonly kind: 'a'; readonly a: number } interface B { readonly kind: 'b'; readonly b: string } interface C { readonly c: boolean } function f(x: A | B | C): A | B { return x as A | B; }",
		false,
		"stage 0 can't lower a checked view of A | B over the union A | B | C, whose members no literal tag tells apart yet",
	},
	// One object cast to a union of its downcasts lowers as union target (a)'s view (cause U of #eg3krrp, castRoad); to
	// a union holding a member no narrower than the source it keeps this stop.
	{
		"union target",
		"interface Base { readonly flags: number } interface A extends Base { readonly a: number } interface Z { readonly z: string } function f(x: Base): A | Z { return x as A | Z; }",
		false,
		"stage 0 can't lower a checked view of the union A | Z over Base, whose members no literal tag tells apart yet",
	},
	// A cast that keeps the source's own undefined lowers through its present road (cast_keeps_nullish_test.go);
	// a source's null kept as undefined is past it, and still stops with this cause.
	{
		"keeps undefined",
		"interface Base { readonly n: number } interface Sub extends Base { readonly m: number } function f(x: Base | null): Sub | undefined { return x as Sub | undefined; }",
		false,
		"stage 0 can't lower a checked cast from Base | null to Sub | undefined, which keeps undefined yet",
	},
	{"from object", "interface B { readonly b: number } function f(x: object): B { return x as B; }", false,
		"stage 0 can't lower a checked view of B over a value typed object, which names no fields yet"},
	// A cast to exactly the source without plain undefined or null is presentCast's road and lowers
	// (cast_drops_nullish_test.go); one whose source holds void is past it, and still stops with this cause.
	{"removes undefined", "interface S { readonly n: number } function f(x: S | void): S { return x as S; }", false,
		"stage 0 can't lower a checked cast from void | S to S, which removes undefined yet"},
	{
		"widened target",
		"interface Base { n: number | string } interface Sub extends Base { n: number } function f(x: Base): Sub { return x as Sub; }",
		true,
		"a cast the runtime can't check: a cast from Base to Sub, which Base can write",
	},
	{
		"array elements",
		"interface N { readonly k: number } interface I extends N { readonly t: string } function f(x: readonly N[]): readonly I[] { return x as readonly I[]; }",
		false,
		"stage 0 can't lower a checked view of the readonly array readonly I[]'s elements over readonly N[] yet",
	},
	{
		"tuple from readonly array",
		"function f(x: readonly number[]): readonly [number, ...number[]] { return x as readonly [number, ...number[]]; }",
		false,
		"which needs its length checked",
	},
	{
		"mutable array",
		"interface N { readonly k: number } interface I extends N { readonly t: string } function f(x: N[]): I[] { return x as I[]; }",
		true,
		"a cast the runtime can't check: a cast from N[] to the mutable array I[], which a write through N[] could break later",
	},
	{"tuple from array", "function f(x: number[]): [number, ...number[]] { return x as [number, ...number[]]; }", true,
		"whose length a check at the cast can't hold"},
	{
		"tuple from tuples",
		"function f(x: readonly [1] | readonly [1, 2]): readonly [1] { return x as readonly [1]; }",
		false,
		"stage 0 can't lower a checked cast from readonly [1] | readonly [1, 2] to the tuple readonly [1], which needs its length checked yet",
	},
	{
		"array arm",
		"interface P { readonly p: number } interface Q { readonly q: string } function f(x: P | Q | readonly string[]): P { return x as P; }",
		false,
		"which needs Array.isArray to tell",
	},
	{"empty source", "interface C { readonly c: number } function f(x: {}): C { return x as C; }", false,
		"stage 0 can't lower a checked view of C over a value typed {}, which holds anything but null and undefined yet"},
	{
		"type parameter target",
		"interface N { readonly k: number } function f<T extends N>(x: N): T { return x as T; }",
		false,
		"stage 0 can't lower a checked view of the type parameter T, constrained to N, over N yet",
	},
	{"mixed source", "interface O { readonly n: number } function f(x: O | string): O { return x as O; }", false,
		"stage 0 can't lower a checked cast from string | O, which holds primitives, to O, which needs a typeof test before its view yet"},
	// tsc's toBuilderStateFileInfoForMultiEmit (#bbssdcy, item 19): the source's signature is readonly, as the adapted
	// tree declares it (99-readonly-family3-views). Writable, it's a field Encoded can write wider than Info reads it,
	// which castWidenedTarget refuses, as the first control shows for another field; the second keeps a union source
	// holding a primitive on its own cause.
	{
		"field refinement",
		"interface Info { readonly version: string; signature: string | undefined } type Encoded = Omit<Info, \"signature\"> & { readonly signature: string | false | undefined }; function f(x: Encoded): Info { return x as Info; }",
		false,
		"stage 0 can't lower a checked view of Info over Encoded, which reads the field signature of Encoded narrower yet",
	},
	{
		"field refinement widening another field",
		"interface Info { readonly version: string; signature: string | undefined; count: number } type Encoded = Omit<Info, \"signature\" | \"count\"> & { readonly signature: string | false | undefined; count: number | string }; function f(x: Encoded): Info { return x as Info; }",
		true,
		"a cast the runtime can't check: a cast from Encoded to Info, which Encoded can write string | number where number is read",
	},
	{
		"field refinement from a primitive",
		"interface Info { readonly version: string; signature: string | undefined } type Encoded = Omit<Info, \"signature\"> & { readonly signature: string | false | undefined }; function f(x: Encoded | string): Info { return x as Info; }",
		false,
		", which holds primitives, to Info, which needs a typeof test before its view yet",
	},
	// Promise reads then narrower than PromiseLike, but then is a method, and item 19 rules a field: the cast keeps
	// main's sentence, as TestRecordStoragePromiseArmMeetsNoThenable pins it.
	{
		"promise from a thenable",
		"function f(x: PromiseLike<number>): Promise<number> { return x as Promise<number>; }",
		true,
		"Adamic 0.1 refuses a cast the runtime can't check; use a proven upcast",
	},
}

// TestCastStopNamesItsCause holds each cause's words and kind in .ts, and holds .a to main's one sentence,
// since item 8 refuses a checked downcast there whatever stopped it.
func TestCastStopNamesItsCause(test *testing.T) {
	test.Parallel()
	for _, probe := range castStopProbes {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			var refused *Refused
			var notYet *NotYet
			switch {
			case lowerSourceAsError == nil:
				test.Fatalf(".ts: lowered, want a stop saying %q", probe.words)
			case probe.refused &&
				!errors.As(lowerSourceAsError, &refused), !probe.refused && !errors.As(lowerSourceAsError, &notYet):
				test.Fatalf(".ts: want refused=%v, got %T: %v", probe.refused, lowerSourceAsError, lowerSourceAsError)
			case !strings.Contains(lowerSourceAsError.Error(), probe.words):
				test.Fatalf(".ts: want %q in the stop, got %v", probe.words, lowerSourceAsError)
			}
			_, lowerSourceAsError = lowerSourceAs(test, probe.source, ".a")
			if !errors.As(lowerSourceAsError, &refused) ||
				!strings.Contains(lowerSourceAsError.Error(), "Adamic 0.1 refuses a cast the runtime can't check; ") {
				test.Fatalf(".a: want main's refusal word for word, got %v", lowerSourceAsError)
			}
		})
	}
}
