package oracle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/lower"
)

// A ReadonlyMap or ReadonlySet slot is held as a map, and every operation on it is the map's, but tsc lets
// any value with the interface's members go there. On main e4c3a163 an object literal or a class instance
// shaped like one lowered (#efx3yb9): `m.has('a')` exited 70 on the JavaScript backend ("local_1_m.has is not
// a function") where Node prints true, native clang refused the C that stored an object pointer in a map
// slot, and through a field write the native build ran and crashed. Ruled by Adamic: one check keyed on
// representation, NotYet at the value on every road into the slot (container_fit.go). Each probe pins the
// whole stop, .a and .ts, one per road (Compiler's condition on #efx3yb9's proof): a ReadonlyMap literal and
// a ReadonlySet literal as initializers, a shaped value or a literal passed as an argument, returned,
// assigned, written to a field, to an array element, in an array literal and through push, given as a Map's
// value (set) and inside a Map's type arguments, as a record literal's value, spread into a typed object, as
// a class field's initializer, and through a function value whose parameter is the shape, and a class
// instance implementing ReadonlySet, and handed by Map.forEach to a callback whose parameter is a ReadonlyMap
// (foreach_class, the library's own anonymous callback type; stopped on b4478772 already, since the
// callback's own parameter mentions the map). Two roads stop first at their own stops, on main too, and are pinned
// with them: a spread into a typed record (records.go's NotYet) and a class instance's field spread into a
// typed object (adamic/nominal-class). Intersections, both ways: a shaped value moved whole into
// { readonly m: ReadonlyMap } & { readonly tag: 1 } (slot_intersection), and { m: FakeMap } & { tag: 1 } seen as
// { readonly m: ReadonlyMap } (value_intersection), each lowered and crashed natively on b4478772. A slot that
// is itself ReadonlyMap & { tag: 1 } has no representation (objectIntersection gives none to a collection
// part), so every value of it is NotYet already, and map_member_intersection pins that stop. Depth: a class
// implementing ReadonlyMap five fields down lowered on main (native crashed, JavaScript printed false); the map slot is
// judged at any depth, so depth_5 stops at its leaf and a real Map there (depth_5_real_map, a control) lowers. Six down
// the walk is past its bound, where a non-generic pair keeps walking (#zrnkpdz) and so does a generic one that can
// reach a map, until a side is a generic growing deeper on the walk's path (typeNesting, #rt5evf5): depth_6 stops at
// its leaf, depth_6_real_map, a real Map six fields into a literal, lowers (it stopped at the bound before
// #zrnkpdz), and depth_6_generic, a real Map in a Box<T> five fields down, lowers (it stopped at the bound
// before #rt5evf5 head 2). Growing generics are pinned where the walk is handed their types directly
// (go/compiler/lower's TestContainerFitBoundsGrowingGenerics), since a program built of them stops on another
// wall first (#fzx0j5z). tsc's shape, a node narrowed from Node walked against Node through its parent chain
// past the bound: parent_chain lowers, and parent_chain_fake, whose fifth link holds a FakeMap where Node
// holds a ReadonlyMap, stops. A pair judged whole is kept program-wide, and a fit that leaned on a pair
// still being judged is kept only once that pair fits: stale_yes_cycle's first site walks V2 against T2
// inside V1 against T1, which stops on its second field and is swallowed by a union member that fits, so V2
// against T2, assumed to fit while V1 against T1 was in progress, must stop at the second site that meets it
// alone. The controls lower and agree with Node on sanitized, release and JavaScript: a real Map seen as a
// ReadonlyMap, a real Set seen as a ReadonlySet, an array seen as a ReadonlyArray, a real Map five fields
// down, a real Map in a Box<T> five fields down, and a real Map moved whole into the intersection slot.
// Mutant: containerWhereOtherGoes answering "" lowers the probes that stop at it, each red; the two
// pinned at their own stops stay green.
// Mutant (#zrnkpdz): a held fit kept at once, before the pair it leaned on finished, reddens
// stale_yes_cycle. Since #rt5evf5 head 2 a pair past the depth that can reach a map walks whether it's
// generic or not, so containerFitGeneric's answer no longer moves these probes.
// Mutant (#rt5evf5 head 2): the gate stopping every generic pair past the depth that can reach a map, as it
// did before, stops depth_6_generic again, and yield_result_unwrap_test.go's own_symbol with it.
func TestContainerInterfaceValueIsNotYetWhereAMapIsHeld(test *testing.T) {
	test.Parallel()
	const mapMembers = "\tget(key: string) { return backing.get(key); },\n" +
		"\thas(key: string) { return key === 'a'; },\n" +
		"\tforEach() {},\n" +
		"\tsize: 1,\n" +
		"\tkeys() { return backing.keys(); },\n" +
		"\tvalues() { return backing.values(); },\n" +
		"\tentries() { return backing.entries(); },\n" +
		"\t[Symbol.iterator]() { return backing.entries(); },\n"
	const backing = "const backing = new Map<string, number>([['a', 1]]);\n"
	const shaped = backing + "const shaped = {\n" + mapMembers + "};\n"
	setMembers := []string{
		"has(value: number): boolean { return value === 1; }",
		"forEach() {}",
		"keys() { return new Set<number>([1]).keys(); }",
		"values() { return new Set<number>([1]).values(); }",
		"entries() { return new Set<number>([1]).entries(); }",
		"[Symbol.iterator]() { return new Set<number>([1]).values(); }",
		"union(): Set<number> { return new Set<number>(); }",
		"intersection<U>(): Set<number & U> { throw new Error('unused'); }",
		"difference(): Set<number> { return new Set<number>(); }",
		"symmetricDifference(): Set<number> { return new Set<number>(); }",
		"isSubsetOf(): boolean { return false; }",
		"isSupersetOf(): boolean { return false; }",
		"isDisjointFrom(): boolean { return false; }",
	}
	shapedSet := "const shaped = {\nsize: 1,\n" + strings.Join(setMembers, ",\n") + ",\n};\n"
	const readSet = "if (s !== undefined) {\n\tconsole.log(String(s.has(1)));\n}\n"
	const eachSet = "for (const s of items) {\n\tconsole.log(String(s.has(1)));\n}\n"
	const containerFit = "stage 0 can't lower a Map or Set interface implemented by a value that isn't a Map or Set yet"
	const fakeMap = "class FakeMap implements ReadonlyMap<string, number> {\n" +
		"\treadonly size = 1;\n" +
		"\tget(key: string): number | undefined { return backing.get(key); }\n" +
		"\thas(key: string): boolean { return key === 'a'; }\n" +
		"\tforEach(): void {}\n" +
		"\tkeys() { return backing.keys(); }\n" +
		"\tvalues() { return backing.values(); }\n" +
		"\tentries() { return backing.entries(); }\n" +
		"\t[Symbol.iterator]() { return backing.entries(); }\n" +
		"}\n"
	for _, probe := range []struct{ name, source, where, stop string }{
		{"map_literal", backing +
			"const m: ReadonlyMap<string, number> = {\n" +
			mapMembers +
			"};\nconsole.log(String(m.has('a')));\n", ":2:40", containerFit},
		{"set_literal", "const s: ReadonlySet<number> = {\nsize: 1,\n" +
			strings.Join(setMembers, ",\n") +
			",\n};\nconsole.log(String(s.has(1)));\n", ":1:32", containerFit},
		{
			"parameter",
			shaped +
				"function probe(m: ReadonlyMap<string, number>): boolean {\n\treturn m.has('a');\n}\nconsole.log(String(probe(shaped)));\n",
			":15:26",
			containerFit,
		},
		{
			"return",
			shaped +
				"function make(): ReadonlyMap<string, number> {\n\treturn shaped;\n}\nconsole.log(String(make().has('a')));\n",
			":13:9",
			containerFit,
		},
		{
			"field",
			shaped +
				"const holder: { m: ReadonlyMap<string, number> } = { m: new Map<string, number>() };\nholder.m = shaped;\nconsole.log(String(holder.m.has('a')));\n",
			":13:12",
			containerFit,
		},
		{
			"set_class",
			"class Shaped {\nreadonly size = 1;\n" +
				strings.Join(setMembers, "\n") +
				"\n}\nconst s: ReadonlySet<number> = new Shaped();\nconsole.log(String(s.has(1)));\n",
			":17:32",
			containerFit,
		},
		{
			"assignment",
			shapedSet +
				"let s: ReadonlySet<number> = new Set<number>();\ns = shaped;\nconsole.log(String(s.has(1)));\n",
			":18:5",
			containerFit,
		},
		{
			"element",
			shapedSet + "const items: ReadonlySet<number>[] = [new Set<number>()];\nitems[0] = shaped;\n" + eachSet,
			":18:12",
			containerFit,
		},
		{
			"push",
			shapedSet + "const items: ReadonlySet<number>[] = [];\nitems.push(shaped);\n" + eachSet,
			":18:12",
			containerFit,
		},
		{"map_value", shapedSet +
			"const m = new Map<string, ReadonlySet<number>>().set('k', shaped);\nconst s = m.get('k');\n" +
			readSet, ":17:59", containerFit},
		{"map_type_arguments", shapedSet +
			"const inner = new Map<string, typeof shaped>();\ninner.set('k', shaped);\n" +
			"const m: ReadonlyMap<string, ReadonlySet<number>> = inner;\nconst s = m.get('k');\n" +
			readSet, ":19:53", containerFit},
		{"record_value", shapedSet +
			"const record: Record<string, ReadonlySet<number>> = { a: shaped };\nconst s = record['a'];\n" +
			readSet, ":17:58", containerFit},
		{
			"spread_object",
			shapedSet +
				"const source = { s: shaped };\nconst holder: { s: ReadonlySet<number> } = { ...source };\nconsole.log(String(holder.s.has(1)));\n",
			":18:49",
			containerFit,
		},
		{"spread_record", shapedSet +
			"const source = { a: shaped };\nconst record: Record<string, ReadonlySet<number>> = { ...source };\n" +
			"const s = record['a'];\n" +
			readSet, ":18:55", "stage 0 can't lower a spread into record storage from a fixed object yet"},
		{
			"class_field",
			shapedSet +
				"class Holder {\n\ts: ReadonlySet<number> = shaped;\n}\nconsole.log(String(new Holder().s.has(1)));\n",
			":18:27",
			containerFit,
		},
		{
			"foreach_class",
			"const backing = new Map<string, number>([['a', 1]]);\nclass Fake implements ReadonlyMap<string, number> {\n\treadonly size = 1;\n\tget(key: string): number | undefined { return backing.get(key); }\n\thas(key: string): boolean { return key === 'a'; }\n\tforEach(): void {}\n\tkeys() { return backing.keys(); }\n\tvalues() { return backing.values(); }\n\tentries() { return backing.entries(); }\n\t[Symbol.iterator]() { return backing.entries(); }\n}\nnew Map<string, Fake>([['k', new Fake()]]).forEach((v: ReadonlyMap<string, number>) => console.log(String(v.has('a'))));\n",
			":12:52",
			containerFit,
		},
		{
			"function_value",
			shapedSet +
				"const take = (s: ReadonlySet<number>): boolean => s.has(1);\nconst f: (s: typeof shaped) => boolean = take;\nconsole.log(String(f(shaped)));\n",
			":18:42",
			containerFit,
		},
		{"assignment_literal", backing +
			"let m: ReadonlyMap<string, number> = backing;\nm = {\n" +
			mapMembers +
			"};\nconsole.log(String(m.has('a')));\n", ":3:5", containerFit},
		{"array_literal_element", backing +
			"const xs: ReadonlyMap<string, number>[] = [{\n" +
			mapMembers +
			"}];\nfor (const m of xs) {\n\tconsole.log(String(m.has('a')));\n}\n", ":2:44", containerFit},
		{"push_literal", backing +
			"const xs: ReadonlyMap<string, number>[] = [];\nxs.push({\n" +
			mapMembers +
			"});\nfor (const m of xs) {\n\tconsole.log(String(m.has('a')));\n}\n", ":3:9", containerFit},
		{"map_value_literal", "const m = new Map<string, ReadonlySet<number>>().set('k', {\nsize: 1,\n" +
			strings.Join(setMembers, ",\n") +
			",\n});\nconst s = m.get('k');\n" +
			readSet, ":1:59", containerFit},
		{
			"spread_class",
			"class FakeSet {\nreadonly size = 1;\n" +
				strings.Join(setMembers, "\n") +
				"\n}\nconst src = { m: new FakeSet() };\nconst r: { m: ReadonlySet<number> } = { ...src };\nconsole.log(String(r.m.has(1)));\n",
			":18:39",
			"Adamic 0.1 refuses a value without nominal ancestry seen as FakeSet; construct that class or a subclass; use an interface for structural values (adamic/nominal-class)",
		},
		{
			"depth_5",
			backing +
				fakeMap +
				"const v: { a: { b: { c: { d: { e: FakeMap } } } } } = { a: { b: { c: { d: { e: new FakeMap() } } } } };\nconst w: { readonly a: { readonly b: { readonly c: { readonly d: { readonly e: ReadonlyMap<string, number> } } } } } = v;\nconsole.log(String(w.a.b.c.d.e.has('a')));\n",
			":13:120",
			containerFit,
		},
		{
			"depth_6",
			backing +
				fakeMap +
				"const v: { a: { b: { c: { d: { e: { f: FakeMap } } } } } } = { a: { b: { c: { d: { e: { f: new FakeMap() } } } } } };\nconst w: { readonly a: { readonly b: { readonly c: { readonly d: { readonly e: { readonly f: ReadonlyMap<string, number> } } } } } } = v;\nconsole.log(String(w.a.b.c.d.e.f.has('a')));\n",
			":13:136",
			containerFit,
		},
		{
			"parent_chain_fake",
			"const backing = new Map<string, number>([['a', 1]]);\nclass FakeMap implements ReadonlyMap<string, number> {\n\treadonly size = 1;\n\tget(key: string): number | undefined { return backing.get(key); }\n\thas(key: string): boolean { return key === 'a'; }\n\tforEach(): void {}\n\tkeys() { return backing.keys(); }\n\tvalues() { return backing.values(); }\n\tentries() { return backing.entries(); }\n\t[Symbol.iterator]() { return backing.entries(); }\n}\ninterface Node {\n\treadonly kind: number;\n\treadonly parent: Node | undefined;\n\treadonly locals: ReadonlyMap<string, number> | undefined;\n}\ninterface L5 extends Node {\n\treadonly kind: 5;\n\treadonly locals: FakeMap | undefined;\n}\ninterface L4 extends Node {\n\treadonly kind: 4;\n\treadonly parent: L5;\n}\ninterface L3 extends Node {\n\treadonly kind: 3;\n\treadonly parent: L4;\n}\ninterface L2 extends Node {\n\treadonly kind: 2;\n\treadonly parent: L3;\n}\ninterface L1 extends Node {\n\treadonly kind: 1;\n\treadonly parent: L2;\n}\nfunction depthOf(node: Node): number {\n\tlet n = 0;\n\tfor (let at: Node | undefined = node; at !== undefined; at = at.parent) {\n\t\tn += 1;\n\t}\n\treturn n;\n}\nconst measure: (node: L1) => number = depthOf;\nconst l5: L5 = { kind: 5, parent: undefined, locals: new FakeMap() };\nconst l4: L4 = { kind: 4, parent: l5, locals: undefined };\nconst l3: L3 = { kind: 3, parent: l4, locals: undefined };\nconst l2: L2 = { kind: 2, parent: l3, locals: undefined };\nconst l1: L1 = { kind: 1, parent: l2, locals: undefined };\nconsole.log(String(measure(l1) === 5 && l5.locals !== undefined && l5.locals.has('a')));\n",
			":44:39",
			containerFit,
		},
		{
			"stale_yes_cycle",
			"const backing = new Map<string, number>([['a', 1]]);\nclass FakeMap implements ReadonlyMap<string, number> {\n\treadonly size = 1;\n\tget(key: string): number | undefined { return backing.get(key); }\n\thas(key: string): boolean { return key === 'a'; }\n\tforEach(): void {}\n\tkeys() { return backing.keys(); }\n\tvalues() { return backing.values(); }\n\tentries() { return backing.entries(); }\n\t[Symbol.iterator]() { return backing.entries(); }\n}\ninterface T1 {\n\treadonly next: T2;\n\treadonly m: ReadonlyMap<string, number>;\n}\ninterface T2 {\n\treadonly back: T1 | undefined;\n}\ninterface V1 {\n\tnext: V2;\n\tm: FakeMap;\n}\ninterface V2 {\n\tback: V1 | undefined;\n}\nconst v1: V1 = { next: { back: undefined }, m: new FakeMap() };\nv1.next.back = v1;\nconst either: T1 | { readonly next: unknown } = v1;\nconst v2: V2 = v1.next;\nconst t2: T2 = v2;\nconsole.log(String(t2.back !== undefined && t2.back.m.has('a')));\n",
			":30:16",
			containerFit,
		},
		{
			"slot_intersection",
			shaped +
				"type Holder = { readonly m: ReadonlyMap<string, number> } & { readonly tag: 1 };\nconst inner = { m: shaped, tag: 1 as const };\nconst h: Holder = inner;\nconsole.log(String(h.m.has('a')));\n",
			":14:19",
			containerFit,
		},
		{
			"value_intersection",
			backing +
				fakeMap +
				"const v: { m: FakeMap } & { tag: 1 } = { m: new FakeMap(), tag: 1 };\nconst w: { readonly m: ReadonlyMap<string, number> } = v;\nconsole.log(String(w.m.has('a')));\n",
			":13:56",
			containerFit,
		},
		{
			"map_member_intersection",
			backing +
				fakeMap +
				"type Tagged = ReadonlyMap<string, number> & { readonly tag: 1 };\nclass TaggedFake extends FakeMap {\n\treadonly tag = 1 as const;\n}\nfunction probe(m: Tagged): boolean {\n\treturn m.has('a');\n}\nconsole.log(String(probe(new TaggedFake())));\n",
			":16:16",
			"stage 0 can't lower a value of type Tagged, an intersection whose member ReadonlyMap<string, number> isn't a plain object shape (a collection) yet",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				path := filepath.Join(test.TempDir(), probe.name+extension)
				if writeError := os.WriteFile(path, []byte(probe.source), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
				truth := onNode(test, path)
				if disagreement(run{stdout: []byte("true\n")}, truth) != "" {
					test.Fatalf(
						"source Node: exit %d, stdout %q, stderr %q",
						truth.exitCode,
						truth.stdout,
						truth.stderr,
					)
				}
				_, loweredError := lowered(test, path)
				var notYet *lower.NotYet
				var refused *lower.Refused
				want := path + probe.where + ": " + probe.stop
				if !errors.As(loweredError, &notYet) && !errors.As(loweredError, &refused) ||
					loweredError.Error() != want {
					test.Fatalf("want the stop %q, got %v", want, loweredError)
				}
			})
		}
	}
	for _, control := range []struct{ name, source, node string }{
		{
			"real_map",
			"const real = new Map<string, number>([['a', 1]]);\nconst m: ReadonlyMap<string, number> = real;\nfunction probe(view: ReadonlyMap<string, number>): boolean {\n\treturn view.has('a');\n}\nconsole.log(String(m.has('a') && probe(real)));\nfor (const [key, value] of m) {\n\tconsole.log(`${key} ${value}`);\n}\n",
			"true\na 1\n",
		},
		{
			"real_set",
			"const real = new Set<number>([1, 2]);\nconst s: ReadonlySet<number> = real;\nfunction probe(view: ReadonlySet<number>): number {\n\treturn view.size;\n}\nconsole.log(String(s.has(2) && probe(real) === 2));\nfor (const value of s) {\n\tconsole.log(String(value));\n}\n",
			"true\n1\n2\n",
		},
		{
			"depth_5_real_map",
			"const real = new Map<string, number>([['a', 1]]);\nconst v: { a: { b: { c: { d: { e: Map<string, number> } } } } } = { a: { b: { c: { d: { e: real } } } } };\nconst w: { readonly a: { readonly b: { readonly c: { readonly d: { readonly e: ReadonlyMap<string, number> } } } } } = v;\nconsole.log(String(w.a.b.c.d.e.has('a')));\n",
			"true\n",
		},
		{
			"depth_6_real_map",
			"const real = new Map<string, number>([['a', 1]]);\nconst v: { a: { b: { c: { d: { e: { f: Map<string, number> } } } } } } = { a: { b: { c: { d: { e: { f: real } } } } } };\nconst w: { readonly a: { readonly b: { readonly c: { readonly d: { readonly e: { readonly f: ReadonlyMap<string, number> } } } } } } = v;\nconsole.log(String(w.a.b.c.d.e.f.has('a')));\n",
			"true\n",
		},
		{
			"parent_chain",
			"interface Node {\n\treadonly kind: number;\n\treadonly parent: Node | undefined;\n\treadonly locals: ReadonlyMap<string, number> | undefined;\n}\ninterface L5 extends Node {\n\treadonly kind: 5;\n}\ninterface L4 extends Node {\n\treadonly kind: 4;\n\treadonly parent: L5;\n}\ninterface L3 extends Node {\n\treadonly kind: 3;\n\treadonly parent: L4;\n}\ninterface L2 extends Node {\n\treadonly kind: 2;\n\treadonly parent: L3;\n}\ninterface L1 extends Node {\n\treadonly kind: 1;\n\treadonly parent: L2;\n}\nfunction depthOf(node: Node): number {\n\tlet n = 0;\n\tfor (let at: Node | undefined = node; at !== undefined; at = at.parent) {\n\t\tn += 1;\n\t}\n\treturn n;\n}\nconst measure: (node: L1) => number = depthOf;\nconst l5: L5 = { kind: 5, parent: undefined, locals: new Map<string, number>([['a', 1]]) };\nconst l4: L4 = { kind: 4, parent: l5, locals: undefined };\nconst l3: L3 = { kind: 3, parent: l4, locals: undefined };\nconst l2: L2 = { kind: 2, parent: l3, locals: undefined };\nconst l1: L1 = { kind: 1, parent: l2, locals: undefined };\nconsole.log(String(measure(l1)));\nconsole.log(String(l5.locals !== undefined && l5.locals.has('a')));\n",
			"5\ntrue\n",
		},
		{
			"depth_6_generic",
			"interface Box<T> {\n\treadonly v: T;\n}\nconst real = new Map<string, number>([['a', 1]]);\nconst box: Box<Map<string, number>> = { v: real };\nconst v: { a: { b: { c: { d: { e: Box<Map<string, number>> } } } } } = { a: { b: { c: { d: { e: box } } } } };\nconst w: { readonly a: { readonly b: { readonly c: { readonly d: { readonly e: Box<ReadonlyMap<string, number>> } } } } } = v;\nconsole.log(String(w.a.b.c.d.e.v.has('a')));\n",
			"true\n",
		},
		{
			"intersection_real_map",
			"const real = new Map<string, number>([['a', 1]]);\ntype Holder = { readonly m: ReadonlyMap<string, number> } & { readonly tag: 1 };\nconst inner = { m: real, tag: 1 as const };\nconst h: Holder = inner;\nconsole.log(String(h.m.has('a')));\n",
			"true\n",
		},
		{
			"array",
			"const xs: ReadonlyArray<number> = [10, 20];\nlet total = 0;\nfor (const x of xs) {\n\ttotal += x;\n}\nconsole.log(String(total + xs.length));\n",
			"32\n",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(control.name+extension, func(test *testing.T) {
				test.Parallel()
				path := filepath.Join(test.TempDir(), control.name+extension)
				if writeError := os.WriteFile(path, []byte(control.source), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
				truth := onNode(test, path)
				if disagreement(run{stdout: []byte(control.node)}, truth) != "" {
					test.Fatalf(
						"source Node: exit %d, stdout %q, stderr %q",
						truth.exitCode,
						truth.stdout,
						truth.stderr,
					)
				}
				program, loweredError := lowered(test, path)
				if loweredError != nil {
					test.Fatalf("want it lowered, got %v", loweredError)
				}
				sanitized, _ := nativelyUncached(test, program)
				for backend, got := range map[string]run{
					"sanitized":  sanitized,
					"release":    releasedUncached(test, program),
					"javascript": onJavaScriptBackend(test, program),
				} {
					if difference := disagreement(truth, got); difference != "" {
						test.Errorf("%s: %s, stderr %q", backend, difference, got.stderr)
					}
				}
			})
		}
	}
}
