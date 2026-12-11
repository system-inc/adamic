package oracle

import (
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// timerSourceFixtures are setTimeout and clearTimeout called from source (#995spev), held to Node by
// the ordinary families: native under the sanitizers and the leak check, the JavaScript backend,
// release, gob and counted. Each schedules a timer, so wasm32-wasi refuses it at setTimeout. The
// delay_ programs give delays Node warns for and makes 1 ms (#zhgmbwz): one of each kind, two of each
// (NaN and a negative warn once a process, an overflow every time), every kind with the hint line
// once, the warning's place from main, a timer's callback and a promise job, and delays inside the
// range that don't warn. Their warning lines differ only in the process id, which disagreement's
// timeoutWarningLine rule alone makes a token. list_order and fresh_start hold Node's timer order under
// a busy loop: one duration's due timers before the next list's, and a start read at every setTimeout
// (#a6yb7d1). value_read and optional read the globals as values into System's concrete slots, as tsc's
// getNodeSystem does (sys.ts:1499), through required methods and through optional ones; label holds
// the label setTimeout's value forwards to its callback, views the value widened to string views of
// it every way a program can, and program_widened a program function widened the same way, which
// forwards nothing, as on Node. type_query names clearTimeout in a forwarder's parameter type, as tsc's
// adapted getNodeSystem does (#7yz6rtp), which is no read of it as a value.
var timerSourceFixtures = []string{
	"forwarded",
	"fewer_parameters",
	"clear_then_set",
	"order",
	"callback_throw",
	"clear_kinds",
	"delay_nan",
	"delay_negative",
	"delay_overflow",
	"delay_nan_twice",
	"delay_negative_twice",
	"delay_overflow_twice",
	"delay_kinds",
	"delay_order_main",
	"delay_order_callback",
	"delay_order_job",
	"delay_computed",
	"list_order",
	"fresh_start",
	"value_read",
	"optional",
	"label",
	"views",
	"program_widened",
	"type_query",
}

func init() {
	for _, name := range timerSourceFixtures {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{"go/tests/oracle/testdata/timers_source/" + name + ".a", true, false})
	}
}

// clearTimeoutForeignStop is the run-time NotYet clearTimeout stops in for an object that isn't a timer
// but holds a truthy _onTimeout, which Node would unenroll (Adamic's ruling on #995spev, Nov 7):
// timers_impl.h's words, and the JavaScript backend's adamicClearTimeout's.
const clearTimeoutForeignStop = "clearTimeout of an object that isn't a timer but holds _onTimeout isn't built yet; pass clearTimeout only what setTimeout or setInterval returned, or undefined"

// timerSourceRun is a timers_source program's run on each backend that can't be one of fixtures: its
// source on Node must print node, and natively (sanitized, with the leak check), released and on the
// JavaScript backend it must print want.
func timerSourceRun(test *testing.T, path, node string, want run) {
	test.Helper()
	if truth := onNode(test, path); disagreement(run{stdout: []byte(node)}, truth) != "" {
		test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("the program must lower: %v", loweredError)
	}
	native, _ := natively(test, program)
	for name, got := range map[string]run{
		"native":     native,
		"release":    released(test, program),
		"javascript": onJavaScriptBackend(test, program),
	} {
		if difference := disagreement(want, got); difference != "" {
			test.Errorf("%s: %s: exit %d, stdout %q, stderr %q", name, difference, got.exitCode, got.stdout, got.stderr)
		}
	}
}

func timerSourcePath(test *testing.T, name string) string {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/timers_source", name))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return path
}

// Each stop_foreign_ program stops alike natively, released and on the JavaScript backend, after
// what Node printed before the clear, while Node, running the source, goes on. Each reaches the check
// by a road the compile-time guard doesn't read (Lower's must on #995spev): unknown, an intersection,
// a Record<string, unknown>'s key and a type parameter. They aren't among fixtures, whose families
// hold a program to Node's whole run. Mutant: timers_impl.h's check dropped, so every native leg runs
// on as Node's no-op would; clear_kinds.a's falsy and plain rows pin the other side.
func TestClearTimeoutForeignHandleStops(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"stop_foreign_handle.a",
		"stop_foreign_intersection.a",
		"stop_foreign_record.a",
		"stop_foreign_generic.a",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			want := run{
				stdout:   []byte("live held\n"),
				stderr:   []byte("adamic: panic: " + clearTimeoutForeignStop + "\n"),
				exitCode: 70,
			}
			timerSourceRun(test, timerSourcePath(test, name), "live held\ncleared the object\nlive fired\n", want)
		})
	}
}

// clear_held.a clears a Timeout held as unknown and as NodeJS.Timeout | boolean, each a union whose
// reference is the Timeout, so the runtime cancels it by its shape (Library's must on #995spev).
// Mutant: native's nodeTimer handing a union's value over as `NULL`, so the unknown timer fires.
func TestClearTimeoutHeldAsUnionCancels(test *testing.T) {
	test.Parallel()
	timerSourceRun(
		test,
		timerSourcePath(test, "clear_held.a"),
		"cleared\nkept fired\n",
		run{stdout: []byte("cleared\nkept fired\n")},
	)
}

// Each stop_extra_ program hands setTimeout's value a fourth argument through a view of four
// parameters, which Node's setTimeout would forward to the callback and the value can't: assigned,
// passed as an argument and held in an array. A rest tuple's view and a bind are not yet at compile
// time, before anything runs (go/compiler/lower's TestNodeTimerValueViewsNotYet). Each stops at the
// value's entry in its one run-time NotYet, alike natively, released and on the JavaScript backend,
// after what Node printed first (Adamic's ruling on #995spev, Nov 13 05:48Z). Mutant: the count check
// dropped from the value's body, and each prints what Node doesn't.
func TestTimerValueExtraArgumentsStop(test *testing.T) {
	test.Parallel()
	for _, name := range []string{"stop_extra_assignment.a", "stop_extra_argument.a", "stop_extra_array.a"} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			want := run{
				stdout:   []byte("before\n"),
				stderr:   []byte("adamic: panic: " + ir.HostForwardStop + "\n"),
				exitCode: 70,
			}
			timerSourceRun(test, timerSourcePath(test, name), "before\nafter\nfired L X\n", want)
		})
	}
}

// delay_kinds.a on Node prints what the rule was written from, Node v24's words: each warning's line,
// the duration line after each, and the hint line after the first alone, its pid made a token on both
// sides. Native and the JavaScript backend are held to Node by the families.
func TestTimerDelayWarningsInNodesWords(test *testing.T) {
	test.Parallel()
	const duration = "Timeout duration was set to 1.\n"
	want := run{
		stdout: []byte("scheduled\ninfinity fired\nnan fired\nnegative fired\njust past fired\n"),
		stderr: []byte(
			"(node:1) TimeoutOverflowWarning: Infinity does not fit into a 32-bit signed integer.\n" + duration +
				"(Use `node --trace-warnings ...` to show where the warning was created)\n" +
				"(node:1) TimeoutNaNWarning: NaN is not a number.\n" + duration +
				"(node:1) TimeoutNegativeWarning: -1.5 is a negative number.\n" + duration +
				"(node:1) TimeoutOverflowWarning: 2147483647.5 does not fit into a 32-bit signed integer.\n" + duration,
		),
	}
	if truth := onNode(test, timerSourcePath(test, "delay_kinds.a")); disagreement(want, truth) != "" {
		test.Fatalf(
			"source Node: %s: exit %d, stdout %q, stderr %q",
			disagreement(want, truth),
			truth.exitCode,
			truth.stdout,
			truth.stderr,
		)
	}
}

// The timeout warning rule lets two runs differ in the process id of one of Node's three warning
// lines and in nothing else (Adamic's ruling on #995spev, under Language's condition). Mutant: the
// rule as a general "(node:<digits>) ...Warning" pattern, so a misspelled warning word and another
// warning agree across two process ids.
// Ruling: Adamic.md#exceptions.clamped-timer-delay.
func TestTimeoutWarningPidAloneIsNormalized(test *testing.T) {
	test.Parallel()
	const tail = "\nTimeout duration was set to 1.\n(Use `node --trace-warnings ...` to show where the warning was created)\n"
	for _, line := range []string{
		"TimeoutNaNWarning: NaN is not a number.",
		"TimeoutNegativeWarning: -2 is a negative number.",
		"TimeoutNegativeWarning: -1.5 is a negative number.",
		"TimeoutNegativeWarning: -1e-7 is a negative number.",
		"TimeoutNegativeWarning: -Infinity is a negative number.",
		"TimeoutOverflowWarning: 2147483648 does not fit into a 32-bit signed integer.",
		"TimeoutOverflowWarning: 2147483647.5 does not fit into a 32-bit signed integer.",
		"TimeoutOverflowWarning: 1e+300 does not fit into a 32-bit signed integer.",
		"TimeoutOverflowWarning: Infinity does not fit into a 32-bit signed integer.",
	} {
		node, native := run{
			stderr: []byte("before\n(node:48213) " + line + tail),
		}, run{stderr: []byte("before\n(node:7) " + line + tail)}
		if difference := disagreement(node, native); difference != "" {
			test.Errorf("%q under two process ids: %s", line, difference)
		}
	}
	for name, pair := range map[string][2]string{
		"a misspelled warning word": {
			"(node:1) TimeoutNegaitveWarning: -2 is a negative number.\n",
			"(node:2) TimeoutNegaitveWarning: -2 is a negative number.\n",
		},
		"another warning": {
			"(node:1) DeprecationWarning: Buffer() is deprecated.\n",
			"(node:2) DeprecationWarning: Buffer() is deprecated.\n",
		},
		"another number": {
			"(node:1) TimeoutNegativeWarning: -2 is a negative number.\n",
			"(node:1) TimeoutNegativeWarning: -1.5 is a negative number.\n",
		},
		"a negative warning's positive": {
			"(node:1) TimeoutNegativeWarning: 2 is a negative number.\n",
			"(node:2) TimeoutNegativeWarning: 2 is a negative number.\n",
		},
		"a number that isn't JavaScript's": {
			"(node:1) TimeoutOverflowWarning: 1E300 does not fit into a 32-bit signed integer.\n",
			"(node:2) TimeoutOverflowWarning: 1E300 does not fit into a 32-bit signed integer.\n",
		},
		"words after the line": {
			"(node:1) TimeoutNaNWarning: NaN is not a number. twice\n",
			"(node:2) TimeoutNaNWarning: NaN is not a number. twice\n",
		},
		"words before the line": {
			"say (node:1) TimeoutNaNWarning: NaN is not a number.\n",
			"say (node:2) TimeoutNaNWarning: NaN is not a number.\n",
		},
		"the duration line dropped": {
			"(node:1) TimeoutNaNWarning: NaN is not a number.\nTimeout duration was set to 1.\n",
			"(node:2) TimeoutNaNWarning: NaN is not a number.\n",
		},
		"the hint line dropped": {
			"(node:1) TimeoutNaNWarning: NaN is not a number.\n" + tail[1:],
			"(node:2) TimeoutNaNWarning: NaN is not a number.\nTimeout duration was set to 1.\n",
		},
	} {
		if difference := disagreement(
			run{stderr: []byte(pair[0])},
			run{stderr: []byte(pair[1])},
		); difference != "stderr differs" {
			test.Errorf("%s: got %q, want \"stderr differs\"", name, difference)
		}
	}
}
