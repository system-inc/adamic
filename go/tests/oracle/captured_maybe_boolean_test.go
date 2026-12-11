package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// capturedMaybeBooleanPins are #fds729j's programs: a boolean | undefined local or parameter a
// function value captures, held in its cell as adamic_value's maybe_boolean byte. local is the
// captured local each pin is about. Each is held to Node, and to the pinned output too, so an
// agreement on the wrong text can't pass. Every pin prints a captured undefined somewhere, so a cell
// read as a plain boolean shows false there (go/compiler/lower/captured_maybe_boolean.mutants.md).
var capturedMaybeBooleanPins = []struct{ name, local, want string }{
	{"uninitialized", "seen", "fresh undefined\nfresh false\n"},
	{"initialized", "seen", "initialized undefined\ninitialized true\n"},
	{"hoisted", "seen", "hoisted undefined\nhoisted true\nhoisted undefined\n"},
	{"written", "seen", "step 0 true\nstep 1 false\nstep 2 undefined\nstep 3 true\n"},
	{
		"read_after",
		"seen",
		"start undefined true true true off\nstep 0 true true false false on\nstep 1 false false false true off\nstep 2 undefined true true true off\nstart false false false true off\nstep 0 true true false false on\nstep 1 false false false true off\nstep 2 undefined true true true off\n",
	},
	{
		"optional_parameter",
		"recursive",
		"nothing undefined false true\nundefined undefined false true\ntrue true true false\nfalse false false false\n",
	},
	{"narrowed", "seen", "unset, not off\non, not off\noff, off for sure\nunset, not off\n"},
	{
		"reporter",
		"pretty",
		"12:00 - built, pretty undefined true\n[12:01] built, pretty true false\n12:02 - built, pretty false false\n12:03 - built, pretty undefined true\n",
	},
}

// Each pin is committed as .ts and run as .a too, from the same text, so both dialects are held to
// one program, natively, sanitized with the leak check, on the counted build and on JavaScript
// (capturedUnionRuns). uninitialized, initialized and hoisted hold what a cell's start has to get
// right: a let declared without an initializer reads undefined from its cell, as one initialized to
// undefined does, and a cell made before its declaration (hoisted's) is undefined once the
// declaration has run. How each cell is made is logged.
func TestCapturedMaybeBooleanAgrees(test *testing.T) {
	test.Parallel()
	for _, pin := range capturedMaybeBooleanPins {
		for _, extension := range []string{".ts", ".a"} {
			test.Run(pin.name+extension, func(test *testing.T) {
				test.Parallel()
				path := capturedMaybeBooleanSource(test, pin.name, extension)
				program, loweredError := lowered(test, path)
				if loweredError != nil {
					test.Fatal(loweredError)
				}
				found := false
				for _, local := range program.Locals {
					if local.Name != pin.local {
						continue
					}
					if local.Type != ir.MaybeBoolean || !local.Captured {
						test.Fatalf(
							"%s: Type %v Captured %t, want a captured boolean | undefined",
							local.Name,
							local.Type,
							local.Captured,
						)
					}
					if pin.name == "hoisted" && !local.Preallocated {
						test.Fatalf(
							"%s: not preallocated, so the hoisted pin doesn't pin a cell made before its declaration",
							local.Name,
						)
					}
					found = true
					test.Logf(
						"%s: preallocated %t, environment cell %t, graph cell %t",
						local.Name,
						local.Preallocated,
						local.EnvironmentCell,
						local.GraphCell,
					)
				}
				if !found {
					test.Fatalf("no local named %s", pin.local)
				}
				capturedUnionRuns(test, path, program, pin.want)
			})
		}
	}
}

// capturedMaybeBooleanStops are captured boolean | undefined programs that stop at another wall, in
// the words measured at 5661e965 (J-g0g67fj): where is the stop's line and column in the pin, and
// want is Node's output, so each program is known to run. async: flow refuses every boolean |
// undefined local of an async function before laying out its frame cells (async_normalize.go), the
// next step. early: an arrow above the let it captures reads a name that isn't a local yet.
var capturedMaybeBooleanStops = []struct{ name, where, what, want string }{
	{
		"async",
		"8:1",
		"async slots holding boolean or undefined are not yet proven",
		"before undefined true\nafter true true\nlast undefined true\nbefore undefined false\nafter false false\nlast undefined false\nbefore undefined undefined\nafter undefined undefined\nlast undefined undefined\n",
	},
	{"early", "6:35", "reading seen", "early undefined\nearly true\n"},
}

// Each stop is lowered as .ts and as .a, and must stop where and with the words its row says.
func TestCapturedMaybeBooleanStops(test *testing.T) {
	test.Parallel()
	for _, stop := range capturedMaybeBooleanStops {
		for _, extension := range []string{".ts", ".a"} {
			test.Run(stop.name+extension, func(test *testing.T) {
				test.Parallel()
				path := capturedMaybeBooleanSource(test, stop.name, extension)
				truth := onNode(test, path)
				if truth.exitCode != 0 || string(truth.stdout) != stop.want {
					test.Fatalf(
						"Node: exit %d, stdout %q, want %q, stderr %q",
						truth.exitCode,
						truth.stdout,
						stop.want,
						truth.stderr,
					)
				}
				_, loweredError := lowered(test, path)
				want := stop.name + extension + ":" + stop.where + ": stage 0 can't lower " + stop.what + " yet"
				if loweredError == nil || !strings.HasSuffix(loweredError.Error(), want) {
					test.Fatalf("got %v, want a stop ending %q", loweredError, want)
				}
			})
		}
	}
}

// capturedMaybeBooleanSource writes a pin's committed .ts text to a file of the given extension.
func capturedMaybeBooleanSource(test *testing.T, name, extension string) string {
	test.Helper()
	source, readError := os.ReadFile(
		filepath.Join(repository, "go/tests/oracle/testdata/captured_maybe_boolean", name+".ts"),
	)
	if readError != nil {
		test.Fatal(readError)
	}
	path := filepath.Join(test.TempDir(), name+extension)
	if writeError := os.WriteFile(path, source, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return path
}
