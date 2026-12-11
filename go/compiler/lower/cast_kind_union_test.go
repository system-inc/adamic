package lower

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// kindUnionModel is tsc's shape in small: an open SyntaxKind on Node, and kinded interfaces below it, each
// with its own kind literal.
const kindUnionModel = `enum SyntaxKind { Identifier = 80, PrivateIdentifier = 81, MethodDeclaration = 174, PropertyAccessExpression = 211, ElementAccessExpression = 212, CallExpression = 213 }
interface Node { readonly kind: SyntaxKind; readonly pos: number }
interface Expression extends Node { readonly end: number }
interface Identifier extends Expression { readonly kind: SyntaxKind.Identifier; readonly text: string }
interface PropertyAccessExpression extends Expression { readonly kind: SyntaxKind.PropertyAccessExpression; readonly expression: Expression; readonly name: Identifier }
interface ElementAccessExpression extends Expression { readonly kind: SyntaxKind.ElementAccessExpression; readonly expression: Expression; readonly argumentExpression: Expression }
`

// A cast from an open-kind interface to a union of kinded interfaces (#b5w3ycg slice 4, Adamic's Nov 3 ruling)
// lowers in .ts to one tag test over exactly the target members' kinds, with the cast's own message, and a read
// through the result is checked, by the members' views. The program agrees with Node.
func TestKindUnionCastLowers(test *testing.T) {
	test.Parallel()
	source := kindUnionModel + `function target(node: Node): Expression {
	const access = node as PropertyAccessExpression | ElementAccessExpression;
	return access.expression;
}
const id: Identifier = { kind: SyntaxKind.Identifier, pos: 1, end: 2, text: 'a' };
const property: PropertyAccessExpression = { kind: SyntaxKind.PropertyAccessExpression, pos: 0, end: 3, expression: id, name: id };
const element: ElementAccessExpression = { kind: SyntaxKind.ElementAccessExpression, pos: 4, end: 6, expression: property, argumentExpression: id };
console.log(String(target(property).pos) + ' ' + String(target(element).end));
`
	program := lowersAndAgreesWithNodeAs(test, source, ".ts")
	casts, reads := 0, 0
	inspect := func(node any) bool {
		switch node := node.(type) {
		case ir.CheckedCast:
			casts++
			if node.Field != "kind" || len(node.Allowed) != 2 || node.FieldType != ir.Number || !node.CheckedFields {
				test.Errorf(
					"the cast tests %q against %d values of type %v, checked fields %v; want kind against the two members' kinds",
					node.Field,
					len(node.Allowed),
					node.FieldType,
					node.CheckedFields,
				)
			}
			// The checker orders a union's members by type id, so the kinds and the message follow its order.
			kinds := map[float64]bool{}
			for _, allowed := range node.Allowed {
				if constant, ok := allowed.(ir.NumberConstant); ok {
					kinds[constant.Value] = true
				}
			}
			if len(kinds) != 2 || !kinds[211] || !kinds[212] {
				test.Errorf("the cast allows %#v, want exactly the kinds 211 and 212", node.Allowed)
			}
			if !strings.HasPrefix(node.Message, "cast failed: this Node is not a ") ||
				!strings.Contains(node.Message, "PropertyAccessExpression") ||
				!strings.Contains(node.Message, "ElementAccessExpression") {
				test.Errorf("message %q, want the cast's own, naming both members", node.Message)
			}
		case ir.Property:
			if node.Name == "expression" {
				reads++
				if !program.CheckedRead(node) {
					test.Error("access.expression through the cast's result isn't a checked read")
				}
			}
		}
		return true
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	if casts != 1 || reads == 0 {
		test.Fatalf("got %d checked casts and %d reads of expression, want 1 and some", casts, reads)
	}
}

// What the kind-union road leaves stopped: in .a the cast is a check no proof erases, and its fix narrows by
// the tag; in .a a source whose tag can only be one of the target's kinds makes the test vacuous; and a member
// that could be written, through the source, a slot it can't hold is no checked view, refused. A member that's an
// intersection of plain objects lowers since #sm4tzrn (TestKindUnionCastIntersectionMember), and one the road
// turns away is pinned there.
func TestKindUnionCastStaysRefused(test *testing.T) {
	test.Parallel()
	cast := "function target(node: Node): Expression { return (node as PropertyAccessExpression | ElementAccessExpression).expression; }\n"
	for _, probe := range []struct{ name, source, extension, reason string }{
		{"in .a", kindUnionModel + cast, ".a", "node.kind !== SyntaxKind.PropertyAccessExpression"},
		{"in .a, both kinds", kindUnionModel + cast, ".a", "node.kind !== SyntaxKind.ElementAccessExpression"},
		{
			"vacuous in .a",
			`enum SyntaxKind { Identifier = 80, PropertyAccessExpression = 211, ElementAccessExpression = 212 }
interface Node { readonly kind: SyntaxKind.PropertyAccessExpression | SyntaxKind.ElementAccessExpression; readonly pos: number }
interface PropertyAccessExpression extends Node { readonly kind: SyntaxKind.PropertyAccessExpression; readonly expression: Node }
interface ElementAccessExpression extends Node { readonly kind: SyntaxKind.ElementAccessExpression; readonly expression: Node }
function target(node: Node): Node { return (node as PropertyAccessExpression | ElementAccessExpression).expression; }
`,
			".a",
			"whose tag test is vacuous",
		},
		{"widened slot", `enum SyntaxKind { Identifier = 80, Leaf = 90, Other = 91 }
interface Node { readonly kind: SyntaxKind; parent: Node }
interface Identifier extends Node { readonly kind: SyntaxKind.Identifier; readonly text: string }
interface Leaf extends Node { readonly kind: SyntaxKind.Leaf; parent: Identifier }
interface Other extends Node { readonly kind: SyntaxKind.Other; readonly size: number }
function target(node: Node): Node { return (node as Leaf | Other).parent; }
`, ".ts", "a cast the runtime can't check: a cast from Node to Leaf | Other, whose member Leaf can't be seen as Node"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, probe.extension)
			var refused *Refused
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &refused) && !(strings.HasPrefix(probe.reason, "stage 0 can't lower") &&
				errors.As(lowerSourceAsError, &notYet)) || !strings.Contains(lowerSourceAsError.Error(), probe.reason) {
				test.Fatalf("want a stop containing %q, got %v", probe.reason, lowerSourceAsError)
			}
		})
	}
}

// kindUnionIntersectionModel is tsc's RequireOrImportCall in small: an open kind on Node, kinded interfaces below
// it, and a member that refines CallExpression's expression to an Identifier by an intersection.
const kindUnionIntersectionModel = `interface Node { readonly kind: number }
interface CallExpression extends Node { readonly kind: 1; readonly expression: Node; readonly arguments: readonly Node[] }
interface Identifier extends Node { readonly kind: 2; readonly text: string }
interface PropertyAccess extends Node { readonly kind: 3; readonly name: Identifier }
type RequireCall = CallExpression & { readonly expression: Identifier };
`

// A kind union one of whose members is an intersection of plain objects (#sm4tzrn: tsc's RequireOrImportCall and
// BindableStaticElementAccessExpression) lowers in .ts as a union of interfaces does: one tag test over exactly the
// members' kinds, and each member's checked view, the intersection's over the checker's merged properties, so the
// expression it refines to an Identifier is a checked read. The program agrees with Node. The member
// TestKindUnionCastStaysRefused held NotYet as a later head until this, PropertyAccessExpression & Extra, lowers too.
//
// What the road still turns away keeps its stop at compile time. A write through the union of a field one member of
// an intersection declares readonly, where the merge reads it writable since another member's is, is NotYet in the
// write's words, as an interface carrier declaring it readonly is (kindUnionWriteHeld). A member intersected with a
// type parameter is no plain object, and a member whose tags can't meet is one tsc reduces to never, with no field a
// view could check: both keep castIntersectionMember's NotYet. The never member is held twice: tsc lists no property
// of it, so fieldLiteral finds no tag and kindUnionCast takes nothing even past the gate, and dropping
// viewableIntersection's reduced-never test alone leaves this row stopped (J-xapj6d3); that mutant reds
// TestIntersectionTargetKeepsItsStops' "two literal tags that can't meet" instead. Mutants red here: kindUnionCast's
// old intersection decline (both lowering rows), and kindUnionWriteHeld without its per-member readonly test ("a
// member's readonly field written through the merge").
func TestKindUnionCastIntersectionMember(test *testing.T) {
	test.Parallel()
	test.Run("tsc's refined call", func(test *testing.T) {
		test.Parallel()
		program := lowersAndAgreesWithNodeAs(test, kindUnionIntersectionModel+`function required(n: Node): string {
	const x = n as RequireCall | PropertyAccess;
	if (x.kind === 1) {
		return x.expression.text;
	}
	return x.name.text;
}
const id: Identifier = { kind: 2, text: 'fs' };
const joined: Identifier = { kind: 2, text: 'join' };
const call: CallExpression = { kind: 1, expression: id, arguments: [joined] };
const access: PropertyAccess = { kind: 3, name: joined };
console.log(required(call) + ' ' + required(access));
`, ".ts")
		casts, reads := 0, 0
		inspect := func(node any) bool {
			switch node := node.(type) {
			case ir.CheckedCast:
				casts++
				kinds := map[float64]bool{}
				for _, allowed := range node.Allowed {
					if constant, ok := allowed.(ir.NumberConstant); ok {
						kinds[constant.Value] = true
					}
				}
				if node.Field != "kind" ||
					node.FieldType != ir.Number ||
					!node.CheckedFields ||
					len(node.Allowed) != 2 ||
					!kinds[1] ||
					!kinds[3] {
					test.Errorf(
						"the cast tests %q against %#v of type %v, checked fields %v; want kind against exactly 1 and 3",
						node.Field,
						node.Allowed,
						node.FieldType,
						node.CheckedFields,
					)
				}
			case ir.Property:
				if node.Name == "expression" {
					reads++
					if !program.CheckedRead(node) {
						test.Error("x.expression through the intersection member's view isn't a checked read")
					}
				}
			}
			return true
		}
		walk(program.Main, inspect)
		for _, function := range program.Functions {
			walk(function.Body, inspect)
		}
		if casts != 1 || reads == 0 {
			test.Fatalf("got %d checked casts and %d reads of expression, want 1 and some", casts, reads)
		}
	})
	test.Run("the later head", func(test *testing.T) {
		test.Parallel()
		if _, lowerSourceAsError := lowerSourceAs(
			test,
			kindUnionModel+
				"interface Extra { readonly extra: number }\nfunction target(node: Node): Expression { return (node as (PropertyAccessExpression & Extra) | ElementAccessExpression).expression; }\n",
			".ts",
		); lowerSourceAsError != nil {
			test.Fatal(lowerSourceAsError)
		}
	})
	for _, probe := range []struct{ name, source, words string }{
		{"a member's readonly field written through the merge", `interface Node { readonly kind: number }
interface Identifier extends Node { readonly kind: 2; readonly text: string }
interface CallExpression extends Node { readonly kind: 1; expression: Node }
interface PropertyAccess extends Node { readonly kind: 3; expression: Node; readonly name: Identifier }
type FrozenCall = CallExpression & { readonly expression: Node };
function repoint(n: Node, to: Identifier): void {
	const v = n as FrozenCall | PropertyAccess;
	v.expression = to;
}
const id: Identifier = { kind: 2, text: 'fs' };
const call: CallExpression = { kind: 1, expression: id };
repoint(call, id);
console.log(String(call.expression.kind));
`, "declares expression readonly"},
		{
			"a type parameter member",
			kindUnionIntersectionModel +
				"function f<T extends object>(n: Node): Node { return n as (CallExpression & T) | PropertyAccess; }\n",
			"is an intersection",
		},
		{
			"tags that can't meet",
			kindUnionIntersectionModel +
				"type Misfit = CallExpression & { readonly kind: 2 };\nfunction f(n: Node): Node { return n as Misfit | PropertyAccess; }\n",
			"is an intersection",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) || !strings.Contains(lowerSourceAsError.Error(), probe.words) {
				test.Fatalf("want NotYet containing %q, got %v", probe.words, lowerSourceAsError)
			}
		})
	}
	// The source side of shape 2's premise 3 (Lower's should): a field the source holds readonly that every carrier of
	// the union's tags declares writable, written through the kind union's result with a value reaching the write. It's
	// main's kind-union write road, not the intersection's (#b5w3ycg head 2): kindUnionWriteHeld judges the write by
	// every declared carrier of the tags, so it lowers as the same write through two interface members or one does at
	// main (J-wp8p9nm), and a carrier declaring the field readonly, a holder the write would break, stops it in the
	// write's words. The view-site rule isn't on this road. In .a the downcast itself is refused.
	readonlySource := `interface Node { readonly kind: number; readonly flags: number }
interface Identifier extends Node { readonly kind: 2; readonly text: string }
interface CallExpression extends Node { readonly kind: 1; flags: number; readonly expression: Node }
interface PropertyAccess extends Node { readonly kind: 3; flags: number; readonly name: Identifier }
type RequireCall = CallExpression & { readonly expression: Identifier };
function mark(n: Node): void {
	const v = n as RequireCall | PropertyAccess;
	v.flags = 2;
}
const id: Identifier = { kind: 2, flags: 0, text: 'fs' };
const call: CallExpression = { kind: 1, flags: 0, expression: id };
`
	test.Run("a source's readonly field written through the merge", func(test *testing.T) {
		test.Parallel()
		lowersAndAgreesWithNodeAs(
			test,
			readonlySource+"const frozen: Node = call;\nmark(frozen);\nconsole.log(String(frozen.flags));\n",
			".ts",
		)
	})
	test.Run("a holder declaring it readonly", func(test *testing.T) {
		test.Parallel()
		_, lowerSourceAsError := lowerSourceAs(
			test,
			readonlySource+
				"interface Pinned extends Node { readonly kind: 1; readonly flags: 0 }\nconst pinned: Pinned = { kind: 1, flags: 0 };\nmark(pinned);\nconsole.log(String(pinned.flags));\n",
			".ts",
		)
		var notYet *NotYet
		if !errors.As(lowerSourceAsError, &notYet) ||
			!strings.Contains(lowerSourceAsError.Error(), "Pinned carries kind 1 but declares flags readonly") {
			test.Fatalf("want the write stopped on its readonly holder, got %v", lowerSourceAsError)
		}
	})
	test.Run("in .a", func(test *testing.T) {
		test.Parallel()
		_, lowerSourceAsError := lowerSourceAs(test, readonlySource+"mark(call);\n", ".a")
		var refused *Refused
		if !errors.As(lowerSourceAsError, &refused) {
			test.Fatalf("want the downcast refused in .a, got %v", lowerSourceAsError)
		}
	})
}

// kindUnionWriteModel is kindUnionModel's shape with fields a write can reach.
const kindUnionWriteModel = `enum SyntaxKind { Identifier = 80, PropertyAccessExpression = 211, ElementAccessExpression = 212 }
interface Node { readonly kind: SyntaxKind; readonly pos: number }
interface Identifier extends Node { readonly kind: SyntaxKind.Identifier; readonly text: string }
interface PropertyAccessExpression extends Node { readonly kind: SyntaxKind.PropertyAccessExpression; expression: Node; flags: number }
interface ElementAccessExpression extends Node { readonly kind: SyntaxKind.ElementAccessExpression; expression: Node; flags: number }
const id: Identifier = { kind: SyntaxKind.Identifier, pos: 1, text: 'a' };
const built: PropertyAccessExpression = { kind: SyntaxKind.PropertyAccessExpression, pos: 0, expression: id, flags: 0 };
const node: Node = built;
`

// A write after narrowing the kind cast's result to one member goes on main's checked-write road through that
// member's view, the road main's one-kind cast already admits: it lowers, agrees with Node, and is a checked
// SetProperty, never a raw store. Head 1 adds no write road main doesn't have.
func TestKindUnionCastNarrowedWriteIsChecked(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNodeAs(
		test,
		kindUnionWriteModel+`const access = node as PropertyAccessExpression | ElementAccessExpression;
if (access.kind === SyntaxKind.PropertyAccessExpression) {
	access.flags = 2;
}
console.log(String(access.flags) + ' ' + String(built.flags));
`,
		".ts",
	)
	writes := 0
	inspect := func(node any) bool {
		if write, ok := node.(ir.SetProperty); ok && write.Name == "flags" {
			writes++
			if !program.CheckedField(write.ViewReceiverTypeId, write.Name) {
				test.Error("the narrowed write of flags isn't a checked write")
			}
		}
		return true
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	if writes != 1 {
		test.Fatalf("want one write of flags, found %d", writes)
	}
}

// tsc's recursive describe, a child read out of the cast's view passed back as a Node and switched on by kind: the
// child's kind is then read through Node, which no view checks, and the child may be a value a view checked
// (#80cs7rz's widened read, checkViewWidenedReads). It was NotYet there until #zpzm9ta made that read checked where
// it's made, so it lowers now and agrees with Node, natively too. Mutant: readiness stripping a marked read's view
// anyway, and widenedReadsOf fails it.
func TestKindUnionCastRecursiveReadIsChecked(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNodeAs(test, kindUnionModel+`function describe(node: Node): string {
	switch (node.kind) {
		case SyntaxKind.PropertyAccessExpression:
		case SyntaxKind.ElementAccessExpression: {
			const access = node as PropertyAccessExpression | ElementAccessExpression;
			return describe(access.expression) + (access.kind === SyntaxKind.PropertyAccessExpression ? '.' + access.name.text : '[]');
		}
		case SyntaxKind.Identifier:
			return (node as Identifier).text;
	}
	return '?';
}
const id: Identifier = { kind: SyntaxKind.Identifier, pos: 1, end: 2, text: 'a' };
const property: PropertyAccessExpression = { kind: SyntaxKind.PropertyAccessExpression, pos: 0, end: 3, expression: id, name: id };
console.log(describe(property));
`, ".ts")
	if checked, _ := widenedReadsOf(test, program, "kind"); checked == 0 {
		test.Fatal("describe's node.kind isn't a widened read checked where it's made")
	}
	if code, out, errs := brandedNative(test, program); code != 0 || out != "a.a\n" {
		test.Fatalf("sanitized native exit %d, stdout %q, stderr %.300q; want a.a, as Node prints", code, out, errs)
	}
}

// Lower's read of head 1 asked which road holds each way a value cast to the kind union can be written or tested
// other than a plain write through the union, and the getter-backed tag. Each is measured where it stops on main
// (J-y4a6efa and J-gzyv3tp, the probes; J-9caypx8 for the shared-kind lie's narrowed write, which main's checked
// write stops at the write with exit 70 on both backends, and which #b5w3ycg head 2 pins as an agreement witness).
// A road that starts lowering turns its row red first, so whoever opens it reads this. The increment's row went
// when head 2 opened it: a named write, increments included, lowers and agrees with Node there
// (cast_kind_union_writes_test.go's TestKindUnionWriteLowers).
func TestKindUnionCastRoadsLowerAsked(test *testing.T) {
	test.Parallel()
	cast := "const access = node as PropertyAccessExpression | ElementAccessExpression;\n"
	for _, probe := range []struct{ name, source, words string }{
		{
			"Object.assign of a scalar",
			kindUnionWriteModel + cast + "Object.assign(access, { flags: 5 });\nconsole.log(String(access.flags));\n",
			"Object.assign on a shape not proven",
		},
		{
			"Object.assign of an object",
			kindUnionWriteModel +
				cast +
				"Object.assign(access, { expression: id });\nconsole.log(String(access.expression.kind));\n",
			"Object.assign on a shape not proven",
		},
		{
			"destructuring assignment target",
			kindUnionWriteModel +
				cast +
				"const src: { a: Node } = { a: id };\n({ a: access.expression } = src);\nconsole.log(String(access.expression.kind));\n",
			"which #b5w3ycg head 2 leaves waiting",
		},
		{
			"for-of target",
			kindUnionWriteModel +
				cast +
				"const values: number[] = [1, 2];\nfor (access.flags of values) { console.log('x'); }\nconsole.log(String(access.flags));\n",
			"which #b5w3ycg head 2 leaves waiting",
		},
		{
			"a method on the shared-kind lie",
			`enum SyntaxKind { Identifier = 80, PrivateIdentifier = 81, PropertyDeclaration = 172, MethodDeclaration = 174 }
interface Node { readonly kind: SyntaxKind; readonly pos: number }
interface Identifier extends Node { readonly kind: SyntaxKind.Identifier; readonly escapedText: string }
const id: Identifier = { kind: SyntaxKind.Identifier, pos: 2, escapedText: 'visit' };
interface MethodDeclaration extends Node { readonly kind: SyntaxKind.MethodDeclaration; readonly name: Identifier; count: number }
interface TaggedMethodDeclaration extends MethodDeclaration { tag: number; retag(): void }
interface PropertyDeclaration extends Node { readonly kind: SyntaxKind.PropertyDeclaration; readonly name: Identifier; tag: number; retag(): void }
function mark(node: Node): void {
	const member = node as TaggedMethodDeclaration | PropertyDeclaration;
	if (member.kind === SyntaxKind.MethodDeclaration) {
		member.retag();
	}
}
const method: MethodDeclaration = { kind: SyntaxKind.MethodDeclaration, pos: 1, name: id, count: 0 };
console.log('marking');
mark(method);
console.log(String(method.count));
`,
			"stage 0 can't lower a callable field retag read through a checked view, which needs a check at the call " +
				"(Adamic.md#casts.view-callable-read) yet",
		},
		{"a getter-backed tag", kindUnionModel +
			`function target(node: Node): Expression { return (node as PropertyAccessExpression | ElementAccessExpression).expression; }
const id: Identifier = { kind: SyntaxKind.Identifier, pos: 1, end: 2, text: 'a' };
const property: PropertyAccessExpression = { get kind(): SyntaxKind.PropertyAccessExpression { return SyntaxKind.PropertyAccessExpression; }, pos: 0, end: 3, expression: id, name: id };
console.log(String(target(property).pos));
`, "a getter in a checked field contract"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), probe.words) {
				test.Fatalf("want %q, got %v", probe.words, lowerSourceAsError)
			}
		})
	}
}

// The wider cast checks the same two kinds and Identifier, whose layout has no flags. It runs first so
// its proof judges both writes. The in-place cast checks its own two kinds again before evaluating the
// right side. The write can use those two kinds only when evaluating the right side cannot retag it.
const kindUnionWriteReceiverWide = `function wide(n: Node): void {
	const checked = n as PropertyAccessExpression | ElementAccessExpression | Identifier;
	console.log(String(checked.pos));
}
wide(node);
`

func TestKindUnionWriteCastReceiverRules(test *testing.T) {
	test.Parallel()
	test.Run("cast receiver lowers", func(test *testing.T) {
		test.Parallel()
		source := kindUnionWriteModel + kindUnionWriteReceiverWide + `function mark(n: Node): void {
	((n as PropertyAccessExpression | ElementAccessExpression)).flags = 5;
}
mark(node);
`
		if _, lowerSourceAsError := lowerSourceAs(test, source, ".ts"); lowerSourceAsError != nil {
			test.Fatal(lowerSourceAsError)
		}
	})
	test.Run("writable tag and a call keep the stop", func(test *testing.T) {
		test.Parallel()
		source := kindUnionWriteModel + kindUnionWriteReceiverWide + `interface WritableKind extends Node {
	kind: SyntaxKind.PropertyAccessExpression;
	flags: number;
}
interface MutableNode extends Node { kind: SyntaxKind; flags: number }
function rewrite(n: MutableNode): number {
	n.kind = SyntaxKind.Identifier;
	return 5;
}
function mark(n: Node, alias: MutableNode): void {
	(n as PropertyAccessExpression | ElementAccessExpression).flags = rewrite(alias);
}
const writable: MutableNode = { kind: SyntaxKind.PropertyAccessExpression, pos: 0, flags: 0 };
mark(writable, writable);
`
		kindUnionWriteReceiverStops(
			test,
			source,
			"Identifier carries kind SyntaxKind.Identifier but its layout holds no flags",
			"flags",
		)
	})
}

func kindUnionWriteReceiverStops(test *testing.T, source, layout, field string) {
	test.Helper()
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	var stop *NotYet
	words := "a write of " + field + " through a kind-checked cast's union, where " + layout
	if !errors.As(lowerSourceAsError, &stop) || stop.What != words {
		test.Fatalf("want NotYet %q, got %v", words, lowerSourceAsError)
	}
}

// The wider cast brings Other into the write's proof. A separate mutable view can change the tag
// after the narrower cast checked it, even though the narrower cast's declared carriers are readonly.
// The comma and update rows put the mutation inside the right side with no explicit call there.
const kindUnionWriteEffectModel = `enum K { First = 1, Second = 2, Other = 3 }
interface Base { readonly kind: K }
interface First extends Base { readonly kind: K.First; text: string }
interface Second extends Base { readonly kind: K.Second; text: string }
interface Other extends Base { readonly kind: K.Other }
type Ident = First | Second;
type Mutable<T> = { -readonly [P in keyof T]: T[P] };
interface Cell extends Mutable<Base> { text: string; spare?: string }
const cell: Cell = { kind: K.First, text: 'a', spare: 'spare' };
function wide(x: Base): void {
	const checked = x as First | Second | Other;
	console.log(String(checked.kind));
}
wide(cell);
`

func TestKindUnionWriteCastReceiverEffects(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"comma assignment", `function mark(x: Base, alias: Cell): void {
	(x as Ident).text = (alias.kind = K.Other, "b");
}
mark(cell, cell);
`},
		{"prefix increment", `function mark(x: Base, alias: Cell): void {
	(x as Ident).text = (++alias.kind, "b");
}
mark(cell, cell);
`},
		{"getter behind a plain property", `interface TextSource { readonly value: string }
const reader: TextSource = { get value(): string { return 'b'; } };
function mark(x: Base, input: TextSource): void {
	(x as Ident).text = input.value;
}
mark(cell, reader);
`},
		{"implicit ToPrimitive", `interface TextSource { toString(): string }
const obj: TextSource = { toString(): string { return 'b'; } };
function mark(x: Base, input: TextSource): void {
	(x as Ident).text = "" + input;
}
mark(cell, obj);
`},
		{"new", `class Box {}
function mark(x: Base): void {
	(x as Ident).text = (new Box(), "b");
}
mark(cell);
`},
		{"class expression", `function mark(x: Base, alias: Cell): void {
	(x as Ident).text = (class { static rewritten = (alias.kind = K.Other); }).name;
}
mark(cell, cell);
`},
		{"getter read through super", `class Source { get spelled(): string { return 'b'; } }
class Marker extends Source {
	mark(x: Base): void {
		(x as Ident).text = super.spelled;
	}
}
new Marker().mark(cell);
`},
		{
			"tagged template",
			"function tag(_: readonly string[]): string { return 'b'; }\nfunction mark(x: Base): void {\n\t(x as Ident).text = tag`b`;\n}\nmark(cell);\n",
		},
		{"await", `async function mark(x: Base): Promise<void> {
	(x as Ident).text = await 'b';
}
`},
		{"yield", `function* mark(x: Base): Generator<string, void, string> {
	(x as Ident).text = yield 'b';
}
`},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			kindUnionWriteReceiverStops(test, kindUnionWriteEffectModel+probe.source,
				"Other carries kind K.Other but its layout holds no text", "text")
		})
	}
	test.Run("delete", func(test *testing.T) {
		test.Parallel()
		// The general refusal pass stops delete before a cast's write proof is reached. Ask
		// the RHS walk directly here so the pin still checks its delete arm.
		source := kindUnionWriteEffectModel + `function mark(x: Base, alias: Cell): void {
	(x as Ident).text = (delete alias.spare, "b");
}
mark(cell, cell);
`
		program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
		if loadError != nil {
			test.Fatal(loadError)
		}
		file := program.Files()[0]
		check, release := program.Checker(context.Background(), file)
		defer release()
		lowering := &lowering{checker: check, viewSites: (&viewSiteIndex{}).sites([]*ast.SourceFile{file})}
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if node.Kind == ast.KindDeleteExpression {
				return lowering.kindUnionWriteEffect(node)
			}
			return node.ForEachChild(visit)
		}
		if !file.AsNode().ForEachChild(visit) {
			test.Fatal("delete in the right side should prevent using the receiver cast's narrower proof")
		}
	})
	test.Run("plain compound assignment lowers", func(test *testing.T) {
		test.Parallel()
		source := kindUnionWriteModel + kindUnionWriteReceiverWide + `function mark(n: Node): void {
	(n as PropertyAccessExpression | ElementAccessExpression).flags += 5;
}
mark(node);
console.log(String(built.flags));
`
		lowersAndAgreesWithNodeAs(test, source, ".ts")
	})
}
