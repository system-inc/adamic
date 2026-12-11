package lower

import (
	"context"
	goast "go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// firstLinkBudgetSpentPlanted is the RelationOverflow text the pins plant through firstLinkOverflowCheck.
const firstLinkBudgetSpentPlanted = "main.a:1:1: a relation the pin marked as overflowed"

// firstLinkBudgetLowering is a first-link lowering of firstLinkTwoFunctions, past its baseline, whose checker
// holds no overflow, so a pin drives its passes through firstLinkPass with the budget planted where it says.
func firstLinkBudgetLowering(test *testing.T) (*lowering, string) {
	test.Helper()
	loaded, loadError := load.Load([]string{writeAgreementSource(test, "main.a", firstLinkTwoFunctions)})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	test.Cleanup(release)
	built, lowerWithElementKeyError := lowerWithElementKey(
		&viewElementKey{},
		loaded,
		check,
		entry,
		nil,
		false,
		false,
		ModuleFormatEcmaScript,
		true,
		nil,
	)
	if lowerWithElementKeyError != nil {
		test.Fatal(lowerWithElementKeyError)
	}
	if !built.firstLinkBudgetRead || built.firstLinkOverflow != "" || len(built.result.TrapJudgmentsAbandoned) != 0 {
		test.Fatalf(
			"before the pass: baseline read %t, overflow %q, TrapJudgmentsAbandoned %+v, want read, none and none",
			built.firstLinkBudgetRead,
			built.firstLinkOverflow,
			built.result.TrapJudgmentsAbandoned,
		)
	}
	return built, built.program.Where(entry.Statements.Nodes[0].Body().AsBlock().Statements.Nodes[0])
}

// firstLinkBudgetRow is the Error row a pass abandoned past a spent budget has, overflow being RelationOverflow's
// text.
func firstLinkBudgetRow(test *testing.T, row ir.Trap, pass, overflow string) {
	test.Helper()
	if row.Kind != "Error" ||
		row.Phase != pass ||
		row.Reason != "the checker's relation budget is spent: "+overflow ||
		row.Unit != "" ||
		row.Site != "" {
		test.Fatalf("%s's row: got %+v, want the Error row naming the spent budget, with no unit", pass, row)
	}
}

// A judging pass that stops once in a first-link lowering is run again, but never past a spent relation budget:
// on tsc's first link the cache passed its budget during findCycles' second run, and the third never returned,
// every relation query overflowing and its TS2859 deduped against all before it (J-5cj56ea). The budget is
// planted between the first run and the rerun, once the stop's row is recorded, and a rerun made past it hangs,
// as tsc's did. The pass gets one Error row naming the budget, with no rerun, and is named in
// TrapJudgmentsAbandoned. A pass after it abandons with the same words and never runs, and the budget, seen
// spent, isn't read again. The pass runs on its own goroutine, waited on until it returns or test_deadline's
// teardown comes before go test's alarm, so a rerun into the planted budget reads as a red here, never as the
// package's timeout.
// Mutant (first_link_relation_budget.mutants.md, 1): firstLinkPass reads the budget after the run again rather
// than before it, and the rerun hangs until the teardown.
func TestFirstLinkPassNeverRunsPastASpentRelationBudget(test *testing.T) {
	test.Parallel()
	built, inFirst := firstLinkBudgetLowering(test)
	rows := len(built.traps)
	spent := func() bool { return len(built.traps) > rows }
	reads := 0
	built.firstLinkOverflowCheck = func() string {
		reads++
		if spent() {
			return firstLinkBudgetSpentPlanted
		}
		return ""
	}
	hang := make(chan struct{})
	test.Cleanup(func() { close(hang) })
	reruns := 0
	done := make(chan error, 1)
	go func() {
		done <- built.firstLinkPass("checkSomething", false, &NotYet{
			Where: inFirst,
			What:  "a stop in first",
		}, func() error {
			reruns++
			if spent() {
				<-hang
			}
			return nil
		})
	}()
	select {
	case passError := <-done:
		if passError != nil {
			test.Fatalf("the pass: got %v, want its stop and the spent budget recorded and nil", passError)
		}
	case <-test_deadline.Context(test).Done():
		test.Fatal(
			"the pass ran again past the relation budget planted after its first stop, and that run hung: firstLinkPass must read the budget before each run again",
		)
	}
	if reruns != 0 {
		test.Fatalf("the pass ran again %d times past the spent budget, want none", reruns)
	}
	recorded := built.traps[rows:]
	if len(recorded) != 2 || recorded[0].Kind != "NotYet" || recorded[0].Unit != "main.a first" {
		test.Fatalf("the pass's rows: got %+v, want first's NotYet, then the spent budget's Error", recorded)
	}
	firstLinkBudgetRow(test, recorded[1], "checkSomething", firstLinkBudgetSpentPlanted)
	want := []ir.TrapJudgmentAbandoned{{Pass: "checkSomething", Why: "Error"}}
	if got := built.result.TrapJudgmentsAbandoned; !slices.Equal(got, want) {
		test.Fatalf("TrapJudgmentsAbandoned: got %+v, want %+v", got, want)
	}
	ran := false
	if firstLinkPassError := built.firstLinkPass(
		"checkAfter",
		false,
		nil,
		func() error { ran = true; return nil },
	); firstLinkPassError != nil {
		test.Fatalf("the pass after: got %v, want it abandoned and nil", firstLinkPassError)
	}
	if ran || len(built.traps) != rows+3 {
		test.Fatalf("the pass after: ran %t, rows %+v, want it never run and one row more", ran, built.traps[rows:])
	}
	firstLinkBudgetRow(test, built.traps[rows+2], "checkAfter", firstLinkBudgetSpentPlanted)
	want = append(want, ir.TrapJudgmentAbandoned{Pass: "checkAfter", Why: "Error"})
	if got := built.result.TrapJudgmentsAbandoned; !slices.Equal(got, want) {
		test.Fatalf("TrapJudgmentsAbandoned after the pass after: got %+v, want %+v", got, want)
	}
	if reads != 2 {
		test.Fatalf(
			"the budget was read %d times, want twice: on the pass's entry and before its rerun, and never once seen spent",
			reads,
		)
	}
}

// A pass that never stops can still spend the budget, and it's named on that pass, never on the next one. The
// budget is planted before a pass that doesn't stop (its passError nil, as lower.go hands every pass to firstLinkPass
// in a first-link lowering), and that pass gets the Error row and is abandoned first. The pass after it stops at
// first, and abandons on entry with the same words, its stop never trapped, since its run was past the budget.
func TestFirstLinkSpentBudgetIsNamedOnThePassThatSpentIt(test *testing.T) {
	test.Parallel()
	built, inFirst := firstLinkBudgetLowering(test)
	rows := len(built.traps)
	built.firstLinkOverflowCheck = func() string { return firstLinkBudgetSpentPlanted }
	runs := 0
	run := func() error { runs++; return nil }
	if firstLinkPassError := built.firstLinkPass("checkQuiet", false, nil, run); firstLinkPassError != nil {
		test.Fatalf("the quiet pass: got %v, want it abandoned and nil", firstLinkPassError)
	}
	if firstLinkPassError := built.firstLinkPass(
		"checkNext",
		false,
		&NotYet{Where: inFirst, What: "a stop in first"},
		run,
	); firstLinkPassError != nil {
		test.Fatalf("the pass after: got %v, want it abandoned and nil", firstLinkPassError)
	}
	if runs != 0 {
		test.Fatalf("a pass ran again %d times past the spent budget, want none", runs)
	}
	recorded := built.traps[rows:]
	if len(recorded) != 2 {
		test.Fatalf("the rows: got %+v, want the quiet pass's Error, then the next's", recorded)
	}
	firstLinkBudgetRow(test, recorded[0], "checkQuiet", firstLinkBudgetSpentPlanted)
	firstLinkBudgetRow(test, recorded[1], "checkNext", firstLinkBudgetSpentPlanted)
	want := []ir.TrapJudgmentAbandoned{{Pass: "checkQuiet", Why: "Error"}, {Pass: "checkNext", Why: "Error"}}
	if got := built.result.TrapJudgmentsAbandoned; !slices.Equal(got, want) {
		test.Fatalf("TrapJudgmentsAbandoned: got %+v, want %+v", got, want)
	}
	if _, trapped := built.firstLinkStubs[built.firstLinkPassUnit(inFirst)]; trapped {
		test.Fatal("first was trapped by a stop met past the spent budget")
	}
}

// A budget spent before the first judging pass runs is the program's: a real first-link lowering of a checker
// holding an overflow mark records it once, as the RelationOverflow row with no unit, read at the baseline, and
// every whole-program pass lower.go hands firstLinkPass, read from its AST in order, then abandons with the
// budget's Error row: a judging pass in TrapJudgmentsAbandoned, a rewriting one in TrapRewritesSkipped. No second
// RelationOverflow row follows, and every row is Suspect. The mark is planted as
// TestAnOverflowedRelationMakesLoweringNotYet plants it.
// Mutant (first_link_relation_budget.mutants.md, 2): checkSlotWrites' site in lower.go hands firstLinkPass only a
// stop, and its row and its abandonment are missing.
func TestFirstLinkBudgetSpentAtTheBaselineAbandonsEveryPass(test *testing.T) {
	test.Parallel()
	backgroundContext := context.Background()
	checked, loadError := load.Load(
		[]string{writeAgreementSource(test, "main.a", "const total: number = 1 + 2;\nconsole.log(String(total));\n")},
	)
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	typeChecker, release := checked.Checker(backgroundContext, checked.Files()[0])
	defer release()
	markRelationOverflow(test, typeChecker)
	overflow := checked.RelationOverflow(typeChecker)
	if overflow == "" {
		test.Fatal("the planted mark isn't read as an overflow")
	}
	program, lowerWithOptionsError := LowerWithOptions(backgroundContext, checked, Options{FirstLinkTraps: true})
	if lowerWithOptionsError != nil {
		test.Fatalf("a first-link lowering with an overflow marked: %v, want its rows", lowerWithOptionsError)
	}
	passes, rewrites := firstLinkLowerPasses(test)
	rows := program.Traps
	if len(rows) != 1+len(passes) {
		test.Fatalf(
			"Traps: got %d rows %+v, want the RelationOverflow row and one for each of %v",
			len(rows),
			rows,
			passes,
		)
	}
	if rows[0].Kind != "NotYet" || rows[0].Phase != "RelationOverflow" || rows[0].Unit != "" {
		test.Fatalf("the first row: got %+v, want the program's RelationOverflow row", rows[0])
	}
	var abandoned []ir.TrapJudgmentAbandoned
	var skipped []string
	for index, pass := range passes {
		firstLinkBudgetRow(test, rows[1+index], pass, overflow)
		if rewrites[pass] {
			skipped = append(skipped, pass)
		} else {
			abandoned = append(abandoned, ir.TrapJudgmentAbandoned{Pass: pass, Why: "Error"})
		}
	}
	if !slices.Equal(program.TrapJudgmentsAbandoned, abandoned) {
		test.Fatalf("TrapJudgmentsAbandoned: got %+v, want %+v", program.TrapJudgmentsAbandoned, abandoned)
	}
	if !slices.Equal(program.TrapRewritesSkipped, skipped) {
		test.Fatalf("TrapRewritesSkipped: got %q, want %q", program.TrapRewritesSkipped, skipped)
	}
	for _, row := range rows {
		if !row.Suspect {
			test.Errorf("a row that isn't Suspect past the spent budget: %+v", row)
		}
	}
}

// firstLinkLowerPasses is every pass lowerWithElementKey hands firstLinkPass, by its name, in source order, and
// which of them rewrite.
func firstLinkLowerPasses(test *testing.T) ([]string, map[string]bool) {
	test.Helper()
	file, parseFileError := parser.ParseFile(token.NewFileSet(), "lower.go", nil, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	var passes []string
	rewrites := map[string]bool{}
	for _, declaration := range file.Decls {
		function, isFunction := declaration.(*goast.FuncDecl)
		if !isFunction || function.Name.Name != "lowerWithElementKey" {
			continue
		}
		goast.Inspect(function.Body, func(node goast.Node) bool {
			call, isCall := node.(*goast.CallExpr)
			if !isCall || len(call.Args) != 4 {
				return true
			}
			if selector, isSelector := call.Fun.(*goast.SelectorExpr); !isSelector ||
				selector.Sel.Name != "firstLinkPass" {
				return true
			}
			literal, isLiteral := call.Args[0].(*goast.BasicLit)
			flag, isIdent := call.Args[1].(*goast.Ident)
			if !isLiteral || !isIdent {
				test.Fatalf("a firstLinkPass call whose name or rewrites isn't written out: %#v", call)
			}
			name, unquoteError := strconv.Unquote(literal.Value)
			if unquoteError != nil {
				test.Fatal(unquoteError)
			}
			passes = append(passes, name)
			rewrites[name] = flag.Name == "true"
			return true
		})
	}
	if len(passes) == 0 {
		test.Fatal("no firstLinkPass call read from lowerWithElementKey")
	}
	return passes, rewrites
}
