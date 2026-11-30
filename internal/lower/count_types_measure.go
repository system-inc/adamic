package lower

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// A probe, never for main (#wavembw, wall 10 head 2's measure): with ADAMIC_W10_MEASURE=1, countTypeTargets prints,
// before its asks, how small its matrix would be if each target's row were built only from the closures the
// allocation flow graph proves can reach a function-value call keyed by that target.

// countTypeMeasureRuns numbers each countTypeTargets the probe measured, since a first link may run it more than once.
var countTypeMeasureRuns atomic.Int64

// countTypeMeasureCall is one function-value call keyed by a function type: the key, the callee value, the IR node
// and the function it's in (-1 for Main), and, once measured, whether its reach is known and the functions it holds.
type countTypeMeasureCall struct {
	key       int
	direct    int
	callee    ir.Expression
	node      any
	inside    int
	known     bool
	functions []int
}

func (l *lowering) countTypeMeasure(ids []int, targetClassOf []int, targetClasses int, sourceClassOf []int, sourceClasses int) {
	run := countTypeMeasureRuns.Add(1)
	report := func(format string, arguments ...any) {
		fmt.Fprintf(os.Stderr, "W10M run %d "+format+"\n", append([]any{run}, arguments...)...)
	}
	graphStart := time.Now()
	reach := l.boundValueReach()
	graphSeconds := time.Since(graphStart).Seconds()

	walkStart := time.Now()
	calls := []countTypeMeasureCall{}
	inside := -1
	collect := func(node any) bool {
		made := len(calls)
		switch node := node.(type) {
		case ir.CallClosure:
			calls = append(calls, countTypeMeasureCall{key: node.FunctionType, direct: node.Direct, callee: node.Closure})
		case ir.ArrayMap:
			calls = append(calls, countTypeMeasureCall{key: node.CallbackType, callee: node.Callback})
		case ir.ArrayVisit:
			calls = append(calls, countTypeMeasureCall{key: node.CallbackType, callee: node.Callback})
		case ir.ArrayReduce:
			calls = append(calls, countTypeMeasureCall{key: node.CallbackType, callee: node.Callback})
		case ir.ArrayFrom:
			calls = append(calls, countTypeMeasureCall{key: node.CallbackType, callee: node.Callback})
		case ir.MapForEach:
			calls = append(calls, countTypeMeasureCall{key: node.CallbackType, callee: node.Callback})
		case ir.ArraySort:
			// A sort with no callback calls its named comparator directly, keyed by nothing.
			if node.Callback != nil {
				calls = append(calls, countTypeMeasureCall{key: node.CallbackType, callee: node.Callback})
			}
		case ir.NodeFSFile:
			// The timer provider calls a timeout's callback through a thunk keyed by its type (native's timerInvoke).
			if node.Operation == "set_timeout" && len(node.Arguments) > 0 {
				calls = append(calls, countTypeMeasureCall{key: node.CallbackType, callee: node.Arguments[0]})
			}
		}
		if len(calls) > made {
			calls[made].node, calls[made].inside = node, inside
		}
		return true
	}
	walk(l.result.Main, collect)
	for index, function := range l.result.Functions {
		inside = index
		walk(function.Body, collect)
	}

	parameters := map[int]bool{}
	for _, function := range l.result.Functions {
		for _, parameter := range function.Parameters {
			parameters[parameter] = true
		}
	}
	// classesOfFunction is each closure record's function's source classes.
	classesOfFunction := map[int][]int{}
	for index, record := range l.closureRecords {
		if !slices.Contains(classesOfFunction[record.function], sourceClassOf[index]) {
			classesOfFunction[record.function] = append(classesOfFunction[record.function], sourceClassOf[index])
		}
	}

	keyed := map[int]bool{}
	unknownKeys := map[int]bool{}
	reachedClasses := map[int]map[int]bool{}
	unknownKinds := map[string]int{}
	callsKnownByClosureTargets, callsKnownByReach, callsUnknown, callsOutsideKeys := 0, 0, 0, 0
	isKey := map[int]bool{}
	for _, id := range ids {
		isKey[id] = true
	}
	for index, call := range calls {
		if !isKey[call.key] {
			callsOutsideKeys++
		}
		keyed[call.key] = true
		callee := call.callee
		for {
			effects, ok := callee.(ir.Effects)
			if !ok {
				break
			}
			callee = effects.Result
		}
		bounded := l.result.ClosureTargets(ir.CallClosure{Closure: callee, Direct: call.direct, FunctionType: call.key})
		functions, known := bounded.Functions, !bounded.Unknown
		if known {
			callsKnownByClosureTargets++
		} else if functions, known = reach(callee); known {
			callsKnownByReach++
		}
		calls[index].known, calls[index].functions = known, functions
		if !known {
			callsUnknown++
			unknownKeys[call.key] = true
			unknownKinds[countTypeMeasureKind(l.result, parameters, callee)]++
			continue
		}
		if reachedClasses[call.key] == nil {
			reachedClasses[call.key] = map[int]bool{}
		}
		for _, function := range functions {
			for _, class := range classesOfFunction[function] {
				reachedClasses[call.key][class] = true
			}
		}
	}
	walkSeconds := time.Since(walkStart).Seconds()

	keysCalled, keysUncalled, keysKnown, keysUnknown := 0, 0, 0, 0
	unknownClass := make([]bool, targetClasses)
	classReached := make([]map[int]bool, targetClasses)
	for index, id := range ids {
		class := targetClassOf[index]
		if keyed[id] {
			keysCalled++
		} else {
			keysUncalled++
		}
		if unknownKeys[id] {
			keysUnknown++
			unknownClass[class] = true
			continue
		}
		keysKnown++
		if classReached[class] == nil {
			classReached[class] = map[int]bool{}
		}
		maps.Copy(classReached[class], reachedClasses[id])
	}
	unknownClasses, knownAsks := 0, 0
	for class := range targetClasses {
		if unknownClass[class] {
			unknownClasses++
			continue
		}
		knownAsks += len(classReached[class])
	}

	report("keys %d target classes %d source classes %d records %d matrix %d", len(ids), targetClasses, sourceClasses, len(l.closureRecords), targetClasses*sourceClasses)
	report("calls %d known by ClosureTargets %d known by reach %d unknown %d keyed outside the count targets %d", len(calls), callsKnownByClosureTargets, callsKnownByReach, callsUnknown, callsOutsideKeys)
	report("keys called %d uncalled %d", keysCalled, keysUncalled)
	report("keys known %d (of them uncalled %d) unknown %d", keysKnown, keysUncalled, keysUnknown)
	report("target classes unknown %d known %d", unknownClasses, targetClasses-unknownClasses)
	report("projected asks %d = unknown classes %d x source classes %d + known classes' reached record classes %d", unknownClasses*sourceClasses+knownAsks, unknownClasses, sourceClasses, knownAsks)
	kinds := slices.SortedFunc(maps.Keys(unknownKinds), func(left, right string) int {
		return cmp.Or(cmp.Compare(unknownKinds[right], unknownKinds[left]), strings.Compare(left, right))
	})
	for rank, kind := range kinds[:min(15, len(kinds))] {
		report("unknown callee %d %s %d", rank+1, kind, unknownKinds[kind])
	}
	report("seconds graph %.3f walk %.3f", graphSeconds, walkSeconds)
	l.countTypeMeasureRowless(report, calls, isKey)
}

// countTypeMeasureKind names what an unknown call's callee value is, by its IR node, a read by what it reads.
func countTypeMeasureKind(program *ir.Program, parameters map[int]bool, callee ir.Expression) string {
	read, isRead := callee.(ir.Read)
	if !isRead {
		return strings.TrimPrefix(fmt.Sprintf("%T", callee), "ir.")
	}
	local := program.Locals[read.Local]
	switch {
	case parameters[read.Local]:
		return "Read of a parameter"
	case local.Global:
		return "Read of a global"
	case local.Captured:
		return "Read of a captured local"
	}
	return "Read of another local"
}

// countTypeMeasureOn is whether the probe measures, read once.
var countTypeMeasureOn = os.Getenv("ADAMIC_W10_MEASURE") == "1"

// countTypeMeasureTypes is every type concrete gave while the probe measures, by checker id, so a call's key, which
// is an id, can be named and asked about again.
var countTypeMeasureTypes sync.Map

// countTypeMeasureNote holds a type concrete gave, while the probe measures.
func countTypeMeasureNote(proven *checker.Type) {
	if countTypeMeasureOn && proven != nil {
		countTypeMeasureTypes.Store(int(proven.Id()), proven)
	}
}

// countTypeMeasureReaders is, for a call, each lowering reader of FunctionTypeTargets that reads its key's row:
// checkBoundArguments a bound invoke in a bound_function wrapper, checkCheckedPredicateParameters a call in a
// checked_predicate_parameter wrapper, checkClosureSpreadLayouts a function-value call with a spread that isn't
// direct, and nodeFSDirectoryClosureABI any function-value call ClosureTargets leaves Unknown.
func (l *lowering) countTypeMeasureReaders(call countTypeMeasureCall) []string {
	closure, isClosure := call.node.(ir.CallClosure)
	if !isClosure {
		return nil
	}
	role := ""
	if call.inside >= 0 {
		role = l.result.Functions[call.inside].Source.Role
	}
	readers := []string{}
	if closure.Bound && role == "bound_function" {
		readers = append(readers, "checkBoundArguments")
	}
	if role == "checked_predicate_parameter" {
		readers = append(readers, "checkCheckedPredicateParameters")
	}
	if closure.Direct == 0 && slices.Contains(closure.Spread, true) {
		readers = append(readers, "checkClosureSpreadLayouts")
	}
	if l.result.ClosureTargets(closure).Unknown {
		readers = append(readers, "nodeFSDirectoryClosureABI")
	}
	return readers
}

// countTypeMeasureRowless measures the calls keyed by a type that isn't a count target, whose key has no row.
func (l *lowering) countTypeMeasureRowless(report func(string, ...any), calls []countTypeMeasureCall, isKey map[int]bool) {
	held, empty, unknown := 0, 0, 0
	byKey := map[int][]countTypeMeasureCall{}
	readerCalls := map[string]int{}
	for _, call := range calls {
		if isKey[call.key] {
			continue
		}
		byKey[call.key] = append(byKey[call.key], call)
		switch {
		case !call.known:
			unknown++
		case len(call.functions) == 0:
			empty++
		default:
			held++
		}
		for _, reader := range l.countTypeMeasureReaders(call) {
			readerCalls[reader]++
		}
	}
	report("rowless calls %d known holding a closure %d known empty %d unknown %d", held+empty+unknown, held, empty, unknown)
	for _, reader := range slices.Sorted(maps.Keys(readerCalls)) {
		report("rowless calls read by %s %d", reader, readerCalls[reader])
	}
	// Each rowless key, by what it is once asked again as a count target is made.
	matchConcrete, matchNonNullable, neither, uncaptured := 0, 0, 0, 0
	keyTypes := map[int]*checker.Type{}
	for key := range byKey {
		stored, captured := countTypeMeasureTypes.Load(key)
		if !captured {
			uncaptured++
			continue
		}
		proven := stored.(*checker.Type)
		keyTypes[key] = proven
		switch {
		case isKey[int(l.concrete(proven).Id())]:
			matchConcrete++
		case isKey[int(l.concrete(l.checker.GetNonNullableType(proven)).Id())]:
			matchNonNullable++
		default:
			neither++
		}
	}
	report("rowless keys %d a count target after concrete %d after GetNonNullableType then concrete %d neither %d type not captured %d", len(byKey), matchConcrete, matchNonNullable, neither, uncaptured)
	spreadSites := map[int][]string{}
	for _, site := range l.closureSpreadSites {
		if isKey[site.call.FunctionType] || site.call.Direct > 0 {
			continue
		}
		where := "(no node)"
		if len(site.nodes) > 0 {
			where = l.program.Where(site.nodes[0])
		}
		spreadSites[site.call.FunctionType] = append(spreadSites[site.call.FunctionType], where)
	}
	spreadCount := 0
	for _, wheres := range spreadSites {
		spreadCount += len(wheres)
	}
	report("rowless closureSpreadSites %d over keys %d", spreadCount, len(spreadSites))
	keys := slices.SortedFunc(maps.Keys(byKey), func(left, right int) int {
		return cmp.Or(cmp.Compare(len(byKey[right]), len(byKey[left])), cmp.Compare(left, right))
	})
	for rank, key := range keys[:min(10, len(keys))] {
		named := "(type not captured)"
		match := "uncaptured"
		if proven, captured := keyTypes[key]; captured {
			named = l.checker.TypeToString(proven)
			switch {
			case isKey[int(l.concrete(proven).Id())]:
				match = "target after concrete"
			case isKey[int(l.concrete(l.checker.GetNonNullableType(proven)).Id())]:
				match = "target after GetNonNullableType"
			default:
				match = "no target"
			}
		}
		kinds := map[string]int{}
		readers := map[string]int{}
		reach := map[string]int{}
		inside := map[string]int{}
		for _, call := range byKey[key] {
			kinds[strings.TrimPrefix(fmt.Sprintf("%T", call.node), "ir.")]++
			for _, reader := range l.countTypeMeasureReaders(call) {
				readers[reader]++
			}
			switch {
			case !call.known:
				reach["unknown"]++
			case len(call.functions) == 0:
				reach["empty"]++
			default:
				reach["holding"]++
			}
			where := "Main"
			if call.inside >= 0 {
				source := l.result.Functions[call.inside].Source
				where = source.Module + ":" + strings.Join(source.Declaration, ".")
				if source.Role != "" {
					where += " (" + source.Role + ")"
				}
			}
			inside[where]++
		}
		first := slices.SortedFunc(maps.Keys(inside), func(left, right string) int {
			return cmp.Or(cmp.Compare(inside[right], inside[left]), strings.Compare(left, right))
		})
		spreadWhere := ""
		if wheres := spreadSites[key]; len(wheres) > 0 {
			spreadWhere = " spread at " + wheres[0]
		}
		report("rowless key %d id %d calls %d %s type %q kinds %s reach %s readers %s inside %s (of %d places)%s", rank+1, key, len(byKey[key]), match, countTypeMeasureCut(named, 160), countTypeMeasureCounts(kinds), countTypeMeasureCounts(reach), countTypeMeasureCounts(readers), first[0], len(first), spreadWhere)
	}
}

// countTypeMeasureCounts writes counts as name=count, by name.
func countTypeMeasureCounts(counts map[string]int) string {
	if len(counts) == 0 {
		return "none"
	}
	parts := []string{}
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		parts = append(parts, name+"="+strconv.Itoa(counts[name]))
	}
	return strings.Join(parts, ",")
}

// countTypeMeasureCut is text cut to at most limit bytes.
func countTypeMeasureCut(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "..."
}
