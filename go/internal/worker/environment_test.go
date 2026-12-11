package worker

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

func TestWorkerEnvironmentContract(test *testing.T) {
	test.Parallel()
	const prefix = "import type {HttpRequest,HttpResponse,HttpField} from 'adamic/http';\n"
	const fix = "; found an unsupported environment contract\n  fix: use a program-declared interface with required readonly string properties"
	cases := []struct{ name, decl, parameterType, field, reason string }{
		{"valid", "interface Environment { readonly ZONE: string; readonly GREETING: string }", "Environment", "", ""},
		{"empty", "interface Environment {}", "Environment", "", ""},
		{"own-alias", "interface Own { readonly ZONE: string } type Environment = Own;", "Environment", "", ""},
		{
			"merged",
			"interface Environment { readonly ZONE: string } interface Environment { readonly GREETING: string }",
			"Environment",
			"",
			"",
		},
		{
			"inherited",
			"interface Base { readonly ZONE: string } interface Environment extends Base { readonly GREETING: string }",
			"Environment",
			"",
			"",
		},
		{"mutable", "interface Environment { BAD: string }", "Environment", "BAD", "must be readonly"},
		{
			"number",
			"interface Environment { readonly BAD: number }",
			"Environment",
			"BAD",
			"must have type exactly string",
		},
		{
			"undefined",
			"interface Environment { readonly BAD: string | undefined }",
			"Environment",
			"BAD",
			"must have type exactly string",
		},
		{
			"object",
			"interface Environment { readonly BAD: {value: string} }",
			"Environment",
			"BAD",
			"must have type exactly string",
		},
		{
			"literal-string",
			"interface Environment { readonly BAD: 'fixed' }",
			"Environment",
			"BAD",
			"must have type exactly string",
		},
		{
			"optional",
			"interface Environment { readonly BAD?: string }",
			"Environment",
			"BAD",
			"must be required, not optional",
		},
		{
			"index",
			"interface Environment { readonly [key: string]: string }",
			"Environment",
			"[index]",
			"index signatures are not supported",
		},
		{
			"method",
			"interface Environment { BAD(): string }",
			"Environment",
			"BAD",
			"must be a data property, not a method or accessor",
		},
		{
			"any-field",
			"interface Environment { readonly BAD: any }",
			"Environment",
			"BAD",
			"must have type exactly string",
		},
		{
			"unknown-field",
			"interface Environment { readonly BAD: unknown }",
			"Environment",
			"BAD",
			"must have type exactly string",
		},
		{"any", "", "any", "environment", "type must be a program-declared interface"},
		{"unknown", "", "unknown", "environment", "type must be a program-declared interface"},
		{"inline", "", "{readonly ZONE: string}", "environment", "type must be a program-declared interface"},
		{
			"generic-interface",
			"interface Environment<T> { readonly ZONE: T }",
			"Environment<string>",
			"environment",
			"generic interfaces are not supported",
		},
		{
			"generic-alias",
			"interface Own {readonly ZONE:string} type Environment<T> = Own;",
			"Environment<string>",
			"environment",
			"generic interfaces are not supported",
		},
		{
			"prelude-alias",
			"type Environment = HttpField;",
			"Environment",
			"environment",
			"type must be a program-declared interface",
		},
		{
			"library-alias",
			"type Environment = String;",
			"Environment",
			"environment",
			"type must be a program-declared interface",
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			for _, async := range []bool{false, true} {
				keyword, result := "", "HttpResponse"
				if async {
					keyword, result = "async ", "Promise<HttpResponse>"
				}
				path := filepath.Join(test.TempDir(), "entry.a")
				write(test, path, prefix+
					testCase.decl+
					"\nexport "+
					keyword+
					"function handle(request: HttpRequest, environment: "+
					testCase.parameterType+
					"): "+
					result+
					" { return {status:200,headers:[],body:request.path}; }")
				program, loadError := load.Load([]string{path})
				if loadError != nil {
					test.Fatal(loadError)
				}
				types, release := program.Checker(context.Background(), program.Files()[0])
				_, _, checkedWorkerEnvironmentError := checkedWorkerEnvironment(types, program)
				release()
				if (checkedWorkerEnvironmentError == nil) != (testCase.reason == "") {
					test.Fatalf(
						"environment contract accepted=%t: %v",
						testCase.reason == "",
						checkedWorkerEnvironmentError,
					)
				}
				if testCase.reason != "" {
					want := fmt.Sprintf("worker: refused environment field %q: %s", testCase.field, testCase.reason) +
						fix
					if checkedWorkerEnvironmentError.Error() != want {
						test.Fatalf("environment diagnostic: got %v; want %s", checkedWorkerEnvironmentError, want)
					}
				}
				test.Logf("async=%t: %v", async, checkedWorkerEnvironmentError)
			}
		})
	}
}

func TestWorkerEnvironmentParameterExclusions(test *testing.T) {
	test.Parallel()
	const prefix = "import type {HttpRequest,HttpResponse} from 'adamic/http'; interface Environment {readonly ZONE:string}\n"
	for _, source := range []string{
		"export function handle(request:HttpRequest, environment:Environment, third:string):HttpResponse {return {status:200,headers:[],body:request.path}}",
		"export function handle<T>(request:HttpRequest, environment:Environment):HttpResponse {return {status:200,headers:[],body:request.path}}",
		"export function handle(request:HttpRequest, environment?:Environment):HttpResponse {return {status:200,headers:[],body:request.path}}",
		"export function handle(request:HttpRequest, environment:Environment={ZONE:'x'}):HttpResponse {return {status:200,headers:[],body:request.path}}",
		"export function handle(request:HttpRequest, ...environment:Environment[]):HttpResponse {return {status:200,headers:[],body:request.path}}",
	} {
		path := filepath.Join(test.TempDir(), "entry.a")
		write(test, path, prefix+source)
		program, loadError := load.Load([]string{path})
		if loadError != nil {
			test.Fatal(loadError)
		}
		var checkSignatureError error
		if checkSignatureError = CheckSignature(
			context.Background(),
			program,
		); checkSignatureError == nil || !strings.Contains(checkSignatureError.Error(), "environment: Environment") {
			test.Fatalf("environment parameter exclusion: %v", checkSignatureError)
		}
		test.Log(checkSignatureError)
	}
}

func TestWorkerEnvironmentFieldOrder(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "entry.a")
	write(
		test,
		path,
		"import type {HttpRequest,HttpResponse} from 'adamic/http'; interface Environment {readonly ZONE:string;readonly GREETING:string} export function handle(request:HttpRequest, environment:Environment):HttpResponse{return {status:200,headers:[],body:request.path}}",
	)
	program, loadError := load.Load([]string{path})
	if loadError != nil {
		test.Fatal(loadError)
	}
	types, release := program.Checker(context.Background(), program.Files()[0])
	defer release()
	fields, _, checkedWorkerEnvironmentError := checkedWorkerEnvironment(types, program)
	if checkedWorkerEnvironmentError != nil {
		test.Fatal(checkedWorkerEnvironmentError)
	}
	if !reflect.DeepEqual(fields, []string{"ZONE", "GREETING"}) {
		test.Fatalf("environment declaration order: %v", fields)
	}
	bridge, environmentBridgeError := environmentBridge("./handler.mjs", fields, false)
	if environmentBridgeError != nil {
		test.Fatal(environmentBridgeError)
	}
	if !strings.Contains(bridge, `const environmentFields = ["ZONE", "GREETING"];`) {
		test.Fatal("environment names not emitted in declaration order")
	}
}

func environmentBridgeNode(test *testing.T, async bool, names []string, handler, script string) {
	test.Helper()
	bridge, environmentBridgeError := environmentBridge("./handler.mjs", names, async)
	if environmentBridgeError != nil {
		test.Fatal(environmentBridgeError)
	}
	dir := test.TempDir()
	write(test, filepath.Join(dir, "worker.mjs"), bridge)
	write(test, filepath.Join(dir, "adamic.mjs"), "export class AdamicPanic extends Error {}\n")
	write(test, filepath.Join(dir, "handler.mjs"), handler)
	command := exec.CommandContext(
		test.Context(),
		"node",
		"--input-type=module",
		"-e",
		script,
		filepath.Join(dir, "worker.mjs"),
	)
	if out, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("environment bridge: %v\n%s", combinedOutputError, out)
	}
}
func TestEnvironmentBridgeProjectsDeclaredNames(test *testing.T) {
	test.Parallel()
	for _, async := range []bool{false, true} {
		environmentBridgeNode(
			test,
			async,
			[]string{"ZONE", "GREETING", "__proto__"},
			`let previous;export function handle(input,environment){if(previous===environment)throw new Error('environment reused');previous=environment;return {status:200,headers:[],body:JSON.stringify({keys:Object.keys(environment),ordinary:Object.getPrototypeOf(environment)===Object.prototype,proto:environment.__proto__})};}`,
			`import assert from 'node:assert/strict';const {default:worker}=await import(process.argv[1]);const env={GREETING:'hi',EXTRA:'SECRET_BINDING_f1d9',ZONE:'z'};Object.defineProperty(env,'__proto__',{value:'safe',enumerable:true});for(let i=0;i<2;i++){const response=await worker.fetch(new Request('https://worker.test/'),env);assert.equal(response.status,200);assert.deepEqual(JSON.parse(await response.text()),{keys:['ZONE','GREETING','__proto__'],ordinary:true,proto:'safe'});}`,
		)
	}
}
func TestEnvironmentBridgeRejectsBindingsPrivately(test *testing.T) {
	test.Parallel()
	for _, async := range []bool{false, true} {
		environmentBridgeNode(
			test,
			async,
			[]string{"ZONE", "GREETING"},
			`export let calls=0;export function handle(){calls++;return {status:200,headers:[],body:'handler reached'}}`,
			`import assert from 'node:assert/strict';const {default:worker}=await import(process.argv[1]);const handler=await import(new URL('./handler.mjs','file://'+process.argv[1]));const secret='SECRET_BINDING_72ad';for(const invalid of [undefined,827451,{token:secret}]){const logs=[];console.error=x=>logs.push(x);const env={ZONE:secret,EXTRA:secret};if(invalid!==undefined)env.GREETING=invalid;const response=await worker.fetch(new Request('https://worker.test/'),env);const body=await response.text();assert.equal(response.status,500);assert.equal(body,'internal error');assert.deepEqual(logs,['environment binding "GREETING" is missing or not a string']);assert.equal(handler.calls,0);assert(!body.includes(secret));assert(!logs.join('\n').includes(secret));}`,
		)
	}
}

func TestOneParameterAsyncBridgeTextIsUnchanged(test *testing.T) {
	test.Parallel()
	before, readError := os.ReadFile("testdata/sync-bridge.mjs")
	if readError != nil {
		test.Fatal(readError)
	}
	want := strings.Replace(string(before), "output = handle(input);", "output = await handle(input);", 1)
	got, asyncBridgeError := asyncBridge("./handler.mjs")
	if asyncBridgeError != nil || got != want {
		test.Fatalf("one-parameter async bridge bytes changed: %v", asyncBridgeError)
	}
}

func TestInitializeWasmBridgeRequiresExactlyOneExport(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		name, text string
		count      int
	}{
		{"missing", "// missing the export", 0},
		{"duplicate", "export default { }\nexport default { }", 2},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			text, initializeWasmBridgeError := initializeWasmBridge(testCase.text)
			want := fmt.Sprintf(
				"worker: refused Wasm bridge: expected exactly one %q, found %d; fix: restore the generated bridge export",
				"export default {",
				testCase.count,
			)
			if initializeWasmBridgeError == nil || initializeWasmBridgeError.Error() != want || text != "" {
				test.Fatalf(
					"Wasm bridge needle must fail closed: got %q, %v; want %s",
					text,
					initializeWasmBridgeError,
					want,
				)
			}
		})
	}
	if text, wasmBridgeError := wasmBridge(
		"./handler.mjs",
	); wasmBridgeError != nil || strings.Count(text, "initializeCrossing();") != 1 {
		test.Fatalf("valid Wasm bridge: %q, %v", text, wasmBridgeError)
	}
}
