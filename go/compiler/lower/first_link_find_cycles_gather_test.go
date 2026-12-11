package lower

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// cyclesGatherForwarded is the words of graphTypes' forwarded-frame refusal (forwardedCycle).
const cyclesGatherForwarded = "a nested callback retains a cyclic parent environment through a forwarded frame"

// cyclesGatherJson begins the words of jsonReferenceReach's stop at a value that can reach a Link.
const cyclesGatherJson = "JSON.stringify a value that can reach Link, a graph type"

// cyclesGatherLower lowers source, a .ts program, as one first-link lowering, never again with every element read
// checked, and counts findCycles' runs while it does. A caller sets the count, so it isn't parallel.
func cyclesGatherLower(test *testing.T, source string) (*ir.Program, int64) {
	test.Helper()
	loaded, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	test.Cleanup(release)
	var runs atomic.Int64
	findCyclesRuns.Store(&runs)
	defer findCyclesRuns.Store(nil)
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
func TestFirstLinkFindCyclesRunsOnceForFindingsAcrossArms(test *testing.T) {
	program, runs := cyclesGatherLower(test, cyclesGatherArms())
	rows := cyclesGatherRows(program)
	want := []struct{ unit, reason string }{
		{"main.ts make0.callback.anonymous_1", cyclesGatherForwarded},
		{"main.ts make1.callback.anonymous_1", cyclesGatherForwarded},
		{"main.ts show", cyclesGatherJson},
	}
	if runs != 1 {
		test.Errorf("findCycles ran %d times for rows %+v, want once", runs, rows)
	}
	if len(rows) != len(want) {
		test.Fatalf("rows: got %+v, want %d", rows, len(want))
	}
	for index, row := range rows {
		if row.Unit != want[index].unit ||
			!strings.HasPrefix(row.Reason, want[index].reason) ||
			row.Echo ||
			row.Suspect != (index > 0) {
			test.Errorf(
				"row %d: got %+v, want %s stopped as %q, no Echo, Suspect past the first",
				index,
				row,
				want[index].unit,
				want[index].reason,
			)
		}
	}
	if len(program.TrapJudgmentsAbandoned) != 0 {
		test.Errorf("TrapJudgmentsAbandoned: got %+v, want none", program.TrapJudgmentsAbandoned)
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
func TestFirstLinkFindCyclesRunAgainStartsAfresh(test *testing.T) {
	program, runs := cyclesGatherLower(test, cyclesGatherPartial("0", ""))
	rows := cyclesGatherRows(program)
	if runs != 2 {
		test.Errorf(
			"findCycles ran %d times, want twice: the gathered run, and the run again past the graphTypes stop",
			runs,
		)
	}
	const batch = 2
	if len(rows) < batch ||
		rows[0].Unit != "main.ts trapped" ||
		rows[0].Suspect ||
		!strings.Contains(rows[0].Reason, "'c', a variable a function value captures") ||
		rows[1].Unit != "main.ts live" ||
		!rows[1].Suspect ||
		!strings.HasPrefix(rows[1].Reason, cyclesGatherJson) {
		test.Fatalf(
			"the gathered run's rows: got %+v, want trapped's loose-slot stop at c, then live's JSON.stringify, Suspect",
			rows,
		)
	}
	stubbed, lowerFirstLinkTsError := lowerFirstLinkTs(
		test,
		cyclesGatherPartial("Math.random()", " + String(Math.random())"),
		true,
	)
	if lowerFirstLinkTsError != nil {
		test.Fatal(lowerFirstLinkTsError)
	}
	if all := firstLinkLocalSites(stubbed); len(all) != 2 ||
		all[0].Unit != "main.ts trapped" ||
		all[0].Phase != "Body" ||
		all[1].Unit != "main.ts live" ||
		all[1].Phase != "Body" {
		test.Fatalf("the stubbed program's rows: got %+v, want trapped's and live's Body traps alone", all)
	}
	again, want := rows[batch:], cyclesGatherRows(stubbed)
	if fmt.Sprint(again) != fmt.Sprint(want) {
		test.Errorf("the run again's rows: got %+v, want the stubbed program's %+v", again, want)
	}
	if len(program.TrapJudgmentsAbandoned) != len(stubbed.TrapJudgmentsAbandoned) {
		test.Errorf(
			"TrapJudgmentsAbandoned: got %+v, want the stubbed program's %+v",
			program.TrapJudgmentsAbandoned,
			stubbed.TrapJudgmentsAbandoned,
		)
	}
	if len(program.GraphTypes) != len(stubbed.GraphTypes) || len(program.GraphTypes) != 0 {
		test.Errorf("GraphTypes: got %v, want the stubbed program's %v, none", program.GraphTypes, stubbed.GraphTypes)
	}
	if got, want := cyclesGatherSites(
		program,
	), cyclesGatherSites(stubbed); got != want || !strings.Contains(want, "-1") {
		test.Errorf("allocation sites: got\n%s\nwant the stubbed program's\n%s", got, want)
	}
}

// cyclesGatherSites is the allocation site ids a program's IR holds, each node's GraphTypes' negative ids in the
// order walk meets them, Main's and then each function's by its index, one line each.
func cyclesGatherSites(program *ir.Program) string {
	var sites strings.Builder
	inspect := func(node any) bool {
		value := reflect.ValueOf(node)
		if value.IsValid() && value.Kind() == reflect.Struct {
			if field := value.FieldByName("GraphTypes"); field.IsValid() {
				if ids, isIds := field.Interface().([]int); isIds {
					for _, id := range ids {
						if id < 0 {
							fmt.Fprintf(&sites, " %d", id)
						}
					}
					sites.WriteString(";")
				}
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
func TestFindCyclesStopsAtTheFirstOutsideAFirstLink(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, cyclesGatherArms(), ".ts")
	var gathered *firstLinkFindings
	var refused *Refused
	if errors.As(lowerSourceAsError, &gathered) ||
		!errors.As(lowerSourceAsError, &refused) ||
		refused.What != cyclesGatherForwarded ||
		!strings.Contains(refused.Where, "main.ts:15:") {
		test.Fatalf(
			"want the one Refused at make0's callback (main.ts:15:) in its words, got %T %v",
			lowerSourceAsError,
			lowerSourceAsError,
		)
	}
}

// cyclesGatherShow is a Link join closes on itself, so Link is a graph type, and show's JSON.stringify of one
// stops jsonReferenceReach. Tail ends show's print.
func cyclesGatherShow(tail string) string {
	return cyclesGatherLink +
		"function join(a: Link, b: Link): void {\n    a.next = b;\n}\n" +
		"function show(a: Link): void {\n    console.log(String(JSON.stringify(a))" + tail + ");\n}\n" +
		"const first: Link = { next: undefined };\njoin(first, first);\nshow(first);\n"
}

// cyclesGatherTrapped is a function Math.random traps in its body, before findCycles runs.
const cyclesGatherTrapped = "function trapped(): number {\n    return Math.random();\n}\n"

// jsonReferenceReach passes over a JSON.stringify inside a trapped unit, whose stub replaced it (#wavembw, wall 9):
// show's Math.random traps show, after its JSON.stringify of a graph Link was recorded, and findCycles met the read,
// an Echo that abandoned its judgment.
// Mutant (first-link-find-cycles-gather.mutants.md, D): the pass-over dropped, and the Echo comes back.
func TestFirstLinkJsonReadOfATrappedUnitIsPassedOver(test *testing.T) {
	test.Parallel()
	program, lowerFirstLinkTsError := lowerFirstLinkTs(test, cyclesGatherShow(" + String(Math.random())"), true)
	firstLinkEchoRows(test, program, lowerFirstLinkTsError, [][2]string{{"main.ts show", "Body"}})
}

// A live JSON.stringify still stops findCycles, beside a unit that traps first, so the pass-over is for a trapped
// unit's read and never a live one's. A JSON read asks no run again, so without the pass-over this stays green:
// mutant D reds the pin above (J-hd4epzy).
func TestFirstLinkLiveJsonReadIsStillJudged(test *testing.T) {
	test.Parallel()
	program, lowerFirstLinkTsError := lowerFirstLinkTs(
		test,
		cyclesGatherTrapped+cyclesGatherShow(" + String(trapped())"),
		true,
	)
	firstLinkEchoRows(
		test,
		program,
		lowerFirstLinkTsError,
		[][2]string{{"main.ts trapped", "Body"}, {"main.ts show", "findCycles"}},
	)
}

// cyclesGatherAsyncFrame is async_test.go's frame capture cycle: read captures text, and the closure make
// returns captures read, so read's cell reaches back through make's frame, which graphTypes refuses. Ending is
// make's body past its await, which returns that closure.
func cyclesGatherAsyncFrame(ending string) string {
	return "async function make(seed: string): Promise<(n: number) => string> {\n    const text = `${seed}:held`;\n" +
		"    const read = () => text;\n    await Promise.resolve();\n" +
		ending +
		"}\n"
}

// cyclesGatherAsyncReturn returns the closure as async_test.go's does; held in a local first, the return is a
// payload lowering holds as a stop of its own (asyncPayloadFailures), which traps make before findCycles runs.
const cyclesGatherAsyncReturn = "    return (n: number) => `${read()}:${n}`;\n"

// graphTypes passes over an async frame's captured variable a trapped unit declares, whose frame its stub never
// makes (#wavembw, wall 9): make's Math.random traps make once every capture is lowered, its closure held in a
// local so the Math.random can follow it, and findCycles met read, an Echo that abandoned its judgment.
// Mutant (first-link-find-cycles-gather.mutants.md, E): the pass-over dropped, and the Echo comes back here, and the
// live twin's run again meets read again, a Gap.
func TestFirstLinkAsyncFrameCaptureOfATrappedUnitIsPassedOver(test *testing.T) {
	test.Parallel()
	program, lowerFirstLinkError := lowerFirstLink(test, cyclesGatherAsyncFrame(
		"    const result = (n: number) => `${read()}:${n}`;\n    console.log(String(Math.random()));\n    return result;\n",
	)+"const escaped = await make(`seed${3}`);\nconsole.log(escaped(7));\n", true)
	firstLinkEchoRows(test, program, lowerFirstLinkError, [][2]string{{"main.a make", "Body"}})
}

// A live async frame's capture cycle still stops findCycles, beside a unit that traps first, and the run again
// its stop asks passes over it once make traps.
// Mutant (first-link-find-cycles-gather.mutants.md, E): the pass-over dropped, and the run again meets read again, a
// Gap that abandons findCycles' judgment.
func TestFirstLinkLiveAsyncFrameCaptureIsStillJudged(test *testing.T) {
	test.Parallel()
	program, lowerFirstLinkError := lowerFirstLink(test, cyclesGatherAsyncFrame(cyclesGatherAsyncReturn)+
		cyclesGatherTrapped+
		"const escaped = await make(`seed${3}`);\nconsole.log(`${escaped(7)} ${trapped()}`);\n", true)
	firstLinkEchoRows(
		test,
		program,
		lowerFirstLinkError,
		[][2]string{{"main.a trapped", "Body"}, {"main.a make", "findCycles"}},
	)
	if rows := firstLinkLocalSites(
		program,
	); len(rows) == 2 && !strings.HasPrefix(rows[1].Reason, "async frame capture cycle") {
		test.Errorf("make's stop: got %q, want the async frame capture cycle", rows[1].Reason)
	}
}

// cyclesGatherUntaggedView is cast_untagged_union_test.go's untagged view in a graph program: f casts u to A, and B's
// inner, a Y the finder never relates to A's X, stops viewPairGuard at the cast. Before ends the statement before
// f's return.
func cyclesGatherUntaggedView(before, tail string) string {
	return graphReviewCycle +
		"interface XLeaf { readonly v: number } interface YLeaf { readonly w: string } interface X { readonly x: " +
		"XLeaf } interface Y { readonly y: YLeaf } interface A { readonly a: number; readonly inner: X } " +
		"interface C { readonly c: number } interface B { readonly b: number; readonly inner: Y } " +
		"function f(u: A | B | C): X { const inner = (u as A).inner;" + before + " return inner; } " +
		"console.log(String(f({ a: 1, inner: { x: { v: 4 } } }).x.v) + String(link.next === link)" + tail + ");\n"
}

// viewPairGuard passes over a view made inside a trapped unit, whose stub replaced its cast (#wavembw, wall 9): f's
// Math.random traps f once its cast is lowered, and findCycles met the view, an Echo that abandoned its judgment.
// Mutant (first-link-find-cycles-gather.mutants.md, F): the pass-over dropped, and the Echo comes back here, and the
// live twin's run again meets the view again, a Gap.
func TestFirstLinkViewOfATrappedUnitIsPassedOver(test *testing.T) {
	test.Parallel()
	program, lowerFirstLinkTsError := lowerFirstLinkTs(
		test,
		cyclesGatherUntaggedView(" console.log(String(Math.random()));", ""),
		true,
	)
	firstLinkEchoRows(test, program, lowerFirstLinkTsError, [][2]string{{"main.ts f", "Body"}})
}

// A live view the finder doesn't relate still stops findCycles, beside a unit that traps first, and the run again
// its stop asks passes over it once f traps.
// Mutant (first-link-find-cycles-gather.mutants.md, F): the pass-over dropped, and the run again meets the view
// again, a Gap that abandons findCycles' judgment.
func TestFirstLinkLiveViewIsStillJudged(test *testing.T) {
	test.Parallel()
	program, lowerFirstLinkTsError := lowerFirstLinkTs(
		test,
		cyclesGatherTrapped+cyclesGatherUntaggedView("", " + String(trapped())"),
		true,
	)
	firstLinkEchoRows(
		test,
		program,
		lowerFirstLinkTsError,
		[][2]string{{"main.ts trapped", "Body"}, {"main.ts f", "findCycles"}},
	)
	if rows := firstLinkLocalSites(
		program,
	); len(rows) == 2 && !strings.Contains(rows[1].Reason, "through an arm no test tells (B as A)") {
		test.Errorf("f's stop: got %q, want the view's arm no test tells", rows[1].Reason)
	}
}
