package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// kindUnionWritesModel is the head 2 probe's shape: an open SyntaxKind on Node, and two kinded interfaces that
// both declare flags as a number and operand as a Node.
const kindUnionWritesModel = `enum SyntaxKind { Identifier = 80, StringLiteral = 11, NumericLiteral = 9, PropertyAccessExpression = 211, ElementAccessExpression = 212 }
interface Node { readonly kind: SyntaxKind; readonly pos: number }
interface Identifier extends Node { readonly kind: SyntaxKind.Identifier; readonly text: string }
interface PropertyAccessExpression extends Node { readonly kind: SyntaxKind.PropertyAccessExpression; flags: number; operand: Node; readonly name: Identifier }
interface ElementAccessExpression extends Node { readonly kind: SyntaxKind.ElementAccessExpression; flags: number; operand: Node; readonly index: number }
const id: Identifier = { kind: SyntaxKind.Identifier, pos: 1, text: 'a' };
const built: ElementAccessExpression = { kind: SyntaxKind.ElementAccessExpression, pos: 0, flags: 0, operand: id, index: 2 };
const held: Node = built;
`

// A named write through a kind-checked cast's union (#b5w3ycg head 2, Adamic's ruling of Nov 17) lowers when every
// declared type carrying one of the cast's kinds declares the field with one type: the probe's w1, through the cast,
// through a local and through an alias, of a number and of an object. A compound or logical assignment, an increment
// and a decrement are named writes too, reading and writing the one slot the ruling's fourth condition holds. Each
// agrees with Node, and every write of the field is a checked SetProperty, main's checked-write road, never a raw
// store.
func TestKindUnionWriteLowers(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, write string }{
		{
			"object field",
			"function mark(node: Node): void { (node as PropertyAccessExpression | ElementAccessExpression).operand = held; }\nmark(held);\nconsole.log(String(built.operand.pos));\n",
		},
		{
			"through the cast",
			"function mark(node: Node): void { (node as PropertyAccessExpression | ElementAccessExpression).flags = 5; }\nmark(held);\n",
		},
		{
			"through a local",
			"function mark(node: Node): void { const access = node as PropertyAccessExpression | ElementAccessExpression; access.flags = 5; }\nmark(held);\n",
		},
		{
			"through an alias",
			"type AccessExpression = PropertyAccessExpression | ElementAccessExpression;\nfunction mark(node: Node): void { const access = node as AccessExpression; access.flags = 5; }\nmark(held);\n",
		},
		{
			"compound",
			"function mark(node: Node): void { const access = node as PropertyAccessExpression | ElementAccessExpression; access.flags += 3; access.flags *= 2; }\nmark(held);\n",
		},
		{
			"increment and decrement",
			"function mark(node: Node): void { const access = node as PropertyAccessExpression | ElementAccessExpression; access.flags++; ++access.flags; access.flags--; }\nmark(held);\n",
		},
		{
			"logical",
			"function mark(node: Node): void { const access = node as PropertyAccessExpression | ElementAccessExpression; access.flags ||= 3; access.flags &&= 4; }\nmark(held);\n",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program := lowersAndAgreesWithNodeAs(
				test,
				kindUnionWritesModel+probe.write+"console.log(String(built.flags));\n",
				".ts",
			)
			writes := 0
			inspect := func(node any) bool {
				if write, ok := node.(ir.SetProperty); ok && (write.Name == "flags" || write.Name == "operand") {
					writes++
					if !program.CheckedField(write.ViewReceiverTypeId, write.Name) {
						test.Errorf("the write of %s through the union isn't a checked write", write.Name)
					}
				}
				return true
			}
			walk(program.Main, inspect)
			for _, function := range program.Functions {
				walk(function.Body, inspect)
			}
			if writes == 0 {
				test.Fatal("found no write through the union")
			}
		})
	}
}

// What the ruling's fourth condition leaves NotYet, at compile time: a declared type carrying one of the cast's
// kinds whose layout holds no slot for the field (the probe's w2, BareElement) waits under #x0nd1mh; one holding
// it optional (LooseElement) beside a member holding it required declares it apart, number | undefined, whose
// representation isn't the number's (slot_writes_test.go pins a union whose members all hold it optional); one
// declaring the field readonly (Frozen) promised it never changes; two declared types sharing a kind
// and declaring the field with different types (the probe's w3, StringLiteral and NumericText, a valid program
// Node runs, an interface or an intersection alias, or one declaring it unknown, whose storage isn't the number's)
// can't take the write at all. An element write stays as head 1 left it, since head 2 ruled a named write alone; a
// delete is refused before it's judged, as any delete is.
func TestKindUnionWriteStaysNotYet(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"holds no", kindUnionWritesModel +
			`interface BareElement extends Node { readonly kind: SyntaxKind.ElementAccessExpression }
const bare: BareElement = { kind: SyntaxKind.ElementAccessExpression, pos: 0 };
function mark(node: Node): void { (node as PropertyAccessExpression | ElementAccessExpression).flags = 5; }
mark(bare);
`},
		{"holds it optional", kindUnionWritesModel +
			`interface LooseElement extends Node { readonly kind: SyntaxKind.ElementAccessExpression; flags?: number }
const loose: LooseElement = { kind: SyntaxKind.ElementAccessExpression, pos: 0 };
function mark(node: Node): void { (node as PropertyAccessExpression | ElementAccessExpression).flags = 5; }
mark(loose);
`},
		{"declares it readonly", kindUnionWritesModel +
			`interface Frozen extends Node { readonly kind: SyntaxKind.ElementAccessExpression; readonly flags: number; operand: Node }
const frozen: Frozen = { kind: SyntaxKind.ElementAccessExpression, pos: 0, flags: 3, operand: id };
function mark(node: Node): void { (node as PropertyAccessExpression | ElementAccessExpression).flags = 5; }
mark(frozen);
`},
		{"declared apart", `enum SyntaxKind { Identifier = 80, StringLiteral = 11, NumericLiteral = 9 }
interface Node { readonly kind: SyntaxKind; readonly pos: number }
interface StringLiteral extends Node { readonly kind: SyntaxKind.StringLiteral; text: string }
interface NumericText extends Node { readonly kind: SyntaxKind.StringLiteral; text: number }
interface NumericLiteral extends Node { readonly kind: SyntaxKind.NumericLiteral; text: string }
const odd: NumericText = { kind: SyntaxKind.StringLiteral, pos: 0, text: 7 };
function retext(node: Node): void { (node as StringLiteral | NumericLiteral).text = 'x'; }
retext(odd);
console.log(String(odd.text + 1));
`},
		{
			"declared apart by an intersection",
			`enum SyntaxKind { Identifier = 80, StringLiteral = 11, NumericLiteral = 9 }
interface Node { readonly kind: SyntaxKind; readonly pos: number }
interface StringLiteral extends Node { readonly kind: SyntaxKind.StringLiteral; text: string }
interface NumericLiteral extends Node { readonly kind: SyntaxKind.NumericLiteral; text: string }
type NumericText = Node & { readonly kind: SyntaxKind.StringLiteral; text: number };
const odd: NumericText = { kind: SyntaxKind.StringLiteral, pos: 0, text: 7 };
function retext(node: Node): void { (node as StringLiteral | NumericLiteral).text = 'x'; }
retext(odd);
console.log(String(odd.text + 1));
`,
		},
		{"declared unknown", kindUnionWritesModel +
			"interface Loose extends Node { readonly kind: SyntaxKind.ElementAccessExpression; flags: unknown; operand: Node }\nfunction mark(node: Node): void { (node as PropertyAccessExpression | ElementAccessExpression).flags = 5; }\nmark(held);\n"},
		{"element write", kindUnionWritesModel +
			"function mark(node: Node): void { (node as PropertyAccessExpression | ElementAccessExpression)['flags'] = 1; }\nmark(held);\n"},
	} {
		want := map[string][]string{
			"holds no": {
				"a write of flags through a kind-checked cast's union, where BareElement carries kind SyntaxKind.ElementAccessExpression but its layout holds no flags",
			},
			"holds it optional": {
				"a write of flags through a kind-checked cast's union, where ",
				" share kind SyntaxKind.ElementAccessExpression but declare flags as ",
				"LooseElement",
				"number | undefined",
			},
			"declares it readonly": {
				"a write of flags through a kind-checked cast's union, where Frozen carries kind SyntaxKind.ElementAccessExpression but declares flags readonly",
			},
			"declared apart": {
				"a write of text through a kind-checked cast's union, where ",
				" share kind SyntaxKind.StringLiteral but declare text as ",
				"StringLiteral",
				"NumericText",
			},
			"declared apart by an intersection": {
				"a write of text through a kind-checked cast's union, where StringLiteral and NumericText share kind SyntaxKind.StringLiteral but declare text as string and number",
			},
			"declared unknown": {
				"a write of flags through a kind-checked cast's union, where ",
				" share kind SyntaxKind.ElementAccessExpression but declare flags as ",
				"unknown",
			},
			"element write": {
				"other than a named assignment, increment or decrement, which #b5w3ycg head 2 leaves waiting",
			},
		}[probe.name]
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) {
				test.Fatalf("want NotYet at the write, got %v", lowerSourceAsError)
			}
			for _, words := range want {
				if !strings.Contains(lowerSourceAsError.Error(), words) {
					test.Fatalf("want NotYet containing %q, got %v", words, lowerSourceAsError)
				}
			}
		})
	}
}

const kindUnionSignatureTags = `enum SyntaxKind { ArrowFunction = 1, FunctionExpression = 2, Other = 3, ArrowAlias = 1 }
interface Node { readonly kind: SyntaxKind; readonly pos: number }
`

const kindUnionSignatureBase = `interface SignatureBase extends Node { readonly kind: SyntaxKind.ArrowFunction | SyntaxKind.FunctionExpression }
`

const kindUnionSignatureMembers = `interface ArrowFunction extends SignatureBase { readonly kind: SyntaxKind.ArrowFunction; flowNode: Node | undefined }
interface FunctionExpression extends SignatureBase { readonly kind: SyntaxKind.FunctionExpression; flowNode: Node | undefined }
`

const kindUnionSignatureWrite = `const flow: Node = { kind: SyntaxKind.Other, pos: 7 };
function mark(node: Node): void {
    const seen = node as ArrowFunction | FunctionExpression;
    seen.flowNode = flow;
    if (seen.flowNode !== undefined) console.log("" + seen.flowNode.pos);
}
`

const kindUnionSignatureHonest = kindUnionSignatureTags +
	kindUnionSignatureBase +
	`interface ArrowFunction extends SignatureBase { readonly kind: SyntaxKind.ArrowFunction; flowNode: Node }
interface FunctionExpression extends SignatureBase { readonly kind: SyntaxKind.FunctionExpression; flowNode: Node }
const flow: Node = { kind: SyntaxKind.Other, pos: 7 };
function mark(node: Node): void {
    const seen = node as ArrowFunction | FunctionExpression;
    seen.flowNode = flow;
    if (seen.kind === SyntaxKind.ArrowFunction) console.log("" + seen.flowNode.pos);
    if (seen.kind === SyntaxKind.FunctionExpression) console.log("" + seen.flowNode.pos);
}
const arrow: ArrowFunction = { kind: SyntaxKind.ArrowFunction, pos: 0, flowNode: { kind: SyntaxKind.Other, pos: 0 } };
const expression: FunctionExpression = { kind: SyntaxKind.FunctionExpression, pos: 1, flowNode: { kind: SyntaxKind.Other, pos: 0 } };
mark(arrow);
mark(expression);
`
const kindUnionSignatureBare = kindUnionSignatureTags +
	kindUnionSignatureBase +
	kindUnionSignatureMembers +
	kindUnionSignatureWrite +
	`const bare: SignatureBase = { kind: SyntaxKind.ArrowFunction, pos: 0 };
mark(bare);
`
const kindUnionSignatureWrongSlot = kindUnionSignatureTags +
	kindUnionSignatureBase +
	`interface NumericSignature extends Node { readonly kind: SyntaxKind.ArrowFunction | SyntaxKind.FunctionExpression; flowNode: number }
` +
	kindUnionSignatureMembers +
	kindUnionSignatureWrite +
	`const numeric: NumericSignature = { kind: SyntaxKind.ArrowFunction, pos: 0, flowNode: 3 };
mark(numeric);
`
const kindUnionSignatureAlias = kindUnionSignatureTags +
	kindUnionSignatureBase +
	`interface AliasSignature extends Node { readonly kind: SyntaxKind.ArrowFunction | SyntaxKind.ArrowAlias }
` +
	kindUnionSignatureMembers +
	kindUnionSignatureWrite +
	`const alias: AliasSignature = { kind: SyntaxKind.ArrowAlias, pos: 0 };
mark(alias);
`

// The native leg is the plain probe table because native agreement uses registered .a products.
func TestKindUnionWriteDistinctTagBaseLowers(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNodeAs(test, kindUnionSignatureHonest, ".ts")
}

// The native leg is the plain probe table because native agreement uses registered .a products.
func TestKindUnionWriteDistinctTagBaseStillMeetsReach(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source, want string }{
		{"missing slot", kindUnionSignatureBare, "a value reaching it is built as SignatureBase without flowNode"},
		{
			"different slot type",
			kindUnionSignatureWrongSlot,
			"a value reaching it is built as NumericSignature, whose flowNode is number, not Node | undefined",
		},
		{
			"enum alias",
			kindUnionSignatureAlias,
			"AliasSignature carries kind SyntaxKind.ArrowFunction but its layout holds no flowNode",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, row.source, ".ts")
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) || !strings.Contains(notYet.What, row.want) {
				test.Fatalf("want NotYet containing %q, got %v", row.want, lowerSourceAsError)
			}
		})
	}
}

// The native leg of the runnable rows is the plain probe table because native agreement uses registered .a products.
func TestKindUnionWriteJudgesInlineProofMembers(test *testing.T) {
	test.Parallel()
	source := kindUnionWritesModel + `function mark(node: Node): void {
    (node as { readonly kind: SyntaxKind.NumericLiteral; readonly pos: number; flags: number } | { readonly kind: SyntaxKind.StringLiteral; readonly pos: number; flags: number | undefined }).flags = 5;
}
`
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	var notYet *NotYet
	if !errors.As(lowerSourceAsError, &notYet) || !strings.Contains(notYet.What, "but they declare flags as ") {
		test.Fatalf("want the inline proof members to disagree on the slot, got %v", lowerSourceAsError)
	}
}

// In .a the cast is refused before any write is judged: its tag test is a check no proof erases, and the fix
// narrows by the tag (head 1's refusal), so a named write through the union never reaches head 2's judgment there.
func TestKindUnionWriteInAStopsAtTheCast(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(
		test,
		kindUnionWritesModel+
			"function mark(node: Node): void { (node as PropertyAccessExpression | ElementAccessExpression).flags = 5; }\nmark(held);\n",
		".a",
	)
	var refused *Refused
	if !errors.As(lowerSourceAsError, &refused) ||
		!strings.Contains(lowerSourceAsError.Error(), "node.kind !== SyntaxKind.") ||
		strings.Contains(lowerSourceAsError.Error(), "a write of flags") {
		test.Fatalf("want the cast's refusal, narrowing by the tag, got %v", lowerSourceAsError)
	}
}

// A carrier declared in a module the program only imports a type from is a carrier too: a value can be built at
// Odd though nothing of types.ts runs, and moduleOrder, holding the runnable modules alone, would leave it out, so
// condition four would never see Odd's string beside the members' number (Lower's must on head 2, J-zpw3w0m showed
// it lowering on c6159983). The index reads every file the program holds (load.Program.SourceFiles). Mutant: the
// index walks moduleOrder again, and this program lowers.
func TestKindUnionWriteJudgesTypeOnlyImports(test *testing.T) {
	test.Parallel()
	kinds := `export enum SyntaxKind { Identifier = 80, PropertyAccessExpression = 211, ElementAccessExpression = 212 }
export interface Node { readonly kind: SyntaxKind; readonly pos: number }
export interface PropertyAccessExpression extends Node { readonly kind: SyntaxKind.PropertyAccessExpression; flags: number }
export interface ElementAccessExpression extends Node { readonly kind: SyntaxKind.ElementAccessExpression; flags: number }
`
	types := `import type { Node, SyntaxKind } from './kinds';
export interface Odd extends Node { readonly kind: SyntaxKind.PropertyAccessExpression; flags: string }
`
	main := `import { SyntaxKind } from './kinds';
import type { Node, PropertyAccessExpression, ElementAccessExpression } from './kinds';
import type { Odd } from './types';
const odd: Odd = { kind: SyntaxKind.PropertyAccessExpression, pos: 0, flags: 'x' };
function mark(node: Node): void { (node as PropertyAccessExpression | ElementAccessExpression).flags = 5; }
mark(odd);
console.log(typeof odd.flags);
`
	_, lowerModulesError := lowerModules(test, map[string]string{"kinds.ts": kinds, "types.ts": types, "main.ts": main})
	var notYet *NotYet
	if !errors.As(lowerModulesError, &notYet) ||
		!strings.Contains(
			lowerModulesError.Error(),
			"Odd share kind SyntaxKind.PropertyAccessExpression but declare flags as",
		) {
		test.Fatalf("want NotYet naming Odd beside PropertyAccessExpression, got %v", lowerModulesError)
	}
}

// A carrier whose field is any is refused before the write is judged, by the rule that every read of an any member
// through a typed view is unchecked, so "one written type" never meets an any (Lower's should on head 2).
func TestKindUnionWriteAnyCarrierIsRefused(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(
		test,
		kindUnionWritesModel+
			"interface Loose extends Node { readonly kind: SyntaxKind.ElementAccessExpression; flags: any; operand: Node }\nfunction mark(node: Node): void { (node as PropertyAccessExpression | ElementAccessExpression).flags = 5; }\nmark(held);\n",
		".ts",
	)
	var refused *Refused
	if !errors.As(lowerSourceAsError, &refused) ||
		!strings.Contains(lowerSourceAsError.Error(), "a member typed any (flags, declared)") {
		test.Fatalf("want the any member's refusal, got %v", lowerSourceAsError)
	}
}

// The reach pins' pieces (Adamic's amendment of Nov 19): mark writes flags through the union, a lie builds flags
// as a string beside the members' number, the honest literal builds it as ElementAccessExpression does, and read
// shows Node what the write left.
const kindUnionReachMark = "function mark(node: Node): void { (node as PropertyAccessExpression | ElementAccessExpression).flags = 5; }\n"
const kindUnionReachLie = "{ kind: SyntaxKind.ElementAccessExpression, pos: 0, flags: 'x' }"
const kindUnionReachHonest = "{ kind: SyntaxKind.ElementAccessExpression, pos: 0, flags: 1, operand: id, index: 2 }"
const kindUnionReachRead = "console.log(typeof odd.flags + ' ' + String(odd.flags));\n"

// kindUnionReachBuiltAs opens the words of a write a reaching value's built type stops.
const kindUnionReachBuiltAs = "a write of flags through a kind-checked cast's union, where a value reaching it is built as "

// kindUnionReachRow is a program after the model and mark, judged by reach: want is its NotYet's words exactly, or
// empty for a program that lowers and agrees with Node.
type kindUnionReachRow struct{ name, source, want string }

// judgeKindUnionReach runs each row as its own parallel subtest.
func judgeKindUnionReach(test *testing.T, rows []kindUnionReachRow) {
	test.Helper()
	for _, row := range rows {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := kindUnionWritesModel + kindUnionReachMark + row.source
			if row.want == "" {
				lowersAndAgreesWithNodeAs(test, source, ".ts")
				return
			}
			_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) {
				test.Fatalf("want NotYet at the write, got %v", lowerSourceAsError)
			}
			if notYet.What != row.want {
				test.Fatalf("want NotYet %q, got %q", row.want, notYet.What)
			}
		})
	}
}

// Lower's seven rows: a value built at a type no declaration names, so the declared index never sees it, and only
// reach stops the write of a number into its string's slot. An annotated literal type, a kind written as const, an
// inline intersection, a return's and a parameter's literal type, a literal whose kind widens to the open
// SyntaxKind, and one cast `as Node`, whose layout holds no flags at all. Their controls, a literal declared as
// ElementAccessExpression and one built with a number, lower and agree. Mutant: checkSlotWrites returns at once,
// and widened kind lowers.
func TestKindUnionWriteReachesTypesNoDeclarationNames(test *testing.T) {
	test.Parallel()
	annotated := kindUnionReachBuiltAs +
		"{ readonly kind: SyntaxKind.ElementAccessExpression; readonly pos: number; flags: string; }, whose flags is string, not number"
	judgeKindUnionReach(test, []kindUnionReachRow{
		{
			"annotated literal",
			"const odd: { readonly kind: SyntaxKind.ElementAccessExpression; readonly pos: number; flags: string } = " +
				kindUnionReachLie +
				";\nmark(odd);\n" +
				kindUnionReachRead,
			annotated,
		},
		{
			"as const kind",
			"const odd = { kind: SyntaxKind.ElementAccessExpression as const, pos: 0, flags: 'x' };\nmark(odd);\n" +
				kindUnionReachRead,
			kindUnionReachBuiltAs +
				"{ kind: SyntaxKind.ElementAccessExpression; pos: number; flags: string; }, whose flags is string, not number",
		},
		{
			"inline intersection",
			"const odd: Node & { readonly kind: SyntaxKind.ElementAccessExpression; flags: string } = " +
				kindUnionReachLie +
				";\nmark(odd);\n" +
				kindUnionReachRead,
			kindUnionReachBuiltAs +
				"Node & { readonly kind: SyntaxKind.ElementAccessExpression; flags: string; }, whose flags is string, not number",
		},
		{
			"return type",
			"function build(): { readonly kind: SyntaxKind.ElementAccessExpression; readonly pos: number; " +
				"flags: string } { return " +
				kindUnionReachLie +
				"; }\nconst odd = build();\nmark(odd);\n" +
				kindUnionReachRead,
			annotated,
		},
		{
			"parameter type",
			"function take(odd: { readonly kind: SyntaxKind.ElementAccessExpression; readonly pos: number; flags: " +
				"string }): void { mark(odd); " +
				kindUnionReachRead +
				"}\ntake(" +
				kindUnionReachLie +
				");\n",
			annotated,
		},
		{
			"widened kind",
			"const odd = " + kindUnionReachLie + ";\nmark(odd);\n" + kindUnionReachRead,
			kindUnionReachBuiltAs +
				"{ kind: SyntaxKind; pos: number; flags: string; }, whose flags is string, not number",
		},
		{
			"as Node",
			"const odd = " +
				kindUnionReachLie +
				" as Node;\nmark(odd);\nconsole.log(String((odd as ElementAccessExpression).flags));\n",
			kindUnionReachBuiltAs + "Node, whose layout holds no flags",
		},
		{
			"declared control",
			"const odd: ElementAccessExpression = " + kindUnionReachHonest + ";\nmark(odd);\n" + kindUnionReachRead,
			"",
		},
		{
			"unannotated control",
			"const odd = { kind: SyntaxKind.ElementAccessExpression as const, pos: 0, flags: 1 };\nmark(odd);\n" +
				kindUnionReachRead,
			"",
		},
	})
}

// A generic interface's instance at a string, Kinded<string>, is declared, so the declared index meets Kinded<F>
// beside ElementAccessExpression and refuses first: its flags is F, which no number relates to both ways.
func TestKindUnionWriteReachesAGenericInstance(test *testing.T) {
	test.Parallel()
	judgeKindUnionReach(test, []kindUnionReachRow{
		{
			"generic instance",
			"interface Kinded<F> extends Node { readonly kind: SyntaxKind.ElementAccessExpression; flags: F }\n" +
				"const odd: Kinded<string> = " +
				kindUnionReachLie +
				";\nmark(odd);\n" +
				kindUnionReachRead,
			"a write of flags through a kind-checked cast's union, where ElementAccessExpression and Kinded<F> share kind SyntaxKind.ElementAccessExpression but declare flags as number and F",
		},
	})
}

// Language's four roads a lie can take to the write, each stopped where the lie was built, and the honest twin of
// each lowering and agreeing: a value seen through a checked view and cast back, or spread out of one; a closure's
// captured literal, or one the closure builds; a spread of a reaching allocation; and a generic factory called at a
// string, beside one called at a number alone or at both. The spread's honest twin stops earlier, at main's own
// whole-object copy of a value of checked view type, so it isn't pinned here.
func TestKindUnionWriteReachOnLanguagesRoads(test *testing.T) {
	test.Parallel()
	widened := kindUnionReachBuiltAs +
		"{ kind: SyntaxKind; pos: number; flags: string; }, whose flags is string, not number"
	factory := "function make<F>(flags: F): { readonly kind: SyntaxKind.ElementAccessExpression; readonly pos: number; flags: F } { return { kind: SyntaxKind.ElementAccessExpression, pos: 0, flags }; }\n"
	judgeKindUnionReach(test, []kindUnionReachRow{
		{"view lie", "const odd = " +
			kindUnionReachLie +
			";\nconst seen: Node = odd;\nmark(seen as ElementAccessExpression);\n" +
			kindUnionReachRead, widened},
		{"view spread lie", "const lie = " +
			kindUnionReachLie +
			";\nconst seen: Node = lie;\nconst odd = { ...(seen as ElementAccessExpression) };\nmark(odd);\n" +
			kindUnionReachRead, widened},
		{"view honest", "const odd: ElementAccessExpression = " +
			kindUnionReachHonest +
			";\nconst seen: Node = odd;\nmark(seen as ElementAccessExpression);\n" +
			kindUnionReachRead, ""},
		{
			"closure lie",
			"const odd = " + kindUnionReachLie + ";\nconst run = (): void => mark(odd);\nrun();\n" + kindUnionReachRead,
			widened,
		},
		{"closure literal", "const run = (): void => { const odd = " +
			kindUnionReachLie +
			"; mark(odd); " +
			kindUnionReachRead +
			"};\nrun();\n", widened},
		{"closure honest", "const odd: ElementAccessExpression = " +
			kindUnionReachHonest +
			";\nconst run = (): void => mark(odd);\nrun();\n" +
			kindUnionReachRead, ""},
		{
			"spread lie",
			"const lie = " + kindUnionReachLie + ";\nconst odd = { ...lie };\nmark(odd);\n" + kindUnionReachRead,
			widened,
		},
		{"factory lie", factory + "const odd = make('x');\nmark(odd);\n" + kindUnionReachRead, kindUnionReachBuiltAs +
			"{ readonly kind: SyntaxKind.ElementAccessExpression; readonly pos: number; flags: string; }, whose flags is string, not number"},
		{"factory honest", factory + "const odd = make(1);\nmark(odd);\n" + kindUnionReachRead, ""},
		{"factory both", factory +
			"const odd = make(1);\nmark(odd);\nconst other = make('x');\nconsole.log(other.flags);\n" +
			kindUnionReachRead, ""},
	})
}

// Two more of Language's roads, each NotYet at the write, each held by the words' opening and a fragment the
// stop is sure to say, since which judgment names it first isn't what they pin.
func TestKindUnionWriteReachOnLanguagesAttack(test *testing.T) {
	test.Parallel()
	opening := "a write of flags through a kind-checked cast's union, where "
	for _, probe := range []struct{ name, source, fragment string }{
		// s01: Lazy is shaped like ElementAccessExpression's carrier, but its flags is a get and set pair, so a test of
		// the field's shape alone would miss it. On Node the setter runs; natively a raw slot store there would write
		// past a layout that holds no flags field.
		{
			"accessor class",
			"class Lazy { readonly kind = SyntaxKind.ElementAccessExpression as const; readonly pos = 0; operand: " +
				"Node = id; readonly index = 2; stored = 1; get flags(): number { return this.stored; } set " +
				"flags(value: number) { console.log('set ' + String(value)); this.stored = value; } }\n" +
				"const odd = new Lazy();\nmark(odd);\n" +
				kindUnionReachRead,
			"holds no flags",
		},
		// s05: an honest ElementAccessExpression and a lie built with flags a string, both in one array and each passed
		// to mark, so reach has to see every site that reaches the write, not only the first.
		{"array of both", "const honest: ElementAccessExpression = " +
			kindUnionReachHonest +
			";\nconst odd = " +
			kindUnionReachLie +
			";\nconst nodes: Node[] = [honest, odd];\nfor (const node of nodes) mark(node);\n" +
			kindUnionReachRead, ""},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, kindUnionWritesModel+kindUnionReachMark+probe.source, ".ts")
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) {
				test.Fatalf("want NotYet at the write, got %v", lowerSourceAsError)
			}
			if !strings.HasPrefix(notYet.What, opening) || !strings.Contains(notYet.What, probe.fragment) {
				test.Fatalf("want NotYet opening %q and holding %q, got %q", opening, probe.fragment, notYet.What)
			}
		})
	}
}

// A receiver whose reach isn't known is NotYet, never admitted: a write in a callback handed to forEach, in one
// passed to a function that calls it, and in a function nothing calls. Mutant: the unknown reach admits, and a
// row here lowers.
func TestKindUnionWriteUnknownReachStaysNotYet(test *testing.T) {
	test.Parallel()
	unknown := "a write of flags through a kind-checked cast's union, where what reaches its receiver isn't known"
	judgeKindUnionReach(test, []kindUnionReachRow{
		{"forEach", "const odd: ElementAccessExpression = " +
			kindUnionReachHonest +
			";\n[odd].forEach(mark);\n" +
			kindUnionReachRead, unknown},
		{"apply", "const odd: ElementAccessExpression = " +
			kindUnionReachHonest +
			";\nconst apply = (f: (node: Node) => void): void => f(odd);\napply(mark);\n" +
			kindUnionReachRead, unknown},
		{
			"uncalled",
			"const odd: ElementAccessExpression = " + kindUnionReachHonest + ";\n" + kindUnionReachRead,
			unknown,
		},
	})
}

// A class instance is built at its instance type: one implementing ElementAccessExpression lowers and agrees, and
// a class declaring flags a string under the members' kind is a declared carrier the index refuses first.
func TestKindUnionWriteReachesAClass(test *testing.T) {
	test.Parallel()
	judgeKindUnionReach(test, []kindUnionReachRow{
		{
			"honest",
			"class Access implements ElementAccessExpression { readonly kind = SyntaxKind.ElementAccessExpression as " +
				"const; readonly pos = 0; flags = 1; operand: Node = id; readonly index = 2; }\n" +
				"const odd = new Access();\nmark(odd);\n" +
				kindUnionReachRead,
			"",
		},
		{
			"lie",
			"class Odd { readonly kind = SyntaxKind.ElementAccessExpression as const; readonly pos = 0; flags = 'x'; " +
				"}\nconst odd = new Odd();\nmark(odd);\n" +
				kindUnionReachRead,
			"a write of flags through a kind-checked cast's union, where ElementAccessExpression and Odd share kind SyntaxKind.ElementAccessExpression but declare flags as number and string",
		},
	})
}

// A literal built at Node, the open kind's layout, with kind ElementAccessExpression and no flags, as
// go/tests/oracle's cast_kind_union_write_lie.ts builds it, holds no slot for the field, so reach stops the write at
// the literal itself ("built as Node without flags"). An `as` claiming the field is no road to this branch, since
// Adamic refuses the unchecked cast first, and an annotation claiming it is none either, since tsc refuses the
// missing required field.
func TestKindUnionWriteReachesALiteralWithoutTheField(test *testing.T) {
	test.Parallel()
	judgeKindUnionReach(test, []kindUnionReachRow{
		{
			"built at Node",
			"const odd: Node = { kind: SyntaxKind.ElementAccessExpression, pos: 0 };\nmark(odd);\n",
			kindUnionReachBuiltAs + "Node without flags",
		},
	})
}

// kindUnionOwnModel is Language's probes' shape (#ghrtbaz, J-5q149x3 and J-0keaqa0, attached for #t2p4wyv): A and B
// declare f as a number and C as a string, so the declared index refuses any write of f judged by all three kinds.
// kindUnionOwnMake is the probes' make, which builds an A or a C; kindUnionOwnHonest builds an A or a B, so
// only the index can stop a write its objects reach.
const kindUnionOwnModel = `interface Base { readonly kind: string }
interface A { readonly kind: "a"; f: number }
interface B { readonly kind: "b"; f: number }
interface C { readonly kind: "c"; f: string }
`

const kindUnionOwnMake = `function make(which: number): Base {
  const a: A = { kind: "a", f: 1 };
  const c: C = { kind: "c", f: "text" };
  return which === 0 ? a : c;
}
`

const kindUnionOwnHonest = `function make(which: number): Base {
  const a: A = { kind: "a", f: 1 };
  const b: B = { kind: "b", f: 2 };
  return which === 0 ? a : b;
}
`

// kindUnionOwnWhole is the declared index's refusal when a write of f is judged by every literal of the cast proof
// A | B | C, as on main before #t2p4wyv.
const kindUnionOwnWhole = `a write of f through a kind-checked cast's union, where A carries kind "a" and C "c", but they declare f as number and string`

// Family 146 (#t2p4wyv, Adamic's ruling of Nov 22): a write is judged by the literals of its receiver's own union
// where that union can't be stale, a const or a never-assigned parameter narrowed by a tag test or holding a
// kind-checked cast's own result. Each row stopped on main at the index, by a kind the receiver's union excludes, and
// lowers and agrees with Node now. The first is binder.ts:2884's form, the meter's row: a write of flowNode through
// `const expr = node as PropertyAccessExpression | ElementAccessExpression`, beside another cast's proof that holds
// AsExpression, whose layout holds no flowNode. The others narrow a const or a parameter by its kind, in an if or a
// switch. Mutant: kindUnionWriteLiterals returns proof.literals at once, and every row is NotYet at the index.
// Ruling: Adamic.md#classes.kind-checked-union-write.
func TestKindUnionWriteJudgesTheReceiversOwnUnion(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"binder.ts:2884's form",
			`enum SyntaxKind { PropertyAccessExpression = 1, ElementAccessExpression = 2, AsExpression = 3, Identifier = 4 }
interface Expr { readonly kind: SyntaxKind; readonly pos: number }
interface PropertyAccessExpression extends Expr { readonly kind: SyntaxKind.PropertyAccessExpression; readonly expression: Expr; flowNode: number }
interface ElementAccessExpression extends Expr { readonly kind: SyntaxKind.ElementAccessExpression; readonly expression: Expr; flowNode: number }
interface AsExpression extends Expr { readonly kind: SyntaxKind.AsExpression; readonly expression: Expr }
function getLeftmostExpression(node: Expr): Expr {
  return (node as PropertyAccessExpression | ElementAccessExpression | AsExpression).expression;
}
function bindAccess(node: Expr): void {
  const expr = node as PropertyAccessExpression | ElementAccessExpression;
  expr.flowNode = 5;
}
const leaf: Expr = { kind: SyntaxKind.Identifier, pos: 3 };
const access: PropertyAccessExpression = { kind: SyntaxKind.PropertyAccessExpression, pos: 0, expression: leaf, flowNode: 0 };
console.log(String(getLeftmostExpression(access).pos));
bindAccess(access);
console.log(String(access.flowNode));
`,
		},
		{"a const tested by its kind", kindUnionOwnModel + kindUnionOwnHonest + `const n = make(0) as A | B | C;
if (n.kind !== "c") {
  n.f = 5;
  console.log(String(n.f));
}
`},
		{"a const switched on its kind", kindUnionOwnModel + kindUnionOwnHonest + `const n = make(1) as A | B | C;
switch (n.kind) {
  case "a":
  case "b":
    n.f = 6;
    console.log(String(n.f));
}
`},
		{"a parameter never assigned", kindUnionOwnModel + kindUnionOwnHonest + `function work(n: A | B | C): void {
  if (n.kind !== "c") {
    n.f = 7;
    console.log(String(n.f));
  }
}
work(make(0) as A | B | C);
`},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			lowersAndAgreesWithNodeAs(test, probe.source, ".ts")
		})
	}
}

// The only argument is narrowed by a tag test after its checked cast. Keep
// the proof's write observable in both backends, at the same value Node sees.
const kindUnionDirectCallerSource = kindUnionOwnModel + kindUnionOwnHonest + `function bump(n: A | B): void {
  n.f = 5;
}
const n = make(0) as A | B | C;
if (n.kind !== "c") {
  bump(n);
  console.log(String(n.f));
}
`

func TestKindUnionParameterDirectCallerAgreement(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNodeAs(test, kindUnionDirectCallerSource, ".ts")
	if code, standardOutput, standardError := brandedNative(test, program); code != 0 ||
		standardOutput != "5\n" || standardError != "" {
		test.Fatalf(
			"sanitized native exit %d, stdout %q, stderr %q; want 5, as Node prints",
			code,
			standardOutput,
			standardError,
		)
	}
}

// The first call's proof cannot stand for the second direct call. The second
// caller's declared union alone gives no evidence of a checked tag.
func TestKindUnionParameterSecondUntestedCaller(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, kindUnionDirectCallerSource+`function another(n: A | B): void {
    bump(n);
}
`, ".ts")
	var stop *NotYet
	if !errors.As(lowerSourceAsError, &stop) || stop.What != kindUnionOwnWhole {
		test.Fatalf("want the original NotYet %q, got %v", kindUnionOwnWhole, lowerSourceAsError)
	}
}

// Language's attack on the wider premise (#t2p4wyv): a receiver's narrowed union can be stale at the write, since the
// reference behind it can be repointed between the test and the write, k06 a const holder's field rewritten by a
// call, k07 a parameter's field, k08 the holder's field written through an alias with no call, and a predicate
// can lie, k04b's `x.kind.length === 1`; and k10 to k14, Language's second attack, a const or a never-assigned
// parameter whose declared type itself came from a stale path or a lying predicate (a const taken after the swap, a
// function's result, a parameter handed the stale path, an annotated const, a const inside a predicate's true side),
// with no cast. Node writes the number into C's string slot in each. They're judged by the
// whole proof, so each stops at the index in its words, never reach's. The rest pin each condition of the ruling
// with objects reach admits, so only the index stops them: a let, a parameter assigned in its function, an honest
// predicate's narrowing, a tag test followed by a predicate that narrows nothing further (the ruling's "no predicate
// between", kept as written: the union at the write is still A | B, so the write is judged here, never on the
// one-member road kindUnionWrites leaves to main), and a parameter declared at the union without caller evidence.
// Mutant: kindUnionWriteLiterals trusts the receiver's union on any reference (its kindUnionReceiverHolds gate
// dropped), and k06 turns red, stopping at reach's words instead, as the honest rows lower.
// Ruling: Adamic.md#classes.kind-checked-union-write.
func TestKindUnionWriteKeepsTheWholeProofWhereTheUnionCanGoStale(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{
			"k06 field stale",
			kindUnionOwnModel + kindUnionOwnMake + `const holder: { n: A | B | C } = { n: make(0) as A | B | C };
function swap(): void {
  holder.n = make(1) as A | B | C;
}
if (holder.n.kind !== "c") {
  swap();
  holder.n.f = 5;
  console.log(String(holder.n.f + 1));
}
`,
		},
		{"k07 parameter field stale", kindUnionOwnModel + kindUnionOwnMake + `interface Holder { n: A | B | C }
function swap(h: Holder): void {
  h.n = make(1) as A | B | C;
}
function work(h: Holder): void {
  if (h.n.kind !== "c") {
    swap(h);
    h.n.f = 5;
    console.log(String(h.n.f + 1));
  }
}
work({ n: make(0) as A | B | C });
`},
		{
			"k10 const from a stale path",
			kindUnionOwnModel + kindUnionOwnMake + `const holder: { n: A | B | C } = { n: make(0) as A | B | C };
function swap(): void {
  holder.n = make(1) as A | B | C;
}
if (holder.n.kind !== "c") {
  swap();
  const e = holder.n;
  e.f = 5;
  console.log(String(e.f + 1));
}
`,
		},
		{
			"k11 const from a return",
			kindUnionOwnModel + kindUnionOwnMake + `const holder: { n: A | B | C } = { n: make(0) as A | B | C };
function swap(): void {
  holder.n = make(1) as A | B | C;
}
function pick(): A | B {
  if (holder.n.kind !== "c") {
    swap();
    return holder.n;
  }
  return { kind: "a", f: 0 };
}
const e = pick();
e.f = 5;
console.log(String(e.f + 1));
`,
		},
		{
			"k12 parameter handed a stale path",
			kindUnionOwnModel + kindUnionOwnMake + `const holder: { n: A | B | C } = { n: make(0) as A | B | C };
function swap(): void {
  holder.n = make(1) as A | B | C;
}
function write(e: A | B): void {
  e.f = 5;
  console.log(String(e.f + 1));
}
if (holder.n.kind !== "c") {
  swap();
  write(holder.n);
}
`,
		},
		{
			"k13 const annotated",
			kindUnionOwnModel + kindUnionOwnMake + `const holder: { n: A | B | C } = { n: make(0) as A | B | C };
function swap(): void {
  holder.n = make(1) as A | B | C;
}
if (holder.n.kind !== "c") {
  swap();
  const e: A | B = holder.n;
  e.f = 5;
  console.log(String(e.f + 1));
}
`,
		},
		{
			"k14 const from a predicate narrowed",
			kindUnionOwnModel + kindUnionOwnMake + `function isAB(x: A | B | C): x is A | B {
  return x.kind.length === 1;
}
const n = make(1) as A | B | C;
if (isAB(n)) {
  const e = n;
  e.f = 5;
  console.log(String(e.f + 1));
}
`,
		},
		{
			"k08 field stale through an alias",
			kindUnionOwnModel + kindUnionOwnMake + `const holder: { n: A | B | C } = { n: make(0) as A | B | C };
const alias = holder;
if (holder.n.kind !== "c") {
  alias.n = make(1) as A | B | C;
  holder.n.f = 5;
  console.log(String(holder.n.f + 1));
}
`,
		},
		{"k04b predicate lie", kindUnionOwnModel + kindUnionOwnMake + `function isAB(x: A | B | C): x is A | B {
  return x.kind.length === 1;
}
const n = make(1) as A | B | C;
if (isAB(n)) {
  n.f = 5;
  console.log(String(n.f + 1));
}
`},
		{"a let", kindUnionOwnModel + kindUnionOwnHonest + `let n = make(0) as A | B | C;
if (n.kind !== "c") {
  n.f = 5;
}
console.log(String(n.f));
`},
		{"a parameter assigned", kindUnionOwnModel + kindUnionOwnHonest + `function work(n: A | B | C): void {
  if (n.kind !== "c") {
    n.f = 5;
  }
  n = make(1) as A | B | C;
  console.log(n.kind);
}
work(make(0) as A | B | C);
`},
		{"an honest predicate", kindUnionOwnModel + kindUnionOwnHonest + `function isAB(x: A | B | C): x is A | B {
  return x.kind !== "c";
}
const n = make(0) as A | B | C;
if (isAB(n)) {
  n.f = 5;
  console.log(String(n.f));
}
`},
		{
			"a predicate after a tag test",
			kindUnionOwnModel + kindUnionOwnHonest + `function isAB(x: A | B | C): x is A | B {
  return x.kind !== "c";
}
const n = make(0) as A | B | C;
if (n.kind !== "c" && isAB(n)) {
  n.f = 5;
  console.log(String(n.f));
}
`,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) {
				test.Fatalf("want NotYet at the write, got %v", lowerSourceAsError)
			}
			// The stale rows' holder.n is read narrowed across swap's write, so narrowedArmPropertyReadGap's stale
			// arm (#8nj5pn4) answers first at that read, in the refusal pass, before the write's own judgment.
			if notYet.What != kindUnionOwnWhole && !strings.HasPrefix(
				notYet.What,
				"a read of property n narrowed to A | B where a call may have rewritten it",
			) {
				test.Fatalf("want NotYet %q, got %q", kindUnionOwnWhole, notYet.What)
			}
		})
	}
}

// k04, Language's first predicate lie (`return x.f !== 0`, true for a C), never lowers. Its stop isn't pinned to the
// write, since its words on main weren't measured and another rule may meet the predicate first; where the write is
// its stop, the words are the whole proof's.
func TestKindUnionWritePredicateLieNeverLowers(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(
		test,
		kindUnionOwnModel+kindUnionOwnMake+`function isAB(x: A | B | C): x is A | B {
  return x.f !== 0;
}
const n = make(1) as A | B | C;
if (isAB(n)) {
  n.f = 5;
  console.log(String(n.f + 1));
}
`,
		".ts",
	)
	if lowerSourceAsError == nil {
		test.Fatal("k04 lowered: a lying predicate's narrowing was trusted")
	}
	var notYet *NotYet
	if errors.As(lowerSourceAsError, &notYet) &&
		strings.HasPrefix(notYet.What, "a write of f ") &&
		notYet.What != kindUnionOwnWhole {
		test.Fatalf("want the write judged by the whole proof, %q, got %q", kindUnionOwnWhole, notYet.What)
	}
}

// Language's k01, k05 and k09 pass the index now: a const cast and tested by its kind, a const read out of a holder
// before a call repoints the holder, and a const read out of an array before a call rewrites the element. The
// receiver's own union is A | B, and both declare f as a number. But make builds a C too, and reach is asked after
// the index, untouched by #t2p4wyv, so a C reaching the write's receiver stops it there. The pin is that each stops
// past the index, never in its words.
func TestKindUnionWriteOwnUnionStillMeetsReach(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"k01 honest", kindUnionOwnModel + kindUnionOwnMake + `const n = make(0) as A | B | C;
if (n.kind !== "c") {
  n.f = 5;
  console.log(String(n.f));
}
`},
		{
			"k05 parameter stale",
			kindUnionOwnModel + kindUnionOwnMake + `const holder: { n: A | B | C } = { n: make(0) as A | B | C };
function swap(): void {
  holder.n = make(1) as A | B | C;
}
const seen = holder.n;
if (seen.kind !== "c") {
  swap();
  const again = holder.n;
  if (again.kind !== "c") {
    again.f = 5;
  }
  seen.f = 6;
  console.log(String(seen.f + 1));
}
`,
		},
		{
			"k09 element stale",
			kindUnionOwnModel + kindUnionOwnMake + `const list: (A | B | C)[] = [make(0) as A | B | C];
function swap(): void {
  list[0] = make(1) as A | B | C;
}
const at = list[0];
if (at !== undefined && at.kind !== "c") {
  swap();
  at.f = 5;
  console.log(String(at.f + 1));
}
`,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) {
				test.Fatalf("want NotYet at the write, got %v", lowerSourceAsError)
			}
			if !strings.HasPrefix(notYet.What, "a write of f through a kind-checked cast's union, where ") ||
				strings.Contains(notYet.What, "but they declare f as") {
				test.Fatalf("want NotYet past the index, at reach, got %q", notYet.What)
			}
		})
	}
}

// WebAssembly's k15, and Lower's k16 and k17 (#t2p4wyv): the narrowing above trusts that a const's tag can't move
// between its test and the write, which the whole proof never had to. A tag rewritten to another of the proof's
// could be written through a type whose kind is writable and wider than the member's literal, and seeing
// A | B | C (or what's left of it after a test) as { kind: string } is refused as widening, before, between, or
// through an alias with no call (k15). Or it could be written with no view at all: Object.assign stops on a shape
// no plain literal proves (k16), and Object.defineProperty is refused (k17), between the test and the write and
// before the test. So each row stops at the rewrite, never at the write. Each is pinned by its position and a
// short fragment of its stop, so a rewording of another rule's words doesn't turn this guard red.
func TestKindUnionWriteTagRewriteStops(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, at, words string }{
		{
			"retag before the test",
			kindUnionOwnModel + kindUnionOwnMake + `function retag(w: { kind: string }): void { w.kind = "a"; }
const n = make(1) as A | B | C;
retag(n);
if (n.kind !== "c") {
  n.f = 5;
  console.log(String(n.f));
}
`,
			"main.ts:12:7: ",
			"becomes writable",
		},
		{
			"retag between test and write",
			kindUnionOwnModel + kindUnionOwnMake + `function retag(w: { kind: string }): void { w.kind = "a"; }
const n = make(1) as A | B | C;
if (n.kind !== "a") {
  retag(n);
  n.f = 5;
  console.log(String(n.f));
}
`,
			"main.ts:13:9: ",
			"becomes writable",
		},
		{"retag through an alias, no call", kindUnionOwnModel + kindUnionOwnMake + `const n = make(1) as A | B | C;
const w: { kind: string } = n;
if (n.kind !== "a") {
  w.kind = "a";
  n.f = 5;
  console.log(String(n.f));
}
`, "main.ts:11:29: ", "becomes writable"},
		{"k16 assign between", kindUnionOwnModel + kindUnionOwnMake + `const n = make(0) as A | B | C;
if (n.kind !== "c") {
  Object.assign(n, { kind: "c" });
  n.f = 5;
  console.log(String(n.f));
}
`, "main.ts:12:17: ", "Object.assign"},
		{"k16 assign before", kindUnionOwnModel + kindUnionOwnMake + `const n = make(1) as A | B | C;
Object.assign(n, { kind: "a" });
if (n.kind !== "c") {
  n.f = 5;
  console.log(String(n.f));
}
`, "main.ts:11:15: ", "Object.assign"},
		{"k17 define between", kindUnionOwnModel + kindUnionOwnMake + `const n = make(0) as A | B | C;
if (n.kind !== "c") {
  Object.defineProperty(n, "kind", { value: "c" });
  n.f = 5;
  console.log(String(n.f));
}
`, "main.ts:12:3: ", "defineProperty"},
		{"k17 define before", kindUnionOwnModel + kindUnionOwnMake + `const n = make(1) as A | B | C;
Object.defineProperty(n, "kind", { value: "a" });
if (n.kind !== "c") {
  n.f = 5;
  console.log(String(n.f));
}
`, "main.ts:11:1: ", "defineProperty"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			if lowerSourceAsError == nil {
				test.Fatalf("lowered, want the rewrite stopped at %s", probe.at)
			}
			if message := lowerSourceAsError.Error(); !strings.Contains(message, probe.at) ||
				!strings.Contains(message, probe.words) {
				test.Fatalf("want %q at %s, got %v", probe.words, probe.at, lowerSourceAsError)
			}
		})
	}
}

// Compiler's read of #t2p4wyv: a var redeclaring a parameter would assign it without naming it as a target, so
// kindUnionFixedBinding counts that declaration by its symbol. The shape never reaches the write's judgment,
// though: Adamic refuses var outright, which this pins, so the count is a guard the program can't exercise.
func TestKindUnionWriteVarDeclarationOfAParameterIsRefused(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, kindUnionOwnModel+kindUnionOwnMake+`function bump(p: A | B | C): void {
  var p = make(1) as A | B | C;
  if (p.kind !== "c") {
    p.f = 5;
    console.log(String(p.f));
  }
}
bump(make(0) as A | B | C);
`, ".ts")
	var refused *Refused
	if !errors.As(lowerSourceAsError, &refused) ||
		!strings.Contains(lowerSourceAsError.Error(), "main.ts:11:3: ") ||
		!strings.Contains(lowerSourceAsError.Error(), "refuses var") {
		test.Fatalf("want var refused at 11:3, got %v", lowerSourceAsError)
	}
}
