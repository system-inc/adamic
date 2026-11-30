package lower

import (
	"fmt"
	"slices"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// On tsc's first link the count-target matrix is 15,692 targets in 11,886 classes by 3,868 record classes, 45.98M
// pairs, and the checker's relation budget is spent after about 3.4M of them (J-59990qw). Yet a row is read only at a
// function-value call keyed by its target, and only 1,173 of the 15,692 are keyed by any call in the IR (J-ygacvb3).
// So countTypeTargets first walks every function-value call the IR holds, and each target's row follows one of
// three rules (#wavembw, wall 10 head 2):
//  1. A target no call is keyed by gets no row, and nothing is asked for it (countTypeUncalled). Every reader of
//     FunctionTypeTargets indexes it by a call's own key, a CallClosure's FunctionType or a callback node's
//     CallbackType (count_types_reach_source_test.go holds internal/ir, internal/native and internal/lower to that),
//     and a call keyed by a target is one of the calls the walk met, so no reader reads such a target's row. A call a
//     pass after the walk makes keyed by one would read none: checkCountTargetsCalled stops the lowering there.
//  2. A target every call of which the walk bounds gets the closure records reached at those calls, each kept only
//     where the checker holds its type assignable to the target (countTypeReached). A call's reach is ClosureTargets
//     first, and where that's Unknown, the allocation flow graph's (closureValueReach, the form boundValueReach
//     reads), past any ir.Effects to its Result. Only the pairs of the target's class and the reached records'
//     classes are asked, so the row is a subset of the whole row, and it drops only records no call keyed by the
//     target can reach. A pass after the walk could make a call keyed by the target reach more, so
//     checkCountTargetsCalled asks each such call's reach again over the finished program and stops where it grew.
//  3. A target any call of which the walk can't bound keeps its whole row, every record the checker holds assignable,
//     asked as before the cut (countTypeWhole): tsc's 849 such targets make 697 classes, about 2.70M asks.
//
// The walk's calls are every CallClosure, by FunctionType, every callback node the emitter calls its callback through
// by CallbackType (ArrayMap, ArrayVisit, ArrayReduce, ArrayFrom, MapForEach, and ArraySort with a Callback: native's
// callbackCall and closureComparator), and set_timeout's NodeFSFile, whose thunk the timer provider calls the callback
// through by CallbackType (native's timerInvoke). A bound function's invoke and a predicate wrapper's call are
// CallClosures in their wrappers' bodies.
//
// The walk's graph leaves the program's IR as it found it. boundValueReach numbers the program's own allocation sites
// (assignAllocationSites); this graph is built on a copy whose Main and function bodies are numbered copies of the
// program's, as newAccessorReach's is, so no site id is written into the program's IR and resultSitings doesn't
// move. It's built through l.flowGraph like every graph lowering builds, so the functions it takes to never run are
// noted for checkFlowLiveness: the copy shares the program's function indices, its locals and its bodies but for
// their site ids, which no liveness reads, so those are the program's own never-running functions, the set the other
// graphs findCycles builds over the same program note. In a first link, findCycles runs again once its findings are
// trapped, and findCyclesFromStart puts back what each earlier run wrote and drops the site ids earlier runs numbered
// (cycles_rerun.go). Since the walk writes no site id, a run again starts from the program that put back, and its
// walk is made afresh on it, as is the record of the targets it saw no call of.

// countTypeRule is which of the three rules a target's row follows.
type countTypeRule int

const (
	// countTypeUncalled is rule 1: no call is keyed by the target, and it gets no row.
	countTypeUncalled countTypeRule = iota
	// countTypeReached is rule 2: every call keyed by the target is bounded, and its row is the records reached at
	// them that the checker holds assignable.
	countTypeReached
	// countTypeWhole is rule 3: some call keyed by the target isn't bounded, and its row is every record the checker
	// holds assignable.
	countTypeWhole
)

// countTypeCut is what the walk found, by key: the functions the bounded calls keyed by it reach, a set present for
// every key a call is keyed by, and whether a call keyed by it isn't bounded.
type countTypeCut struct {
	reached map[int]map[int]bool
	unknown map[int]bool
}

// rule is the rule key's row follows. A nil cut gives every target its whole row.
func (cut *countTypeCut) rule(key int) countTypeRule {
	if cut == nil || cut.unknown[key] {
		return countTypeWhole
	}
	if _, called := cut.reached[key]; called {
		return countTypeReached
	}
	return countTypeUncalled
}

// countTypeCall is a function-value call the IR keys by a function type: its key, its callee value, a direct call's
// target plus one, and where it lies, the function whose body holds it, or -1 and the statement of Main that does.
type countTypeCall struct {
	key, direct         int
	callee              ir.Expression
	function, statement int
}

// countTypeCalls is every function-value call program holds whose emitted call reads its key's row, as the comment
// heading this file lists them, in Main and then in each function's body.
func countTypeCalls(program *ir.Program) []countTypeCall {
	calls := []countTypeCall{}
	function, statement := -1, -1
	collect := func(node any) bool {
		made := countTypeCall{function: function, statement: statement}
		switch node := node.(type) {
		case ir.CallClosure:
			made.key, made.direct, made.callee = node.FunctionType, node.Direct, node.Closure
		case ir.ArrayMap:
			made.key, made.callee = node.CallbackType, node.Callback
		case ir.ArrayVisit:
			made.key, made.callee = node.CallbackType, node.Callback
		case ir.ArrayReduce:
			made.key, made.callee = node.CallbackType, node.Callback
		case ir.ArrayFrom:
			made.key, made.callee = node.CallbackType, node.Callback
		case ir.MapForEach:
			made.key, made.callee = node.CallbackType, node.Callback
		case ir.ArraySort:
			// A sort with no callback calls its named comparator directly, keyed by nothing.
			if node.Callback == nil {
				return true
			}
			made.key, made.callee = node.CallbackType, node.Callback
		case ir.NodeFSFile:
			if node.Operation != "set_timeout" || len(node.Arguments) == 0 {
				return true
			}
			made.key, made.callee = node.CallbackType, node.Arguments[0]
		default:
			return true
		}
		calls = append(calls, made)
		return true
	}
	for index, held := range program.Main {
		statement = index
		walk(held, collect)
	}
	statement = -1
	for index := range program.Functions {
		function = index
		walk(program.Functions[index].Body, collect)
	}
	return calls
}

// countTypeCallsReached is every function-value call in program with what it reaches, by a graph of its own that
// leaves the program as it found it (the comment heading this file says how and why): ClosureTargets first, and
// where that's Unknown the graph's reach, past any ir.Effects to its Result. visit is handed each call, its reached
// functions and whether they're known.
func (l *lowering) countTypeCallsReached(program *ir.Program, visit func(call countTypeCall, functions []int, known bool)) {
	numbered := *program
	numbered.Functions = append([]ir.Function(nil), program.Functions...)
	assignAllocationSites(&numbered)
	reach := closureValueReach(l.flowGraph(&numbered))
	for _, call := range countTypeCalls(&numbered) {
		bounded := numbered.ClosureTargets(ir.CallClosure{Closure: call.callee, Direct: call.direct})
		functions, known := bounded.Functions, !bounded.Unknown
		if !known {
			callee := call.callee
			for {
				effects, isEffects := callee.(ir.Effects)
				if !isEffects {
					break
				}
				callee = effects.Result
			}
			functions, known = reach(callee)
		}
		visit(call, functions, known)
	}
}

// countTypeReach walks every function-value call in the program and gives what each key's calls reach.
func (l *lowering) countTypeReach() *countTypeCut {
	cut := &countTypeCut{reached: map[int]map[int]bool{}, unknown: map[int]bool{}}
	l.countTypeCallsReached(l.result, func(call countTypeCall, functions []int, known bool) {
		if cut.reached[call.key] == nil {
			cut.reached[call.key] = map[int]bool{}
		}
		if !known {
			cut.unknown[call.key] = true
			return
		}
		for _, function := range functions {
			cut.reached[call.key][function] = true
		}
	})
	return cut
}

// countTypeReachedRow is rule 2's row: the functions of the closure records of the reached functions that kept says
// to keep, in record order.
func (l *lowering) countTypeReachedRow(reached map[int]bool, recordsOf map[int][]int, kept func(record int) bool) []int {
	records := []int{}
	for function := range reached {
		for _, record := range recordsOf[function] {
			if kept(record) {
				records = append(records, record)
			}
		}
	}
	slices.Sort(records)
	row := make([]int, 0, len(records))
	for _, record := range records {
		row = append(row, l.closureRecords[record].function)
	}
	return row
}

// countTypeReachCompare, set by a test or the first link's equality probe, makes countTypeRows ask the whole matrix
// for each target it gives a row, as before the cut, and hand comparison's failed each row the cut made wrong: a rule
// 2 row that isn't a subset of the whole row, a record the whole row holds and rule 2 dropped though a call keyed by
// the target reaches it, or a rule 3 row that isn't the whole row (countTypeReachCompared). It's nil otherwise
// (#wavembw, Performance's ask 1 on wall 10 head 2). Tests that set it aren't parallel, and no parallel test runs
// beside a sequential one.
var countTypeReachCompare atomic.Pointer[countTypeReachComparison]

// countTypeReachComparison is what countTypeReachCompare compares and where its findings go: the rule 2 targets it
// compares, every one when known is 0 and otherwise known of them, spread evenly over their ids in order, every rule
// 3 target whatever known is; failed, handed each wrong row; and its counts, summed over every run while it's set.
type countTypeReachComparison struct {
	known  int
	failed func(string)
	// compared is the rows compared, and filtered the records rule 2 reached and kept out because the checker holds
	// them not assignable, which a row taking every reached record would hold.
	compared, filtered atomic.Int64
}

// countTypeReachCompared asks the whole matrix for each target comparison compares, past what countTypeRows asked,
// and holds each row the cut made to it, as countTypeReachCompare says.
func (l *lowering) countTypeReachCompared(comparison *countTypeReachComparison, ids, targetClassOf, sourceClassOf []int, targetRepresentatives, sourceRepresentatives []*checker.Type, recordsOf map[int][]int, cut *countTypeCut) {
	compared := []int{}
	reached := []int{}
	classOf := map[int]int{}
	for index, id := range ids {
		classOf[id] = targetClassOf[index]
		switch cut.rule(id) {
		case countTypeWhole:
			compared = append(compared, id)
		case countTypeReached:
			reached = append(reached, id)
		}
	}
	slices.Sort(compared)
	slices.Sort(reached)
	if comparison.known > 0 && len(reached) > comparison.known {
		spread := make([]int, 0, comparison.known)
		for index := range comparison.known {
			spread = append(spread, reached[index*len(reached)/comparison.known])
		}
		reached = spread
	}
	compared = append(compared, reached...)
	// whole is each compared class's every answer, asked again past what countTypeRows asked, which the checker's
	// cache answers alike.
	whole := map[int][]bool{}
	for _, id := range compared {
		class := classOf[id]
		if whole[class] != nil {
			continue
		}
		target := targetRepresentatives[class]
		primitive := countTypePrimitive(target)
		answered := make([]bool, len(sourceRepresentatives))
		for sourceClass, source := range sourceRepresentatives {
			if primitive && source.Flags()&checker.TypeFlagsObject != 0 {
				continue
			}
			answered[sourceClass] = probeAssignable(l.checker, source, target)
		}
		whole[class] = answered
	}
	for _, id := range compared {
		comparison.compared.Add(1)
		class := classOf[id]
		wholeRow := []int{}
		for record, held := range l.closureRecords {
			if whole[class][sourceClassOf[record]] {
				wholeRow = append(wholeRow, held.function)
			}
		}
		row := l.result.FunctionTypeTargets[id]
		target := l.checker.TypeToString(targetRepresentatives[class])
		if cut.rule(id) == countTypeWhole {
			if !slices.Equal(row, wholeRow) {
				comparison.failed(fmt.Sprintf("count type reach comparison (#wavembw) in %s: rule 3 target %s (type %d) has row %v, not its whole row %v", l.result.Source, target, id, row, wholeRow))
			}
			continue
		}
		for function := range cut.reached[id] {
			for _, record := range recordsOf[function] {
				if !whole[class][sourceClassOf[record]] {
					comparison.filtered.Add(1)
				}
			}
		}
		for _, function := range row {
			if !slices.Contains(wholeRow, function) {
				comparison.failed(fmt.Sprintf("count type reach comparison (#wavembw) in %s: rule 2 target %s (type %d) holds function %d its whole row %v doesn't", l.result.Source, target, id, function, wholeRow))
			}
		}
		for _, function := range wholeRow {
			if !slices.Contains(row, function) && cut.reached[id][function] {
				comparison.failed(fmt.Sprintf("count type reach comparison (#wavembw) in %s: rule 2 target %s (type %d) dropped function %d, which its whole row holds and a call keyed by it reaches", l.result.Source, target, id, function))
			}
		}
	}
}

// countTypeLateCallWords and countTypeGrownReachWords are checkCountTargetsCalled's stops, each of which names the
// function holding the call after it.
const (
	countTypeLateCallWords   = "a function-value call made after its function type's targets were counted"
	countTypeGrownReachWords = "a function-value call whose reach grew after its function type's targets were counted"
)

// checkCountTargetsCalled holds the finished program to what countTypeTargets' walk found, and fails closed where a
// pass after findCycles changed it (#wavembw):
//   - a function-value call keyed by a count target the walk saw no call of, and so gave no row, would have every
//     reader of its key's row read none, which a guard reads as no target (rule 1);
//   - a call keyed by a target whose row the walk cut to the closures reached at its calls must reach no more than
//     the walk found, or its row may lack a closure it runs (rule 2). So the graph is built once more, over the
//     finished program, as leak-free as the walk's, and each such call's reach is asked again: one now Unknown, or
//     holding a function the walk's reach at that target's calls didn't, stops. The walk's reach, not the row, is
//     what it's held to, since rule 2 keeps out of the row a reached closure the checker holds not assignable, which
//     a call reaching it as it did at the walk is still right to leave out.
//
// It runs last, once nothing more makes IR. Each stop names the function the call is in, or Main's statement.
func (l *lowering) checkCountTargetsCalled() error {
	stop := func(call countTypeCall, words string) error {
		inside := "the program's top level"
		if call.function >= 0 {
			inside = l.result.Functions[call.function].Name
		}
		made := &NotYet{Where: l.stopWhere(stopSite{function: call.function, statement: call.statement}), What: words + ", in " + inside}
		w12NoteStack(made)
		l.w12SiteDetail("checkCountTargetsCalled", stopSite{function: call.function, statement: call.statement})
		return made
	}
	if len(l.uncalledCountTargets) != 0 {
		for _, call := range countTypeCalls(l.result) {
			if l.uncalledCountTargets[call.key] {
				return stop(call, countTypeLateCallWords)
			}
		}
	}
	if len(l.reachedCountTargets) == 0 {
		return nil
	}
	var grown error
	l.countTypeCallsReached(l.result, func(call countTypeCall, functions []int, known bool) {
		reached, cut := l.reachedCountTargets[call.key]
		if grown != nil || !cut {
			return
		}
		if !known || slices.ContainsFunc(functions, func(function int) bool { return !reached[function] }) {
			grown = stop(call, countTypeGrownReachWords)
		}
	})
	return grown
}
