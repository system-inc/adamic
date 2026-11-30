package lower

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// countTypeBudgetSpentAfter is the ask after which the budget pins plant a spent relation budget, K: past one read of
// the budget (countTypeBudgetEvery) and short of the next, so the stop the pins hold comes at a read, not at an ask
// (#wavembw).
const countTypeBudgetSpentAfter = 2500

// countTypeBudgetPlanted plants, while the pin runs, a relation budget spent once countTypeTargets has asked
// countTypeBudgetSpentAfter times, as the tally counts them, through relationOverflowStandIn, and returns the tally
// (#wavembw).
func countTypeBudgetPlanted(t *testing.T) *countTypeClassesCounts {
	t.Helper()
	tally := &countTypeClassesCounts{}
	countTypeClassesTally.Store(tally)
	t.Cleanup(func() { countTypeClassesTally.Store(nil) })
	standIn := func() string {
		if tally.asks.Load() >= countTypeBudgetSpentAfter {
			return firstLinkBudgetSpentPlanted
		}
		return ""
	}
	relationOverflowStandIn.Store(&standIn)
	t.Cleanup(func() { relationOverflowStandIn.Store(nil) })
	return tally
}

// countTypeBudgetLoaded is countTypeBudgetSource(80) loaded, with the asks its count-target matrix makes unplanted,
// which must pass the planted budget by more than one read's asks, or the pins would prove nothing (#wavembw).
func countTypeBudgetLoaded(t *testing.T) *load.Program {
	t.Helper()
	tally := &countTypeClassesCounts{}
	countTypeClassesTally.Store(tally)
	defer countTypeClassesTally.Store(nil)
	if _, err := lowerSourceAs(t, countTypeBudgetSource(80), ".ts"); err != nil {
		t.Fatalf("the budget program, unplanted: %v, want it lowered", err)
	}
	if runs, asks := tally.runs.Load(), tally.asks.Load(); runs == 0 || asks/runs <= countTypeBudgetSpentAfter+countTypeBudgetEvery {
		t.Fatalf("the budget program's matrix asked %d times in %d runs, not more than %d a run, so a budget spent after %d asks never stops it", asks, runs, countTypeBudgetSpentAfter+countTypeBudgetEvery, countTypeBudgetSpentAfter)
	}
	loaded, err := load.Load([]string{writeAgreementSource(t, "main.ts", countTypeBudgetSource(80))})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return loaded
}

// countTypeBudgetAsksStopped holds the asks a planted run made to the planted ask and at most one read's asks past it
// (#wavembw).
func countTypeBudgetAsksStopped(t *testing.T, tally *countTypeClassesCounts) {
	t.Helper()
	if asks := tally.asks.Load(); asks < countTypeBudgetSpentAfter || asks > countTypeBudgetSpentAfter+countTypeBudgetEvery {
		t.Errorf("countTypeTargets asked %d times past a budget spent after %d asks, want it stopped within %d asks of it", asks, countTypeBudgetSpentAfter, countTypeBudgetEvery)
	}
	if runs := tally.runs.Load(); runs != 0 {
		t.Errorf("%d runs of countTypeTargets ran to their end past the spent budget, want none", runs)
	}
}

// On tsc's first link resolveCountTypes asked 45.8M pairs of target and record classes; the first 3.4M spent the
// checker's relation budget, every ask after it overflowed and the run never ended (J-59990qw). So countTypeTargets
// reads the budget every countTypeBudgetEvery asks and stops once it's spent. With a budget planted spent after 2,500
// asks, an ordinary lowering of an 80-function program stops with the overflow named at resolveCountTypes, the asks
// stopping within one read of the 2,500th, and no run of the matrix reaching its end to write its rows. Mutant
// (count-types-budget.mutants.md, A): the read dropped, and the program lowers.
//
// Not parallel: countTypeClassesTally and relationOverflowStandIn reach every lowering in the package while they're set,
// and no parallel test runs beside a sequential one.
func TestCountTypeTargetsStopWhereTheBudgetIsSpent(t *testing.T) {
	loaded := countTypeBudgetLoaded(t)
	tally := countTypeBudgetPlanted(t)
	program, err := Lower(context.Background(), loaded)
	var notYet *NotYet
	if !errors.As(err, &notYet) {
		t.Fatalf("an ordinary lowering past a budget spent partway through its count targets: got %v and a program %t, want a NotYet", err, program != nil)
	}
	want := "resolveCountTypes' count targets, asked until a type relation the checker gave up on as too complex, whose answer lowering read (" + firstLinkBudgetSpentPlanted + ")"
	if notYet.What != want || notYet.Where != "main.ts" {
		t.Errorf("the stop: got %q at %q, want %q at main.ts", notYet.What, notYet.Where, want)
	}
	countTypeBudgetAsksStopped(t, tally)
}

// In a first link the same stop is findCycles', which firstLinkPass records as the spent budget's Error row on
// findCycles and abandons, never running it again, and every pass after it abandons with the same words, so
// checkClosureSpreadLayouts, the one pass that reads FunctionTypeTargets, never judges a row. The lowering goes on, and
// its program holds no row: the matrix wrote none, so a reader bounds each call by ClosureTargets, as before
// resolveCountTypes runs (#wavembw). Mutant (count-types-budget.mutants.md, A) turns it red too: the matrix runs to its
// end and writes every row.
//
// Not parallel: countTypeClassesTally and relationOverflowStandIn reach every lowering in the package while they're set,
// and no parallel test runs beside a sequential one.
func TestCountTypeTargetsFirstLinkStopsAtTheSpentBudget(t *testing.T) {
	loaded := countTypeBudgetLoaded(t)
	tally := countTypeBudgetPlanted(t)
	program, err := LowerWithOptions(context.Background(), loaded, Options{FirstLinkTraps: true})
	if err != nil {
		t.Fatalf("a first-link lowering past a budget spent partway through its count targets: %v, want its rows", err)
	}
	countTypeBudgetAsksStopped(t, tally)
	if len(program.FunctionTypeTargets) != 0 {
		t.Errorf("FunctionTypeTargets holds %d rows past the spent budget, want none", len(program.FunctionTypeTargets))
	}
	at := slices.IndexFunc(program.Traps, func(row ir.Trap) bool { return row.Phase == "findCycles" })
	if at < 0 {
		t.Fatalf("no findCycles row among %+v", program.Traps)
	}
	firstLinkBudgetRow(t, program.Traps[at], "findCycles", firstLinkBudgetSpentPlanted)
	abandoned := map[string]bool{}
	for _, entry := range program.TrapJudgmentsAbandoned {
		abandoned[entry.Pass] = true
	}
	for _, pass := range []string{"findCycles", "checkClosureSpreadLayouts"} {
		if !abandoned[pass] {
			t.Errorf("%s isn't abandoned past the spent budget: TrapJudgmentsAbandoned %+v", pass, program.TrapJudgmentsAbandoned)
		}
	}
}

// A count target whose type is a primitive holds no closure, so countTypeTargets answers each record's object type
// against it false without asking (countTypePrimitive). In countTypePruneSource count's number and label's string are
// pruned, each row present and empty, and the asks drop by exactly those two target classes times the record classes;
// held's object and anything's {} hold every closure, as asking gives, and every row is the one asking each record
// gives. Mutant (count-types-budget.mutants.md, B): the prune widened to every type with no call signature, and held's
// and anything's rows come out empty.
//
// Not parallel: countTypeClassesTally counts every lowering in the package while it's set, and no parallel test runs
// beside a sequential one.
func TestCountTypeTargetsPrunePrimitiveTargets(t *testing.T) {
	program, check, _ := viewedElementsProgram(t, writeAgreementSource(t, "main.ts", countTypePruneSource))
	entry := program.Files()[0]
	declared := func(kind ast.Kind, name string) *checker.Type {
		return countTypeClassesDeclared(t, check, entry, kind, name)
	}
	var arrows []*checker.Type
	countTypeClassesFind(entry, func(node *ast.Node) bool {
		if node.Kind == ast.KindArrowFunction {
			arrows = append(arrows, check.GetTypeAtLocation(node))
		}
		return false
	})
	if len(arrows) != 2 {
		t.Fatalf("the fixture has %d arrow functions, want held's and anything's", len(arrows))
	}
	records := []*checker.Type{declared(ast.KindFunctionDeclaration, "increment"), declared(ast.KindFunctionDeclaration, "shout"), arrows[0], arrows[1]}
	for _, record := range records {
		if record.Flags()&checker.TypeFlagsObject == 0 {
			t.Fatalf("the record %s isn't an object type, so the prune wouldn't skip it", check.TypeToString(record))
		}
	}
	count, label := declared(ast.KindVariableDeclaration, "count"), declared(ast.KindVariableDeclaration, "label")
	held, anything := declared(ast.KindVariableDeclaration, "held"), declared(ast.KindVariableDeclaration, "anything")
	if count.Flags() != checker.TypeFlagsNumber || label.Flags() != checker.TypeFlagsString {
		t.Fatalf("count is %s and label %s, want number and string", check.TypeToString(count), check.TypeToString(label))
	}
	targets := map[int]*checker.Type{}
	for _, target := range []*checker.Type{count, label, held, anything, records[0]} {
		targets[int(target.Id())] = target
	}
	if len(targets) != 5 {
		t.Fatalf("the five targets are %d types", len(targets))
	}
	lowering := &lowering{program: program, checker: check, result: &ir.Program{}, this: -1, functionIndex: -1}
	for index, record := range records {
		lowering.closureRecords = append(lowering.closureRecords, closureRecord{proven: record, function: index})
	}
	tally := &countTypeClassesCounts{}
	countTypeClassesTally.Store(tally)
	defer countTypeClassesTally.Store(nil)
	// The whole matrix, as every target gets with no reach cut: the hand-built program holds no call (count_types_reach.go).
	if err := lowering.countTypeRows(targets, nil); err != nil {
		t.Fatalf("countTypeRows: %v", err)
	}
	sourceClasses, pairs := tally.sourceClasses.Load(), tally.pairs.Load()
	if pruned := tally.pruned.Load(); pruned != 2*sourceClasses {
		t.Errorf("the prune skipped %d pairs, want count's and label's classes times the %d record classes, %d", pruned, sourceClasses, 2*sourceClasses)
	}
	if asks := tally.asks.Load(); asks != pairs-2*sourceClasses {
		t.Errorf("countTypeTargets asked %d times of %d class pairs, want %d: every pair but count's and label's", asks, pairs, pairs-2*sourceClasses)
	}
	every := []int{0, 1, 2, 3}
	for _, want := range []struct {
		name   string
		target *checker.Type
		row    []int
	}{{"count", count, []int{}}, {"label", label, []int{}}, {"held", held, every}, {"anything", anything, every}} {
		row, present := lowering.result.FunctionTypeTargets[int(want.target.Id())]
		if !present || row == nil || !slices.Equal(row, want.row) {
			t.Errorf("%s's %s has row %v (present %t), want %v", want.name, check.TypeToString(want.target), row, present, want.row)
		}
	}
	for id, target := range targets {
		asked := []int{}
		for index, record := range records {
			if check.IsTypeAssignableTo(record, target) {
				asked = append(asked, index)
			}
		}
		if row := lowering.result.FunctionTypeTargets[id]; !slices.Equal(row, asked) {
			t.Errorf("%s has row %v, but asking each record gives %v", check.TypeToString(target), row, asked)
		}
	}
}

// The periodic read sees the budget every countTypeBudgetEvery asks, so the asks past the last one go unread by it, and
// an overflow among them answered not assignable. countTypeRows reads the budget once whole after its last ask, before
// any row is made of those answers (Compiler's should on head 1, #wavembw). With a budget planted spent after the first
// ask of a matrix of one, which no periodic read sees, it stops with the periodic read's words and writes no row.
// Mutant (count-types-reach.mutants.md, E): the read after the last ask dropped, and the row is written from the
// overflowed answer.
// Not parallel: countTypeClassesTally and relationOverflowStandIn reach every lowering in the package while they're set.
func TestCountTypeTargetsReadTheBudgetAfterTheirLastAsk(t *testing.T) {
	lowering, step := countTypeReachHandBuilt(t)
	tally := &countTypeClassesCounts{}
	countTypeClassesTally.Store(tally)
	defer countTypeClassesTally.Store(nil)
	standIn := func() string {
		if tally.asks.Load() >= 1 {
			return firstLinkBudgetSpentPlanted
		}
		return ""
	}
	relationOverflowStandIn.Store(&standIn)
	defer relationOverflowStandIn.Store(nil)
	err := lowering.countTypeRows(map[int]*checker.Type{int(step.Id()): step}, nil)
	if asks := tally.asks.Load(); asks == 0 || asks%countTypeBudgetEvery == 0 {
		t.Fatalf("the matrix asked %d times, want a count past the last periodic read", asks)
	}
	var notYet *NotYet
	want := "resolveCountTypes' count targets, asked until a type relation the checker gave up on as too complex, whose answer lowering read (" + firstLinkBudgetSpentPlanted + ")"
	if !errors.As(err, &notYet) || notYet.What != want {
		t.Fatalf("a budget spent after the last periodic read: got %v, want a NotYet %q", err, want)
	}
	if len(lowering.result.FunctionTypeTargets) != 0 {
		t.Errorf("FunctionTypeTargets holds %d rows past the spent budget, want none", len(lowering.result.FunctionTypeTargets))
	}
}
