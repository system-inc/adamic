package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/native"
)

// Mutate runtime writing, not source values or the Node schema. Each mutant must
// build with -Werror, exit zero and leak nothing; only the byte oracle may kill it.
func TestJsonEncodeNativeMutants(test *testing.T) {
	test.Parallel()
	original, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/json_encode.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	const field = "adamic_encode_field *field = &type->fields[i];\n\t\t\tadamic_value child = {0};"
	cases := []struct{ name, source, from, to string }{
		{
			"runtime_order",
			`interface Pair {readonly first:string;readonly second:number} const v:Pair={second:2,first:'one'};console.log(encodeJson<Pair>(v));`,
			field,
			`adamic_encode_field *field=&type->fields[i];
if (!tuple) { for (size_t f=0;f<type->field_count;f++) { if (strcmp(type->fields[f].name,object->shape->names[i])==0) {field=&type->fields[f];break;} } }
adamic_value child={0};`,
		},
		{
			"hidden_field",
			`interface Pair {readonly first:string;readonly second:number} const full={first:'one',second:2,hidden:'secret'.repeat(2)};const v:Pair=full;console.log(encodeJson<Pair>(v));`,
			field,
			`adamic_encode_field extra={.name="hidden",.node=type->fields[0].node,.optional=false};
adamic_encode_field *field=i<type->field_count?&type->fields[i]:&extra;adamic_value child={0};`,
		},
		{
			"negative_zero",
			`console.log(encodeJson<number>(-0));`,
			"char bytes[ADAMIC_NUMBER_FORMAT_MAX];\n\t\tsize_t length = adamic_number_format(value.number, bytes);",
			`if (value.number==0.0 && signbit(value.number)) { ascii(builder,"-0");return; }
char bytes[ADAMIC_NUMBER_FORMAT_MAX];size_t length=adamic_number_format(value.number,bytes);`,
		},
		{
			"nan",
			`console.log(encodeJson<number>(NaN));`,
			"if (!isfinite(value.number)) {\n\t\t\tascii(builder, \"null\");\n\t\t\treturn;\n\t\t}",
			`if (isnan(value.number)) { ascii(builder,"NaN");return; }
if (!isfinite(value.number)) { ascii(builder,"null");return; }`,
		},
		{
			"raw_surrogate",
			`console.log(encodeJson<string>('x'.repeat(3)+'\ud800'));`,
			`width == 3 && code == 0xed && here[1] >= 0xa0`,
			`width == 3 && code == 0xed && here[1] >= 0xa0 && false`,
		},
		{
			"split_byte_run",
			`console.log(encodeJson<string>('ordinary'.repeat(3)));`,
			`append(w, bytes + run, length - run, units);`,
			`append(w, bytes + run, length - run > 0 ? length - run - 1 : 0, units);`,
		},
		{
			"cache_invalidation",
			`interface Pair {readonly first:string;readonly second:string} const values:readonly Pair[]=[{first:"a",second:"b"},{second:"d",first:"c"},{second:"f",first:"e"},{first:"g",second:"h"}];console.log(encodeJson<readonly Pair[]>(values));`,
			`field->cache.shape != object->shape`,
			`field->cache.shape == NULL`,
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			mutated := strings.Replace(string(original), testCase.from, testCase.to, 1)
			if mutated == string(original) {
				test.Fatal("mutation target missing")
			}
			if testCase.name == "hidden_field" {
				mutated = strings.Replace(
					mutated,
					`for (size_t i = 0; i < type->field_count; i++)`,
					`for (size_t i = 0; i < object->shape->count; i++)`,
					1,
				)
			}
			path := filepath.Join(test.TempDir(), "mutant.a")
			if writeError := os.WriteFile(
				path,
				[]byte("import {encodeJson} from 'adamic';\n"+testCase.source),
				0o600,
			); writeError != nil {
				test.Fatal(writeError)
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				test.Fatal(loweredError)
			}
			code := strings.ReplaceAll(mutated, "adamic_json_encode(", "mutant_json_encode(") +
				"\n" +
				strings.ReplaceAll(native.C(program), "adamic_json_encode(", "mutant_json_encode(")
			got := runDecodeMutant(test, code, buildDecodeMutant(test, code))
			if got.exitCode != 0 || len(got.stderr) != 0 {
				test.Fatalf("caught outside byte oracle: exit %d stderr %s", got.exitCode, got.stderr)
			}
			requireJsonMutantCaught(test, onNode(test, path), got)
			test.Logf("%s: compiled, exit 0, leak-free; caught only by Node stdout", testCase.name)
		})
	}
}
func TestJsonEncodePlainStringifyMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/json_encode_differences.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := javascript.JavaScript(program)
	mutant := strings.ReplaceAll(code, "encodeJson(", "JSON.stringify(")
	if code == mutant {
		test.Fatal("mutant changed nothing")
	}
	file := filepath.Join(test.TempDir(), "mutant.mjs")
	if writeError := os.WriteFile(file, []byte(mutant), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	got := onNode(test, file)
	if got.exitCode != 70 || !strings.Contains(string(got.stderr), "declared fields differ") {
		test.Fatalf("plain stringify mutant escaped pinned assertion: %d %s", got.exitCode, got.stderr)
	}
	if disagreement(onNode(test, path), got) == "" {
		test.Fatal("mutant survived")
	}
	test.Log("plain JSON.stringify backend: pinned declared-fields assertion failed, exit 70")
}

func TestJsonEncodeNativeStringMetadata(test *testing.T) {
	test.Parallel()
	runtime, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c/json_encode.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	path := filepath.Join(test.TempDir(), "metadata.a")
	if writeError := os.WriteFile(path, []byte(
		"import {encodeJson} from 'adamic'; console.log(encodeJson<string>('x🌍é\\ud800')); console.log(encodeJson<string>('abc'));",
	), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	const wrapper = `static adamic_string *checked_encode(adamic_value value, const adamic_encode_schema *schema) {
 adamic_string *result=metadata_target(value,schema);
 if (!((result->length==15 && result->units==13) || (result->length==5 && result->units==6))) {
  adamic_panic("encode metadata differs",sizeof "encode metadata differs"-1);
 }
 return result;
}
`
	for _, mutant := range []bool{false, true} {
		source := string(runtime)
		if mutant {
			source = strings.Replace(source, "result->units = builder.units + 1;", "result->units = 0;", 1)
			if source == string(runtime) {
				test.Fatal("metadata mutation target missing")
			}
		}
		code := strings.ReplaceAll(source, "adamic_json_encode(", "metadata_target(") +
			"\n" +
			wrapper +
			strings.ReplaceAll(native.C(program), "adamic_json_encode(", "checked_encode(")
		binary := buildDecodeMutant(test, code)
		// The mutant panics with its result still allocated, by design. This test is about the
		// result's metadata, not leaks, so the mutant runs uncounted: on macOS runDecodeMutant's
		// counted build would report that allocation, exit 1 and hide the panic being asserted.
		// The baseline keeps the leak check.
		if mutant {
			got := execute(test, binary)
			if got.exitCode != 70 || !strings.Contains(string(got.stderr), "encode metadata differs") {
				test.Fatalf("metadata mutant survived: %d %s", got.exitCode, got.stderr)
			}
		} else {
			got := runDecodeMutant(test, code, binary)
			if diff := disagreement(onNode(test, path), got); diff != "" {
				test.Fatalf("metadata baseline: %s %s", diff, got.stderr)
			}
		}
	}
}
