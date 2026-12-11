package native

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Not parallel: uses the `WASI` toolchain and the strict runtime product.
// The producer uses the counted entry representation while closure.c uses the
// plain convention. The ordinary oracle builds both sides with matching flags.
func TestWasiBoundMethodConvention(test *testing.T) {
	if os.Getenv("ADAMIC_TEST_WASI") != "1" {
		test.Skip("set ADAMIC_TEST_WASI=1")
	}
	directory, objects := strictWasiRuntimeVariant(test, strictWasiRuntime(test), "plain")
	scratch := test.TempDir()
	source := filepath.Join(scratch, "main.c")
	writeWasiFile(test, source, `#define ADAMIC_CLOSURE_CONVENTION 1
#include "adamic.h"
static adamic_value method(adamic_object *self, adamic_value *arguments) {
 (void)arguments;
 return (adamic_value){.number = 41 + (double)self->heap.references};
}
static adamic_value adapter(adamic_closure *self, adamic_value *arguments, size_t count) {
 return adamic_bound_closure_call(self, arguments, count, 0);
}
int main(void) {
 adamic_object object = {.heap = {.references = 1}};
 adamic_cell target = {0}, receiver = {.value = {.reference = &object}};
 adamic_closure *bound = adamic_counted_bound_closure_new(adapter, 2);
 bound->cells[0] = &target;
 bound->cells[1] = &receiver;
 bound->bound_method_storage.counted = false;
 bound->bound_method_storage.code = method;
 printf("%.0f\n", adamic_closure_call(bound, NULL, 0).number);
 adamic_release(bound);
 adamic_heap_end();
 return 0;
}
`)
	module := filepath.Join(scratch, "main.wasm")
	arguments := append(
		wasiFlags(os.Getenv("WASI_SYSROOT")),
		"-I",
		directory,
		"-Wl,--export=__stack_low",
		source,
		"-o",
		module,
	)
	arguments = append(arguments, objects...)
	arguments = append(arguments, "-lm")
	if output, combinedOutputError := toolchain.Command(
		wasiCompiler(),
		arguments...,
	).CombinedOutput(); combinedOutputError != nil {
		test.Fatalf("WASI link: %v\n%s", combinedOutputError, output)
	}
	repository, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	actual := observeWasi(
		test,
		repository,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go/compiler/native/wasm/run.mjs"),
		module,
	)
	if actual.exit != 0 || string(actual.stdout) != "42\n" || len(actual.stderr) != 0 {
		test.Fatalf(
			"mixed convention bound method: exit=%d stdout=%q stderr=%q",
			actual.exit,
			actual.stdout,
			actual.stderr,
		)
	}
}

// Not parallel: uses the `WASI` toolchain. Only closure.c changes conventions;
// class lookup and method tables retain the generated program's convention.
// Ruling: Adamic.md#functions.bind-parameter-count.
func TestWasiCountedBoundMethodConvention(test *testing.T) {
	if os.Getenv("ADAMIC_TEST_WASI") != "1" {
		test.Skip("set ADAMIC_TEST_WASI=1")
	}
	checked, loadError := load.Load([]string{filepath.Join("testdata", "bound_counted_method.a")})
	if loadError != nil {
		test.Fatal(loadError)
	}
	program, lowerError := lower.Lower(context.Background(), checked)
	if lowerError != nil {
		test.Fatal(lowerError)
	}
	counted := false
	for index, function := range program.Functions {
		if function.MethodName == "m" &&
			program.PackedCountNeeded(index) &&
			!function.ReadsArguments &&
			function.RestElement == 0 {
			counted = true
		}
	}
	if !counted {
		test.Fatal("the bound method must require a count without reading arguments or collecting rest")
	}
	code := C(program)
	const expected = "number:7\nboolean:false\n"
	repository, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := observeWasi(
		test,
		repository,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go/tests/oracle/node/node.mjs"),
		filepath.Join(repository, "go/compiler/native/testdata/bound_counted_method.a"),
	)
	if truth.exit != 0 || string(truth.stdout) != expected || len(truth.stderr) != 0 {
		test.Fatalf("source Node: exit=%d stdout=%q stderr=%q", truth.exit, truth.stdout, truth.stderr)
	}
	binary := filepath.Join(test.TempDir(), "native")
	if buildError := Build(code, binary, native_runtime.Options{Sanitize: true}); buildError != nil {
		test.Fatal(buildError)
	}
	actual := observeWasi(test, repository, binary)
	if actual.exit != 0 || string(actual.stdout) != expected || len(actual.stderr) != 0 {
		test.Fatalf("native bound method: exit=%d stdout=%q stderr=%q", actual.exit, actual.stdout, actual.stderr)
	}
	options := native_runtime.Options{Target: "wasm32-wasi"}
	library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource("", code, options)
	if runtimeLibraryForSourceError != nil {
		test.Fatal(runtimeLibraryForSourceError)
	}
	directory := filepath.Dir(library)
	closure, readError := os.ReadFile(filepath.Join(directory, "closure.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	// The counted arm, with #1k4z29h's null-code invariant ahead of its call: the mutant drops the arm whole.
	const dispatch = "  if (self->bound_method_storage.counted) {\n   if (self->bound_method_storage.counted_code == NULL) adamic_invariant(\"a bound method has no code to call\");\n   return self->bound_method_storage.counted_code(self->cells[1]->value.reference, arguments, argument_count);\n  }\n"
	if strings.Count(string(closure), dispatch) != 1 {
		test.Fatal("counted dispatch mutation site moved")
	}
	for _, mutant := range []bool{false, true} {
		name := "fixed"
		runtimeSource := string(closure)
		if mutant {
			name = "ignored-tag"
			runtimeSource = strings.Replace(runtimeSource, dispatch, "", 1)
		}
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			scratch := test.TempDir()
			// Cached headers stamp the archive's features before their include guard.
			// Copy them together so a nested include cannot turn the convention back on.
			headers, globError := filepath.Glob(filepath.Join(directory, "*.h"))
			if globError != nil {
				test.Fatal(globError)
			}
			for _, header := range headers {
				contents, readError := os.ReadFile(header)
				if readError != nil {
					test.Fatal(readError)
				}
				clean := strings.ReplaceAll(string(contents), "#define ADAMIC_CLOSURE_CONVENTION 1\n", "")
				writeWasiFile(test, filepath.Join(scratch, filepath.Base(header)), clean)
			}
			plain := filepath.Join(scratch, "closure.c")
			object := filepath.Join(scratch, "closure.o")
			writeWasiFile(test, plain, runtimeSource)
			flags := append(wasiFlags(os.Getenv("WASI_SYSROOT")), native_runtime.FeatureFlags(code)...)
			flags = append(flags, "-UADAMIC_CLOSURE_CONVENTION", "-I", scratch, "-c", plain, "-o", object)
			if output, combinedOutputError := toolchain.Command(
				wasiCompiler(),
				flags...,
			).CombinedOutput(); combinedOutputError != nil {
				test.Fatalf("plain runtime compile: %v\n%s", combinedOutputError, output)
			}
			source, module := filepath.Join(scratch, "main.c"), filepath.Join(scratch, "main.wasm")
			writeWasiFile(test, source, code)
			arguments := append(
				native_runtime.Flags(options),
				"-I",
				directory,
				"-Wl,--export=__stack_low",
				source,
				object,
				library,
				"-lm",
				"-o",
				module,
			)
			if output, combinedOutputError := toolchain.Command(
				wasiCompiler(),
				arguments...,
			).CombinedOutput(); combinedOutputError != nil {
				test.Fatalf("WASI link: %v\n%s", combinedOutputError, output)
			}
			actual := observeWasi(
				test,
				repository,
				"node",
				"--disable-warning=ExperimentalWarning",
				filepath.Join(repository, "go/compiler/native/wasm/run.mjs"),
				module,
			)
			if mutant {
				if actual.exit == 0 ||
					!strings.Contains(string(actual.stderr), "null function or function signature mismatch") {
					test.Fatalf(
						"ignored tag escaped the wasm signature check: exit=%d stdout=%q stderr=%q",
						actual.exit,
						actual.stdout,
						actual.stderr,
					)
				}
				test.Log("ignored tag compiled, then trapped on the counted method signature")
			} else if actual.exit != 0 || string(actual.stdout) != expected || len(actual.stderr) != 0 {
				test.Fatalf(
					"mixed counted bound method: exit=%d stdout=%q stderr=%q",
					actual.exit,
					actual.stdout,
					actual.stderr,
				)
			}
		})
	}
}
