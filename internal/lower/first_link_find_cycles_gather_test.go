package lower

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

// cyclesGatherForwarded is the words of graphTypes' forwarded-frame refusal (forwardedCycle).
const cyclesGatherForwarded = "a nested callback retains a cyclic parent environment through a forwarded frame"

// cyclesGatherJSON begins the words of jsonReferenceReach's stop at a value that can reach a Link.
const cyclesGatherJSON = "JSON.stringify a value that can reach Link, a graph type"

// cyclesGatherLower lowers source, a .ts program, as one first-link lowering, never again with every element read
// checked, and counts findCycles' runs while it does. A caller sets the count, so it isn't parallel.
func cyclesGatherLower(t *testing.T, source string) (*ir.Program, int64) {
	t.Helper()
	loaded, err := load.Load([]string{writeAgreementSource(t, "main.ts", source)})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	t.Cleanup(release)
	var runs atomic.Int64
	findCyclesRuns.Store(&runs)
	defer findCyclesRuns.Store(nil)
	built, err := lowerWithElementKey(&viewElementKey{}, loaded, check, entry, nil, false, false, ModuleFormatEcmaScript, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	return built.result, runs.Load()
}

// cyclesGatherRows is a program's rows findCycles made, each site from its file's base name on.
func cyclesGatherRows(program *ir.Program) []ir.Trap {
	var rows []ir.Trap
	for _, row := range firstLinkLocalSites(program) {
		if row.Phase == "findCycles" {
			rows = append(rows, row)
		}
	}
	return rows
}

// A first-link lowering's findCycles gathers every finding of one run, across its arms, and judges each arm to the
// end, so it runs once however many findings it traps, where each trap ran it again, some 34 s a run on tsc, 42
// runs in all (#wavembw, wall 9, J-5gag2bq). make0's and make1's callbacks stop graphTypes, show's JSON.stringify
// stops jsonReferenceReach: three rows, Suspect past the first, one run.
// Mutant (first-link-find-cycles-gather.mutants.md, A): the gather stopping after its first finding, and findCycles
// runs four times, once for each trap and once more.
//
// Not parallel: findCyclesRuns counts every run of findCycles in the process while it's set, and no parallel test
// runs beside a sequential one.
func TestFirstLinkFindCyclesRunsOnceForFindingsAcrossArms(t *testing.T) {
	program, runs := cyclesGatherLower(t, cyclesGatherArms())
	rows := cyclesGatherRows(program)
	want := []struct{ unit, reason string }{
		{"main.ts make0.callback.anonymous_1", cyclesGatherForwarded},
		{"main.ts make1.callback.anonymous_1", cyclesGatherForwarded},
		{"main.ts show", cyclesGatherJSON},
	}
	if runs != 1 {
		t.Errorf("findCycles ran %d times for rows %+v, want once", runs, rows)
	}
	if len(rows) != len(want) {
		t.Fatalf("rows: got %+v, want %d", rows, len(want))
	}
	for index, row := range rows {
		if row.Unit != want[index].unit || !strings.HasPrefix(row.Reason, want[index].reason) || row.Echo || row.Suspect != (index > 0) {
			t.Errorf("row %d: got %+v, want %s stopped as %q, no Echo, Suspect past the first", index, row, want[index].unit, want[index].reason)
		}
	}
	if len(program.TrapJudgmentsAbandoned) != 0 {
		t.Errorf("TrapJudgmentsAbandoned: got %+v, want none", program.TrapJudgmentsAbandoned)
	}
}

// A gathered run goes on past a graphTypes stop, and the arms after it read the graph it marked, which only an
// unstubbed program makes; findCycles then runs again with those findings trapped, from the state its first run
// started from, so the run again reports what a lowering of the stubbed program reports (Compiler's ruling on
// #wavembw). trapped's c stops the loose-slot judgment, and trapped's join makes Link a graph type, which live's
// JSON.stringify reads: the gathered run reports both, live's Suspect. Once trapped traps, its join is the stub, Link
// is no graph type, and the run again, which has no seed and so marks no graph, finds nothing, as the lowering
// whose trapped and live trap in their bodies (by Math.random) finds nothing and marks no graph. The first run's
// graphFlows numbered the allocation sites of the IR trapped's and live's code was still in, so the run again drops
// those and keep's held is numbered as the stubbed program numbers it.
// Mutants (first-link-find-cycles-gather.mutants.md): B, the run again keeping the graph the first run marked, and
// it meets trapped's JSON.stringify of a, and live's, as stopped at a graph type, an Echo and a Gap; C, the run again
// keeping the sites the first run numbered, and keep's held keeps the unstubbed program's site.
//
// Not parallel: findCyclesRuns counts every run of findCycles in the process while it's set, and no parallel test
// runs beside a sequential one.
func TestFirstLinkFindCyclesRunAgainStartsAfresh(t *testing.T) {
	program, runs := cyclesGatherLower(t, cyclesGatherPartial("0", ""))
	rows := cyclesGatherRows(program)
	if runs != 2 {
		t.Errorf("findCycles ran %d times, want twice: the gathered run, and the run again past the graphTypes stop", runs)
	}
	const batch = 2
	if len(rows) < batch || rows[0].Unit != "main.ts trapped" || rows[0].Suspect || !strings.Contains(rows[0].Reason, "'c', a variable a function value captures") ||
		rows[1].Unit != "main.ts live" || !rows[1].Suspect || !strings.HasPrefix(rows[1].Reason, cyclesGatherJSON) {
		t.Fatalf("the gathered run's rows: got %+v, want trapped's loose-slot stop at c, then live's JSON.stringify, Suspect", rows)
	}
	stubbed, err := lowerFirstLinkTS(t, cyclesGatherPartial("Math.random()", " + String(Math.random())"), true)
	if err != nil {
		t.Fatal(err)
	}
	if all := firstLinkLocalSites(stubbed); len(all) != 2 || all[0].Unit != "main.ts trapped" || all[0].Phase != "Body" || all[1].Unit != "main.ts live" || all[1].Phase != "Body" {
		t.Fatalf("the stubbed program's rows: got %+v, want trapped's and live's Body traps alone", all)
	}
	again, want := rows[batch:], cyclesGatherRows(stubbed)
	if fmt.Sprint(again) != fmt.Sprint(want) {
		t.Errorf("the run again's rows: got %+v, want the stubbed program's %+v", again, want)
	}
	if len(program.TrapJudgmentsAbandoned) != len(stubbed.TrapJudgmentsAbandoned) {
		t.Errorf("TrapJudgmentsAbandoned: got %+v, want the stubbed program's %+v", program.TrapJudgmentsAbandoned, stubbed.TrapJudgmentsAbandoned)
	}
	if len(program.GraphTypes) != len(stubbed.GraphTypes) || len(program.GraphTypes) != 0 {
		t.Errorf("GraphTypes: got %v, want the stubbed program's %v, none", program.GraphTypes, stubbed.GraphTypes)
	}
	if got, want := cyclesGatherSites(program), cyclesGatherSites(stubbed); got != want || !strings.Contains(want, "-1") {
		t.Errorf("allocation sites: got\n%s\nwant the stubbed program's\n%s", got, want)
	}
}

// cyclesGatherSites is the allocation site ids a program's IR holds, each node's GraphTypes' negative ids in the
// order walk meets them, Main's and then each function's by its index, one line each.
func cyclesGatherSites(program *ir.Program) string {
	var sites strings.Builder
	inspect := func(node any) bool {
		value := reflect.ValueOf(node)
		if value.IsValid() && value.Kind() == reflect.Struct {
			if field := value.FieldByName("GraphTypes"); field.IsValid() && field.Type() == reflect.TypeOf([]int{}) {
				for _, id := range field.Interface().([]int) {
					if id < 0 {
						fmt.Fprintf(&sites, " %d", id)
					}
				}
				sites.WriteString(";")
			}
		}
		return true
	}
	sites.WriteString("main:")
	walk(program.Main, inspect)
	for index, function := range program.Functions {
		fmt.Fprintf(&sites, "\n%d %s:", index, function.Name)
		walk(function.Body, inspect)
	}
	return sites.String()
}

// Outside a first link findCycles stops at its first finding, in its own words, as it did before it gathered:
// make0's callback, never make1's or show's, and no findings gathered (Compiler's condition 4). The gate's job holds
// what lowering makes of these programs to its bytes before the change (TestFindCyclesLowerAsBefore).
func TestFindCyclesStopsAtTheFirstOutsideAFirstLink(t *testing.T) {
	t.Parallel()
	_, err := lowerSourceAs(t, cyclesGatherArms(), ".ts")
	var gathered *firstLinkFindings
	var refused *Refused
	if errors.As(err, &gathered) || !errors.As(err, &refused) || refused.What != cyclesGatherForwarded || !strings.Contains(refused.Where, "main.ts:15:") {
		t.Fatalf("want the one Refused at make0's callback (main.ts:15:) in its words, got %T %v", err, err)
	}
}
