package lower

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

const inferredSlotTypes = `
interface A { readonly kind: 1; readonly a: number }
interface B { readonly kind: 2; readonly b: number }
interface C { readonly kind: 3; readonly c: number }
type N = A | B | C;
function isA(n: N): n is A { return n.kind + 0 === 1; }
function isB(n: N): n is B { return n.kind + 0 === 2; }
const one: A = { kind: 1, a: 10 };
const two: B = { kind: 2, b: 20 };
const three: C = { kind: 3, c: 30 };
`

const inferredSlotAncestor = `export function findAncestor<T extends Node>(node: Node | undefined, callback: (element: Node) => element is T): T | undefined;
export function findAncestor(node: Node | undefined, callback: (element: Node) => boolean | "quit"): Node | undefined;
export function findAncestor(node: Node | undefined, callback: (element: Node) => boolean | "quit"): Node | undefined {
    while (node) {
        const result = callback(node);
        if (result === "quit") {
            return undefined;
        }
        else if (result) {
            return node;
        }
        node = node.parent;
    }
    return undefined;
}
`

func TestInferredArrowSlotCheckedPredicate(test *testing.T) {
	test.Parallel()
	const find = `
function use(values: N[]): void {
    const result = values.find(n => isA(n) || isB(n));
    if (result !== undefined) {
        switch (result.kind) {
            case 1: console.log(String(result.a)); break;
            case 2: console.log(String(result.b)); break;
        }
    }
    console.log("finished");
}
`
	const ancestor = `
interface Node { readonly kind: number; readonly parent?: Node }
interface A extends Node { readonly kind: 1 }
interface B extends Node { readonly kind: 2 }
function isA(n: Node): n is A { return n.kind + 0 === 1; }
function isB(n: Node): n is B { return n.kind + 0 === 2; }
function use(node: Node): void {
    const found = findAncestor(node, n => isA(n) || isB(n));
    if (found !== undefined) console.log(String(found.kind));
}
use({kind: 3, parent: {kind: 2}});
`
	for _, probe := range []struct{ name, source, output, lie string }{
		{"filter", inferredSlotTypes + `function use(values: N[]): void {
    const found = values.filter(n => isA(n) || isB(n));
    console.log(String(found.length));
}
use([one, three, two]);`, "2\n", ""},
		{"find", inferredSlotTypes + find + "use([three, two]);", "20\nfinished\n", ""},
		{"findAncestor", inferredSlotAncestor + ancestor, "2\n", ""},
		{"every", inferredSlotTypes + `function use(values: N[]): void {
    console.log(String(values.every(n => isA(n) || isB(n))));
}
use([one, two]); use([three]);`, "true\nfalse\n", ""},
		{
			"lying_or_switch",
			strings.Replace(inferredSlotTypes, "n.kind + 0 === 2", "n.kind + 0 === 3", 1) + find + "use([three]);",
			"finished\n",
			"isB",
		},
		{"lying_and", strings.Replace(inferredSlotTypes, "n.kind + 0 === 1", "n.kind + 0 === 3", 1) + `
function isAB(n: N): n is A | B { return n.kind + 0 < 3; }
function use(values: N[]): void {
    values.find(n => isA(n) && isAB(n));
    console.log("finished");
}
use([three]);`, "finished\n", "isA"},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := writeAgreementSource(test, "main.ts", probe.source)
			if probe.name == "findAncestor" {
				path = filepath.Join(test.TempDir(), "src", "compiler", "utilitiesPublic.ts")
				if createDirectoryError := os.MkdirAll(filepath.Dir(path), 0o700); createDirectoryError != nil {
					test.Fatal(createDirectoryError)
				}
				if writeError := os.WriteFile(path, []byte(probe.source), 0o600); writeError != nil {
					test.Fatal(writeError)
				}
			}
			want := runAgreementNode(test, path)
			if want.code != 0 || string(want.stdout) != probe.output || len(want.stderr) != 0 {
				test.Fatalf("Node: exit %d stdout %q stderr %q", want.code, want.stdout, want.stderr)
			}
			program := lowerAgreementEntry(test, path)
			var checkedFailure *nodeObservation
			if probe.lie != "" {
				for _, site := range program.PredicateChecks.Sites {
					if site.Function == probe.lie {
						types := strings.Split(site.Directions[0].Reason, " -> ")
						diagnostic := fmt.Sprintf(
							"adamic: panic: predicate %s at %s true branch: source %s, target %s\n",
							probe.lie,
							site.Where,
							types[0],
							types[1],
						)
						checkedFailure = &nodeObservation{stderr: []byte(diagnostic), code: 70}
						break
					}
				}
				if checkedFailure == nil {
					test.Fatal("missing inner predicate check")
				}
			}
			agreeEntry(test, path, program, 0, checkedFailure, nil)
			if checkedFailure != nil {
				want = *checkedFailure
			}
			binary := filepath.Join(test.TempDir(), "native")
			if buildError := native.Build(
				native.C(program),
				binary,
				native_runtime.Options{Sanitize: true},
			); buildError != nil {
				test.Fatal(buildError)
			}
			command := exec.Command(binary)
			command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
			var stderr strings.Builder
			command.Stderr = &stderr
			stdout, outputError := command.Output()
			code := 0
			if outputError != nil {
				exit, ok := outputError.(*exec.ExitError)
				if !ok {
					test.Fatal(outputError)
				}
				code = exit.ExitCode()
			}
			if code != want.code || string(stdout) != string(want.stdout) || stderr.String() != string(want.stderr) {
				test.Fatalf(
					"native: exit %d stdout %q stderr %q; want %d %q %q",
					code,
					stdout,
					stderr.String(),
					want.code,
					want.stdout,
					want.stderr,
				)
			}
		})
	}
}

func TestInferredArrowSlotPredicateRefusals(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct{ name, source string }{
		{"negated", inferredSlotTypes + `function use(ns: N[]): void { ns.find(n => !isA(n)); }`},
		{"other_consumer", inferredSlotTypes + `
function keep<T extends N>(ns: N[], test: (n: N) => n is T): T | undefined;
function keep(ns: N[], test: (n: N) => boolean): N | undefined { return ns.find(test); }
function use(ns: N[]): void { keep(ns, n => isA(n) || isB(n)); }`},
		{"local_find", inferredSlotTypes + `
function find<T extends N>(ns: N[], test: (n: N) => n is T): T | undefined;
function find(ns: N[], test: (n: N) => boolean): N | undefined {
    for (const n of ns) { if (!test(n)) return n; }
    return undefined;
}
function use(ns: N[]): void { find(ns, n => isA(n) || isB(n)); }`},
		{"every_union", inferredSlotTypes + `function use(ns: A[] | B[]): void {
    if (!ns.every(n => isA(n))) console.log(String(ns.length));
}`},
		{"retained_array_write", inferredSlotTypes + `
const ns: N[] = [one, two];
function accepts(n: N): n is B {
    if (n.kind + 0 !== 2) return false;
    ns[0] = three;
    return true;
}
if (ns.every(n => isA(n) || accepts(n))) {
    const first = ns[0]!;
    switch (first.kind) {
        case 1: console.log("A"); break;
        case 2: console.log("B"); break;
        default: console.log("neither");
    }
}`},
		{"writes_tag", strings.ReplaceAll(inferredSlotTypes, "readonly kind", "kind") + `
function writes(n: N): n is A { n.kind = 1; return true; }
function use(ns: N[]): void { ns.find(n => writes(n) || isB(n)); }`},
		{"writes_tag_through_helper", strings.ReplaceAll(inferredSlotTypes, "readonly kind", "kind") + `
function setKind(n: N): void { n.kind = 1; }
function writes(n: N): n is A { setKind(n); return true; }
function use(ns: N[]): void { ns.find(n => writes(n) || isB(n)); }`},
		{"property_argument", inferredSlotTypes + `
type Parent = { readonly parent: N };
type Input = (A | B | C) & Parent;
function use(ns: Input[]): void { const found = ns.find(x => isA(x.parent) || isB(x)); console.log(String(found !== undefined)); }`},
		{"async", inferredSlotTypes + `function use(ns: N[]): void { ns.find(async n => isA(n) || isB(n)); }`},
		{"await", inferredSlotTypes + `function use(ns: N[]): void { ns.find(async n => isA(n) || await isB(n)); }`},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			path := writeAgreementSource(test, "main.ts", probe.source)
			program, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatal(loadError)
			}
			file := program.Files()[0]
			checker, release := program.Checker(context.Background(), file)
			lowering := &lowering{checker: checker, program: program}
			var visit ast.Visitor
			seen := 0
			visit = func(node *ast.Node) bool {
				if node.Kind == ast.KindArrowFunction && node.Parent.Kind == ast.KindCallExpression {
					seen++
					if lowering.checkedInferredArrowSlot(node) != nil {
						test.Errorf("admitted %s", sourceExpression(node))
					}
				}
				node.ForEachChild(visit)
				return false
			}
			file.AsNode().ForEachChild(visit)
			release()
			if seen != 1 {
				test.Fatalf("want one arrow, got %d", seen)
			}
			if _, lowerError := Lower(context.Background(), program); lowerError == nil {
				test.Fatal("lowered a refused callback")
			}
		})
	}
}
