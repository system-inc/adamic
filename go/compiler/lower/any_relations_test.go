package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

// The any is the program's own, through Box<any>: a member written as T, instantiated any. A member the
// program declares any is refused where it's declared (refuseAnyMember, step 2), so a relation pin built on
// one would stop there and test nothing of the relation (Adamic's ruling on #tmdhz1d).
const anyRelationPrelude = `interface Box<T> { readonly kind: number; readonly pos: number; readonly text: T; }
type Loose = Box<any>;
interface HasText { readonly text: string; }
`

// A relation that carries a member typed any into a typed member is NotYet at its site, on every road
// relationSite names (#tmdhz1d, step 1): Language's v2 through an initializer, an argument, a return, an
// object literal's field (caught where the literal itself is related, one level out), an any element
// seen as a string, a function whose result is any seen as returning a
// string, and v1, a cast from Loose that the result is then widened from. Mutant: refuseAnyRelation
// answering nil, under which v2 lowers, and native dies under AddressSanitizer reading text as a string.
func TestAnyMemberRelationIsNotYet(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, want string }{
		{"initializer", `function show(n: Loose): void { const h: HasText = n; console.log(h.text); }
const w = { kind: 9, pos: 1, text: 5 }; show(w);`,
			"a member typed any (text) related to string at the initializer site"},
		{"argument", `function read(h: HasText): void { console.log(h.text); }
function show(n: Loose): void { read(n); }
const w = { kind: 9, pos: 1, text: 5 }; show(w);`, "a member typed any (text) related to string at the argument site"},
		{"return", `function asText(n: Loose): HasText { return n; }
const w = { kind: 9, pos: 1, text: 5 }; console.log(asText(w).text);`,
			"a member typed any (text) related to string at the return site"},
		{
			"object field",
			`function show(n: Loose): void { const box: { readonly inner: HasText } = { inner: n }; console.log(box.inner.text); }
const w = { kind: 9, pos: 1, text: 5 }; show(w);`,
			"a member typed any (inner.text) related to string at the initializer site",
		},
		{"array element", `interface Bag { readonly items: any[]; }
interface Names { readonly items: readonly string[]; }
function show(b: Bag): void { const n: Names = b; console.log(String(n.items[0])); }
const w = { items: [5] }; show(w);`, "a member typed any (items[]) related to string at the initializer site"},
		{"result", `interface Make { readonly make: () => any; }
interface MakeText { readonly make: () => string; }
function show(m: Make): void { const t: MakeText = m; console.log(t.make()); }
const w = { make: () => 5 }; show(w);`, "a member typed any (make()) related to string at the initializer site"},
		// The source expression owns the any (Adamic's ruling, Lower's line): a program local counts whoever
		// wrote its type, so the program's own any[] seen as string[] counts (q4), and so does a library
		// result first stored in a program local, which still pins the walk's library-written any. Mutant:
		// nearest-property ownership, under which q4 lowers. The any[] that Array.isArray narrowed a program
		// parameter to is gone since C1: p2 and p8 are the checker's (TestAnyMemberRelationC1ClosesP2AndP8).
		{"program's any element", `const loose: any[] = [5];
const t: string[] = loose;
console.log(t[0] ?? "none");`, "a member typed any ([]) related to string at the initializer site"},
		// A pruning rule's subtree (a type predicate's) beside it doesn't hide the recorded NotYet (Lower).
		{"after a pruned sibling", `function isWord(x: unknown): x is string { return typeof x === "string"; }
function show(n: Loose): void { const h: HasText = n; console.log(h.text); }
const w = { kind: 9, pos: 1, text: 5 }; console.log(String(isWord(w))); show(w);`,
			"a member typed any (text) related to string at the initializer site"},
		{"library result stored first", `interface Visible { readonly visible: number; }
function show(view: Visible): void { const e = Object.entries(view); const t: [string, number][] = e; console.log(String(t.length)); }
show({ visible: 1 });`, "a member typed any ([][1]) related to number at the initializer site"},
		// A value that is itself any is the expression rule's Refused, before any relation (Compiler's probe
		// on dab38125): a local typed any, and a function returning any, both Refused (#cxhztpd).
		{
			"local typed any",
			`const x: any = 5; const s: string = x; console.log(String(s.length));`,
			"a value of type any",
		},
		{
			"function returning any",
			`function f(): any { return 5; } const s: string = f(); console.log(String(s.length));`,
			"a value of type any",
		},
		{"cast then widened", `interface LitBox<T> { readonly kind: 9; readonly pos: number; readonly text: T; }
type LitL = LitBox<any>;
function show(n: Loose): void { if (n.kind === 9) { const l = n as LitL; const h: HasText = l; console.log(h.text); } }
const w = { kind: 9, pos: 1, text: 5 }; show(w);`,
			"a member typed any (text) related to string at the initializer site"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerTypeScriptAssertionSourceError := lowerTypeScriptAssertionSource(
				test,
				anyRelationPrelude+probe.source,
			)
			var pending *NotYet
			var refused *Refused
			kind := errors.As(lowerTypeScriptAssertionSourceError, &pending)
			wantKind := "NotYet"
			if probe.name == "local typed any" || probe.name == "function returning any" {
				wantKind = "Refused"
				kind = errors.As(lowerTypeScriptAssertionSourceError, &refused)
			}
			if !kind || !strings.Contains(lowerTypeScriptAssertionSourceError.Error(), probe.want) {
				test.Fatalf("want %s with %q, got %v", wantKind, probe.want, lowerTypeScriptAssertionSourceError)
			}
		})
	}
}

// p2 and p8 read an unknown narrowed by Array.isArray as a string[], initialized and passed. Since C1 the
// prelude's isArray narrows it to readonly unknown[], so the checker rejects both before any relation
// is walked, pinned by its text.
func TestAnyMemberRelationC1ClosesP2AndP8(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source, want string }{
		{
			"library's any element",
			`function show(x: unknown): void { if (Array.isArray(x)) { const ys: string[] = x; console.log(ys[0] ?? "none"); } }
show([5]);`,
			"main.ts:4:65: error TS4104: The type 'readonly unknown[]' is 'readonly' and cannot be assigned to the mutable type 'string[]'.",
		},
		{"library's any element passed", `function count(ys: readonly string[]): number { return ys.length; }
function show(x: unknown): void { if (Array.isArray(x)) { console.log(String(count(x))); } }
show([5]);`,
			"main.ts:5:84: error TS2345: Argument of type 'readonly unknown[]' is not assignable to parameter of " +
				"type 'readonly string[]'.\n  Type 'unknown' is not assignable to type 'string'."},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", anyRelationPrelude+probe.source)})
			var checkError *load.CheckError
			if !errors.As(loadError, &checkError) ||
				len(checkError.Diagnostics) != 1 ||
				!strings.HasSuffix(checkError.Diagnostics[0], "/"+probe.want) {
				test.Fatalf("want the checker's %q, got %v", probe.want, loadError)
			}
		})
	}
}

// An honest copy, typed string throughout, and a member typed any seen as unknown, which makes no
// layout claim, both still lower and agree with Node.
func TestAnyMemberRelationLeavesHonestRelations(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"typed copy", `interface Tight { readonly kind: number; readonly pos: number; readonly text: string; }
function show(n: Tight): void { const h: HasText = n; console.log(h.text); }
const w = { kind: 9, pos: 1, text: "x" }; show(w);`},
		{"seen as unknown", `interface Opaque { readonly text: unknown; }
function show(n: Loose): void { const o: Opaque = n; console.log(typeof o.text); }
const w = { kind: 9, pos: 1, text: 5 }; show(w);`},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			lowersAndAgreesWithNodeAs(test, anyRelationPrelude+probe.source, ".ts")
		})
	}
}

// The any relation is the lowest-priority stop in the refusal walk (Compiler's and Lower's word on
// #tmdhz1d): it records its NotYet and lets the walk go on, so a walk-time Refused later in the module is
// what the program hears, with the NotYet still recorded beside it. If precedence ever flips, the program
// hears the any relation instead and this goes red. Mutant: refuse() not returning the deferred stop,
// under which every NotYet pin above lowers.
func TestAnyMemberRelationLosesToARefusal(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "main.ts")
	source := anyRelationPrelude + `function show(n: Loose): void { const h: HasText = n; console.log(h.text); }
const w = { kind: 9, pos: 1, text: 5 }; show(w);
const box: { tag?: number } = { tag: 1 }; delete box.tag;`
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	checker, release := program.Checker(context.Background(), file)
	defer release()
	lowering := &lowering{checker: checker, program: program}
	refuseError := lowering.refuse(file)
	var refused *Refused
	if !errors.As(refuseError, &refused) {
		test.Fatalf("want the later delete's Refused, got %v", refuseError)
	}
	var pending *NotYet
	if !errors.As(lowering.refusal.deferred, &pending) ||
		!strings.Contains(pending.What, "a member typed any (text) related to string at the initializer site") {
		test.Fatalf("want the any relation's NotYet recorded beside it, got %v", lowering.refusal.deferred)
	}
}

// A declaration file the program ships is the program's own, not the library (Compiler's must on
// dab38125). Its declare function is refused before any relation, as an ambient declaration, so this pins
// that the road stays shut whichever rule holds it. librarySignature takes no declaration file as library
// either, so Node's own declarations count until their host audit lands.
func TestAnyMemberRelationCountsAProgramDeclarationFile(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	if writeError := os.WriteFile(
		filepath.Join(directory, "loader.d.ts"),
		[]byte(`export declare function load(): { readonly text: any };
`),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	main := filepath.Join(directory, "main.ts")
	if writeError := os.WriteFile(main, []byte(`import { load } from "./loader";
interface HasText { readonly text: string; }
const h: HasText = load();
console.log(h.text);
`), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := load.Load([]string{main})
	if loadError != nil {
		test.Fatal(loadError)
	}
	_, lowerError := Lower(context.Background(), program)
	var refused *Refused
	if !errors.As(lowerError, &refused) || !strings.Contains(lowerError.Error(), "an ambient function declaration") {
		test.Fatalf("want the ambient declaration's Refused, got %v", lowerError)
	}
}
