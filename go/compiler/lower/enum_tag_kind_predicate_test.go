package lower

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
)

// The walk of enum_tag_walk.go takes a direct call to an exact kind predicate as the comparison its
// body makes (#00rd54t, Adamic's ruling, Nov 3, extending Adamic.md#enums.exact-kind-predicate), judged like that
// comparison and only where the checker's narrowing at the call is the comparison's own. Each refinement here
// needs the walk: F is a one-member enum, so A's flag is an open enum tag B lacks, and the union N
// has a hazard; kind tells A and B apart, so a comparison of kind is proven.
const kindPredicateTypes = `enum K { A = 1, B = 2 }
enum F { X = 1 }
interface A { readonly kind: K.A; readonly flag: F; readonly a: number }
interface B { readonly kind: K.B; readonly b: string }
type N = A | B;
`

const kindPredicateRefusal = "an object refinement using an open numeric enum as a literal tag"

// Each exact predicate's call lowers and agrees with Node, on the JavaScript backend and sanitized
// natively, on the side each read sits: true, false by `!`, by an early return, by `?:`, and by a
// comparison with a boolean literal. Mutant: kindPredicateStep refusing every call, so each goes back
// to the open-enum refusal (TestKindPredicateWalkRefusals' controls hold the refusal's own words).
// Ruling: Adamic.md#enums.exact-kind-predicate.
func TestKindPredicateCallIsItsComparison(test *testing.T) {
	test.Parallel()
	const isA = "function isA(n: N): n is A { return n.kind === K.A; }\n"
	const values = "const a: A = { kind: K.A, flag: F.X, a: 1 };\nconst b: B = { kind: K.B, b: 'x' };\n"
	for _, probe := range []struct{ name, source, stdout string }{
		{"true and false", isA +
			"function show(n: N): string { if (isA(n)) { return `a ${n.a + 1}`; } return `b ${n.b}`; }\n" +
			values +
			"console.log(show(a));\nconsole.log(show(b));\n", "a 2\nb x\n"},
		{"negated", isA +
			"function show(n: N): string { if (!isA(n)) { return `b ${n.b}`; } return `a ${n.a}`; }\n" +
			values +
			"console.log(show(a));\nconsole.log(show(b));\n", "a 1\nb x\n"},
		{"conditional", isA +
			"function show(n: N): string { return isA(n) ? `a ${n.a}` : `b ${n.b}`; }\n" +
			values +
			"console.log(show(a));\nconsole.log(show(b));\n", "a 1\nb x\n"},
		{"early return", isA +
			"function show(n: N): string { if (isA(n)) return 'a'; return `b ${n.b}`; }\n" +
			values +
			"console.log(show(a));\nconsole.log(show(b));\n", "a\nb x\n"},
		{"=== false", isA +
			"function show(n: N): string { if (isA(n) === false) { return `b ${n.b}`; } return `a ${n.a}`; }\n" +
			values +
			"console.log(show(a));\nconsole.log(show(b));\n", "a 1\nb x\n"},
		{"!== true", isA +
			"function show(n: N): string { if (isA(n) !== true) { return `b ${n.b}`; } return `a ${n.a}`; }\n" +
			values +
			"console.log(show(a));\nconsole.log(show(b));\n", "a 1\nb x\n"},
		{
			"const arrow",
			"const isA = (n: N): n is A => n.kind === K.A;\n" +
				"function show(n: N): string { return isA(n) ? `a ${n.a}` : 'b'; }\n" +
				values +
				"console.log(show(a));\nconsole.log(show(b));\n",
			"a 1\nb\n",
		},
		// Compiler's filter pair: the predicate called in a walked branch and handed to filter as a value,
		// where it stays R-T80's checked closure (this head drops no check anywhere).
		{"walked call beside filter", isA +
			"function show(n: N): string { return isA(n) ? `a ${n.a}` : `b ${n.b}`; }\n" +
			values +
			"console.log(show(a));\nconsole.log([a, b].filter(isA).map((n) => `${n.a}`).join(','));\n", "a 1\n1\n"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source := kindPredicateTypes + probe.source
			for _, extension := range []string{".ts", ".a"} {
				if _, lowerSourceAsError := lowerSourceAs(test, source, extension); lowerSourceAsError != nil {
					test.Fatalf("%s: want it lowered, got %v", extension, lowerSourceAsError)
				}
			}
			program := lowersAndAgreesWithNodeAs(test, source, ".ts")
			if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != probe.stdout {
				test.Fatalf("native: exit %d, stdout %q, stderr %q; want 0 and %q", code, stdout, stderr, probe.stdout)
			}
		})
	}
}

// kindPredicateStep models the comparison's narrowing by hand (a member stays on the true side when
// E.M is assignable to its tag, and on the false side unless its tag is E.M itself), so these hold the
// model to the checker's own narrowing of the written comparison where they could drift (Compiler's
// should on 5d222aba): a member whose tag is a union of literals, and a const enum's member. Each
// program narrows by the predicate and by the written comparison, and both must lower and agree with
// Node; a predicate whose declared type is narrower than what its body proves is refused, fail
// closed, while the written comparison lowers. The union-of-literals row is R-T80's: its kept check
// refuses the call over that tag ("membership over an open tag domain") before the walk's model is
// asked, so the model is unreached there and fails closed; the pin moves to agreement when it lifts. The
// check is kept on the false side only where it's read (#39wtqdj), so both functions read n.kind there.
// Ruling: Adamic.md#enums.exact-kind-predicate.
func TestKindPredicateMatchesTheWrittenComparison(test *testing.T) {
	test.Parallel()
	const unionTag = `enum K { A = 1, B = 2, C = 3 }
enum F { X = 1 }
interface A { readonly kind: K.A; readonly flag: F; readonly a: number }
interface B { readonly kind: K.B; readonly b: string }
interface C { readonly kind: K.B | K.C; readonly c: string }
type N = A | B | C;
`
	const constEnum = `const enum K { A = 1, B = 2 }
enum F { X = 1 }
interface A { readonly kind: K.A; readonly flag: F; readonly a: number }
interface B { readonly kind: K.B; readonly b: string }
type N = A | B;
`
	both := func(predicate, otherwise string) string {
		return "function viaCall(n: N): string { if (isA(n)) { return `a ${n.a}`; } return " +
			otherwise +
			"; }\n" +
			"function viaComparison(n: N): string { if (n.kind === K.A) { return `a ${n.a}`; } return " +
			otherwise +
			"; }\n" +
			predicate
	}
	for _, probe := range []struct{ name, source, stdout, refusal string }{
		{
			"union-of-literals tag",
			unionTag +
				"function isA(n: N): n is A { return n.kind === K.A; }\n" +
				"function viaCall(n: N): string { return isA(n) ? `a ${n.a}` : `other ${n.kind}`; " +
				"}\nfunction viaComparison(n: N): string { return n.kind === K.A ? `a ${n.a}` : " +
				"`other ${n.kind}`; }\n" +
				"const values: N[] = [{ kind: K.A, flag: F.X, a: 1 }, { kind: K.B, b: 'x' }, { kind: K.C, c: 'y' }];\nfor (const n of values) { console.log(viaCall(n) + ' ' + viaComparison(n)); }\n",
			"",
			"membership over an open tag domain",
		},
		{
			"const enum tag",
			constEnum + "function isA(n: N): n is A { return n.kind === K.A; }\n" + both("", "`b ${n.b}`") +
				"const values: N[] = [{ kind: K.A, flag: F.X, a: 1 }, { kind: K.B, b: 'x' }];\nfor (const n of values) { console.log(viaCall(n) + ' ' + viaComparison(n)); }\n",
			"a 1 a 1\nb x b x\n",
			"",
		},
		// isBC's body keeps B and C, its declared type only C: the call is refused, the comparison lowers.
		// declared type narrower than the body: .a stops earlier at a type predicate whose return is not proven; its
		// .ts side is enumTagSwingRows'
		// "TestKindPredicateMatchesTheWrittenComparison/declared_type_narrower_than_the_body".
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			if probe.refusal != "" {
				if _, lowerSourceAsError := lowerSourceAs(
					test,
					probe.source,
					".ts",
				); lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), probe.refusal) {
					test.Fatalf("want %q, got %v", probe.refusal, lowerSourceAsError)
				}
				return
			}
			program := lowersAndAgreesWithNodeAs(test, probe.source, ".ts")
			if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != probe.stdout {
				test.Fatalf("native: exit %d, stdout %q, stderr %q; want 0 and %q", code, stdout, stderr, probe.stdout)
			}
		})
	}
}

// What the walk still refuses, each with the reason it gives: a call that isn't an exact predicate's,
// a predicate whose declared type disagrees with its body, and a comparison whose own hazard check
// fails, which a predicate's call meets just as the comparison does. Mutants, each named in the
// commit: condition 2's identity check dropped (the lying T and the twin layouts lower), and the
// hazard check skipped on the predicate path only (the shared value and the wide kind lower). A
// let arrow and a method are predicate values, so R-T80 refuses them first, as indirect calls.
// Ruling: Adamic.md#enums.exact-kind-predicate.
func TestKindPredicateWalkRefusals(test *testing.T) {
	test.Parallel()
	const show = "function show(n: N): string { return isA(n) ? `a ${n.a}` : 'b'; }\nconsole.log(show({ kind: K.A, flag: F.X, a: 1 }));\n"
	for _, probe := range []struct{ name, types, source, refusal string }{
		// Controls: today's comparisons, as the walk judged them before this change.
		{
			"comparison control",
			kindPredicateTypes,
			"function show(n: N): string { return n.kind === K.A ? `a ${n.a}` : 'b'; }\nconsole.log(show({ kind: K.A, flag: F.X, a: 1 }));\n",
			"",
		},
		// The comparison's own hazard, met by the predicate's call. wide is a B whose kind is chosen at run
		// time, which keeps B open (closedKinds, lowering_enum_tag_closed_kind.go).
		// wide kind call: .a stops earlier at an unproven type predicate; its .ts side is enumTagSwingRows'
		// "TestKindPredicateWalkRefusals/wide_kind_call".
		{
			"shared value call",
			"enum K { A = 1, Z = 5 }\nenum L { B = 1, W = 6 }\ninterface A { readonly kind: K.A; readonly a: number }\ninterface B { readonly kind: L.B; readonly b: string }\ntype N = A | B;\n",
			"function isA(n: N): n is A { return n.kind === K.A; }\nfunction show(n: N): string { return isA(n) ? `a ${n.a}` : 'b'; }\nconsole.log(show({ kind: K.A, a: 1 }));\n",
			"share a value",
		},
		{
			"shared value comparison",
			"enum K { A = 1, Z = 5 }\nenum L { B = 1, W = 6 }\ninterface A { readonly kind: K.A; readonly a: number }\ninterface B { readonly kind: L.B; readonly b: string }\ntype N = A | B;\n",
			"function show(n: N): string { return n.kind === K.A ? `a ${n.a}` : 'b'; }\nconsole.log(show({ kind: K.A, a: 1 }));\n",
			"share a value",
		},
		// Condition 2: the checker narrows by the declared type, so one that disagrees proves nothing.
		// lying declared type: .a stops earlier at a type predicate whose return is not proven; its .ts side is
		// enumTagSwingRows' "TestKindPredicateWalkRefusals/lying_declared_type".
		{
			"twin layouts",
			"enum K { A = 1, B = 2 }\nenum F { X = 1 }\ninterface A { readonly kind: K.A; readonly flag: F; readonly a: number }\ninterface B { readonly kind: K.A; readonly b: string }\ntype N = A | B;\n",
			"function isA(n: N): n is A { return n.kind === K.A; }\n" + show,
			kindPredicateRefusal,
		},
		// A const whose annotation is wider than its arrow narrows by its annotation, N here, so its call
		// isn't exact and narrows nothing: a step that changes nothing, and the comparison after it proves A.
		{
			"annotated const wider than its arrow",
			kindPredicateTypes,
			"const isA: (n: N) => n is N = (n: N): n is A => n.kind === K.A;\nfunction show(n: N): string { return isA(n) && n.kind === K.A ? `a ${n.a}` : 'b'; }\nconsole.log(show({ kind: K.A, flag: F.X, a: 1 }));\n",
			"",
		},
		// A generic `n is T & A` is refused by R-T80 first, before the walk sees it: it fails closed.
		{
			"generic, reduced",
			kindPredicateTypes,
			"function isA<T extends N>(n: T): n is T & A { return n.kind === K.A; }\nfunction show(n: N): string { return isA(n) ? `a ${n.a}` : `b ${n.b}`; }\nconst a: A = { kind: K.A, flag: F.X, a: 1 };\nconst b: B = { kind: K.B, b: 'x' };\nconsole.log(show(a));\nconsole.log(show(b));\n",
			"checked predicate overload target never",
		},
		// A `this: void` predicate stops in signature() first (#j8mt4pr, which closed main's shifted arguments).
		// exactKindCall reads the first parameter after `this`, as the ruling says, for the day it lowers.
		{
			"this parameter",
			kindPredicateTypes,
			"function isA(this: void, n: N): n is A { return n.kind === K.A; }\n" + show,
			"a function or method with a this parameter followed by another parameter",
		},
		// Not exact, so the call is any other step.
		{
			"inferred predicate",
			kindPredicateTypes,
			"function isA(n: N) { return n.kind === K.A; }\n" + show,
			kindPredicateRefusal,
		},
		// overloaded: .a stops earlier at an unproven type predicate, since its overload implementation does not prove
		// both directions; its .ts side is enumTagSwingRows' "TestKindPredicateWalkRefusals/overloaded".
		{
			"method",
			kindPredicateTypes,
			"const kinds = { isA(n: N): n is A { return n.kind === K.A; } };\nfunction show(n: N): string { return kinds.isA(n) ? `a ${n.a}` : 'b'; }\nconsole.log(show({ kind: K.A, flag: F.X, a: 1 }));\n",
			"an indirect call of a checked predicate",
		},
		{
			"value alias",
			kindPredicateTypes,
			"function isAlpha(n: N): n is A { return n.kind === K.A; }\nconst isA = isAlpha;\n" + show,
			kindPredicateRefusal,
		},
		{
			"let arrow",
			kindPredicateTypes,
			"let isA = (n: N): n is A => n.kind === K.A;\n" + show,
			"an indirect call of a checked predicate",
		},
		// A default or an optional mark: isA(undefined) would test the default's kind, not the argument's
		// (Language's attack on 5d222aba).
		// parameter with a default: .a stops earlier at a type predicate whose return is not proven; its .ts side is
		// enumTagSwingRows' "TestKindPredicateWalkRefusals/parameter_with_a_default". optional parameter: .a stops
		// earlier at a type predicate whose return is not proven; its .ts side is enumTagSwingRows'
		// "TestKindPredicateWalkRefusals/optional_parameter".
		{
			"const alias singleton",
			kindPredicateTypes,
			"function isA(n: N): n is A { const k = n.kind; return k === K.A; }\n" + show,
			"",
		},
		{
			"asserts",
			kindPredicateTypes,
			"function assertA(n: N): asserts n is A { if (n.kind !== K.A) { throw new Error('not A'); } }\nfunction show(n: N): string { assertA(n); return `a ${n.a}`; }\nconsole.log(show({ kind: K.A, flag: F.X, a: 1 }));\n",
			kindPredicateRefusal,
		},
		{
			"switch (true)",
			kindPredicateTypes,
			"function isA(n: N): n is A { return n.kind === K.A; }\nfunction show(n: N): string { switch (true) { case isA(n): return `a ${n.a}`; } return 'b'; }\nconsole.log(show({ kind: K.A, flag: F.X, a: 1 }));\n",
			kindPredicateRefusal,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			if probe.refusal == "share a value" {
				// .a keeps the shared-value refusal (Adamic's condition 3); in .ts the swing reads the refinement
				// through the checked view at the same site, and its agreement is enumTagSwingRows' row.
				if _, lowerSourceAsError := lowerSourceAs(
					test,
					probe.types+probe.source,
					".a",
				); lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), probe.refusal) {
					test.Fatalf("want %q in .a, got %v", probe.refusal, lowerSourceAsError)
				}
				if _, sites, lowerSourceSwungError := lowerSourceSwung(
					test,
					probe.types+probe.source,
				); lowerSourceSwungError != nil || len(sites) == 0 {
					test.Fatalf("want .ts lowered through the swing, got sites %v and %v", sites, lowerSourceSwungError)
				}
				return
			}
			ext := ".ts"
			if probe.refusal == kindPredicateRefusal {
				ext = ".a"
			}
			_, lowerSourceAsError := lowerSourceAs(test, probe.types+probe.source, ext)
			if probe.refusal == "" {
				if lowerSourceAsError != nil {
					test.Fatalf("want it lowered, got %v", lowerSourceAsError)
				}
				return
			}
			if lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), probe.refusal) {
				test.Fatalf("want %q, got %v", probe.refusal, lowerSourceAsError)
			}
		})
	}
}

// An import under another name and a re-export under another name both resolve to the one
// declaration, so they count; a call through a namespace import is a property access and doesn't, so
// its refinement is the walk's to refuse, and in .ts the swing reads it through the checked view at
// that site instead (enumTagSwingSites).
// Ruling: Adamic.md#enums.exact-kind-predicate.
func TestKindPredicateThroughModules(test *testing.T) {
	test.Parallel()
	library := kindPredicateTypes +
		"export function isA(n: N): n is A { return n.kind === K.A; }\nexport { K, F };\nexport type { A, B, N };\n"
	for _, probe := range []struct{ name, main, refusal string }{
		{
			"import as",
			"import { isA as isAlpha, K, F, type N } from './library';\nfunction show(n: N): string { return isAlpha(n) ? `a ${n.a}` : 'b'; }\nconsole.log(show({ kind: K.A, flag: F.X, a: 1 }));\n",
			"",
		},
		{
			"re-export as",
			"import { isBeta, K, F, type N } from './relay';\nfunction show(n: N): string { return isBeta(n) ? `a ${n.a}` : 'b'; }\nconsole.log(show({ kind: K.A, flag: F.X, a: 1 }));\n",
			"",
		},
		{
			"namespace import",
			"import * as library from './library';\nfunction show(n: library.N): string { return library.isA(n) ? `a ${n.a}` : 'b'; }\nconsole.log(show({ kind: library.K.A, flag: library.F.X, a: 1 }));\n",
			kindPredicateRefusal,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			directory := test.TempDir()
			for name, source := range map[string]string{
				"library.ts": library,
				"relay.ts":   "export { isA as isBeta, K, F } from './library';\nexport type { N } from './library';\n",
				"main.ts":    probe.main,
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
				test.Fatalf("Load: %v", loadError)
			}
			_, lowerError := Lower(context.Background(), program)
			swung := enumTagSwungAt(filepath.Join(directory, "main.ts"))
			if lowerError != nil {
				test.Fatalf("want it lowered, got %v", lowerError)
			}
			if (probe.refusal != "") != (len(swung) > 0) {
				test.Fatalf("want the swing at a site %v, got sites %v", probe.refusal != "", swung)
			}
		})
	}
}

// Both X and its fields carry the open tag shape of the wide-kind refusal pin. No method is called:
// the indexed keys name types, even though IsPartOfTypeNode says false for their string literals.
const enumTagTypePositionTypes = `enum Kind { A = 1, B = 2 }
type Tagged = { readonly kind: Kind.A; readonly value: number } | { readonly kind: Kind; readonly value: string };
type X = { readonly kind: Kind.A; readonly literal: Tagged; readonly name: Tagged } | { readonly kind: Kind; readonly literal: Tagged; readonly name: Tagged };
`

// Mutant for #b4cmnnz: drop !hasTypeAncestor(node) from enumRefusal's read gate. The NodeFactory
// and generic-only rows fail with the open-enum tag words at their indexed keys. Run and restored;
// no enum mutants file exists, so this comment records the mutant beside its catcher.
func TestEnumTagTypePositions(test *testing.T) {
	test.Parallel()
	const methods = `create(literal: X["literal"]): void; update<T extends X>(name: T["name"]): void`
	for _, probe := range []struct{ name, methods string }{
		{"NodeFactory", methods},
		{"generic only", strings.Replace(methods, `X["literal"]`, "string", 1)},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(probe.name+extension, func(test *testing.T) {
				test.Parallel()
				source := enumTagTypePositionTypes + "interface NodeFactory { " + probe.methods + " }\n"
				if _, lowerSourceAsError := lowerSourceAs(test, source, extension); lowerSourceAsError != nil {
					test.Fatalf("want type-only method signatures lowered, got %v", lowerSourceAsError)
				}
			})
		}
	}
}

// The same union's actual refinement still needs a runtime tag proof, with the existing diagnostic
// words at the read itself. A type-position exemption must not let this unproven layout through.
// wide is an X whose kind is chosen at run time, which keeps X's open member open (closedKinds,
// lowering_enum_tag_closed_kind.go). It follows the read, so the read stays at 4:71.
func TestEnumTagRuntimeRefinementPosition(test *testing.T) {
	test.Parallel()
	const read = "function read(value: X): Tagged { if (value.kind === Kind.B) { return value.literal; } return value.literal; }\n"
	const wide = "function numeric(): number { return 1; }\nconst wide: X = { kind: numeric(), literal: { kind: Kind.A, value: 1 }, name: { kind: Kind.A, value: 2 } };\n"
	test.Run(".ts", func(test *testing.T) {
		// In .ts the swing reads the refinement at 4:71 through the checked view instead, and the
		// program stops next at wide's build, a number into the Kind.A slot.
		test.Parallel()
		_, sites, lowerSourceSwungError := lowerSourceSwung(test, enumTagTypePositionTypes+read+wide)
		if !swungAtSuffix(sites, "/main.ts:4:71") || lowerSourceSwungError == nil || !strings.Contains(
			lowerSourceSwungError.Error(),
			"main.ts:6:25: Adamic 0.1 refuses an unproven value assigned to a numeric literal or enum member slot Kind.A",
		) {
			test.Fatalf(
				"want the swing at main.ts:4:71 and the stop at wide's build, got sites %v and %v",
				sites,
				lowerSourceSwungError,
			)
		}
	})
	for _, extension := range []string{".a"} {
		test.Run(extension, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, enumTagTypePositionTypes+read+wide, extension)
			var refused *Refused
			if !errors.As(lowerSourceAsError, &refused) || refused.What != kindPredicateRefusal ||
				refused.Fix != "use a member-specific tag from a multi-member enum, a string enum, or a plain "+
					"literal tag (adamic/enum-tag)" ||
				!strings.HasSuffix(refused.Where, "/main"+extension+":4:71") {
				test.Fatalf("want exact open-enum tag refusal at main%s:4:71, got %v", extension, lowerSourceAsError)
			}
		})
	}
}

// A heritage base runs even though ExpressionWithTypeArguments is classified as a type node.
// Judge the actual read directly so an earlier class-heritage stop cannot mask this rule.
// Mutant run and restored: drop hasTypeAncestor's ExpressionWithTypeArguments expression case;
// the heritage row returns nil instead of the ordinary read's enum-tag Refused. wide is an X whose kind is
// chosen at run time, which keeps X's open member open (closedKinds, lowering_enum_tag_closed_kind.go).
func TestEnumTagHeritageExpressionRefusal(test *testing.T) {
	test.Parallel()
	types := strings.ReplaceAll(
		enumTagTypePositionTypes,
		"readonly literal: Tagged",
		"readonly literal: Tagged & { readonly base: typeof Base }",
	) + "class Base {}\n"
	const wide = "function numeric(): number { return 1; }\nconst wide: X = { kind: numeric(), literal: { kind: Kind.A, value: 1, base: Base }, name: { kind: Kind.A, value: 2 } };\n"
	var ordinary *Refused
	for _, probe := range []struct{ name, body string }{
		{"ordinary", "return value.kind === Kind.B ? value.literal.base : Base;"},
		{"heritage", "class D extends (value.kind === Kind.B ? value.literal.base : Base) {}"},
	} {
		// Not parallel: the heritage row reads ordinary, the refusal the ordinary row before it writes.
		test.Run(probe.name, func(test *testing.T) {
			lowering, statements := enumGuardProof(test, types+"function use(value: X) { "+probe.body+" }\n"+wide)
			var read *ast.Node
			var visit ast.Visitor
			visit = func(node *ast.Node) bool {
				if ast.IsIdentifier(node) &&
					node.Text() == "value" &&
					node.Parent.Kind == ast.KindPropertyAccessExpression &&
					node.Parent.Name().Text() == "literal" {
					read = node
					return true
				}
				return node.ForEachChild(visit)
			}
			for _, statement := range statements {
				if visit(statement) {
					break
				}
			}
			if read == nil {
				test.Fatal("missing refined union read")
			}
			enumRefusalError := lowering.enumRefusal(read)
			var refused *Refused
			if !errors.As(enumRefusalError, &refused) ||
				refused.What != kindPredicateRefusal ||
				refused.Where != lowering.program.Where(read) {
				test.Fatalf("want enum-tag Refused at the refined read, got %v", enumRefusalError)
			}
			if probe.name == "ordinary" {
				ordinary = refused
			} else if ordinary == nil || refused.What != ordinary.What || refused.Fix != ordinary.Fix {
				test.Fatalf("want the ordinary read's exact refusal, got %v", enumRefusalError)
			}
		})
	}
}
