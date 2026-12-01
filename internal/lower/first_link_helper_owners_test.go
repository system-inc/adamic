package lower

import (
	"context"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// firstLinkOwnersProgram is firstLinkHelperProgram with a third function, so a helper width made can have two live
// callers once width traps.
const firstLinkOwnersProgram = rangeTextRange + rangeNodeArray + "export function width(range: TextRange): number { return range.end - range.pos; }\nexport function other(): number { return 1; }\nexport function third(): number { return 2; }\nconsole.log('ok');\n"

// firstLinkOwners is a first-link lowering of firstLinkOwnersProgram: width's, other's and third's function indexes,
// and width's two range_field_read helpers.
type firstLinkOwners struct {
	built                *lowering
	width, other, third  int
	helpers              []int
	runs                 int
	rowsBeforeThePass    int
	widthStatement       string
	checkRangeUnionReads func() error
}

// firstLinkOwnersLowering lowers firstLinkOwnersProgram as a first link, with width's helpers noted as width's.
func firstLinkOwnersLowering(t *testing.T) *firstLinkOwners {
	t.Helper()
	loaded, err := load.Load([]string{writeAgreementSource(t, "main.ts", firstLinkOwnersProgram)})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	t.Cleanup(release)
	built, err := lowerWithElementKey(&viewElementKey{}, loaded, check, entry, nil, false, false, ModuleFormatEcmaScript, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	owners := &firstLinkOwners{built: built, width: -1, other: -1, third: -1}
	for index, node := range built.functionNodes {
		switch node {
		case entry.Statements.Nodes[3]:
			owners.width = index
		case entry.Statements.Nodes[4]:
			owners.other = index
		case entry.Statements.Nodes[5]:
			owners.third = index
		}
	}
	for index, function := range built.result.Functions {
		if function.Name == "range_field_read" && built.functionNodes[index] == nil && built.firstLinkHelperUnits[index] == entry.Statements.Nodes[3] {
			owners.helpers = append(owners.helpers, index)
		}
	}
	if owners.width < 0 || owners.other < 0 || owners.third < 0 || len(owners.helpers) != 2 {
		t.Fatalf("width %d, other %d, third %d, helpers %v: want the three bodies lowered and width's two helpers", owners.width, owners.other, owners.third, owners.helpers)
	}
	owners.widthStatement = built.program.Where(built.functionNodes[owners.width].Body().AsBlock().Statements.Nodes[0])
	owners.checkRangeUnionReads = func() error {
		owners.runs++
		return built.checkRangeUnionReads()
	}
	return owners
}

// narrow puts in function the narrow of an untyped union local that checkRangeUnionReads stops
// (TestRangeUnionNarrowStops).
func (owners *firstLinkOwners) narrow(function int) {
	held := len(owners.built.result.Locals)
	owners.built.result.Locals = append(owners.built.result.Locals, ir.Local{Name: "held", Type: ir.Union, Function: function})
	owners.built.result.Functions[function].Body = append([]ir.Statement{ir.Evaluate{Value: ir.Narrow{Value: ir.Read{Local: held, Of: ir.Union}, To: ir.Object}}}, owners.built.result.Functions[function].Body...)
}

// call puts a call of callee first in caller's body.
func (owners *firstLinkOwners) call(caller, callee int) {
	held := len(owners.built.result.Locals)
	owners.built.result.Locals = append(owners.built.result.Locals, ir.Local{Name: "argument", Type: ir.Union, Function: caller})
	owners.built.result.Functions[caller].Body = append([]ir.Statement{ir.Evaluate{Value: ir.Call{Function: callee, Arguments: []ir.Expression{ir.Read{Local: held, Of: ir.Union}}, Returns: owners.built.result.Functions[callee].Returns}}}, owners.built.result.Functions[caller].Body...)
}

// trapWidth traps width by an earlier pass's stop in its body, as findCycles' did formatStringFromArgs' closure on
// tsc, so a helper width made and a live unit uses too keeps its code with its maker trapped.
func (owners *firstLinkOwners) trapWidth(t *testing.T) {
	t.Helper()
	if err := owners.built.firstLinkPass("earlierPass", false, &NotYet{Where: owners.widthStatement, What: "an earlier pass's stop"}, nil); err != nil {
		t.Fatalf("the earlier pass: got %v, want width trapped", err)
	}
	if _, trapped := owners.built.firstLinkTrappedAt(owners.built.functionNodes[owners.width]); !trapped {
		t.Fatal("width isn't trapped by the earlier pass")
	}
	owners.rowsBeforeThePass = len(owners.built.traps)
}

// pass runs checkRangeUnionReads as a first link does, and holds it to no Echo and no Gap first, then to its rows'
// units, the second and later Suspect, findCycles' way of runs: the gathered run and the run again.
func (owners *firstLinkOwners) pass(t *testing.T, units ...string) {
	t.Helper()
	if err := owners.built.firstLinkPass("checkRangeUnionReads", false, owners.checkRangeUnionReads(), owners.checkRangeUnionReads); err != nil {
		t.Fatalf("the pass: got %v, want its stops recorded and nil", err)
	}
	rows := firstLinkLocalSites(&ir.Program{Traps: owners.built.traps[owners.rowsBeforeThePass:]})
	for _, row := range rows {
		if row.Echo || row.Kind == "Gap" {
			t.Fatalf("an Echo or a Gap among the pass's rows %+v: a stop in the helper's code was placed in a trapped unit or none", rows)
		}
	}
	if len(rows) != len(units) {
		t.Fatalf("rows: got %+v, want one for each of %v", rows, units)
	}
	for index, row := range rows {
		if row.Unit != units[index] || row.Kind != "NotYet" || row.Suspect != (index > 0) {
			t.Errorf("row %d: got %+v, want %s's NotYet, Suspect past the first", index, row, units[index])
		}
	}
	if owners.runs != 2 {
		t.Errorf("checkRangeUnionReads ran %d times, want 2: the gathered run and the run again", owners.runs)
	}
	if got := owners.built.result.TrapJudgmentsAbandoned; len(got) != 0 {
		t.Errorf("TrapJudgmentsAbandoned: got %+v, want none", got)
	}
}

// A stop in a helper's code whose maker an earlier pass trapped is placed at each of the helper's live owners
// (stopWheres, #wavembw wall 14, Compiler's ruling): other and third each call width's first helper, so both trap in
// the one run, the helper is stubbed with them, and nothing is an Echo, where placed at width, its maker, the stop
// was an Echo that gave the pass's judgment up, as at utilities.ts:8630:39 on tsc.
// Mutant (first-link-helper-owners.mutants.md, A): the placement back at the maker, an Echo row.
func TestFirstLinkHelperStopTrapsEveryLiveCaller(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	owners.narrow(owners.helpers[0])
	owners.call(owners.other, owners.helpers[0])
	owners.call(owners.third, owners.helpers[0])
	owners.trapWidth(t)
	owners.pass(t, "main.ts other", "main.ts third")
	if !firstLinkStubBody(owners.built.result.Functions[owners.helpers[0]].Body) {
		t.Errorf("the helper: got %+v, want it stubbed once every owner is trapped", owners.built.result.Functions[owners.helpers[0]].Body)
	}
}

// A helper some use of which lies in no unit, here the program's table of exports, has no whole owner list, so its
// stop is unplaced, a Gap, and the pass's judgment is abandoned loudly, never placed at a part of its owners: other,
// which calls it too, isn't trapped, and the helper keeps its code.
func TestFirstLinkHelperOwnedByATableIsAGap(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	owners.narrow(owners.helpers[0])
	owners.call(owners.other, owners.helpers[0])
	owners.built.result.Exports = append(owners.built.result.Exports, ir.Export{Name: "held", Function: owners.helpers[0]})
	owners.trapWidth(t)
	if err := owners.built.firstLinkPass("checkRangeUnionReads", false, owners.checkRangeUnionReads(), owners.checkRangeUnionReads); err != nil {
		t.Fatalf("the pass: got %v, want its stop recorded and nil", err)
	}
	rows := firstLinkLocalSites(&ir.Program{Traps: owners.built.traps[owners.rowsBeforeThePass:]})
	if len(rows) != 1 || rows[0].Kind != "Gap" || rows[0].Unit != "" {
		t.Fatalf("rows: got %+v, want one Gap, in no unit", rows)
	}
	if got := owners.built.result.TrapJudgmentsAbandoned; len(got) != 1 || got[0].Pass != "checkRangeUnionReads" || got[0].Why != "Gap" {
		t.Errorf("TrapJudgmentsAbandoned: got %+v, want checkRangeUnionReads' Gap", got)
	}
	if _, trapped := owners.built.firstLinkTrappedAt(owners.built.functionNodes[owners.other]); trapped {
		t.Error("other is trapped: a part of the helper's owners was taken for the whole")
	}
	if firstLinkStubBody(owners.built.result.Functions[owners.helpers[0]].Body) {
		t.Error("the helper is stubbed while other still calls it")
	}
}

// A helper reached through a second helper is owned by that helper's owners, transitively: width's first helper is
// called by its second, which other and third call, so the stop in the first helper's code traps other and third in
// the one run, and both helpers are stubbed with them.
// Mutant (first-link-helper-owners.mutants.md, B): the transitive step dropped, so the inner helper's only owner is
// width, trapped already, and its stop is an Echo at width.
func TestFirstLinkHelperThroughAHelperTrapsItsOwners(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	owners.narrow(owners.helpers[0])
	owners.call(owners.helpers[1], owners.helpers[0])
	owners.call(owners.other, owners.helpers[1])
	owners.call(owners.third, owners.helpers[1])
	owners.trapWidth(t)
	owners.pass(t, "main.ts other", "main.ts third")
	for _, helper := range owners.helpers {
		if !firstLinkStubBody(owners.built.result.Functions[helper].Body) {
			t.Errorf("helper %d: got %+v, want it stubbed once every owner is trapped", helper, owners.built.result.Functions[helper].Body)
		}
	}
}

// A helper's value is an owner's use as a call is: other makes a closure of width's first helper and stores it in a
// local, and third calls the helper as a closure call's direct code (CallClosure.Direct, its index plus one), so
// both trap in the one run, and the helper is stubbed with them, never left live with a use no trap took.
func TestFirstLinkHelperValueAndDirectCallAreOwners(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	owners.narrow(owners.helpers[0])
	built := owners.built
	stored := len(built.result.Locals)
	built.result.Locals = append(built.result.Locals, ir.Local{Name: "stored", Type: ir.Object, Function: owners.other})
	built.result.Functions[owners.other].Body = append([]ir.Statement{ir.Declare{Local: stored, Value: ir.MakeClosure{Function: owners.helpers[0]}}}, built.result.Functions[owners.other].Body...)
	closure := len(built.result.Locals)
	built.result.Locals = append(built.result.Locals, ir.Local{Name: "closure", Type: ir.Object, Function: owners.third})
	built.result.Functions[owners.third].Body = append([]ir.Statement{ir.Evaluate{Value: ir.CallClosure{Direct: owners.helpers[0] + 1, Closure: ir.Read{Local: closure, Of: ir.Object}}}}, built.result.Functions[owners.third].Body...)
	owners.trapWidth(t)
	owners.pass(t, "main.ts other", "main.ts third")
	if !firstLinkStubBody(built.result.Functions[owners.helpers[0]].Body) {
		t.Errorf("the helper: got %+v, want it stubbed once every owner is trapped", built.result.Functions[owners.helpers[0]].Body)
	}
}

// trapAlso traps function by another earlier pass's stop at its body's first statement, so a helper's caller is
// trapped before the pass, as width is.
func (owners *firstLinkOwners) trapAlso(t *testing.T, function int) {
	t.Helper()
	where := owners.built.program.Where(owners.built.functionNodes[function].Body().AsBlock().Statements.Nodes[0])
	if err := owners.built.firstLinkPass("anotherEarlierPass", false, &NotYet{Where: where, What: "another earlier pass's stop"}, nil); err != nil {
		t.Fatalf("the other earlier pass: got %v, want function %d trapped", err, function)
	}
	if _, trapped := owners.built.firstLinkTrappedAt(owners.built.functionNodes[function]); !trapped {
		t.Fatalf("function %d isn't trapped by the other earlier pass", function)
	}
	owners.rowsBeforeThePass = len(owners.built.traps)
}

// stubbed holds each helper to being stubbed, or to keeping its code, after what names.
func (owners *firstLinkOwners) stubbed(t *testing.T, want bool, after string, helpers ...int) {
	t.Helper()
	for _, helper := range helpers {
		if got := firstLinkStubBody(owners.built.result.Functions[helper].Body); got != want {
			t.Errorf("helper %d after %s: stubbed %v, want %v: %+v", helper, after, got, want, owners.built.result.Functions[helper].Body)
		}
	}
}

// A helper is live exactly when it's reachable from a live root, and a cycle with no live root can't run, so it's
// stubbed with its maker's stub (#wavembw wall 14, Compiler's ruling). This is tsc's to_string_hint: width's first
// helper holds a narrow checkRangeUnionReads stops and calls itself, and other and third call it, so the stop is
// placed at both, they trap in the one run, and with its only use left its own the helper is stubbed, so the run
// again meets nothing, no Echo and no judgment abandoned, where weighed live it kept its code and the run again met
// its stop inside trapped units, an Echo at utilities.ts:8630:39 (J-14hwcqk).
// Mutant (first-link-helper-owners.mutants.md, C): a self-reference weighed live, an Echo row.
func TestFirstLinkHelperCallingItselfIsStubbedWithItsCallers(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	owners.narrow(owners.helpers[0])
	owners.call(owners.helpers[0], owners.helpers[0])
	owners.call(owners.other, owners.helpers[0])
	owners.call(owners.third, owners.helpers[0])
	owners.trapWidth(t)
	owners.stubbed(t, false, "width's trap", owners.helpers[0])
	owners.pass(t, "main.ts other", "main.ts third")
	owners.stubbed(t, true, "the pass", owners.helpers[0])
}

// Two helpers that call each other, other calling the first and third the second, are a cycle no root reaches once
// other and third trap in the one run, so both are stubbed.
// Mutant (first-link-helper-owners.mutants.md, C): a reference back weighed live, an Echo row here too.
func TestFirstLinkHelpersCallingEachOtherAreStubbedWithTheirCallers(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	owners.narrow(owners.helpers[0])
	owners.call(owners.helpers[0], owners.helpers[1])
	owners.call(owners.helpers[1], owners.helpers[0])
	owners.call(owners.other, owners.helpers[0])
	owners.call(owners.third, owners.helpers[1])
	owners.trapWidth(t)
	owners.stubbed(t, false, "width's trap", owners.helpers...)
	owners.pass(t, "main.ts other", "main.ts third")
	owners.stubbed(t, true, "the pass", owners.helpers...)
}

// A cycle one live caller reaches keeps its code: third, which calls the second helper, is trapped by an earlier pass
// as width is, and other, which calls the first, is live, so both helpers keep their code, and the stop in the
// first's code is placed at other alone, which traps, and then both are stubbed.
func TestFirstLinkHelperCycleWithALiveCallerKeepsItsCode(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	owners.narrow(owners.helpers[0])
	owners.call(owners.helpers[0], owners.helpers[1])
	owners.call(owners.helpers[1], owners.helpers[0])
	owners.call(owners.other, owners.helpers[0])
	owners.call(owners.third, owners.helpers[1])
	owners.trapWidth(t)
	owners.trapAlso(t, owners.third)
	owners.stubbed(t, false, "width's and third's traps", owners.helpers...)
	owners.pass(t, "main.ts other")
	owners.stubbed(t, true, "the pass", owners.helpers...)
}

// gapKeepsLive runs checkRangeUnionReads over helpers of width's that a use no unit holds keeps live, and holds it
// to one Gap, in no unit, the judgment abandoned, and each helper keeping its code before the pass and after it.
func (owners *firstLinkOwners) gapKeepsLive(t *testing.T, helpers ...int) {
	t.Helper()
	owners.stubbed(t, false, "width's trap", helpers...)
	if err := owners.built.firstLinkPass("checkRangeUnionReads", false, owners.checkRangeUnionReads(), owners.checkRangeUnionReads); err != nil {
		t.Fatalf("the pass: got %v, want its stop recorded and nil", err)
	}
	rows := firstLinkLocalSites(&ir.Program{Traps: owners.built.traps[owners.rowsBeforeThePass:]})
	if len(rows) != 1 || rows[0].Kind != "Gap" || rows[0].Unit != "" {
		t.Fatalf("rows: got %+v, want one Gap, in no unit", rows)
	}
	if got := owners.built.result.TrapJudgmentsAbandoned; len(got) != 1 || got[0].Pass != "checkRangeUnionReads" || got[0].Why != "Gap" {
		t.Errorf("TrapJudgmentsAbandoned: got %+v, want checkRangeUnionReads' Gap", got)
	}
	owners.stubbed(t, false, "the pass", helpers...)
}

// A cycle the program's table of exports names stays live with no unit's call: the table is a root no trap takes, so
// both helpers keep their code with width trapped, and the stop in the first's code is a Gap, as a helper a table
// uses is (TestFirstLinkHelperOwnedByATableIsAGap).
func TestFirstLinkHelperCycleUsedFromATableStaysLive(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	owners.narrow(owners.helpers[0])
	owners.call(owners.helpers[0], owners.helpers[1])
	owners.call(owners.helpers[1], owners.helpers[0])
	owners.built.result.Exports = append(owners.built.result.Exports, ir.Export{Name: "held", Function: owners.helpers[1]})
	owners.trapWidth(t)
	owners.gapKeepsLive(t, owners.helpers...)
}

// A cycle reached only through an entry stored in a table a backend reads stays live: the program's method targets,
// which the native backend reads, hold the second helper as a method signature with no other target, the entry
// naming it and nothing else, a use no unit holds, so both helpers keep their code with width trapped, and the stop
// in the first's code is a Gap. A table no backend reads is no root (firstLinkJudgmentOnlyFields), so the pin stores
// it where only the table's root can keep it live; the exports table is TestFirstLinkHelperCycleUsedFromATableStaysLive's.
func TestFirstLinkHelperCycleStoredInATableStaysLive(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	owners.narrow(owners.helpers[0])
	owners.call(owners.helpers[0], owners.helpers[1])
	owners.call(owners.helpers[1], owners.helpers[0])
	if owners.built.result.MethodTargets == nil {
		owners.built.result.MethodTargets = ir.SortedMap[int, []int]{}
	}
	owners.built.result.MethodTargets[owners.helpers[1]] = []int{}
	owners.trapWidth(t)
	owners.gapKeepsLive(t, owners.helpers...)
}

// A helper whose only use outside its trapped maker is a view-array record is stubbed with its maker: the record is a
// copy, for checkViewArrays, of a value lowering made in width's code, which no backend reads and which never runs
// (firstLinkJudgmentOnlyFields; narrowed_union_member and cast_array_arm on tsc, J-sv2176c, #wavembw wall 14,
// Compiler's ruling). width calls its first helper, whose call a use of a view's array records, and its second,
// whose value a cast to a writable view records; once width traps, neither is any table's, so both are stubbed, and
// checkRangeUnionReads meets neither narrow: no Gap and no judgment abandoned.
// Mutant (first-link-helper-owners.mutants.md, D): the list emptied, so each record is a table that keeps its helper
// live, and the pass's stop in it is a Gap.
func TestFirstLinkHelperUsedOnlyByAViewArrayRecordIsStubbed(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	built := owners.built
	for _, helper := range owners.helpers {
		owners.narrow(helper)
		owners.call(owners.width, helper)
	}
	used := ir.Call{Function: owners.helpers[0], Returns: built.result.Functions[owners.helpers[0]].Returns}
	built.result.ViewArrayUses = append(built.result.ViewArrayUses, ir.ViewArrayUse{Array: used, Where: owners.widthStatement, Member: "length"})
	cast := ir.Call{Function: owners.helpers[1], Returns: built.result.Functions[owners.helpers[1]].Returns}
	built.result.ViewArrayCasts = append(built.result.ViewArrayCasts, ir.ViewArrayCast{Value: cast, Where: owners.widthStatement})
	owners.trapWidth(t)
	if err := built.firstLinkPass("checkRangeUnionReads", false, owners.checkRangeUnionReads(), owners.checkRangeUnionReads); err != nil {
		t.Fatalf("the pass: got %v, want nil", err)
	}
	if rows := firstLinkLocalSites(&ir.Program{Traps: built.traps[owners.rowsBeforeThePass:]}); len(rows) != 0 {
		t.Fatalf("rows: got %+v, want none: a helper only a view-array record uses was kept live, so the pass met its narrow, a Gap", rows)
	}
	if got := built.result.TrapJudgmentsAbandoned; len(got) != 0 {
		t.Errorf("TrapJudgmentsAbandoned: got %+v, want none", got)
	}
	owners.stubbed(t, true, "width's trap", owners.helpers...)
}

// A helper whose only use outside its trapped maker is a view origin is stubbed with its maker: the origin is the
// value a cast to a view made in width's code, kept for lowering's view passes (cast_proof.go, view_arrays.go), which
// no backend reads and which never runs, so it's no root (firstLinkJudgmentOnlyFields, #wavembw wall 14, Compiler's
// ruling). width makes a closure of its first helper, the origin holds it, and once width traps the helper is
// stubbed, so checkRangeUnionReads meets no narrow: no Gap and no judgment abandoned.
// Mutant (first-link-helper-owners.mutants.md, D): the list emptied, so the origin is a table that keeps the helper
// live, and the pass's stop in it is a Gap.
func TestFirstLinkHelperUsedOnlyByAViewOriginIsStubbed(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	built := owners.built
	owners.narrow(owners.helpers[0])
	origin := ir.MakeClosure{Function: owners.helpers[0]}
	made := len(built.result.Locals)
	built.result.Locals = append(built.result.Locals, ir.Local{Name: "origin", Type: ir.Object, Function: owners.width})
	built.result.Functions[owners.width].Body = append([]ir.Statement{ir.Declare{Local: made, Value: origin}}, built.result.Functions[owners.width].Body...)
	built.result.ViewOrigins = append(built.result.ViewOrigins, origin)
	owners.trapWidth(t)
	if err := built.firstLinkPass("checkRangeUnionReads", false, owners.checkRangeUnionReads(), owners.checkRangeUnionReads); err != nil {
		t.Fatalf("the pass: got %v, want nil", err)
	}
	if rows := firstLinkLocalSites(&ir.Program{Traps: built.traps[owners.rowsBeforeThePass:]}); len(rows) != 0 {
		t.Fatalf("rows: got %+v, want none: a helper only a view origin uses was kept live, so the pass met its narrow, a Gap", rows)
	}
	if got := built.result.TrapJudgmentsAbandoned; len(got) != 0 {
		t.Errorf("TrapJudgmentsAbandoned: got %+v, want none", got)
	}
	owners.stubbed(t, true, "width's trap", owners.helpers[0])
}

// A helper a view-array record uses and a table a backend reads names too stays live: the exports table, which the
// JavaScript backend and the worker read, is a root, so the helper keeps its code with width trapped, and its stop is
// a Gap, as any helper a table uses (TestFirstLinkHelperOwnedByATableIsAGap).
func TestFirstLinkHelperInAViewArrayRecordAndABackendTableStaysLive(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	built := owners.built
	owners.narrow(owners.helpers[0])
	owners.call(owners.width, owners.helpers[0])
	used := ir.Call{Function: owners.helpers[0], Returns: built.result.Functions[owners.helpers[0]].Returns}
	built.result.ViewArrayUses = append(built.result.ViewArrayUses, ir.ViewArrayUse{Array: used, Where: owners.widthStatement, Member: "length"})
	built.result.Exports = append(built.result.Exports, ir.Export{Name: "held", Function: owners.helpers[0]})
	owners.trapWidth(t)
	owners.gapKeepsLive(t, owners.helpers[0])
}

// A helper a live class dispatches to stays live: a class's method table (Class.Methods, counted in
// functionReferenceFields) names width's first helper as a method, the only use of it once width traps, and the
// class table is a root, so the helper keeps its code and its stop is a Gap. No source program makes a helper a
// class's method, so the class is built as the IR these pins build. Missing the table stubbed a helper a live class
// still calls (#wavembw wall 14, Compiler's ruling).
// Mutant (first-link-helper-owners.mutants.md, E): Class.Methods dropped from functionReferenceFields, so the helper
// has no use once width traps, and it's stubbed while the class dispatches to it.
func TestFirstLinkHelperAClassDispatchesToStaysLive(t *testing.T) {
	t.Parallel()
	owners := firstLinkOwnersLowering(t)
	owners.narrow(owners.helpers[0])
	owners.built.result.Classes = append(owners.built.result.Classes, ir.Class{Name: "Dispatching", Constructor: -1, Methods: []int{owners.helpers[0]}})
	owners.trapWidth(t)
	owners.gapKeepsLive(t, owners.helpers[0])
}
