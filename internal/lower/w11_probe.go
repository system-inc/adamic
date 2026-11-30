package lower

// A probe, never for main (#wavembw, wall 11): with ADAMIC_W11=1, findCycles prints a W11 line after each stage,
// whether the checker's relation budget is spent, the stage's seconds and the assignable relation's size, and the
// first assignability ask lowering makes whose pair the checker caches as overflowed prints its two types and the
// Go stack that asked.

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// w11On is whether the probe runs, read once.
var w11On = os.Getenv("ADAMIC_W11") == "1"

// w11Fired is whether the first overflowed ask has been printed.
var w11Fired atomic.Bool

// w11Asks counts the asks lowering made through probeAssignable.
var w11Asks atomic.Int64

// w11Last is when the last checkpoint printed.
var w11Last atomic.Int64

// probeAssignable is typeChecker.IsTypeAssignableTo, which, while the probe runs, prints the first ask whose pair the
// checker caches marked as overflowed.
func probeAssignable(typeChecker *checker.Checker, source, target *checker.Type) bool {
	if !w11On {
		return typeChecker.IsTypeAssignableTo(source, target)
	}
	before := w11Pairs(typeChecker)
	assignable := typeChecker.IsTypeAssignableTo(source, target)
	w11Attribute(before, w11Pairs(typeChecker))
	asks := w11Asks.Add(1)
	if assignable || w11Fired.Load() {
		return assignable
	}
	if overflowed, unreadable := countTypeOverflowMark(typeChecker, source, target); unreadable == "" && overflowed && w11Fired.CompareAndSwap(false, true) {
		stack := make([]byte, 1<<16)
		stack = stack[:runtime.Stack(stack, false)]
		lines := strings.Split(string(stack), "\n")
		if len(lines) > 61 {
			lines = lines[:61]
		}
		fmt.Fprintf(os.Stderr, "W11 FIRST ask %d source %q target %q\n", asks, w11Cut(typeChecker.TypeToString(source)), w11Cut(typeChecker.TypeToString(target)))
		for _, line := range lines {
			fmt.Fprintln(os.Stderr, "W11 STACK "+line)
		}
	}
	return assignable
}

// w11Checkpoint prints the W11 line for the stage just done.
func (l *lowering) w11Checkpoint(stage string) {
	if !w11On {
		return
	}
	now := time.Now().UnixNano()
	last := w11Last.Swap(now)
	seconds := 0.0
	if last != 0 {
		seconds = float64(now-last) / 1e9
	}
	spent := l.firstLinkOverflowNow()
	pairs := w11Pairs(l.checker)
	fmt.Fprintf(os.Stderr, "W11 %s spent=%t seconds=%.3f pairs=%d asks=%d overflow=%q\n", stage, spent != "", seconds, pairs, w11Asks.Load(), w11Cut(spent))
	fmt.Fprintf(os.Stderr, "W11 %s road asked=%d related asks=%d dropped=%d cut pairs=%d refused=%d missed=%d planted=%d caught=%d\n", stage, w11ShapeAsks.Load(), w11RelatedAsks.Load(), w11Dropped.Load(), w11CutPairs.Load(), w11CutRefused.Load(), w11CutMissed.Load(), w11CutPlanted.Load(), w11CutCaught.Load())
	fmt.Fprintf(os.Stderr, "W11 CALLERS %s %s\n", stage, w11CallerCounts())
	w11PrintAsks(stage, pairs)
	w11ClassCompareLock.Lock()
	fmt.Fprintf(os.Stderr, "W11 CLASSCMP %s pairs=%d differ=%d\n", stage, w11ClassComparePairs, w11ClassCompareDiffer)
	w11ClassCompareLock.Unlock()
	// The checkpoint's own read isn't the next stage's.
	w11Last.Store(time.Now().UnixNano())
}

// w11Cut is text cut to 200 bytes.
func w11Cut(text string) string {
	if len(text) > 200 {
		return text[:200] + "..."
	}
	return text
}

// The cut check (wall 11, deriveRelated's prefilter): with ADAMIC_W11_CUT=1, deriveRelated asks the checker of every
// pair beside mayShareAllocation and answers by the checker alone, and these count the pairs, the ones
// mayShareAllocation refuses, and the ones it refuses that the checker relates either way, which must be none. The
// first two related pairs are planted: their prefilter answer forced to no, so the check must count both as caught.
var (
	w11CutOn                                 = os.Getenv("ADAMIC_W11_CUT") == "1"
	w11CutPairs, w11CutRefused, w11CutMissed atomic.Int64
	w11CutPlanted, w11CutCaught              atomic.Int64
	w11Dropped, w11ShapeAsks, w11RelatedAsks atomic.Int64
)

// w11CutCheck counts one pair deriveRelated asked, and gives the checker's answer, which relates it.
func w11CutCheck(typeChecker *checker.Checker, one, other *checker.Type, maybe, related bool) bool {
	w11CutPairs.Add(1)
	planted := false
	if maybe && related && w11CutPlanted.Load() < 2 {
		if count := w11CutPlanted.Add(1); count <= 2 {
			maybe, planted = false, true
			fmt.Fprintf(os.Stderr, "W11CUT PLANTED %d one %q other %q\n", count, w11Cut(typeChecker.TypeToString(one)), w11Cut(typeChecker.TypeToString(other)))
		}
	}
	if !maybe {
		w11CutRefused.Add(1)
		if related {
			if planted {
				w11CutCaught.Add(1)
			} else if missed := w11CutMissed.Add(1); missed <= 20 {
				fmt.Fprintf(os.Stderr, "W11CUT MISSED %d one %q other %q\n", missed, w11Cut(typeChecker.TypeToString(one)), w11Cut(typeChecker.TypeToString(other)))
			}
		}
	}
	return related
}

// w11ShapeAsk counts one ask of reachLinks' shapes road, and is always true.
func w11ShapeAsk() bool {
	w11ShapeAsks.Add(1)
	return true
}

// w11Callers is, by the caller of related (or of deriveRelated, when it's called direct), how many asks
// deriveRelated made past its early steps and how many of them the prefilter dropped. w11CallerOf caches a call
// stack's caller name by its return addresses, so a stack is symbolized once.
var (
	w11CallersLock sync.Mutex
	w11Callers     = map[string]*[2]int64{}
	w11CallerOf    = map[[8]uintptr]string{}
)

// w11RelatedAsk counts one deriveRelated ask past its early steps, and whether the prefilter dropped it, by caller.
func w11RelatedAsk(maybe bool) {
	w11RelatedAsks.Add(1)
	if !maybe {
		w11Dropped.Add(1)
	}
	if !w11On {
		return
	}
	var stack [8]uintptr
	// Skip runtime.Callers and w11RelatedAsk itself: stack[0] is deriveRelated.
	runtime.Callers(2, stack[:])
	w11CallersLock.Lock()
	defer w11CallersLock.Unlock()
	name, known := w11CallerOf[stack]
	if !known {
		name = w11CallerName(stack[:])
		w11CallerOf[stack] = name
	}
	counts := w11Callers[name]
	if counts == nil {
		counts = &[2]int64{}
		w11Callers[name] = counts
	}
	counts[0]++
	if !maybe {
		counts[1]++
	}
}

// w11CallerName is the function past deriveRelated, related and any method value wrapper on a stack.
func w11CallerName(stack []uintptr) string {
	frames := runtime.CallersFrames(stack)
	direct := true
	for {
		frame, more := frames.Next()
		name := frame.Function[strings.LastIndex(frame.Function, "/")+1:]
		switch {
		case strings.HasSuffix(name, ".deriveRelated"), strings.HasSuffix(name, "-fm"), name == "":
		case strings.HasSuffix(name, ".related"):
			direct = false
		default:
			// Short, so the CALLERS line fits the job script's 600-byte cut.
			name = strings.TrimPrefix(strings.TrimPrefix(name, "lower."), "(*cycleFinder).")
			if direct {
				return name + "(direct)"
			}
			return name
		}
		if !more {
			return "unknown"
		}
	}
}

// w11CallerCounts is every caller's asks and drops, the most asks first.
func w11CallerCounts() string {
	w11CallersLock.Lock()
	defer w11CallersLock.Unlock()
	names := make([]string, 0, len(w11Callers))
	for name := range w11Callers {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return w11Callers[names[i]][0] > w11Callers[names[j]][0] })
	parts := make([]string, len(names))
	for index, name := range names {
		parts[index] = fmt.Sprintf("%s=%d/%d", name, w11Callers[name][0], w11Callers[name][1])
	}
	return strings.Join(parts, " ")
}

// w11Pairs is the size of the checker's assignable relation's results, or -1 where it can't be read. The two fields
// are found by name once (w11RelationField, w11ResultsField) and read by index after, since it's asked twice per ask.
func w11Pairs(typeChecker *checker.Checker) int {
	w11FieldsOnce.Do(func() {
		if field, found := reflect.TypeOf(typeChecker).Elem().FieldByName("assignableRelation"); found && field.Type.Kind() == reflect.Pointer && field.Type.Elem().Kind() == reflect.Struct {
			if results, found := field.Type.Elem().FieldByName("results"); found && results.Type.Kind() == reflect.Map {
				w11RelationField, w11ResultsField = field.Index, results.Index
			}
		}
	})
	if w11RelationField == nil {
		return -1
	}
	relation := reflect.ValueOf(typeChecker).Elem().FieldByIndex(w11RelationField)
	if relation.IsNil() {
		return -1
	}
	return relation.Elem().FieldByIndex(w11ResultsField).Len()
}

var (
	w11FieldsOnce                     sync.Once
	w11RelationField, w11ResultsField []int
)

// w11AskKey is an ask's attribution: the nearest function in internal/lower past probeAssignable, and its caller.
type w11AskKey struct {
	function, caller string
}

// w11AskCount is one attribution's asks and the pairs they added to the assignable relation since the last
// checkpoint.
type w11AskCount struct {
	asks, pairs int64
}

// w11AskTable is every attribution's counts since the last checkpoint, w11AskOf an ask's attribution by its stack's
// first 8 return addresses, so a stack is symbolized once, and w11AskPairs the pairs every attributed ask added.
var (
	w11AskLock  sync.Mutex
	w11AskTable = map[w11AskKey]*w11AskCount{}
	w11AskOf    = map[[8]uintptr]w11AskKey{}
	w11AskPairs int64
)

// w11Attribute adds one ask and the pairs it added to the attribution of the stack that asked.
func w11Attribute(before, after int) {
	var stack [8]uintptr
	// Skip runtime.Callers, w11Attribute and probeAssignable: stack[0] is probeAssignable's caller.
	runtime.Callers(3, stack[:])
	w11AskLock.Lock()
	defer w11AskLock.Unlock()
	key, known := w11AskOf[stack]
	if !known {
		key = w11AskKeyOf(stack[:])
		w11AskOf[stack] = key
	}
	count := w11AskTable[key]
	if count == nil {
		count = &w11AskCount{}
		w11AskTable[key] = count
	}
	count.asks++
	if before >= 0 && after >= 0 {
		count.pairs += int64(after - before)
		w11AskPairs += int64(after - before)
	}
}

// w11AskKeyOf is the nearest frame in internal/lower that isn't probeAssignable or a method value wrapper, and the
// next frame past it that isn't a wrapper either.
func w11AskKeyOf(stack []uintptr) w11AskKey {
	frames := runtime.CallersFrames(stack)
	key := w11AskKey{function: "unknown", caller: "unknown"}
	found := false
	for {
		frame, more := frames.Next()
		name := frame.Function[strings.LastIndex(frame.Function, "/")+1:]
		thin := name == "" || strings.HasSuffix(name, "-fm") || strings.HasSuffix(name, ".probeAssignable")
		if !thin {
			short := strings.TrimPrefix(strings.TrimPrefix(name, "lower."), "(*cycleFinder).")
			switch {
			case !found && strings.HasPrefix(name, "lower."):
				key.function, found = short, true
			case found:
				key.caller = short
				return key
			}
		}
		if !more {
			return key
		}
	}
}

// w11PrintAsks prints the 30 attributions that added the most pairs since the last checkpoint, and the totals beside
// the relation's own growth, then resets the table.
func w11PrintAsks(stage string, pairs int) {
	w11AskLock.Lock()
	defer w11AskLock.Unlock()
	keys := make([]w11AskKey, 0, len(w11AskTable))
	asks := int64(0)
	for key, count := range w11AskTable {
		keys = append(keys, key)
		asks += count.asks
	}
	sort.Slice(keys, func(i, j int) bool {
		if w11AskTable[keys[i]].pairs != w11AskTable[keys[j]].pairs {
			return w11AskTable[keys[i]].pairs > w11AskTable[keys[j]].pairs
		}
		return w11AskTable[keys[i]].asks > w11AskTable[keys[j]].asks
	})
	grown := int64(-1)
	if pairs >= 0 && w11AskStagePairs >= 0 {
		grown = int64(pairs - w11AskStagePairs)
	}
	fmt.Fprintf(os.Stderr, "W11 ASKS %s total asks=%d attributed pairs=%d relation grew=%d callers=%d\n", stage, asks, w11AskPairs, grown, len(keys))
	for index, key := range keys {
		if index == 30 {
			break
		}
		fmt.Fprintf(os.Stderr, "W11 ASKS %s %s <- %s asks=%d pairs=%d\n", stage, key.function, key.caller, w11AskTable[key].asks, w11AskTable[key].pairs)
	}
	w11AskTable = map[w11AskKey]*w11AskCount{}
	w11AskPairs = 0
	w11AskStagePairs = pairs
}

// w11AskStagePairs is the relation's size at the last checkpoint, -1 before the first.
var w11AskStagePairs = -1

// The class comparison (wall 11 head 3): with ADAMIC_W11_COMPARE=1, closureLinksTo asks every closure type against
// proven directly beside its class answers, as closureLinksCompare does in tests, and counts the pairs and the ones
// that differ, printing the first 20, where the tests panic. The direct asks aren't probeAssignable's, so the
// attribution counts the head's own asks, and the relation's growth past them is the comparison's.
var (
	w11CompareOn                                = os.Getenv("ADAMIC_W11_COMPARE") == "1"
	w11ClassCompareLock                         sync.Mutex
	w11ClassComparePairs, w11ClassCompareDiffer int64
)

// w11ClassCompared counts one compared pair, whose answer asked alone was own and through its classes shared.
func w11ClassCompared(typeChecker *checker.Checker, closureType, proven *checker.Type, own, shared bool) {
	w11ClassCompareLock.Lock()
	defer w11ClassCompareLock.Unlock()
	w11ClassComparePairs++
	if own == shared {
		return
	}
	w11ClassCompareDiffer++
	if w11ClassCompareDiffer <= 20 {
		fmt.Fprintf(os.Stderr, "W11 CLASSCMP DIFFER %d closure %q proven %q alone=%t classes=%t\n", w11ClassCompareDiffer, w11Cut(typeChecker.TypeToString(closureType)), w11Cut(typeChecker.TypeToString(proven)), own, shared)
	}
}
