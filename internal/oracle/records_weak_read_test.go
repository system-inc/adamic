package oracle

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/lower"
)

// weakReadPath is a fixture of records_weak_read, absolute, as a NotYet's Where names it.
func weakReadPath(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata/records_weak_read", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// weakReadShown is a run as a failure message shows it.
func weakReadShown(got run) string {
	return fmt.Sprintf("exit %d, stdout %q, stderr %q", got.exitCode, got.stdout, got.stderr)
}

// In a .ts program with records, a union or optional field read whose receiver a record may be, as far
// as the types say, tests the receiver's storage as it runs (lower's weakFieldRead): a fixed object
// reads its slot, a record its key, held to the field's type. Each fixture is one of tsc's seven weak
// reads in miniature, read off fixed objects, and agrees with Node natively and on the JavaScript
// backend. Each read is the weak_field_read helper, not another path, and its storage test and value
// check are each a checked site in the report --explain-checks prints. The record path is pinned below
// the language, by TestWeakReadRecordPath.
func TestWeakReadAgreesWithNode(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"optional_plain", "optional_chain", "partial_member", "enum_union", "enum_open"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := weakReadPath(t, name+".ts")
			program, err := lowered(t, path)
			if err != nil {
				t.Fatalf("a weak read in .ts must lower: %v", err)
			}
			helpers := 0
			for _, function := range program.Functions {
				if function.Name == "weak_field_read" {
					helpers++
				}
			}
			if helpers == 0 {
				t.Fatal("no weak_field_read: the read took another path than the storage test")
			}
			sites := map[string]int{}
			for _, site := range program.PlaceholderChecks {
				if site.Origin == "record storage" && site.Status == "checked" {
					sites[site.Use]++
				}
			}
			if sites["weak field read storage"] != helpers || sites["weak field read record value"] != helpers {
				t.Fatalf("checked sites %v for %d weak reads, want each one's storage test and value check", sites, helpers)
			}
			node := onNode(t, path)
			if node.exitCode != 0 {
				t.Fatalf("Node: %s", weakReadShown(node))
			}
			native, _ := natively(t, program)
			for backend, got := range map[string]run{"native": native, "javascript": onJavaScriptBackend(t, program)} {
				if difference := disagreement(node, got); difference != "" {
					t.Fatalf("%s disagrees with Node (%s): Node %s; %s %s", backend, difference, weakReadShown(node), backend, weakReadShown(got))
				}
			}
		})
	}
}

// weakReadStops holds a fixture Node runs to the end, printing printed, to a stop natively and on the
// JavaScript backend: exit 70 after stopped, the stop's message want.
func weakReadStops(t *testing.T, name, printed, stopped, want string) {
	t.Helper()
	path := weakReadPath(t, name)
	program, err := lowered(t, path)
	if err != nil {
		t.Fatalf("the read must lower: %v", err)
	}
	node := onNode(t, path)
	if node.exitCode != 0 || string(node.stdout) != printed {
		t.Fatalf("Node: %s", weakReadShown(node))
	}
	native, _ := natively(t, program)
	for backend, got := range map[string]run{"native": native, "javascript": onJavaScriptBackend(t, program)} {
		if got.exitCode != 70 || string(got.stdout) != stopped || string(got.stderr) != "adamic: panic: "+want+"\n" {
			t.Fatalf("%s: want %q printed, then a stop with %q, got %s", backend, stopped, want, weakReadShown(got))
		}
	}
}

// The literal-membership test tightens every dictionary read recordReadType holds, not only weak ones:
// a 3 a computed key put under mode, typed 1 | 2, read the ordinary way, now stops where native read
// it as the field and printed 3, as Node does. Mutant (c), the membership test dropped, prints 3.
func TestRecordLiteralMembershipStops(t *testing.T) {
	t.Parallel()
	weakReadStops(t, "literal_miss.ts", "read\n3\n", "read\n", "field read failed: options.mode is not a 1 | 2; expected 1 | 2, found number 3, which a computed-key or index-signature write may have stored")
}

// The same read in a .a file, of a fixed object, stays NotYet with the reason it had before, at the read:
// its receiver's type is one a record's is assignable to. .a is to refuse a record seen as a weak type at
// the relation, so a read that reaches here in .a would be a hole in that rule.
func TestWeakReadStaysNotYetInA(t *testing.T) {
	t.Parallel()
	path := weakReadPath(t, "weak_read.a")
	_, err := lowered(t, path)
	var notYet *lower.NotYet
	if !errors.As(err, &notYet) || notYet.What != recordGuardedReason || notYet.Where != path+":10:16" {
		t.Fatalf("want NotYet %q at :10:16, got %v", recordGuardedReason, err)
	}
}

// weakReadRecordCase is one rewrite of record_path.ts: the call to function gets, in place of its
// fixed object, a record made of fields, or the class instance settings, and the program then prints
// stdout and stops with panic, or runs to the end when panic is empty.
type weakReadRecordCase struct {
	function string
	fields   func(program *ir.Program) []ir.Field
	stdout   string
	panic    string
}

// The record path, below the language. Adamic refuses a record seen as a weak type at every relation
// TestWeakReadRoads tries, and #xywvn06 closes the one that got past, a generic's type argument, so no
// program is to hand a record to a weak read, and the record path stays as a second line of defense. This lowers
// record_path.ts, whose reads are of fixed objects, then rewrites one call's argument in the IR to a
// record table, an entries record literal as a const table is made, or to a class instance, and runs it
// natively and on the JavaScript backend, exit, stdout and stderr exact. A record takes the record branch and reads its key,
// an absent key reads undefined, the value check stops a wrong type and a literal outside a strict subset
// of an enum's members, a whole numeric enum takes any number (it's open, the October 19 ruling), and a
// class instance stops at the kind test. Each mutant in proof.sh names the case it turns red: (a) the
// value check dropped, wrong_type and wrong_literal; (b) the storage test dropped, record_key (native
// reads a record as a slot and stops on "a record reached a fixed-object read") and class_instance;
// (c) the literal membership dropped, wrong_literal; (d) the open-enum exemption dropped, open_enum.
func TestWeakReadRecordPath(t *testing.T) {
	t.Parallel()
	number := func(value float64) ir.Expression { return ir.Box{Value: ir.NumberConstant{Value: value}} }
	for name, probe := range map[string]weakReadRecordCase{
		"fixed": {stdout: "total\nmode\n3\n2\n1\n5\n"},
		"record_key": {function: "readMode", fields: func(*ir.Program) []ir.Field {
			return []ir.Field{{Name: "mode", Value: number(1)}}
		}, stdout: "total\nmode\n3\n1\n1\n5\n"},
		"absent_key": {function: "readMode", fields: func(*ir.Program) []ir.Field {
			return []ir.Field{{Name: "total", Value: number(2)}}
		}, stdout: "total\nmode\n3\nundefined\n1\n5\n"},
		"wrong_type": {function: "readMode", fields: func(program *ir.Program) []ir.Field {
			program.Strings = append(program.Strings, "fast")
			return []ir.Field{{Name: "mode", Value: ir.StringConstant{Index: len(program.Strings) - 1}}}
		}, stdout: "total\nmode\n3\n", panic: "field read failed: options.mode is not a 1 | 2; expected 1 | 2, found string, which a computed-key or index-signature write may have stored"},
		"wrong_literal": {function: "readKind", fields: func(*ir.Program) []ir.Field {
			return []ir.Field{{Name: "kind", Value: number(5)}}
		}, stdout: "total\nmode\n3\n2\n", panic: "field read failed: options.kind is not a Kind.A | Kind.B; expected Kind.A | Kind.B, found number 5, which a computed-key or index-signature write may have stored"},
		"open_enum": {function: "readOpen", fields: func(*ir.Program) []ir.Field {
			return []ir.Field{{Name: "open", Value: number(37)}}
		}, stdout: "total\nmode\n3\n2\n1\n37\n"},
		"class_instance": {function: "readMode", stdout: "total\nmode\n3\n", panic: "field read failed: options.mode reads Options storage; expected a fixed object or a record, found a class instance"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := weakReadPath(t, "record_path.ts")
			program, err := lowered(t, path)
			if err != nil {
				t.Fatalf("record_path.ts must lower: %v", err)
			}
			if name == "fixed" {
				if node := onNode(t, path); node.exitCode != 0 || string(node.stdout) != probe.stdout {
					t.Fatalf("Node: %s", weakReadShown(node))
				}
			} else {
				var argument ir.Expression
				if probe.fields != nil {
					argument = ir.ObjectLiteral{Record: true, Fields: probe.fields(program)}
				} else {
					settings := -1
					for index, local := range program.Locals {
						if local.Name == "settings" && local.Type == ir.Object {
							settings = index
						}
					}
					if settings < 0 {
						t.Fatal("no local settings to hand the read")
					}
					argument = ir.Read{Local: settings, Of: ir.Object}
				}
				rewritten := 0
				mutate := func(expression ir.Expression) ir.Expression {
					call, ok := expression.(ir.Call)
					if !ok || program.Functions[call.Function].Name != probe.function {
						return expression
					}
					if len(call.Arguments) != 1 {
						t.Fatalf("%s is called with %d arguments, want 1", probe.function, len(call.Arguments))
					}
					rewritten++
					call.Arguments = []ir.Expression{argument}
					return call
				}
				mutateStringExpressions(reflect.ValueOf(&program.Main).Elem(), mutate)
				mutateStringExpressions(reflect.ValueOf(&program.Functions).Elem(), mutate)
				if rewritten != 1 {
					t.Fatalf("rewrote %d calls to %s, want 1", rewritten, probe.function)
				}
			}
			want := run{stdout: []byte(probe.stdout)}
			if probe.panic != "" {
				want.exitCode = 70
				want.stderr = []byte("adamic: panic: " + probe.panic + "\n")
			}
			native, _ := natively(t, program)
			for backend, got := range map[string]run{"native": native, "javascript": onJavaScriptBackend(t, program)} {
				if difference := disagreement(want, got); difference != "" {
					t.Fatalf("%s: %s: want %s; got %s", backend, difference, weakReadShown(want), weakReadShown(got))
				}
			}
		})
	}
}

// The road hunt: each way a program might hand a record to a weak read, written as a program, Lower's
// list (json_parse through returned) and Language's (callback through union). A road that lowers with a
// weak_field_read in it reaches the record path through the language, and fails loudly. Every other one
// must stop, Refused or NotYet; this first version asserts only that it stops, and logs the stop's whole
// text, to be pinned exactly next. The one road that reached, a record bound to a type parameter
// constrained by the weak type, is #xywvn06's, and that head pins its refusal at the call.
func TestWeakReadRoads(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"json_parse", "json_decode", "cast", "cast_unknown", "spread", "returned", "callback", "array_element", "array_view", "map_view", "field", "union"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			program, err := lowered(t, weakReadPath(t, filepath.Join("roads", name+".ts")))
			if err == nil {
				for _, function := range program.Functions {
					if function.Name == "weak_field_read" {
						t.Fatalf("ROAD REACHES %s", name)
					}
				}
				t.Fatalf("%s lowers, with no weak read and no stop", name)
			}
			var refused *lower.Refused
			var notYet *lower.NotYet
			switch {
			case errors.As(err, &refused):
				t.Logf("%s stops, Refused at %s: %s; fix: %s (%v)", name, refused.Where, refused.What, refused.Fix, err)
			case errors.As(err, &notYet):
				t.Logf("%s stops, NotYet at %s: %s (%v)", name, notYet.Where, notYet.What, err)
			default:
				t.Fatalf("%s stops with neither Refused nor NotYet: %v", name, err)
			}
		})
	}
}

func weakReadWithEmptyRecord(t *testing.T, program *ir.Program) {
	t.Helper()
	rewritten := 0
	mutateStringExpressions(reflect.ValueOf(&program.Main).Elem(), func(expression ir.Expression) ir.Expression {
		call, ok := expression.(ir.Call)
		if !ok || program.Functions[call.Function].Name != "probe" {
			return expression
		}
		literal, ok := call.Arguments[0].(ir.ObjectLiteral)
		if !ok {
			return expression
		}
		for _, field := range literal.Fields {
			if !field.Absent {
				t.Fatalf("probe argument has an own field %s", field.Name)
			}
		}
		call.Arguments = []ir.Expression{ir.ObjectLiteral{Record: true}}
		rewritten++
		return call
	})
	if rewritten != 1 {
		t.Fatalf("rewrote %d calls to probe with an empty record, want 1", rewritten)
	}
}

// The fixtures use the enumeration record's existing structural view to pass
// a real record to probe. For the absent key, the source relation requires a
// declared field, so put an empty record in place of probe({}) below the language.
func TestWeakReadTestOnlyAgreesWithNode(t *testing.T) {
	t.Parallel()
	for _, probe := range []struct {
		name      string
		reads     int
		unheld    int
		absentKey bool
	}{
		{"negated_exports", 1, 0, false},
		{"guarded_exports", 1, 0, false},
		{"negated_scope", 1, 0, false},
		{"negated_imports", 1, 0, false},
		{"nullish_exports", 4, 0, true},
		{"optional_tuple", 1, 1, false},
		{"empty_signature", 1, 1, false},
		{"stored_tags", 1, 0, true},
		{"falsy_tags", 1, 0, false},
		{"explicit_undefined", 2, 0, true},
		{"while_imports", 1, 0, false},
		{"conditional_exports", 1, 0, false},
		{"double_negation", 1, 0, false},
		{"class_getter", 1, 0, false},
		{"class_data", 1, 0, false},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()
			path := weakReadPath(t, "test_"+probe.name+".ts")
			program, err := lowered(t, path)
			if err != nil {
				t.Fatalf("test-only weak read must lower: %v", err)
			}
			reads, storage, held, unheld := 0, 0, 0, 0
			for _, function := range program.Functions {
				if function.Name == "weak_field_read" {
					reads++
				}
			}
			for _, site := range program.PlaceholderChecks {
				if site.Origin != "record storage" {
					continue
				}
				if site.Use == "weak field read storage" && site.Status == "checked" {
					storage++
				}
				if site.Use == "weak field read record value" {
					switch site.Status {
					case "checked":
						held++
					case "test-only":
						unheld++
					}
				}
			}
			if reads != probe.reads || storage != reads || unheld != probe.unheld || held != reads-probe.unheld {
				t.Fatalf("weak reads %d, storage checks %d, held reads %d, test-only reads %d; want %d, %d, %d, %d", reads, storage, held, unheld, probe.reads, probe.reads, probe.reads-probe.unheld, probe.unheld)
			}
			if probe.absentKey {
				weakReadWithEmptyRecord(t, program)
			}
			node := onNode(t, path)
			if node.exitCode != 0 {
				t.Fatalf("Node: %s", weakReadShown(node))
			}
			// Check for leaks when a test-only read hands its caller a record's Union box unchecked.
			native, binary := natively(t, program)
			for backend, got := range map[string]run{
				"native":     native,
				"javascript": onJavaScriptBackend(t, program),
			} {
				if difference := disagreement(node, got); difference != "" {
					t.Errorf("%s disagrees with Node (%s): Node %s; got %s", backend, difference, weakReadShown(node), weakReadShown(got))
				}
			}
			if leaked := leaks(t, program, binary); leaked != "" {
				t.Errorf("leaks: %s", leaked)
			}
			t.Logf("Node: %s", weakReadShown(node))
		})
	}
}

func TestWeakReadTestOnlyKeepsOtherConsumersNotYet(t *testing.T) {
	t.Parallel()
	// Loose equality stops at the operator before the weak read is lowered.
	t.Run("loose_null", func(t *testing.T) {
		t.Parallel()
		path := weakReadPath(t, "test_refused_loose_null.ts")
		_, err := lowered(t, path)
		var refused *lower.Refused
		want := path + ":7:34: Adamic 0.1 refuses ==; use ===, which doesn't coerce"
		if !errors.As(err, &refused) || refused.Error() != want {
			t.Fatalf("want %q, got %v", want, err)
		}
	})
	for name, position := range map[string]string{
		"kept":               ":7:15",
		"returned":           ":7:12",
		"argument":           ":8:10",
		"typeof":             ":7:24",
		"or":                 ":7:15",
		"coalesce":           ":7:15",
		"kept_and":           ":7:15",
		"number_equality":    ":7:24",
		"void_zero":          ":8:24",
		"alias_undefined":    ":9:24",
		"self_compare":       ":8:24",
		"shadowed_undefined": ":7:24",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := weakReadPath(t, "test_refused_"+name+".ts")
			_, err := lowered(t, path)
			var notYet *lower.NotYet
			if !errors.As(err, &notYet) || notYet.What != recordGuardedReason || notYet.Where != path+position {
				t.Fatalf("want NotYet %q at %s, got %v", recordGuardedReason, position, err)
			}
		})
	}
}

func TestWeakReadObjectFixedShapeStaysNotYet(t *testing.T) {
	t.Parallel()
	path := weakReadPath(t, "object_fixed_shape.ts")
	_, err := lowered(t, path)
	var notYet *lower.NotYet
	if !errors.As(err, &notYet) || notYet.What != recordGuardedReason || notYet.Where != path+":5:19" {
		t.Fatalf("want NotYet %q at :5:19, got %v", recordGuardedReason, err)
	}
}

func weakReadPlainBackends(t *testing.T, program *ir.Program, want run) {
	t.Helper()
	for backend, got := range map[string]run{"plain native": released(t, program), "JavaScript": onJavaScriptBackend(t, program)} {
		t.Logf("%s: %s", backend, weakReadShown(got))
		if difference := disagreement(want, got); difference != "" {
			t.Errorf("%s (%s): want %s; got %s", backend, difference, weakReadShown(want), weakReadShown(got))
		}
	}
}

func TestWeakReadObjectAgreesWithNode(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"object_values", "object_absent", "object_imports", "union_field",
		"object_class_constructor", "object_class_instance",
		"object_kept",
		"object_returned",
		"object_argument",
		"object_typeof",
		"object_or",
		"object_coalesce",
		"object_kept_and",
		"object_number_equality",
		"object_void_zero",
		"object_alias_undefined",
		"object_self_compare",
		"object_shadowed_undefined",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := weakReadPath(t, name+".ts")
			program, err := lowered(t, path)
			if err != nil {
				t.Fatal(err)
			}
			if name == "object_absent" {
				weakReadWithEmptyRecord(t, program)
			}
			node := onNode(t, path)
			t.Logf("Node: %s", weakReadShown(node))
			if node.exitCode != 0 {
				t.Fatalf("Node: %s", weakReadShown(node))
			}
			weakReadPlainBackends(t, program, node)
		})
	}
}

func TestWeakReadObjectPrimitiveStops(t *testing.T) {
	t.Parallel()
	weakReadObjectStops(t, "object_primitive.ts", "number\n", "number")
}

func TestWeakReadObjectNullStops(t *testing.T) {
	t.Parallel()
	weakReadObjectStops(t, "object_null.ts", "object\n", "null")
}

func weakReadObjectStops(t *testing.T, name, printed, found string) {
	t.Helper()
	path := weakReadPath(t, name)
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	node := onNode(t, path)
	t.Logf("Node: %s", weakReadShown(node))
	if difference := disagreement(run{stdout: []byte(printed)}, node); difference != "" {
		t.Fatalf("Node (%s): %s", difference, weakReadShown(node))
	}
	weakReadPlainBackends(t, program, run{
		exitCode: 70,
		stderr:   []byte("adamic: panic: field read failed: r.exports is not a string | object | undefined; expected string | object | undefined, found " + found + ", which a computed-key or index-signature write may have stored\n"),
	})
}

func TestWeakReadObjectHeldSanitized(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"object_values", "object_imports", "union_field", "object_kept", "object_class_constructor", "object_class_instance"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := weakReadPath(t, name+".ts")
			program, err := lowered(t, path)
			if err != nil {
				t.Fatal(err)
			}
			node := onNode(t, path)
			if node.exitCode != 0 {
				t.Fatalf("Node: %s", weakReadShown(node))
			}
			native, binary := natively(t, program)
			if difference := disagreement(node, native); difference != "" {
				t.Errorf("native disagrees with Node (%s): Node %s; native %s", difference, weakReadShown(node), weakReadShown(native))
			}
			if leaked := leaks(t, program, binary); leaked != "" {
				t.Errorf("leaks: %s", leaked)
			}
		})
	}
}
