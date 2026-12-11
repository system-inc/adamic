package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// o[k] = v on a fixed object, k a finite union of the object's own field names (#13p3y0c): each program in
// testdata/finite_keyed_write agrees with Node natively, sanitized and on the JavaScript backend, and leaks
// nothing (generatorAgrees). The receiver, then the key, then the value run once each, in that order,
// before the store, which writes the field the key names as o.name = v writes it, a class's fields where
// its layout puts them, strings the program builds let go of when replaced, and a value held two ways
// fitted by each arm to its own field. The mutants are in testdata/finite_keyed_write/mutants.md.
func TestFiniteKeyedWritesAgreeWithNode(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/finite_keyed_write"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".a") {
			continue
		}
		programs++
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			generatorAgrees(test, directory+"/"+entry.Name())
		})
	}
	if programs != 8 {
		test.Fatalf(
			"%d programs in %s, want 8: a program added or removed needs this count changed with it",
			programs,
			directory,
		)
	}
}

// finiteKeyedWriteStops is where each program in testdata/finite_keyed_write_stops stops, and in what
// words: refused is a Refused, otherwise a NotYet, at line of the program. A keyed program with a twin is
// Adamic's condition on #13p3y0c, that each arm is judged exactly as the plain o.f = v it stands for: the
// twin is that named write, which stops today, and the keyed one must stop in the twin's own words, read
// off the twin's lowering, not off this table. A row whose what is empty is a twin pair judged by the
// refusal registry against the one field the twin names (#13p3y0c, Lower's must): the keyed write must
// stop by the twin's kind and rule (a refusal's fix), read off the twin, and the table holds only where it
// stops. Its words may name the union key's write type, the named fields' types intersected, where the
// registry judged that too; nominal_keyed.a is the one whose rule the intersection hides, so only judging
// each named field as its own slot refuses it. coalesce.a, literal_key.a, or_temporary.a and
// tsc_custom_levels.a are tsc's shape and its probes: past #7n03qzg's no-optional-widening, their arm meets
// the absent optional field {} left out, as customLevels.Low = x would. checked_view_keyed.a has no twin
// since Rule C (#2msw6t8): its plain write, checked_view_named.a, is admitted at the view by a source-slot
// certificate that doesn't reach a keyed write, so the keyed one keeps the view's stop, the stricter. That
// stop is held until the write's statement lowers (#5qx6qv4), so in .a the cast before it, refused as the
// plain program's is, answers first. Its row names its plain write as stricterThan: where the two rows part, the keyed
// program must still stop whenever the plain one does, so a change that loosens the keyed write past the plain one goes
// red here even if its own row is edited to match (Adamic's ask on #13p3y0c).
var finiteKeyedWriteStops = []struct {
	name         string
	refused      bool
	line         int
	what         string
	twin         string
	stricterThan string
}{
	{"accessor_keyed.a", false, 14, "a computed key without an own data field", "", ""},
	{
		"absent_optional_keyed.a",
		false,
		12,
		"writing a possibly absent optional own field, where a value reaching it is built as State without pending",
		"absent_optional_named.a",
		"",
	},
	{
		"absent_optional_named.a",
		false,
		10,
		"writing a possibly absent optional own field, where a value reaching it is built as State without pending",
		"",
		"",
	},
	{
		"checked_view_keyed.a",
		true,
		17,
		"a downcast from Base to Box in .a whose checks no proof erases",
		"",
		"checked_view_named.a",
	},
	{"checked_view_named.a", true, 15, "a downcast from Base to Box in .a whose checks no proof erases", "", ""},
	{
		"coalesce.a",
		false,
		9,
		"writing a possibly absent optional own field, where what reaches its receiver isn't known",
		"",
		"",
	},
	{"index_signature_union.a", false, 15, "a computed field write to an object with an index signature", "", ""},
	{"invariance_keyed.a", false, 16, "", "invariance_named.a", ""},
	{"invariance_named.a", false, 16, "", "", ""},
	{
		"literal_key.a",
		false,
		10,
		"writing a possibly absent optional own field, where what reaches its receiver isn't known",
		"",
		"",
	},
	{"nominal_keyed.a", false, 25, "", "nominal_named.a", ""},
	{"nominal_named.a", false, 25, "", "", ""},
	{"optional_widening_keyed.a", false, 15, "", "optional_widening_named.a", ""},
	{"optional_widening_named.a", false, 15, "", "", ""},
	{
		"or_temporary.a",
		false,
		10,
		"writing a possibly absent optional own field, where what reaches its receiver isn't known",
		"",
		"",
	},
	{"placeholder_keyed.a", false, 8, "a placeholder reset without a represented variable or field slot", "", ""},
	{"readonly_constructor.a", false, 8, "a computed write to readonly field Low", "", ""},
	{"receiver_alternatives.a", false, 15, "a computed field stored differently across receiver alternatives", "", ""},
	{
		"tsc_custom_levels.a",
		false,
		18,
		"writing a possibly absent optional own field, where what reaches its receiver isn't known",
		"",
		"",
	},
	{
		"value_held_differently.a",
		false,
		10,
		"a computed field write whose value isn't held as every named field is",
		"",
		"",
	},
	{"void_widening_keyed.a", false, 8, "", "void_widening_named.a", ""},
	{"void_widening_named.a", false, 8, "", "", ""},
}

// Each program Node runs to the end stops at lowering where the table says, in its words, and a keyed
// program in its twin's. The directory holds exactly the table's programs, so a new stop gets a row.
func TestFiniteKeyedWriteStops(test *testing.T) {
	test.Parallel()
	directory := "go/tests/oracle/testdata/finite_keyed_write_stops"
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	rows := map[string]bool{}
	for _, row := range finiteKeyedWriteStops {
		rows[row.name] = true
	}
	programs := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".a") {
			continue
		}
		programs++
		if !rows[entry.Name()] {
			test.Errorf("%s/%s has no row in finiteKeyedWriteStops", directory, entry.Name())
		}
	}
	if programs != len(finiteKeyedWriteStops) {
		test.Fatalf("%d programs in %s, want the table's %d", programs, directory, len(finiteKeyedWriteStops))
	}
	// stop lowers one program, which must stop, and gives the stop's kind, where and what.
	stop := func(test *testing.T, name string) (bool, string, string, string) {
		test.Helper()
		path, absolutePathError := filepath.Abs(filepath.Join(repository, directory, name))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		if truth := onNode(test, path); truth.exitCode != 0 || len(truth.stderr) != 0 {
			test.Fatalf("Node: exit %d, stderr %q", truth.exitCode, truth.stderr)
		}
		_, loweredError := lowered(test, path)
		var notYet *lower.NotYet
		var refused *lower.Refused
		switch {
		case errors.As(loweredError, &notYet):
			return false, notYet.Where, notYet.What, ""
		case errors.As(loweredError, &refused):
			return true, refused.Where, refused.What, refused.Fix
		}
		test.Fatalf("want a stop, got %v", loweredError)
		return false, "", "", ""
	}
	for _, row := range finiteKeyedWriteStops {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			refused, where, what, fix := stop(test, row.name)
			kind := map[bool]string{false: "NotYet", true: "Refused"}
			if !strings.Contains(where, row.name+":"+strconv.Itoa(row.line)+":") ||
				(row.what != "" && (refused != row.refused || what != row.what)) {
				test.Fatalf(
					"stopped by %s at %s: %q; want %s at %s:%d: %q",
					kind[refused],
					where,
					what,
					kind[row.refused],
					row.name,
					row.line,
					row.what,
				)
			}
			if row.stricterThan != "" {
				// stop fails the test unless the plain program stops too, so the keyed one, which stopped
				// above, can never lower where the plain one is stopped.
				_, plainWhere, plainWhat, _ := stop(test, row.stricterThan)
				test.Logf("%s, %q, at least as strict as %s, %q", where, what, plainWhere, plainWhat)
			}
			if row.twin == "" {
				return
			}
			twinRefused, twinWhere, twinWhat, twinFix := stop(test, row.twin)
			if row.what == "" {
				if twinRefused != refused || twinFix != fix {
					test.Fatalf(
						"the keyed write stopped by %s, %q (%s), and its named twin by %s at %s, %q (%s): each arm must be judged by the rule the named write is",
						kind[refused],
						what,
						fix,
						kind[twinRefused],
						twinWhere,
						twinWhat,
						twinFix,
					)
				}
				test.Logf("%s, %q, and its twin %s, %q, both by %q", where, what, twinWhere, twinWhat, fix)
				return
			}
			if twinRefused != refused || twinWhat != what {
				test.Fatalf(
					"the keyed write stopped by %s, %q, and its named twin by %s at %s, %q: each arm must be judged as the named write is",
					kind[refused],
					what,
					kind[twinRefused],
					twinWhere,
					twinWhat,
				)
			}
			test.Logf("%s and its twin %s: %q", where, twinWhere, what)
		})
	}
}
