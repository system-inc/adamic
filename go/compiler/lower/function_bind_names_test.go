package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

const boundNamePrelude = `type Unary = (x: number) => number;
function one(x: number): number { return x + 1; }
function two(x: number, y: number = 1): number { return x + y; }
const held: Unary = two;
console.log(String(held(1)));
const otherReceiver = {};
const host: { f: Unary } = { f: (x: number): number => x + 1 };
`

const boundNameCount = "bind of a function that declares 2 parameters where the type it's bound as names 1"

// The bound receiver is deliberately separate from the writes: a name's union includes writes
// elsewhere, proven fresh writes included. The closure call in the prelude makes reach unknown.
func TestBoundNameReach(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, writes string
		stops        bool
	}{
		{"no writes", "", false},
		{
			"undefined write",
			`const elsewhere: { f: Unary | undefined } = { f: undefined }; elsewhere.f = undefined;`,
			false,
		},
		{"null write", `const elsewhere: { f: Unary | null } = { f: null }; elsewhere.f = null;`, false},
		{
			"field literal",
			`const elsewhere = { f: (x: number): number => x + 1 }; elsewhere.f = (x: number, y: number = 1): number => x + y;`,
			true,
		},
		{"named function", `const elsewhere = { f: (x: number): number => x + 1 }; elsewhere.f = two;`, true},
		{
			"literal in function",
			`function elsewhere(): { f: Unary } { return { f: (x: number, y: number = 1): number => x + y }; } console.log(String(elsewhere().f(1)));`,
			true,
		},
		{"unreadable alias", `const elsewhere = { f: (x: number): number => x + 1 }; elsewhere.f = held;`, true},
		{
			"computed union",
			`const elsewhere: { f: Unary; g: Unary } = { f: (x: number): number => x + 1, g: one }; function put(key: 'f' | 'g'): void { elsewhere[key] ||= held; } put('f');`,
			true,
		},
		{"assign result", `const target = { f: (x: number): number => x + 1 }; Object.assign(target, {});`, true},
		{
			"spread",
			`const original = { f: (x: number): number => x + 1 }; const copied = { ...original }; console.log(String(copied.f(1)));`,
			true,
		},
		{
			"other name spread",
			`const original = { g: one }; const copied = { ...original }; console.log(String(copied.g(1)));`,
			false,
		},
		{
			"other name computed union",
			`const elsewhere = { g: one, h: one }; function put(key: 'g' | 'h'): void { elsewhere[key] ||= held; } put('g');`,
			false,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, boundNamePrelude+
				probe.writes+
				"\nconst bound = host.f.bind(otherReceiver); console.log(String(bound(1)));\n", ".ts")
			if !probe.stops {
				if lowerSourceAsError != nil {
					test.Fatal(lowerSourceAsError)
				}
				return
			}
			var notYet *NotYet
			if !errors.As(lowerSourceAsError, &notYet) || notYet.What != boundNameCount {
				test.Fatalf("want NotYet %q, got %v", boundNameCount, lowerSourceAsError)
			}
		})
	}
}

func TestBoundNameHostMember(test *testing.T) {
	test.Parallel()
	_, lowerModulesError := lowerModules(test, map[string]string{
		"host.d.ts": "export interface Host { f: (x: number) => number; }\n",
		"main.ts": "import type { Host } from './host.d.ts';\n" +
			strings.Replace(boundNamePrelude, "const host: { f: Unary }", "const host: Host", 1) +
			"const bound = host.f.bind(otherReceiver); console.log(String(bound(1)));\n",
	})
	var notYet *NotYet
	if !errors.As(lowerModulesError, &notYet) || notYet.What != boundNameCount {
		test.Fatalf("want host-member fallback NotYet %q, got %v", boundNameCount, lowerModulesError)
	}
}

func TestBoundNameSubclassOverride(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, `class Base { m(x: number, y: number = 0): number { return x + y; } }
class Derived extends Base { override m(x: number, y: number = 1): number { return x + y; } }
const host: { m(x: number): number } = new Derived();
const bound = host.m.bind(host);
console.log(String(bound(1)));
`, ".ts")
	var notYet *NotYet
	if !errors.As(lowerSourceAsError, &notYet) || notYet.What != boundNameCount {
		test.Fatalf("want override NotYet %q, got %v", boundNameCount, lowerSourceAsError)
	}
}

// These operations stop before producing a shaped field write. Keep those stops explicit rather
// than pretending fresh sees a WriteUnknown for an operation that never reaches it.
func TestBoundNameEarlierWriteStops(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, writes, words string }{
		{"assign", `Object.assign(host, { f: (x: number): number => x + 1 });`, "Object.assign on a shape not proven"},
		{"any", `function put(receiver: any, key: string): void { receiver[key] = held; } put(host, 'f');`, "any"},
		{
			"defineProperty",
			`function put(key: string): void { Object.defineProperty(host, key, { value: held }); } put('f');`,
			"property descriptors",
		},
		{
			"override count",
			`class Base { m(x: number): number { return x; } } class Derived extends Base { override m(x: number, y: number = 1): number { return x + y; } } const derived = new Derived(); console.log(String(derived.m(1)));`,
			"an override with a different parameter count",
		},
		{
			"Reflect.set",
			`function put(key: string): void { Reflect.set(host, key, held); } put('f');`,
			"namespace member without a lowered binding",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, boundNamePrelude+
				probe.writes+
				"\nconst bound = host.f.bind(otherReceiver); console.log(String(bound(1)));\n", ".ts")
			if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), probe.words) {
				test.Fatalf("want %q, got %v", probe.words, lowerSourceAsError)
			}
		})
	}
}

func TestBoundNameExistingPins(test *testing.T) {
	test.Parallel()
	for _, name := range []string{
		"narrow_type",
		"absent_property",
		"present_property",
		"absent_fixed_property",
		"null_property",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			source, readError := os.ReadFile("../../tests/oracle/testdata/bind_extra_parameters/" + name + ".a")
			if readError != nil {
				test.Fatal(readError)
			}
			_, lowerSourceAsError := lowerSourceAs(test, string(source), ".ts")
			if name == "narrow_type" {
				var notYet *NotYet
				if !errors.As(lowerSourceAsError, &notYet) || notYet.What != boundNameCount {
					test.Fatalf("b01: want NotYet %q, got %v", boundNameCount, lowerSourceAsError)
				}
			} else if lowerSourceAsError != nil {
				test.Fatal(lowerSourceAsError)
			}
		})
	}
}

// These types decide which names an unresolved key can affect, even when the particular write
// syntax still stops before IR. Record storage cannot overwrite a shaped field of the same name.
func TestBoundNameReceiverTypes(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, parameters, receiver string
		holds                      bool
	}{
		{"any", "", "any", true},
		{"unknown", "", "unknown", true},
		{"shaped f", "", "{ f: number }", true},
		{"shaped g", "", "{ g: number }", false},
		{"union includes f", "", "{ f: number } | { g: number }", true},
		{"union omits f", "", "{ g: number } | { h: number }", false},
		{"record", "", "Record<string, number>", false},
		{"declared indexed f", "", "{ f: number; [name: string]: number }", false},
		{"unconstrained", "<T>", "T", true},
		{"constrained f", "<T extends { f: number }>", "T", true},
		{"constrained g", "<T extends { g: number }>", "T", false},
		{"constrained record", "<T extends Record<string, number>>", "T", false},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source := "function put" + probe.parameters + "(receiver: " + probe.receiver + "): void {}\n"
			program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
			if loadError != nil {
				test.Fatal(loadError)
			}
			file := program.Files()[0]
			checked, release := program.Checker(context.Background(), file)
			defer release()
			lowering := &lowering{program: program, checker: checked}
			parameter := file.Statements.Nodes[0].Parameters()[0]
			if got := lowering.boundReceiverHolds(
				checked.GetTypeAtLocation(parameter.Name()),
				"f",
			); got != probe.holds {
				test.Fatalf("receiver %s holds f: got %t, want %t", probe.receiver, got, probe.holds)
			}
		})
	}
}

// A future operation and a lost write site must not look like an absent field. Hand-built IR
// isolates these boundaries without relying on source syntax that lowering already refuses.
func TestBoundNameIncompleteWrites(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name string
		body []ir.Statement
	}{
		{
			"unknown",
			[]ir.Statement{ir.Evaluate{Value: ir.NodeBufferCall{Function: "future_buffer", Returns: ir.Object}}},
		},
		{
			"siteless",
			[]ir.Statement{ir.SetProperty{Object: ir.ObjectLiteral{}, Name: "f", Value: ir.MakeClosure{Function: 1}}},
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program, loadError := load.Load(
				[]string{writeAgreementSource(test, "main.ts", boundNamePrelude+"host.f.bind(otherReceiver);\n")},
			)
			if loadError != nil {
				test.Fatal(loadError)
			}
			file := program.Files()[0]
			checked, release := program.Checker(context.Background(), file)
			defer release()
			var bind *ast.Node
			var visit ast.Visitor
			visit = func(node *ast.Node) bool {
				if boundMemberTarget(node) != nil {
					bind = node
				}
				node.ForEachChild(visit)
				return false
			}
			file.AsNode().ForEachChild(visit)
			if bind == nil {
				test.Fatal("no property bind in the witness")
			}
			result := &ir.Program{Functions: make([]ir.Function, 2), Main: probe.body}
			result.Functions[0].Source.Role = "bound_function"
			lowering := &lowering{
				program:        program,
				checker:        checked,
				entry:          file,
				result:         result,
				closureRecords: []closureRecord{{function: 0, node: bind}},
			}
			if functions, readable := lowering.boundNameReach()(boundMemberTarget(bind)); readable {
				test.Fatalf("incomplete writes were readable as %v", functions)
			}
		})
	}
}

// A named read of record storage is still a record read. Its literal entries and indexed writes
// do not enter the shaped-field table, so an unknown record projection must keep the old count.
func TestBoundNameRecordTargetKeepsTypeWideFallback(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, `type Unary = (x: number) => number;
function two(x: number, y: number = 1): number { return x + y; }
const host: Record<string, Unary> = { f: two };
const otherReceiver = {};
const bound = host.f?.bind(otherReceiver);
if (bound !== undefined) console.log(String(bound(1)));
`, ".ts")
	var notYet *NotYet
	if !errors.As(lowerSourceAsError, &notYet) || notYet.What != boundNameCount {
		test.Fatalf("want record-target NotYet %q, got %v", boundNameCount, lowerSourceAsError)
	}
}

// The computed-write scan reads every module the entry lowers, not load's roots alone: a
// defineProperty in a module the entry imports writes the bound name as surely as one in the
// entry, so the name falls back to the type-wide set (Lower's must on #x909e6q). The control
// drops the import and the name stays readable, so the probe can tell the two apart. Mutant:
// the scan walks l.program.Files(), which holds main.ts alone, and the imported case reads true.
func TestBoundNameScansImportedModules(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name     string
		imports  string
		readable bool
	}{
		{"imported write", "import { put } from './writer.ts';\nput('f');\n", false},
		{"no import", "", true},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			directory := test.TempDir()
			for name, source := range map[string]string{
				"host.ts":   "export type Unary = (x: number) => number;\nexport const host: { f: Unary } = { f: (x: number): number => x + 1 };\nexport const otherReceiver = {};\n",
				"writer.ts": "import { host } from './host.ts';\nexport function put(key: string): void { Object.defineProperty(host, key, { value: (x: number, y: number = 1): number => x + y }); }\n",
				"main.ts": "import { host, otherReceiver } from './host.ts';\n" +
					probe.imports +
					"const bound = host.f.bind(otherReceiver);\nconsole.log(String(bound(1)));\n",
			} {
				if writeError := os.WriteFile(
					filepath.Join(directory, name),
					[]byte(source),
					0o644,
				); writeError != nil {
					test.Fatal(writeError)
				}
			}
			program, loadError := load.Load([]string{filepath.Join(directory, "main.ts")})
			if loadError != nil {
				test.Fatal(loadError)
			}
			file := program.Files()[0]
			checked, release := program.Checker(context.Background(), file)
			defer release()
			var bind *ast.Node
			var visit ast.Visitor
			visit = func(node *ast.Node) bool {
				if boundMemberTarget(node) != nil {
					bind = node
				}
				node.ForEachChild(visit)
				return false
			}
			file.AsNode().ForEachChild(visit)
			if bind == nil {
				test.Fatal("no property bind in main.ts")
			}
			result := &ir.Program{Functions: make([]ir.Function, 1)}
			result.Functions[0].Source.Role = "bound_function"
			lowering := &lowering{
				program:        program,
				checker:        checked,
				entry:          file,
				result:         result,
				closureRecords: []closureRecord{{function: 0, node: bind}},
			}
			if _, readable := lowering.boundNameReach()(boundMemberTarget(bind)); readable != probe.readable {
				test.Fatalf("%s: f readable %t, want %t", probe.name, readable, probe.readable)
			}
		})
	}
}

// Lower's read of #x909e6q asked about four roads to the bound name the scan doesn't read itself, each
// measured where it stops (J-a6ftnge). A class property initialized with a two-parameter arrow is a
// candidate, so the bind keeps the count's stop. Object, Reflect and defineProperty held under another
// name each stop at the alias, before any write through them. A host method saved and called through
// .call with unknown reach stops at the saved read, before bind's count is asked (main's 46715259). If
// one of these lowers, the name table must read it before this pin moves.
func TestBoundNameRoadsLowerAsked(test *testing.T) {
	test.Parallel()
	callHost := `interface Host { readonly prefix: string; read(name: string): string; }
const host: Host = { prefix: 'host', read(name: string): string { return this.prefix + ' read ' + name; } };
const other: Host = { prefix: 'other', read(name: string, extra: string = '!'): string { return this.prefix + name + extra; } };
const pick = (h: Host): Host => h;
console.log(pick(other).read('o'));
const originalRead = host.read;
`
	bind := "const bound = host.f.bind(otherReceiver); console.log(String(bound(1)));\n"
	for _, probe := range []struct{ name, source, words string }{
		{"class property arrow", boundNamePrelude +
			"class C { f: Unary = (x: number, y: number = 1): number => x + y; }\n" +
			"const c = new C(); console.log(String(c.f(1)));\n" +
			bind, boundNameCount},
		{"defineProperty alias", boundNamePrelude +
			"const define = Object.defineProperty;\nfunction put(key: string): void { define(host, key, { value: " +
			"held }); } put('f');\n" +
			bind, "refuses Object.defineProperty"},
		{"Object alias", boundNamePrelude +
			"const O = Object;\nfunction put(key: string): void { O.defineProperty(host, key, { value: " +
			"held }); } put('f');\n" +
			bind, "inherited library member defineProperty"},
		{"Reflect alias", boundNamePrelude +
			"const R = Reflect;\nfunction put(key: string): void { R.set(host, key, held); } put('f');\n" +
			bind, "a namespace object used as a value"},
		{
			"Object assign alias",
			boundNamePrelude + "const O = Object;\nO.assign(host, { f: held });\n" + bind,
			"Object as a value",
		},
		{
			"call restore",
			callHost +
				"host.read = (name: string): string => 'patched ' + originalRead.call(host, name);\nhost.read = originalRead;\nconsole.log(host.read.call(host, 'b'));\n",
			"a method read as a value",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, probe.source, ".ts")
			if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), probe.words) {
				test.Fatalf("want %q, got %v", probe.words, lowerSourceAsError)
			}
		})
	}
}
