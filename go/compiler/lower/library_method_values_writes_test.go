package lower

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// A delayed Array method writes what call or apply hands it, which lib's any[] Array.prototype never
// checks, so each value it writes into the receiver must be the receiver's element type, as the checker
// judges it (#gw3yrsn, Language's k3 to k10 on main 31fdd16d). k10 is an object pushed into a string[],
// which sanitized native read as a string and died on a null load under UBSan where Node throws. unshift
// has no adapter and stays NotYet. Mutant: delayedArrayWritesFit answering nil, under which push, fill,
// splice and concat lower again, and k10 dies natively under UBSan.
// Ruling: Adamic.md#classes.delayed-array-writes.
func TestDelayedArrayWritesMustFitTheElements(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, want string }{
		{"k10 push an object", `const push = Array.prototype.push;
const array = ["a", "b"];
const other = { x: 1 };
push.call(array, other);
const last = array[2] ?? "";
console.log(last.toUpperCase());`, "a delayed push writing a value that isn't the receiver's element type"},
		{"k6 push a number", `const push = Array.prototype.push;
const array = ["a", "b"];
push.call(array, 5);
console.log(String((array[2] ?? "").length));`,
			"a delayed push writing a value that isn't the receiver's element type"},
		{"k8 push through apply", `const push = Array.prototype.push;
const array = ["a", "b"];
push.apply(array, [5]);
console.log(String((array[2] ?? "").length));`,
			"a delayed push writing a value that isn't the receiver's element type"},
		{"k5 fill", `const fill = Array.prototype.fill;
const array = ["a", "b"];
fill.call(array, 5);
console.log(String((array[0] ?? "").length));`,
			"a delayed fill writing a value that isn't the receiver's element type"},
		{"k4 splice", `const splice = Array.prototype.splice;
const array = ["a", "b"];
splice.apply(array, [0, 0, 5]);
console.log(String((array[0] ?? "").length));`,
			"a delayed splice writing a value that isn't the receiver's element type"},
		{"k3 concat an array", `const concat = Array.prototype.concat;
const array = ["a", "b"];
const combined: string[] = concat.apply(array, [[5]]);
console.log(combined.join("|") + " " + String((combined[2] ?? "").length));`,
			"a delayed concat of an array whose elements aren't the receiver's element type"},
		{"k7 concat a value", `const concat = Array.prototype.concat;
const array = ["a", "b"];
const combined: string[] = concat.call(array, 5);
console.log(String((combined[2] ?? "").length));`,
			"a delayed concat of an array whose elements aren't the receiver's element type"},
		{"k9 unshift", `const unshift = Array.prototype.unshift;
const array = ["a", "b"];
unshift.call(array, 5);
console.log(String((array[0] ?? "").length));`, "delayed Array.prototype.unshift (no adapter proves"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerTypeScriptAssertionSourceError := lowerTypeScriptAssertionSource(test, probe.source)
			var pending *NotYet
			if !errors.As(lowerTypeScriptAssertionSourceError, &pending) ||
				!strings.Contains(lowerTypeScriptAssertionSourceError.Error(), probe.want) {
				test.Fatalf("want NotYet with %q, got %v", probe.want, lowerTypeScriptAssertionSourceError)
			}
		})
	}
}

// A delayed write gets the argument site's own check against the receiver's element type, not tsc's
// relation alone (Language's must on c8f64485, live on main): a string[] pushed, filled or spliced into a
// (string | number)[][] could have a number written into it through the wider view, which native read past
// the string array's end (heap-buffer-overflow under ASan), and a void function pushed where a function
// returning unknown is read is void widening. Mutant: refuseInSlot skipped for delayed writes, under which
// g1 lowers and dies natively.
// Ruling: Adamic.md#classes.delayed-array-writes.
func TestDelayedArrayWritesGetTheSlotCheck(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, want string }{
		{"g1 push", `const push = Array.prototype.push;
const inner: string[] = ["a"];
const outer: (string | number)[][] = [];
push.call(outer, inner);
const first = outer[0];
if (first !== undefined) first.push(5);
const last = inner[1] ?? "";
console.log(last.toUpperCase());`, "seen as (string | number)[]"},
		{"g6 fill", `const fill = Array.prototype.fill;
const inner: string[] = ["a"];
const outer: (string | number)[][] = [[]];
fill.call(outer, inner);
const first = outer[0];
if (first !== undefined) first.push(5);
console.log((inner[1] ?? "").toUpperCase());`, "seen as (string | number)[]"},
		{"g7 splice", `const splice = Array.prototype.splice;
const inner: string[] = ["a"];
const outer: (string | number)[][] = [];
splice.apply(outer, [0, 0, inner]);
const first = outer[0];
if (first !== undefined) first.push(5);
console.log((inner[1] ?? "").toUpperCase());`, "seen as (string | number)[]"},
		{"g2 void function", `const push = Array.prototype.push;
function make(): void {}
const fs: (() => unknown)[] = [];
push.call(fs, make);
console.log(String(fs.length));`, "a void-returning function at the argument site seen as () => unknown"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerTypeScriptAssertionSourceError := lowerTypeScriptAssertionSource(test, probe.source)
			var refused *Refused
			if !errors.As(lowerTypeScriptAssertionSourceError, &refused) ||
				!strings.Contains(lowerTypeScriptAssertionSourceError.Error(), probe.want) {
				test.Fatalf("want Refused with %q, got %v", probe.want, lowerTypeScriptAssertionSourceError)
			}
		})
	}
}

// The whole refusal registry judges a delayed write, with the receiver's element type as the value's slot
// (refuseInSlot, #b6m00y7), so each is stopped for the reason its direct twin is, whatever rule that is:
// Language's h7, a fixed object pushed into a Record<string, number>[], whose record write crashed in map.c
// natively when a second list beside the registry forgot record storage; g1's view and g2's void widening;
// and a view inside a literal written in place, whose property's slot is carried down from the element
// type as tsc would carry it. Mutants: slotType ignoring the slot a caller set, under which h7 lowers and
// dies natively; and carriedSlot carrying nothing to a literal's property, under which the literal's view
// lowers; and keepSlot not called, under which the node host object and the tuple lower.
// Ruling: Adamic.md#classes.delayed-array-writes.
func TestDelayedArrayWritesAreJudgedAsTheirDirectTwins(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, declarations, delayed, direct string }{
		{
			"h7 push",
			"const named = { a: 1 }; const records: Record<string, number>[] = [];",
			"push.call(records, named);",
			"records.push(named);",
		},
		{
			"h7 fill",
			"const named = { a: 1 }; const records: Record<string, number>[] = [{}];",
			"fill.call(records, named);",
			"records.fill(named);",
		},
		{
			"h7 splice",
			"const named = { a: 1 }; const records: Record<string, number>[] = [];",
			"splice.apply(records, [0, 0, named]);",
			"records.splice(0, 0, named);",
		},
		{
			"g1 push",
			"const inner: string[] = []; const outer: (string | number)[][] = [];",
			"push.call(outer, inner);",
			"outer.push(inner);",
		},
		{
			"g2 push",
			"function make(): void {} const fs: (() => unknown)[] = [];",
			"push.call(fs, make);",
			"fs.push(make);",
		},
		{
			"a view in a literal",
			"class Animal { name = 'a'; } class Dog extends Animal { bark(): string { return 'woof'; } } const dogs: Dog[] = []; const holders: { pets: Animal[] }[] = [];",
			"push.call(holders, { pets: dogs });",
			"holders.push({ pets: dogs });",
		},
		{
			"a view in an array literal",
			"class Animal { name = 'a'; } class Dog extends Animal { bark(): string { return 'woof'; } } const dogs: Dog[] = []; const nested: Animal[][][] = [];",
			"push.call(nested, [dogs]);",
			"nested.push([dogs]);",
		},
		// A cast is judged as the value it is against the slot it goes into (#agm7npb's castSlotWidened),
		// so as and satisfies launder no view through a delayed write either (Language's c7d and c8d).
		{
			"c7d as",
			"const inner: string[] = []; const outer: (string | number)[][] = [];",
			"push.call(outer, inner as string[]);",
			"outer.push(inner as string[]);",
		},
		{
			"c8d satisfies",
			"const inner: string[] = []; const outer: (string | number)[][] = [];",
			"push.call(outer, inner satisfies string[]);",
			"outer.push(inner satisfies string[]);",
		},
		// A Node host object is judged against the element it's written into, not the declared parameter
		// lib's any gives call (nodeHostDeclaredArgument asks slotSet; Lower's pin).
		{
			"a node host object",
			"import { performance } from \"node:perf_hooks\";\ntype View = { eventLoopUtilization(): { readonly idle: number } };\nconst views: View[] = [];",
			"push.call(views, performance);",
			"views.push(performance);",
		},
		// Lowering's own checks at a value read the slot as well, so it stays set while the value is lowered:
		// a tuple where an array goes is held as an object and read as an array (expression's check).
		{
			"a tuple where an array goes",
			"const pair: [number, number] = [1, 2]; const rows: number[][] = [];",
			"push.call(rows, pair);",
			"rows.push(pair);",
		},
		// The value was judged already, honestly, at a direct write: the delayed verdict doesn't lean on it.
		{
			"h7 after an honest direct write",
			"const named = { a: 1 }; const plain: { a: number }[] = []; plain.push(named); const records: Record<string, number>[] = [];",
			"push.call(records, named);",
			"records.push(named);",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			prefix := "const push = Array.prototype.push; const fill = Array.prototype.fill; const splice = " +
				"Array.prototype.splice;\n" +
				probe.declarations +
				"\n"
			_, delayed := lowerTypeScriptAssertionSource(test, prefix+probe.delayed+"\nconsole.log('ran');")
			_, direct := lowerTypeScriptAssertionSource(test, prefix+probe.direct+"\nconsole.log('ran');")
			if direct == nil {
				test.Fatalf("the direct twin %q lowers, so it proves nothing about the delayed write", probe.direct)
			}
			if delayed == nil || stoppedFor(delayed) != stoppedFor(direct) {
				test.Fatalf("the delayed write stopped as %v, want what its direct twin stops as: %v", delayed, direct)
			}
		})
	}
}

// stoppedFor is whether an error is a refusal or a NotYet, and what it says, without where.
func stoppedFor(sourceError error) string {
	var refused *Refused
	if errors.As(sourceError, &refused) {
		return "Refused: " + refused.What
	}
	var pending *NotYet
	if errors.As(sourceError, &pending) {
		return "NotYet: " + pending.What
	}
	return sourceError.Error()
}

// What the identity check head 1 held a delayed write to refused, the registry gives back: an object
// literal written into an array of an interface (Language's n3), a literal 5 into a (string | number)[],
// and a literal into an array of a literal union, each agreeing with Node. A part of the value whose slot
// can't be read off the element type (a computed key, or an await's operand, a parent kind carriedSlot
// doesn't model and so fails closed on), and a function written in place, whose parameters lib's any
// typed, stay NotYet. Mutant: carriedSlot letting an unlisted parent kind go, under which the await's
// operand reaches the registry against nothing and isn't stopped there.
// Ruling: Adamic.md#classes.delayed-array-writes.
func TestDelayedArrayWritesTheRegistryAdmits(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"n3 an object literal into an interface array", `interface Point { x: number; }
const push = Array.prototype.push;
const points: Point[] = [{ x: 1 }];
push.call(points, { x: 2 });
console.log(points.map((point) => String(point.x)).join(" "));`},
		{"a literal number into a union array", `const push = Array.prototype.push;
const values: (string | number)[] = ["a", 1];
push.call(values, 5);
console.log(values.map((value) => String(value)).join("|"));`},
		{"a literal into a literal union array", `const push = Array.prototype.push;
const kinds: ("a" | "b")[] = ["b"];
push.call(kinds, "a");
console.log(kinds.join("|"));`},
		// One value judged at a delayed write and at direct writes, in either order, keeps every verdict.
		{"the same value delayed and direct", `interface Point { x: number; }
const push = Array.prototype.push;
const p: Point = { x: 1 };
const points: Point[] = [];
const others: Point[] = [];
push.call(points, p);
others.push(p);
push.call(others, p);
console.log(String(points.length) + " " + String(others.length));`},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			lowersAndAgreesWithNodeAs(test, probe.source, ".ts")
		})
	}
	for _, probe := range []struct{ name, source, want string }{
		{"a computed key", `interface Point { x: number; }
const push = Array.prototype.push;
const points: Point[] = [];
push.call(points, { ["x"]: 2 });
console.log(String(points.length));`, "whose own slot can't be read off the one it's written into"},
		{"an await's operand", `class Point { x = 1; describe(): string { return "point"; } }
class Other { x = 2; label = "other"; describe(): string { return this.label; } }
interface Holder { p: Point }
async function main(): Promise<void> {
  const holders: Holder[] = [];
  Array.prototype.push.call(holders, await { p: new Other() });
  console.log(String(holders.length));
}
main();`, "whose own slot can't be read off the one it's written into"},
		{"a function written in place", `const push = Array.prototype.push;
const handlers: ((value: number) => string)[] = [];
push.call(handlers, (value: number) => String(value));
console.log(String(handlers.length));`,
			"a function written in place in a value written where the checker gives it no slot"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerTypeScriptAssertionSourceError := lowerTypeScriptAssertionSource(test, probe.source)
			var pending *NotYet
			if !errors.As(lowerTypeScriptAssertionSourceError, &pending) ||
				!strings.Contains(lowerTypeScriptAssertionSourceError.Error(), probe.want) {
				test.Fatalf("want NotYet with %q, got %v", probe.want, lowerTypeScriptAssertionSourceError)
			}
		})
	}
}

// Writes of the receiver's own element type still lower and agree with Node, through call and apply.
// Ruling: Adamic.md#classes.delayed-array-writes.
func TestDelayedArrayWritesOfTheElementsLower(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"push",
			`const push = Array.prototype.push; const array = ["a", "b"]; push.call(array, "c"); push.apply(array, ["d"]); console.log(array.join("|"));`,
		},
		{
			"fill",
			`const fill = Array.prototype.fill; const array = ["a", "b"]; fill.call(array, "z"); console.log(array.join("|"));`,
		},
		{
			"splice",
			`const splice = Array.prototype.splice; const array = ["a", "b"]; splice.apply(array, [1, 0, "c"]); console.log(array.join("|"));`,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			lowersAndAgreesWithNodeAs(test, probe.source, ".ts")
		})
	}
}

// Every Array method a delayed call reaches an adapter for is in exactly one class, a writer or a reader,
// read from libraryMethodCall's own Array.prototype switch, so a name added there without a class is a
// failure here and not an unchecked write (Compiler's change on c8f64485). Mutant: a name dropped from
// delayedArrayReaders, which this reports, and which the switch's default then makes NotYet.
// Ruling: Adamic.md#classes.delayed-array-writes.
func TestDelayedArrayMethodsAreClassified(test *testing.T) {
	test.Parallel()
	file, parseFileError := parser.ParseFile(token.NewFileSet(), "lowering_library_method_values.go", nil, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	var names []string
	ast.Inspect(file, func(node ast.Node) bool {
		family, isCase := node.(*ast.CaseClause)
		if !isCase || len(family.List) != 1 {
			return true
		}
		if literal, isLiteral := family.List[0].(*ast.BasicLit); !isLiteral || literal.Value != `"Array.prototype"` {
			return true
		}
		for _, statement := range family.Body {
			inner, isSwitch := statement.(*ast.SwitchStmt)
			if !isSwitch {
				continue
			}
			for _, clause := range inner.Body.List {
				// A switch statement's body holds only case clauses (go/ast's SwitchStmt).
				caseClause, isCaseClause := clause.(*ast.CaseClause)
				if !isCaseClause {
					test.Fatalf("a switch body holds a %T", clause)
				}
				for _, expression := range caseClause.List {
					if literal, isLiteral := expression.(*ast.BasicLit); isLiteral {
						name, unquoteError := strconv.Unquote(literal.Value)
						if unquoteError != nil {
							test.Fatal(unquoteError)
						}
						names = append(names, name)
					}
				}
			}
		}
		return false
	})
	if len(names) == 0 {
		test.Fatal("found no Array.prototype adapter names in libraryMethodCall")
	}
	for _, name := range names {
		if delayedArrayWriters[name] == delayedArrayReaders[name] {
			test.Errorf(
				"%s is a writer: %t, a reader: %t; want exactly one",
				name,
				delayedArrayWriters[name],
				delayedArrayReaders[name],
			)
		}
	}
}
