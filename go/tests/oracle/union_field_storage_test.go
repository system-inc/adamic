package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/lower"
)

// Ruling: Adamic.md#shapes.field-across-representations.
func TestUnionFieldStorage(test *testing.T) {
	test.Parallel()
	const directory = "go/tests/oracle/testdata/union_field_storage"
	const differs = "a field read through a union whose members store "
	const numeric = differs + ".a in different representations "
	stops := map[string]string{
		"workers.ts":     numeric + "(XA as string, YA as number): YA stores a non-reference field",
		"no_capture.ts":  numeric + "(XA as string, YA as number): YA stores a non-reference field",
		"if_narrow.ts":   numeric + "(XA as string, YA as number): YA stores a non-reference field",
		"plain_union.ts": numeric + "(XA as string, YA as number): YA stores a non-reference field",
		"intersection.ts": numeric +
			"(YA as number, XA & { readonly tag: 1; } as string): YA stores a non-reference field",
		"intersection_both.ts": numeric +
			"(XA & { readonly tag: 1; } as string, YA & { readonly tag: 2; } as number): YA & { readonly tag: 2; } stores a non-reference field",
		"element_key.ts":                "a computed field stored differently across receiver alternatives",
		"agree_control.ts":              "",
		"narrowed_reread_lie.ts":        "",
		"narrowed_reread_repaired.ts":   "",
		"predicate_reread.ts":           "",
		"option_value_type_string.ts":   "",
		"option_type.ts":                "",
		"shape_collision.ts":            "",
		"plain_object_control.ts":       "",
		"string_constant_built.ts":      "",
		"map_from_parameter.ts":         "",
		"map_from_element_closure.ts":   differs + ".type in different representations (A as string, F as value)",
		"map_from_closure_parameter.ts": differs + ".type in different representations (A as string, F as value)",
		"map_from_map_get.ts":           differs + ".type in different representations (A as string, F as value)",
		"method_member.ts": differs +
			".type in different representations (A as string, B as value): no checked heap-kind branch for B",
		"arrow_member.ts": differs +
			".type in different representations (A as string, B as value): no checked heap-kind branch for B",
		"diagnostic_start.ts": differs +
			".start in different representations (DiagnosticMaybe as number | undefined, DiagnosticNumber as number): DiagnosticMaybe stores a non-reference field",
		"undefined_referent.ts": differs +
			".type in different representations (MapOption as value, TextOption as string): TextOption stores a nullable reference",
		"set_cast.ts":       differs + ".type in different representations (A as string, F as value)",
		"set_cast_alias.ts": differs + ".type in different representations (A as string, F as value)",
		"unknown_reach.ts":  differs + ".type in different representations (A as string, B as value)",
		"shared_kind.ts": differs +
			".field in different representations (A as Uint8Array, B as Int32Array): distinct representations share heap kind typed_array",
		"union_switch.ts":    "a case whose type differs from the switch's",
		"instanceof_map.ts":  "instanceof against a value that isn't a declared class",
		"reference_write.ts": "a write through a union of \"string\" into a slot that holds ReadonlyMap<string, string> in B",
	}
	all, readDirectoryError := os.ReadDir(filepath.Join(repository, directory))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	// The programs are the .ts files; a .stop or .pending beside one is its expected-outcome sidecar
	// (the program's own tests read it), read there and not here.
	entries := []os.DirEntry{}
	for _, entry := range all {
		if filepath.Ext(entry.Name()) == ".ts" {
			entries = append(entries, entry)
		}
	}
	if len(entries) != len(stops) {
		test.Fatalf("found %d programs, want %d", len(entries), len(stops))
	}
	for _, entry := range entries {
		stop, isKnown := stops[entry.Name()]
		test.Run(entry.Name(), func(test *testing.T) {
			test.Parallel()
			if !isKnown {
				test.Fatalf("%s has no expected outcome", entry.Name())
			}
			path, absolutePathError := filepath.Abs(filepath.Join(repository, directory, entry.Name()))
			if absolutePathError != nil {
				test.Fatal(absolutePathError)
			}
			truth := onNode(test, path)
			if truth.exitCode != 0 || len(truth.stderr) != 0 {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", truth.exitCode, truth.stdout, truth.stderr)
			}
			program, loweredError := lowered(test, path)
			if entry.Name() == "reference_write.ts" {
				var refused *lower.Refused
				if !errors.As(loweredError, &refused) ||
					refused.What != stop ||
					refused.Fix != "narrow to one member before writing, so the value fits the slot it lands in; a "+
						"discriminant is written only after narrowing (union-write)" {
					test.Fatalf("write refusal changed: %v", loweredError)
				}
				return
			}
			if stop != "" {
				var notYet *lower.NotYet
				if !errors.As(loweredError, &notYet) || notYet.What != stop {
					test.Fatalf("want NotYet %q, got %v", stop, loweredError)
				}
				return
			}
			if loweredError != nil {
				test.Fatalf("Lower: %v", loweredError)
			}
			if entry.Name() == "narrowed_reread_lie.ts" {
				if string(truth.stdout) != "[object Map]\n" {
					test.Fatalf("Node must reach the Map: stdout %q", truth.stdout)
				}
				want := run{
					exitCode: 70,
					stderr: []byte(
						"adamic: panic: field read failed: option.type is not a string; expected string, found object\n",
					),
				}
				for _, got := range []run{released(test, program), onJavaScriptBackend(test, program)} {
					if difference := disagreement(want, got); difference != "" {
						test.Error(difference)
					}
				}
				return
			}
			if entry.Name() == "option_type.ts" {
				requireUnionFieldStorageKindCheck(test, program)
			}
			for _, backend := range []struct {
				name string
				got  run
			}{{"release", released(test, program)}, {"JavaScript", onJavaScriptBackend(test, program)}} {
				if difference := disagreement(truth, backend.got); difference != "" {
					test.Errorf(
						"%s: %s: Node %q, got %q, stderr %q",
						backend.name,
						difference,
						truth.stdout,
						backend.got.stdout,
						backend.got.stderr,
					)
				}
			}
		})
	}
}

// Every legitimate value of the fixture already has a valid union pointer.
// Its normal output therefore can't detect deletion of the failure branch.
func requireUnionFieldStorageKindCheck(test *testing.T, program *ir.Program) {
	test.Helper()
	for _, function := range program.Functions {
		if function.Name != "checked_union_reference_field" {
			continue
		}
		for _, statement := range function.Body {
			if branch, ok := statement.(ir.If); ok && len(branch.Then) == 1 {
				if _, stops := branch.Then[0].(ir.Panic); stops {
					return
				}
			}
		}
	}
	test.Fatal("mixed reference read has no kind rejection branch")
}

// A boxed number is a valid reference-slot payload with a kind outside the
// admitted pair. Feed it directly to the helper after lowering the source
// fixture, so this check is independent of which TypeScript casts are admitted.
func TestUnionFieldStorageUnexpectedKind(test *testing.T) {
	test.Parallel()
	path := filepath.Join(repository, "go/tests/oracle/testdata/union_field_storage/option_type.ts")
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	for index, function := range program.Functions {
		if function.Name != "checked_union_reference_field" {
			continue
		}
		receiver := ir.ObjectLiteral{Fields: []ir.Field{
			{Name: "type", Value: ir.Box{Value: ir.NumberConstant{Value: 7}}},
		}}
		program.Main = []ir.Statement{ir.Evaluate{Value: ir.Call{
			Function: index, Arguments: []ir.Expression{receiver}, Returns: ir.Union,
		}}}
		program.MainModules = nil
		want := run{
			exitCode: 70,
			stderr: []byte(
				"adamic: panic: field read failed: option.type is not a \"boolean\" | \"list\" | \"number\" | \"object\" | \"string\" | ReadonlyMap<string, string>; expected \"boolean\" | \"list\" | \"number\" | \"object\" | \"string\" | ReadonlyMap<string, string>, found number\n",
			),
		}
		for _, backend := range []struct {
			name string
			got  run
		}{{"release", released(test, program)}, {"JavaScript", onJavaScriptBackend(test, program)}} {
			if difference := disagreement(want, backend.got); difference != "" {
				test.Errorf("%s: %s", backend.name, difference)
			}
		}
		return
	}
	test.Fatal("missing checked mixed-reference reader")
}

// Keep the original agreement control under the sanitizer in the full suite.
// The focused UnionFieldStorage run exercises plain native binaries only.
func TestSanitizedMatchingUnionField(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/union_field_storage/agree_control.ts"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	got, _ := natively(test, program)
	if difference := disagreement(truth, got); difference != "" {
		test.Fatal(difference)
	}
}
