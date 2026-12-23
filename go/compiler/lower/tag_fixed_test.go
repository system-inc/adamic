package lower

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
)

const tagFixedModel = `enum SyntaxKind { A = 1, B = 2 }
interface Tagged { kind: SyntaxKind.A }
interface Option { kind: "option" }
const tagged: Tagged = {kind: SyntaxKind.A};
const option: Option = {kind: "option"};
`

func tagFixedFixture(test *testing.T, body string) (*lowering, *checker.Type) {
	test.Helper()
	return tagFixedFixtureModules(test, body, nil)
}

// tagFixedFixtureModules loads tagFixedModel and body as main.ts beside modules, and answers a lowering of that program
// with the model's enum, the tag type each test asks about.
func tagFixedFixtureModules(test *testing.T, body string, modules map[string]string) (*lowering, *checker.Type) {
	test.Helper()
	directory := test.TempDir()
	for name, source := range modules {
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(source), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
	}
	path := filepath.Join(directory, "main.ts")
	if writeError := os.WriteFile(path, []byte(tagFixedModel+body), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	typeChecker, release := program.Checker(context.Background(), file)
	test.Cleanup(release)
	for _, statement := range file.Statements.Nodes {
		if statement.Kind == ast.KindEnumDeclaration {
			return &lowering{program: program, checker: typeChecker},
				typeChecker.GetDeclaredTypeOfSymbol(typeChecker.GetSymbolOfDeclaration(statement))
		}
	}
	test.Fatal("missing fixture tag domain")
	return nil, nil
}

func TestTagFixedCompilerAllocationDomain(test *testing.T) {
	test.Parallel()
	const helper = `function patch<T>(target: T, key: string, value: unknown) { (target as any)[key] = value; }
`
	for _, row := range []struct {
		name, call string
		fixed      bool
	}{
		{"node", `patch(tagged, "kind", SyntaxKind.A);`, false},
		{"option", `patch(option, "kind", "option");`, true},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			fixture, tagType := tagFixedFixture(test, helper+row.call)
			if fixture.tagFixed("kind", tagType) != row.fixed {
				test.Fatalf(
					"fixed = %v, stops = %+v",
					fixture.tagFixed("kind", tagType),
					fixture.tagFixedStops("kind", tagType),
				)
			}
			other := &lowering{program: fixture.program, checker: fixture.checker}
			if other.fixedTagIndex() != fixture.fixedTagIndex() {
				test.Fatal("fresh lowering rebuilt the index")
			}
		})
	}
}

func TestTagFixedCompilerEffectRows(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, code, stop string }{
		{"guard", `for (const key in tagged) { if (key === "kind") continue; (tagged as any)[key] = 1; }`, ""},
		{
			"late guard",
			`for (const key in tagged) { key; if (key === "kind") continue; (tagged as any)[key] = 1; }`,
			"tagged allocation reaches receiver",
		},
		{
			"builtin value",
			`const copy = Object.assign; function run(fn: (value: Tagged) => void, value: Tagged) { fn(value); } run(() => {}, tagged);`,
			"writing builtin used as a value",
		},
		{"allocator", `function Node(this: Tagged, kind: SyntaxKind.A) { this.kind = kind; }`, ""},
		{
			"this helper",
			`function change(this: Tagged) { this.kind = SyntaxKind.A; } change.call(tagged);`,
			"tag write outside construction window",
		},
		{"host installation", `import "node:fs"; require("source-map-support").install(tagged);`, ""},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			fixture, tagType := tagFixedFixture(test, row.code)
			stops := fixture.tagFixedStops("kind", tagType)
			if row.stop == "" && len(stops) == 0 {
				return
			}
			for _, stop := range stops {
				if row.stop != "" && strings.Contains(stop.reason, row.stop) {
					return
				}
			}
			test.Fatalf("want stop %q, got %+v", row.stop, stops)
		})
	}
}

func TestTagFixedCompilerFieldReach(test *testing.T) {
	test.Parallel()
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
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			fixture, tagType := tagFixedFixture(
				test,
				`function patch<T>(target: T, key: string, value: unknown) { (target as any)[key] = value; }`+row.code,
			)
			if fixture.tagFixed("kind", tagType) != row.fixed {
				test.Fatalf(
					"fixed = %v, stops = %+v",
					fixture.tagFixed("kind", tagType),
					fixture.tagFixedStops("kind", tagType),
				)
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

func TestKindUnionParameterFixedAdmitsBinder(test *testing.T) {
	test.Parallel()
	lowersAndAgreesWithNodeAs(test, kindUnionParameterFixedSource, ".ts")
}

func TestKindUnionParameterFixedFallsBack(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source string }{
		{
			"function value",
			kindUnionParameterFixedSource +
				`function retain(fn: (node: FunctionExpression | ArrowFunction) => void): void {} ` +
				`retain(bindFunctionExpression);`,
		},
		{
			"plain parameter",
			kindUnionParameterFixedSource +
				`function other(node: FunctionExpression | ArrowFunction): void { bindFunctionExpression(node); }`,
		},
		{"non-cast value", kindUnionParameterFixedSource + `bindFunctionExpression(built);`},
		{
			"parameter assigned",
			strings.Replace(
				kindUnionParameterFixedSource,
				"/* after write */",
				"node = {kind: SyntaxKind.ArrowFunction, pos: 2, flowNode: 0};",
				1,
			),
		},
		{
			"tag write",
			kindUnionParameterFixedSource +
				`const mutable: {kind: SyntaxKind.ArrowFunction} = {kind: SyntaxKind.ArrowFunction}; ` +
				`mutable.kind = SyntaxKind.ArrowFunction;`,
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceAsError := lowerSourceAs(test, row.source, ".ts")
			if lowerSourceAsError == nil ||
				!strings.Contains(
					lowerSourceAsError.Error(),
					"a write of flowNode through a kind-checked cast's union",
				) ||
				!strings.Contains(lowerSourceAsError.Error(), "but its layout holds no flowNode") {
				test.Fatalf("want the existing named-write stop, got %v", lowerSourceAsError)
			}
			test.Log(lowerSourceAsError)
		})
	}
}

// A makes the tag test narrow, but Rule C still holds the representation
// of an optional object slot. It is independent of the caller's tag proof.
func TestKindUnionParameterFixedObjectSlotKeepsRuleC(test *testing.T) {
	test.Parallel()
	source := strings.NewReplacer(
		"flowNode?: number | undefined", "flowNode?: {readonly id: number} | undefined",
		"const currentFlow: number | undefined = 3;", "const currentFlow: {readonly id: number} | undefined = {id: 3};",
		"flowNode: 0", "flowNode: {id: 0}",
		"String(built.flowNode)", "String(built.flowNode?.id)",
	).Replace(kindUnionParameterFixedSource)
	_, lowerSourceAsError := lowerSourceAs(test, source, ".ts")
	if lowerSourceAsError == nil || !strings.Contains(
		lowerSourceAsError.Error(),
		"writing a checked object field that may hold undefined or null, whose checked write can't change the representation its slot holds",
	) {
		test.Fatalf("want Rule C's existing stop after A, got %v", lowerSourceAsError)
	}
}

// The casts read a Mutable<A | B | C | D>, so the source's tag field is declared over A to D alone, while E is a
// member of the same enum. bump's write of f is judged under wide's cast, whose C lays out no f, so it lowers only by
// the tags bump's caller passes, and those hold only while no member of the enum is written anywhere.
const kindUnionParameterEnumSource = `enum SyntaxKind { A, B, C, D, E }
interface A { readonly kind: SyntaxKind.A; f: number }
interface B { readonly kind: SyntaxKind.B; f: number }
interface C { readonly kind: SyntaxKind.C }
interface D { readonly kind: SyntaxKind.D; f: number }
interface E { readonly kind: SyntaxKind.E }
type Mutable<T> = { -readonly [K in keyof T]: T[K] };
function make(): Mutable<A | B | C | D> {
    const built: Mutable<A> = { kind: SyntaxKind.A, f: 0 };
    return built;
}
function wide(node: Mutable<A | B | C | D>): void {
    const checked = node as A | B | C;
    console.log(String(checked.kind));
}
function bump(node: A | B): void {
    node.f = 5;
    console.log(String(node.f));
}
const node = make();
wide(node);
bump(node as A | B);
`

// Mutant: kindUnionCast's tagType left as the source field's own literals, not widened to their enum, and the second
// row lowers.
func TestKindUnionParameterCountsTheWholeEnumsTagWrites(test *testing.T) {
	test.Parallel()
	test.Run("no tag write", func(test *testing.T) {
		test.Parallel()
		lowersAndAgreesWithNodeAs(test, kindUnionParameterEnumSource, ".ts")
	})
	test.Run("a member outside the union written", func(test *testing.T) {
		test.Parallel()
		_, lowerSourceAsError := lowerSourceAs(test, kindUnionParameterEnumSource+
			`const other: Mutable<E> = { kind: SyntaxKind.E };
other.kind = SyntaxKind.E;
`, ".ts")
		if lowerSourceAsError == nil ||
			!strings.Contains(lowerSourceAsError.Error(), "a write of f through a kind-checked cast's union") ||
			!strings.Contains(lowerSourceAsError.Error(), "but its layout holds no f") {
			test.Fatalf("want the existing named-write stop, got %v", lowerSourceAsError)
		}
	})
}

// tagFixed doesn't count a derived class's field initializer or parameter property as a write (Adamic on #db79g62).
// Here Node's tag moves after hand has checked it, and the program stops only at the refusal of this leaving a base
// constructor. The day that refusal is lifted this goes red, and tagFixed has to count both forms.
// Mutant: the base constructor refusal never taken.
func TestTagFixedRestsOnTheBaseConstructorRefusal(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, `enum SyntaxKind { A, B }
const later: (() => void)[] = [];
function hand(value: First): void {
    if (value.kind === SyntaxKind.A) {
        later.push(() => console.log(String(value.kind)));
    }
}
class First {
    readonly kind: SyntaxKind = SyntaxKind.A;
    constructor() {
        hand(this);
    }
}
class Second extends First {
    override readonly kind: SyntaxKind.B = SyntaxKind.B;
}
const made = new Second();
console.log(String(made.kind));
for (const run of later) {
    run();
}
`, ".ts")
	if lowerSourceAsError == nil ||
		!strings.Contains(
			lowerSourceAsError.Error(),
			"this escaping a base constructor before derived fields are initialized",
		) {
		test.Fatalf("want the base constructor refusal, got %v", lowerSourceAsError)
	}
}

func TestTagFixedCompilerInternalExports(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name, before, inside string
		fixed                bool
	}{
		{"internal", "/** @internal */\n", "", true},
		{"public", "", "", false},
		{"misplaced tag", "", "/** @internal */ const ignored = 0;", false},
		{"arguments", "/** @internal */\n", "arguments;", false},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			fixture, tagType := tagFixedFixture(
				test,
				row.before+`export function patch<T>(target: T, key: string, value: unknown) { `+
					row.inside+` (target as any)[key] = value; } patch(option, "kind", "option");`,
			)
			if fixture.tagFixed("kind", tagType) != row.fixed {
				test.Fatalf(
					"fixed = %v, stops = %+v",
					fixture.tagFixed("kind", tagType),
					fixture.tagFixedStops("kind", tagType),
				)
			}
		})
	}
}

// Keep the core declarations and the calls through tsc's namespace barrel.
// The callers omit ancillary compiler fields but retain the receiver producers.
func TestTagFixedCompilerCoreCallers(test *testing.T) {
	test.Parallel()
	const support = `
const hasOwnProperty = Object.prototype.hasOwnProperty;
function hasProperty(object: object, key: PropertyKey): boolean {
    return hasOwnProperty.call(object, key);
}
`
	const assign = `
/** @internal */
export function assign<T extends object>(t: T, ...args: (T | undefined)[]): T {
    for (const arg of args) {
        if (arg === undefined) continue;
        for (const p in arg) {
            if (hasProperty(arg, p)) {
                t[p] = arg[p];
            }
        }
    }
    return t;
}
`
	const copyProperties = `
/** @internal */
export function copyProperties<T1 extends T2, T2>(first: T1, second: T2): void {
    for (const id in second) {
        if (hasOwnProperty.call(second, id)) {
            (first as any)[id] = second[id];
        }
    }
}
`
	const watch = `
import { copyProperties } from "./namespace.js";
interface System { useCaseSensitiveFileNames: boolean; }
interface WatchHost { onWatchStatusChange?: WatchStatusReporter | undefined; }
type WatchStatusReporter = () => void;
interface BuilderProgram {}
type EmitAndSemanticDiagnosticsBuilderProgram = BuilderProgram;
type CreateProgram<T extends BuilderProgram> = () => T;
interface ProgramHost<T extends BuilderProgram> {
    useCaseSensitiveFileNames(): boolean;
    createProgram: CreateProgram<T> | undefined;
}
interface WatchCompilerHost<T extends BuilderProgram> extends ProgramHost<T>, WatchHost {}
function createWatchHost(_system: System, reportWatchStatus: WatchStatusReporter | undefined): WatchHost {
    return { onWatchStatusChange: reportWatchStatus };
}

/**
 * Creates the watch compiler host that can be extended with config file or root file names and options host
 *
 * @internal
 */
export function createProgramHost<T extends BuilderProgram = EmitAndSemanticDiagnosticsBuilderProgram>(system: System, createProgram: CreateProgram<T> | undefined): ProgramHost<T> {
    return { useCaseSensitiveFileNames: () => system.useCaseSensitiveFileNames, createProgram };
}

function createWatchCompilerHost<T extends BuilderProgram = EmitAndSemanticDiagnosticsBuilderProgram>(system: System, createProgram: CreateProgram<T> | undefined, reportWatchStatus?: WatchStatusReporter): WatchCompilerHost<T> {
    const result = createProgramHost(system, createProgram) as WatchCompilerHost<T>;
    copyProperties(result, createWatchHost(system, reportWatchStatus));
    return result;
}
`
	const commandLineParser = `
import { assign } from "./namespace.js";
type CompilerOptionsValue = string | number | boolean | undefined;
type CompilerOptions = Record<string, CompilerOptionsValue>;
type TSConfig = { compilerOptions: object; include?: string[]; exclude?: string[]; };
function serializeCompilerOptions(options: CompilerOptions, _pathOptions: object) {
    return new Map(Object.entries(options));
}

/** @internal */
export function optionMapToObject(optionMap: Map<string, CompilerOptionsValue>): object {
    return Object.fromEntries(optionMap);
}

export function convertToTSConfig(options: CompilerOptions, fileSpecs: { include: string[]; exclude: string[] } | undefined) {
    const pathOptions = {};
    const optionMap = serializeCompilerOptions(options, pathOptions);
    const config: TSConfig & { watchOptions?: object; } = {
        compilerOptions: {
            ...optionMapToObject(optionMap),
            showConfig: undefined,
            configFile: undefined,
        },
        ...(fileSpecs ? { include: fileSpecs.include, exclude: fileSpecs.exclude } : {}),
    };
    const impliedCompilerOptions: Record<string, CompilerOptionsValue> = {};
    assign(config.compilerOptions, optionMapToObject(serializeCompilerOptions(impliedCompilerOptions, pathOptions)));
    return config;
}
`
	for _, row := range []struct {
		name, helper, source, producer, why string
	}{
		{"copyProperties", copyProperties, watch, "", ""},
		{
			"copyProperties used as a value",
			copyProperties,
			watch + `const saved = copyProperties;`,
			"first: T1",
			"parameter with untracked callers or arguments",
		},
		{
			"assign with dynamic options",
			assign,
			commandLineParser,
			"...optionMapToObject(optionMap)",
			"KindSpreadAssignment",
		},
		{
			"assign with known options",
			assign,
			strings.Replace(commandLineParser, "...optionMapToObject(optionMap)", "strict: true", 1),
			"",
			"",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			fixture, tagType := tagFixedFixtureModules(test, row.source, map[string]string{
				"core.ts": support + row.helper, "namespace.ts": `export * from "./core.js";`,
			})
			stops := fixture.tagFixedStops("kind", tagType)
			if row.producer == "" {
				if len(stops) != 0 {
					test.Fatalf("want fixed tag, got %+v", stops)
				}
				return
			}
			if len(stops) != 1 || !strings.HasSuffix(stops[0].reason, "reach unknown") ||
				len(stops[0].producers) != 1 {
				test.Fatalf("want one reach-unknown stop with one producer, got %+v", stops)
			}
			producer := stops[0].producers[0]
			scan := fixture.fixedTagIndex().scan
			if text := scan.nodeText(producer.node); text != row.producer || producer.why != row.why {
				test.Fatalf("unexpected producer %q why=%s", text, producer.why)
			}
		})
	}
}
