package lower

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
)

// sidewaysLink is the head of Language's attacks on head A (#b5w3ycg N4, #d0p628g) in tsc's sideways shape: Related's
// messageText is wider than Chain's and it holds a file Chain lacks, so neither type is the other's supertype and
// `diagnostic as Chain` is castSideways' cast, which sidewaysView admits. link pushes through the handed-back next.
// It's the non-graph twin: next holds Leaf, which is no Chain, so no type reaches itself and the cycle finder's view
// pair guard never runs (graphTypes stops at no seeds); the gate judges next at Leaf[]'s own identity.
const sidewaysLink = `interface Leaf { readonly text: string }
interface Chain { readonly messageText: string; readonly code: number; next?: Leaf[] }
interface Related { readonly messageText: string | Chain; readonly code: number; readonly file: string | undefined }
function link(diagnostic: Related, more: Leaf): number {
	const chain = diagnostic as Chain;
	if (chain.next !== undefined) chain.next.push(more);
	return chain.next === undefined ? 0 : chain.next.length;
}
const extra: Leaf = { text: "extra" };
`

// The oracle's fixture lowers: a Related with no next reads undefined, and a Linked, whose next is Leaf[] exactly,
// hands its array back, which the view pushes to and reads again (internal/oracle's cast_sideways_optional.ts, held to
// Node there). The array's contract is the one the gate admitted, its elements checked at each read.
func TestSidewaysViewTargetOnlyArrayLowers(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../oracle/testdata/cast_sideways_optional.ts")
	if err != nil {
		t.Fatal(err)
	}
	program, err := lowerSourceAs(t, string(source), ".ts")
	if err != nil {
		t.Fatalf("the sideways view of a target-only Leaf[] must lower: %v", err)
	}
	admitted := false
	for _, contract := range program.ViewContracts {
		if contract.Kind == ir.ViewArray && contract.ArrayTargetOnly {
			admitted = contract.Unsupported == "" && !contract.ArrayReadonly
		}
	}
	if !admitted {
		t.Fatal("next's Leaf[] contract must be the gate's, supported and marked ArrayTargetOnly")
	}
}

// targetOnlyArrayPush looks through the presence check lowering puts on a narrowed field read (ir.Defined, the receiver of
// `chain.next.push(more)` past `if (chain.next === undefined) return`) and through an ir.Narrow, to the checked read of a
// field whose array the gate admitted, and through nothing else. Before it looked through Defined, the oracle's
// fixture stopped at "a checked view's array read through push (not checked yet)" (J-sjjetsh).
func TestTargetOnlyArrayPushLooksThroughThePresenceCheck(t *testing.T) {
	t.Parallel()
	program := &ir.Program{
		ViewContracts: []ir.ViewContract{
			{Kind: ir.ViewUnion, Of: ir.Array, Undefined: true, Members: []ir.ViewContractID{2, 3}},
			{Kind: ir.ViewArray, Of: ir.Array, ArrayTargetOnly: true, Element: 4},
			{Kind: ir.ViewUndefined},
			{Kind: ir.ViewObject, Of: ir.Object},
		},
		ViewContractTypes: map[int]ir.ViewContractID{10: 1, 11: 4},
		CheckedFields:     map[string]bool{ir.CheckedFieldKey(11, "next"): true},
	}
	read := ir.Property{Object: ir.Read{Local: 0, Of: ir.Object}, Name: "next", Of: ir.Array, ViewTypeID: 10, ViewReceiverTypeID: 11}
	for name, row := range map[string]struct {
		array ir.Expression
		want  bool
	}{
		"the read":                  {read, true},
		"under its presence check":  {ir.Defined{Value: read, Message: "TypeError"}, true},
		"under a narrow":            {ir.Narrow{Value: read, To: ir.Array}, true},
		"a local holding the array": {ir.Read{Local: 1, Of: ir.Array}, false},
		"an unchecked read":         {ir.Property{Object: read.Object, Name: "next", Of: ir.Array, ViewTypeID: 10, ViewReceiverTypeID: 12}, false},
	} {
		if got := targetOnlyArrayPush(program, ir.ArrayPush{Array: row.array, Value: ir.Read{Local: 2, Of: ir.Object}, Element: ir.Object}); got != row.want {
			t.Errorf("%s: targetOnlyArrayPush %t, want %t", name, got, row.want)
		}
	}
}

// Language's attacks in the sideways shape. Each stops loudly, in the gate's own words: at the read of next where the
// gate kept its mutable array out (a type the source can hold gives next another type), at the cast where a value the
// source can hold answers next from its prototype. The mutants each row holds:
//   - g01: the gate's world a walk of declarations, which misses the literal's inferred string[];
//   - g02: the identity test (targetOnlyOpaque and Checker_isTypeIdenticalTo) replaced by IsTypeAssignableTo, which
//     takes any[] for Leaf[]; sub holds the same mutant without any, since SubLeaf[] is assignable to Leaf[];
//   - h02 and h03: the method and accessor clause of targetOnlyHolder dropped, which reads a class's prototype member
//     as absent (the read of next would then stop on its identity, in other words, so the words are pinned).
func TestSidewaysViewGateStops(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, source, words string
		// anyStop is a row whose any[] some earlier rule may stop first: it must still never lower, and where the read
		// of next is what stops it, the gate's words are pinned. sub holds its mutant without any.
		anyStop bool
	}{
		{"g01", `const carrier = { messageText: "m", code: 1, file: undefined, next: ["first"] };
console.log(String(link(carrier, extra)));
console.log(carrier.next.map((s) => s.toUpperCase()).join(","));`, "a checked view of mutable array field next, since ", false},
		{"g02", `interface Loose extends Related { readonly next: any[] }
const loose: Loose = { messageText: "m", code: 1, file: undefined, next: [7] };
console.log(String(link(loose, extra)));`, "a checked view of mutable array field next, since Loose, which can be seen as Related, holds next as any[], not as the view's own Leaf[] | undefined", true},
		{"sub", `interface SubLeaf extends Leaf { readonly depth: number }
interface Sub extends Related { readonly next: SubLeaf[] }
const deep: SubLeaf = { text: "d", depth: 1 };
const sub: Sub = { messageText: "m", code: 1, file: undefined, next: [deep] };
console.log(String(link(sub, extra)));
const pushed = sub.next[1];
console.log(String(pushed === undefined ? 0 : pushed.depth + 1));`, "a checked view of mutable array field next, since Sub, which can be seen as Related, holds next as SubLeaf[], not as the view's own Leaf[] | undefined", false},
		{"h01", `interface Tagged extends Related { readonly next: string }
const tagged: Tagged = { messageText: "m", code: 1, file: undefined, next: "abc" };
console.log(String(link({ messageText: "plain", code: 2, file: undefined }, extra)));
console.log(String(link(tagged, extra)));`, "a checked view of mutable array field next, since Tagged, which can be seen as Related, holds next as string, not as the view's own Leaf[] | undefined", false},
		{"h02", `class Walker implements Related {
	readonly messageText = "walker";
	readonly code = 2;
	readonly file = undefined;
	next(): number {
		return 7;
	}
}
console.log(String(link(new Walker(), extra)));`, "a checked view of Chain over Related, which Chain doesn't extend, whose field next a read by name can't answer as Node does, since Walker, which can be seen as Related, declares or inherits next as a method or an accessor", false},
		{"h03", `class Lazy implements Related {
	readonly messageText = "lazy";
	readonly code = 2;
	readonly file = undefined;
	get next(): Leaf[] {
		return [];
	}
}
console.log(String(link(new Lazy(), extra)));`, "a checked view of Chain over Related, which Chain doesn't extend, whose field next a read by name can't answer as Node does, since Lazy, which can be seen as Related, declares or inherits next as a method or an accessor", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			_, err := lowerSourceAs(t, sidewaysLink+row.source, ".ts")
			var notYet *NotYet
			if row.anyStop && err != nil && !(errors.As(err, &notYet) && strings.HasPrefix(notYet.What, "a checked view of mutable array field next")) {
				return
			}
			if !errors.As(err, &notYet) || !strings.Contains(notYet.What, row.words) {
				t.Fatalf("want NotYet naming %q, got %v", row.words, err)
			}
			if row.name == "g01" && !strings.Contains(notYet.What, "holds next as string[], not as the view's own Leaf[] | undefined") {
				t.Fatalf("g01 must name the literal's inferred string[]: %v", err)
			}
		})
	}
}

// Language's five fixtures as written, where Related is Chain's supertype with next left out: the cast is an upcast
// that hides an optional field, which no-optional-widening refuses at the cast (proven_relations.go's
// optionalRelationFailure), before any view is made. Head A's view doesn't open that road, so each keeps that refusal,
// and none prints.
func TestSidewaysViewLeavesTheHiddenOptionalUpcastRefused(t *testing.T) {
	t.Parallel()
	related := `interface Related { readonly messageText: string; readonly category: number; readonly code: number }
interface Chain { readonly messageText: string; readonly category: number; readonly code: number; readonly next?: Chain[] | undefined }
function chainOf(diagnostic: Related): Chain {
	return { messageText: diagnostic.messageText, category: diagnostic.category, code: diagnostic.code, next: (diagnostic as Chain).next };
}
function show(chain: Chain): string {
	return chain.messageText + " " + String(chain.next === undefined ? "none" : chain.next.length);
}
`
	link := `interface Related { readonly messageText: string; readonly code: number }
interface Chain { readonly messageText: string; readonly code: number; next?: Chain[] }
function link(diagnostic: Related, more: Chain): number {
	const chain = diagnostic as Chain;
	if (chain.next !== undefined) chain.next.push(more);
	return chain.next === undefined ? 0 : chain.next.length;
}
const extra: Chain = { messageText: "extra", code: 2 };
`
	for name, source := range map[string]string{
		"g01": link + `const carrier = { messageText: "m", code: 1, next: ["first"] };
console.log(String(link(carrier, extra)));
console.log(carrier.next.map((s) => s.toUpperCase()).join(","));`,
		"g02": link + `interface Loose extends Related { readonly next: any[] }
const loose: Loose = { messageText: "m", code: 1, next: [7] };
console.log(String(link(loose, extra)));
console.log(String(loose.next[0] + 1));`,
		"h01": related + `interface Tagged extends Related { readonly next: string }
const tagged: Tagged = { messageText: "m", category: 1, code: 2, next: "abc" };
console.log(show(chainOf({ messageText: "plain", category: 1, code: 2 })));
console.log(show(chainOf(tagged)));`,
		"h02": related + `class Walker implements Related {
	readonly messageText = "walker";
	readonly category = 1;
	readonly code = 2;
	next(): number {
		return 7;
	}
}
console.log(show(chainOf(new Walker())));`,
		"h03": related + `class Lazy implements Related {
	readonly messageText = "lazy";
	readonly category = 1;
	readonly code = 2;
	get next(): Chain[] {
		return [];
	}
}
console.log(show(chainOf(new Lazy())));`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := lowerSourceAs(t, source, ".ts")
			if name == "g02" && err != nil {
				// Its any[] may be stopped by an earlier rule; never lowering is what's held.
				return
			}
			var refused *Refused
			if !errors.As(err, &refused) || !strings.Contains(refused.What, "optional field next has no proven compatible presence/type") {
				t.Fatalf("want the hidden optional upcast refused at the cast, got %v", err)
			}
		})
	}
}

// In .a the sideways view is a downcast whose checks no proof erases, so keptCheckDowncastRefusal refuses it with the
// narrowing .a writes, where .ts keeps the view.
func TestSidewaysViewRefusedInAdamic(t *testing.T) {
	t.Parallel()
	_, err := lowerSourceAs(t, sidewaysLink+`const plain: Related = { messageText: "plain", code: 2, file: undefined };
console.log(String(link(plain, extra)));`, ".a")
	var refused *Refused
	if !errors.As(err, &refused) || !strings.Contains(refused.What, "in .a whose checks no proof erases") || !strings.Contains(refused.Fix, "as a member, each with a tag of its own") {
		t.Fatalf("want .a's kept-check refusal naming the tag narrowing, got %v", err)
	}
}

// tsc's own shape at utilities.ts:2485: Chain's next holds Chain, so Chain reaches itself and the program is a graph
// program, where a view whose source and target aren't assignable either way is NotYet at the cast (viewPairGuard,
// graph_types.go): a sideways view always is such a pair. This is the wall 2485 meets today, past the gate, and it
// waits on the cycle finder relating a sideways pair (a ruling asked of Adamic). When that opens, this row goes red and
// the recursive Chain[] becomes the oracle fixture's shape.
func TestSidewaysViewRecursiveChainWaitsOnTheCycleFinder(t *testing.T) {
	t.Parallel()
	_, err := lowerSourceAs(t, `interface Chain { readonly messageText: string; readonly code: number; next?: Chain[] }
interface Related { readonly messageText: string | Chain; readonly code: number; readonly file: string | undefined }
function link(diagnostic: Related, more: Chain): string {
	const chain = diagnostic as Chain;
	if (chain.next === undefined) {
		return "none";
	}
	chain.next.push(more);
	return String(chain.next.length);
}
const first: Chain = { messageText: "first", code: 1 };
const plain: Related = { messageText: "plain", code: 2, file: undefined };
console.log(link(plain, first));`, ".ts")
	const want = "a view of Related as Chain in a graph program, which the cycle finder doesn't relate yet"
	var notYet *NotYet
	if !errors.As(err, &notYet) || notYet.What != want {
		t.Fatalf("want viewPairGuard's NotYet %q at the cast, got %v", want, err)
	}
}
