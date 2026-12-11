package lower

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

func init() { narrowingViewOriginsJudged = &narrowingViewOriginsRecord{} }

// narrowingViewTypes is the graphql port's outline() cut down (graphql/main.ts in cohere's adamic/): a field whose
// value is narrowed, an arm holding a readonly array view contract, and calls that may write the field again, so the
// floor reads the field through a checked view of each arm it was narrowed to (narrowedArmView). Open holds the whole
// open enum as its kind, so a narrowing to Kind.List keeps Open beside List and has no literal tag to test: a narrowing
// by a literal tag registers no view, its read's tag tested in the view's place (narrowingTagCheck), so these rows keep
// a narrowing with views.
const narrowingViewTypes = `enum Kind { Text = 1, List = 2 }
type Text = { readonly kind: Kind.Text; readonly text: string };
type List = { readonly kind: Kind.List; readonly nodes: readonly number[] };
type Open = { readonly kind: Kind; readonly nodes: readonly number[] };
type Value = Text | List | Open;
interface Field { value: Value }
const list: List = { kind: Kind.List, nodes: [1, 2, 3] };
const text: Text = { kind: Kind.Text, text: 'hi' };
function keep(field: Field): void { field.value = field.value; }
function reset(field: Field): void { field.value = text; }
`

// narrowingViewLocal is the local array beside the narrowing, pushed and then sliced, which no view reaches.
const narrowingViewLocal = "  return parts.slice(0).join(',');\n}\n"

// narrowingViewSources are the narrowings of #ga8cxre whose every read the floor keeps: the graphql shape, and a
// stale arm.
var narrowingViewSources = []struct{ name, source string }{
	{"graphql shape", narrowingViewTypes + `function outline(field: Field): string {
  const parts: string[] = [];
  if (field.value.kind === Kind.List) {
    keep(field);
    parts.push(String(field.value.nodes.length));
  }
` + narrowingViewLocal + "console.log(outline({ value: list }));\nconsole.log(outline({ value: text }));\n"},
	{"stale arm", narrowingViewTypes + `function outline(field: Field): string {
  const parts: string[] = [];
  if (field.value.kind === Kind.List) {
    reset(field);
    const copy = field.value.nodes.slice(0);
    parts.push(String(copy.length));
  }
` + narrowingViewLocal + "console.log(outline({ value: list }));\n"},
}

// A narrowing view's value enters it at each read the floor sent through it, so each such read's lowered value is
// its origin, as a cast's value is a cast's (Adamic's ruling on #ga8cxre). What the views do reach still stops: a
// stale arm's array sliced, a cast that makes the viewed readonly array writable. A type predicate over an open
// interface registers its view with no read the floor sent through it, so a field it narrows stays Unknown. The
// local beside it, pushed and sliced, is confined (confined_sites.go), but the array its slice makes is no allocation
// the flow graph tracks, so that array's join stops.
func TestNarrowingViewOriginsLower(test *testing.T) {
	test.Parallel()
	const slice = "a checked view's array read through slice (not checked yet)"
	writable := narrowingViewTypes + `function outline(field: Field): string {
  const parts: string[] = [];
  if (field.value.kind === Kind.List) {
    keep(field);
    const writable = field.value.nodes as number[];
    writable.push(4);
    parts.push(String(writable.length));
  }
` + narrowingViewLocal + "console.log(outline({ value: list }));\n"
	predicate := `interface Node { readonly kind: number }
interface Leaf extends Node { readonly kind: 1; readonly text: string }
interface ListNode extends Node { readonly kind: 2; readonly nodes: readonly number[] }
function isList(node: Node): node is ListNode { return node.kind === 2; }
interface Holder { value: Node }
const list: ListNode = { kind: 2, nodes: [1, 2, 3] };
const leaf: Leaf = { kind: 1, text: 'hi' };
function outline(holder: Holder): string {
  const parts: string[] = [];
  if (isList(holder.value)) {
    parts.push(String(holder.value.nodes.length));
  }
` + narrowingViewLocal + "console.log(outline({ value: list }));\nconsole.log(outline({ value: leaf }));\n"
	for _, row := range []struct{ name, source, stop string }{
		{narrowingViewSources[1].name, narrowingViewSources[1].source, slice},
		{"writable cast", writable, "a cast that makes a viewed readonly array writable"},
		{"type predicate", predicate, "a checked view's array read through join (not checked yet)"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, row.source, ".ts")
			if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), row.stop) {
				test.Fatalf("want a stop with %q, got %v", row.stop, lowerSourceAsError)
			}
		})
	}
}

// Every read the floor sends through a narrowing view lowers and gives the view its value, so every such view is
// resolved, its nil given way to what its reads lowered to (narrowingViewOriginsJudged). A read that never lowered
// would leave its view Unknown, which no output shows while the values it resolves to have an Unknown reach of their
// own: the graphql shape's reads are of field.value, which its calls write through a parameter, so its local's slice
// still stops, and the stale arm stops either way. The writable cast isn't a row: it stops before the floor keeps
// any read, so it has no read or view to judge.
func TestNarrowingViewOriginsResolved(test *testing.T) {
	test.Parallel()
	for _, row := range narrowingViewSources {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			path := writeAgreementSource(test, "main.ts", row.source)
			loaded, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatalf("Load: %v", loadError)
			}
			// The views' judgment is what's asked here: a row may still stop after the floor's reads lowered, so the
			// stop is said only beside a judgment that fails.
			_, lowerError := Lower(context.Background(), loaded)
			narrowingViewOriginsJudged.mutex.Lock()
			judgment, judged := narrowingViewOriginsJudged.judged[filepath.Dir(path)]
			narrowingViewOriginsJudged.mutex.Unlock()
			if !judged ||
				judgment.reads == 0 ||
				judgment.views == 0 ||
				judgment.unlowered != 0 ||
				judgment.unresolved != 0 ||
				judgment.valueless != 0 {
				test.Fatalf(
					"want every read lowered and every view resolved with a value, got judged %v, %+v (Lower: %v)",
					judged,
					judgment,
					lowerError,
				)
			}
		})
	}
}
