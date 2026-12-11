package native

import (
	"context"
	"fmt"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/ir"
	regex "github.com/system-inc/adamic/go/internal/regexp"
)

func TestShapeKindsDistinguishScalarLayouts(test *testing.T) {
	test.Parallel()
	emitter := &emitter{program: &ir.Program{}}
	number := emitter.shapeOf([]string{"value"}, []ir.Type{ir.Number})
	boolean := emitter.shapeOf([]string{"value"}, []ir.Type{ir.Boolean})
	reference := emitter.shapeOf([]string{"value"}, []ir.Type{ir.String})
	if number == boolean || number == reference || boolean == reference {
		test.Fatal("different storage kinds share a shape")
	}
	if emitter.shapeOf([]string{"value"}, []ir.Type{ir.Number}) != number {
		test.Fatal("identical layouts do not share a shape")
	}
	if emitter.shapeOf([]string{"value"}, []ir.Type{ir.MaybeBoolean}) != number {
		test.Fatal("packed optional scalar must use number storage")
	}
}

// The probes allocate from the producers' actual descriptor declarations. Copying
// one descriptor to change its kinds leaves its ownership bitmap intact. Neither
// a second metadata table nor a mutant rejected by the C compiler proves this guard.
var shapeProducers = []struct{ name, path string }{
	{"CompiledRegExpOwner", "../native_runtime/c/regexp_compile_ownership.c"},
	{"JSONDecoder", "../native_runtime/c/json_decode.c"},
	{"PrototypeProbe", "prototype_contract_probe_test.go"},
	{"ConcurrentShapeRegistry", "runtime_statics_parallel_test.go"},
	{"JSONRecordProbe", "testdata/json-record-runtime/harness.c"},
	{"PrimitiveProbe", "testdata/to-primitive/runtime.c"},
	{"TupleViewProbe", "fx7_view_runtime_test.go"},
	{"JSONEncoderProbe", "../../tests/oracle/testdata/json_encoder_contract/runtime.c"},
	{"AsyncFrameObjects", ""},
	{"WASIRecords", ""},
	{"NodeFSDirectory", "../native_runtime/c/node_fs_directory.c"},
	{"Directory", "../native_runtime/c/directory.c"},
	{"Input", "../native_runtime/c/input.c"},
	{"Foreign", "../native_runtime/c/foreign.c"},
	{"Exceptions", "../native_runtime/c/exceptions.c"},
	{"AsyncHost", "../native_runtime/c/async_host_impl.h"},
	{"Timers", "../native_runtime/c/timers_impl.h"},
	{"Record", "../native_runtime/c/record.c"},
	{"RegExp", "../native_runtime/c/regexp.c"},
	{"TSGo", "../native_runtime/c/tsgo.c"},
	{"NodeProcess", "../native_runtime/c/node_process.c"},
	{"ProcessStatus", "../native_runtime/c/process.c"},
	{"NodeFS", "../native_runtime/c/node_fs_file.c"},
	{"NodeFSWatch", "../native_runtime/c/node_fs_watch_impl.h"},
	{"NodeCrypto", "../native_runtime/c/node_crypto.c"},
	{"Reflection", "../native_runtime/c/library_object.c"},
	{"Iterators", "../native_runtime/c/map_set.c"},
	{"Intl", "../native_runtime/c/library_intl.c"},
	{"CaptureGroups", ""},
	{"Emitted", ""},
	{"Graph", "graph_regions_test.go"},
	{"GraphAdoption", "graph_concurrency_test.go"},
	{"Region", "region_end_test.go"},
	{"EnvironmentMixed", "environment_placement_runtime_test.go"},
	{"Program", "testdata/program_region/core.c"},
	{"FieldCache", "testdata/runtime-statics/field_cache.c"},
	{"ShapeRegistry", "testdata/runtime-statics/shape_types.c"},
	{"JSON", "testdata/runtime-statics/json.c"},
	{"EmptyWeak", "testdata/runtime-statics/heap_weak.c"},
	{"ParallelMemory", "testdata/parallel/memory.c"},
	{"ParallelLifecycle", "testdata/parallel/lifecycle.c"},
	{"ParallelCache", "testdata/parallel/cache_pairs.c"},
	{"ParallelMap", "testdata/parallel/map.c"},
	{"EmptyMapHash", "testdata/map_hash.c"},
	{"RegExpResult", "regexp_test.go"},
	{"CheckedView", "../../tests/oracle/checked_views_v2_migration_test.go"},
}

type shapeDescriptor struct {
	code  string
	count int
}

func producerSource(test *testing.T, name, path string) string {
	test.Helper()
	if name == "AsyncFrameObjects" || name == "WASIRecords" {
		text := "async function inspect(): Promise<void> { const state = {value:'held',flag:true}; await Promise.resolve(); console.log(`${state.value}:${state.flag}`); } await inspect();"
		if name == "WASIRecords" {
			text = "export function echo(value: {n:number,b:boolean,s:string}): {n:number,b:boolean,s:string} {return value;}"
		}
		path := filepath.Join(test.TempDir(), "shape.a")
		if writeError := os.WriteFile(path, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		source, loadError := load.Load([]string{path})
		if loadError != nil {
			test.Fatal(loadError)
		}
		program, lowerWithOptionsError := lower.LowerWithOptions(context.Background(), source, lower.Options{})
		if lowerWithOptionsError != nil {
			test.Fatal(lowerWithOptionsError)
		}
		if name == "AsyncFrameObjects" {
			code := C(program)
			if !strings.Contains(code, "adamic_generated_frame_") ||
				!strings.Contains(code, "adamic_async_frame base;") {
				test.Fatal("missing ordinary async frame")
			}
			// Frames use cells and a child walker, not an object descriptor. Their held objects still use shapes.
			return code
		}
		record := AbiType{Kind: "record", Fields: []AbiField{
			{Name: "n", Type: AbiType{Kind: "number"}},
			{Name: "b", Type: AbiType{Kind: "boolean"}},
			{Name: "s", Type: AbiType{Kind: "string"}},
		}}
		index := -1
		for functionIndex, function := range program.Functions {
			if function.Name == "echo" {
				index = functionIndex
			}
		}
		code, wasiExportsError := WasiExports(program, []AbiExport{
			{Name: "echo", Function: index, Parameters: []AbiField{{Name: "value", Type: record}}, Returns: record},
		})
		if wasiExportsError != nil {
			test.Fatal(wasiExportsError)
		}
		return code
	}
	if name == "CaptureGroups" {
		program, compileError := regex.Compile("(?<word>a)(?<tail>b)", "d")
		if compileError != nil {
			test.Fatal(compileError)
		}
		code, nativeDeclarationsError := program.NativeDeclarations("capture")
		if nativeDeclarationsError != nil {
			test.Fatal(nativeDeclarationsError)
		}
		return code
	}
	if name == "Emitted" {
		emitter := &emitter{program: &ir.Program{}}
		for _, kind := range []ir.Type{ir.Number, ir.Boolean, ir.String, ir.MaybeNumber, ir.MaybeBoolean} {
			emitter.shapeOf([]string{"value"}, []ir.Type{kind})
		}
		emitter.shapeOf(nil, nil)
		return strings.Join(emitter.declarations, "\n")
	}
	code, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	return string(code)
}

func producerDescriptors(test *testing.T, source string) []shapeDescriptor {
	test.Helper()
	// Shape arrays are expanded into their individual initializers. Local statics
	// use the nearest preceding declaration, preserving their original C scope.
	pattern := regexp.MustCompile(
		`(?s)static const adamic_shape \w+(?:\[[^]]*\])?(?: __attribute__\(\(unused\)\))?\s*=\s*\{([^;]*)\};`,
	)
	assigned := regexp.MustCompile(`\(adamic_shape\)\s*\{([^{}]*)\}`)
	type initializer struct {
		fields string
		at     int
	}
	var inputs []initializer
	for _, match := range pattern.FindAllStringSubmatchIndex(source, -1) {
		fields := source[match[2]:match[3]]
		if strings.Contains(fields, "{") {
			for _, inner := range regexp.MustCompile(`\{([^{}]*)\}`).FindAllStringSubmatch(fields, -1) {
				inputs = append(inputs, initializer{inner[1], match[0]})
			}
		} else {
			inputs = append(inputs, initializer{fields, match[0]})
		}
	}
	for _, match := range assigned.FindAllStringSubmatchIndex(source, -1) {
		inputs = append(inputs, initializer{source[match[2]:match[3]], match[0]})
	}
	var result []shapeDescriptor
	for _, input := range inputs {
		fields := strings.Split(input.fields, ",")
		if len(fields) != 5 {
			test.Fatalf("shape must have five fields: %s", input.fields)
		}
		count, parseError := strconv.Atoi(strings.TrimSpace(fields[0]))
		if parseError != nil {
			test.Fatalf("unrecognized count: %s", input.fields)
		}
		var code strings.Builder
		for _, position := range []int{1, 2, 4} {
			value := strings.TrimSpace(fields[position])
			if value == "NULL" {
				if position == 4 && count != 0 {
					test.Fatalf("missing kinds for %d fields: %s", count, input.fields)
				}
				continue
			}
			root := regexp.MustCompile(`^\w+`).FindString(value)
			declaration := regexp.MustCompile(`(?s)static const (?:char \*const|bool|adamic_field_kind) ` +
				regexp.QuoteMeta(root) +
				`\[[^;=]*\]\s*=\s*\{[^;]*\};`)
			matches := declaration.FindAllString(source[:input.at], -1)
			if len(matches) == 0 {
				test.Fatalf("missing %s for %s", value, input.fields)
			}
			if position == 4 {
				// Check explicit entries too: C zero-fills a missing numeric kind.
				rows := regexp.MustCompile(`\{([^{}]*)\}`).FindAllStringSubmatch(matches[len(matches)-1], -1)
				row := 0
				if index := regexp.MustCompile(`\[(\d+)\]$`).FindStringSubmatch(value); index != nil {
					parsed, atoiError := strconv.Atoi(index[1])
					if atoiError != nil {
						test.Fatalf("kind row %s: %v", value, atoiError)
					}
					row = parsed
				}
				if row >= len(rows) {
					test.Fatalf("missing kind row %s", value)
				}
				entries := strings.Trim(strings.TrimSpace(rows[row][1]), ",")
				number := 0
				if entries != "" {
					number = len(strings.Split(entries, ","))
				}
				if number < count {
					test.Fatalf("%s lists %d explicit kinds for %d fields", value, number, count)
				}
			}
			code.WriteString(matches[len(matches)-1])
			code.WriteByte('\n')
		}
		// Method dispatch is independent of storage and ownership metadata.
		fields[3] = "NULL"
		fmt.Fprintf(&code, "adamic_shape shape = {%s};\n", strings.Join(fields, ","))
		result = append(result, shapeDescriptor{code.String(), count})
	}
	if len(result) == 0 {
		test.Fatal("producer has no recognized descriptors")
	}
	return result
}

const foreignShapeWitness = `
#include <assert.h>
static int foreign_payload, foreign_releases;
static void foreign_release(void *pointer) {
 assert(pointer == &foreign_payload);
 foreign_releases++;
}
static const adamic_foreign_kind foreign_kind = {"shape probe", foreign_release};
int main(int argc, char **argv) {
 adamic_start(argc, argv);
 adamic_object *object = adamic_foreign_new(&foreign_payload, &foreign_kind);
 assert(object->shape == &foreign_shape);
 assert(object->shape->count == 0);
 assert(object->shape->names == NULL && object->shape->references == NULL && object->shape->kinds == NULL);
 assert(adamic_foreign_pointer(object) == &foreign_payload);
 adamic_release(object);
 assert(foreign_releases == 1);
 return 0;
}
`

const stringShapeWitness = `#include "adamic.h"
#include <assert.h>
int main(int argc,char **argv) {
 adamic_start(argc,argv);
 static adamic_string text=ADAMIC_STRING("a😀b");
 adamic_object *iterator=adamic_string_iterator(&text);
 adamic_closure *next=iterator->slots[0].reference;
 adamic_object *state=next->cells[0]->value.reference;
 assert(state->shape->kinds[0]==adamic_field_reference && state->shape->kinds[1]==adamic_field_number);
 for(int i=0;i<4;i++) {
  adamic_object *result=adamic_closure_call(next,NULL,0).reference;
  assert(result->shape->kinds[0]==adamic_field_reference && result->shape->kinds[1]==adamic_field_boolean);
  if(result->slots[1].boolean) puts("done");
  else adamic_write_line(adamic_stdout,result->slots[0].reference);
  adamic_release(result);
 }
 adamic_release(iterator);
 return 0;
}
`

func shapeProbeProduct(test *testing.T) string {
	test.Helper()
	var code strings.Builder
	code.WriteString(
		"#include \"adamic.h\"\n#include <string.h>\n_Static_assert(sizeof(adamic_field_kind)==1, \"one byte per slot\");\nint main(int argc,char **argv) {\nadamic_start(argc,argv);\nif(argc!=4) return 2;\nint index=atoi(argv[2]); int mutation=atoi(argv[3]);\n",
	)
	inputs := build_cache.Inputs{Name: "shape-kind-producers", Files: []string{
		"go/compiler/native_runtime/c",
		"go/compiler/native/shape_kinds_test.go",
		"go/compiler/native/emit_objects.go",
		"go/compiler/native/emitter_objects.go",
		"go/internal/regexp/native.go",
		"go/internal/regexp/program.go",
	}}
	for _, producer := range shapeProducers {
		if producer.path != "" {
			inputs.Files = append(inputs.Files, filepath.ToSlash(filepath.Join("go/compiler/native", producer.path)))
		}
		for index, descriptor := range producerDescriptors(test, producerSource(test, producer.name, producer.path)) {
			fmt.Fprintf(
				&code,
				"if(strcmp(argv[1],%s)==0 && index==%d) {\n%s",
				strconv.Quote(producer.name),
				index,
				descriptor.code,
			)
			if descriptor.count > 0 {
				code.WriteString(
					"adamic_field_kind changed[shape.count];\nmemcpy(changed,shape.kinds,sizeof changed);\nif(mutation==1 || mutation==5 || mutation==7) { changed[0]=shape.references[0]?adamic_field_number:adamic_field_reference; shape.kinds=changed; }\nif(mutation==2) shape.kinds=NULL;\nif(mutation==3) { changed[0]=255; shape.kinds=changed; }\nif(mutation>=100) { size_t field=(size_t)(mutation-100); if(field>=shape.count) return 5; changed[field]=shape.references[field]?adamic_field_number:adamic_field_reference; shape.kinds=changed; }\n",
				)
			} else {
				code.WriteString("if(mutation) return 3;\n")
			}
			code.WriteString(
				"if(mutation>=4 && mutation<=7) { adamic_region region={0}; adamic_object *object=mutation<6 ? adamic_object_new_in(&region,&shape) : adamic_object_new_filled_in(&region,&shape); memset(object->slots,0,shape.count*sizeof(adamic_value)); adamic_region_end(&region); } else { adamic_object *object=adamic_object_new(&shape); adamic_release(object); } return 0;\n}\n",
			)
		}
	}
	code.WriteString("return 4;\n}\n")
	source := code.String()
	request, runtimeRequestForError := native_runtime.RuntimeRequestFor(native_runtime.Options{Count: true})
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	inputs.Flags = append([]string{source}, request.Portable...)
	inputs.Files = append(inputs.Files, "go/compiler/native/testdata/parallel/scaling.c")
	inputs.Toolchain = []string{
		build_cache.Tool(request.Compiler, "--target="+request.Options.Target, "--version"),
		build_cache.Tool(request.Archiver, "--version"),
	}
	inputs.Files = append(
		inputs.Files,
		"go/compiler/native/native.go",
		"go/compiler/native_runtime/options.go",
		"go/compiler/native_runtime/library.go",
		"go/compiler/native_runtime/runtime_request.go",
		"go/compiler/native_runtime/target.go",
	)
	return build_cache.Product(test, inputs, func(directory string) error {
		if buildError := Build(
			source,
			filepath.Join(directory, "probe"),
			native_runtime.Options{Count: true},
		); buildError != nil {
			return buildError
		}
		scaling, readError := os.ReadFile("testdata/parallel/scaling.c")
		if readError != nil {
			return readError
		}
		if buildError := Build(
			string(scaling),
			filepath.Join(directory, "scaling"),
			native_runtime.Options{Count: true},
		); buildError != nil {
			return buildError
		}
		before := "adamic_object *object = adamic_object_new(&shape);"
		if strings.Count(string(scaling), before) != 1 {
			return fmt.Errorf("scaling mutation is stale")
		}
		changed := strings.Replace(string(scaling), before, "kinds[count-1]=adamic_field_reference;\n"+before, 1)
		if buildError := Build(
			changed,
			filepath.Join(directory, "scaling-mutant"),
			native_runtime.Options{Count: true},
		); buildError != nil {
			return buildError
		}
		foreign, readError := os.ReadFile("../native_runtime/c/foreign.c")
		if readError != nil {
			return readError
		}
		foreignBefore := "object->shape = &foreign_shape;"
		if strings.Count(string(foreign), foreignBefore) != 1 {
			return fmt.Errorf("foreign shape producer mutation is stale")
		}
		for _, mutant := range []bool{false, true} {
			producer, name := string(foreign), "foreign"
			if mutant {
				producer = strings.Replace(producer, foreignBefore, "object->shape = NULL;", 1)
				name += "-mutant"
			}
			// Compile the actual producer under private names, alongside the runtime.
			// This needs no Objective-C or SDK: the box holds a plain C pointer.
			code := "#define adamic_foreign_new shape_probe_foreign_new\n" +
				"#define adamic_foreign_pointer shape_probe_foreign_pointer\n" +
				"#define adamic_foreign_dropped shape_probe_foreign_dropped\n" +
				producer +
				foreignShapeWitness
			if buildError := Build(
				code,
				filepath.Join(directory, name),
				native_runtime.Options{Count: true},
			); buildError != nil {
				return buildError
			}
		}
		for _, sanitize := range []bool{false, true} {
			name := "string"
			if sanitize {
				name += "-sanitized"
			}
			if buildError := Build(
				stringShapeWitness,
				filepath.Join(directory, name),
				native_runtime.Options{Count: true, Sanitize: sanitize},
			); buildError != nil {
				return buildError
			}
		}
		return nil
	})
}

func TestProduct_ShapeKindProducers(test *testing.T) { test.Parallel(); shapeProbeProduct(test) }

func checkShapeProducer(test *testing.T, name string) {
	test.Helper()
	binary := filepath.Join(shapeProbeProduct(test), "probe")
	var descriptors []shapeDescriptor
	for _, producer := range shapeProducers {
		if producer.name == name {
			descriptors = producerDescriptors(test, producerSource(test, name, producer.path))
		}
	}
	if len(descriptors) == 0 {
		test.Fatal("unknown producer", name)
	}
	for index, descriptor := range descriptors {
		control := inlineArrayRun(test, binary, name, strconv.Itoa(index), "0")
		if control.exit != 0 ||
			len(control.stdout) != 0 ||
			!strings.HasPrefix(string(control.stderr), "adamic: counts:") {
			test.Fatalf("%s descriptor %d control: %+v", name, index, control)
		}
		if descriptor.count == 0 {
			continue
		} // An empty layout has no ownership bit to contradict.
		mutations := []string{"1", "2", "3"}
		for field := 1; field < descriptor.count; field++ {
			mutations = append(mutations, strconv.Itoa(100+field))
		}
		for _, mutation := range mutations {
			mutant := inlineArrayRun(test, binary, name, strconv.Itoa(index), mutation)
			if mutant.exit == 0 ||
				!strings.Contains(string(mutant.stderr), "adamic: inconsistent shape kind for field") {
				test.Fatalf("%s descriptor %d mutation %s survived: %+v", name, index, mutation, mutant)
			}
		}
	}
	test.Logf("%s: %d actual descriptors checked, each nonempty bitmap mutant caught", name, len(descriptors))
}

func TestShapeKindsDirectory(test *testing.T) { test.Parallel(); checkShapeProducer(test, "Directory") }

func TestShapeKindsInput(test *testing.T) { test.Parallel(); checkShapeProducer(test, "Input") }

// The generic empty-layout control has no bitmap mutant. Check the actual
// foreign producer too, and remove its shape assignment in the paired mutant.
func TestShapeKindsForeign(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "Foreign")
	directory := shapeProbeProduct(test)
	control := inlineArrayRun(test, filepath.Join(directory, "foreign"))
	if control.exit != 0 || len(control.stdout) != 0 || !strings.HasPrefix(string(control.stderr), "adamic: counts:") {
		test.Fatalf("foreign shape control: %+v", control)
	}
	mutant := inlineArrayRun(test, filepath.Join(directory, "foreign-mutant"))
	if mutant.exit == 0 || !strings.Contains(string(mutant.stderr), "object->shape == &foreign_shape") {
		test.Fatalf("foreign shape producer mutant survived: %+v", mutant)
	}
}

func TestShapeKindsExceptions(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "Exceptions")
}

func TestShapeKindsAsyncHost(test *testing.T) { test.Parallel(); checkShapeProducer(test, "AsyncHost") }

func TestShapeKindsTimers(test *testing.T) { test.Parallel(); checkShapeProducer(test, "Timers") }

func TestShapeKindsRecord(test *testing.T) { test.Parallel(); checkShapeProducer(test, "Record") }

func TestShapeKindsRegExp(test *testing.T) { test.Parallel(); checkShapeProducer(test, "RegExp") }

func TestShapeKindsTsGo(test *testing.T) { test.Parallel(); checkShapeProducer(test, "TSGo") }

func TestShapeKindsNodeProcess(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "NodeProcess")
}

func TestShapeKindsNodeFileSystem(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "NodeFS")
}

func TestShapeKindsNodeFileSystemWatch(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "NodeFSWatch")
}

func TestShapeKindsNodeCrypto(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "NodeCrypto")
}

func TestShapeKindsReflection(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "Reflection")
}

func TestShapeKindsIterators(test *testing.T) { test.Parallel(); checkShapeProducer(test, "Iterators") }

func TestShapeKindsIntl(test *testing.T) { test.Parallel(); checkShapeProducer(test, "Intl") }

func TestShapeKindsCaptureGroups(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "CaptureGroups")
}

func TestShapeKindsEmitted(test *testing.T) { test.Parallel(); checkShapeProducer(test, "Emitted") }

func TestShapeKindsGraph(test *testing.T) { test.Parallel(); checkShapeProducer(test, "Graph") }

func TestShapeKindsGraphAdoption(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "GraphAdoption")
}

func TestShapeKindsRegion(test *testing.T) { test.Parallel(); checkShapeProducer(test, "Region") }

func TestShapeKindsProgram(test *testing.T) { test.Parallel(); checkShapeProducer(test, "Program") }

func TestShapeKindsFieldCache(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "FieldCache")
}

func TestShapeKindsShapeRegistry(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "ShapeRegistry")
}

func TestShapeKindsJson(test *testing.T) { test.Parallel(); checkShapeProducer(test, "JSON") }

func TestShapeKindsEmptyWeak(test *testing.T) { test.Parallel(); checkShapeProducer(test, "EmptyWeak") }

func TestShapeKindsParallelMemory(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "ParallelMemory")
}

func TestShapeKindsParallelLifecycle(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "ParallelLifecycle")
}

func TestShapeKindsParallelCache(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "ParallelCache")
}

func TestShapeKindsParallelMap(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "ParallelMap")
}

func TestShapeKindsEmptyMapHash(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "EmptyMapHash")
}

func TestShapeKindsRegExpResult(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "RegExpResult")
}

func TestShapeKindsCheckedView(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "CheckedView")
}

func TestShapeKindsParallelScaling(test *testing.T) {
	test.Parallel()
	directory := shapeProbeProduct(test)
	control := inlineArrayRun(test, filepath.Join(directory, "scaling"))
	if control.exit != 0 || string(control.stdout) != "scaling clean\n" {
		test.Fatalf("control: %+v", control)
	}
	mutant := inlineArrayRun(test, filepath.Join(directory, "scaling-mutant"))
	if mutant.exit == 0 || !strings.Contains(string(mutant.stderr), "inconsistent shape kind for field value") {
		test.Fatalf("dynamic bitmap mutant survived: %+v", mutant)
	}
}

func TestStringIteratorKindsAgreeWithNode(test *testing.T) {
	test.Parallel()
	node := inlineArrayRun(test, "node", "--eval", `for(const value of "a😀b") console.log(value); console.log("done")`)
	if node.exit != 0 || len(node.stderr) != 0 {
		test.Fatalf("Node: %+v", node)
	}
	directory := shapeProbeProduct(test)
	for _, name := range []string{"string", "string-sanitized"} {
		got := inlineArrayRun(test, filepath.Join(directory, name))
		if got.exit != 0 ||
			string(got.stdout) != string(node.stdout) ||
			!strings.HasPrefix(string(got.stderr), "adamic: counts:") {
			test.Fatalf("%s: %+v; Node %q", name, got, node.stdout)
		}
	}
}

func TestShapeProducerInventory(test *testing.T) {
	test.Parallel()
	known := map[string]bool{}
	for _, producer := range shapeProducers {
		known[producer.path] = true
	}
	entries, readDirectoryError := native_runtime.Sources.ReadDir("c")
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	for _, entry := range entries {
		data, readFileError := native_runtime.Sources.ReadFile("c/" + entry.Name())
		if readFileError != nil {
			test.Fatal(readFileError)
		}
		path := "../native_runtime/c/" + entry.Name()
		hasShape := strings.Contains(string(data), "static const adamic_shape ") ||
			strings.Contains(string(data), "(adamic_shape){")
		if path == "../native_runtime/c/regexp_compile_bytecode.c" ||
			path == "../native_runtime/c/regexp_compile_runtime.c" {
			// TestShapeKindsRuntimeCompiledGroups checks the actual dynamic descriptors.
			continue
		}
		if path == "../native_runtime/c/object_spread.c" {
			// Its shapes are made at run time, one per layout a spread meets, so there's no declaration to
			// probe. TestObjectSpreadWith reads every slot's kind of each actual result, and
			// TestObjectSpreadWithMutants' reference-bit-against-kind is this test's bitmap mutant.
			continue
		}
		if hasShape && !known[path] {
			test.Errorf("shape producer needs its own control and mutant: %s", path)
		}
	}
}

func TestShapeKindsRegionAllocators(test *testing.T) {
	test.Parallel()
	binary := filepath.Join(shapeProbeProduct(test), "probe")
	for _, mode := range []string{"4", "6"} {
		control := inlineArrayRun(test, binary, "Directory", "0", mode)
		if control.exit != 0 || !strings.HasPrefix(string(control.stderr), "adamic: counts:") {
			test.Fatalf("region control %s: %+v", mode, control)
		}
	}
	for _, mode := range []string{"5", "7"} {
		mutant := inlineArrayRun(test, binary, "Directory", "0", mode)
		if mutant.exit == 0 || !strings.Contains(string(mutant.stderr), "inconsistent shape kind for field") {
			test.Fatalf("region bitmap mutant %s survived: %+v", mode, mutant)
		}
	}
}

func TestShapeKindsCompiledRegExpOwner(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "CompiledRegExpOwner")
}
func TestShapeKindsPrototypeProbe(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "PrototypeProbe")
}
func TestShapeKindsConcurrentShapeRegistry(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "ConcurrentShapeRegistry")
}
func TestShapeKindsJsonRecordProbe(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "JSONRecordProbe")
}
func TestShapeKindsPrimitiveProbe(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "PrimitiveProbe")
}
func TestShapeKindsTupleViewProbe(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "TupleViewProbe")
}
func TestShapeKindsJsonEncoderProbe(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "JSONEncoderProbe")
}
func TestShapeKindsAsyncFrameObjects(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "AsyncFrameObjects")
}
func TestShapeKindsWasiRecords(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "WASIRecords")
}

func TestShapeKindsRuntimeCompiledGroups(test *testing.T) {
	test.Parallel()
	code := constructorPreamble + `
#include <assert.h>
static void check(const adamic_shape *shape,size_t count) {
 assert(shape!=NULL && shape->count==count && shape->kinds!=NULL);
 for(size_t i=0;i<count;i++) assert(shape->kinds[i]==adamic_field_reference);
 adamic_shape_check(shape);
}
int main(int argc,char **argv) {
 adamic_start(argc,argv);
 const unsigned char pattern[]="(?<first>a)(?<last>b)";
 adamic_string *p=text((const char *)pattern,sizeof pattern-1);
 adamic_object *regex=adamic_regex_compile_new(p,NULL);adamic_release(p);
 assert(regex!=NULL && regex->shape->kinds[12]==adamic_field_reference);
 adamic_string *input=text("ab",2);
 adamic_array *match=adamic_regex_exec(regex,input);assert(match!=NULL);
 adamic_object *groups=adamic_regex_property(match,"groups").reference;
 check(groups->shape,3);
 adamic_release(match);adamic_release(input);adamic_release(regex);
 return 0;
}`
	binary := filepath.Join(test.TempDir(), "groups")
	if buildError := Build(code+"\n", binary, native_runtime.Options{Count: true}); buildError != nil {
		test.Fatal(buildError)
	}
	got := inlineArrayRun(test, binary)
	if got.exit != 0 || len(got.stdout) != 0 || !strings.HasPrefix(string(got.stderr), "adamic: counts:") {
		test.Fatalf("dynamic shape control: %+v", got)
	}
}

func TestShapeKindsEnvironmentMixed(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "EnvironmentMixed")
}
func TestShapeKindsJsonDecoder(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "JSONDecoder")
}

func TestShapeKindsNodeFileSystemDirectory(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "NodeFSDirectory")
}

func TestShapeKindsProcessStatus(test *testing.T) {
	test.Parallel()
	checkShapeProducer(test, "ProcessStatus")
}
