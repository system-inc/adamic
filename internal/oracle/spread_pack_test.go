package oracle

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/lower"
)

// A call with a spread packs each argument as it's held, and its callee reads each slot as its own
// parameter's type (#p9zm9q5). A number or a boolean packed where a union is read was its bits read
// as a heap pointer: native crashed while JavaScript agreed. Each argument is made what its slots read
// before it's packed now, a spread's elements converted one by one, where those slots read as one
// type; where they read differently the call stops. A reference read as a union is the same pointer,
// so a string's spread runs as it is. Through a function value, the pack fills every target that may reach
// the call, and each rest tail is copied from it segment by segment, each slot made what the tail holds:
// o10's numbers boxed into show's rest and copied as they are into lead's (#whe5bdk). o10, o11, o12, o15,
// o19 and o20 call a conditional of their two closures, so both reach the call and its row holds both,
// which spreadPackTwoTargets holds them to: lowering's reach cut keeps a target out of a call's row only
// where it can't reach the call (#wavembw). o13's two closures can't share one: neither is assignable to
// the other's type, and no one argument list fits both, count's first being a string where sum takes
// numbers, so each call's row holds its own closure alone. o14 calls function declarations, whose calls
// read no row. A tail that
// converts is read only by a target the call never runs, since a rest function seen through a type
// that hands its rest another element is refused where it's made, so o10, o11, o19 (booleans, whose
// boxes are constant) and o20 (a string, retained once) are held to the leak check. o18's own rest of
// number | undefined is copied by segment too and read, a fixed argument between two spreads.

// spreadPackTwoTargets are the programs whose call through a function value with a spread must have a row of
// two targets, the conditional's two closures, so its pack is copied into either one's tail.
var spreadPackTwoTargets = map[string]bool{
	"o10-function-value-layout-union-rest-beside-string-spread": true,
	"o11-function-value-layout-union-rest":                      true,
	"o12-function-value-two-union-rests-string-spread":          true,
	"o15-function-value-maybe-number-slot":                      true,
	"o19-function-value-layout-boolean-segment":                 true,
	"o20-function-value-layout-reference-segment":               true,
}

// spreadPackRowsHeld is the most targets the row of any call with a spread through a function value in program
// holds.
func spreadPackRowsHeld(program *ir.Program) int {
	held := 0
	look := func(node any) any {
		if call, isCall := node.(ir.CallClosure); isCall && slices.Contains(call.Spread, true) {
			held = max(held, len(program.FunctionTypeTargets[call.FunctionType]))
		}
		return node
	}
	mutateReadiness(program.Main, look)
	for _, function := range program.Functions {
		mutateReadiness(function.Body, look)
	}
	return held
}

func TestSpreadPackAlikeAgreesWithNode(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"o01-number-spread-into-union-rest", "o02-number-fixed-into-union-parameter", "o03-string-spread-into-union-rest", "o04-boolean-spread-into-union-rest", "o05-number-after-spread", "o06-method-number-spread", "o07-function-value-number-spread", "o08-function-value-string-spread", "o09-function-value-fixed-beside-spread", "o10-function-value-layout-union-rest-beside-string-spread", "o11-function-value-layout-union-rest", "o12-function-value-two-union-rests-string-spread", "o13-function-value-number-rests-apart", "o14-function-declarations-union-rest-beside-number-rest", "o15-function-value-maybe-number-slot", "o18-function-value-maybe-number-rest-fixed-between-spreads", "o19-function-value-layout-boolean-segment", "o20-function-value-layout-reference-segment"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path, err := filepath.Abs(filepath.Join("testdata", "spread_pack", name+".ts"))
			if err != nil {
				t.Fatal(err)
			}
			truth := onNode(t, path)
			if truth.exitCode != 0 {
				t.Fatalf("Node stopped: %+v", truth)
			}
			program, err := lowered(t, path)
			if err != nil {
				t.Fatal(err)
			}
			if held := spreadPackRowsHeld(program); spreadPackTwoTargets[name] && held < 2 {
				t.Fatalf("the call with a spread through pick has a row of %d targets, want both of the conditional's closures", held)
			}
			got, binary := natively(t, program)
			for backend, run := range map[string]run{"sanitized": got, "release": released(t, program), "JavaScript": onJavaScriptBackend(t, program)} {
				if difference := disagreement(truth, run); difference != "" {
					t.Errorf("%s: %s; Node %q, got %q; stderr %q", backend, difference, truth.stdout, run.stdout, run.stderr)
				}
			}
			if leaked := leaks(t, program, binary); leaked != "" {
				t.Fatal(leaked)
			}
		})
	}
}

func TestSpreadPackUnlikeStops(t *testing.T) {
	t.Parallel()
	const union = "union of differently held members"
	for _, row := range []struct{ name, where, what string }{
		// After the empty spread, 7 lands in first or in rest, which read it differently, so there's no one
		// type to make it; it's boxed for rest, which first would read as a number's bits.
		{"o16-number-after-spread-into-two-slot-types", "3:13", "a call with a spread passing a " + union + " where the callee's slots read as a number | undefined and a " + union},
		// lead's own signature reads 7 alike, but pick may be show, whose first the layout reads as a union: both
		// reach the call (#wavembw, whose reach cut leaves a target out of a call's layout only where it can't reach
		// it). After the spread, where 7 lands is known only at run time, and a fixed slot converts nothing.
		{"o17-function-value-number-after-spread-into-layout-fixed-slot", "6:13", "a call with a spread through a function value whose layout reads a " + union + " where the call packs a number"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			path, err := filepath.Abs(filepath.Join("testdata", "spread_pack", row.name+".ts"))
			if err != nil {
				t.Fatal(err)
			}
			if truth := onNode(t, path); truth.exitCode != 0 {
				t.Fatalf("Node stopped: %+v", truth)
			}
			_, err = lowered(t, path)
			var gap *lower.NotYet
			if !errors.As(err, &gap) || gap.What != row.what || !strings.HasSuffix(gap.Where, ":"+row.where) {
				t.Fatalf("got %v; want NotYet at :%s, %q", err, row.where, row.what)
			}
		})
	}
}
