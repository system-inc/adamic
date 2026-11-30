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
	assignable := typeChecker.IsTypeAssignableTo(source, target)
	if !w11On {
		return assignable
	}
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
	pairs := -1
	if relation := reflect.ValueOf(l.checker).Elem().FieldByName("assignableRelation"); relation.IsValid() && relation.Kind() == reflect.Pointer && !relation.IsNil() {
		if results := relation.Elem().FieldByName("results"); results.IsValid() && results.Kind() == reflect.Map {
			pairs = results.Len()
		}
	}
	fmt.Fprintf(os.Stderr, "W11 %s spent=%t seconds=%.3f pairs=%d asks=%d overflow=%q\n", stage, spent != "", seconds, pairs, w11Asks.Load(), w11Cut(spent))
	fmt.Fprintf(os.Stderr, "W11 %s road asked=%d related asks=%d dropped=%d cut pairs=%d refused=%d missed=%d planted=%d caught=%d\n", stage, w11ShapeAsks.Load(), w11RelatedAsks.Load(), w11Dropped.Load(), w11CutPairs.Load(), w11CutRefused.Load(), w11CutMissed.Load(), w11CutPlanted.Load(), w11CutCaught.Load())
	fmt.Fprintf(os.Stderr, "W11 CALLERS %s %s\n", stage, w11CallerCounts())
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
