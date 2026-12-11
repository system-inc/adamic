package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// Adamic.md#shapes.optional-widening-end-state's first slice (#0b9xqhh): in .ts, a relation whose only failure under
// the hiding rule is an optional field of the target absent from a structural source crosses as an untagged checked
// view of the slot's type (go/compiler/lower/lowering_relation_views.go), where rule 3300 refused it before. Each
// program is held to Node, and its row says what it shows:
//
//   - agrees: it lowers, and release native, sanitized native and the JavaScript backend print what Node
//     prints: the four relation sites (argument, initializer, return, assignment), each reading an absent and
//     a present field, Language's road 3 read through Target and through a second type (a read #zpzm9ta
//     checks where it's made), road 4's Target | undefined widening, and the honest twin of each of Compiler's
//     probes;
//   - panics: it lowers, prints what Node prints up to a checked read the lie fails, and stops there with exit
//     70 and the read's message on every backend, where Node prints on: Language's roads 2 (with the alias's
//     label required) and 5, Lower's nested union row, Compiler's probes (a generic body read through Target
//     for both instantiations, an optional chain's operand, an optional method's argument, a template span's
//     call and a nested call), Compiler's two fields hidden at two depths, and the generic body lowered twice,
//     whose second instantiation's read through a second type #zpzm9ta checks;
//   - stops: it doesn't lower, and the stop holds text: Language's road 1 (the getter, stopped before any read),
//     road 2 with the alias's label optional (its write NotYet, waiting on :73), road 4's lie
//     (refused at the alias that writes it), the shorthand this slice can't view (refused by shorthand itself in
//     rule 3300's words), the relation no lowering meets (refused by the post-pass in those words) and the .a
//     twin (refused by rule 3300 as before).
//
// The second slice adds three shapes, each with its rows: an array going into a readonly array, viewed by its
// element pair (agreeing, an absent read, a lie and its twin; spread, JSON.stringify, Object.keys, values and
// entries, String, a template and for...in of an element each stopping; the in operator and hasOwnProperty,
// which test presence, agreeing with the lie in place; and a mutable target array still refused in rule
// 3300's words); a generic call's
// argument judged at the call's resolved slot (an explicit append<Target>'s lie, a T inferred from the
// argument alone, a relation in a generic body, refused; checker.ts:19948's inferred append, whose T is
// Source, is #4ysqm2m's write, pinned in generic_slot_hiding); and nullable on both sides
// (moduleNameResolver.ts:140's shape, its lie, and a control whose sides are held differently, refused).
//
// The fixtures sit in a directory of their own, since the flow and fresh corpora lower every program at
// testdata's top level. Mutants (go/compiler/lower/relation_views.mutants.md): checkRelationViewsTaken removed
// lowers never_lowered.ts, and with shorthand's own refusal removed too, lowers shorthand.ts and reads its
// label raw; the entry deleted when it's taken leaves lowered_twice.ts's second instantiation unviewed, so its
// read through Seen is raw and never stops; the .ts condition dropped lowers adamic_twin.a. Each turns its row red.
// The rows are three tests, one a kind, so no one test builds every program on three backends.
const relationViewsDirectory = "go/tests/oracle/testdata/relation_views"

type relationViewRow struct{ kind, stdout, detail string }

var relationViewRows = map[string]relationViewRow{
	"argument.ts":             {kind: "agrees"},
	"initializer.ts":          {kind: "agrees"},
	"return.ts":               {kind: "agrees"},
	"assignment.ts":           {kind: "agrees"},
	"road3_containers.ts":     {kind: "agrees"},
	"road3_other_type.ts":     {kind: "agrees"},
	"road4_undefined_slot.ts": {kind: "agrees"},
	"road2_required_alias.ts": {
		kind:   "panics",
		stdout: "first\n",
		detail: "adamic: panic: field read failed: target.label",
	},
	"road5_nested_two_deep.ts": {
		kind:   "panics",
		stdout: "absent\ntwo\n",
		detail: "adamic: panic: field read failed: target.inner",
	},
	"nested_union.ts": {kind: "panics", stdout: "absent\n2\n", detail: "adamic: panic: field read failed:"},
	// Compiler's probes on #0b9xqhh, each a relation site lowered through value, with its honest twin.
	"generic_two_instantiations.ts": {
		kind:   "panics",
		stdout: "one\n",
		detail: "adamic: panic: field read failed: fromString.label",
	},
	"generic_two_instantiations_honest.ts": {kind: "agrees"},
	"optional_chain_operand.ts": {
		kind:   "panics",
		stdout: "one\n1\n",
		detail: "adamic: panic: field read failed: target.label",
	},
	"optional_chain_operand_honest.ts": {kind: "agrees"},
	"optional_method_argument.ts": {
		kind:   "panics",
		stdout: "one\n",
		detail: "adamic: panic: field read failed: target.label",
	},
	"optional_method_argument_honest.ts": {kind: "agrees"},
	"template_span_argument.ts": {
		kind:   "panics",
		stdout: "first: one\n",
		detail: "adamic: panic: field read failed: target.label",
	},
	"template_span_argument_honest.ts": {kind: "agrees"},
	"nested_call_argument.ts": {
		kind:   "panics",
		stdout: "[one]\n",
		detail: "adamic: panic: field read failed: target.label",
	},
	"nested_call_argument_honest.ts": {kind: "agrees"},
	// Compiler's should: two hidden fields at two depths, each asserted registered. The lying read of note
	// is its first, and its panic names the read through inner.
	"two_hidden_depths.ts": {
		kind:   "panics",
		stdout: "first\none\na\n",
		detail: "adamic: panic: field read failed: target.inner",
	},
	"two_hidden_depths_honest.ts": {kind: "agrees"},
	// The second instantiation's lie, read through Seen, stops at that read, checked where it's made (#zpzm9ta).
	"lowered_twice.ts": {kind: "panics", stdout: "absent\n", detail: "adamic: panic: field read failed: seen.label"},
	"road1_getter.ts":  {kind: "stops", detail: "stage 0 can't lower a getter in a checked field contract yet"},
	// Waits on :73 (#x0nd1mh): the wider alias's optional label can't be written until its certificate covers it.
	"road2_wider_alias.ts": {kind: "stops", detail: relationViewsDirectory +
		"/road2_wider_alias.ts:24:5: stage 0 can't lower writing a possibly absent optional own field yet"},
	"road4_undefined_lie.ts": {
		kind:   "stops",
		detail: "Adamic 0.1 refuses a value of type Holder seen as LooseHolder, which can write",
	},
	"shorthand.ts": {kind: "stops", detail: relationViewsDirectory +
		"/shorthand.ts:21:20: Adamic 0.1 refuses optional property label in Target absent from structural source Source, which can hide fields; declare label on the source type, or build a fresh object with known fields (adamic/no-optional-widening)"},
	"never_lowered.ts": {kind: "stops", detail: relationViewsDirectory +
		"/never_lowered.ts:14:28: Adamic 0.1 refuses optional property label in Target absent from structural source Source, which can hide fields; declare label on the source type, or build a fresh object with known fields (adamic/no-optional-widening)"},
	"adamic_twin.a": {kind: "stops", detail: relationViewsDirectory +
		"/adamic_twin.a:17:22: Adamic 0.1 refuses optional property label in Target absent from structural source Source, which can hide fields; declare label on the source type, or build a fresh object with known fields (adamic/no-optional-widening)"},
	// The second slice (go/compiler/lower/relation_views.mutants.md, mutants (h) to (j)). Containers: an array
	// going into a readonly array is viewed by its element pair, and a whole-object reader of an element stops.
	"container_readonly.ts": {kind: "agrees"},
	"container_absent.ts":   {kind: "agrees"},
	"container_lie.ts": {
		kind:   "panics",
		stdout: "one\n",
		detail: "adamic: panic: field read failed: target.label",
	},
	"container_lie_honest.ts": {kind: "agrees"},
	"container_spread.ts": {
		kind:   "stops",
		detail: "stage 0 can't lower a whole-object copy of a value of checked view type Target yet",
	},
	"container_stringify.ts": {
		kind:   "stops",
		detail: "stage 0 can't lower a checked view's array read through JSON.stringify (not checked yet) yet",
	},
	"container_keys.ts": {
		kind:   "stops",
		detail: "stage 0 can't lower a checked view's array read through Object.keys (not checked yet) yet",
	},
	"container_mutable.ts": {kind: "stops", detail: relationViewsDirectory +
		"/container_mutable.ts:16:26: Adamic 0.1 refuses optional property label in Target absent from structural source Source, which can hide fields; declare label on the source type, or build a fresh object with known fields (adamic/no-optional-widening)"},
	// A generic call's argument, judged at the call's resolved slot.
	"generic_explicit_lie.ts": {
		kind:   "panics",
		stdout: "absent\n",
		detail: "adamic: panic: field read failed: target.label",
	},
	"generic_inferred_value.ts": {
		kind:   "panics",
		stdout: "one\n",
		detail: "adamic: panic: field read failed: target.label",
	},
	"generic_inferred_alone.ts": {kind: "agrees"},
	"generic_called.ts": {kind: "stops", detail: relationViewsDirectory +
		"/generic_called.ts:20:17: Adamic 0.1 refuses optional property label in Box<Tag> absent from structural source Plain<Tag>, which can hide fields; declare label on the source type, or build a fresh object with known fields (adamic/no-optional-widening)"},
	"generic_deferred.ts": {kind: "stops", detail: relationViewsDirectory +
		"/generic_deferred.ts:19:17: Adamic 0.1 refuses optional property label in Box<Tag> absent from structural source Plain<Tag>, which can hide fields; declare label on the source type, or build a fresh object with known fields (adamic/no-optional-widening)"},
	// Nullable on both sides, each held as one nullable pointer.
	"nullable_both.ts": {kind: "agrees"},
	"nullable_both_lie.ts": {
		kind:   "panics",
		stdout: "none\none\n",
		detail: "adamic: panic: field read failed: target.label",
	},
	"nullable_control.ts": {kind: "stops", detail: relationViewsDirectory +
		"/nullable_control.ts:22:18: Adamic 0.1 refuses optional property label in Target absent from structural source Source, which can hide fields; declare label on the source type, or build a fresh object with known fields (adamic/no-optional-widening)"},
	// Lower's condition 2, the rest of the whole-object readers of an element of a relation-viewed array
	// (relation_views.mutants.md's table): each stops, but the in operator and hasOwnProperty, which read
	// the element's own presence and no field's value, so they print what Node prints, the lie included.
	"element_template.ts": {kind: "stops", detail: relationViewsDirectory +
		"/element_template.ts:18:20: stage 0 can't lower a template interpolating an object, an array, a map, a function or undefined yet"},
	"element_string.ts": {kind: "stops", detail: relationViewsDirectory +
		"/element_string.ts:18:24: stage 0 can't lower String conversion of an object, array, map or function (ToPrimitive is not lowered) yet"},
	"element_for_in.ts": {kind: "stops", detail: relationViewsDirectory +
		"/element_for_in.ts:18:22: stage 0 can't lower for...in without a proven fixed plain-object origin (arrays, prototypes and absent synthetic fields cannot be enumerated soundly) yet"},
	"element_values.ts": {kind: "stops", detail: relationViewsDirectory +
		"/element_values.ts:18:24: Adamic 0.1 refuses Object.values; tsc's result must have one homogeneous number, string or boolean value type; any and widened field views are unsound"},
	"element_entries.ts": {kind: "stops", detail: relationViewsDirectory +
		"/element_entries.ts:18:24: Adamic 0.1 refuses Object.entries; tsc's result must have one homogeneous number, string or boolean value type; any and widened field views are unsound"},
	"element_in.ts":      {kind: "agrees"},
	"element_has_own.ts": {kind: "agrees"},
}

// Ruling: Adamic.md#shapes.optional-widening-end-state.
func TestRelationViewsAgreeWithNode(test *testing.T) {
	test.Parallel()
	relationViewsOfKind(test, "agrees", func(test *testing.T, path string, _ relationViewRow) {
		loomViewsDAgrees(test, path)
	})
}

// Ruling: Adamic.md#shapes.optional-widening-end-state.
func TestRelationViewsPanicAtTheRead(test *testing.T) {
	test.Parallel()
	relationViewsOfKind(test, "panics", func(test *testing.T, path string, row relationViewRow) {
		absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		program, loweredError := lowered(test, absolute)
		if loweredError != nil {
			test.Fatalf("Lower: %v", loweredError)
		}
		panicsAtTheRead(test, absolute, program, row.stdout, row.detail)
	})
}

// panicsAtTheRead holds a lowered program whose lie fails a checked read
// (Adamic.md#shapes.optional-widening-end-state): Node runs it to the end with exit 0 and prints past stdout, and
// release native, sanitized native and the JavaScript backend each print stdout, what Node printed before the read,
// then stop at the read with exit 70 and a panic line holding words. TestLogicalAssignmentViewsArePinned,
// TestCastSlotHiding and TestConstraintRelationSites hold their moved pins with it too.
func panicsAtTheRead(test *testing.T, absolute string, program *ir.Program, stdout, words string) {
	test.Helper()
	truth := onNode(test, absolute)
	if truth.exitCode != 0 || !strings.HasPrefix(string(truth.stdout), stdout) || len(truth.stdout) == len(stdout) {
		test.Fatalf("source Node: exit %d, stdout %q: want it to print past %q", truth.exitCode, truth.stdout, stdout)
	}
	sanitized, _ := nativelyUncached(test, program)
	for backend, got := range map[string]run{
		"native":     releasedUncached(test, program),
		"sanitized":  sanitized,
		"javascript": onJavaScriptBackend(test, program),
	} {
		if got.exitCode != 70 || string(got.stdout) != stdout || !strings.Contains(string(got.stderr), words) {
			test.Errorf(
				"%s: exit %d, stdout %q, stderr %q: want exit 70, stdout %q, stderr holding %q",
				backend,
				got.exitCode,
				got.stdout,
				got.stderr,
				stdout,
				words,
			)
		}
	}
}

// panicsStop is a .stop file's form for a pin whose outcome is panicsAtTheRead's: its first line is
// "panics", and its second the words the panic line holds. The program stops at its first read of the lie,
// before it prints anything. It says whether expected is that form, and gives the words.
func panicsStop(expected string) (string, bool) {
	first, words, _ := strings.Cut(strings.TrimSpace(expected), "\n")
	return words, first == "panics"
}

// Ruling: Adamic.md#shapes.optional-widening-end-state.
func TestRelationViewsStop(test *testing.T) {
	test.Parallel()
	relationViewsOfKind(test, "stops", func(test *testing.T, path string, row relationViewRow) {
		absolute, absolutePathError := filepath.Abs(filepath.Join(repository, path))
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		_, loweredError := lowered(test, absolute)
		if loweredError == nil {
			test.Fatalf("lowered, want a stop holding %q", row.detail)
		}
		if got := strings.ReplaceAll(
			loweredError.Error(),
			strings.TrimSuffix(absolute, path),
			"",
		); !strings.Contains(got, row.detail) {
			test.Fatalf("stop: got %q, want one holding %q", got, row.detail)
		}
	})
}

// relationViewsOfKind runs check on each program of the directory whose row is of kind, and fails on a
// program with no row or a row with no program, so one lost from the directory can't shrink the walk.
func relationViewsOfKind(test *testing.T, kind string, check func(test *testing.T, path string, row relationViewRow)) {
	test.Helper()
	entries, readDirectoryError := os.ReadDir(filepath.Join(repository, relationViewsDirectory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	programs := 0
	for _, entry := range entries {
		if extension := filepath.Ext(entry.Name()); extension != ".a" && extension != ".ts" {
			continue
		}
		programs++
		row, listed := relationViewRows[entry.Name()]
		if !listed {
			test.Errorf("%s has no row: say what it shows", entry.Name())
			continue
		}
		if row.kind != kind {
			continue
		}
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			check(test, relationViewsDirectory+"/"+entry.Name(), row)
		})
	}
	if programs != len(relationViewRows) {
		test.Fatalf("found %d programs, want %d", programs, len(relationViewRows))
	}
}
