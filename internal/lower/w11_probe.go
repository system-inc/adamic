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
