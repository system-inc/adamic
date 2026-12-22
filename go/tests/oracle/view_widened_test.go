package oracle

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/lower"
)

// A checked view's fields are checked at a read under the view's receiver type, and a value the view admitted can be
// seen as another type after, so const h: HasText = l; h.text read a lying layout's text raw: on e3e7dc1f, Node
// printed 5 for view_widened.ts, release native segfaulted and sanitized native died in AddressSanitizer, while the
// JavaScript backend printed 5 as Node does. The same held on every road Language found (#80cs7rz): an array element,
// a Map value, a closure capture, a parameter, a return, an object field, destructuring, a template, a conditional's
// arm, a class field and satisfies, and a ?. read and a method read through the wider type besides, the same with a
// checked predicate as the entry instead of the cast, through a type written inline, and for the value a checked read
// takes out of a viewed one. #80cs7rz held each NotYet at the read. #zpzm9ta checks the read where it's made instead,
// by name against the read's own declared type (go/compiler/lower/lowering_view_widened.go), so each road lowers and
// its lie stops at that read with the located failure, the same message and exit 70 on sanitized native, release native
// and JavaScript, where Node prints the field. So does a widened read of what a widened read returned, h.parent.label,
// with the lie one level down: it stops at the second read, where the lie is. A method read through the wider type
// stays NotYet in its own words, since a method read keeps its view only where readiness certifies the callable. No
// road here has an honest twin. The fixtures stay in reland_refused, since the flow and fresh corpora hold every
// program in testdata to Node, and these stop where Node runs on. Mutants: Program.CheckedRead not answering for
// WidenedReads, so readiness strips each marked read's view, or checkViewWidenedReads returning nil at once; with
// either applied this test goes red at every lowering road, and ADAMIC_VIEW_WIDENED_MUTANT=1 holds the mutant's
// programs to Node on sanitized and release native instead, to show the crash the check holds back.
// Ruling: Adamic.md#casts.view-checked-everywhere.
func TestViewWidenedReadIsChecked(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ file, node, read, notYet string }{
		{"view_widened.ts", "5\n", "h.text", ""},
		{"view_widened_array.ts", "5\n", "h.text", ""},
		{"view_widened_map.ts", "5\n", "h.text", ""},
		{"view_widened_closure.ts", "5\n", "h.text", ""},
		{"view_widened_parameter.ts", "5\n", "x.text", ""},
		{"view_widened_return.ts", "5\n", "h.text", ""},
		{"view_widened_field.ts", "5\n", "b.item.text", ""},
		// A destructuring names the field it reads, not the receiver.
		{"view_widened_destructure.ts", "5\n", "text (field text)", ""},
		{"view_widened_template.ts", "t=5\n", "h.text", ""},
		{"view_widened_conditional.ts", "5\n", "h.text", ""},
		{"view_widened_class_field.ts", "5\n", "this.h.text", ""},
		{"view_widened_satisfies.ts", "5\n", "h2.text", ""},
		{"view_widened_optional.ts", "5\n", "h?.text", ""},
		// Node throws calling the lying say, a number. A method read keeps its view only where readiness certifies
		// the callable, so marking it would let it through unchecked, and it stays NotYet.
		{
			"view_widened_method.ts",
			"",
			"",
			"17:21: stage 0 can't lower a read of method say through type Says, which may hold a checked view's value",
		},
		// A type written inline at the widening: no view covers it, so only this rule sees the read.
		{"view_widened_anonymous.ts", "5\n", "r.text", ""},
		// The value inside a viewed value, which a checked read of o.inner takes out.
		{"view_widened_inner.ts", "5\n", "h.text", ""},
		{"view_widened_inner_parameter.ts", "5\n", "x.text", ""},
		// A widened read of an aggregate field, then a read of a field of what it returned: the first read's value is
		// weighed as inside a viewed value, so the second is checked too, and the lie one level down stops there.
		{"view_widened_nested.ts", "5\n", "h.parent.label", ""},
		// A predicate admits the value with no CheckedCast: it enters where isLit(n) narrows n.
		{"view_widened_predicate.ts", "5\n", "h.text", ""},
		{"view_widened_predicate_array.ts", "5\n", "h.text", ""},
		{"view_widened_predicate_parameter.ts", "5\n", "x.text", ""},
		{"view_widened_predicate_closure.ts", "5\n", "h.text", ""},
		{"view_widened_predicate_field.ts", "5\n", "b.item.text", ""},
		{"view_widened_predicate_anonymous.ts", "5\n", "r.text", ""},
		// Language's attacks on the premise (#zpzm9ta, J-2zfphry): a generic reader's parameter, never seen as a view
		// where it's declared, and a read whose result is used as a key, not as a field.
		{"view_widened_generic.ts", "5\n", "x.text", ""},
		{"view_widened_record_key.ts", "five\n", "h.text", ""},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/reland_refused", probe.file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if probe.node == "" {
				if truth.exitCode == 0 || !strings.Contains(string(truth.stderr), "is not a function") {
					test.Fatalf(
						"source Node: exit %d, stdout %q, stderr %q",
						truth.exitCode,
						truth.stdout,
						truth.stderr,
					)
				}
			} else if disagreement(run{stdout: []byte(probe.node)}, truth) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			if probe.notYet != "" {
				if os.Getenv("ADAMIC_VIEW_WIDENED_MUTANT") == "1" {
					test.Skip(
						"the method read is NotYet by its own rule, which the mutant that strips a marked read's view keeps",
					)
				}
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) ||
					!strings.Contains(loweredError.Error(), probe.file+":"+probe.notYet) {
					test.Fatalf("want %q, got %v", probe.notYet, loweredError)
				}
				return
			}
			if loweredError != nil {
				test.Fatalf("want the widened read lowered as a checked read, got %v", loweredError)
			}
			failed := "field read failed: " + probe.read + " is not a string; expected string, found number"
			if os.Getenv("ADAMIC_VIEW_WIDENED_MUTANT") == "1" {
				native, _ := nativelyUncached(test, program)
				for name, got := range map[string]run{"native": native, "release": releasedUncached(test, program)} {
					if disagreement(truth, got) == "" || strings.Contains(string(got.stderr), failed) {
						test.Fatalf(
							"the mutant's %s program agrees with Node or still stops at the check: %+v",
							name,
							got,
						)
					}
					test.Logf(
						"mutant admits it: %s exit %d, stdout %q, stderr %q where Node prints %q",
						name,
						got.exitCode,
						got.stdout,
						got.stderr,
						truth.stdout,
					)
				}
				return
			}
			stopsAtFieldRead(test, program, "", failed)
		})
	}
}

// stopsAtFieldRead runs a lowered program on sanitized native, release native and the JavaScript backend, and fails
// t unless each exits 70 having printed stdout, with the located field-read failure as its whole stderr.
func stopsAtFieldRead(test *testing.T, program *ir.Program, stdout, failed string) {
	test.Helper()
	want := run{exitCode: 70, stdout: []byte(stdout), stderr: []byte("adamic: panic: " + failed + "\n")}
	native, _ := natively(test, program)
	for name, got := range map[string]run{
		"native":     native,
		"release":    released(test, program),
		"javascript": onJavaScriptBackend(test, program),
	} {
		if problem := disagreement(want, got); problem != "" {
			test.Errorf(
				"%s: %s: want exit 70, stdout %q and %q, got exit %d, stdout %q, stderr %q",
				name,
				problem,
				stdout,
				failed,
				got.exitCode,
				got.stdout,
				got.stderr,
			)
		}
	}
}

// The other roads of the lying value already hold, and stay as they are. A read through Lit itself, a closure over
// the Lit and a generic instantiated at Lit stop with the located field-read failure on every backend. `in`,
// Object.keys and hasOwnProperty read no field's value, and a read through Node of a field Node already held (the
// source's own pos) reads what the source guaranteed: each lowers and agrees with Node, and so does JSON.stringify,
// which prints the allocation by its own slots' representation bytes (json_objects.c, #d9ep7de). The other
// whole-object readers (Object.values and Object.entries, String and a template of the object), element access and
// for-in, and Object.hasOwn stop before they lower, at those rules. A getter in the contract that only an interface
// declares is on no allocation, so it refuses nothing (#c7w6j0y), and the read through it stops at the widened read's
// own rule: a checked read looks only at data slots, so where a getter may answer the name it stays NotYet in the
// getter's words (#zpzm9ta).
// Ruling: Adamic.md#casts.view-checked-everywhere.
func TestViewWidenedRoadsHeld(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ file, failed string }{
		{"view_widened_held_direct.ts", "field read failed: l.text is not a string; expected string, found number"},
		{"view_widened_held_closure.ts", "field read failed: l.text is not a string; expected string, found number"},
		{"view_widened_held_generic.ts", "field read failed: x.text is not a string; expected string, found number"},
		{"view_widened_held_in.ts", ""},
		{"view_widened_held_upcast.ts", ""},
		{"view_widened_held_keys.ts", ""},
		{"view_widened_held_has_own_property.ts", ""},
		{"view_widened_held_json.ts", ""},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/reland_refused", probe.file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("want it lowered, got %v", loweredError)
			}
			if probe.failed != "" {
				stopsAtFieldRead(test, program, "", probe.failed)
				return
			}
			native, _ := natively(test, program)
			for name, got := range map[string]run{
				"native":     native,
				"release":    released(test, program),
				"javascript": onJavaScriptBackend(test, program),
			} {
				if problem := disagreement(truth, got); problem != "" {
					test.Fatalf(
						"%s: %s: exit %d, stdout %q, stderr %q",
						name,
						problem,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
		})
	}
	for _, probe := range []struct{ file, at, what string }{
		{"view_widened_held_values.ts", "17:28", "refuses Object.values"},
		{"view_widened_held_entries.ts", "17:29", "refuses Object.entries"},
		{"view_widened_held_string.ts", "16:28", "String conversion of an object"},
		{"view_widened_held_template_object.ts", "16:26", "a template interpolating an object"},
		{"view_widened_held_element.ts", "17:21", "view member read by element access is not yet checked"},
		{"view_widened_held_for_in.ts", "17:39", "view member read by element access is not yet checked"},
		{"view_widened_held_has_own.ts", "17:42", "Object.hasOwn on a shape not proven by a plain literal"},
		{
			"view_widened_held_getter.ts",
			"20:21",
			"a read of field text through type TextGetter, which may hold a checked view's value, where a getter named text may answer it",
		},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/reland_refused", probe.file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			_, loweredError := lowered(test, path)
			if loweredError == nil ||
				!strings.Contains(loweredError.Error(), probe.file+":"+probe.at) ||
				!strings.Contains(loweredError.Error(), probe.what) {
				test.Fatalf("want it refused at %s, got %v", probe.at, loweredError)
			}
		})
	}
}

// A read through a wider type of a value no view touched is honest. Beside a view of another value, a widened local,
// a parameter and the source's own tag test and fields lower and agree with Node, on sanitized and release native as
// well as JavaScript, which can't see this class of hole. With no view in the program, an array element and a Map
// value read through the wider type do too, and so do the honest spreads into a copy that is later cast, whose source
// no cast reached (#yq6fkp5's over-refusal, fixed on its base). So does an honest array element read beside a view,
// which #80cs7rz failed closed since the element's reach is unknown: #zpzm9ta checks that read where it's made, and
// an honest element passes the check.
// Ruling: Adamic.md#casts.view-checked-everywhere.
func TestHonestWidenedReadAgrees(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, node string }{
		{"beside a view", `interface Node { readonly kind: number; readonly pos: number; }
interface Lit extends Node { readonly kind: 9; readonly text: string; }
interface HasText { readonly text: string; }
function show(n: Node): void { if (n.kind === 9) { const l = n as Lit; console.log(l.text); } console.log(String(n.pos)); }
const honest: HasText = { text: "plain" };
console.log(honest.text);
function textOf(x: HasText): string { return x.text; }
console.log(textOf({ text: "param" }));
const real = { kind: 9, pos: 2, text: "real" };
show(real);
`, "plain\nparam\nreal\n2\n"},
		{"without a view", `interface HasText { readonly text: string; }
interface Lit { readonly kind: 9; readonly text: string; }
const l: Lit = { kind: 9, text: "lit" };
const h: HasText = l;
console.log(h.text);
const xs: HasText[] = [l];
for (const x of xs) console.log(x.text);
const m = new Map<string, HasText>([["k", l]]);
const g = m.get("k");
console.log(g === undefined ? "none" : g.text);
`, "lit\nlit\nlit\n"},
		{"an honest encodeJson beside a view", `import { encodeJson } from 'adamic';
interface Node { readonly kind: number; readonly pos: number; }
interface Lit extends Node { readonly kind: 9; readonly text: string; }
interface HasText { readonly text: string; }
function show(n: Node): void { if (n.kind === 9) { const l = n as Lit; console.log(l.text); } }
const honest: HasText = { text: "plain" };
console.log(encodeJson<HasText>(honest));
const real = { kind: 9, pos: 2, text: "real" };
show(real);
`, "{\"text\":\"plain\"}\nreal\n"},
		{"an honest element beside a view", `interface Node { readonly kind: number; readonly pos: number; }
interface Lit extends Node { readonly kind: 9; readonly text: string; }
interface HasText { readonly text: string; }
function show(n: Node): void { if (n.kind === 9) { const l = n as Lit; console.log(l.text); } }
const xs: HasText[] = [{ text: "arr" }];
for (const x of xs) console.log(x.text);
const real = { kind: 9, pos: 2, text: "real" };
show(real);
`, "arr\nreal\n"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "main.ts")
			if writeError := os.WriteFile(path, []byte(probe.source), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
			truth := onNode(test, path)
			if disagreement(run{stdout: []byte(probe.node)}, truth) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("an honest widened read must lower: %v", loweredError)
			}
			native, _ := natively(test, program)
			for name, got := range map[string]run{
				"native":     native,
				"release":    released(test, program),
				"javascript": onJavaScriptBackend(test, program),
			} {
				if problem := disagreement(truth, got); problem != "" {
					test.Fatalf(
						"%s: %s: exit %d, stdout %q, stderr %q",
						name,
						problem,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
		})
	}
	for _, file := range []string{
		"go/tests/typescript/interface_downcasts/v2/snapshot-maybe-number.ts",
		"go/tests/oracle/testdata/review/agree/fxspptb_oct9_native_p01_maybe_boolean_spread.ts",
		"go/tests/oracle/testdata/loom_views_c/snapshot-original.ts",
	} {
		test.Run(file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(filepath.Join(repository, file))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatalf("an honest spread source must lower: %v", loweredError)
			}
			native, _ := natively(test, program)
			for name, got := range map[string]run{
				"native":     native,
				"release":    released(test, program),
				"javascript": onJavaScriptBackend(test, program),
			} {
				if problem := disagreement(truth, got); problem != "" {
					test.Fatalf(
						"%s: %s: exit %d, stdout %q, stderr %q",
						name,
						problem,
						got.exitCode,
						got.stdout,
						got.stderr,
					)
				}
			}
		})
	}
}

// A widened read is marked checked under WidenedReadKey: its receiver type, its name and its place in the source. Two
// reads share a key only if they share all three, so on one line both's a.text, whose a may hold the viewed Lit, is
// checked and b.text, whose b only ever holds a plain literal, stays plain, each judged at its own column. The two
// instances of textOf are two lowerings of one source read, h.text through HasText at one place, so they share a key:
// the instance whose h may hold the viewed Lit demands the check, and the instance given a fresh literal is checked
// with it. Whichever reads are checked, an honest program agrees with Node on sanitized native, release native and
// JavaScript (#zpzm9ta). Mutant: WidenedReadKey without the place, and b.text is checked with a.text.
func TestViewWidenedReadKeyCollision(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "main.ts")
	source := `interface Node { readonly kind: number; readonly pos: number; }
interface Lit extends Node { readonly kind: 9; readonly text: string; }
interface HasText { readonly text: string; }
function both(a: HasText, b: HasText): string { return a.text + ":" + b.text; }
function textOf<T>(h: HasText, tag: T): string { return h.text + String(tag); }
function show(n: Node): void { if (n.kind === 9) { const l = n as Lit; const plain: HasText = { text: "plain" }; console.log(both(l, plain)); console.log(textOf(l, 1)); } }
const real = { kind: 9, pos: 2, text: "real" };
show(real);
console.log(textOf({ text: "fresh" }, "s"));
`
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	truth := onNode(test, path)
	if disagreement(run{stdout: []byte("real:plain\nreal1\nfreshs\n")}, truth) != "" {
		test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatalf("an honest widened read must lower: %v", loweredError)
	}
	// Each read of text by line and whether the program checks it: the keys are what behavior can't show, since an
	// honest value passes a checked read and a plain one alike.
	var line4 []string
	var line5 []string
	for _, read := range sourceSlotReads(program, "text") {
		switch {
		case strings.HasPrefix(read, "4:"):
			line4 = append(line4, read)
		case strings.HasPrefix(read, "5:"):
			line5 = append(line5, read)
		}
	}
	if strings.Join(line4, ",") != "4:false,4:true" {
		test.Errorf("both's reads of text: want a.text checked and b.text plain, got %v", line4)
	}
	if len(line5) < 2 || slices.Contains(line5, "5:false") {
		test.Errorf(
			"textOf's reads of text: want both instances' reads checked under the key they share, got %v",
			line5,
		)
	}
	native, _ := natively(test, program)
	for name, got := range map[string]run{
		"native":     native,
		"release":    released(test, program),
		"javascript": onJavaScriptBackend(test, program),
	} {
		if problem := disagreement(truth, got); problem != "" {
			test.Errorf("%s: %s: exit %d, stdout %q, stderr %q", name, problem, got.exitCode, got.stdout, got.stderr)
		}
	}
}

// encodeJson reads every field of its value and of what that holds by its schema, raw, so it read a
// lying layout as the types the schema says, through the view's own type as well as a wider one: on
// a2cd978f, release native segfaulted and sanitized native died in AddressSanitizer for both programs
// here, where Node prints the field. It's NotYet now when anything in its value may come from a
// view's entry (#shh1v0z, view_reads.go's whole-value reader). With checkViewWidenedReads returning nil
// at once, ADAMIC_VIEW_WIDENED_MUTANT=1 holds the mutant's admitted programs to Node natively, as
// TestViewWidenedReadIsChecked does. The other mutant there, readiness stripping a marked read's view,
// leaves these NotYet, since no whole-value reader is a marked read.
// Ruling: Adamic.md#casts.view-checked-everywhere.
func TestViewWholeValueReadNotYet(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ file, at, through, node string }{
		{"view_widened_encode.ts", "18:41", "HasText", "{\"text\":5}\n"},
		{"view_widened_encode_lit.ts", "17:37", "Lit", "{\"kind\":9,\"text\":5,\"pos\":1}\n"},
	} {
		test.Run(probe.file, func(test *testing.T) {
			test.Parallel()
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/reland_refused", probe.file),
			)
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if disagreement(run{stdout: []byte(probe.node)}, truth) != "" {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			if os.Getenv("ADAMIC_VIEW_WIDENED_MUTANT") == "1" {
				if loweredError != nil {
					test.Fatalf("the mutant must admit the program: %v", loweredError)
				}
				native, _ := nativelyUncached(test, program)
				for name, got := range map[string]run{"native": native, "release": releasedUncached(test, program)} {
					if disagreement(truth, got) == "" {
						test.Fatalf("the mutant's %s program agrees with Node: %+v", name, got)
					}
					test.Logf(
						"mutant admits it: %s exit %d, stdout %q, stderr %q where Node prints %q",
						name,
						got.exitCode,
						got.stdout,
						got.stderr,
						truth.stdout,
					)
				}
				return
			}
			what := probe.file +
				":" +
				probe.at +
				": stage 0 can't lower a read of every field of a value of type " +
				probe.through +
				" by encodeJson, which may hold a checked view's value"
			var notYet *lower.NotYet
			if !errors.As(loweredError, &notYet) || !strings.Contains(loweredError.Error(), what) {
				test.Fatalf("want %q, got %v", what, loweredError)
			}
		})
	}
}

// The lies a widened read checked where it's made stops are negative witnesses of the checked_boundary form under
// Adamic.md#casts.view-checked-everywhere (#80cs7rz), each listed in go/tests/admission/negative-witnesses.json:
// TestViewWidenedReadIsChecked's roads, TestSourceSlotCertificate's road_destructure_assignment.ts and
// TestRelationViewsPanicAtTheRead's lowered_twice.ts. Each one's repair, its lie stored as what the view says, agrees
// with Node natively, sanitized and on JavaScript. A road added without its entry fails here, by the count.
// view_widened_generic.ts has none: its read is through T at Lit, so Lit's own view checked it before #zpzm9ta, and the
// admission delta reads it accepted on both sides.
// Ruling: Adamic.md#casts.view-checked-everywhere.
func TestViewWidenedWitnessRepairsAgreeWithNode(test *testing.T) {
	test.Parallel()
	// Reads: go/tests/admission/negative-witnesses.json
	listing, readError := os.ReadFile(filepath.Join(repository, "go/tests/admission/negative-witnesses.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	var document struct {
		Witnesses map[string]struct {
			RulingTask  string `json:"ruling_task"`
			Declaration string `json:"declaration"`
			RepairFrom  string `json:"repair_from"`
			RepairTo    string `json:"repair_to"`
		} `json:"witnesses"`
	}
	if decodeError := json.Unmarshal(listing, &document); decodeError != nil {
		test.Fatal(decodeError)
	}
	root, absolutePathError := filepath.Abs(repository)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	directory := test.TempDir()
	repaired := 0
	for _, witness := range document.Witnesses {
		file, _, _ := strings.Cut(witness.Declaration, ":")
		if witness.RulingTask != "#80cs7rz" {
			continue
		}
		repaired++
		test.Run(filepath.Base(file), func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile(filepath.Join(repository, file))
			if readError != nil {
				test.Fatal(readError)
			}
			if strings.Count(string(source), witness.RepairFrom) != 1 {
				test.Fatalf(
					"%s holds %q %d times, want once",
					file,
					witness.RepairFrom,
					strings.Count(string(source), witness.RepairFrom),
				)
			}
			path := filepath.Join(directory, filepath.Base(file))
			if writeError := os.WriteFile(
				path,
				[]byte(strings.Replace(string(source), witness.RepairFrom, witness.RepairTo, 1)),
				0o644,
			); writeError != nil {
				test.Fatal(writeError)
			}
			relative, relativePathError := filepath.Rel(root, path)
			if relativePathError != nil {
				test.Fatal(relativePathError)
			}
			loomViewsDAgrees(test, relative)
		})
	}
	if repaired != 26 {
		test.Errorf(
			"%d widened-read witnesses listed under #80cs7rz, want 26: the 24 roads TestViewWidenedReadIsChecked lowers that #80cs7rz held NotYet, road_destructure_assignment.ts and lowered_twice.ts",
			repaired,
		)
	}
}
