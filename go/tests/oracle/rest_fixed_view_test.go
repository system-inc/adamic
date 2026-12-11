package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A closure with a rest parameter seen through a view with fixed parameters is called through
// ClosureArgumentLayout, whose caller packs the rest from its own argument slots with no conversion to
// the rest element's representation (copyRest, #2t3h708). (...items: (string | number)[]) seen as
// (a: string, b: number) => string handed b's raw double where a boxed union goes: Node and the
// JavaScript backend printed string:x,number:2, and native stopped at "clang failed" in .a and .ts (r2).
// The relation that judges a function value's parameters against a view's by representation
// (sameKeeping) now judges the rest's element against each view parameter it collects as it judges a
// fixed one, so r2 is NotYet at the view. And since any fixed view can be widened by arity in the next
// one, a rest function seen through a program view with no rest is NotYet at that view
// (restHiddenByView), so a string rest through string parameters (r3) stops too. Each stop is pinned by
// its kind and line:col, never by another rule's words. The neighbors keep theirs: an unknown rest (r1,
// r4) stops at its view, since its body's element read lowers (#v6st7tf), a fixed unknown through a
// string view (r5) lowers and agrees with Node on release, sanitized native and the JavaScript backend,
// and an optional unknown through a number view (r6) still stops at its view. Mutants: the rest judgment dropped from
// sameKeeping lowers r2 again, and clang refuses its C; restHiddenByView answering false lowers r17 again, into UBSan's
// mismatched function pointer.
// Ruling: Adamic.md#functions.hidden-rest-parameter.
func TestRestThroughFixedView(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/rest_fixed_view"
	// Each program's NotYet as line:col, "refused:line:col" where 0.1 refuses it, "" where it lowers and
	// agrees, or "loud" where it lowers and natively stops at run time, exit 70 with no sanitizer report.
	stops := map[string]string{
		"r1_unknown_rest":                    ":2:49",
		"r2_union_rest":                      ":3:49",
		"r3_same_rest_control":               ":2:49",
		"r4_unknown_tail_after_head":         ":2:61",
		"r5_fixed_unknown_through_string":    "",
		"r6_optional_unknown_through_number": ":2:39",

		// The other roads to the same relation, each measured with the fix (J-1zw6v14): an argument, a
		// return, a field, an element, and a view with a rest of its own, alone and after a fixed head (r12
		// and r13 reached clang on main too). A cast stops earlier, at the cast rule.
		"r7_road_argument":         ":6:19",
		"r8_road_return":           ":4:12",
		"r9_road_field":            ":3:62",
		"r10_road_element":         ":3:57",
		"r11_road_cast":            ":3:15",
		"r12_view_rest":            ":3:49",
		"r13_view_rest_after_head": ":3:60",

		// Language's attack on the first cut: a fixed view hides the rest, and the next view widens it
		// by arity, a relation of two fixed types that no longer shows the rest. Each stops at the
		// first view (r15 two declarations, r16 the second hop an argument, r17 a zero-parameter view,
		// which reached the closure through a mismatched function pointer under UBSan). A view with a
		// rest of its own (r14) and a fixed function widened (r18) lower and agree. A class method with a
		// rest seen through a method with none (r20) is the same hidden rest, which reached the method
		// through a mismatched function pointer on main. A library callback hides it too: a rest
		// function handed to map's callback (r19, Language's union element covering map's three
		// parameters) reached clang as C it refuses, so it stops at the argument. The one road kept is
		// #995spev's: setTimeout read as a value into its ruled view exactly, whose forwarder stops past
		// the three arguments it forwards, so the same value widened again (r21) lowers and stops loudly
		// at run time, exit 70 with no sanitizer report, where Node runs it. A union of function types
		// hides a rest member by member (r22, Language's e3), though the union has no call signature. A
		// program closure whose rest is a fixed tuple stops earlier, at its own rest (r23); only bind's
		// result with a fixed tuple, lowering's own bound closure, takes a fixed count.
		"r14_rest_view_control":           "",
		"r15_hidden_two_hops":             ":2:36",
		"r16_hidden_argument":             ":2:36",
		"r17_hidden_zero_hop":             ":2:28",
		"r18_fixed_widened_control":       "",
		"r19_library_callback_union_rest": ":3:28",
		"r20_hidden_class_method":         ":6:42",
		"r21_host_rest_widened":           "loud",
		"r22_hidden_union_slot":           ":2:65",
		"r23_program_tuple_rest":          ":1:18",

		// The one rest function that may meet a view hiding its rest is a listed adapter's own callback
		// literal (restAdapters: sort's comparator, comparator_rest/rest_sort.a), which only the adapter
		// calls. Everything beside it stays NotYet: a library type that keeps the rest, then one that hides
		// it (r24, Language's e7), and a literal at a library's value parameter, which the call hands back
		// (r26 Promise.resolve; r25's Array.of is refused earlier, as an inherited library method). r27
		// is an unlisted adapter, toSorted's comparator, sort's own shape, which only the list keeps out.
		"r24_library_keeps_library_hides":     ":3:47",
		"r25_array_of_value_parameter":        "refused:1:1",
		"r26_promise_resolve_value_parameter": ":1:56",
		"r27_unlisted_adapter_to_sorted":      ":1:32",
	}
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		extension := filepath.Ext(entry.Name())
		if extension != ".a" && extension != ".ts" {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			stop, pinned := stops[strings.TrimSuffix(entry.Name(), extension)]
			if !pinned {
				test.Fatalf("%s has no pinned stop", entry.Name())
			}
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, directory, entry.Name()))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, absolute)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("source Node: exit %d stderr %q", truth.exitCode, truth.stderr)
			}
			program, loweredError := lowered(test, absolute)
			if stop == "loud" {
				if loweredError != nil {
					test.Fatalf("Lower: %v", loweredError)
				}
				sanitized, _ := natively(test, program)
				for _, backend := range []struct {
					name string
					got  run
				}{{"release", released(test, program)}, {"sanitized", sanitized}} {
					if backend.got.exitCode != 70 ||
						strings.Contains(string(backend.got.stderr), "runtime error") ||
						strings.Contains(string(backend.got.stderr), "Sanitizer") {
						test.Fatalf(
							"%s: want a loud stop, exit 70 with no sanitizer report, got exit %d stderr %q",
							backend.name,
							backend.got.exitCode,
							backend.got.stderr,
						)
					}
				}
				return
			}
			if where, refusal := strings.CutPrefix(stop, "refused"); refusal {
				var refused *lower.Refused
				if !errors.As(loweredError, &refused) || !strings.HasSuffix(refused.Where, entry.Name()+where) {
					test.Fatalf("want Refused at %s%s, got %v", entry.Name(), where, loweredError)
				}
				return
			}
			if stop != "" {
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) || !strings.HasSuffix(notYet.Where, entry.Name()+stop) {
					test.Fatalf("want NotYet at %s%s, got %v", entry.Name(), stop, loweredError)
				}
				return
			}
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			sanitized, _ := natively(test, program)
			for _, backend := range []struct {
				name string
				got  run
			}{
				{"release", released(test, program)},
				{"sanitized", sanitized},
				{"JavaScript", onJavaScriptBackend(test, program)},
			} {
				if difference := disagreement(truth, backend.got); difference != "" {
					test.Fatalf(
						"%s: %s: Node %q, %s %q",
						backend.name,
						difference,
						truth.stdout,
						backend.name,
						backend.got.stdout,
					)
				}
			}
		})
	}
	// A program lost from the directory must fail here, not shrink the walk.
	if programs != 2*len(stops) {
		test.Fatalf("found %d programs, want %d", programs, 2*len(stops))
	}
}
