package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

func TestViewArrayReadonlyDescriptor(test *testing.T) {
	test.Parallel()
	for _, spelling := range []string{"readonly Node[]", "ReadonlyArray<Node>", "Node[]"} {
		test.Run(spelling, func(test *testing.T) {
			test.Parallel()
			lowering, target, release := mixedUnionLowering(
				test,
				"interface Node {readonly kind:number} type Target="+spelling+";",
			)
			defer release()
			node := lowering.program.Files()[0].Statements.Nodes[0]
			id, viewContractError := lowering.viewContract(node, target)
			if viewContractError != nil {
				test.Fatal(viewContractError)
			}
			contract := lowering.result.ViewContracts[id-1]
			wantReadonly := spelling != "Node[]"
			if contract.Kind != ir.ViewArray || contract.Element == 0 || contract.ArrayReadonly != wantReadonly {
				test.Fatalf("lost array contract: %#v", contract)
			}
		})
	}
}

func TestViewMutableArrayFieldNotYet(test *testing.T) {
	test.Parallel()
	for _, field := range []string{"items: Node[]", "readonly items: Node[]", "readonly items: Node[] | undefined"} {
		test.Run(field, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, `interface Node {readonly kind:number}
interface Holder {readonly kind:'Holder'; `+field+`}
const raw = {kind:'Holder' as const, items:[{kind:1}]};
const base:{readonly kind:'Holder'}=raw;
const holder = base as Holder;
console.log(String(holder.items !== undefined));`, ".ts")
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) || notYet.What != "a checked view of mutable array field items" {
				test.Fatalf("want mutable-array NotYet at read, got %v", lowerSourceAsError)
			}
		})
	}
}

func TestViewReadonlyArrayLengthIsRaw(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, `interface Node {readonly kind:number}
interface Holder {readonly kind:'Holder'; readonly items:readonly Node[]}
const raw = {kind:'Holder' as const, items:[{kind:1}]};
const base:{readonly kind:'Holder'}=raw;
const holder = base as Holder;
console.log(String(holder.items.length));`, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("length reads no element: %v", lowerSourceAsError)
	}
}

func TestViewMutableArrayFieldUndemanded(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, `interface Node {readonly kind:number}
interface Holder {readonly kind:'Holder'; readonly items:Node[]}
const raw = {kind:'Holder' as const, items:[{kind:1}]};
const base:{readonly kind:'Holder'}=raw;
const holder = base as Holder;
console.log(holder.kind);`, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("unused mutable field refused at cast: %v", lowerSourceAsError)
	}
}

// The source inventory grows with IR, while each admitted handout names a real
// oracle pin and must actually lower to a checked load or callback annotation.
func TestViewArrayAllowlist(test *testing.T) {
	test.Parallel()
	listed := map[string]bool{}
	for kind := range viewArrayRoads {
		listed[kind.Name()] = true
	}
	for name := range irOperandHolders(test) {
		if strings.HasPrefix(name, "Array") && !listed[name] {
			test.Errorf("ir.%s has no array-road classification", name)
		}
	}
	pins := map[string]string{
		"index":         "index-good",
		"at":            "at-lie",
		"for-of":        "for-of-good",
		"values":        "values-lie",
		"forEach":       "forEach-good",
		"map":           "map-good",
		"filter":        "filter-good",
		"some":          "some-good",
		"every":         "every-good",
		"find":          "find-good",
		"findIndex":     "findIndex-good",
		"findLast":      "findLast-good",
		"findLastIndex": "findLastIndex-good",
		"reduce":        "reduce-good",
	}
	for road, pin := range pins {
		test.Run(road, func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile(filepath.Join("../../tests/oracle/testdata/views_v3", pin+".ts"))
			if readError != nil {
				test.Fatal(readError)
			}
			program, lowerSourceAsError := lowerSourceAs(test, string(source), ".ts")
			if lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
			found := false
			inspect := func(node any) bool {
				switch value := node.(type) {
				case ir.ViewElement:
					found = found ||
						((road == "index" || road == "at" || road == "values") && (road != "at" || value.Relative))
				case ir.ForOf:
					found = found || (road == "for-of" && value.ElementCheck != nil)
				case ir.ArrayMap:
					found = found || (road == "map" && value.ElementCheck != nil)
				case ir.ArrayReduce:
					found = found || (road == "reduce" && value.ElementCheck != nil)
				case ir.ArrayVisit:
					found = found || (road == value.Method && value.ElementCheck != nil)
				}
				return true
			}
			walk(program.Main, inspect)
			for _, function := range program.Functions {
				walk(function.Body, inspect)
			}
			if !found {
				test.Fatalf("%s does not exercise the checked %s road", pin, road)
			}
		})
	}
	for kind, road := range viewArrayRoads {
		if road.handout || road.noElement {
			continue
		}
		test.Run(kind.Name(), func(test *testing.T) {
			test.Parallel()
			source := ir.Read{Of: ir.Array}
			value := reflect.New(kind).Elem()
			field := value.FieldByName("Array")
			if kind == reflect.TypeFor[ir.ParallelMap]() {
				field = value.FieldByName("Items")
			}
			if kind == reflect.TypeFor[ir.ArrayFrom]() {
				expression, isExpression := value.Interface().(ir.Expression)
				if !isExpression {
					test.Fatalf("a %v isn't an ir.Expression", kind)
				}
				if viewReadOf(nil, expression) != viewReadNotYet {
					test.Fatal("Array.from must fail closed")
				}
				return
			}
			if !field.IsValid() {
				test.Fatalf("denied road has no array operand: %v", kind)
			}
			field.Set(reflect.ValueOf(source))
			evaluated, isExpression := value.Interface().(ir.Expression)
			if !isExpression {
				test.Fatalf("a %v isn't an ir.Expression", kind)
			}
			program := &ir.Program{
				ViewOrigins:   []ir.Expression{source},
				ViewContracts: []ir.ViewContract{{Kind: ir.ViewArray, ArrayReadonly: true}},
				Main:          []ir.Statement{ir.Evaluate{Value: evaluated}},
			}
			lowering := &lowering{result: program}
			var stop *NotYet
			if checkViewArraysError := lowering.checkViewArrays(); !errors.As(checkViewArraysError, &stop) ||
				!strings.Contains(stop.What, road.member) {
				test.Fatalf("unchecked %s road did not fail closed: %v", road.member, checkViewArraysError)
			}
		})
	}
}

// keyedProgram is a program lowered with its element key kept, so a test can read the key and ask
// it about the program's own reads.
type keyedProgram struct {
	key      *viewElementKey
	lowering *lowering
	entry    *ast.SourceFile
}

// lowerKeyed lowers the file at path once, with no second lowering when the key misses, which is
// lowerCheckedWithCycleTypes' fallback. The lowering is nil when it fails.
func lowerKeyed(test *testing.T, path string) (keyedProgram, error) {
	test.Helper()
	loaded, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	entry := loaded.Files()[0]
	check, release := loaded.Checker(context.Background(), entry)
	test.Cleanup(release)
	key := &viewElementKey{}
	built, lowerWithElementKeyError := lowerWithElementKey(
		key,
		loaded,
		check,
		entry,
		nil,
		false,
		false,
		ModuleFormatEcmaScript,
		false,
		nil,
	)
	return keyedProgram{key: key, lowering: built, entry: entry}, lowerWithElementKeyError
}

// elementAccesses is every array[index] in a file, in source order.
func elementAccesses(entry *ast.SourceFile) []*ast.Node {
	var found []*ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindElementAccessExpression {
			found = append(found, node)
		}
		node.ForEachChild(visit)
		return false
	}
	entry.AsNode().ForEachChild(visit)
	return found
}

// loweredElementChecks is the ViewType of every checked element read a lowered program keeps, and
// how many implicit handouts keep an element check.
func loweredElementChecks(program *ir.Program) ([]string, int) {
	var reads []string
	handouts := 0
	inspect := func(node any) bool {
		switch value := node.(type) {
		case ir.ViewElement:
			reads = append(reads, value.ViewType)
		case ir.ForOf:
			if value.ElementCheck != nil {
				handouts++
			}
		case ir.ArrayMap:
			if value.ElementCheck != nil {
				handouts++
			}
		case ir.ArrayVisit:
			if value.ElementCheck != nil {
				handouts++
			}
		case ir.ArrayReduce:
			if value.ElementCheck != nil {
				handouts++
			}
		}
		return true
	}
	walk(program.Main, inspect)
	for _, function := range program.Functions {
		walk(function.Body, inspect)
	}
	return reads, handouts
}

// The key checks an element read only where the program views an array whose element type is
// comparable to the read's (Lower's ruling on #6wfvfhm). A program that views no array, here one
// that views a plain Holder, asks no read for a check, so none is built and it lowers as main does.
// Node shares no field with Holder, so a Holder view can't be held as a Node, and main's V2 rule for
// a read through a type a view may reach doesn't stop node.id.
func TestViewElementKeyViewsNoArray(test *testing.T) {
	test.Parallel()
	keyed, lowerKeyedError := lowerKeyed(
		test,
		writeAgreementSource(test, "main.ts", `interface Holder { readonly kind: 'Holder'; readonly count: number; }
interface Node { readonly id: number; }
const raw = {kind: 'Holder' as const, count: 2};
const base: {readonly kind: 'Holder'} = raw;
const holder = base as Holder;
const tokens: number[] = [3, 4];
const nodes: Node[] = [{id: 1}];
let total = 0;
for (const token of tokens) total += token;
const kinds = nodes.map((node: Node) => node.id);
const first = nodes[0];
console.log(String(tokens[1]));
console.log(String(kinds.length));
console.log(String(total));
console.log(String(first?.id));
console.log(String(holder.count));
`),
	)
	if lowerKeyedError != nil {
		test.Fatal(lowerKeyedError)
	}
	if keyed.key.every || len(keyed.key.order) != 0 || len(keyed.key.misses) != 0 {
		test.Fatalf(
			"a program that views no array keyed every %t, viewed %d, missed %v",
			keyed.key.every,
			len(keyed.key.order),
			keyed.key.misses,
		)
	}
	for _, access := range elementAccesses(keyed.entry) {
		check, viewArrayElementCheckError := keyed.lowering.viewArrayElementCheck(
			access,
			access.AsElementAccessExpression().Expression,
		)
		if viewArrayElementCheckError != nil || check != nil {
			test.Errorf(
				"%s: a read in a program that views no array was given a check: %#v, %v",
				keyed.lowering.program.Where(access),
				check,
				viewArrayElementCheckError,
			)
		}
	}
	if reads, handouts := loweredElementChecks(keyed.lowering.result); len(reads) != 0 || handouts != 0 {
		test.Fatalf("a program that views no array kept checked reads %v and %d checked handouts", reads, handouts)
	}
}

// A program that views Node[] checks its Node reads, and marks its number[] reads unrelated: they
// can't hand out a viewed element, so they read raw and never stop as unchecked.
func TestViewElementKeyMarksUnrelatedReads(test *testing.T) {
	test.Parallel()
	keyed, lowerKeyedError := lowerKeyed(
		test,
		writeAgreementSource(test, "main.ts", `interface Node { readonly kind: number; }
interface Base { readonly tag: 1; }
interface SyntaxList extends Base { readonly _children: readonly Node[]; }
const raw = {tag:1 as const, _children:[{kind:1}]};
const base: Base = raw;
const view = base as SyntaxList;
const tokens: number[] = [3, 4];
let total = 0;
for (const token of tokens) total += token;
const child = view._children[0];
console.log(String(tokens[1]));
console.log(String(total));
console.log(String(child?.kind));
`),
	)
	if lowerKeyedError != nil {
		test.Fatal(lowerKeyedError)
	}
	if keyed.key.every || len(keyed.key.order) == 0 || len(keyed.key.misses) != 0 {
		test.Fatalf("keyed every %t, viewed %d, missed %v", keyed.key.every, len(keyed.key.order), keyed.key.misses)
	}
	for _, access := range elementAccesses(keyed.entry) {
		check, viewArrayElementCheckError := keyed.lowering.viewArrayElementCheck(
			access,
			access.AsElementAccessExpression().Expression,
		)
		if viewArrayElementCheckError != nil || check == nil {
			test.Fatalf("%s: no check or mark: %v", keyed.lowering.program.Where(access), viewArrayElementCheckError)
		}
		if unrelated := check.ViewType == "number"; check.Unrelated != unrelated || !unrelated && check.Contract == 0 {
			test.Errorf("%s: a read of %s keyed %#v", keyed.lowering.program.Where(access), check.ViewType, check)
		}
	}
	reads, handouts := loweredElementChecks(keyed.lowering.result)
	if len(reads) != 1 || reads[0] != "Node" || handouts != 0 {
		test.Fatalf("want the one checked Node read, got reads %v and %d checked handouts", reads, handouts)
	}
}

// filter with a type predicate hands a viewed Node out as an Identifier, and Node isn't assignable
// to Identifier, so the key relates them both ways and the Identifier read stays checked. With the
// relation one way, T assignable to E only, this goes red (view_elements.mutants.md).
func TestViewElementKeyPredicateFilter(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs("../../tests/oracle/testdata/views_v3/filter-predicate-good.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	keyed, lowerKeyedError := lowerKeyed(test, path)
	if lowerKeyedError != nil {
		test.Fatal(lowerKeyedError)
	}
	if keyed.key.every || len(keyed.key.misses) != 0 {
		test.Fatalf("keyed every %t, missed %v", keyed.key.every, keyed.key.misses)
	}
	reads, _ := loweredElementChecks(keyed.lowering.result)
	if !strings.Contains(strings.Join(reads, ","), "Identifier") {
		test.Fatalf("the predicate-narrowed read is unchecked: checked reads %v", reads)
	}
}

// Lower's condition on the key: every array contract lowering makes is one the pre-pass saw. One it
// didn't is a read the key may have left raw, and lowerCheckedWithCycleTypes then lowers again with
// every read checked. Each views_v3 fixture must decide and need no second lowering.
// Ruling: Adamic.md#casts.view-element-read.
func TestViewElementKeyAgreesWithLowering(test *testing.T) {
	test.Parallel()
	// Reads: go/tests/oracle/testdata/views_v3/*.ts
	paths, globError := filepath.Glob("../../tests/oracle/testdata/views_v3/*.ts")
	if globError != nil || len(paths) == 0 {
		test.Fatalf("no fixtures: %v", globError)
	}
	for _, path := range paths {
		// console.ts stops at the prelude's check, before lowering (go/tests/oracle's TestViewArrayConsole).
		if filepath.Base(path) == "console.ts" {
			continue
		}
		test.Run(filepath.Base(path), func(test *testing.T) {
			test.Parallel()
			// Ignored: this pin asks only whether the pre-pass saw every array contract lowering made, which a
			// lowering that stops has made too.
			keyed, _ := lowerKeyed(test, path)
			if keyed.key.every {
				test.Fatal("the pre-pass couldn't decide, so every read is checked")
			}
			if len(keyed.key.misses) != 0 {
				test.Fatalf("lowering made array contracts the pre-pass never saw: %v", keyed.key.misses)
			}
		})
	}
}

// The agreement's own guard: an array contract made where the pre-pass can't see it is a miss.
// With the miss unrecorded, this goes red (view_elements.mutants.md).
func TestViewElementKeyMissesAnUnseenArray(test *testing.T) {
	test.Parallel()
	keyed, lowerKeyedError := lowerKeyed(
		test,
		writeAgreementSource(test, "main.ts", `interface Node { readonly kind: number; }
interface Base { readonly tag: 1; }
interface SyntaxList extends Base { readonly _children: readonly Node[]; }
const raw = {tag:1 as const, _children:[{kind:1}]};
const base: Base = raw;
const view = base as SyntaxList;
const names: readonly string[] = ['a'];
console.log(String(view._children[0]?.kind));
console.log(String(names.length));
`),
	)
	if lowerKeyedError != nil {
		test.Fatal(lowerKeyedError)
	}
	if len(keyed.key.misses) != 0 {
		test.Fatalf("missed before the unseen contract: %v", keyed.key.misses)
	}
	var names *ast.Node
	for _, statement := range keyed.entry.Statements.Nodes {
		if statement.Kind == ast.KindVariableStatement {
			if declaration := statement.AsVariableStatement().DeclarationList.AsVariableDeclarationList().
				Declarations.Nodes[0]; declaration.Name().Text() == "names" {
				names = declaration
			}
		}
	}
	if names == nil {
		test.Fatal("no names declaration")
	}
	if _, viewContractError := keyed.lowering.viewContract(
		names,
		keyed.lowering.checker.GetTypeAtLocation(names.Name()),
	); viewContractError != nil {
		test.Fatal(viewContractError)
	}
	if len(keyed.key.misses) != 1 {
		test.Fatalf("an array contract the pre-pass never saw passed unnoticed: misses %v", keyed.key.misses)
	}
}

// An unrelated read isn't an unreachable one (Lower's must on #6wfvfhm): a road that hands a viewed
// Node[] to an Other[] that relates to Node neither way leaves the key no check to build. So
// checkViewArrays reads an unrelated read raw only where its array can't reach a viewed allocation, and
// stops it where it can. Today every such road already stops before the read, at the hop itself, so
// these rows pin those stops: the head that lifts one meets this rule and its read stops. The rule's
// mutant (the put-back above demanded) has no live road to turn red until then
// (view_elements.mutants.md).
// Ruling: Adamic.md#casts.view-element-read.
func TestViewElementUnrelatedButReachableStops(test *testing.T) {
	test.Parallel()
	const prelude = `interface Node { readonly kind: number; }
interface Other { readonly name: string; }
interface Base { readonly tag: 1; }
interface SyntaxList extends Base { readonly _children: readonly Node[]; }
const raw = {tag: 1 as const, _children: [{kind: 1}]};
const base: Base = raw;
const view = base as SyntaxList;
`
	for _, row := range []struct{ name, source, want string }{
		{
			"through any",
			prelude +
				"const a: any = view._children;\nconst others: readonly Other[] = a;\nconsole.log(String(others[0]?.name.length));\n",
			"a value of type any",
		},
		{
			"through as unknown as",
			prelude +
				"const others = view._children as unknown as readonly Other[];\nconsole.log(String(others[0]?.name.length));\n",
			"",
		},
		{
			"through object",
			prelude +
				"const wide: object = view._children;\nconst others = wide as readonly Other[];\nconsole.log(String(others[0]?.name.length));\n",
			"",
		},
	} {
		_, lowerSourceAsError := lowerSourceAs(test, row.source, ".ts")
		var notYet *NotYet
		var refused *Refused
		if !errors.As(lowerSourceAsError, &notYet) && !errors.As(lowerSourceAsError, &refused) {
			test.Errorf(
				"%s: got %v, want a lowering stop before an Other[] reads a viewed Node raw",
				row.name,
				lowerSourceAsError,
			)
			continue
		}
		test.Logf("%s: %v", row.name, lowerSourceAsError)
		if row.want != "" && !strings.Contains(lowerSourceAsError.Error(), row.want) {
			test.Errorf("%s: got %v, want a stop containing %q", row.name, lowerSourceAsError, row.want)
		}
	}
}

// A copy road names its read's line and column, as every other stop does (Language's should on
// #6wfvfhm, probes p01, p03, p07 and p15). slice, a spread, new Set and new Map have no checked form
// yet, so a viewed array copied through one stops, and the stop is recorded where the copy's array is
// read. Without the record, checkViewArrays reaches these roads only through IR nodes that carry no
// location, and the stop names the file alone.
// Ruling: Adamic.md#casts.view-element-read.
func TestViewCopyRoadsStopAtTheirRead(test *testing.T) {
	test.Parallel()
	const prelude = `interface Node { readonly kind: number; }
interface Base { readonly tag: 1; }
interface SyntaxList extends Base { readonly _children: readonly Node[]; readonly counts: readonly number[]; }
const raw = { tag: 1 as const, _children: [7], counts: [7] };
const base: Base = raw;
const view = base as SyntaxList;
console.log('before');
`
	unionPrelude := strings.Replace(
		prelude,
		"interface Node { readonly kind: number; }",
		"interface Node { readonly kind: 1; }\ninterface Other { readonly kind: 2; }",
		1,
	)
	unionPrelude = strings.Replace(
		unionPrelude,
		"readonly _children: readonly Node[];",
		"readonly _children: readonly Node[] | readonly Other[];",
		1,
	)
	// A wider element union whose Map arm has no contract makes the annotation fail softly.
	widenedPrelude := prelude + "const values: readonly (Node | Map<string, number>)[] = view._children;\n"
	entriesPrelude := strings.Replace(
		prelude,
		"const view = base as SyntaxList;",
		"const checked = base as SyntaxList;\nconst view: { readonly _children: readonly (Node | Map<string, number>)[] } = checked;",
		1,
	)
	for _, row := range []struct{ road, line, where string }{
		{"index", "const item = view._children[0];\n", "main.ts:9:14"},
		{"entries", "for (const [i, child] of view._children.entries()) { console.log(String(i)); }\n", "main.ts:9:1"},
		{"at", "const item = values.at(0);\n", "main.ts:9:14"},
		{"for-of", "for (const item of values) { console.log(String(item !== undefined)); }\n", "main.ts:9:1"},
		{"map", "const copy = values.map(item => 1);\n", "main.ts:9:14"},
		{"forEach", "values.forEach(item => console.log(String(item !== undefined)));\n", "main.ts:9:1"},
		{"reduce", "const count = values.reduce((count, item) => count + 1, 0);\n", "main.ts:9:15"},
		{"some", "const answer = values.some(item => true);\n", "main.ts:9:16"},
		{"every", "const answer = values.every(item => true);\n", "main.ts:9:16"},
		{"filter", "const copy = values.filter(item => true);\n", "main.ts:9:14"},
		{"find", "const item = values.find(item => true);\n", "main.ts:9:14"},
		{"findIndex", "const index = values.findIndex(item => true);\n", "main.ts:9:15"},
		{"findLast", "const item = values.findLast(item => true);\n", "main.ts:9:14"},
		{"findLastIndex", "const index = values.findLastIndex(item => true);\n", "main.ts:9:15"},
		{"concat", "const empty: readonly Node[] = [];\nconst copy = empty.concat(view._children);\n", "main.ts:9:14"},
		{"JSON.stringify", "const text = JSON.stringify(view.counts);\n", "main.ts:8:14"},
		{
			"encodeJson",
			"import { encodeJson } from 'adamic';\nconst text = encodeJson<readonly number[]>(view.counts);\n",
			"main.ts:9:14",
		},
		{"slice", "const copy = view._children.slice();\nconsole.log(String(copy[0]?.kind));\n", "main.ts:8:14"},
		{"spread", "const copy = [...view._children];\nconsole.log(String(copy[0]?.kind));\n", "main.ts:8:18"},
		{
			"Set constructor",
			"const seen = new Set(view._children);\nfor (const child of seen) {\n    console.log(String(child.kind));\n}\n",
			"main.ts:8:22",
		},
		{
			"Map constructor",
			"const byKind = new Map(view._children.map((child, index) => [index, child] as const));\nconsole.log(String(byKind.get(0)?.kind));\n",
			"main.ts:8:24",
		},
	} {
		test.Run(row.road, func(test *testing.T) {
			test.Parallel()
			source := prelude
			switch row.road {
			case "index":
				source = unionPrelude
			case "entries":
				source = entriesPrelude
			case "at", "for-of", "map", "forEach", "reduce", "some", "every", "filter", "find", "findIndex", "findLast",
				"findLastIndex":
				source = widenedPrelude
			}
			_, lowerSourceAsError := lowerSourceAs(test, source+row.line+"console.log('after');\n", ".ts")
			var notYet *NotYet
			member := row.road
			if member == "at" {
				member = "index"
			}
			if member == "encodeJson" {
				member = "JSON.stringify"
			}
			want := "a checked view's array read through " + member + " (not checked yet)"
			if !errors.As(lowerSourceAsError, &notYet) ||
				notYet.What != want ||
				!strings.HasSuffix(notYet.Where, row.where) {
				test.Fatalf("got %v, want %q at %s", lowerSourceAsError, want, row.where)
			}
		})
	}
	test.Run("JSON.stringify unviewed", func(test *testing.T) {
		test.Parallel()
		_, lowerSourceAsError := lowerSourceAs(
			test,
			prelude+"const plain: number[] = [1, 2];\nconst text = JSON.stringify(plain);\n",
			".ts",
		)
		if lowerSourceAsError != nil {
			test.Fatalf("serializer of an unviewed array stopped: %v", lowerSourceAsError)
		}
	})
}

// The caller uses inferred's unwritten SyntaxList claim, not declared's Claimed claim. The
// pre-pass sees Claimed's Node element. Even when SyntaxList narrows _children to Special[],
// lowering builds only Claimed's array contract: the miss test uses identity, while the read
// key relates Special to Node and checks it on the first lowering (#6wfvfhm).
// Ruling: Adamic.md#casts.view-element-read.
func TestViewElementKeySeesInferredPredicateWrapper(test *testing.T) {
	test.Parallel()
	const source = `interface Node { readonly kind: number; }
interface Base { readonly kind: number; }
interface Claimed extends Base { readonly kind: 1; readonly _children: readonly Node[]; }
interface SyntaxList extends Claimed { readonly label: string; }
interface Other extends Base { readonly kind: 2; }
function declared(x: Base): x is Claimed { return x.kind === 1; }
function inferred(x: SyntaxList | Other) { return declared(x); }
function use(x: SyntaxList | Other) {
    console.log(String(inferred(x) && (x._children[0]?.kind ?? 0) > 0));
}
const raw: SyntaxList = {kind: 1, label: 'list', _children: [{kind: 1}]};
use(raw);
`
	const specialSource = `interface Node { readonly kind: number; }
interface Special extends Node { readonly special: true; }
interface Base { readonly kind: number; }
interface Claimed extends Base { readonly kind: 1; readonly _children: readonly Node[]; }
interface SyntaxList extends Claimed { readonly label: string; readonly _children: readonly Special[]; }
interface Other extends Base { readonly kind: 2; }
function declared(x: Base): x is Claimed { return x.kind === 1; }
function inferred(x: SyntaxList | Other) { return declared(x); }
function use(x: SyntaxList | Other) {
    console.log(String(inferred(x) && (x._children[0]?.kind ?? 0) > 0));
}
const raw: SyntaxList = {kind: 1, label: 'list', _children: [{kind: 1, special: true}]};
use(raw);
`
	for _, row := range []struct{ name, source, element string }{
		{"Node", source, "Node"},
		{"Special", specialSource, "Special"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := row.source
			keyed, lowerKeyedError := lowerKeyed(test, writeAgreementSource(test, "main.ts", source))
			if lowerKeyedError != nil {
				test.Fatal(lowerKeyedError)
			}
			if keyed.key.every || len(keyed.key.order) != 1 || len(keyed.key.misses) != 0 {
				test.Fatalf(
					"keyed every %t, viewed %d, missed %v",
					keyed.key.every,
					len(keyed.key.order),
					keyed.key.misses,
				)
			}
			if viewed := keyed.lowering.checker.TypeToString(keyed.key.order[0]); viewed != "Node" {
				test.Fatalf("the written claim collected %s, want Node", viewed)
			}
			inferred := false
			for _, statement := range keyed.entry.Statements.Nodes {
				if statement.Kind == ast.KindFunctionDeclaration && statement.Name().Text() == "inferred" {
					claim := predicateOfSignature(
						keyed.lowering.checker,
						keyed.lowering.checker.GetSignatureFromDeclaration(statement),
					)
					inferred = statement.Type() == nil &&
						claim != nil &&
						claim.Type() != nil &&
						keyed.lowering.checker.TypeToString(claim.Type()) == "SyntaxList"
				}
			}
			if !inferred {
				test.Fatal("the wrapper no longer infers a SyntaxList predicate")
			}
			var arrays []string
			for _, contract := range keyed.lowering.result.ViewContracts {
				if contract.Kind == ir.ViewArray {
					arrays = append(arrays, contract.Name)
				}
			}
			reads, handouts := loweredElementChecks(keyed.lowering.result)
			test.Logf(
				"order=[%s], misses=%v, reads=%v, handouts=%d, array contracts=%v",
				keyed.lowering.checker.TypeToString(keyed.key.order[0]),
				keyed.key.misses,
				reads,
				handouts,
				arrays,
			)
			if len(reads) != 1 || reads[0] != row.element || handouts != 0 {
				test.Fatalf("the first lowering lost the %s check: reads %v, handouts %d", row.element, reads, handouts)
			}
			program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
			if lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
			if reads, handouts := loweredElementChecks(
				program,
			); len(reads) != 1 || reads[0] != row.element || handouts != 0 {
				test.Fatalf("the inferred predicate's read is unchecked: reads %v, handouts %d", reads, handouts)
			}
		})
	}
}

// A cast to a phantom brand is castProof's to judge, never erasedWritableViewCast's: since #gb0fqaa reads
// SortedArray<T> as its base, a writable array, the writable-cast stop saw `xs as unknown as
// SortedArray<number>` as one, and stopped main's mints and replaced main's refusal of the casts that
// aren't mints (TestBrandMintRecognitionIsExact). The plain array row is the control: a readonly array
// made writable through an unknown hop still stops here.
// Ruling: Adamic.md#casts.view-element-read.
func TestViewWritableCastLeavesBrandMints(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(
		test,
		brandMintPrelude+
			"const xs: number[] = [1, 2];\nconst sorted = xs as unknown as SortedArray<number>;\nconsole.log(String(sorted.length));\n",
		".ts",
	)
	if lowerSourceAsError != nil {
		test.Fatalf("a mint from a mutable array stopped: %v", lowerSourceAsError)
	}
	_, lowerSourceAsError = lowerSourceAs(
		test,
		"const xs: readonly number[] = [1, 2];\nconst writable = xs as unknown as number[];\nconsole.log(String(writable.length));\n",
		".ts",
	)
	var notYet *NotYet
	if !errors.As(lowerSourceAsError, &notYet) || notYet.What != "a cast that makes a viewed readonly array writable" {
		test.Fatalf("got %v, want the readonly array's writable cast to stop", lowerSourceAsError)
	}
}
