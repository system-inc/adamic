package oracle

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A checked predicate's false side is checked only where a read observes it (#39wtqdj, Adamic's ruling of
// Nov 11, with Language's condition). tsc's some answers false for an empty array, a lie about the
// reference its false side narrows. no_read is semver.ts's Version.toString: nothing reads this.build on
// the false side, so its false check is dropped, counted unobservable, and an empty build prints as Node
// prints it. Each other program reads the reference where the flow graph carries the false answer: a false
// branch, an else, the code after the true side returns, a closure made on the false path, a second
// narrowing on top (Language's q1), a getter read in a closure, a spread, and the same predicate again. Each
// keeps its false check and stops at the call with the located message where Node prints, on sanitized and
// release native and the JavaScript backend. A getter read on the false side itself, narrowed to undefined,
// stops lowering before the call is reached, on main as here, so getter pins that stop and getter_capture
// reaches the call (go/compiler/lower's TestCheckedPredicateFalseReadDirections holds the plain getter read
// checked). .a refuses the lying some at its declaration, so these are .ts alone.
// Mutants (go/compiler/lower/predicate_false_read.mutants.md): the condition-only arm restored stops no_read at
// its call, the shorthand read dropped lowers shorthand unchecked, and holders read stop no_read at its
// call, through its constructor's this.build = build.
func TestPredicateFalseRead(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, nodeOut, where, checkedOut, source, stop string }{
		{"no_read", "1.2.3\n1.2.3+build.5\n", "32:12", "", "", ""},
		{"false_read", "some\nobject\n", "23:9", "some\n", "readonly string[] | undefined", ""},
		{"else_read", "some 1\nnone object\n", "23:8", "some 1\n", "readonly string[] | undefined", ""},
		{"early_exit", "1\nobject\n0\n", "23:8", "1\n", "readonly string[] | undefined", ""},
		{"capture", "some\nobject\n", "23:9", "some\n", "readonly string[] | undefined", ""},
		{"renarrowed", "0\n", "8:5", "", "readonly string[] | undefined", ""},
		// The stop main 16429a30 and this head's first cut both measured (proof/lower-39w-1-report), at
		// 37:17 before getter.ts's comment grew by a line.
		{
			"getter",
			"some\nobject\n",
			"",
			"",
			"",
			"38:23: stage 0 can't lower a read narrowed to undefined of a property a call may write yet",
		},
		{"getter_capture", "some\nobject\n", "38:9", "some\n", "readonly string[] | undefined", ""},
		{"spread", "some\n0\n", "25:9", "some\n", "readonly string[] | undefined", ""},
		{"again", "some\nnone\n", "26:9", "some\n", "readonly string[] | undefined", ""},
		// A shorthand property's name is a declaration name and a read of items at once (Compiler's must),
		// and ??= reads items before it writes (Language's pin): each keeps the false check.
		{"shorthand", "some\nobject\n", "23:9", "some\n", "readonly string[] | undefined", ""},
		{"logical_assignment", "some\nobject\n", "23:9", "some\n", "readonly string[] | undefined", ""},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/predicate_false_read", probe.name+".ts"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			node := onNode(test, path)
			if difference := disagreement(run{stdout: []byte(probe.nodeOut)}, node); difference != "" {
				test.Fatal("source Node: " + difference)
			}
			program, loweredError := lowered(test, path)
			if probe.stop != "" {
				var pending *lower.NotYet
				if !errors.As(loweredError, &pending) ||
					!strings.HasSuffix(loweredError.Error(), "/"+probe.name+".ts:"+probe.stop) {
					test.Fatalf("want NotYet ending %q, got %v", probe.stop, loweredError)
				}
				return
			}
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			where, status := "", ""
			for _, site := range program.PredicateChecks.Sites {
				if site.Function == "some" && strings.HasSuffix(site.Where, "/"+probe.name+".ts:"+probe.where) {
					where = site.Where
					for _, direction := range site.Directions {
						if direction.Direction == "false" {
							status = direction.Status
						}
					}
				}
			}
			expected := "checked"
			if probe.source == "" {
				expected = "unobservable"
			}
			if where == "" || status != expected {
				test.Fatalf(
					"some's false direction at %s: %q, want %q, in %+v",
					probe.where,
					status,
					expected,
					program.PredicateChecks.Sites,
				)
			}
			want := node
			if probe.source != "" {
				message := fmt.Sprintf(
					"adamic: panic: predicate some at %s false branch: source %s, target readonly string[]\n",
					where,
					probe.source,
				)
				want = run{stdout: []byte(probe.checkedOut), stderr: []byte(message), exitCode: 70}
			}
			sanitized, binary := nativelyUncached(test, program)
			for index, got := range []run{
				sanitized,
				releasedUncached(test, program),
				onJavaScriptBackend(test, program),
			} {
				if difference := disagreement(want, got); difference != "" {
					test.Fatalf(
						"%s on %s: exit %d, stdout %q, stderr %q",
						difference,
						[]string{"sanitized native", "release native", "the JavaScript backend"}[index],
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
			if want.exitCode == 0 {
				if report := leaksUncached(test, program, binary); report != "" {
					test.Fatal(report)
				}
			}
		})
	}
}
