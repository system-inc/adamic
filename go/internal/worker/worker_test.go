package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
)

func write(test *testing.T, path, text string) {
	test.Helper()
	if writeError := os.WriteFile(path, []byte(text), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

func node(test *testing.T, worker, requests string, oracle bool, source ...string) (string, string) {
	test.Helper()
	arguments := []string{"--disable-warning=ExperimentalWarning", "run.mjs", worker, requests}
	if oracle {
		arguments = append(arguments, "--oracle-runtime")
	}
	command := exec.Command("node", arguments...)
	if oracle && len(source) != 0 {
		command.Env = append(os.Environ(), jsonTypesEnvironment(test, source[0])...)
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if runError := command.Run(); runError != nil {
		test.Fatalf("Node: %v\nstdout: %s\nstderr: %s", runError, &stdout, &stderr)
	}
	return stdout.String(), stderr.String()
}

type response struct {
	Status  int         `json:"status"`
	Headers [][2]string `json:"headers"`
	Body    string      `json:"body"`
}

func responses(test *testing.T, text string) []response {
	test.Helper()
	var result []response
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		var value response
		if decodeError := json.Unmarshal([]byte(line), &value); decodeError != nil {
			test.Fatal(decodeError)
		}
		result = append(result, value)
	}
	return result
}

func header(result response, name string) string {
	for _, field := range result.Headers {
		if field[0] == name {
			return field[1]
		}
	}
	return ""
}

// TestWorkerModulesMatchSourceResponses runs the public command, then the same bridge over untouched source.
// Explicit expectations hold the shared bridge itself to the platform contract.
func TestWorkerModulesMatchSourceResponses(test *testing.T) {
	test.Parallel()
	binary := workerCompilerProduct(test, activeMutation(test), false)
	// This lists the whole folder, so a file added or removed there moves the key.
	// Reads paths: go/internal/worker/testdata/*
	fixtures, globError := filepath.Glob("testdata/*.a")
	if globError != nil {
		test.Fatal(globError)
	}
	for _, fixture := range fixtures {
		name := strings.TrimSuffix(filepath.Base(fixture), ".a")
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			directory := filepath.Join(test.TempDir(), "compiled")
			command := exec.Command(binary, "worker", fixture, "--out", directory)
			output, combinedOutputError := command.CombinedOutput()
			if name == "wrong" {
				if combinedOutputError == nil {
					test.Fatal("accepted handle returning string")
				}
				for _, part := range []string{
					"refused:",
					"found handle:",
					"=> string",
					"fix:",
					"import type { HttpRequest, HttpResponse }",
				} {
					if !strings.Contains(string(output), part) {
						test.Fatalf("missing refusal %q: %s", part, output)
					}
				}
				if _, statError := os.Stat(directory); !os.IsNotExist(statError) {
					test.Fatalf("refusal wrote output: %v", statError)
				}
				return
			}
			if combinedOutputError != nil {
				test.Fatalf("adamic worker: %v\n%s", combinedOutputError, output)
			}
			configuration, readError := os.ReadFile(filepath.Join(directory, "wrangler.toml"))
			if readError != nil {
				test.Fatal(readError)
			}
			wantConfiguration := fmt.Sprintf(
				"name = %q\nmain = \"worker.mjs\"\ncompatibility_date = \"2026-10-07\"\n",
				name,
			)
			if string(configuration) != wantConfiguration {
				test.Fatalf("configuration: %s", configuration)
			}
			entries, readDirectoryError := os.ReadDir(directory)
			if readDirectoryError != nil || len(entries) != 4 {
				test.Fatalf("want exactly four generated files: %v, %v", entries, readDirectoryError)
			}
			source, absoluteSourceError := filepath.Abs(fixture)
			if absoluteSourceError != nil {
				test.Fatal(absoluteSourceError)
			}
			requests, absoluteRequestsError := filepath.Abs(strings.TrimSuffix(fixture, ".a") + ".jsonl")
			if absoluteRequestsError != nil {
				test.Fatal(absoluteRequestsError)
			}
			oracleDirectory := test.TempDir()
			// Only the handler import changes. The bridge bytes otherwise stay identical.
			bridge, readError := os.ReadFile(filepath.Join(directory, "worker.mjs"))
			if readError != nil {
				test.Fatal(readError)
			}
			write(
				test,
				filepath.Join(oracleDirectory, "worker.mjs"),
				strings.Replace(string(bridge), `"./handler.mjs"`, fmt.Sprintf("%q", source), 1),
			)
			runtime, absoluteRuntimeError := filepath.Abs("../../tests/oracle/node/adamic.mjs")
			if absoluteRuntimeError != nil {
				test.Fatal(absoluteRuntimeError)
			}
			write(test, filepath.Join(oracleDirectory, "adamic.mjs"), fmt.Sprintf("export * from %q;\n", runtime))
			actual, stderr := node(test, filepath.Join(directory, "worker.mjs"), requests, false)
			expected, oracleStderr := node(test, filepath.Join(oracleDirectory, "worker.mjs"), requests, true, source)
			if actual != expected || stderr != oracleStderr {
				test.Fatalf(
					"oracle mismatch\ncompiled: %s\nsource: %s\ncompiled stderr: %s\nsource stderr: %s",
					actual,
					expected,
					stderr,
					oracleStderr,
				)
			}
			results := responses(test, actual)
			switch name {
			case "echo":
				if len(results) != 3 {
					test.Fatalf("response count: %d", len(results))
				}
				bodies := []string{
					"1\nGET\nhttps://worker.test/a%2Fb/%E4%B8%96?z=last&a=one+two&a=%E4%B8%96%F0%9F%8C%8D&empty=&bad=%FF\n/a%2Fb/%E4%B8%96\nquery:\nz=last\na=one two\na=世🌍\nempty=\nbad=�\nheaders:\na-first=first\nx-repeated=one, two\nbody:\n",
					"1\nPOST\nhttps://worker.test/echo?q=%252F\n/echo\nquery:\nq=%2F\nheaders:\ncontent-type=text/plain\nbody:\nhéllo 世界 🌍\n",
					"1\nPOST\nhttps://worker.test/empty\n/empty\nquery:\nheaders:\ncontent-type=text/plain;charset=UTF-8\nbody:\n",
				}
				for index, result := range results {
					if result.Status != 200 || result.Body != bodies[index] {
						test.Fatalf("echo %d: %#v\nwant body %q", index, result, bodies[index])
					}
					if header(result, "x-order") != "first, second" || header(result, "x-last") != "last" {
						test.Fatalf("header append order: %v", result.Headers)
					}
				}
			case "routing":
				if len(results) != 3 ||
					results[0].Status != 404 ||
					results[0].Body != "not found" ||
					results[1].Status != 405 ||
					header(results[1], "allow") != "GET" ||
					results[2].Status != 200 ||
					results[2].Body != "hello" {
					test.Fatalf("routing: %v", results)
				}
			case "panic":
				if len(results) != 4 ||
					results[0].Status != 500 ||
					results[0].Body != "internal error" ||
					results[1].Status != 200 ||
					results[1].Body != "7:228,184,150,240,159,140,141" ||
					results[2].Status != 500 ||
					results[3].Status != 200 ||
					results[3].Body != "0:" {
					test.Fatalf("panic and recovery: %v", results)
				}
				if stderr != "route exploded\nRangeError: utf8At index -1 is not a byte of a text of 0 bytes\n" {
					test.Fatalf("panic stderr: %q", stderr)
				}
			case "decode_json":
				want := []string{
					"new:2:-",
					"one:0:hello",
					"at $: missing field count",
					"at $.name: expected string, found number",
					"invalid JSON at line 1 column 15: expected object key",
				}
				if len(results) != len(want) {
					test.Fatalf("decode response count: %d", len(results))
				}
				for index, body := range want {
					status := 400
					if index < 2 {
						status = 200
					}
					if results[index].Body != body || results[index].Status != status {
						test.Fatalf("decode %d: %v", index, results[index])
					}
				}
			case "compute":
				if len(results) != 2 ||
					results[0].Status != 200 ||
					!strings.HasPrefix(results[0].Body, "/compute:") ||
					!strings.HasPrefix(results[1].Body, "/compute%2Fagain:") {
					test.Fatalf("compute: %v", results)
				}
			}
			test.Logf("source and compiled responses identical (%d requests)", len(results))
		})
	}
}

func TestSignature(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name, source string
		accepted     bool
	}{
		{
			"valid",
			"import type { HttpRequest, HttpResponse } from 'adamic/http'; export function handle(request: HttpRequest): HttpResponse { return { status: 200, headers: [], body: request.path }; }",
			true,
		},
		{
			"aliases",
			"import type { HttpRequest as Request, HttpResponse as Response } from 'adamic/http'; function route(request: Request): Response { return { status: 200, headers: [], body: request.path }; } export { route as handle };",
			true,
		},
		{
			"string",
			"import type { HttpRequest } from 'adamic/http'; export function handle(request: HttpRequest): string { return request.path; }",
			false,
		},
		{"missing", "export function other(): string { return ''; }", false},
		{
			"unexported",
			"import type { HttpRequest, HttpResponse } from 'adamic/http'; function handle(request: HttpRequest): HttpResponse { return { status: 200, headers: [], body: '' }; }",
			false,
		},
		{
			"lookalike",
			"import type { HttpResponse } from 'adamic/http'; interface HttpRequest { readonly path: string } export function handle(request: HttpRequest): HttpResponse { return { status: 200, headers: [], body: request.path }; }",
			false,
		},
		{
			"response lookalike",
			"import type { HttpRequest } from 'adamic/http'; interface HttpResponse { readonly status: number; readonly headers: readonly { readonly name: string; readonly value: string }[]; readonly body: string } export function handle(request: HttpRequest): HttpResponse { return { status: 200, headers: [], body: request.path }; }",
			false,
		},
		{
			"optional",
			"import type { HttpRequest, HttpResponse } from 'adamic/http'; export function handle(request?: HttpRequest): HttpResponse { return { status: 200, headers: [], body: '' }; }",
			false,
		},
		{
			"extra",
			"import type { HttpRequest, HttpResponse } from 'adamic/http'; export function handle(request: HttpRequest, other: string): HttpResponse { return { status: 200, headers: [], body: other }; }",
			false,
		},
		{
			"generic",
			"import type { HttpRequest, HttpResponse } from 'adamic/http'; export function handle<T>(request: HttpRequest): HttpResponse { return { status: 200, headers: [], body: '' }; }",
			false,
		},
		{
			"async",
			"import type { HttpRequest, HttpResponse } from 'adamic/http'; export async function handle(request: HttpRequest): Promise<HttpResponse> { return { status: 200, headers: [], body: '' }; }",
			true,
		},
	}
	for _, fixture := range cases {
		test.Run(fixture.name, func(test *testing.T) {
			test.Parallel()
			path := filepath.Join(test.TempDir(), "entry.a")
			write(test, path, fixture.source)
			program, loadError := load.Load([]string{path})
			if loadError != nil {
				test.Fatal(loadError)
			}
			checkSignatureError := CheckSignature(context.Background(), program)
			if (checkSignatureError == nil) != fixture.accepted {
				test.Fatalf("accepted=%t: %v", fixture.accepted, checkSignatureError)
			}
			if checkSignatureError != nil && (!strings.Contains(checkSignatureError.Error(), "found ") ||
				!strings.Contains(checkSignatureError.Error(), "fix:")) {
				test.Fatalf("unhelpful refusal: %v", checkSignatureError)
			}
		})
	}
}

func TestRefusalPreservesOutput(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	write(test, filepath.Join(directory, "handler.mjs"), "sentinel")
	if buildError := Build("testdata/wrong.a", directory); buildError == nil {
		test.Fatal("accepted string handler")
	}
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil || len(entries) != 1 {
		test.Fatalf("refusal changed directory: %v %v", entries, readDirectoryError)
	}
	contents, readError := os.ReadFile(filepath.Join(directory, "handler.mjs"))
	if readError != nil {
		test.Fatal(readError)
	}
	if string(contents) != "sentinel" {
		test.Fatalf("refusal overwrote handler: %s", contents)
	}
}

func TestWorkerRuntimePreservesUtf8AndRefusesIo(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	if buildError := Build("testdata/panic.a", directory); buildError != nil {
		test.Fatal(buildError)
	}
	runtime := filepath.Join(directory, "adamic.mjs")
	script := `
import assert from 'node:assert/strict';
const oldBuffer = Buffer;
const runtime = await import(process.argv[1]);
const texts = ['', 'ascii', 'héllo 世界 🌍', '\ud800', '\udfff', 'a\ud800b', '\ud800\udfff', ''];
// Buffer is the oracle's independent UTF-8 witness.
for (const text of texts) {
 const bytes = oldBuffer.from(text, 'utf8');
 assert.equal(runtime.utf8ByteLength(text), bytes.length);
 for (let index = 0; index < bytes.length; index++) assert.equal(runtime.utf8At(text, index), bytes[index]);
 for (const index of [-1, bytes.length, 0.5, NaN, Infinity, -Infinity]) {
  assert.throws(() => runtime.utf8At(text, index), error => error instanceof runtime.AdamicPanic &&
   error.message === ` +
		"`RangeError: utf8At index ${index} is not a byte of a text of ${bytes.length} bytes`" +
		`);
 }
}
for (const name of ['readTextFile', 'readBinaryFile', 'writeTextFile', 'readDirectory', 'fileStatus', 'programArguments']) {
 assert.throws(() => runtime[name](), error => error instanceof runtime.AdamicPanic && error.message === name + ': not available on Workers');
}
globalThis.Buffer = undefined;
globalThis.process = undefined;
assert.equal(runtime.utf8ByteLength('世🌍'), 7);
assert.throws(() => runtime.panic('still alive'), runtime.AdamicPanic);
assert.equal(runtime.utf8At('abc', 0), 97);
`
	command := exec.Command("node", "--input-type=module", "-e", script, runtime)
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("runtime: %v\n%s", combinedOutputError, output)
	}
	for _, name := range []string{"handler.mjs", "adamic.mjs", "worker.mjs"} {
		source, readError := os.ReadFile(filepath.Join(directory, name))
		if readError != nil {
			test.Fatal(readError)
		}
		if forbidden := workersUnavailable(source); forbidden != "" {
			test.Fatalf("%s uses Workers-unavailable %s", name, forbidden)
		}
	}
}

func TestBridgeRethrows(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	write(test, filepath.Join(directory, "worker.mjs"), Bridge("./handler.mjs"))
	write(test, filepath.Join(directory, "adamic.mjs"), "export class AdamicPanic extends Error {}")
	write(
		test,
		filepath.Join(directory, "handler.mjs"),
		"export const bug = new Error('compiler bug'); export function handle() { throw bug; }",
	)
	script := `import assert from 'node:assert/strict'; const {default: worker} = await import(process.argv[1]); const {bug} = await import(process.argv[2]); await assert.rejects(worker.fetch(new Request('https://worker.test/')), error => error === bug);`
	command := exec.Command(
		"node",
		"--input-type=module",
		"-e",
		script,
		filepath.Join(directory, "worker.mjs"),
		filepath.Join(directory, "handler.mjs"),
	)
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("bridge bug propagation: %v\n%s", combinedOutputError, output)
	}
}

func TestEntryExports(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	write(
		test,
		filepath.Join(directory, "dependency.a"),
		`export function dependency(): string { return 'dependency'; }`,
	)
	entry := filepath.Join(directory, "entry.a")
	write(test, entry, `
import { dependency } from './dependency.a';
import type { HttpRequest, HttpResponse } from 'adamic/http';
let starts = 0;
starts += 1;
export function handle(request: HttpRequest): HttpResponse { return { status: 200, headers: [], body: dependency() + request.path }; }
export function renamed(): string { return dependency(); }
export interface Hidden { readonly value: string }
export function café(): string { return 'unicode'; }
export const arrow = (value: number): number => value + starts;
`)
	output := filepath.Join(directory, "output")
	if buildError := Build(entry, output); buildError != nil {
		test.Fatal(buildError)
	}
	script := `import assert from 'node:assert/strict'; const module = await import(process.argv[1]); const again = await import(process.argv[1]); assert.equal(module, again); assert.deepEqual(Object.keys(module).sort(), ['arrow', 'café', 'handle', 'renamed']); assert.equal(module.arrow(4), 5); assert.equal(module.café(), 'unicode'); assert.equal(module.renamed(), 'dependency'); assert.equal(module.handle({path: '/path'}).body, 'dependency/path');`
	command := exec.Command("node", "--input-type=module", "-e", script, filepath.Join(output, "handler.mjs"))
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("entry exports: %v\n%s", combinedOutputError, output)
	}
}

func TestGenericExportRefused(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	entry := filepath.Join(directory, "entry.a")
	write(test, entry, `import type { HttpRequest, HttpResponse } from 'adamic/http';
export function handle(request: HttpRequest): HttpResponse { return {status: 200, headers: [], body: ''}; }
export function identity<T>(value: T): T { return value; }`)
	output := filepath.Join(directory, "output")
	buildError := Build(entry, output)
	if buildError == nil || !strings.Contains(buildError.Error(), "exported generic function identity") {
		test.Fatalf("generic export was silently lost: %v", buildError)
	}
	if _, statError := os.Stat(output); !os.IsNotExist(statError) {
		test.Fatalf("refusal wrote output: %v", statError)
	}
}

// An export lowering doesn't keep would vanish from the Worker's module, so each kind is refused by name, at
// its site, before anything is written. Mutant: refuseDroppedExports's call removed, and every case builds.
func TestDroppedExportRefused(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		name, source, refusal string
	}{
		{"class", "export class Counter { count = 0; }", "entry.a:3:14: refused: worker export Counter is a class,"},
		{
			"const",
			"export const limit = 3;",
			"entry.a:3:14: refused: worker export limit is a const value that isn't a closure,",
		},
		{
			"let",
			"export let label = 'worker';",
			"entry.a:3:12: refused: worker export label is a let value that isn't a closure,",
		},
		{"enum", "export enum Mode { Plain, Fancy }", "entry.a:3:13: refused: worker export Mode is an enum,"},
		{
			"namespace",
			"export namespace Limits { export const most = 3; }",
			"entry.a:3:18: refused: worker export Limits is a namespace,",
		},
		{
			"alias",
			"const most = 3;\nexport { most as ceiling };",
			"entry.a:3:7: refused: worker export ceiling is a const value that isn't a closure,",
		},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			directory := test.TempDir()
			entry := filepath.Join(directory, "entry.a")
			write(
				test,
				entry,
				"import type { HttpRequest, HttpResponse } from 'adamic/http';\n"+
					"export function handle(request: HttpRequest): HttpResponse "+
					"{ return {status: 200, headers: [], body: ''}; }\n"+
					testCase.source+
					"\n",
			)
			output := filepath.Join(directory, "output")
			buildError := Build(entry, output)
			if buildError == nil || !strings.Contains(buildError.Error(), testCase.refusal) {
				test.Fatalf("want %q, got %v", testCase.refusal, buildError)
			}
			if _, statError := os.Stat(output); !os.IsNotExist(statError) {
				test.Fatalf("refusal wrote output: %v", statError)
			}
		})
	}
}

// A type-only export has no value in the source's module either, so it builds and the module leaves it out.
func TestTypeOnlyExportsBuild(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	write(test, filepath.Join(directory, "shapes.a"), `export interface Shape { readonly sides: number }`)
	entry := filepath.Join(directory, "entry.a")
	write(test, entry, `import type { HttpRequest, HttpResponse } from 'adamic/http';
export function handle(request: HttpRequest): HttpResponse { return {status: 200, headers: [], body: ''}; }
export interface Point { readonly x: number }
export type Label = string;
export type { Shape } from './shapes.a';
export namespace Kinds { export type Kind = 'Plain' | 'Fancy'; }
`)
	output := filepath.Join(directory, "output")
	if buildError := Build(entry, output); buildError != nil {
		test.Fatal(buildError)
	}
	script := `import assert from 'node:assert/strict'; const module = await import(process.argv[1]); assert.deepEqual(Object.keys(module), ['handle']);`
	command := exec.Command("node", "--input-type=module", "-e", script, filepath.Join(output, "handler.mjs"))
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("type-only exports: %v\n%s", combinedOutputError, output)
	}
}
