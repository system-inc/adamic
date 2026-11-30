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
	"strings"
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
	fmt.Fprintf(os.Stderr, "W11 %s road dropped=%d asked=%d cut pairs=%d refused=%d missed=%d planted=%d caught=%d\n", stage, w11Dropped.Load(), w11ShapeAsks.Load(), w11CutPairs.Load(), w11CutRefused.Load(), w11CutMissed.Load(), w11CutPlanted.Load(), w11CutCaught.Load())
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

// The cut check (wall 11, head 3's premise): with ADAMIC_W11_CUT=1, reachLinks' shapes road asks every pair of the
// checker beside mayBeSeenAs and links by the checker alone, and these count the pairs, the ones mayBeSeenAs refuses,
// and the ones it refuses that the checker relates, which must be none. The first two related pairs are planted:
// their mayBeSeenAs answer forced to no, so the check must count both as caught.
var (
	w11CutOn                                 = os.Getenv("ADAMIC_W11_CUT") == "1"
	w11CutPairs, w11CutRefused, w11CutMissed atomic.Int64
	w11CutPlanted, w11CutCaught              atomic.Int64
	w11Dropped, w11ShapeAsks                 atomic.Int64
)

// w11CutCheck counts one pair the shapes road asked, and gives the checker's answer, which links it.
func w11CutCheck(typeChecker *checker.Checker, shape, node *checker.Type, maybe, related bool) bool {
	w11CutPairs.Add(1)
	planted := false
	if maybe && related && w11CutPlanted.Load() < 2 {
		if count := w11CutPlanted.Add(1); count <= 2 {
			maybe, planted = false, true
			fmt.Fprintf(os.Stderr, "W11CUT PLANTED %d shape %q node %q\n", count, w11Cut(typeChecker.TypeToString(shape)), w11Cut(typeChecker.TypeToString(node)))
		}
	}
	if !maybe {
		w11CutRefused.Add(1)
		if related {
			if planted {
				w11CutCaught.Add(1)
			} else if missed := w11CutMissed.Add(1); missed <= 20 {
				fmt.Fprintf(os.Stderr, "W11CUT MISSED %d shape %q node %q\n", missed, w11Cut(typeChecker.TypeToString(shape)), w11Cut(typeChecker.TypeToString(node)))
			}
		}
	}
	return related
}
