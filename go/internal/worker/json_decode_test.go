package worker

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

var workerJsonDecodeMutants = []struct{ name, before, after string }{
	{
		"duplicate-first",
		"object[key] = value(depth + 1);",
		"const parsed = value(depth + 1); if (!Object.hasOwn(object, key)) object[key] = parsed;",
	},
	{"wrong-descriptor-cache", "workerDecodeWalkers.get(descriptor)", "workerDecodeWalkers.get(workerDecodeWalkers)"},
	{"skip-depth-scan", "if(!withinWorkerJsonDepth(text)) return parseWorkerJson(text);", ""},
	{"depth-128-accepted", "if(depth >= 128)", "if(depth >= 129)"},
	{"missing-required", "if(field.optional) continue;", "if(field.optional || name === 'required') continue;"},
	{
		"reject-extra",
		"const result = {};",
		"const result = {}; if (Object.keys(value).some(name => !fields.some(field => field.name === name))) workerJsonMismatch(expected, path, value);",
	},
	{"reword-error", "missing field ${name}", "required field ${name} is missing"},
	// Failure-path-only mutant; direct pin: TestWorkerDecodeJsonLazyScalarFailurePaths.
	{
		"lazy-scalar-index-plus-one",
		"index === undefined ? parentPath : `${parentPath}[${index}]`",
		"index === undefined ? parentPath : `${parentPath}[${index + 1}]`",
	},
}

// Only find prepared products here; every owned case makes fresh backend observations.
func runWorkerDecodeJsonShard(test *testing.T, shard int) {
	family := "TestWorkerDecodeJSON"
	if !workerJsonShardHasCases(family, shard) {
		return
	}
	for _, tool := range []string{"go", "clang", "node"} {
		if _, lookPathError := exec.LookPath(tool); lookPathError != nil {
			test.Fatalf("missing %s: %v", tool, lookPathError)
		}
	}
	if runError := exec.Command(
		"node",
		"--input-type=module",
		"-e",
		"import {stripTypeScriptTypes,registerHooks} from 'node:module'; if(typeof stripTypeScriptTypes !== 'function'||typeof registerHooks !== 'function') process.exit(1)",
	).Run(); runError != nil {
		test.Fatalf("missing Node 24 type stripping and module hooks: %v", runError)
	}
	// Reads: go/tests/oracle/testdata/json_*.a
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	jsonTypesPath := ""
	run := func(name string, arguments ...string) []byte {
		test.Helper()
		command := exec.CommandContext(test.Context(), name, arguments...)
		command.Dir = root
		if name == "node" {
			for index, argument := range arguments {
				// node.mjs loads adamic.mjs, which re-exports json_encode.mjs and json_decode.mjs.
				// Reads: go/tests/oracle/node/node.mjs
				// Reads: go/tests/oracle/node/adamic.mjs
				// Reads: go/tests/oracle/node/json_decode.mjs
				// Reads: go/tests/oracle/node/json_encode.mjs
				if argument == "go/tests/oracle/node/node.mjs" && index+1 < len(arguments) {
					if jsonTypesPath == "" {
						jsonTypesPath = jsonTypes(test)
					}
					command.Env = append(os.Environ(), "ADAMIC_JSON_TYPES="+jsonTypesPath)
				}
			}
		}
		stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
		if captureError != nil {
			test.Fatalf("%s %v: %v\nstdout: %s\nstderr: %s", name, arguments, captureError, stdout, stderr)
		}
		return stdout
	}
	fixtures, globError := filepath.Glob(filepath.Join(root, "go/tests/oracle/testdata/json_decode_*.a"))
	if globError != nil {
		test.Fatal(globError)
	}
	if len(fixtures) == 0 {
		test.Fatal("no decodeJson fixtures selected")
	}
	fixtures = append(fixtures, filepath.Join(root, "go/internal/worker/testdata/json_decode/fast_risks.a"))
	for _, fixture := range fixtures {
		if !workerJsonCaseOwns(family, shard, "fixture/"+filepath.Base(fixture)) {
			continue
		}
		// Not parallel: subtests share the parent's run, which sets jsonTypesPath on first use and fails the parent.
		test.Run(filepath.Base(fixture), func(test *testing.T) {
			directory := test.TempDir()
			source, readError := os.ReadFile(fixture)
			if readError != nil {
				test.Fatal(readError)
			}
			entry := filepath.Join(directory, "entry.a")
			write(test, entry, string(source)+
				"\nimport type { HttpRequest, HttpResponse } from 'adamic/http';\nexport function handle(request: HttpRequest): HttpResponse { return {status:200,headers:[],body:request.body}; }\n")
			generated := filepath.Join(directory, "worker")
			// Main's enumeration proof rejects these empty-object fixtures. Pin
			// that same NotYet on both targets rather than bypassing its rule.
			if name := filepath.Base(
				fixture,
			); name == "json_decode_empty_object.a" || name == "json_decode_coverage_empty.a" {
				compiler := workerCompilerProduct(test, nil, false)
				for _, commandArguments := range [][]string{
					{"worker", entry, "--out", generated},
					{"build", fixture, "-o", filepath.Join(directory, "native")},
				} {
					command := exec.Command(compiler, commandArguments...)
					command.Dir = root
					output, combinedOutputError := command.CombinedOutput()
					if combinedOutputError == nil ||
						!bytes.Contains(output, []byte("stage 0 can't lower Object.keys on a non-object yet")) {
						test.Fatalf(
							"want main's empty-object enumeration NotYet for %v: %v\n%s",
							commandArguments,
							combinedOutputError,
							output,
						)
					}
				}
				test.Log("Worker and native retain main's empty-object enumeration NotYet")
				return
			}
			product := workerJsonProduct(test, "decode/"+filepath.Base(fixture), false)
			generated = filepath.Join(directory, "generated")
			if copyFileSystemError := os.CopyFS(
				generated,
				os.DirFS(filepath.Join(product, "worker")),
			); copyFileSystemError != nil {
				test.Fatal(copyFileSystemError)
			}
			native := filepath.Join(product, "native")
			expected := run(native)
			oracle := run("node", "--disable-warning=ExperimentalWarning", "go/tests/oracle/node/node.mjs", fixture)
			actual := run("node", "go/internal/worker/json_decode_run.mjs", filepath.Join(generated, "handler.mjs"))
			if !bytes.Equal(expected, oracle) || !bytes.Equal(expected, actual) {
				test.Fatalf("native:\n%s\nNode:\n%s\nWorker:\n%s", expected, oracle, actual)
			}
			if filepath.Base(fixture) == "fast_risks.a" {
				// Exercise the same explicit risks through the original parser too.
				runtimePath := filepath.Join(generated, "adamic.mjs")
				runtime, readError := os.ReadFile(runtimePath)
				if readError != nil {
					test.Fatal(readError)
				}
				before := "const value = parseWorkerJsonFast(text);"
				if strings.Count(string(runtime), before) != 1 {
					test.Fatal("fast parser call target changed")
				}
				write(
					test,
					runtimePath,
					strings.Replace(string(runtime), before, "const value = parseWorkerJson(text);", 1),
				)
				legacy := run("node", "go/internal/worker/json_decode_run.mjs", filepath.Join(generated, "handler.mjs"))
				if !bytes.Equal(expected, legacy) {
					test.Fatalf("legacy parser differs from native:\nnative: %s\nlegacy: %s", expected, legacy)
				}
				test.Log(
					"explicit duplicates, depth and UTF-16 risks agree across legacy parser, fast path, native and Node source",
				)
			}
			test.Log("native, Node source and generated Worker output identical")
		})
	}

	inputs := workerJsonCorpusProduct(test, "decode", false)
	product := workerJsonProduct(test, "decode/corpus", false)
	native := filepath.Join(product, "native")
	for start := 0; start < 40000; start += 1000 {
		key := fmt.Sprintf("corpus/%05d", start)
		if !workerJsonCaseOwns(family, shard, key) {
			continue
		}
		// Not parallel: subtests share the parent's run, which sets jsonTypesPath on first use and fails the parent.
		test.Run(key, func(test *testing.T) {
			corpus := filepath.Join(inputs, fmt.Sprintf("%05d.json", start))
			offsets := workerJsonBlockOffsets(start)
			offset := workerJsonOffsetsArgument(offsets)
			var expected []byte
			var oracle []byte
			for _, original := range offsets {
				part := filepath.Join(inputs, fmt.Sprintf("part-%05d.json", original))
				position := strconv.Itoa(original)
				expected = append(expected, run(native, part, position)...)
				oracle = append(oracle, run(
					"node",
					"--disable-warning=ExperimentalWarning",
					"go/tests/oracle/node/node.mjs",
					"go/internal/worker/testdata/json_decode/native.a",
					part,
					position,
				)...)
			}
			if !bytes.Equal(expected, oracle) {
				test.Fatal("native corpus output differs from Node source")
			}

			if workerJsonProbe(family, key) {
				expected = append([]byte("planted wrong case\n"), expected...)
			}
			observations := filepath.Join(test.TempDir(), "expected.txt")
			if writeError := os.WriteFile(observations, expected, 0o600); writeError != nil {
				test.Fatal(writeError)
			}
			test.Log(string(run(
				"node",
				"go/internal/worker/json_decode_run.mjs",
				filepath.Join(product, "worker/handler.mjs"),
				corpus,
				observations,
				offset,
			)))
		})
	}
	// Mutants retain all 40,000 potential witnesses and fresh native observations.

	for _, mutant := range workerJsonDecodeMutants {
		if !workerJsonCaseOwns(family, shard, "mutant/"+mutant.name) {
			continue
		}
		// Not parallel: subtests share the parent's run, which sets jsonTypesPath on first use and fails the parent.
		test.Run(mutant.name, func(test *testing.T) {
			generated := filepath.Join(test.TempDir(), "worker")
			if copyFileSystemError := os.CopyFS(
				generated,
				os.DirFS(filepath.Join(product, "worker")),
			); copyFileSystemError != nil {
				test.Fatal(copyFileSystemError)
			}
			runtimePath := filepath.Join(generated, "adamic.mjs")
			original, readError := os.ReadFile(runtimePath)
			if readError != nil {
				test.Fatal(readError)
			}

			if !strings.Contains(string(original), mutant.before) {
				test.Fatal("mutant target missing")
			}
			mutated := strings.ReplaceAll(string(original), mutant.before, mutant.after)
			// V8 owns duplicate selection on success. Retain the old duplicate
			// mutant as an explicit fallback-parser regression check.
			if mutant.name == "wrong-descriptor-cache" {
				mutated = strings.Replace(
					mutated,
					"workerDecodeWalkers.set(descriptor, walker)",
					"workerDecodeWalkers.set(workerDecodeWalkers, walker)",
					1,
				)
			}
			if mutant.name == "duplicate-first" {
				mutated = strings.Replace(mutated, "parsed = JSON.parse(text);", "parsed = parseWorkerJson(text);", 1)
			}
			write(test, runtimePath, mutated)
			test.Cleanup(func() { write(test, runtimePath, string(original)) })
			var output []byte
			var caught bool
			// The old comparison also stopped at its first disagreement. Use
			// bounded blocks so parsing the outer 40,000-text array is not an
			// expensive shared prelude. An escaped mutant visits every text.
			starts := workerJsonMutantBlocks()
			for _, start := range starts {
				corpus := filepath.Join(inputs, fmt.Sprintf("%05d.json", start))
				offsets := workerJsonBlockOffsets(start)
				offset := workerJsonOffsetsArgument(offsets)
				var expected []byte
				for _, original := range offsets {
					part := filepath.Join(inputs, fmt.Sprintf("part-%05d.json", original))
					expected = append(expected, run(native, part, strconv.Itoa(original))...)
				}
				observations := filepath.Join(test.TempDir(), "expected.txt")
				if writeError := os.WriteFile(observations, expected, 0o600); writeError != nil {
					test.Fatal(writeError)
				}
				command := exec.CommandContext(
					test.Context(),
					"node",
					filepath.Join(root, "go/internal/worker/json_decode_run.mjs"),
					filepath.Join(generated, "handler.mjs"),
					corpus,
					observations,
					offset,
				)
				var combinedOutputError error
				output, combinedOutputError = command.CombinedOutput()
				if combinedOutputError != nil {
					if !bytes.Contains(output, []byte("native disagreement")) {
						test.Fatalf("mutant failed outside its native comparison: %v\n%s", combinedOutputError, output)
					}
					caught = true
					break
				}
			}
			if !caught {
				test.Fatal("mutant escaped native comparison of all 40,000 texts")
			}
			if mutant.name == "skip-depth-scan" {
				depth129 := strings.Repeat("[", 129) + "0" + strings.Repeat("]", 129)
				if !bytes.Contains(output, []byte(depth129)) {
					test.Fatalf("depth scan mutant must fail on the depth-129 text: %s", output)
				}
				test.Log("fast depth scan omission caught on the 129-container text")
			}
			test.Logf("caught %s by native corpus comparison", mutant.name)
		})
	}
}

// Pin scalar failure locations separately from the corpus, and retain projection
// and copying while optimizing only successful scalar-array reads.
func TestWorkerDecodeJsonLazyScalarFailurePaths(test *testing.T) {
	test.Parallel()
	runtime := filepath.Join(test.TempDir(), "decoder.mjs")
	write(test, runtime, jsonDecodeRuntime+"\nexport { compileWorkerDecode };\n")
	script := `import assert from 'node:assert/strict';
import {pathToFileURL} from 'node:url';
const {decodeJson,compileWorkerDecode}=await import(pathToFileURL(process.argv[1]));
for(const [kind,valid,invalid] of [['number',1,'bad'],['string','ok',7],['boolean',true,7],['literal','yes','no']]){
 const expected=kind==='literal'?'"yes"':kind;
 const leaf={kind,expected,...(kind==='literal'?{of:3,literalUnits:[121,101,115]}:{})};
 const schema={root:0,nodes:[{kind:'object',expected:'Envelope',fields:[{name:'values',node:1},{name:'label',node:3,optional:true}]},{kind:'array',expected:'readonly '+expected+'[]',children:[2]},leaf,{kind:'string',expected:'string'}]};
 for(const index of [0,1]){
  const values=[valid,valid];values[index]=invalid;
  const found=invalid===null?'null':typeof invalid;
  assert.deepEqual(decodeJson(JSON.stringify({values}),schema),{outcome:'Failure',message:'at $.values['+index+']: expected '+expected+', found '+found});
 }
 const parsed={label:'first',values:[valid,valid],extra:'hidden'};
 const projected=compileWorkerDecode(schema)(parsed,'$');
 assert.notStrictEqual(projected,parsed);
 assert.notStrictEqual(projected.values,parsed.values);
 assert.deepEqual(projected.values,parsed.values);
 assert.deepEqual(Object.keys(projected),['values','label']);
 assert(!Object.hasOwn(projected,'extra'));
 assert.deepEqual(decodeJson('{}',schema),{outcome:'Failure',message:'at $: missing field values'});
}`
	command := exec.CommandContext(test.Context(), "node", "--input-type=module", "-e", script, runtime)
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("lazy scalar paths, projection and copy: %v\n%s", combinedOutputError, output)
	}
}

func TestWorkerDecodeJsonNestedArrayScalarFailurePaths(test *testing.T) {
	test.Parallel()
	schema := `{"root":0,"nodes":[{"kind":"array","expected":"number[][][]","children":[1]},{"kind":"array","expected":"number[][]","children":[2]},{"kind":"array","expected":"number[]","children":[3]},{"kind":"number","expected":"number"}]}`
	checkWorkerDecodeJsonNestedScalarPath(
		test,
		schema,
		`[[[0]],[[1,2,3]]]`,
		`[[[0]],[[1,2,"bad"]]]`,
		"at $[1][0][2]: expected number, found string",
	)
}

func TestWorkerDecodeJsonRecordNestedArrayScalarFailurePaths(test *testing.T) {
	test.Parallel()
	schema := `{"root":0,"nodes":[{"kind":"object","expected":"Rows","fields":[{"name":"rows","node":1}]},{"kind":"array","expected":"number[][]","children":[2]},{"kind":"array","expected":"number[]","children":[3]},{"kind":"number","expected":"number"}]}`
	checkWorkerDecodeJsonNestedScalarPath(
		test,
		schema,
		`{"rows":[[0],[1],[2,3]]}`,
		`{"rows":[[0],[1],[2,false]]}`,
		"at $.rows[2][1]: expected number, found boolean",
	)
}

func checkWorkerDecodeJsonNestedScalarPath(test *testing.T, schema, valid, invalid, message string) {
	test.Helper()
	runtime := filepath.Join(test.TempDir(), "decoder.mjs")
	write(test, runtime, jsonDecodeRuntime+"\nexport { compileWorkerDecode };\n")
	script := `import assert from 'node:assert/strict';
import {pathToFileURL} from 'node:url';
const {decodeJson,compileWorkerDecode}=await import(pathToFileURL(process.argv[1]));
const schema=JSON.parse(process.argv[2]),valid=JSON.parse(process.argv[3]);
assert.deepEqual(decodeJson(process.argv[4],schema),{outcome:'Failure',message:process.argv[5]});
const decoded=decodeJson(process.argv[3],schema);
assert.deepEqual(decoded,{outcome:'Success',value:valid});
function freshCopy(actual,source){
 if(source!==null&&typeof source==='object'){
  assert.notStrictEqual(actual,source);
  for(const key of Object.keys(source))freshCopy(actual[key],source[key]);
 }
}
const projected=compileWorkerDecode(schema)(valid,'$');
assert.deepEqual(projected,valid);
freshCopy(projected,valid);
const second=decodeJson(process.argv[3],schema);
assert.deepEqual(second,decoded);
freshCopy(second.value,decoded.value);`
	command := exec.CommandContext(
		test.Context(),
		"node",
		"--input-type=module",
		"-e",
		script,
		runtime,
		schema,
		valid,
		invalid,
		message,
	)
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("nested scalar error path and fresh copy: %v\n%s", combinedOutputError, output)
	}
}
