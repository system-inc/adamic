package lower

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/load"
)

const tagFixedModel = `enum SyntaxKind { A = 1, B = 2 }
interface Tagged { kind: SyntaxKind.A }
interface Option { kind: "option" }
const tagged: Tagged = {kind: SyntaxKind.A};
const option: Option = {kind: "option"};
`

func tagFixedFixture(t *testing.T, body string) (*lowering, *checker.Type) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "main.ts")
	if err := os.WriteFile(path, []byte(tagFixedModel+body), 0600); err != nil {
		t.Fatal(err)
	}
	program, err := load.Load([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	file := program.Files()[0]
	c, release := program.Checker(context.Background(), file)
	t.Cleanup(release)
	for _, stmt := range file.Statements.Nodes {
		if stmt.Kind == ast.KindEnumDeclaration {
			return &lowering{program: program, checker: c}, c.GetDeclaredTypeOfSymbol(c.GetSymbolOfDeclaration(stmt))
		}
	}
	t.Fatal("missing fixture tag domain")
	return nil, nil
}

func TestTagFixedCompilerAllocationDomain(t *testing.T) {
	const helper = `function patch<T>(target: T, key: string, value: unknown) { (target as any)[key] = value; }
`
	for _, row := range []struct {
		name, call string
		fixed      bool
	}{
		{"node", `patch(tagged, "kind", SyntaxKind.A);`, false},
		{"option", `patch(option, "kind", "option");`, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			l, typ := tagFixedFixture(t, helper+row.call)
			if l.tagFixed("kind", typ) != row.fixed {
				t.Fatalf("fixed = %v, stops = %+v", l.tagFixed("kind", typ), l.tagFixedStops("kind", typ))
			}
			other := &lowering{program: l.program, checker: l.checker}
			if other.fixedTagIndex() != l.fixedTagIndex() {
				t.Fatal("fresh lowering rebuilt the index")
			}
		})
	}
}

func TestTagFixedCompilerEffectRows(t *testing.T) {
	for _, row := range []struct{ name, code, stop string }{
		{"guard", `for (const key in tagged) { if (key === "kind") continue; (tagged as any)[key] = 1; }`, ""},
		{"late guard", `for (const key in tagged) { key; if (key === "kind") continue; (tagged as any)[key] = 1; }`, "tagged allocation reaches receiver"},
		{"builtin value", `const copy = Object.assign; function run(fn: (value: Tagged) => void, value: Tagged) { fn(value); } run(() => {}, tagged);`, "writing builtin used as a value"},
		{"allocator", `function Node(this: Tagged, kind: SyntaxKind.A) { this.kind = kind; }`, ""},
		{"this helper", `function change(this: Tagged) { this.kind = SyntaxKind.A; } change.call(tagged);`, "tag write outside construction window"},
		{"host installation", `import "node:fs"; require("source-map-support").install(tagged);`, ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			l, typ := tagFixedFixture(t, row.code)
			stops := l.tagFixedStops("kind", typ)
			if row.stop == "" && len(stops) == 0 {
				return
			}
			for _, stop := range stops {
				if row.stop != "" && strings.Contains(stop.reason, row.stop) {
					return
				}
			}
			t.Fatalf("want stop %q, got %+v", row.stop, stops)
		})
	}
}

func TestTagFixedCompilerFieldReach(t *testing.T) {
	for _, row := range []struct {
		name, code string
		fixed      bool
	}{
		{"spread without field", `function use(flag: boolean) {
            const config = {compilerOptions: option, ...(flag ? {one: true} : {two: true})};
            patch(config.compilerOptions, "kind", "option");
        } use(true);`, true},
		{"return after read", `function use() {
            const config = {compilerOptions: option};
            patch(config.compilerOptions, "kind", "option");
            return config;
        } use();`, true},
		{"earlier use", `function use() {
            const config = {compilerOptions: option};
            const alias = config;
            patch(config.compilerOptions, "kind", "option");
            return alias;
        } use();`, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			l, typ := tagFixedFixture(t, `function patch<T>(target: T, key: string, value: unknown) { (target as any)[key] = value; }`+row.code)
			if l.tagFixed("kind", typ) != row.fixed {
				t.Fatalf("fixed = %v, stops = %+v", l.tagFixed("kind", typ), l.tagFixedStops("kind", typ))
			}
		})
	}
}

const kindUnionParameterFixedSource = `enum SyntaxKind { FunctionExpression, ArrowFunction, AsExpression, CallSignature, Constructor, Other }
interface Node { readonly kind: SyntaxKind; readonly pos: number }
interface FunctionExpression extends Node { readonly kind: SyntaxKind.FunctionExpression; flowNode?: number | undefined }
interface ArrowFunction extends Node { readonly kind: SyntaxKind.ArrowFunction; flowNode?: number | undefined }
interface AsExpression extends Node { readonly kind: SyntaxKind.AsExpression }
interface CallSignatureDeclaration extends Node { readonly kind: SyntaxKind.CallSignature }
interface ConstructorDeclaration extends Node { readonly kind: SyntaxKind.Constructor }
function wide(node: Node): number {
    return (node as FunctionExpression | ArrowFunction | AsExpression | CallSignatureDeclaration | ConstructorDeclaration).pos;
}
function isAsyncFunction(node: FunctionExpression | ArrowFunction): boolean { return node.pos > 0; }
const currentFlow: number | undefined = 3;
function bindFunctionExpression(node: FunctionExpression | ArrowFunction): void {
    isAsyncFunction(node);
    if (currentFlow) node.flowNode = currentFlow;
    /* after write */
}
function bindWorker(node: Node): void {
    switch (node.kind) {
        case SyntaxKind.FunctionExpression:
        case SyntaxKind.ArrowFunction:
            return bindFunctionExpression(node as FunctionExpression | ArrowFunction);
    }
}
const built: ArrowFunction = {kind: SyntaxKind.ArrowFunction, pos: 1, flowNode: 0};
console.log(String(wide(built)));
bindWorker(built);
console.log(String(built.flowNode));
`

func TestKindUnionParameterFixedAdmitsBinder(t *testing.T) {
	lowersAndAgreesWithNodeAs(t, kindUnionParameterFixedSource, ".ts")
}

func TestKindUnionParameterFixedFallsBack(t *testing.T) {
	for _, row := range []struct{ name, source string }{
		{"function value", kindUnionParameterFixedSource + `function retain(fn: (node: FunctionExpression | ArrowFunction) => void): void {} retain(bindFunctionExpression);`},
		{"plain parameter", kindUnionParameterFixedSource + `function other(node: FunctionExpression | ArrowFunction): void { bindFunctionExpression(node); }`},
		{"non-cast value", kindUnionParameterFixedSource + `bindFunctionExpression(built);`},
		{"parameter assigned", strings.Replace(kindUnionParameterFixedSource, "/* after write */", "node = {kind: SyntaxKind.ArrowFunction, pos: 2, flowNode: 0};", 1)},
		{"tag write", kindUnionParameterFixedSource + `const mutable: {kind: SyntaxKind.ArrowFunction} = {kind: SyntaxKind.ArrowFunction}; mutable.kind = SyntaxKind.ArrowFunction;`},
	} {
		t.Run(row.name, func(t *testing.T) {
			_, err := lowerSourceAs(t, row.source, ".ts")
			if err == nil || (!strings.Contains(err.Error(), "a write of flowNode through a kind-checked cast's union") ||
				!strings.Contains(err.Error(), "but its layout holds no flowNode")) {
				t.Fatalf("want the existing named-write stop, got %v", err)
			}
			t.Log(err)
		})
	}
}

// A makes the tag test narrow, but Rule C still holds the representation
// of an optional object slot. It is independent of the caller's tag proof.
func TestKindUnionParameterFixedObjectSlotKeepsRuleC(t *testing.T) {
	source := strings.NewReplacer(
		"flowNode?: number | undefined", "flowNode?: {readonly id: number} | undefined",
		"const currentFlow: number | undefined = 3;", "const currentFlow: {readonly id: number} | undefined = {id: 3};",
		"flowNode: 0", "flowNode: {id: 0}",
		"String(built.flowNode)", "String(built.flowNode?.id)",
	).Replace(kindUnionParameterFixedSource)
	_, err := lowerSourceAs(t, source, ".ts")
	if err == nil || !strings.Contains(err.Error(), "writing a checked object field that may hold undefined or null, whose checked write can't change the representation its slot holds") {
		t.Fatalf("want Rule C's existing stop after A, got %v", err)
	}
}

func TestTagFixedCompilerInternalExports(t *testing.T) {
	for _, row := range []struct {
		name, before, inside string
		fixed                bool
	}{
		{"internal", "/** @internal */\n", "", true},
		{"public", "", "", false},
		{"misplaced tag", "", "/** @internal */ const ignored = 0;", false},
		{"arguments", "/** @internal */\n", "arguments;", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			l, typ := tagFixedFixture(t, row.before+`export function patch<T>(target: T, key: string, value: unknown) { `+
				row.inside+` (target as any)[key] = value; } patch(option, "kind", "option");`)
			if l.tagFixed("kind", typ) != row.fixed {
				t.Fatalf("fixed = %v, stops = %+v", l.tagFixed("kind", typ), l.tagFixedStops("kind", typ))
			}
		})
	}
}
