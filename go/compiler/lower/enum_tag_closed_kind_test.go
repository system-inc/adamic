package lower

import (
	"context"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

// tsc's node shapes, small: Node's kind is the whole open enum K, and each branded supertype (Ex for
// Expression, Lit for LiteralExpression, PropLike for JSDocPropertyLikeTag, Stmt for Statement) carries
// a phantom brand typed undefined, so a node of another family isn't assignable to it, and leaves with
// literal kinds. Every refinement of a union holding one of them is the walk's: its kind is open, so
// enumTagHazardOf calls it a hazard, and closedKinds decides (lowering_enum_tag_closed_kind.go, #x2cjvy9, Adamic's
// ruling of Nov 17). The predicates live in each row, since one .a can't prove refuses its program.
const closedKindTypes = `enum K { Body = 1, Ident = 2, Num = 3, Str = 4, Big = 5, Return = 6, Prop = 7, Param = 8, If = 9, Ret = 10, Computed = 11, Bin = 12 }
interface Node { readonly kind: K; readonly pos: number }
interface Body extends Node { readonly kind: K.Body; readonly b: string }
interface Ex extends Node { readonly _expressionBrand: undefined }
interface Ident extends Ex { readonly kind: K.Ident; readonly name: string }
interface Lit extends Ex { readonly _literalBrand: undefined; readonly text: string }
interface NumLit extends Lit { readonly kind: K.Num }
interface StrLit extends Lit { readonly kind: K.Str }
interface BigLit extends Lit { readonly kind: K.Big }
interface Tag extends Node { readonly tagName: string }
interface ReturnTag extends Tag { readonly kind: K.Return; readonly typeText: string }
interface PropLike extends Tag { readonly _declarationBrand: undefined; readonly bracketed: boolean }
interface PropTag extends PropLike { readonly kind: K.Prop }
interface ParamTag extends PropLike { readonly kind: K.Param }
interface Stmt extends Node { readonly _statementBrand: undefined; readonly line: number }
interface IfStmt extends Stmt { readonly kind: K.If; readonly test: string }
interface RetStmt extends Stmt { readonly kind: K.Ret }
const body: Body = { kind: K.Body, pos: 0, b: 'block' };
const ident: Ident = { kind: K.Ident, pos: 1, name: 'x', _expressionBrand: undefined };
`

// isBody is tsc's isBlock over ConciseBody, FunctionBody | Expression, as Body | Ex.
const closedKindIsBody = "function isBody(n: Body | Ex): n is Body { return n.kind === K.Body; }\n"

// The ConciseBody rows, which TestClosedKindDotA holds in .a too. Each predicate row reads only its
// true side: R-T80 keeps the hazard (lowering_predicates_checked.go), so a read on a predicate's false side over
// an open S is NotYet there, whatever the walk proves.
var closedKindConciseBody = []struct{ name, source, stdout string }{
	{
		"concise body predicate",
		closedKindIsBody +
			"function show(x: Body | Ex): string { return isBody(x) ? x.b : 'expression'; }\nconsole.log(show(body));\nconsole.log(show(ident));\n",
		"block\nexpression\n",
	},
	{
		"concise body comparison",
		"function show(x: Body | Ex): string { return x.kind !== K.Body ? `expression ${x.pos}` : 'body'; }\nconsole.log(show(body));\nconsole.log(show(ident));\n",
		"body\nexpression 1\n",
	},
}

// A closed supertype's narrowing lowers and agrees with Node, on the JavaScript backend and sanitized
// natively, one row per shape tsc's refusals met: ConciseBody's, LiteralExpression's with three kinds,
// JSDocPropertyLikeTag's with two leaves, and Statement's in a switch, whose default clause drops the
// one case's member. Mutants (scratchpad m3): K(S) taking every declared type's kind, assignable or not,
// puts Body, Ident and Return in the domains, and each predicate row refuses; the comparison and switch
// rows hold, since a comparison keeps S on both sides and never reads K(S).
func TestClosedKindNarrowingLowers(test *testing.T) {
	test.Parallel()
	probes := append([]struct{ name, source, stdout string }{}, closedKindConciseBody...)
	probes = append(probes, []struct{ name, source, stdout string }{
		{
			"literal expression",
			"function isIdent(n: Ident | Lit): n is Ident { return n.kind === K.Ident; }\n" +
				"function show(x: Ident | Lit): string { return isIdent(x) ? `id ${x.name}` : 'literal'; }\n" +
				"function text(x: Ident | Lit): string { return x.kind !== K.Ident ? x.text : 'id'; }\n" +
				"const num: NumLit = { kind: K.Num, pos: 2, text: '1', _expressionBrand: undefined, " +
				"_literalBrand: undefined };\n" +
				"console.log(show(ident));\nconsole.log(show(num));\nconsole.log(text(num));\nconsole.log(text(ident));\n",
			"id x\nliteral\n1\nid\n",
		},
		{
			"property-like tag",
			"function isReturnTag(n: ReturnTag | PropLike): n is ReturnTag { return n.kind === K.Return; }\n" +
				"function show(x: ReturnTag | PropLike): string { return isReturnTag(x) ? x.typeText : 'tag'; }\n" +
				"function bracketed(x: ReturnTag | PropLike): string { return x.kind !== K.Return ? " +
				"String(x.bracketed) : 'return'; }\n" +
				"const ret: ReturnTag = { kind: K.Return, pos: 3, tagName: 'returns', typeText: 'number' };\n" +
				"const prop: PropTag = { kind: K.Prop, pos: 4, tagName: 'property', _declarationBrand: undefined, " +
				"bracketed: true };\n" +
				"console.log(show(ret));\nconsole.log(show(prop));\nconsole.log(bracketed(prop));\nconsole.log(bracketed(ret));\n",
			"number\ntag\ntrue\nreturn\n",
		},
		{
			"statement switch",
			"function show(x: Ident | Stmt): string { switch (x.kind) { case K.Ident: return 'ident'; default: " +
				"return `line ${x.line}`; } }\n" +
				"const ifs: IfStmt = { kind: K.If, pos: 5, line: 7, test: 'x', _statementBrand: undefined };\n" +
				"console.log(show(ident));\nconsole.log(show(ifs));\n",
			"ident\nline 7\n",
		},
	}...)
	for _, probe := range probes {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program := lowersAndAgreesWithNodeAs(test, closedKindTypes+probe.source, ".ts")
			if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != probe.stdout {
				test.Fatalf("native: exit %d, stdout %q, stderr %q; want 0 and %q", code, stdout, stderr, probe.stdout)
			}
		})
	}
}

// closedKindsAt loads source as main.ts and asks closedKinds of kind on the interface or type alias it
// declares as name, returning the lowering it asked through and the file's statements, so a pin can name
// a site by the program's own Where.
func closedKindsAt(test *testing.T, source, name string) (*lowering, []*ast.Node, *checker.Type, bool, string) {
	test.Helper()
	loaded, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", source)})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	checked, release := loaded.Checker(context.Background(), loaded.Files()[0])
	test.Cleanup(release)
	lowering := &lowering{program: loaded, checker: checked, result: &ir.Program{}}
	statements := loaded.Files()[0].Statements.Nodes
	for _, statement := range statements {
		if (statement.Kind == ast.KindInterfaceDeclaration || statement.Kind == ast.KindTypeAliasDeclaration) &&
			statement.Name().Text() == name {
			kinds, closed, reason := lowering.closedKinds(
				lowering.checker.GetDeclaredTypeOfSymbol(lowering.checker.GetSymbolOfDeclaration(statement)),
				"kind",
			)
			return lowering, statements, kinds, closed, reason
		}
	}
	test.Fatalf("no interface or type alias %s", name)
	return nil, nil, nil, false, ""
}

// K(S) is exactly the literal kinds of the declared types assignable to S, read through closedKinds:
// LiteralExpression's three leaves, JSDocPropertyLikeTag's two. Mutants: m3 adds kinds to both, and m4
// (closedKinds always closed and empty) empties both.
func TestClosedKindDomains(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name string
		size int
	}{{"Lit", 3}, {"PropLike", 2}} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			lowering, _, kinds, closed, reason := closedKindsAt(test, closedKindTypes, probe.name)
			if !closed {
				test.Fatalf("want %s closed, got open: %s", probe.name, reason)
			}
			if kinds.Flags()&checker.TypeFlagsUnion == 0 || len(kinds.Types()) != probe.size {
				test.Fatalf("want %s's kinds %d, got %s", probe.name, probe.size, lowering.checker.TypeToString(kinds))
			}
		})
	}
}

// A generic factory builds its S at whatever kind it's handed: wrap<T>(kind: T, ...) returns
// `{ kind, text }`, whose type `{ kind: T; text: string }` isn't assignable to Expr while T is a type
// parameter, yet wrap(Kind.Block, ...) typed Expr is an Expr with Block's kind. Its permissive instantiation
// reaches Expr, so Expr stays open and isBlock's narrowing over Block | Expr stays refused, held in a
// container and a field too (Language's k01 and k02 on #x2cjvy9, which lowered at 53c2277e and stopped where
// Node ran on). decodeJson<Expr> builds an Expr whose kind its text holds, and keeps Expr open the same way.
// Each build reaches Node too, so in .a isBlock itself is refused at the predicate, over Node, under
// Adamic.md#narrowing.proven-predicates as amended (#tvw1zkp), before the walk is asked. Mutant m6 (the permissive
// instantiation skipped) closes Node and Expr, and the generic rows lower.
func TestClosedKindGenericAndDecodedBuildsStayOpen(test *testing.T) {
	test.Parallel()
	const types = "import { decodeJson } from 'adamic';\nenum Kind { Block = 1, Text = 2, Call = 3 }\ninterface Node { readonly kind: Kind }\ninterface Block extends Node { readonly kind: Kind.Block; readonly count: number }\ninterface Expr extends Node { readonly text: string }\nfunction isBlock(node: Node): node is Block { return node.kind === Kind.Block; }\nfunction show(body: Block | Expr): string { return isBlock(body) ? String(body.count) : body.text; }\nconst block: Block = { kind: Kind.Block, count: 2 };\nconsole.log(show(block));\n"
	const wrap = "function wrap<T>(kind: T, text: string): { kind: T; text: string } { return { kind, text }; }\n"
	for _, probe := range []struct{ name, source string }{
		{"generic literal", wrap + "const lie: Expr = wrap(Kind.Block, 'xyz');\nconsole.log(show(lie));\n"},
		{"generic in a container", wrap +
			"const held: Expr[] = [];\nheld.push(wrap(Kind.Block, 'xyz'));\nfor (const lie of held) { console.log(show(lie)); }\n"},
		{"generic in a field", wrap +
			"interface Holder { body: Expr }\nconst holder: Holder = { body: wrap(Kind.Text, 'ok') };\nholder.body = wrap(Kind.Block, 'xyz');\nconsole.log(show(holder.body));\n"},
		{
			"decoded",
			"const decoded = decodeJson<Expr>('{\"kind\":1,\"text\":\"xyz\"}');\nif (decoded.outcome === 'Success') console.log(show(decoded.value));\n",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			if _, lowerSourceAsError := lowerSourceAs(test, types+probe.source, ".a"); lowerSourceAsError == nil ||
				!strings.Contains(lowerSourceAsError.Error(), "over Node") ||
				!strings.Contains(lowerSourceAsError.Error(), "(Adamic.md#narrowing.proven-predicates)") {
				test.Fatalf("want isBlock refused over Node under Adamic.md#narrowing.proven-predicates, got "+
					"%v", lowerSourceAsError)
			}
		})
	}
}

// Lower's seven slice-4 roads, each a value built with Block's kind at a layout that isn't Block's and seen
// as Expr (Language's w01 to w07 on #x2cjvy9, J-1f4mec2): an annotated literal type, `as const` on the kind,
// an inline Node & {...}, the literal type on a return and on a parameter, an unannotated literal whose kind
// widens to the open enum, and that literal cast `as Expr`. Every one is a build K(Expr) counts by the type it
// was built at, anonymous ones included, so Expr stays open and isBlock's narrowing over Block | Expr stays
// refused, in .a and .ts alike, as Adamic asked on #x2cjvy9 (Nov 19). In .ts the walk refuses it; in .a
// isBlock itself is refused at the predicate, since the lie is a source of Block's kind in K(Node) that
// doesn't relate to Block (Adamic.md#narrowing.proven-predicates as amended, #tvw1zkp). The control, a real Block and
// Ident, lowers and agrees in .a; in .ts it stops earlier, at R-T80's membership over an open tag domain.
// Mutant m1 (build sites skipped) closes Node and Expr on the declared types alone, and every road lowers.
func TestClosedKindLiteralKindBuildsStayOpen(test *testing.T) {
	test.Parallel()
	const types = "enum Kind { Block, Ident }\ninterface Node { readonly kind: Kind }\n" +
		"interface Block extends Node { readonly kind: Kind.Block; count: number }\n" +
		"interface Expr extends Node { text: string }\ninterface Ident extends Expr { readonly kind: Kind.Ident }\n" +
		"function isBlock(node: Node): node is Block { return node.kind === Kind.Block; }\n" +
		"function measure(body: Block | Expr): string { try { return String(isBlock(body) ? " +
		"body.count.toFixed(1).length : body.text.length); } catch (error) { return 'threw'; } }\n" +
		"const block: Block = { kind: Kind.Block, count: 7 };\nconst ident: Ident = { kind: Kind.Ident, text: 'ab' };\n"
	const annotated = "{ readonly kind: Kind.Block; readonly text: string }"
	for _, probe := range []struct{ name, source string }{
		{"annotated literal", "const odd: " +
			annotated +
			" = { kind: Kind.Block, text: 'xyz' };\nconst lie: Expr = odd;\nconsole.log(measure(ident) + ' ' + measure(lie));\n"},
		{
			"as const kind",
			"const lie: Expr = { kind: Kind.Block as const, text: 'xyz' };\nconsole.log(measure(ident) + ' ' + measure(lie));\n",
		},
		{"inline intersection", "const odd: Node & " +
			annotated +
			" = { kind: Kind.Block, text: 'xyz' };\nconst lie: Expr = odd;\nconsole.log(measure(ident) + ' ' + measure(lie));\n"},
		{"return type", "function make(): " +
			annotated +
			" { return { kind: Kind.Block, text: 'xyz' }; }\nconst lie: Expr = make();\nconsole.log(measure(ident) + ' ' + measure(lie));\n"},
		{"parameter type", "function take(odd: " +
			annotated +
			"): string { const lie: Expr = odd; return measure(lie); }\nconsole.log(measure(ident) + ' ' + take({ kind: Kind.Block, text: 'xyz' }));\n"},
		{
			"widened kind",
			"const odd = { kind: Kind.Block, text: 'xyz' };\nconst lie: Expr = odd;\nconsole.log(measure(ident) + ' ' + measure(lie));\n",
		},
		{
			"widened as",
			"const lie = { kind: Kind.Block, text: 'xyz' } as Expr;\nconsole.log(measure(ident) + ' ' + measure(lie));\n",
		},
	} {
		// annotated literal.ts: the swing lifted its .ts refusal; its .ts side is enumTagSwingRows'
		// "TestClosedKindLiteralKindBuildsStayOpen/annotated_literal.ts".
		// as const kind.ts: the swing lifted its .ts refusal; its .ts side is enumTagSwingRows'
		// "TestClosedKindLiteralKindBuildsStayOpen/as_const_kind.ts".
		// inline intersection.ts: the swing lifted its .ts refusal; its .ts side is enumTagSwingRows'
		// "TestClosedKindLiteralKindBuildsStayOpen/inline_intersection.ts".
		// return type.ts: the swing lifted its .ts refusal; its .ts side is enumTagSwingRows'
		// "TestClosedKindLiteralKindBuildsStayOpen/return_type.ts".
		// parameter type.ts: the swing lifted its .ts refusal; its .ts side is enumTagSwingRows'
		// "TestClosedKindLiteralKindBuildsStayOpen/parameter_type.ts".
		// widened kind.ts: the swing lifted its .ts refusal; its .ts side is enumTagSwingRows'
		// "TestClosedKindLiteralKindBuildsStayOpen/widened_kind.ts".
		// widened as.ts: the swing lifted its .ts refusal; its .ts side is enumTagSwingRows'
		// "TestClosedKindLiteralKindBuildsStayOpen/widened_as.ts".
		test.Run(probe.name+".a", func(test *testing.T) {
			test.Parallel()
			const want = "over Node, whose kind is an open numeric enum: a value of it can carry Kind.Block without " +
				"Block's layout (Adamic.md#narrowing.proven-predicates)"
			if _, lowerSourceAsError := lowerSourceAs(
				test,
				types+probe.source,
				".a",
			); lowerSourceAsError == nil || !strings.Contains(lowerSourceAsError.Error(), want) {
				test.Fatalf("want %q, got %v", want, lowerSourceAsError)
			}
		})
	}
	test.Run("control.a", func(test *testing.T) {
		test.Parallel()
		program := lowersAndAgreesWithNodeAs(test, types+"console.log(measure(block) + ' ' + measure(ident));\n", ".a")
		if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "3 2\n" {
			test.Fatalf("native: exit %d, stdout %q, stderr %q; want 0 and %q", code, stdout, stderr, "3 2\n")
		}
	})
}

// A one-member enum's member is that enum's whole type, so a kind typed One.A names no layout by its value
// alone, and a supertype it would close stays open (Adamic's row on #x2cjvy9, Nov 17, after Language's
// J-pmbsp94). Mutant m7 (closedKindLiterals reading such a member as a literal) closes it.
func TestClosedKindOneMemberEnumStaysOpen(test *testing.T) {
	test.Parallel()
	// Adamic's program, its value built: a Leaf whose kind is One.A. A declared type alone adds no kind, open or
	// not, since nothing is built at it; the build is where a kind meets S.
	const source = "enum One { A }\ninterface Base { readonly kind: One; readonly _baseBrand: undefined; readonly pos: number }\ninterface Leaf extends Base { readonly kind: One.A; readonly leaf: string }\nconst leaf: Leaf = { kind: One.A, _baseBrand: undefined, pos: 0, leaf: 'x' };\n"
	if _, _, _, closed, reason := closedKindsAt(
		test,
		source,
		"Base",
	); closed || !strings.Contains(reason, "an object literal") {
		test.Fatalf("want Base open on the Leaf built with One.A, got closed %v, reason %q", closed, reason)
	}
}

// A Proxy of an Ident answers whatever kind its get trap chooses, so its build keeps Ex open even though its
// type says Ident (Language's should on #x2cjvy9). Today `new Proxy` doesn't lower; this holds the rule when
// it does.
func TestClosedKindProxyIsAnOpenBuild(test *testing.T) {
	test.Parallel()
	if _, _, _, closed, reason := closedKindsAt(
		test,
		closedKindTypes+"const proxied: Ident = new Proxy<Ident>(ident, {});\n",
		"Ex",
	); closed || !strings.Contains(reason, "a new Proxy") {
		test.Fatalf("want Ex open on a new Proxy, got closed %v, reason %q", closed, reason)
	}
}

// A write of kind through any, tsc's clone loop in nodeFactory.ts, leaves S closed: lowering refuses the
// cast to any, so the program never compiles and the write makes no value (closedKindReaches, J-q7nwd21).
// The same write through a mutable Lit, typed, keeps Lit open. Mutant m5 (any reaches every S) opens the first row.
func TestClosedKindWriteThroughAnyReachesNothing(test *testing.T) {
	test.Parallel()
	const clone = "function clone(n: Ex, c: Ex): Ex {\n  for (const key in n) { (c as any)[key] = (n as any)[key]; }\n  return c;\n}\n"
	if lowering, _, kinds, closed, reason := closedKindsAt(
		test,
		closedKindTypes+clone,
		"Lit",
	); !closed || kinds.Flags()&checker.TypeFlagsUnion == 0 || len(kinds.Types()) != 3 {
		test.Fatalf(
			"want Lit closed with its 3 kinds beside a write through any, got closed %v, kinds %s, reason %q",
			closed,
			lowering.checker.TypeToString(kinds),
			reason,
		)
	}
	const typed = "function retag(e: Mutable): void { e.kind = numeric(); }\ntype Mutable = { -readonly [P in keyof Lit]: Lit[P] };\nfunction numeric(): K { return K.Body; }\n"
	if _, _, _, closed, reason := closedKindsAt(
		test,
		closedKindTypes+typed,
		"Lit",
	); closed || !strings.Contains(reason, "a write of kind") {
		test.Fatalf("want Lit open on a typed write of kind, got closed %v, reason %q", closed, reason)
	}
}

// An unbranded supertype Open, with a class or a function that builds a value assignable to it with a
// kind chosen at run time, stays open: Open's value of kind Body would have Open's layout. So isBody's
// narrowing over Body | Open keeps the open-enum refusal. The control has no such build, and lowers.
// Mutants: m1 (build sites skipped) and m2 (open builds ignored) lower the class and function rows; m4
// lowers them too.
func TestClosedKindRunTimeKindStaysOpen(test *testing.T) {
	test.Parallel()
	const open = "interface Open extends Node { readonly n: number }\n" +
		"function isOpenBody(x: Body | Open): x is Body { return x.kind === K.Body; }\n" +
		"function show(x: Body | Open): string { return isOpenBody(x) ? x.b : 'open'; }\n" +
		"function kb(): K { return K.Ident; }\n"
	for _, probe := range []struct{ name, source, stdout string }{
		// class: .a stops earlier at an unproven type predicate; its .ts side is enumTagSwingRows'
		// "TestClosedKindRunTimeKindStaysOpen/class".
		// function: .a stops earlier at an unproven type predicate; its .ts side is enumTagSwingRows'
		// "TestClosedKindRunTimeKindStaysOpen/function".
		{
			"control",
			"const o: Open = { kind: K.Ident, pos: 0, n: 1 };\nconsole.log(show(body));\nconsole.log(show(o));\n",
			"block\nopen\n",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source := closedKindTypes + open + probe.source
			program := lowersAndAgreesWithNodeAs(test, source, ".ts")
			if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != probe.stdout {
				test.Fatalf("native: exit %d, stdout %q, stderr %q; want 0 and %q", code, stdout, stderr, probe.stdout)
			}
		})
	}
	// closedKinds' reason names the class, the first site in the program that leaves Open open. m1, m2 and
	// m4 call Open closed.
	lowering, statements, _, closed, reason := closedKindsAt(
		test,
		closedKindTypes+open+"class N { constructor(readonly kind: K, readonly pos: number, readonly n: number) {} }\n",
		"Open",
	)
	var class *ast.Node
	for _, statement := range statements {
		if statement.Kind == ast.KindClassDeclaration {
			class = statement
		}
	}
	if closed || class == nil || !strings.Contains(reason, lowering.program.Where(class)) {
		test.Fatalf("want Open open with a reason naming the class, got closed %v, reason %q", closed, reason)
	}
}

// TestClosedKindHoldingTheComparedKindRefuses/anonymous literal: .a stops earlier at a type predicate whose return is
// not proven; its .ts side is enumTagSwingRows' "TestClosedKindHoldingTheComparedKindRefuses/anonymous_literal".
// TestClosedKindHoldingTheComparedKindRefuses/twin layout: .a stops earlier at a type predicate whose return is not
// proven; its .ts side is enumTagSwingRows' "TestClosedKindHoldingTheComparedKindRefuses/twin_layout".

// tsc's LateBoundDeclaration, as the brief writes it: DynamicNamedDeclaration, whose kind is the open
// enum, intersected with a LateBoundName name. The rule closes it with K(LateBound) empty, and that's
// right. The rule asks what's assignable to S, never what S is assignable to: LateBound is assignable to
// its base DynamicNamed, but no declared type with a literal kind is assignable to LateBound, since every
// declaration's name, PropDecl's here, is wider than LateName, and the base's is too. Nor does the program
// build one. So every LateBound value tsc holds came through a hatch, isLateBound or hasLateBindableName
// (checker.ts:13809), and is a checked view by half 2. The narrowing by isBinaryExpression drops it on the
// true side, as lateBindMember's `isBinaryExpression(decl) ? decl.left : decl.name` does. Mutant: m3 puts
// Bin, a declared literal kind not assignable to LateBound, in K(LateBound), and the row refuses.
func TestClosedKindLateBoundDeclaration(test *testing.T) {
	test.Parallel()
	const lateBound = `interface Decl extends Node { readonly _declarationBrand: undefined }
interface Computed extends Node { readonly kind: K.Computed; readonly expression: Ident | NumLit }
interface LateName extends Computed { readonly expression: Ident }
interface Named extends Decl { readonly name?: Ident | Computed }
interface DynamicNamed extends Named { readonly name: Computed }
type LateBound = DynamicNamed & { readonly name: LateName };
interface PropDecl extends Named { readonly kind: K.Prop; readonly name: Ident | Computed }
interface Bin extends Node { readonly kind: K.Bin; readonly left: string }
function isBin(n: Node): n is Bin { return n.kind === K.Bin; }
function show(d: LateBound | Bin): string { return isBin(d) ? d.left : 'declaration'; }
const bin: Bin = { kind: K.Bin, pos: 6, left: 'x' };
console.log(show(bin));
`
	lowering, _, kinds, closed, reason := closedKindsAt(test, closedKindTypes+lateBound, "LateBound")
	if !closed {
		test.Fatalf("want LateBound closed, got open: %s", reason)
	}
	if kinds.Flags()&checker.TypeFlagsNever == 0 {
		test.Fatalf("want LateBound's kinds never, got %s", lowering.checker.TypeToString(kinds))
	}
	program := lowersAndAgreesWithNodeAs(test, closedKindTypes+lateBound, ".ts")
	if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != "x\n" {
		test.Fatalf("native: exit %d, stdout %q, stderr %q; want 0 and %q", code, stdout, stderr, "x\n")
	}
}

// The ConciseBody rows in .a, each lowering and agreeing as in .ts. The comparison is the walk's alone. The
// predicate is proven at its body: Body | Ex is closed by construction, since K(Ex) holds Ident alone and
// Body's own kind is a literal, so the tag test proves Body's layout there (Adamic.md#narrowing.proven-predicates as
// amended, #tvw1zkp). It was refused before :142 was amended, when the body prover kept R-T80's hazard in .a too.
// TestClosedKindLiteralKindBuildsStayOpen holds the open side: a lie built with Body's kind keeps it refused.
func TestClosedKindDotA(test *testing.T) {
	test.Parallel()
	for _, probe := range closedKindConciseBody {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source := closedKindTypes + probe.source
			program := lowersAndAgreesWithNodeAs(test, source, ".a")
			if code, stdout, stderr := brandedNative(test, program); code != 0 || stdout != probe.stdout {
				test.Fatalf("native: exit %d, stdout %q, stderr %q; want 0 and %q", code, stdout, stderr, probe.stdout)
			}
		})
	}
}

// Half 2 of the premise, for Language to extend: a value built at an open-kind class Raw, which Ex's brand
// keeps from being assignable to Ex, so K(Ex) stays closed, is carried into Body | Ex by a .ts predicate
// hatch with kind Body, stored in a field or an array, and read back as Body after isBody. It's a checked
// view all the way (Adamic.md#casts.untagged-interface-view), so sanitized native and the JavaScript backend stop at
// the read with exit 70, where Node prints undefined. Its shape is the hinge probe's either road (bc8433ad). In .a the
// hatch itself is refused unproven.
func TestClosedKindHatchStaysChecked(test *testing.T) {
	test.Parallel()
	const hatch = closedKindIsBody + `class Raw { constructor(readonly kind: K, readonly pos: number) {} }
function kb(): K { return K.Body; }
function isEx(n: Raw): n is Ex { return n.pos >= 0; }
const raw = new Raw(kb(), 1);
const v: Body | Ex = isEx(raw) ? raw : body;
`
	for _, probe := range []struct{ name, source string }{
		{
			"field",
			"interface Holder { readonly v: Body | Ex }\nfunction showHeld(h: Holder): string { return isBody(h.v) ? h.v.b : 'other'; }\nconst held: Holder = { v };\nconsole.log(showHeld(held));\n",
		},
		{
			"array",
			"function showAll(all: readonly (Body | Ex)[]): void { for (const n of all) { console.log(isBody(n) ? n.b : 'other'); } }\nshowAll([v]);\n",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source := closedKindTypes + hatch + probe.source
			if observed := runAgreementNode(
				test,
				writeAgreementSource(test, "main.ts", source),
			); observed.code != 0 || string(observed.stdout) != "undefined\n" {
				test.Fatalf("Node: exit %d, stdout %q; want the lie read as undefined", observed.code, observed.stdout)
			}
			program, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
			if lowerSourceAsError != nil {
				test.Fatalf("want it lowered, got %v", lowerSourceAsError)
			}
			brandedStopsProgram(test, program, "adamic: panic: ")
			if _, lowerSourceAsError := lowerSourceAs(test, source, ".a"); lowerSourceAsError == nil {
				test.Fatal("want the .a hatch refused unproven")
			}
		})
	}
}
