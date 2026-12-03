package lower

import (
	"errors"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
)

// The whole-program passes after the bodies lower judge, and some rewrite, the IR the bodies made. In a
// first-link lowering, a pass's stop traps the unit it lies in, in the IR already made, and the pass goes
// on past it where it safely can (firstLinkPass). The stops lowering holds rather than returns where it
// meets them are recorded the same way, once the bodies are lowered (firstLinkHeldStops), and a stop that
// names the whole program, never a unit, is a row with no unit (firstLinkProgramStop).

// firstLinkMainRange is where a top-level statement's IR lies in the program's Main, as moduleStatements
// lowered it: length statements from start, counted before forwarderValues are put ahead of Main.
type firstLinkMainRange struct {
	start, length int
}

// firstLinkPass is a whole-program pass's stop err, which any lowering but a first-link one returns as it
// always has. A first-link lowering records it as a row with phase name and goes on. A stop that can't be
// placed in a unit, or at a site this pass stopped at before, is a row of kind "Gap", and the rest of the
// pass is skipped. A stop inside a unit trapped already is an Echo, no wall of its own, and the rest of the
// pass is skipped. Otherwise the stop's unit is trapped in the IR already made (firstLinkStubUnit). A pass
// that rewrites the IR never runs twice, since that could apply its rewrite twice, so its work past the
// stop is skipped and named in Program.TrapRewritesSkipped, and every row after it is Suspect. Any other
// pass runs again by run, and its next stop is taken the same way. A nil run is a stop nothing can run
// again. An error that's neither a NotYet nor a Refused is a row of kind "Error" with no unit, and the
// rest of the pass is skipped. A pass that only judges and gives up so, at a Gap, an Echo or an Error,
// leaves every unit past that stop unjudged, so it's named in Program.TrapJudgmentsAbandoned with the
// stop's site and kind, and every row after it is Suspect (#nxb3xh1). Only a context's cancellation or
// deadline is returned.
//
// A judging pass may gather every stop of one run in firstLinkFindings, as checkViewWidenedReads does, so it
// runs once rather than once for each stop (#vkfjcc1). Its stops are taken in the order it met them, each as
// one stop is: the first as it would be alone, and every one after it Suspect, since an earlier one's trap
// stubs code, which only takes reads away, so a run again might no longer meet it. A stop inside a unit an
// earlier one of the same run trapped is passed over, as a run again would never meet it. A Gap, an Echo or
// an Error is that stop's row, named in TrapJudgmentsAbandoned as it is alone, and the stops after it are still
// taken; then the pass never runs again. A gathered run judged past that stop, so there its entry marks the
// pass's rows after it Suspect, not code left unjudged: it warns more than it must, never less. A gathered stop at
// a site the pass recorded in an earlier run is no Gap (#wavembw wall 12 A): met with the same words, it's passed
// over and counted in Program.TrapRepeatsPassedOver, and every row after it is Suspect; met with other words, it's
// recorded as its unit's row. Otherwise the pass runs again only when its findings say a judgment stopped short
// (firstLinkFindings.rerun) and the run recorded a stop it hadn't before.
//
// A first-link lowering hands every whole-program pass here, stopped or not (err nil), so the checker's
// relation budget is read after each of its runs, the first included, and once more before each run again,
// and a pass that finds it spent is abandoned and never runs again (firstLinkBudgetSpent). The held stops
// come here before the budget's baseline is read, so it isn't read for them.
func (lowering *lowering) firstLinkPass(name string, rewrites bool, sourceError error, run func() error) error {
	if !lowering.firstLinkTraps {
		return sourceError
	}
	// spent abandons the pass, its row made here, in firstLinkPass's own body, so the row carries the pass's
	// name as every other row this pass makes does (firstlinkphases reads a phase only where it can).
	spent := func() bool {
		if !lowering.firstLinkBudgetSpent() {
			return false
		}
		row, _ := lowering.firstLinkRow(
			nil,
			errors.New("the checker's relation budget is spent: "+lowering.firstLinkOverflow),
			name,
			nil,
			nil,
		)
		lowering.firstLinkRecord(row, nil)
		lowering.firstLinkRewriteSkip(name, rewrites)
		lowering.firstLinkJudgmentAbandon(name, rewrites, row)
		return true
	}
	seen := map[string]bool{}
	// recorded is, for a gathered pass, each stop it recorded in an earlier run, by its site and its words.
	recorded := map[string]bool{}
	// runError is what the pass's latest run returned, sourceError until it runs again.
	runError := sourceError
	for {
		if spent() {
			return nil
		}
		stops, rerun := []error{runError}, true
		var gathered *firstLinkFindings
		isGathered := errors.As(runError, &gathered)
		if isGathered {
			stops, rerun = gathered.stops, gathered.rerun
		}
		// recordedNew is whether this run of a gathered pass recorded a stop it hadn't before.
		recordedNew := false
		// trapped is each unit this run's stops have trapped.
		trapped := map[*ast.Node]bool{}
		for index, stop := range stops {
			row, stopped := lowering.firstLinkRow(nil, stop, name, nil, nil)
			if !stopped {
				return stop
			}
			row.Suspect = row.Suspect || index > 0
			if row.Kind == "Error" {
				// It names no site to place, and running the pass again could meet it again.
				lowering.firstLinkRecord(row, nil)
				lowering.firstLinkRewriteSkip(name, rewrites)
				lowering.firstLinkJudgmentAbandon(name, rewrites, row)
				rerun = false
				continue
			}
			unit := lowering.firstLinkPassUnit(row.Site)
			if firstLinkWithin(unit, trapped) {
				continue
			}
			words := row.Kind + ": " + row.Reason
			key := row.Site + "\x00" + words
			// A gathered pass that meets a stop again, at a site it recorded in an earlier run with the same words,
			// passes it over (#wavembw wall 12 A, Compiler's ruling): a finding the program's shared types make, a
			// dynamic-shape object in a graph program on tsc, is met wherever its type is, so its unit's trap can't
			// take it away, and taking it as a Gap abandoned the judgment of every unit past it. It's counted, and
			// every row after it is Suspect (firstLinkRepeatPassedOver). The key is the site and the words both: a
			// new finding at a recorded site is recorded, as the unit's own row, its unit trapped already.
			if isGathered && seen[row.Site] && unit != nil {
				if recorded[key] {
					lowering.firstLinkRepeatPassedOver(name, row.Site, words)
					continue
				}
				recorded[key], recordedNew = true, true
				row.Unit = lowering.firstLinkUnitName(unit)
				lowering.firstLinkRecord(row, nil)
				continue
			}
			_, echo := lowering.firstLinkTrappedAt(unit)
			switch {
			case unit == nil || seen[row.Site]:
				row.Kind, row.Reason = "Gap", row.Kind+": "+row.Reason
				lowering.firstLinkRecord(row, nil)
				lowering.firstLinkRewriteSkip(name, rewrites)
				lowering.firstLinkJudgmentAbandon(name, rewrites, row)
				rerun = false
				continue
			case echo:
				row.Unit, row.Echo = lowering.firstLinkUnitName(unit), true
				lowering.firstLinkRecord(row, nil)
				lowering.firstLinkRewriteSkip(name, rewrites)
				lowering.firstLinkJudgmentAbandon(name, rewrites, row)
				rerun = false
				continue
			}
			seen[row.Site] = true
			recorded[key], recordedNew = true, true
			trapped[unit] = true
			row.Unit = lowering.firstLinkUnitName(unit)
			lowering.firstLinkStubUnit(unit, lowering.firstLinkRecord(row, unit))
		}
		// A gathered run that recorded nothing new met only what earlier runs recorded, so a run again would too.
		if isGathered && !recordedNew {
			rerun = false
		}
		if !rerun {
			return nil
		}
		if rewrites || run == nil {
			lowering.firstLinkRewriteSkip(name, rewrites)
			return nil
		}
		if spent() {
			return nil
		}
		runError = run()
	}
}

// firstLinkFindings is every stop one run of a judging pass met, in the order it met them, which the pass
// returns in a first-link lowering in place of its first, so firstLinkPass traps them together and runs it
// once, not once for each (#vkfjcc1). Any other lowering returns the first alone, as it always has.
type firstLinkFindings struct {
	stops []error
	// rerun is whether a judgment in the run stopped at its own first stop, so what it would have met past
	// that is unjudged, and the pass runs again once these are trapped.
	rerun bool
	// found is each stop's text, so a stop a later round of the same run meets again is taken once.
	found map[string]bool
}

// add takes stop, unless the run met it already.
func (findings *firstLinkFindings) add(stop error) {
	text := stop.Error()
	if findings.found[text] {
		return
	}
	if findings.found == nil {
		findings.found = map[string]bool{}
	}
	findings.found[text] = true
	findings.stops = append(findings.stops, stop)
}

// err is the findings as the pass's stop, or nil when the run met none.
func (findings *firstLinkFindings) err() error {
	if len(findings.stops) == 0 {
		return nil
	}
	return findings
}

func (findings *firstLinkFindings) Error() string {
	return errors.Join(findings.stops...).Error()
}

// Unwrap is the stops, so errors.As finds the first NotYet or Refused among them.
func (findings *firstLinkFindings) Unwrap() []error {
	return findings.stops
}

// firstLinkWithin reports whether node lies in one of units, node itself included.
func firstLinkWithin(node *ast.Node, units map[*ast.Node]bool) bool {
	for ancestor := node; ancestor != nil; ancestor = ancestor.Parent {
		if units[ancestor] {
			return true
		}
	}
	return false
}

// firstLinkBudgetBaseline reads, in a first-link lowering, whether the checker's relation budget is spent
// before the first judging pass runs. Spent already, it's the program's and no pass's: it's recorded once as
// the RelationOverflow row with no unit, as lowerCheckedWithCycleTypes records one, and every judging pass
// after it abandons (firstLinkBudgetSpent).
func (lowering *lowering) firstLinkBudgetBaseline() {
	if !lowering.firstLinkTraps {
		return
	}
	lowering.firstLinkBudgetRead = true
	lowering.firstLinkOverflow = lowering.firstLinkOverflowNow()
	if lowering.firstLinkOverflow != "" {
		lowering.firstLinkProgramStop("RelationOverflow", lowering.relationOverflowStop(lowering.firstLinkOverflow))
	}
}

// firstLinkBudgetSpent reads, past the baseline, whether the checker's relation budget is spent, keeping
// RelationOverflow's text in firstLinkOverflow, and firstLinkPass, which asks it, abandons the judging pass
// with no run again when it is. Past the budget every
// relation query overflows, reports TS2859 and dedupes it against every diagnostic before it, so a run goes
// quadratic and may never return, as findCycles' third run on tsc didn't (J-5cj56ea). It's read as a change
// from the baseline, never as a flag set once: the pass during whose run the budget is first seen spent gets
// the Error row naming it, and every pass after it gets the same row, so each is named in
// TrapJudgmentsAbandoned, or TrapRewritesSkipped for one that rewrites, and the first names the wall.
// RelationOverflow ranges over every relation cache, up to some 16M pairs, so firstLinkPass reads it a
// bounded number of times, once after each run and once before each run again, never in a walk over units,
// and once it's seen spent it isn't read again, since a spent budget stays spent.
//
// A read between runs doesn't bound one run that overflows partway: that run goes on, as long as it takes,
// before anything here reads the budget, and would be its own wall.
func (lowering *lowering) firstLinkBudgetSpent() bool {
	if !lowering.firstLinkBudgetRead {
		return false
	}
	if lowering.firstLinkOverflow == "" {
		lowering.firstLinkOverflow = lowering.firstLinkOverflowNow()
	}
	return lowering.firstLinkOverflow != ""
}

// relationOverflowStandIn, set only by tests, stands in for RelationOverflow in firstLinkOverflowNow for every lowering
// the package makes while it's set, so a pin plants a budget spent partway through a whole lowering, which a lowering's
// own firstLinkOverflowCheck, set once the lowering is made, can't (#wavembw). Tests that set it aren't parallel, and
// no parallel test runs beside a sequential one. It's nil outside those tests.
var relationOverflowStandIn atomic.Pointer[func() string]

// firstLinkOverflowNow is RelationOverflow's text for the lowering's checker now, or a test's stand-in's: the
// lowering's own firstLinkOverflowCheck, or relationOverflowStandIn for every lowering. It's the lowering's one read of
// the relation budget, in a first link and in countTypeTargets' asks in any lowering (countTypeBudgetSpent).
func (lowering *lowering) firstLinkOverflowNow() string {
	if lowering.firstLinkOverflowCheck != nil {
		return lowering.firstLinkOverflowCheck()
	}
	if standIn := relationOverflowStandIn.Load(); standIn != nil {
		return (*standIn)()
	}
	return lowering.program.RelationOverflow(lowering.checker)
}

// firstLinkRewriteSkip notes that a pass that rewrites the IR skipped its work past a stop.
func (lowering *lowering) firstLinkRewriteSkip(name string, rewrites bool) {
	if !rewrites {
		return
	}
	lowering.firstLinkRewriteSkipped = true
	lowering.result.TrapRewritesSkipped = append(lowering.result.TrapRewritesSkipped, name)
}

// firstLinkRepeatPassedOver counts a stop a gathered pass met again and passed over (Program.TrapRepeatsPassedOver),
// once for each time, and makes every row after it Suspect.
func (lowering *lowering) firstLinkRepeatPassedOver(name, site, words string) {
	lowering.firstLinkRepeatPassed = true
	for index, repeat := range lowering.result.TrapRepeatsPassedOver {
		if repeat.Pass == name && repeat.Site == site && repeat.Words == words {
			lowering.result.TrapRepeatsPassedOver[index].Count++
			return
		}
	}
	lowering.result.TrapRepeatsPassedOver = append(
		lowering.result.TrapRepeatsPassedOver,
		ir.TrapRepeatPassedOver{Pass: name, Site: site, Words: words, Count: 1},
	)
}

// firstLinkJudgmentAbandon notes that a pass that only judges the IR gave up past row, its stop: a Gap, an
// Echo or an Error, by row's own kind. A rewriting pass's skip is firstLinkRewriteSkip's to note.
func (lowering *lowering) firstLinkJudgmentAbandon(name string, rewrites bool, row ir.Trap) {
	if rewrites {
		return
	}
	why := row.Kind
	if row.Echo {
		why = "Echo"
	}
	lowering.firstLinkJudgmentAbandoned = true
	lowering.result.TrapJudgmentsAbandoned = append(
		lowering.result.TrapJudgmentsAbandoned,
		ir.TrapJudgmentAbandoned{Pass: name, Site: row.Site, Why: why},
	)
}

// firstLinkPassUnit places a whole-program pass's stop, by its Where, in the unit it lies in. A unit
// trapped already is placed too, so its stop is an Echo. A top-level statement whose IR can't be found
// in Main can't be trapped there, so its stop is unplaced.
func (lowering *lowering) firstLinkPassUnit(where string) *ast.Node {
	modules, moduleOrderError := lowering.moduleOrder(lowering.entry)
	if moduleOrderError != nil {
		return nil
	}
	for _, module := range modules {
		unit := lowering.firstLinkPlace(module, where)
		if unit == nil {
			continue
		}
		if _, trapped := lowering.firstLinkTrappedAt(unit); trapped {
			return unit
		}
		if _, _, placed := lowering.firstLinkMainAt(unit); !firstLinkFunctionUnit(unit) && !placed {
			return nil
		}
		return unit
	}
	return nil
}

// firstLinkMainAt is where a top-level statement's IR lies in Main now. Main holds every module's body,
// as MainModules counts them, behind forwarderValues once they're put ahead of it. A Main of any other
// length was reshaped by a pass, as NormalizeAsync moves module bodies into its scheduler entry, so no
// statement is placed in it.
func (lowering *lowering) firstLinkMainAt(unit *ast.Node) (start, length int, placed bool) {
	at, recorded := lowering.firstLinkMain[unit]
	if !recorded || lowering.result.AsyncEntry > 0 {
		return 0, 0, false
	}
	bodies := 0
	for _, module := range lowering.result.MainModules {
		bodies += module.Statements
	}
	shift := len(lowering.result.Main) - bodies
	if shift != 0 && shift != len(lowering.forwarderValues) || at.start+shift+at.length > len(lowering.result.Main) {
		return 0, 0, false
	}
	return at.start + shift, at.length, true
}

// firstLinkStubUnit traps a unit in the IR already made: every function lowered from a declaration inside
// it, the unit itself included, every generic instance among them, has the stub for its body, and a
// top-level statement's own statements in Main become the stub, then empty blocks, so Main keeps its
// length. Then every helper whose owners are all trapped now is stubbed too (firstLinkStubHelpers).
func (lowering *lowering) firstLinkStubUnit(unit *ast.Node, stub ir.Panic) {
	defer lowering.firstLinkStubHelpers()
	lowering.firstLinkStubPlaced(unit, stub)
	if firstLinkFunctionUnit(unit) {
		return
	}
	if start, length, placed := lowering.firstLinkMainAt(unit); placed && length > 0 {
		lowering.result.Main[start] = stub
		for index := start + 1; index < start+length; index++ {
			lowering.result.Main[index] = ir.Block{}
		}
	}
}

// firstLinkStubDeclared stubs the function at index, lowered from declaration, when the declaration lies inside
// unit, unit itself included.
func (lowering *lowering) firstLinkStubDeclared(index int, declaration, unit *ast.Node, stub ir.Panic) {
	for ancestor := declaration; ancestor != nil; ancestor = ancestor.Parent {
		if ancestor == unit {
			lowering.result.Functions[index].Body = []ir.Statement{stub}
			return
		}
	}
}

// holdUnlowerable holds a construct found not lowerable where no error can be returned. The first is
// l.unlowerable, which any lowering but a first-link one returns once every module has lowered. A first-link
// lowering holds every one, in the order met, so each traps its own unit (firstLinkHeldStops): holding the
// first alone left every later one untrapped, its unit lowered as it was, once the first's unit trapped.
func (lowering *lowering) holdUnlowerable(stop error) {
	if lowering.unlowerable == nil {
		lowering.unlowerable = stop
	}
	if lowering.firstLinkTraps {
		lowering.firstLinkUnlowerables = append(lowering.firstLinkUnlowerables, stop)
	}
}

// firstLinkHeldStops records, in a first-link lowering, the stops lowering held rather than returned where
// it met them: every unlowerable construct (holdUnlowerable), and every async payload it couldn't lower.
// Each is placed and trapped as a pass's stop is. An unlowerable construct inside a unit trapped already,
// by its body's own trap or an earlier held stop's, is passed over (firstLinkSkipsAt): its code is the stub,
// where its row was an Echo that abandoned the judgment (createScanner's scanNumber on tsc, #nxb3xh1). One
// that's neither a NotYet nor a Refused stays held, so it's returned as it always is. First, every helper whose
// owners the bodies' and statements' traps left all trapped is stubbed with them (firstLinkStubHelpers),
// before any pass judges its code.
func (lowering *lowering) firstLinkHeldStops() {
	if !lowering.firstLinkTraps {
		return
	}
	lowering.firstLinkStubHelpers()
	if lowering.unlowerable != nil {
		var kept error
		for _, stop := range lowering.firstLinkUnlowerables {
			if lowering.firstLinkSkipsAt(firstLinkStopSite(stop)) {
				continue
			}
			if firstLinkPassError := lowering.firstLinkPass(
				"unlowerable",
				false,
				stop,
				nil,
			); firstLinkPassError != nil && kept == nil {
				kept = firstLinkPassError
			}
		}
		lowering.unlowerable = kept
	}
	var held []error
	for _, failure := range lowering.asyncPayloadFailures {
		if firstLinkPassError := lowering.firstLinkPass(
			"asyncPayloadFailures",
			false,
			failure,
			nil,
		); firstLinkPassError != nil {
			held = append(held, firstLinkPassError)
		}
	}
	lowering.asyncPayloadFailures = held
}

// firstLinkStopSite is the Where of a NotYet or a Refused, or "" for any other error.
func firstLinkStopSite(stop error) string {
	var notYet *NotYet
	var refused *Refused
	switch {
	case errors.As(stop, &notYet):
		return notYet.Where
	case errors.As(stop, &refused):
		return refused.Where
	}
	return ""
}

// firstLinkProgramStop records, in a first-link lowering, a stop that names the whole program, never a
// unit, as a row with phase and no unit, and reports whether it did, so the caller goes on. Any other
// lowering, or an error that's neither a NotYet nor a Refused, is returned by the caller as it always is.
func (lowering *lowering) firstLinkProgramStop(phase string, stop error) bool {
	if !lowering.firstLinkTraps {
		return false
	}
	row, stopped := lowering.firstLinkRow(nil, stop, phase, nil, nil)
	if !stopped {
		return false
	}
	lowering.firstLinkRecord(row, nil)
	// lowerWithElementKey hands its rows over as it returns, which may be before this stop.
	lowering.result.Traps = lowering.traps
	return true
}

// firstLinkSuspectEvery marks every row recorded so far Suspect, and every row after it (firstLinkSuspect),
// for a stop that may have changed what lowering read anywhere in the program, before its row as well as
// after: a relation the checker gave up on (RelationOverflow).
func (lowering *lowering) firstLinkSuspectEvery() {
	lowering.firstLinkSuspect = true
	for index := range lowering.traps {
		lowering.traps[index].Suspect = true
	}
	lowering.result.Traps = lowering.traps
}
