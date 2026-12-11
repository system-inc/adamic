package lower

import (
	"reflect"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// A narrowing site's tag test wraps only the value the site hands its reader (narrowingTagCheck): the cast's value
// is the site's own read, the binding's local an ir.Read of it and the property's an ir.Property, so every pass that
// reads the local or the field by its own shape (moves, last use, ownership, the flow graph) still finds it there. A
// narrowing with no literal tag, one that keeps an arm holding the whole open enum as its kind, keeps its checked
// views and has no test.
func TestNarrowingTagCheckWrapsOnlyTheSiteValue(test *testing.T) {
	test.Parallel()
	const binding = `type A = { kind: 'A'; readonly nodes: readonly number[] };
type B = { kind: 'B' };
type D = A | B;
let d: D = { kind: 'A', nodes: [1, 2] };
function repoint(): void { d = { kind: 'B' }; }
function read(): void {
  if (d.kind === 'A') {
    repoint();
    console.log(String(d.nodes.length));
  }
}
read();
`
	const property = `type Text = { readonly kind: 'text'; readonly text: string };
type List = { readonly kind: 'list'; readonly nodes: readonly number[] };
type Value = Text | List;
interface Field { value: Value }
function keep(field: Field): void { field.value = field.value; }
function count(field: Field): string {
  if (field.value.kind === 'list') {
    keep(field);
    return String(field.value.nodes.length);
  }
  return 'none';
}
console.log(count({ value: { kind: 'list', nodes: [1] } }));
`
	const untagged = `enum Kind { Text = 1, List = 2 }
type Text = { readonly kind: Kind.Text; readonly text: string };
type List = { readonly kind: Kind.List; readonly nodes: readonly number[] };
type Open = { readonly kind: Kind; readonly nodes: readonly number[] };
type Value = Text | List | Open;
interface Field { value: Value }
function keep(field: Field): void { field.value = field.value; }
function count(field: Field): string {
  if (field.value.kind === Kind.List) {
    keep(field);
    return String(field.value.nodes.length);
  }
  return 'none';
}
console.log(count({ value: { kind: Kind.List, nodes: [1] } }));
`
	for _, row := range []struct {
		name, source, message string
		value                 reflect.Type
	}{
		{"binding", binding, "narrowing failed: d is no longer kind 'A'", reflect.TypeFor[ir.Read]()},
		{
			"property",
			property,
			"narrowing failed: field.value is no longer kind 'list'",
			reflect.TypeFor[ir.Property](),
		},
		{"no literal tag", untagged, "", nil},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			program, lowerSourceAsError := lowerSourceAs(test, row.source, ".ts")
			if lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
			var casts []ir.CheckedCast
			visit := func(node any) bool {
				if cast, isCast := node.(ir.CheckedCast); isCast &&
					strings.HasPrefix(cast.Message, "narrowing failed: ") {
					casts = append(casts, cast)
				}
				return true
			}
			walk(program.Main, visit)
			for _, function := range program.Functions {
				walk(function.Body, visit)
			}
			if row.value == nil {
				if len(casts) != 0 || len(program.ViewOrigins) == 0 {
					test.Fatalf(
						"want the checked view and no tag test, got %d view origins and %+v",
						len(program.ViewOrigins),
						casts,
					)
				}
				return
			}
			if len(casts) == 0 {
				test.Fatal("want the site's tag test, got none")
			}
			for _, cast := range casts {
				if cast.Message != row.message || reflect.TypeOf(cast.Value) != row.value {
					test.Fatalf("want %q over a %v, got %q over a %T", row.message, row.value, cast.Message, cast.Value)
				}
			}
		})
	}
}
