package lower

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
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
func visitNodesReadStops(t *testing.T, source, before string) {
	t.Helper()
	path := writeAgreementSource(t, "main.ts", source)
	node := runAgreementNode(t, path)
	if node.code != 0 || !strings.HasPrefix(string(node.stdout), before) || string(node.stdout) == before {
		t.Fatalf("source Node: exit %d stdout %q; want exit 0, %q and the lie read after it", node.code, node.stdout, before)
	}
	program := lowerAgreementEntry(t, path)
	generated := filepath.Join(t.TempDir(), "generated.mjs")
	if err := os.WriteFile(generated, []byte(javascript.JavaScript(program)), 0o644); err != nil {
		t.Fatal(err)
	}
	backend := runAgreementNode(t, generated)
	if backend.code != 70 || string(backend.stdout) != before || !strings.Contains(string(backend.stderr), "element read failed: ") {
		t.Fatalf("JavaScript backend: exit %d stdout %q stderr %q; want exit 70 at an element read's check, after %q", backend.code, backend.stdout, backend.stderr, before)
	}
	code, out, errs := brandedNative(t, program)
	if code != 70 || out != before || errs != string(backend.stderr) {
		t.Fatalf("native: exit %d stdout %q stderr %q; want exit 70, %q and the JavaScript backend's %q", code, out, errs, before, backend.stderr)
	}
}

// P1, P1b and P2: the kind written after the check is caught at every road that hands an element out, before
// the read's field is used. Mutants: ReadHook, the keyed check dropped from viewArrayElementCheck, and every
// row reads raw; VisitHandout, forEach's and the other visits' check dropped, and their rows read raw;
// ForOfHandout, the for-of's check dropped, and its row reads raw.
func TestVisitNodesReadsCheckEveryHandout(t *testing.T) {
	t.Parallel()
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
		{"entries in a for-of", "for (const [index, node] of checked.entries()) {\n    console.log(String(index) + node.text);\n}\n"},
		// main lowers an object pattern in a for-of over a plain array since 2485b9df (#rm22wzv): the element is held
		// in one local through the loop's own check, then destructured, so the pattern reads a checked element.
		{"a for-of destructuring an object", "for (const { text } of checked) {\n    console.log(text);\n}\n"},
		{"forEach destructuring its parameter", "checked.forEach(({ text }) => console.log(text));\n"},
		{"map destructuring its parameter", "console.log(checked.map(({ text }) => text).join(\",\"));\n"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			visitNodesReadStops(t, visitNodesReadsProgram("settable.kind = 100;\n"+row.read), "a;b;\n")
		})
	}
}

// P10, Language's must: firstOf<T> over the result checks what it hands back. A generic function is lowered
// per instance (instantiateFunctionSignature), and overloadGuardedElementCheck reads the receiver's type
// under the instance's mapper (concrete), so the read inside firstOf is at Identifier, keyed by its relation
// to the claim, and the key's type parameter clause is never asked here (probe J-rs8wcgq, every generic and
// class reader alike). That clause is held by TestVisitNodesReadsKeyATypeParameter.
func TestVisitNodesReadsCheckAGenericReader(t *testing.T) {
	t.Parallel()
	visitNodesReadStops(t, visitNodesReadsProgram(`function firstOf<T>(nodes: readonly T[]): T {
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
func TestVisitNodesReadsKeyATypeParameter(t *testing.T) {
	t.Parallel()
	program, err := load.Load([]string{writeAgreementSource(t, "main.ts", visitNodesReadsProgram("function firstOf<T>(nodes: readonly T[]): T {\n    return nodes[0]!;\n}\nconsole.log(firstOf(checked).text);\n"))})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	checked, release := program.Checker(context.Background(), program.Files()[0])
	t.Cleanup(release)
	var parameter *ast.Node
	var find ast.Visitor
	find = func(node *ast.Node) bool {
		if node.Kind == ast.KindTypeParameter && node.Parent.Kind == ast.KindFunctionDeclaration && node.Parent.Name().Text() == "firstOf" {
			parameter = node
		}
		return parameter != nil || node.ForEachChild(find)
	}
	program.Files()[0].AsNode().ForEachChild(find)
	if parameter == nil {
		t.Fatal("no type parameter on firstOf")
	}
	l := &lowering{program: program, checker: checked, result: &ir.Program{}}
	if claims := len(l.overloadGuardedReadKeyOf().claims); claims != 1 {
		t.Fatalf("want the key to hold the one call's claim, got %d", claims)
	}
	if !l.overloadGuardedKeyed(checked.GetTypeAtLocation(parameter.Name())) {
		t.Fatal("want firstOf's own T keyed by the key's type parameter clause, got it unkeyed")
	}
}

// P3, Language's must 1: the reads never call test, so a test that counts its calls counts what Node does,
// one call per element per check, however many reads follow.
func TestVisitNodesReadsNeverCallTheTest(t *testing.T) {
	t.Parallel()
	program := lowersAndAgreesWithNodeAs(t, visitNodesProgram(visitNodesImplementation, `let seen = 0;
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
	visitNodesNatives(t, program, "ababab1truetrueabab 4\n")
}

// P4, condition 1's program: a writable view of a NodeArray elsewhere, construction (iv-a) kept raw, no longer
// stops the calls, which lower and agree with Node.
func TestVisitNodesReadsLowerBesideAWritableView(t *testing.T) {
	t.Parallel()
	program := lowersAndAgreesWithNodeAs(t, visitNodesProgram(visitNodesImplementation, "const raw = [ident(\"c\")] as MutableNodeArray<Node>;\nconsole.log(String(raw.length));\n"+visitNodesCalls), ".ts")
	visitNodesNatives(t, program, "1\n"+visitNodesPrinted)
}

// P5, condition 8's program: the claim's kind writable through a view the program holds, honest here, no
// longer stops the call, which lowers and agrees with Node.
func TestVisitNodesReadsLowerBesideAWritableKind(t *testing.T) {
	t.Parallel()
	program := lowersAndAgreesWithNodeAs(t, visitNodesReadsProgram(""), ".ts")
	visitNodesNatives(t, program, "a;b;\n")
}

// P9: a served call inside a generic, whose claim's TOut is a type parameter, which the read key holds as a
// claim over Node, so the call is served and its reads checked. Mutant: KeyMiss, the key keeping no such
// claim, and the call stops in the missed key's words.
func TestVisitNodesReadsServeAGenericCall(t *testing.T) {
	t.Parallel()
	program, err := lowerSourceAs(t, visitNodesProgram(visitNodesImplementation, `function visitAll<T extends Node>(nodes: NodeArray<Node>, test: (node: Node) => node is T): NodeArray<T> {
    return visitNodes(nodes, same, test);
}
console.log(texts(visitAll(list, isIdentifier)));
`), ".ts")
	if err != nil {
		t.Fatalf("want the generic call served by its reads, got %v", err)
	}
	visitNodesNatives(t, program, "a;b;\n")
}

// P8: the roads that hand a keyed element to program code with no read of their own stop, here on filter's
// copy, an Identifier[]: a NodeArray itself is no iterable stage 0 spreads or builds a Set from yet ("iterating
// a value"). Mutant: Escape, overloadGuardedEscape answering nothing, and each row lowers.
func TestVisitNodesReadsEscapesStop(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ name, tail, words string }{
		{"a comparator", "copy.sort((left, right) => left.text.length - right.text.length);\nconsole.log(String(copy.length));\n", overloadGuardedReadWords + "handed out through a comparator (not checked yet)"},
		{"the Set constructor", "const set = new Set(copy);\nfor (const node of set) {\n    console.log(node.text);\n}\n", overloadGuardedReadWords + "handed out through the Set constructor (not checked yet)"},
		{"flatMap", "console.log(copy.flatMap((node) => [node.text]).join(\",\"));\n", overloadGuardedReadWords + "handed out through flatMap (not checked yet)"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			visitNodesStops(t, visitNodesReadsProgram("const copy = checked.filter((node) => node.text !== \"\");\n"+row.tail), row.words)
		})
	}
}

// P8, the rest of Language's must 2: the roads that would hand a keyed element out with no check of their
// own, and that stop on main before road B is asked, each in its own words (probe J-q8cjc1j). The day one
// lowers, it takes a check or an overloadGuardedEscape.
func TestVisitNodesReadsUncheckedRoadsStop(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ name, tail, words string }{
		{"reduceRight", "console.log(copy.reduceRight((joined, node) => joined + node.text, \"\"));\n", "inherited library member reduceRight read as an own field"},
		{"entries taken as a value", "const iterator = copy.entries();\nfor (const [index, node] of iterator) {\n    console.log(String(index) + node.text);\n}\n", "inherited library member entries read as an own field"},
		{"values taken as a value", "const iterator = copy.values();\nfor (const node of iterator) {\n    console.log(node.text);\n}\n", "inherited library member values read as an own field"},
		{"Array.from with a mapper", "console.log(Array.from(copy, (node) => node.text).join(\",\"));\n", "Array.from of anything but { length }"},
		{"destructuring", "const [head] = copy;\nconsole.log(head!.text);\n", "destructuring anything but a tuple into [names]"},
		{"destructuring the NodeArray", "const [head] = checked;\nconsole.log(head!.text);\n", "destructuring anything but a tuple into [names]"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			visitNodesStops(t, visitNodesReadsProgram("const copy = checked.filter((node) => node.text !== \"\");\nsettable.kind = 100;\n"+row.tail), row.words)
		})
	}
}

// An index read through a union of arrays holding different element types, in a program with a served call.
// When none of the element types is keyed, as in core.ts's flatten at string (J-7pmm509, 9 units), the read is no
// keyed read and lowers, agreeing with Node; when one is, it stops, since one check can't hold two element
// types. Mutants: MixedUnkeyed, every such union stopping again, and the unkeyed row stops; MixedKeyed, the
// keyed member passed over, and the keyed row lowers.
func TestVisitNodesReadsMixedUnion(t *testing.T) {
	t.Parallel()
	t.Run("no keyed element", func(t *testing.T) {
		t.Parallel()
		program := lowersAndAgreesWithNodeAs(t, visitNodesProgram(visitNodesImplementation, `function countPresent(values: string[][] | readonly (string | readonly string[] | undefined)[]): number {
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
`), ".ts")
		visitNodesNatives(t, program, "a;b;\n22\n")
	})
	t.Run("a keyed element", func(t *testing.T) {
		t.Parallel()
		visitNodesStops(t, visitNodesReadsProgram(`function sumKinds(values: readonly Identifier[] | readonly Keyword[]): number {
    let count = 0;
    for (let index = 0; index < values.length; index++) {
        count += values[index]!.kind;
    }
    return count;
}
console.log(String(sumKinds(checked)));
`), overloadGuardedReadWords+"through a union of arrays holding different elements")
	})
}

// P6: a claim the certificate can't name as a membership, an intersection, stops at its call in its own words,
// never served by reads that couldn't check it. Mutant: Named, the naming answered yes, and the call stops
// later in other words.
func TestVisitNodesReadsUnnamedClaimStops(t *testing.T) {
	t.Parallel()
	visitNodesStops(t, visitNodesProgram(visitNodesImplementation, `interface Tagged {
    readonly tag: string;
}
function isTaggedIdentifier(node: Node): node is Identifier & Tagged {
    return node.kind === 80;
}
const tagged = visitNodes(list, same, isTaggedIdentifier);
console.log(String(tagged.length));
`), overloadGuardedArrayWords+"whose test's claim Identifier & Tagged reads fields the certificate can't name")
}
