package lower

import (
	"errors"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

func TestGenericVoidReadbackUsesOwnSignature(test *testing.T) {
	test.Parallel()
	const source = `
function read<T>(values: T | T[] | undefined): T | T[] | undefined { if (values === undefined) return undefined; return values; }
function overload<T>(values: T | T[] | undefined): T | T[] | undefined;
function overload<T>(values: T | T[] | undefined): T | T[] | undefined { if (values === undefined) return undefined; return values; }
const nonvoid = read<number>([3]);
const genuine = read<void>([]);
const foreign = overload<number>([3]);
`
	file := writeAgreementSource(test, "main.ts", source)
	program, loadError := load.Load([]string{file})
	if loadError != nil {
		test.Fatal(loadError)
	}
	entry := program.Files()[0]
	types, release := program.Checker(test.Context(), entry)
	defer release()
	lowering := &lowering{checker: types, program: program}
	statements := entry.Statements.Nodes
	call := func(index int) *ast.Node {
		return statements[index].AsVariableStatement().DeclarationList.AsVariableDeclarationList().
			Declarations.Nodes[0].Initializer()
	}
	readCall := call(3)
	readTarget := types.GetSignatureFromDeclaration(statements[0])
	withoutMapper := *types.GetResolvedSignature(readCall)
	mapper := reflect.ValueOf(&withoutMapper).Elem().FieldByName("mapper")
	// Unsafe: mapper is a field of withoutMapper, a copy this frame holds, so its address stays live and holds a value
	// of mapper's own type while the zero is written through it.
	reflect.NewAt(mapper.Type(), unsafe.Pointer(mapper.UnsafeAddr())).Elem().SetZero()
	if withoutMapper.Target() != readTarget || !lowering.signatureReachesVoid(readTarget, &withoutMapper) {
		test.Fatal("the copied signature must reach fallback with read's exact target")
	}

	for _, probe := range []struct {
		name        string
		declaration *ast.Node
		call        *ast.Node
		resolved    *checker.Signature
		want        string
	}{
		{"nonvoid", statements[0], readCall, types.GetResolvedSignature(readCall), ""},
		{
			"genuine void",
			statements[0],
			call(4),
			types.GetResolvedSignature(call(4)),
			"read's T = void (read from the signature)",
		},
		{
			"foreign overload",
			statements[2],
			call(5),
			types.GetResolvedSignature(call(5)),
			"overload's T = void (read from the signature)",
		},
		{
			"exact target with nil mapper",
			statements[0],
			readCall,
			&withoutMapper,
			"read's T = void (read from the signature)",
		},
		// Production function calls reject missing signatures before this judgment (lowering_generic.go).
		{"nil resolved signature", statements[0], readCall, nil, "read's T = void (read from the signature)"},
	} {
		// Not parallel: these subtests share the parent's checker lease and its lowering's diagnostic memo,
		// genericVoidVerdicts, which each one resets.
		test.Run(probe.name, func(test *testing.T) {
			lowering.genericVoidVerdicts = nil
			target := types.GetSignatureFromDeclaration(probe.declaration)
			refuseGenericVoidReadsError := lowering.refuseGenericVoidReads(
				probe.call,
				probe.declaration,
				nil,
				target,
				probe.resolved,
			)
			if probe.want == "" {
				if refuseGenericVoidReadsError != nil {
					test.Fatalf("known nonvoid binder: %v", refuseGenericVoidReadsError)
				}
				return
			}
			var refused *Refused
			if !errors.As(refuseGenericVoidReadsError, &refused) || !strings.Contains(refused.What, probe.want) ||
				!strings.HasSuffix(refused.What, "as a returned value") {
				test.Fatalf("want %q preserved at the returned read, got %v", probe.want, refuseGenericVoidReadsError)
			}
		})
	}
}

func TestGenericVoidReadbackLeavesBodyJudgments(test *testing.T) {
	test.Parallel()
	const mixed = `
function combine<T extends {}>(xs: T | T[] | undefined, ys: T | T[] | undefined): T | T[] | undefined {
    if (xs === undefined) return ys;
    return xs;
}
const out = combine<number>([2, 3], 1);
if (out !== undefined && Array.isArray(out)) {
    for (const item of out) console.log(String(item));
}
`
	_, lowerSourceAsError := lowerSourceAs(test, mixed, ".ts")
	var pending *NotYet
	if !errors.As(lowerSourceAsError, &pending) || pending.What != "a function returning T | T[] | undefined" {
		test.Fatalf("want the existing return layout judgment after the nonvoid readback, got %v", lowerSourceAsError)
	}
	const genuine = `
function first<T>(items: T[] | undefined): unknown {
    if (items === undefined) return undefined;
    return items[0];
}
const hidden: () => void = () => 42;
const items = [1].map(hidden);
console.log(String(first<void>(items)));
`
	_, lowerSourceAsError = lowerSourceAs(test, genuine, ".ts")
	var refused *Refused
	if !errors.As(lowerSourceAsError, &refused) ||
		!strings.HasPrefix(
			refused.What,
			"a generic instantiated at void whose body reads the value: first's T = void, read at ",
		) ||
		!strings.HasSuffix(refused.What, "through an element read whose value is read as a returned value") {
		test.Fatalf("want the existing genuine void refusal, got %v", lowerSourceAsError)
	}
}

func TestGenericVoidReadbackRequiresClosedBinding(test *testing.T) {
	test.Parallel()
	for _, probe := range []struct {
		name, binder, local string
		want                bool
	}{
		{"anonymous field", "{ payload: U }", "", false},
		{"call parameter", "(value: U) => void", "", false},
		{"call result", "() => U", "", false},
		{"index value", "{ [key: string]: U }", "", false},
		{"local interface capture", "Box", "interface Box { payload: U }", false},
		{"number", "number", "", true},
		{"closed field", "{ payload: number }", "", true},
		{"signature constraint captures outer", "<V extends U>(value: V) => V", "", false},
		{"signature default captures outer", "<V = U>() => V", "", false},
		{"signature receiver captures outer", "(this: U) => number", "", false},
		{"closed inner generic", "<V>(value: V) => V", "", true},
		{"recursive open", "Loop", "type Loop = { next?: Loop; payload: U }", false},
		{"recursive closed", "Loop", "type Loop = { next?: Loop; payload: number }", true},
		{"void field", "{ payload: void }", "", false},
		{"void array", "void[]", "", false},
		{"closed receiver", "(this: number) => number", "", true},
		{"closed constraint", "<V extends number>(value: V) => V", "", true},
		{"closed signature", "(value: number) => string", "", true},
		{"project reference", "ProjectReference", "", true},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			source := `
function read<T>(values: T | T[] | undefined): T | T[] | undefined {
    if (values === undefined) return undefined;
    return values;
}
interface ProjectReference { readonly path: string; }
function outer<U>() {
    ` + probe.local + `
    const result = read<` + probe.binder + `>([]);
}
`
			file := writeAgreementSource(test, "main.ts", source)
			program, loadError := load.Load([]string{file})
			if loadError != nil {
				test.Fatal(loadError)
			}
			entry := program.Files()[0]
			types, release := program.Checker(test.Context(), entry)
			defer release()
			declaration := entry.Statements.Nodes[0]
			body := entry.Statements.Nodes[2].Body().AsBlock().Statements.Nodes
			statement := body[len(body)-1].AsVariableStatement()
			call := statement.DeclarationList.AsVariableDeclarationList().Declarations.Nodes[0].Initializer()
			target, resolved := types.GetSignatureFromDeclaration(declaration), types.GetResolvedSignature(call)
			lowering := &lowering{checker: types, program: program}
			if resolved == nil || resolved.Target() != target || !lowering.signatureReachesVoid(target, resolved) {
				test.Fatal("expected an exact target and active fallback")
			}
			binder := types.GetTypeAtLocation(declaration.TypeParameters()[0].Name())
			if actual := lowering.genericVoidProvenNonvoid(
				declaration,
				binder,
				target,
				resolved,
			); actual != probe.want {
				test.Fatalf("binding %s: proven nonvoid = %t, want %t", probe.binder, actual, probe.want)
			}
		})
	}
}

func TestGenericVoidSelectedOverload(test *testing.T) {
	test.Parallel()
	const source = `
interface B {value: number}
interface Files<T> {kind: "files"; item: T; close: () => void}
interface Config<T> {kind: "config"; item: T; close: () => void}
function watch<T extends B>(host: Files<T>): number;
function watch<T extends B>(host: Config<T>): number;
function watch<T extends B>(host: Files<T> | Config<T>%s): number {
    const {item} = host;
    return item.value;
}
const item: B = {value:42};
const config: Config<B> = {kind:"config", item, close:()=>{}};
console.log(String(watch(config)));
`
	for _, row := range []struct{ name, extra string }{
		{"matching", ""},
		{"extra optional parameter", ", unused?: number"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			path := writeAgreementSource(test, "main.ts", strings.Replace(source, "%s", row.extra, 1))
			program := agreeEntry(test, path, nil, 0, nil, nil)
			binary := filepath.Join(test.TempDir(), "native")
			if buildError := native.Build(
				native.C(program),
				binary,
				native_runtime.Options{Sanitize: true},
			); buildError != nil {
				test.Fatal(buildError)
			}
			command := exec.CommandContext(test.Context(), binary)
			command.Env = toolchain.Environment("ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
			output, combinedOutputError := command.CombinedOutput()
			if combinedOutputError != nil || string(output) != "42\n" {
				test.Fatalf("sanitized native: output %q, error %v", output, combinedOutputError)
			}
		})
	}
}

func TestGenericVoidSelectedOverloadFallback(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name, overloadConstraint, implementationConstraint, handler, annotation, value, stdout string
	}{
		{"void", "", "", "T", "void", "undefined", "undefined\n"},
		{
			"different constraint",
			" extends B",
			" extends {}",
			"T",
			"Narrow",
			"{ value: 42, label: 'value' }",
			"[object Object]\n",
		},
		{
			"incompatible parameter",
			" extends B",
			" extends B",
			"B",
			"Narrow",
			"{ value: 42, label: 'value' }",
			"[object Object]\n",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			source := `
interface B { value: number }
interface Narrow extends B { label: string }
interface Files<T> { files: T; close: () => void }
interface Config<T> { item: T; handle: (x: T) => void }
interface ImplementationConfig<T> { item: T; handle: (x: ` + row.handler + `) => void }
function watch<T` + row.overloadConstraint + `>(host: Files<T>): string;
function watch<T` + row.overloadConstraint + `>(host: Config<T>): string;
function watch<T` + row.implementationConstraint + `>(host: Files<T> | ImplementationConfig<T>): string {
    if ("item" in host) { const {item} = host; return String(item); }
    const {files} = host;
    return String(files);
}
const config: Config<` + row.annotation + `> = { item: ` + row.value + `, handle: () => {} };
const result = watch(config);
console.log(result);
`
			file := writeAgreementSource(test, "main.ts", source)
			if got := runAgreementNode(test, file); got.code != 0 || string(got.stdout) != row.stdout {
				test.Fatalf("source Node: exit %d, stdout %q, stderr %q", got.code, got.stdout, got.stderr)
			}
			program, loadError := load.Load([]string{file})
			if loadError != nil {
				test.Fatal(loadError)
			}
			entry := program.Files()[0]
			types, release := program.Checker(test.Context(), entry)
			defer release()
			statements := entry.Statements.Nodes
			declaration := statements[7]
			call := statements[9].AsVariableStatement().DeclarationList.AsVariableDeclarationList().
				Declarations.Nodes[0].Initializer()
			target, resolved := types.GetSignatureFromDeclaration(declaration), types.GetResolvedSignature(call)
			if resolved == nil || resolved.Target() == nil || resolved.Target().Declaration() != statements[6] {
				test.Fatal("expected the second overload")
			}
			lowering := &lowering{checker: types, program: program}
			// Probe the call's binder and void check directly. Overload layout
			// checks can decline a fixture before this check runs.
			bound := lowering.instanceTypes(declaration, target, resolved)
			checked := lowering.genericVoidCallBindings(declaration, target, resolved, bound)
			refuseGenericVoidReadsError := lowering.refuseGenericVoidReads(call, declaration, checked, target, resolved)
			var refused *Refused
			if !errors.As(refuseGenericVoidReadsError, &refused) || !strings.HasPrefix(
				refused.What,
				"a generic instantiated at void whose body reads the value: watch's T = void (read from the signature)",
			) {
				test.Fatalf("want the existing void refusal, got %v", refuseGenericVoidReadsError)
			}
		})
	}
}
