package lower

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/system-inc/adamic/internal/ir"
)

// A probe, never for main (#wavembw, wall 10 head 2's measure): with ADAMIC_W10_MEASURE=1, countTypeTargets prints,
// before its asks, how small its matrix would be if each target's row were built only from the closures the
// allocation flow graph proves can reach a function-value call keyed by that target.

// countTypeMeasureRuns numbers each countTypeTargets the probe measured, since a first link may run it more than once.
var countTypeMeasureRuns atomic.Int64

// countTypeMeasureCall is one function-value call keyed by a function type: the key, and the callee value.
type countTypeMeasureCall struct {
	key    int
	direct int
	callee ir.Expression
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
	collect := func(node any) bool {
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
		return true
	}
	walk(l.result.Main, collect)
	for _, function := range l.result.Functions {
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
	for _, call := range calls {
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
