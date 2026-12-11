package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/javascript"
)

const kindSetTypes = `enum K { A=1, B=2, C=3 }
enum F { X=1 }
interface A { readonly kind: K.A; readonly flag: F; readonly a: string }
interface B { readonly kind: K.B; readonly b: number }
interface C { readonly kind: K.C; readonly c: boolean }
type N=A|B|C;
`
const kindSetValues = `const a:A={kind:K.A,flag:F.X,a:'alpha'};
const b:B={kind:K.B,b:7};
const c:C={kind:K.C,c:false};
console.log(show(a)); console.log(show(b)); console.log(show(c));
`
const kindSetShow = `function show(n:N):string {
 if (isAB(n)) { if(n.kind===K.A) return n.a; return String(n.b); }
 return String(n.c);
}
`

var kindSetBodies = []struct{ name, body, refused string }{
	{"disjunction", "return (n.kind===K.A) || (K.B===(n.kind));", ""},
	{
		"switch",
		"switch(n.kind) { case K.A: case K.B: return true; case K.C: return false; default: return false; }",
		"return paths through KindSwitchStatement are not verified",
	},
	{
		"switch_tail",
		"switch(n.kind) { case K.A: return true; case K.B: return true; } return false;",
		"return paths through KindSwitchStatement are not verified",
	},
	{"alias", "const k=n.kind; return k===K.A || k===K.B;", "return expression is not a trusted check on n"},
	{"guard", "return n && (n.kind===K.A || n.kind===K.B);", "return expression is not a trusted check on n"},
	{"double_guard", "return !!n && (n.kind===K.A || n.kind===K.B);", "return expression is not a trusted check on n"},
	{
		"if_guard_alias",
		"if(n) { const kind=n.kind; return kind===K.A || kind===K.B; } return false;",
		"branch is not a trusted parameter check",
	},
}

// U1 judges calls in .ts; Adamic.md#narrowing.proven-predicates leaves .a's independent predicate
// verifier intact. Each admitted shape reads both branches and all three kinds.
func TestKindSetPredicateShapesAgreeWithNode(test *testing.T) {
	test.Parallel()
	for _, kindSetBody := range kindSetBodies {
		for _, extension := range []string{".ts", ".a"} {
			if extension == ".a" && kindSetBody.refused != "" {
				continue
			}
			test.Run(kindSetBody.name+extension, func(test *testing.T) {
				test.Parallel()
				source := kindSetTypes +
					"function isAB(n:N):n is A|B { " +
					kindSetBody.body +
					" }\n" +
					kindSetShow +
					kindSetValues
				program := lowersAndAgreesWithNodeAs(test, source, extension)
				if code, out, errs := brandedNative(test, program); code != 0 || out != "alpha\n7\nfalse\n" {
					test.Fatalf("kind-set %s: exit=%d stdout=%q stderr=%q", kindSetBody.name, code, out, errs)
				}
			})
		}
	}
}
func TestKindSetDotAKeepsPredicateVerifierRefusals(test *testing.T) {
	test.Parallel()
	for _, kindSetBody := range kindSetBodies {
		if kindSetBody.refused == "" {
			continue
		}
		test.Run(kindSetBody.name, func(test *testing.T) {
			test.Parallel()
			source := kindSetTypes +
				"function isAB(n:N):n is A|B { " +
				kindSetBody.body +
				" }\n" +
				kindSetShow +
				kindSetValues
			_, lowerSourceAsError := lowerSourceAs(test, source, ".a")
			var refused *Refused
			want := "a type predicate whose return is not proven (" + kindSetBody.refused + ")"
			if !errors.As(lowerSourceAsError, &refused) || refused.What != want {
				test.Fatalf(".a verifier: want %q, got %v", want, lowerSourceAsError)
			}
		})
	}
}

// These direct controls isolate the grammar from .a's verifier and any later
// lowering stop. Every member of the complete body must be read into its set.
func TestKindSetBodyGrammar(test *testing.T) {
	test.Parallel()
	for _, kindSetBody := range kindSetBodies {
		test.Run(kindSetBody.name, func(test *testing.T) {
			test.Parallel()
			lowering, statements := enumGuardProof(
				test,
				kindSetTypes+"function isAB(n:N):n is A|B { "+kindSetBody.body+" }\n",
			)
			for _, statement := range statements {
				if statement.Kind == ast.KindFunctionDeclaration && statement.Name().Text() == "isAB" {
					field, members, ok := lowering.kindPredicateBody(statement.Body(), statement.Parameters()[0].Name())
					if !ok || field != "kind" || len(members) != 2 {
						test.Fatalf(
							"kind-set grammar %s: field=%q members=%d recognized=%v",
							kindSetBody.name,
							field,
							len(members),
							ok,
						)
					}
					return
				}
			}
			test.Fatal("missing predicate")
		})
	}
}
func TestKindSetNullableGuardsKeepMembershipBoundary(test *testing.T) {
	test.Parallel()
	for _, kindSetBody := range kindSetBodies {
		if kindSetBody.name != "double_guard" && kindSetBody.name != "if_guard_alias" {
			continue
		}
		test.Run(kindSetBody.name, func(test *testing.T) {
			test.Parallel()
			source := kindSetTypes +
				"function isAB(n:N|undefined):n is A|B { " +
				kindSetBody.body +
				" }\n" +
				"function show(n:N|undefined):string { if(isAB(n)) { if(n.kind===K.A) return n.a; return " +
				"String(n.b); } if(!n) return 'missing'; return String(n.c); }\n" +
				kindSetValues +
				"console.log(show(undefined));\n"
			_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
			var stop *NotYet
			if !errors.As(lowerSourceAsError, &stop) ||
				stop.What != "checked predicate membership over an open tag domain" {
				test.Fatalf("nullable membership boundary: %v", lowerSourceAsError)
			}
		})
	}
}
func TestKindSetConstArrowKeepsBothBoundaries(test *testing.T) {
	test.Parallel()
	const predicate = "const isAB=(n:N):n is A|B => n.kind===K.A || n.kind===K.B;\n"
	for _, extension := range []string{".ts", ".a"} {
		test.Run(extension, func(test *testing.T) {
			test.Parallel()
			trueSource := kindSetTypes +
				predicate +
				strings.Replace(kindSetShow, "return String(n.c);", "return 'other';", 1) +
				kindSetValues
			program := lowersAndAgreesWithNodeAs(test, trueSource, extension)
			if code, out, errs := brandedNative(test, program); code != 0 || out != "alpha\n7\nother\n" {
				test.Fatalf("arrow true side: exit=%d stdout=%q stderr=%q", code, out, errs)
			}
			falseSource := kindSetTypes + predicate + kindSetShow + kindSetValues
			if extension == ".a" {
				// Its verified body proves the false answer; .ts keeps the checked closure.
				program := lowersAndAgreesWithNodeAs(test, falseSource, extension)
				if code, out, errs := brandedNative(test, program); code != 0 || out != "alpha\n7\nfalse\n" {
					test.Fatalf("verified arrow false side: exit=%d stdout=%q stderr=%q", code, out, errs)
				}
				return
			}
			_, lowerSourceAsError := lowerSourceAs(test, falseSource, extension)
			var stop *NotYet
			if !errors.As(lowerSourceAsError, &stop) ||
				!strings.Contains(stop.What, "a call through a predicate value whose false answer isn't checked") {
				test.Fatalf("arrow false-side boundary: %v", lowerSourceAsError)
			}
		})
	}
}

func TestKindSetPredicateFallbacksKeepFamilyOne(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct{ name, body, extra string }{
		{"extra_disjunct", "return n.kind===K.A || n.kind===K.B || n.kind>0;", ""},
		{"call", "return n.kind===K.A || more(n);", "function more(n:N):boolean { return n.kind===K.B; }\n"},
		{"written_alias", "let k=n.kind; return k===K.A || k===K.B;", ""},
		{"alias_other_read", "const k=n.kind; return k===K.A || n.kind===K.B;", ""},
		{"nonliteral_case", "switch(n.kind) { case K.A: case K.B: return 1>0; default: return false; }", ""},
		{"true_default", "switch(n.kind) { case K.A: case K.B: return true; default: return true; }", ""},
		{"two_fields", "return n.kind===K.A || n.other===K.B;", ""},
		{"two_enums", "return n.kind===K.A || n.kind===L.B;", "enum L { B=2, D=4 }\n"},
		{
			"duplicate_case",
			"switch(n.kind) { case K.A: return false; case K.A: return true; default: return false; }",
			"",
		},
		{"k04", "switch(n.kind) { case K.A: return false; case K.D: return true; default: return false; }", ""},
		{
			"duplicate_case_true_first",
			"switch(n.kind) { case K.A: return true; case K.A: return false; default: return false; }",
			"",
		},
		{"primitive_guard", "return !!n && (n.length===K.A || n.length===K.B);", ""},
		{"not_equal", "return n.kind!==K.C;", ""},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			types := kindSetTypes
			if testCase.name == "k04" {
				types = strings.Replace(types, "C=3", "C=3, D=1", 1)
			}
			if testCase.name == "two_fields" {
				types = strings.ReplaceAll(types, "readonly kind:", "readonly other:K; readonly kind:")
			}
			if testCase.name == "two_enums" {
				types = strings.Replace(types, "readonly kind: K.B", "readonly kind: L.B", 1)
			}
			source := testCase.extra + types + "function isAB(n:N):n is A|B { " + testCase.body + " }\n" + kindSetShow
			if testCase.name == "primitive_guard" {
				source = "enum K { A=1, B=2 } function isAB(n:string):n is string { " + testCase.body + " }"
			}
			lowering, statements := enumGuardProof(test, source)
			for _, declaration := range statements {
				if declaration.Kind == ast.KindFunctionDeclaration && declaration.Name().Text() == "isAB" {
					if _, _, recognized := lowering.kindPredicateBody(
						declaration.Body(),
						declaration.Parameters()[0].Name(),
					); recognized {
						test.Fatalf("kind-set body fallback %s was partially recognized", testCase.name)
					}
				}
			}
			if testCase.name == "primitive_guard" || testCase.name == "k04" {
				return
			} // These pins isolate the recognizer from unrelated later fences.
			switch testCase.name {
			// extra_disjunct: .a stops earlier at a type predicate whose return is not proven (its return is not a
			// trusted check); its .ts side is enumTagSwingRows'
			// "TestKindSetPredicateFallbacksKeepFamilyOne/extra_disjunct". call: .a stops earlier at a type predicate
			// whose return is not proven (its return is not a trusted check); its .ts side is enumTagSwingRows'
			// "TestKindSetPredicateFallbacksKeepFamilyOne/call". written_alias: .a stops earlier at a type predicate
			// whose return is not proven (its return is not a trusted check); its .ts side is enumTagSwingRows'
			// "TestKindSetPredicateFallbacksKeepFamilyOne/written_alias". alias_other_read: .a stops earlier at a type
			// predicate whose return is not proven (its return is not a trusted check); its .ts side is
			// enumTagSwingRows' "TestKindSetPredicateFallbacksKeepFamilyOne/alias_other_read". nonliteral_case: .a
			// stops earlier at a type predicate whose return is not proven (its paths through a kind switch are not
			// verified); its .ts side is enumTagSwingRows'
			// "TestKindSetPredicateFallbacksKeepFamilyOne/nonliteral_case". true_default: .a stops earlier at a type
			// predicate whose return is not proven (its paths through a kind switch are not verified); its .ts side is
			// enumTagSwingRows' "TestKindSetPredicateFallbacksKeepFamilyOne/true_default". two_fields: .a stops earlier
			// at a type predicate whose return is not proven (its return is not a trusted check); its .ts side is
			// enumTagSwingRows' "TestKindSetPredicateFallbacksKeepFamilyOne/two_fields". duplicate_case: .a stops
			// earlier at a type predicate whose return is not proven (its paths through a kind switch are not
			// verified); its .ts side is enumTagSwingRows' "TestKindSetPredicateFallbacksKeepFamilyOne/duplicate_case".
			// duplicate_case_true_first: .a stops earlier at a type predicate whose return is not proven (its paths
			// through a kind switch are not verified); its .ts side is enumTagSwingRows'
			// "TestKindSetPredicateFallbacksKeepFamilyOne/duplicate_case_true_first". not_equal: .a stops earlier at a
			// type predicate whose return is not proven (its return is not a trusted check); its .ts side is
			// enumTagSwingRows' "TestKindSetPredicateFallbacksKeepFamilyOne/not_equal".
			case "extra_disjunct", "call", "written_alias", "alias_other_read", "nonliteral_case", "true_default",
				"two_fields", "duplicate_case", "duplicate_case_true_first", "not_equal":
				return
			}
			if _, lowerSourceAsError := lowerSourceAs(
				test,
				source,
				".a",
			); lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), kindPredicateRefusal) {
				test.Fatalf("kind-set fallback %s: want family 1, got %v", testCase.name, lowerSourceAsError)
			}
		})
	}
}

// R-T80 still refuses membership over this open tag domain before lowering the
// read. Ask the flow proof directly too, so the false-side set rule is exercised
// and cannot silently change when that earlier fence lifts.
func TestKindSetFalseSideKeepsPartialTag(test *testing.T) {
	test.Parallel()
	source := strings.Replace(kindSetTypes, "readonly kind: K.C", "readonly kind: K.B|K.C", 1) +
		"function isAB(n:N):n is A|B { return n.kind===K.A || n.kind===K.B; }\n" +
		"function show(n:N):string { if(isAB(n)) return 'selected'; return String(n.c); }\n" +
		"const c:C={kind:K.C,c:false}; console.log(show(c));\n"
	lowering, statements := enumGuardProof(test, source)
	var read *ast.Node
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindPropertyAccessExpression && node.Name().Text() == "c" {
			read = node.Expression()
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
		test.Fatal("missing false-side read")
	}
	declared := lowering.checker.GetTypeOfSymbol(lowering.checker.GetSymbolAtLocation(read))
	if !lowering.enumTagRefinementProven(read, declared) {
		test.Fatal("kind-set partial tag was dropped from the false side")
	}
	if _, lowerSourceAsError := lowerSourceAs(
		test,
		source,
		".ts",
	); lowerSourceAsError != nil &&
		!strings.Contains(lowerSourceAsError.Error(), "membership over an open tag domain") {
		test.Fatalf("partial-tag fail-closed stop: %v", lowerSourceAsError)
	}
}

func TestKindSetPredicateLieStopsAtCheckedRead(test *testing.T) {
	test.Parallel()
	const source = `enum Kind { A, B, C }
interface Base { readonly kind:Kind }
interface XA extends Base { readonly kind:Kind.A; readonly a:string }
interface ZA extends Base { readonly kind:Kind.B; readonly a:string }
interface XB extends Base { readonly kind:Kind.C; readonly b:number }
interface YA extends Base { readonly kind:Kind.A; readonly a:number }
function isText(n:Base):n is XA|ZA { return n.kind===Kind.A || n.kind===Kind.B; }
function guard(run:()=>string):string { try { return run(); } catch(error) { return 'threw'; } }
type Inner=YA|XB;
type Outer=Inner|XA|ZA;
function show(s:Outer):string { return isText(s) ? guard(()=>String(s.a).toUpperCase()+typeof s.a) : 'other'; }
const ya:YA={kind:Kind.A,a:3}; console.log(show(ya));
`
	if observed := runAgreementNode(
		test,
		writeAgreementSource(test, "main.ts", source),
	); observed.code != 0 || string(observed.stdout) != "3number\n" {
		test.Fatalf("lying Node twin: %+v", observed)
	}
	program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("kind-set checked lie: %v", lowerSourceAsError)
	}
	brandedStopsProgram(test, program, "adamic: panic: field read failed: s.a is not a string")
}

// Optimizer's source-fit seam: Ident's kind fits the resolved claim, while a
// second source of Num's kind may lack NumLit's fields. A successful first kind
// never licenses replacing the closed Ex by the whole Ident | NumLit claim.
func TestKindSetClosedSourcesFitEveryKind(test *testing.T) {
	test.Parallel()
	const predicate = "function isSelected(n:Node):n is Ident|NumLit { return n.kind===K.Ident || n.kind===K.Num; }\n" +
		"function show(n:Body|Ex):string { if(isSelected(n)) { if(n.kind===K.Ident) return n.name; return n.text; } return 'other'; }\n"
	for _, testCase := range []struct {
		name, source string
		fit          bool
	}{
		{
			"all_fit",
			"interface ExtraNum extends NumLit { readonly extra:number }\nconst numbered:ExtraNum={kind:K.Num,pos:2,extra:9,text:'7',_expressionBrand:undefined,_literalBrand:undefined};\n",
			true,
		},
		{
			"one_does_not_fit",
			"interface ExtraNum extends Ex { readonly kind:K.Num; readonly extra:number }\nconst numbered:ExtraNum={kind:K.Num,pos:2,extra:9,_expressionBrand:undefined};\n",
			false,
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			source := closedKindTypes +
				testCase.source +
				predicate +
				"console.log(show(body)); console.log(show(ident)); console.log(show(numbered));\n"
			if !testCase.fit {
				// .a stops earlier at the predicate under Adamic.md#narrowing.proven-predicates, so the fit is judged
				// in .ts: a source that doesn't fit leaves the refinement to the swing's checked view
				// (enumTagSwingSites), and its agreement is enumTagSwingRows'
				// "TestKindSetClosedSourcesFitEveryKind/one_does_not_fit".
				if _, sites, lowerSourceSwungError := lowerSourceSwung(test, source); len(sites) == 0 {
					test.Fatalf(
						"kind-set all-kinds fit: a closed source with only its first kind fitting narrowed with no swing (%v)",
						lowerSourceSwungError,
					)
				}
				return
			}
			program := lowersAndAgreesWithNodeAs(test, source, ".ts")
			if code, out, errs := brandedNative(test, program); code != 0 || out != "other\nx\n7\n" {
				test.Fatalf("closed kind-set sources: exit=%d stdout=%q stderr=%q", code, out, errs)
			}
		})
	}
}

// Body is in the predicate set but outside K(Ex): it has no Ex source to fit.
// The Ident source still licenses replacing Ex by the resolved whole claim.
func TestKindSetClosedSourcesIgnoreKindsOutsideDomain(test *testing.T) {
	test.Parallel()
	const predicate = "function selected(n:Node):n is Ident|Body { return n.kind===K.Ident || n.kind===K.Body; }\n" +
		"function show(n:Body|Ex):string { if(selected(n)) { if(n.kind===K.Body) return n.b; return n.name; } return 'other'; }\n"
	source := closedKindTypes + predicate + "console.log(show(body)); console.log(show(ident));\n"
	program := lowersAndAgreesWithNodeAs(test, source, ".ts")
	if code, out, errs := brandedNative(test, program); code != 0 || out != "block\nx\n" {
		test.Fatalf("outside closed kind: exit=%d stdout=%q stderr=%q", code, out, errs)
	}
}

// Equal-valued tags make isD true for A at runtime. The existing checked-view
// boundary stops the missing string read; neither singleton nor set reads garbage.
func TestKindSetEqualValueTagsStopAtCheckedRead(test *testing.T) {
	test.Parallel()
	const common = `enum K { A=1, B=2, D=1 }
interface A { readonly kind: K.A; readonly a: number }
interface D { readonly kind: K.D; readonly d: string }
`
	for _, testCase := range []struct{ name, source string }{
		{
			"singleton",
			"function isD(n:A|D):n is D { return n.kind===K.D; }\nfunction show(n:A|D):void { console.log(String(isD(n))); if(isD(n)) console.log(n.d); }\n",
		},
		{
			"set",
			"interface B { readonly kind:K.B; readonly d:string }\nfunction isD(n:A|D|B):n is D|B { return n.kind===K.D || n.kind===K.B; }\nfunction show(n:A|D|B):void { console.log(String(isD(n))); if(isD(n)) console.log(n.d); }\n",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			source := common + testCase.source + "const a:A={kind:K.A,a:7}; show(a);\n"
			observed := runAgreementNode(test, writeAgreementSource(test, "main.ts", source))
			if observed.code != 0 || string(observed.stdout) != "true\nundefined\n" {
				test.Fatalf("equal-value Node: %+v", observed)
			}
			program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
			if lowerSourceAsError != nil {
				test.Fatalf("equal-value checked read no longer lowers: %v", lowerSourceAsError)
			}
			wantError := "adamic: panic: field read failed: n.d is not initialized; expected string, found missing\n"
			generated := writeAgreementSource(test, "generated.mjs", javascript.JavaScript(program))
			js := runAgreementNode(test, generated)
			if js.code != 70 || string(js.stdout) != "true\n" || string(js.stderr) != wantError {
				test.Fatalf("equal-value JavaScript: exit=%d stdout=%q stderr=%q", js.code, js.stdout, js.stderr)
			}
			code, out, errs := brandedNative(test, program)
			if code != 70 || out != "true\n" || errs != wantError {
				test.Fatalf("equal-value native: exit=%d stdout=%q stderr=%q", code, out, errs)
			}
		})
	}
}

// A union claim must fit every source: being a union never bypasses source fit.
// Odd carries A's kind but B's layout and relates to neither member.
func TestKindSetUnionClaimFitsEverySource(test *testing.T) {
	test.Parallel()
	const base = `enum K { Body=1, A=2, B=3 }
interface Node { readonly kind: K; readonly pos: number }
interface Body extends Node { readonly kind: K.Body; readonly b0: string }
interface Ex extends Node { readonly _exBrand: undefined }
interface A extends Ex { readonly kind: K.A; readonly a: string }
interface B extends Ex { readonly kind: K.B; readonly b: string }
function isAOrB(n:Node):n is A|B { return n.kind===K.A || n.kind===K.B; }
function read(y:A|B):string { return y.kind===K.A ? y.a : y.b; }
function show(x:Body|Ex):string { return isAOrB(x) ? read(x) : 'other'; }
const body:Body={kind:K.Body,pos:0,b0:'z'};
const a:A={kind:K.A,pos:1,_exBrand:undefined,a:'x'};
console.log(show(body)); console.log(show(a));
`
	for _, testCase := range []struct{ name, source string }{
		{"control", ""},
		{"odd_declared", "interface Odd extends Ex { readonly kind:K.A; readonly b:string }\n"},
		{
			"odd_built",
			"interface Odd extends Ex { readonly kind:K.A; readonly b:string }\nconst odd:Odd={kind:K.A,pos:2,_exBrand:undefined,b:'y'}; console.log(show(odd));\n",
		},
		{
			"odd_anonymous",
			"const raw={kind:K.A as const,pos:3,_exBrand:undefined,b:'w'}; const anon:Ex=raw; console.log(show(anon));\n",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			source := base + testCase.source
			if testCase.name == "control" {
				program := lowersAndAgreesWithNodeAs(test, source, ".ts")
				if code, out, errs := brandedNative(test, program); code != 0 || out != "other\nx\n" {
					test.Fatalf("union-claim control: exit=%d stdout=%q stderr=%q", code, out, errs)
				}
				return
			}
			// .a stops earlier at the predicate under Adamic.md#narrowing.proven-predicates, so the fit is judged in
			// .ts: a source fitting neither member leaves the refinement to the swing's checked view
			// (enumTagSwingSites), and each row's agreement is enumTagSwingRows'
			// "TestKindSetUnionClaimFitsEverySource/<row>".
			if _, sites, lowerSourceSwungError := lowerSourceSwung(test, source); len(sites) == 0 {
				test.Fatalf(
					"kind-set union claim %s: a source fitting neither claimed member narrowed with no swing (%v)",
					testCase.name,
					lowerSourceSwungError,
				)
			}
		})
	}
}
