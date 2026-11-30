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
