package lower

import (
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
)

// confinedReadsUnlowered marks a program whose narrowing reads the test seam leaves unlowered.
const confinedReadsUnlowered = "// narrowing reads left unlowered\n"

func init() {
	narrowingReadsLeftUnlowered = func(file *ast.SourceFile) bool {
		return strings.HasPrefix(file.Text(), confinedReadsUnlowered)
	}
}

// confinedViewLocal is the local beside the narrowing, pushed and then sliced and joined, with only the length of the
// array the slice makes read.
const confinedViewLocal = "  const kept = parts.slice(0);\n  return String(kept.length) + ':' + parts.join(',');\n}\n"

// confinedViewOutline is the graphql shape's outline() (narrowingViewSources' first) with more before its return:
// field.value's reads reach a field its calls write through a parameter, so the viewed set is Unknown, and parts is
// a local array pushed beside them.
func confinedViewOutline(before, tail string) string {
	return narrowingViewTypes + `function keep2(xs: string[]): void { console.log(String(xs.length)); }
function sink(xs: string[]): void { console.log(String(xs.length)); }
function outline(field: Field): string {
  const parts: string[] = [];
  switch (field.value.kind) {
    case 'text':
      keep(field);
      parts.push(field.value.text);
      break;
    case 'list':
      keep(field);
      parts.push(String(field.value.nodes.length));
      break;
  }
` + before + tail + "console.log(outline({ value: list }));\nconsole.log(outline({ value: text }));\n"
}

// Where the viewed set is Unknown, an array whose every site is an object that never leaves the function that made it
// isn't demanded for that alone (Adamic's ruling on #ga8cxre): no view built from a value that came from outside can
// hand such an object out, and it's viewed only through what the function stores into it, which checkViewArrays'
// fixpoint marks (confined_sites.go). So the graphql shape's local, pushed, sliced and joined, lowers and agrees with
// Node on sanitized native and the JavaScript backend, and so does a cast of a parameter, whose reach is Unknown,
// beside such a local. The array the slice makes is no allocation the flow graph tracks, so its reach is Unknown, and
// it's still demanded: read whole, by its join, it stops, failing closed. What hands the local off still stops at its
// slice, as fresh's escape walk answers (fresh.Confined): handed to a call, alone or through an alias, returned,
// captured by a closure, captured by a closure a library method is handed, and mapped, even with a one-parameter
// callback, since map hands its callback the array. So does a confined local that stores a viewed array, which the
// fixpoint marks viewed, and a literal handed straight to a call, whose site is no local's Declare or Assign and so may
// escape, failing closed. And while a narrowing view is unresolved, a read of it having lowered by some road other
// than expression, confinement excuses nothing, since that view gave it no value to read the locals it holds from
// (Language's must): the graphql shape with its narrowing reads left unlowered by the test seam stops at its slice.
// Mutants (confined-unknown-view.mutants.md): the query answering confined always, the push mark dropped, a site
// that isn't a local's Declare or Assign answered confined, and confinement trusted with a narrowing view unresolved.
func TestConfinedUnknownViewArrays(test *testing.T) {
	test.Parallel()
	const slice = "a checked view's array read through slice (not checked yet)"
	const join = "a checked view's array read through join (not checked yet)"
	parameterCast := `interface Base { readonly kind: string }
interface Holder extends Base { readonly kind: 'holder'; readonly items: readonly number[] }
function outline(p: Base): string {
  const parts: string[] = [];
  const held = (p as Holder).items;
  parts.push(String(held.length));
  const kept = parts.slice(0);
  return String(kept.length) + ':' + parts.join(',');
}
const holder: Holder = { kind: 'holder', items: [1, 2] };
console.log(outline(holder));
`
	storesViewed := narrowingViewTypes + `function outline(field: Field): string {
  const parts2: (readonly number[])[] = [];
  if (field.value.kind === 'list') {
    keep(field);
    parts2.push(field.value.nodes);
  }
  return String(parts2.slice(0).length);
}
console.log(outline({ value: list }));
`
	returned := narrowingViewTypes + `function build(field: Field): string[] {
  const parts: string[] = [];
  if (field.value.kind === 'list') {
    keep(field);
    parts.push(String(field.value.nodes.length));
  }
  const copy = parts.slice(0);
  console.log(String(copy.length));
  return parts;
}
console.log(String(build({ value: list }).length));
`
	for _, row := range []struct{ name, source, stop string }{
		{"graphql shape", confinedViewOutline("", confinedViewLocal), ""},
		{"an unresolved narrowing view", confinedReadsUnlowered + confinedViewOutline("", confinedViewLocal), slice},
		{"the slice's array read whole", confinedViewOutline("", narrowingViewLocal), join},
		{"parameter cast", parameterCast, ""},
		{"stores a viewed array", storesViewed, slice},
		{"handed to a call", confinedViewOutline("  keep2(parts);\n", confinedViewLocal), slice},
		{
			"an alias handed to a call",
			confinedViewOutline("  const q = parts;\n  keep2(q);\n", confinedViewLocal),
			slice,
		},
		{"returned", returned, slice},
		{
			"captured by a closure",
			confinedViewOutline(
				"  const count = (): number => parts.length;\n  console.log(String(count()));\n",
				confinedViewLocal,
			),
			slice,
		},
		{
			"captured by a closure forEach is handed",
			confinedViewOutline("  parts.forEach((x) => { console.log(x); sink(parts); });\n", confinedViewLocal),
			slice,
		},
		{
			"mapped with a one-parameter callback",
			confinedViewOutline(
				"  const loud = parts.map((x) => x + '!');\n  console.log(String(loud.length));\n",
				confinedViewLocal,
			),
			slice,
		},
		{
			"a literal handed straight to a call",
			confinedViewOutline("  console.log(sliced(['x']));\n", confinedViewLocal) +
				"function sliced(xs: string[]): string { return String(xs.slice(0).length); }\n",
			slice,
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			if row.stop == "" {
				nativeClass, javascriptClass, observed := narrowedArmViewClasses(test, row.source)
				if nativeClass != "AGREE" || javascriptClass != "AGREE" {
					test.Fatalf(
						"want AGREE on both backends, got native %s and JavaScript %s; %s",
						nativeClass,
						javascriptClass,
						observed,
					)
				}
				return
			}
			_, lowerSourceAsError := lowerSourceAs(test, row.source, ".ts")
			if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), row.stop) {
				test.Fatalf("want a stop with %q, got %v", row.stop, lowerSourceAsError)
			}
		})
	}
}

// confinedViewMade is a function that makes a view over a local object holding a local array, beside a local array
// no view's value reaches (Language's must on #ga8cxre, through a view a .ts lowering admits).
const confinedViewMade = `interface Wide { readonly kind: string; readonly xs: readonly (number | string)[] }
interface Narrow extends Wide { readonly kind: 's'; readonly xs: readonly string[] }
function f(): string {
  const parts: string[] = [];
  parts.push('p');
  const inner: (number | string)[] = [1, 'a'];
  const box: Wide = { kind: 's', xs: inner };
  const seen = box as Narrow;
  const cell = seen.xs[0];
  return parts.join(',') + (cell === undefined ? 'none' : cell.toUpperCase());
}
try { console.log(f()); } catch (error) { console.log('threw'); }
`

// A view made inside the function over anything that holds a local array hands the array off (Adamic's ruling (a)
// on #ga8cxre, Language's must): the view gives out what it holds as the view's type, so an array it holds is never
// confined, whatever reach the view's origin has. Here the cast's origin reads box, which holds inner, so inner isn't
// confined, while parts, which no view's value reads, is. The program's view read stops loudly at the checked
// element on sanitized native and the JavaScript backend, exit 70, where Node throws. Mutant
// (confined-unknown-view.mutants.md): the views not handed to the query, today's bare skip, and inner is confined.
func TestConfinedSitesTakeViews(test *testing.T) {
	test.Parallel()
	program, lowerSourceAsError := lowerSourceAs(test, confinedViewMade, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("want the program lowered, got %v", lowerSourceAsError)
	}
	sites := newConfinedSites(program)
	for _, row := range []struct {
		local    string
		confined bool
	}{{"inner", false}, {"parts", true}} {
		site, found := declaredSite(program, row.local)
		if !found {
			test.Fatalf("no allocation site declares %s", row.local)
		}
		if got := sites.confined(site); got != row.confined {
			test.Errorf("%s: confined %v, want %v", row.local, got, row.confined)
		}
	}
	nativeClass, javascriptClass, observed := narrowedArmViewClasses(test, confinedViewMade)
	if nativeClass != "STOP" || javascriptClass != "STOP" {
		test.Fatalf(
			"want STOP on both backends, got native %s and JavaScript %s; %s",
			nativeClass,
			javascriptClass,
			observed,
		)
	}
}

// declaredSite is the allocation site of the literal a Declare of the local named name holds, in any function.
func declaredSite(program *ir.Program, name string) (int, bool) {
	site, found := 0, false
	visit := func(node any) bool {
		if declare, isDeclare := node.(ir.Declare); isDeclare && program.Locals[declare.Local].Name == name {
			site, found = allocationSite(declare.Value)
		}
		return !found
	}
	walk(program.Main, visit)
	for _, function := range program.Functions {
		walk(function.Body, visit)
	}
	return site, found
}

// A narrowing view with reads and no slot is unresolved, so confinement excuses nothing while one stands (Language's
// second must on #ga8cxre): narrowingOrigin gives values only through a slot, so none of its reads gives confinement
// a local. Given the slot, the same lowered read resolves it, so the row isn't vacuous. Mutant
// (confined-unknown-view.mutants.md): the slotless check dropped.
func TestNarrowingViewWithoutASlotIsUnresolved(test *testing.T) {
	test.Parallel()
	var origins narrowingViewOrigins
	origins.made()
	read := &ast.Node{}
	key := narrowedCheckedViewKey{}
	origins.keys[read] = []narrowedCheckedViewKey{key}
	origins.sites[key] = []*ast.Node{read}
	origins.lowered[read] = true
	if origins.allResolved() {
		test.Fatal("a view with a lowered read and no slot reads as resolved")
	}
	origins.slots[key] = 0
	if !origins.allResolved() {
		test.Fatal("a view whose slot and every read stand reads as unresolved")
	}
}
