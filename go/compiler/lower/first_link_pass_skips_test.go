package lower

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// firstLinkOneTrap holds a first-link lowering to the one trap its program stops at: every whole-program pass
// passes over what the trapped unit left in its tables, so the lowering returns no error, Traps is that one
// row, no row is Suspect, no rewriting pass skipped its work, and no judging pass gave up.
func firstLinkOneTrap(test *testing.T, program *ir.Program, sourceError error, want ir.Trap) {
	test.Helper()
	if sourceError != nil {
		test.Fatal(sourceError)
	}
	rows := firstLinkLocalSites(program)
	if len(rows) != 1 ||
		rows[0].Kind != want.Kind ||
		rows[0].Reason != want.Reason ||
		rows[0].Unit != want.Unit ||
		rows[0].Phase != want.Phase {
		test.Errorf("Traps: got %+v, want the one %s for %s in %s", rows, want.Kind, want.Reason, want.Unit)
	}
	for _, row := range rows {
		if row.Suspect {
			test.Errorf("a Suspect row: %+v", row)
		}
	}
	if len(program.TrapRewritesSkipped) != 0 {
		test.Errorf("TrapRewritesSkipped: got %q, want none", program.TrapRewritesSkipped)
	}
	if len(program.TrapJudgmentsAbandoned) != 0 {
		test.Errorf("TrapJudgmentsAbandoned: got %+v, want none", program.TrapJudgmentsAbandoned)
	}
}

// firstLinkStopsPartway is firstLinkOneTrap for a unit that stops partway through lowering, at Math.random, a
// NotYet that traps the unit after what it holds before the call has lowered and been recorded, since a trap
// rolls nothing back.
func firstLinkStopsPartway(test *testing.T, program *ir.Program, sourceError error, unit string) {
	test.Helper()
	firstLinkOneTrap(
		test,
		program,
		sourceError,
		ir.Trap{Kind: "NotYet", Reason: "Math.random", Unit: unit, Phase: "Body"},
	)
}

// A for-of over a generator's call handed into a nested callee's Iterable parameter is an iterable view
// (lowering_iterable_views.go), recorded as the callee lowers, and the host it's nested in then stops at Math.random,
// trapping the callee with it. checkIterableViews passes over the trapped unit's view.
// Mutant: checkIterableViews' firstLinkSkips guards dropped, and the view's proof meets the callee's loop gone
// to the stub: an Echo, "a view over an iterable of unproven origin", and checkIterableViews' rewrite skipped.
func TestFirstLinkIterableViewInATrappedUnitIsPassedOver(test *testing.T) {
	test.Parallel()
	source := "function* numbers(): Generator<number, undefined, undefined> { yield 1; yield 2; }\nfunction host(): number {\nfunction total(items: Iterable<number>): number { let sum = 0; for (const value of items) { sum += value; } return sum; }\nconsole.log(String(total(numbers())));\nreturn Math.random();\n}\nconsole.log(`${host()}`);\n"
	program, lowerFirstLinkError := lowerFirstLink(test, source, true)
	firstLinkStopsPartway(test, program, lowerFirstLinkError, "main.a host")
}

// A for-of over a generator's call holds the generator in a local of its own, which the loop's block declares,
// and the function then stops at Math.random, so its body is the trap's stub alone and the local's Declare is
// gone with the rest. checkGeneratorRoads passes over a local of a function whose body is the stub.
// Mutant: checkGeneratorRoads' firstLinkStubBody guard dropped, and the pass records an Error, "the generator
// local generator is held outside its consuming loop", which makes every later row Suspect.
func TestFirstLinkGeneratorLocalInATrappedUnitIsPassedOver(test *testing.T) {
	test.Parallel()
	source := "function* numbers(): Generator<number, undefined, undefined> { yield 1; yield 2; }\nfunction second(): number {\nfor (const value of numbers()) { console.log(String(value)); }\nreturn Math.random();\n}\nconsole.log(`${second()}`);\n"
	program, lowerFirstLinkError := lowerFirstLink(test, source, true)
	firstLinkStopsPartway(test, program, lowerFirstLinkError, "main.a second")
}

// A function constructor the refusal pass refuses, for an ==, is trapped before anything lowers, and its
// constructor lowers as the stub, which allocates no this. The new through the allocator's road lies in a
// unit that lowers. layFunctionConstructorWindows passes over the trapped constructor.
// Mutant: layFunctionConstructorWindows' firstLinkSkips guard dropped, and the stub's window is laid: an Echo,
// "a function constructor whose object may be seen before it writes pos", and the pass's rewrite skipped.
func TestFirstLinkFunctionConstructorInATrappedUnitIsPassedOver(test *testing.T) {
	test.Parallel()
	constructor := "function NodeObject(this: Nd, kind: number, pos: number, end: number): void {\n" +
		"    this.pos = pos;\n" +
		"    this.end = end;\n" +
		"    this.kind = kind == 7 ? 7 : kind;\n" +
		"}\n"
	program, lowerFirstLinkTsError := lowerFirstLinkTs(test, functionConstructorProgram(constructor, "", ""), true)
	firstLinkOneTrap(
		test,
		program,
		lowerFirstLinkTsError,
		ir.Trap{Kind: "Refused", Reason: "==", Unit: "main.ts NodeObject", Phase: "Refusal"},
	)
}

// A try around a call whose failure is a panic natively but a throw on Node, a repeat by a count that isn't a
// constant, is recorded as its function lowers, and the function then stops at Math.random. exceptions passes
// over the trapped unit's try.
// Mutant: exceptions' firstLinkSkips guard dropped, and the try is judged again: an Echo, "a try around
// repeat", and the exceptions rewrite skipped.
func TestFirstLinkTryInATrappedUnitIsPassedOver(test *testing.T) {
	test.Parallel()
	source := "function second(count: number): number {\n\ttry {\n\t\tconsole.log('ab'.repeat(count));\n\t} catch (error) {\n\t\tconsole.log('caught');\n\t}\n\treturn Math.random();\n}\nconsole.log(`${second(2)}`);\n"
	program, lowerFirstLinkTsError := lowerFirstLinkTs(test, source, true)
	firstLinkStopsPartway(test, program, lowerFirstLinkTsError, "main.ts second")
}

// A write of an object field through a checked view is recorded for the source-slot certificate as the view
// is made, and the function holding both then stops at Math.random. A read of the field through a type
// parameter elsewhere would give back the write's stop (sourceSlotGenericReads). certifySourceSlots passes over
// the trapped unit's write, which never runs.
// Mutant: certifySourceSlots' firstLinkSkips guard dropped, and the generic read gives back the write's stop: an
// Echo, "writing a checked object field without its source-slot type certificate", and the pass's rewrite
// skipped.
func TestFirstLinkSourceSlotWriteInATrappedUnitIsPassedOver(test *testing.T) {
	test.Parallel()
	source := "interface Base { readonly kind: 'box' | 'other' }\n" +
		"interface Box extends Base { readonly kind: 'box'; child: { ready: boolean } }\n" +
		"function readyOf<T extends Box>(box: T): boolean { return box.child.ready; }\n" +
		"function second(): number {\n" +
		"\tconst raw = { kind: 'box' as const, child: { ready: true, other: 42 } };\n" +
		"\tconst held: Base = raw;\n" +
		"\tconst view = held as Box;\n" +
		"\tview.child = { ready: true };\n" +
		"\tconsole.log(String(raw.child.other));\n" +
		"\treturn Math.random();\n" +
		"}\n" +
		"console.log(`${second()}`);\n"
	program, lowerFirstLinkTsError := lowerFirstLinkTs(test, source, true)
	firstLinkStopsPartway(test, program, lowerFirstLinkTsError, "main.ts second")
}
