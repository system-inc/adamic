package oracle

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A never read trusted as the checker's proof (#p6vawef, never_read.go) lowers as a trap, and a valid run
// never reaches it: never_read/trusted.ts runs every member of the switch, and the sanitized build, the
// release build and the JavaScript backend each print what Node does.
// Ruling: Adamic.md#shapes.never-value-trap.
func TestNeverReadTrustedAgreesWithNode(test *testing.T) {
	test.Parallel()
	neverReadAgreesWithNode(test, "trusted.ts", "0 4\n")
}

// Two of the premises the own-function trust leans on (never_read.go, Language on #p6vawef), held to Node:
// a class serving the union's member through a literal-typed getter answers only its literal, so the
// never read past both checks is trapped and never reached (never_read/getter.ts); and an open numeric
// enum parameter a switch exhausts, run with each member, agrees too, its default held by enum_never.go's
// trap (never_read/enum_in_range.ts).
// Ruling: Adamic.md#shapes.never-value-trap.
func TestNeverReadLiteralGetterAgreesWithNode(test *testing.T) {
	test.Parallel()
	neverReadAgreesWithNode(test, "getter.ts", "circle 2 square\n")
}

// Ruling: Adamic.md#shapes.never-value-trap.
func TestNeverReadOpenEnumInRangeAgreesWithNode(test *testing.T) {
	test.Parallel()
	neverReadAgreesWithNode(test, "enum_in_range.ts", "a b\n")
}

// neverReadAgreesWithNode holds testdata/never_read/name, which Node runs to stdout, to Node on the
// sanitized build, the release build and the JavaScript backend.
func neverReadAgreesWithNode(test *testing.T, name, stdout string) {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/never_read", name))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	want := onNode(test, path)
	if want.exitCode != 0 || string(want.stdout) != stdout {
		test.Fatalf(
			"Node must print %q: exit %d, stdout %q, stderr %q",
			stdout,
			want.exitCode,
			want.stdout,
			want.stderr,
		)
	}
	sanitized, _ := natively(test, program)
	for backend, got := range map[string]run{
		"native":     sanitized,
		"release":    released(test, program),
		"javascript": onJavaScriptBackend(test, program),
	} {
		if difference := disagreement(want, got); difference != "" {
			test.Errorf(
				"%s: %s; exit %d, stdout %q, stderr %q",
				backend,
				difference,
				got.exitCode,
				got.stdout,
				got.stderr,
			)
		}
	}
}

// The same switch handed a shape whose numeric enum tag lies (never_read/lie.ts): since #egmxf20, the lie
// never reaches the switch. `{ kind }` with kind a whole open Kind goes into a Shape only by tsc
// decomposing the union, and that's refused at the value written into the tag slot, at 33:30, before
// anything runs. Every other road a probe tried for a lying tag into the union stops too (a cast to the
// union or to a member, a generic wrapper, a spread, a conditional, a return, a parameter, an array's
// element: #egmxf20's comments), so the never read's trap is defense in depth with no lowerable lie in
// front of it. trusted.ts holds it never firing on valid input. A whole open enum switched on directly
// keeps its own trap, held by enums_open_test.go.
// Ruling: Adamic.md#shapes.never-value-trap.
func TestNeverReadLieIsRefusedAtTheSlot(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/never_read/lie.ts"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	_, loweredError := lowered(test, path)
	var refused *lower.Refused
	if !errors.As(loweredError, &refused) ||
		!strings.Contains(loweredError.Error(), "enum member slot") ||
		!strings.Contains(loweredError.Error(), "lie.ts:33:30:") {
		test.Fatalf("want an enum member slot refused at lie.ts:33:30, got %v", loweredError)
	}
}
