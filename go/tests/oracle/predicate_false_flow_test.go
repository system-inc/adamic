package oracle

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// The false-direction walk's lowering controls (#vdt9f1q, #1761dah). no_escape holds 43 of
// Language's shapes, each reading n.e on the false side of a call through a predicate value, over a
// proven predicate, so no checked predicate escapes and the switch is off: each lowers as on main.
// controls_live makes the switch live with a checked predicate held as a value and never called,
// and reads nothing narrowed on a false side through a value: Language's controls the checker
// narrows nothing by, a true-direction call through a value, and R-T80's direct false forms.
// library_live makes it live the same way and reads x on the false side of Array.isArray(x), a
// library predicate asked by its own name, whose false side is the engine's answer (Lower's ruling).
// Mutants: the switch always live stops no_escape at c01's read; the walk counting every
// condition through a value, true sides too, stops controls_live at trueSide's read; the walk
// without its library exemption stops library_live at not's read.
func init() {
	for _, name := range []string{"no_escape.ts", "controls_live.ts", "library_live.ts"} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"go/tests/oracle/testdata/predicate_false_flow/" + name, true, false})
	}
}

// Language's attack on the false direction (#vdt9f1q, 49 shapes, tsc 6.0.3), each a program where
// isS, unproven and lying on false, escapes as a value and reaches the shape: the read the checker
// narrowed on the false side is NotYet, naming the call, before any other diagnostic. escape_*
// reach one shape by one road each, the only escape in their program: a field store, a shorthand
// field, a return, an array element, a function expression, an arrow, and a computed member of the
// module's own namespace, self["isS"], which never spells the name as a value, so only the switch's
// read of types finds it. One control the checker narrows nothing by still stops, short of the
// walk: control_c33_call at its unbound-method refusal. The other six lower since a predicate's
// value carries its check, c24 and c45 since an optional call through a value lowers
// (predicate_values_test.go). library_* are the calls of a library predicate the
// exemption still counts: every, whose `this is S[]` answer is isS's; a value typed `typeof
// Array.isArray`; and a mapped Pick<ArrayConstructor, 'isArray'> field. Each program runs on Node,
// and its whole first diagnostic is pinned in its .stopped file. Mutants: the walk believing a
// false step through a value leaves every attack and escape program to a later diagnostic, or to
// lowering, so none keeps its pin; the switch seeing only an alias or a call's argument misses the 11
// whose escape is a field, a return, an element or a default: the four escape_ programs, c19, c20,
// c25, c27, c36, c47 and c48; the switch without its read of types misses escape_computed_member;
// the exemption without its argument condition lets library_every through.
// Ruling: Adamic.md#narrowing.predicate-as-value.
func TestPredicateFalseDirectionReadsAreNotYet(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/predicate_false_flow_stopped"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".ts") {
			continue
		}
		programs++
		path := directory + "/" + name
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, absolute)
			if truth.exitCode != 0 || len(truth.stderr) != 0 || len(truth.stdout) == 0 {
				test.Fatalf("Node: %+v", truth)
			}
			_, stopped := lowered(test, absolute)
			var notYet *lower.NotYet
			var refused *lower.Refused
			if !errors.As(stopped, &notYet) && !errors.As(stopped, &refused) {
				test.Fatalf("want a NotYet or a refusal, got %v", stopped)
			}
			expected, readError := os.ReadFile(strings.TrimSuffix(absolute, ".ts") + ".stopped")
			if readError != nil {
				test.Fatal(readError)
			}
			got := strings.ReplaceAll(stopped.Error(), strings.TrimSuffix(absolute, path), "")
			if got != strings.TrimSpace(string(expected)) {
				test.Fatalf("diagnostic: got %q, want %q", got, strings.TrimSpace(string(expected)))
			}
			walked := strings.Contains(got, "narrowed on the false side of")
			if walked == strings.HasPrefix(name, "control_") {
				test.Fatalf(
					"a %s program, but the walk's NotYet is %v in %q",
					strings.SplitN(name, "_", 2)[0],
					walked,
					got,
				)
			}
		})
	}
	if programs != 60 {
		test.Fatalf(
			"%d programs in %s, want 60: a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}

// A direct call is R-T80's, never the walk's, even where the walk is live: Language's direct false
// forms (`!`, a const alias, switch (true), === false, !== true, false ===, a comma), each in a
// program where isS escapes as a value, stop at the call's own false check on both backends, as
// on main. Mutant: the walk taking a direct call stops each at the read instead.
func TestPredicateFalseDirectionLeavesDirectCalls(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"d01_not",
		"d10_alias_cond",
		"d11_switch_true",
		"d12_eq_false",
		"d14_ne_true",
		"d15_false_eq",
		"d17_comma",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/predicate_false_flow/direct", name+".ts"),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if difference := disagreement(run{stdout: []byte("function undefined\n")}, truth); difference != "" {
				test.Fatal("source Node: " + difference)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			if len(program.PredicateChecks.Sites) != 1 {
				test.Fatalf("predicate check sites %+v", program.PredicateChecks.Sites)
			}
			site := program.PredicateChecks.Sites[0]
			want := run{stderr: []byte(fmt.Sprintf(
				"adamic: panic: predicate isS at %s false branch: source Node, target Statement\n",
				site.Where,
			)), exitCode: 70}
			sanitized, _ := nativelyUncached(test, program)
			for _, got := range []run{sanitized, onJavaScriptBackend(test, program)} {
				if difference := disagreement(want, got); difference != "" {
					test.Fatal(difference)
				}
			}
		})
	}
}
