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
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
)

// Road B's pins (#y533kt6): the visitNodes miniature's calls are served by their reads, so the program-wide
// conditions 1 and 8 no longer stop them, and every read that uses an element as Identifier checks its kind
// where it hands it out. Condition 2 holds a test that lies outright to its own check
// (TestVisitNodesCertificateLyingTestStopsAtItsCheck), so the lie a read must catch is an element that stops
// being an Identifier after its check: here the first element is held as Settable too, a writable view of its
// kind, and written after visitNodes returns.

// visitNodesReadsSetup is the honest call over a pair whose first element is also held writable, read once.
const visitNodesReadsSetup = `interface Settable {
    kind: number;
    flags: number;
    text: string;
}
const settable: Settable = { kind: 80, flags: 0, text: "a" };
const first: Node = settable;
const pair = createNodeArray([first, ident("b")]);
const checked = visitNodes(pair, same, isIdentifier);
console.log(texts(checked));
`

// visitNodesReadsProgram is the miniature, the setup, then tail.
func visitNodesReadsProgram(tail string) string {
	return visitNodesProgram(visitNodesImplementation, visitNodesReadsSetup+tail)
}

// visitNodesReadStops fails t unless source exits 0 on Node printing before and more, and exits 70 on the
// JavaScript backend and natively alike, printing before and nothing past it, at an element read's check.
func visitNodesReadStops(test *testing.T, source, before string) {
	test.Helper()
	path := writeAgreementSource(test, "main.ts", source)
	node := runAgreementNode(test, path)
	if node.code != 0 || !strings.HasPrefix(string(node.stdout), before) || string(node.stdout) == before {
		test.Fatalf(
			"source Node: exit %d stdout %q; want exit 0, %q and the lie read after it",
			node.code,
			node.stdout,
			before,
		)
	}
	program := lowerAgreementEntry(test, path)
	generated := filepath.Join(test.TempDir(), "generated.mjs")
	if writeError := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	backend := runAgreementNode(test, generated)
	if backend.code != 70 ||
		string(backend.stdout) != before ||
		!strings.Contains(string(backend.stderr), "element read failed: ") {
		test.Fatalf(
			"JavaScript backend: exit %d stdout %q stderr %q; want exit 70 at an element read's check, after %q",
			backend.code,
			backend.stdout,
			backend.stderr,
			before,
		)
	}
	code, out, errs := brandedNative(test, program)
	if code != 70 || out != before || errs != string(backend.stderr) {
		test.Fatalf(
			"native: exit %d stdout %q stderr %q; want exit 70, %q and the JavaScript backend's %q",
			code,
			out,
			errs,
			before,
			backend.stderr,
		)
	}
}

// P1, P1b and P2: the kind written after the check is caught at every road that hands an element out, before
// the read's field is used. Mutants: ReadHook, the keyed check dropped from viewArrayElementCheck, and every
// row reads raw; VisitHandout, forEach's and the other visits' check dropped, and their rows read raw;
// ForOfHandout, the for-of's check dropped, and its row reads raw.
func TestVisitNodesReadsCheckEveryHandout(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, read string }{
		{"index", "console.log(checked[0]!.text);\n"},
		{"at", "console.log(checked.at(0)!.text);\n"},
		{"for-of", "for (const node of checked) {\n    console.log(node.text);\n}\n"},
		{"forEach", "checked.forEach((node) => console.log(node.text));\n"},
		{"map", "console.log(checked.map((node) => node.text).join(\",\"));\n"},
		{"filter", "console.log(String(checked.filter((node) => node.text === \"a\").length));\n"},
		{"find", "console.log(String(checked.find((node) => node.text === \"b\") !== undefined));\n"},
		{"findIndex", "console.log(String(checked.findIndex((node) => node.text === \"b\")));\n"},
		{"some", "console.log(String(checked.some((node) => node.text === \"b\")));\n"},
		{"every", "console.log(String(checked.every((node) => node.text.length > 0)));\n"},
		{"reduce", "console.log(checked.reduce((joined, node) => joined + node.text, \"\"));\n"},
		{"values in a for-of", "for (const node of checked.values()) {\n    console.log(node.text);\n}\n"},
		{
			"entries in a for-of",
			"for (const [index, node] of checked.entries()) {\n    console.log(String(index) + node.text);\n}\n",
		},
		// main lowers an object pattern in a for-of over a plain array since 2485b9df (#rm22wzv): the element is held
		// in one local through the loop's own check, then destructured, so the pattern reads a checked element.
		{"a for-of destructuring an object", "for (const { text } of checked) {\n    console.log(text);\n}\n"},
		{"forEach destructuring its parameter", "checked.forEach(({ text }) => console.log(text));\n"},
		{"map destructuring its parameter", "console.log(checked.map(({ text }) => text).join(\",\"));\n"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			visitNodesReadStops(test, visitNodesReadsProgram("settable.kind = 100;\n"+row.read), "a;b;\n")
		})
	}
}

// P10, Language's must: firstOf<T> over the result checks what it hands back. A generic function is lowered
// per instance (instantiateFunctionSignature), and overloadGuardedElementCheck reads the receiver's type
// under the instance's mapper (concrete), so the read inside firstOf is at Identifier, keyed by its relation
// to the claim, and the key's type parameter clause is never asked here (probe J-rs8wcgq, every generic and
// class reader alike). That clause is held by TestVisitNodesReadsKeyATypeParameter.
func TestVisitNodesReadsCheckAGenericReader(test *testing.T) {
	test.Parallel()
	visitNodesReadStops(test, visitNodesReadsProgram(`function firstOf<T>(nodes: readonly T[]): T {
    return nodes[0]!;
}
settable.kind = 100;
console.log(firstOf(checked).text);
`), "a;b;\n")
}

// P10's clause, Language's must as the key keeps it: a read at a type that still holds a type parameter is
// keyed whatever it relates to. No lowered read reaches the key so (TestVisitNodesReadsCheckAGenericReader),
// so the clause is asked here directly, of firstOf's own T on a lowering with no instance mapper, where T
// relates to Identifier neither way and only the clause keys it. Mutant: GenericClause, the clause dropped.
func TestVisitNodesReadsKeyATypeParameter(test *testing.T) {
	test.Parallel()
	program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", visitNodesReadsProgram(
		"function firstOf<T>(nodes: readonly T[]): T {\n    return nodes[0]!;\n}\nconsole.log(firstOf(checked).text);\n",
	))})
	if loadError != nil {
		test.Fatalf("Load: %v", loadError)
	}
	checked, release := program.Checker(context.Background(), program.Files()[0])
	test.Cleanup(release)
	var parameter *ast.Node
	var find ast.Visitor
	find = func(node *ast.Node) bool {
		if node.Kind == ast.KindTypeParameter &&
			node.Parent.Kind == ast.KindFunctionDeclaration &&
			node.Parent.Name().Text() == "firstOf" {
			parameter = node
		}
		return parameter != nil || node.ForEachChild(find)
	}
	program.Files()[0].AsNode().ForEachChild(find)
	if parameter == nil {
		test.Fatal("no type parameter on firstOf")
	}
	lowering := &lowering{program: program, checker: checked, result: &ir.Program{}}
	if claims := len(lowering.overloadGuardedReadKeyOf().claims); claims != 1 {
		test.Fatalf("want the key to hold the one call's claim, got %d", claims)
	}
	if !lowering.overloadGuardedKeyed(checked.GetTypeAtLocation(parameter.Name())) {
		test.Fatal("want firstOf's own T keyed by the key's type parameter clause, got it unkeyed")
	}
}

// P3, Language's must 1: the reads never call test, so a test that counts its calls counts what Node does,
// one call per element per check, however many reads follow.
func TestVisitNodesReadsNeverCallTheTest(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNodeAs(test, visitNodesProgram(visitNodesImplementation, `let seen = 0;
function isIdentifierCounting(node: Node): node is Identifier {
    seen++;
    return node.kind === 80;
}
const counted = visitNodes(list, same, isIdentifierCounting);
let read = "";
for (const node of counted) {
    read += node.text;
}
counted.forEach((node) => {
    read += node.text;
});
read += counted.map((node) => node.text).join("");
read += String(counted.filter((node) => node.text === "a").length);
read += String(counted.some((node) => node.text === "b")) + String(counted.every((node) => node.text !== ""));
read += counted.reduce((joined, node) => joined + node.text, "");
read += counted[0]!.text + counted.at(1)!.text;
console.log(read + " " + String(seen));
`), ".ts")
	visitNodesNatives(test, program, "ababab1truetrueabab 4\n")
}

// P4, condition 1's program: a writable view of a NodeArray elsewhere, construction (iv-a) kept raw, no longer
// stops the calls, which lower and agree with Node.
func TestVisitNodesReadsLowerBesideAWritableView(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNodeAs(test, visitNodesProgram(
		visitNodesImplementation,
		"const raw = [ident(\"c\")] as MutableNodeArray<Node>;\nconsole.log(String(raw.length));\n"+visitNodesCalls,
	), ".ts")
	visitNodesNatives(test, program, "1\n"+visitNodesPrinted)
}

// P5, condition 8's program: the claim's kind writable through a view the program holds, honest here, no
// longer stops the call, which lowers and agrees with Node.
func TestVisitNodesReadsLowerBesideAWritableKind(test *testing.T) {
	test.Parallel()
	program := lowersAndAgreesWithNodeAs(test, visitNodesReadsProgram(""), ".ts")
	visitNodesNatives(test, program, "a;b;\n")
}

// P9: a served call inside a generic, whose claim's TOut is a type parameter, which the read key holds as a
// claim over Node, so the call is served and its reads checked. Mutant: KeyMiss, the key keeping no such
// claim, and the call stops in the missed key's words.
func TestVisitNodesReadsServeAGenericCall(test *testing.T) {
	test.Parallel()
	program, lowerSourceAsError := lowerSourceAs(test, visitNodesProgram(
		visitNodesImplementation,
		`function visitAll<T extends Node>(nodes: NodeArray<Node>, test: (node: Node) => node is T): NodeArray<T> {
    return visitNodes(nodes, same, test);
}
console.log(texts(visitAll(list, isIdentifier)));
`,
	), ".ts")
	if lowerSourceAsError != nil {
		test.Fatalf("want the generic call served by its reads, got %v", lowerSourceAsError)
	}
	visitNodesNatives(test, program, "a;b;\n")
}

// P8: the roads that hand a keyed element to program code with no read of their own stop, here on filter's
// copy, an Identifier[]: a NodeArray itself is no iterable stage 0 spreads or builds a Set from yet ("iterating
// a value"). Mutant: Escape, overloadGuardedEscape answering nothing, and each row lowers.
func TestVisitNodesReadsEscapesStop(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, tail, words string }{
		{
			"a comparator",
			"copy.sort((left, right) => left.text.length - right.text.length);\nconsole.log(String(copy.length));\n",
			overloadGuardedReadWords + "handed out through a comparator (not checked yet)",
		},
		{
			"the Set constructor",
			"const set = new Set(copy);\nfor (const node of set) {\n    console.log(node.text);\n}\n",
			overloadGuardedReadWords + "handed out through the Set constructor (not checked yet)",
		},
		{
			"flatMap",
			"console.log(copy.flatMap((node) => [node.text]).join(\",\"));\n",
			overloadGuardedReadWords + "handed out through flatMap (not checked yet)",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			visitNodesStops(
				test,
				visitNodesReadsProgram("const copy = checked.filter((node) => node.text !== \"\");\n"+row.tail),
				row.words,
			)
		})
	}
}

// P8, the rest of Language's must 2: the roads that would hand a keyed element out with no check of their
// own, and that stop on main before road B is asked, each in its own words (probe J-q8cjc1j). The day one
// lowers, it takes a check or an overloadGuardedEscape.
func TestVisitNodesReadsUncheckedRoadsStop(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, tail, words string }{
		{
			"reduceRight",
			"console.log(copy.reduceRight((joined, node) => joined + node.text, \"\"));\n",
			"inherited library member reduceRight read as an own field",
		},
		{
			"entries taken as a value",
			"const iterator = copy.entries();\nfor (const [index, node] of iterator) {\n    console.log(String(index) + node.text);\n}\n",
			"inherited library member entries read as an own field",
		},
		{
			"values taken as a value",
			"const iterator = copy.values();\nfor (const node of iterator) {\n    console.log(node.text);\n}\n",
			"inherited library member values read as an own field",
		},
		{
			"Array.from with a mapper",
			"console.log(Array.from(copy, (node) => node.text).join(\",\"));\n",
			"Array.from of anything but { length }",
		},
		{
			"destructuring",
			"const [head] = copy;\nconsole.log(head!.text);\n",
			"destructuring anything but a tuple into [names]",
		},
		{
			"destructuring the NodeArray",
			"const [head] = checked;\nconsole.log(head!.text);\n",
			"destructuring anything but a tuple into [names]",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			visitNodesStops(test, visitNodesReadsProgram(
				"const copy = checked.filter((node) => node.text !== \"\");\nsettable.kind = 100;\n"+row.tail,
			), row.words)
		})
	}
}

// An index read through a union of arrays holding different element types, in a program with a served call.
// When none of the element types is keyed, as in core.ts's flatten at string (J-7pmm509, 9 units), the read is no
// keyed read and lowers, agreeing with Node; when one is, it stops, since one check can't hold two element
// types. Mutants: MixedUnkeyed, every such union stopping again, and the unkeyed row stops; MixedKeyed, the
// keyed member passed over, and the keyed row lowers.
func TestVisitNodesReadsMixedUnion(test *testing.T) {
	test.Parallel()
	test.Run("no keyed element", func(test *testing.T) {
		test.Parallel()
		program := lowersAndAgreesWithNodeAs(test, visitNodesProgram(
			visitNodesImplementation,
			`function countPresent(values: string[][] | readonly (string | readonly string[] | undefined)[]): number {
    let count = 0;
    for (let index = 0; index < values.length; index++) {
        const value = values[index];
        if (value !== undefined) {
            count++;
        }
    }
    return count;
}
console.log(texts(visitNodes(list, same, isIdentifier)));
console.log(String(countPresent([["a"], ["b", "c"]])) + String(countPresent(["a", undefined, ["b"]])));
`,
		), ".ts")
		visitNodesNatives(test, program, "a;b;\n22\n")
	})
	test.Run("a keyed element", func(test *testing.T) {
		test.Parallel()
		visitNodesStops(
			test,
			visitNodesReadsProgram(`function sumKinds(values: readonly Identifier[] | readonly Keyword[]): number {
    let count = 0;
    for (let index = 0; index < values.length; index++) {
        count += values[index]!.kind;
    }
    return count;
}
console.log(String(sumKinds(checked)));
`),
			overloadGuardedReadWords+"through a union of arrays holding different elements",
		)
	})
}

// visitNodesReadsWholeTail reads checked at Identifier | Tagged, a union whose Tagged member has no kind, so its
// contract isn't membership-only and the read is checked by the whole contract, as makeArrayAssignmentPattern's
// read in core.ts's map is (Adamic's ruling, J-d8nzhjd).
const visitNodesReadsWholeTail = `interface Tagged {
    readonly tag: string;
}
const tagged: readonly (Identifier | Tagged)[] = checked;
let present = 0;
for (let index = 0; index < tagged.length; index++) {
    const value = tagged[index];
    if (value !== undefined) {
        present++;
    }
}
console.log(String(present));
`

// A keyed read whose contract isn't membership-only is checked by its whole V3 contract: honest, it lowers
// and agrees with Node; with the first element's kind written after the check, so it's neither an Identifier
// nor a Tagged, it exits 70 at the read on both backends. Mutant: WholeContract, such a read stopping as
// before the ruling, and the honest row stops.
func TestVisitNodesReadsCheckAWholeContract(test *testing.T) {
	test.Parallel()
	test.Run("honest", func(test *testing.T) {
		test.Parallel()
		program := lowersAndAgreesWithNodeAs(test, visitNodesReadsProgram(visitNodesReadsWholeTail), ".ts")
		visitNodesNatives(test, program, "a;b;\n2\n")
	})
	test.Run("a lie", func(test *testing.T) {
		test.Parallel()
		visitNodesReadStops(test, visitNodesReadsProgram("settable.kind = 100;\n"+visitNodesReadsWholeTail), "a;b;\n")
	})
}

// Adamic's getter condition: a whole-contract read stays NotYet when its contract could run a getter. An
// interface declaring text as a getter is caught at the read, by the types the contract was built for. An
// object literal defining a getter named like a field the contract reads is caught once lowering is done, by
// the accessor's name; its getter is label, a field no other checked contract here reads, since V3's
// reach-judged refusal of a getter in a checked field contract (an Identifier view's text) would stop it
// first: named text, the getter stops at that rule, refuseReachedContractGetters (class_accessors.go:286 at main
// 8ba0d981), word for word, which is sound, a NotYet that never runs it. A class instance, whose prototype
// holds the getter, has no checked union member contract on main,
// so its read stops there. Mutants: GetterDeclared, the declared accessor passed over, and the interface
// row lowers; GetterNamed, the name passed over, and the literal row lowers.
func TestVisitNodesReadsWholeContractGetterStops(test *testing.T) {
	test.Parallel()
	read := "const shownFirst = shown[0];\nconsole.log(String(shownFirst !== undefined));\n"
	for _, row := range []struct{ name, tail, words string }{
		{
			"an interface getter",
			"interface Shown {\n    get text(): string;\n}\nconst shown: readonly (Identifier | Shown)[] = checked;\n" +
				read,
			overloadGuardedReadWords + "at Identifier | Shown, whose full contract reads an accessor, Shown.text",
		},
		{
			"an object literal getter",
			"interface Plain {\n    readonly label: string;\n}\nconst plain = {\n    get label(): string {\n" +
				"        return \"g\";\n    },\n};\nconsole.log(plain.label);\n" +
				"const shown: readonly (Identifier | Plain)[] = checked;\n" +
				read,
			overloadGuardedReadWords +
				"at Identifier | Plain, whose full contract reads label, a name an accessor in the program holds",
		},
		{
			"an object literal getter V3 refuses first",
			"interface Plain {\n    readonly text: string;\n}\nconst plain = {\n    get text(): string {\n" +
				"        return \"g\";\n    },\n};\nconsole.log(plain.text);\n" +
				"const shown: readonly (Identifier | Plain)[] = checked;\n" +
				read,
			"a getter in a checked field contract",
		},
		{
			"a class getter",
			"class Labelled {\n    get text(): string {\n        return \"g\";\n    }\n}\n" +
				"console.log(new Labelled().text);\nconst shown: readonly (Identifier | Labelled)[] = checked;\n" +
				read,
			"an unavailable checked union member contract for Labelled",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			visitNodesStops(test, visitNodesProgram(
				visitNodesImplementation,
				"const checked = visitNodes(list, same, isIdentifier);\n"+row.tail,
			), row.words)
		})
	}
}

// visitNodesReadsEitherTail reads checked at Either, (Identifier | Literal) & (Identifier | Literal | Keyword),
// which tsc distributes into a union holding Identifier & Literal, Identifier & Keyword and Literal & Keyword,
// intersections whose kinds conflict, so tsc reduces them to never, as destructuring.ts's element unions hold
// such members at core.ts's map (J-1ek3tf4).
const visitNodesReadsEitherTail = `interface Literal extends Node {
    readonly kind: 9;
    readonly text: string;
}
type Either = (Identifier | Literal) & (Identifier | Literal | Keyword);
const either: readonly Either[] = checked;
console.log(String(either.length) + either[0]!.text);
`

// A keyed union read holding members tsc reduced to never drops them before its contract is judged, so the
// rest, kind memberships, check the read: honest, it lowers and agrees with Node; with the kind lie, it exits
// 70 on both backends. Mutant: NeverMember, the members kept, and the honest row stops at their field-less
// contracts.
func TestVisitNodesReadsDropNeverMembers(test *testing.T) {
	test.Parallel()
	test.Run("honest", func(test *testing.T) {
		test.Parallel()
		program := lowersAndAgreesWithNodeAs(test, visitNodesReadsProgram(visitNodesReadsEitherTail), ".ts")
		visitNodesNatives(test, program, "a;b;\n2a\n")
	})
	test.Run("a lie", func(test *testing.T) {
		test.Parallel()
		visitNodesReadStops(test, visitNodesReadsProgram("settable.kind = 100;\n"+visitNodesReadsEitherTail), "a;b;\n")
	})
}

// A whole-contract read whose contract holds a union member with no field, here Blank, an empty interface arm
// of Boxed's box, stops: V3 matches such a member as any object, so the union would pass whatever it's
// handed. Mutant: FieldlessMatch, the member taken as a match, and the read lowers.
func TestVisitNodesReadsFieldlessMemberStops(test *testing.T) {
	test.Parallel()
	visitNodesStops(test, visitNodesReadsProgram(`interface Blank {}
interface Marked {
    readonly mark: number;
}
interface Boxed {
    readonly box: Marked | Blank;
}
const boxed: readonly (Identifier | Boxed)[] = checked;
const boxedFirst = boxed[0];
console.log(String(boxedFirst !== undefined));
`), overloadGuardedReadWords+"at Boxed | Identifier, whose full contract holds Blank, an object with no field, which "+
		"any object would match")
}

// A union member that's an intersection tsc doesn't reduce to never, Identifier & Tagged, is inhabited and kept,
// so the read under the kind lie either stops at lowering or exits 70 at its check, never reading the lie.
func TestVisitNodesReadsKeepAnInhabitedIntersection(test *testing.T) {
	test.Parallel()
	source := visitNodesReadsProgram(`settable.kind = 100;
interface Tagged {
    readonly tag: string;
}
const tagged: readonly (Identifier | (Identifier & Tagged))[] = checked;
console.log(String(tagged.length) + tagged[0]!.text);
`)
	if _, lowerSourceAsError := lowerSourceAs(test, source, ".ts"); lowerSourceAsError != nil {
		var notYet *NotYet
		var refused *Refused
		if !errors.As(lowerSourceAsError, &notYet) && !errors.As(lowerSourceAsError, &refused) {
			test.Fatalf("want a stop or a checked read, got %v", lowerSourceAsError)
		}
		return
	}
	visitNodesReadStops(test, source, "a;b;\n")
}

// P6: a claim the certificate can't name as a membership, an intersection, stops at its call in its own words,
// never served by reads that couldn't check it. Mutant: Named, the naming answered yes, and the call stops
// later in other words.
func TestVisitNodesReadsUnnamedClaimStops(test *testing.T) {
	test.Parallel()
	visitNodesStops(test, visitNodesProgram(visitNodesImplementation, `interface Tagged {
    readonly tag: string;
}
function isTaggedIdentifier(node: Node): node is Identifier & Tagged {
    return node.kind === 80;
}
const tagged = visitNodes(list, same, isTaggedIdentifier);
console.log(String(tagged.length));
`), overloadGuardedArrayWords+"whose test's claim Identifier & Tagged reads fields the certificate can't name")
}
