package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/lower"
)

// Each fixture is named by its file. One that casts by a tag is .ts, since its tag test is a check no proof erases (item
// 8); one that casts only between classes stays .a.
var checkedCastFixtures = []struct {
	file, source, target string
}{
	{"cast_enum_numeric_fails.ts", "A | B", "A"},
	{"cast_enum_string_fails.ts", "A | B", "A"},
	{"cast_enum_const_numeric_fails.ts", "A | B", "A"},
	{"cast_enum_const_string_fails.ts", "A | B", "A"},
	{"cast_subunion_fails.ts", "A | B | C", "A | C"},
	{"cast_subunion_string_fails.ts", "A | B | C", "A | C"},
	{"cast_subunion_const_numeric_fails.ts", "A | B | C", "A | C"},
	{"cast_subunion_const_string_fails.ts", "A | B | C", "A | C"},
	{"cast_class_fails.a", "Animal", "Dog"},
	{"cast_class_union_fails.a", "Bird | Cat | Dog", "Cat | Dog"},
	{"cast_class_generic_fails.a", "Base<number>", "Box<number>"},
	// A source with undefined beside its tagged members (#b5w3ycg slice 2): an undefined value fails the
	// absent check, and a present one with a wrong tag fails the tag check, both with the cast's message.
	{"cast_absent_arm_fails.ts", "A | B | undefined", "A"},
	{"cast_absent_arm_tag_fails.ts", "A | B | C | undefined", "A | C"},
	{"cast_absent_arm_missing_fails.ts", "A | B | undefined", "A"},
	// An open-kind interface cast to a union of kinded interfaces (#b5w3ycg slice 4): a value whose kind is
	// outside the target's kinds fails the cast's kind test.
	{"cast_kind_union_fails.ts", "Node", "ElementAccessExpression | PropertyAccessExpression"},
	// A union of arrays and other members cast to one side (#9z2ksv7): Array.isArray at the cast fails a value of the
	// other side, and an undefined the target doesn't hold.
	{"cast_array_arm_object_fails.ts", "CircularBuildOrder | readonly string[]", "readonly string[]"},
	{"cast_array_arm_array_fails.ts", "CircularBuildOrder | readonly string[]", "CircularBuildOrder"},
	{"cast_array_arm_undefined_fails.ts", "BuilderProgram | Program | readonly string[] | undefined", "readonly string[]"},
}

func TestCheckedCastFlushesOutput(t *testing.T) {
	t.Parallel()
	program, _ := castFixture(t, "cast_enum_string_fails.ts")
	text := strings.Repeat("preceding stdout\n", 20000)
	index := len(program.Strings)
	program.Strings = append(program.Strings, text)
	program.Main = append([]ir.Statement{ir.WriteLine{Stream: ir.Stdout, Value: ir.StringConstant{Index: index}}}, program.Main...)
	native, _ := natively(t, program)
	for backend, result := range map[string]run{"native": native, "JavaScript": onJavaScriptBackend(t, program)} {
		if result.exitCode != 70 || string(result.stdout) != text+"\ncasting\n" || string(result.stderr) != "adamic: panic: cast failed: this A | B is not a A\n" {
			t.Errorf("%s: panic must flush %d bytes, got %d, exit %d stderr %q", backend, len(text)+len("\ncasting\n"), len(result.stdout), result.exitCode, result.stderr)
		}
	}
}

// This witness can compile to valid C if tag uniqueness is mistakenly trusted. In that mutant,
// source Node independently exposes the invalid payload interpretation; -Werror must not kill it.
func TestUncheckableCastAdmission(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "main.a")
	source := `enum Kind { A = 1, B = 1 }
type A = { readonly kind: Kind.A; readonly n: number };
type B = { readonly kind: Kind.B; readonly n: string };
function cast(value: A | B): A { return value as A; }
console.log(String(cast({ kind: Kind.B, n: 'wrong'.repeat(2) }).n + 1));
`
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	program, err := lowered(t, path)
	var refused *lower.Refused
	if errors.As(err, &refused) && strings.Contains(err.Error(), "adamic/no-unchecked-cast") {
		return
	}
	if err != nil {
		t.Fatalf("want cast refusal, got %v", err)
	}
	result, _ := natively(t, program)
	node := onNode(t, path)
	t.Fatalf("uncheckable cast admitted: Node exit %d stdout %q; native exit %d stdout %q stderr %q; %s", node.exitCode, node.stdout, result.exitCode, result.stdout, result.stderr, disagreement(node, result))
}

func TestCheckedCastRunsNoCatchOrFinally(t *testing.T) {
	t.Parallel()
	for _, fixture := range []string{"cast_enum_numeric_fails.ts", "cast_class_fails.a"} {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			program, _ := castFixture(t, fixture)
			directory := t.TempDir()
			marker := filepath.Join(directory, "handler-ran")
			code := "import { writeFileSync } from 'node:fs';\n" + javascript.JavaScript(program)
			for _, handler := range []string{"caught", "finally"} {
				original := strconv.Quote(handler)
				if !strings.Contains(code, original) {
					t.Fatalf("missing %s instrumentation site", handler)
				}
				code = strings.ReplaceAll(code, original, "(writeFileSync("+strconv.Quote(marker)+", "+original+"), "+original+")")
			}
			path := filepath.Join(directory, "program.mjs")
			if err := os.WriteFile(path, []byte(code), 0644); err != nil {
				t.Fatal(err)
			}
			result := onNode(t, path)
			if result.exitCode != 70 || string(result.stdout) != "casting\n" {
				t.Fatalf("panic failed: exit %d stdout %q stderr %q", result.exitCode, result.stdout, result.stderr)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("catch or finally ran after cast panic: %v", err)
			}
		})
	}
}

func init() {
	for _, file := range []string{"cast_enum_numeric.ts", "cast_enum_string.ts", "cast_enum_const.ts", "cast_class.a", "cast_operand_once.ts", "cast_absent_arm.ts", "cast_union_interface.ts", "cast_kind_union.ts", "cast_array_arm.ts", "cast_sideways_optional.ts"} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"internal/oracle/testdata/" + file, true, false})
	}
	for _, fixture := range checkedCastFixtures {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"internal/oracle/testdata/" + fixture.file, true, true})
	}
}

func castFixture(t *testing.T, file string) (*ir.Program, string) {
	t.Helper()
	path, err := filepath.Abs(filepath.Join(repository, "internal/oracle/testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	program, err := lowered(t, path)
	if err != nil {
		t.Fatal(err)
	}
	return program, path
}

// Pin the externally decided contract as well as backend agreement: two backends can agree on
// the same wrong message, catchable failure, or missing stdout flush.
func TestCheckedCastFailureContract(t *testing.T) {
	t.Parallel()
	for _, fixture := range checkedCastFixtures {
		t.Run(fixture.file, func(t *testing.T) {
			t.Parallel()
			program, path := castFixture(t, fixture.file)
			want := "adamic: panic: cast failed: this " + fixture.source + " is not a " + fixture.target + "\n"
			native, _ := natively(t, program)
			for backend, result := range map[string]run{"native": native, "JavaScript": onJavaScriptBackend(t, program)} {
				if result.exitCode != 70 || string(result.stdout) != "casting\n" || string(result.stderr) != want {
					t.Errorf("%s: exit %d, stdout %q, stderr %q; want panic/70 and %q", backend, result.exitCode, result.stdout, result.stderr, want)
				}
			}
			if node := onNode(t, path); node.exitCode != 0 {
				t.Fatalf("source on Node must run on without a check: %d %s", node.exitCode, node.stderr)
			}
		})
	}
}

// Mutations of native input only are held against the unmodified JavaScript backend for failures
// and against original source on Node for successful programs. Every mutant must build valid C.
func TestCheckedCastMutants(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, fixture string }{
		{"skip numeric", "cast_enum_numeric_fails.ts"},
		{"skip string", "cast_enum_string_fails.ts"},
		{"skip const numeric", "cast_enum_const_numeric_fails.ts"},
		{"skip const string", "cast_enum_const_string_fails.ts"},
		{"skip sub-union", "cast_subunion_fails.ts"},
		{"skip string sub-union", "cast_subunion_string_fails.ts"},
		{"skip const numeric sub-union", "cast_subunion_const_numeric_fails.ts"},
		{"skip const string sub-union", "cast_subunion_const_string_fails.ts"},
		{"skip class", "cast_class_fails.a"},
		{"skip class union", "cast_class_union_fails.a"},
		{"skip generic class", "cast_class_generic_fails.a"},
		{"skip kind union", "cast_kind_union_fails.ts"},
		{"wrong numeric tag", "cast_enum_numeric.ts"},
		{"wrong string tag", "cast_enum_string.ts"},
		{"wrong class identity", "cast_class_fails.a"},
		{"twice tag operand", "cast_operand_once.ts"},
		{"twice class operand", "cast_operand_once.ts"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			program, path := castFixture(t, test.fixture)
			want := onNode(t, path)
			if strings.HasPrefix(test.name, "skip") || test.name == "wrong class identity" {
				want = onJavaScriptBackend(t, program)
			}
			changed := false
			mutate := func(value ir.Expression) ir.Expression {
				if changed {
					return value
				}
				switch node := value.(type) {
				case ir.CheckedCast:
					if strings.HasPrefix(test.name, "skip") {
						changed = true
						return node.Value
					}
					if test.name == "wrong numeric tag" {
						node.Allowed = []ir.Expression{ir.NumberConstant{Value: 99}}
						changed = true
						return node
					}
					if test.name == "wrong string tag" {
						node.Allowed = []ir.Expression{ir.StringConstant{Index: len(program.Strings)}}
						program.Strings = append(program.Strings, "wrong")
						changed = true
						return node
					}
					if test.name == "twice tag operand" {
						changed = true
						return ir.Conditional{Condition: ir.Binary{Operator: ir.Equal, Left: node.Value, Right: ir.Undefined{Of: ir.Object}}, WhenTrue: node, WhenNot: node, Of: ir.Object}
					}
				case ir.InstanceOf:
					if strings.HasPrefix(test.name, "skip class") || test.name == "skip generic class" {
						changed = true
						return ir.BooleanConstant{Value: true}
					}
					if test.name == "wrong class identity" {
						for index, class := range program.Classes {
							if class.Name == "Animal" {
								node.Class = index + 1
								changed = true
								return node
							}
						}
					}
				case ir.Call:
					if test.name == "twice class operand" && program.Functions[node.Function].Name == "checked_class_cast" {
						changed = true
						return ir.Conditional{Condition: ir.Binary{Operator: ir.Equal, Left: node.Arguments[0], Right: ir.Undefined{Of: ir.Object}}, WhenTrue: node, WhenNot: node, Of: ir.Object}
					}
				}
				return value
			}
			mutateStringExpressions(reflect.ValueOf(&program.Main).Elem(), mutate)
			mutateStringExpressions(reflect.ValueOf(&program.Functions).Elem(), mutate)
			if !changed {
				t.Fatal("mutant changed no cast")
			}
			result, binary := natively(t, program)
			if strings.Contains(string(result.stderr), "Sanitizer") {
				t.Fatalf("mutant must be caught by semantic comparison: %s", result.stderr)
			}
			if difference := disagreement(want, result); difference == "" {
				t.Fatal("mutant not caught")
			} else {
				t.Logf("caught: %s; expected exit %d stdout %q, mutant exit %d stdout %q", difference, want.exitCode, want.stdout, result.exitCode, result.stdout)
			}
			if result.exitCode == 0 {
				if report := leaks(t, program, binary); report != "" {
					t.Fatalf("successful mutant must be leak-clean: %s", report)
				}
			}
		})
	}
}

// A represented union cast to an interface that only overlaps it is a checked view with no test at the cast (#b5w3ycg
// 2d, Adamic's ruling under rulings.md:18): a value that isn't the interface stops at its first read through the view,
// with the view's own message, on both backends alike, while Node runs on.
func TestOverlapViewStopsAtTheRead(t *testing.T) {
	t.Parallel()
	program, path := castFixture(t, "cast_union_interface_lie.ts")
	native, _ := natively(t, program)
	javaScript := onJavaScriptBackend(t, program)
	for backend, result := range map[string]run{"native": native, "JavaScript": javaScript} {
		if result.exitCode != 70 || string(result.stdout) != "casting\n" || !strings.HasPrefix(string(result.stderr), "adamic: panic: field read failed:") || strings.Contains(string(result.stderr), "cast failed") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want 70 at the read, never at the cast", backend, result.exitCode, result.stdout, result.stderr)
		}
	}
	if string(native.stderr) != string(javaScript.stderr) {
		t.Errorf("the backends stop differently: native %q, JavaScript %q", native.stderr, javaScript.stderr)
	}
	if node := onNode(t, path); node.exitCode != 0 || string(node.stdout) != "casting\nundefined\n" {
		t.Fatalf("source on Node must run on: exit %d stdout %q", node.exitCode, node.stdout)
	}
}

// A write through the overlap view into a slot a member hides by width (Language's q02 and q04 on #ha4hbqt): the
// per-member write judgment reads declared types and can't see the hidden field, so the view's own write check is
// what stops it, before anything reads the slot as its declared type. Both backends stop alike at exit 70 while
// Node runs on. Mutant: adamic_object_view_write returning at once reds the native side.
func TestOverlapViewWriteIntoHiddenSlotStops(t *testing.T) {
	t.Parallel()
	for _, fixture := range []string{"cast_union_interface_hidden_write.ts", "cast_union_interface_hidden_object.ts"} {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			program, path := castFixture(t, fixture)
			native, _ := natively(t, program)
			javaScript := onJavaScriptBackend(t, program)
			for backend, result := range map[string]run{"native": native, "JavaScript": javaScript} {
				if result.exitCode != 70 || string(result.stdout) != "writing\n" || !strings.HasPrefix(string(result.stderr), "adamic: panic: field read failed:") {
					t.Errorf("%s: exit %d, stdout %q, stderr %q; want 70 at the write", backend, result.exitCode, result.stdout, result.stderr)
				}
			}
			if string(native.stderr) != string(javaScript.stderr) {
				t.Errorf("the backends stop differently: native %q, JavaScript %q", native.stderr, javaScript.stderr)
			}
			if node := onNode(t, path); node.exitCode != 0 {
				t.Fatalf("source on Node must run on: exit %d stderr %q", node.exitCode, node.stderr)
			}
		})
	}
}

func init() {
	for _, file := range []string{"cast_union_interface_lie.ts", "cast_union_interface_hidden_write.ts", "cast_union_interface_hidden_object.ts"} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"internal/oracle/testdata/" + file, true, true})
	}
}

// Two interfaces share one kind (Compiler's pin on #b5w3ycg slice 4): a MethodDeclaration whose name is an Identifier
// passes the kind test of a PrivateIdentifierMethodDeclaration, alone or in a union of kinds, since the tag proves the
// kind, not the layout. The read the narrower interface promises and the value lacks stops at the read through the
// view, with the view's own message, on both backends alike, never at the cast and never reading through, while Node
// runs on.
func TestKindCastSharedKindStopsAtTheRead(t *testing.T) {
	t.Parallel()
	for _, fixture := range []string{"cast_kind_shared_fails.ts", "cast_kind_union_shared_fails.ts"} {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			program, path := castFixture(t, fixture)
			native, _ := natively(t, program)
			javaScript := onJavaScriptBackend(t, program)
			for backend, result := range map[string]run{"native": native, "JavaScript": javaScript} {
				if result.exitCode != 70 || string(result.stdout) != "casting\n" || !strings.HasPrefix(string(result.stderr), "adamic: panic: field read failed:") || strings.Contains(string(result.stderr), "cast failed") {
					t.Errorf("%s: exit %d, stdout %q, stderr %q; want 70 at the read, never at the cast", backend, result.exitCode, result.stdout, result.stderr)
				}
			}
			if string(native.stderr) != string(javaScript.stderr) {
				t.Errorf("the backends stop differently: native %q, JavaScript %q", native.stderr, javaScript.stderr)
			}
			if node := onNode(t, path); node.exitCode != 0 || string(node.stdout) != "casting\nundefined\n" {
				t.Fatalf("source on Node must run on: exit %d stdout %q", node.exitCode, node.stdout)
			}
		})
	}
}

func init() {
	for _, file := range []string{"cast_kind_shared_fails.ts", "cast_kind_union_shared_fails.ts"} {
		fixtures = append(fixtures, struct {
			path    string
			lowers  bool
			checked bool
		}{"internal/oracle/testdata/" + file, true, true})
	}
}
