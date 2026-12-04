package css

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// These mutations affect only temporary generated C. The release mutant must
// preserve output and pass ASan/UBSan with leak detection off. Only LSan kills it.
// The access and arithmetic probes likewise preserve ordinary native output.
var composedMemoryMutations = []struct{ name, body, report string }{
	{"address sanitizer", `static void css_memory_probe(int argc) {
    unsigned char *storage = malloc((size_t)argc + 16);
    if (storage == NULL) abort();
    volatile unsigned char *observed = storage;
    observed[0] = 65;
    free(storage);
    volatile unsigned char value = observed[0];
    (void)value;
  }
`, "AddressSanitizer: heap-use-after-free"},
	{"undefined behavior sanitizer", `static void css_memory_probe(int argc) {
    volatile int largest = 2147483647;
    volatile int wrapped = largest + argc;
    (void)wrapped;
  }
`, "runtime error: signed integer overflow"},
	{"leak sanitizer", "", "LeakSanitizer"},
}

// A memory mutant's two natives, ordinary and sanitized, built from the printer's emitted C with the mutation applied.
type composedMemoryNatives struct{ ordinary, sanitized string }

var composedMemoryOnce [3]sync.Once
var composedMemoryProducts [3]composedMemoryNatives

// composedMemoryProduct builds one mutation's natives ahead, as a product: the printer's lowering and four clang builds
// filled TestComposedMemoryChecksCanFail's 57.6 s alone on one core (Home), and each check now only runs them. Its key
// is what the printer's lowering reads, as cssPrinterProduct's is, with the mutation and both builds' flags.
func composedMemoryProduct(test *testing.T, index int) composedMemoryNatives {
	test.Helper()
	composedMemoryOnce[index].Do(func() {
		mutation := composedMemoryMutations[index]
		inputs := build_cache.Inputs{
			Name:  "css-composed-memory-mutant-" + strconv.Itoa(index),
			Files: cssLoweringFiles,
			Flags: append(append(
				append([]string{"mutation=" + mutation.name}, native_runtime.Flags(native_runtime.Options{})...),
				native_runtime.Flags(native_runtime.Options{Sanitize: true})...,
			), "ADAMIC_NATIVE_SPLIT="+os.Getenv("ADAMIC_NATIVE_SPLIT")),
			Toolchain: []string{runtime.Version(), build_cache.CompilerReport("clang"), runtime.GOOS, runtime.GOARCH},
		}
		directory := build_cache.Product(test, inputs, func(dir string) error {
			main, absolutePathError := filepath.Abs("print_main.ts")
			if absolutePathError != nil {
				return absolutePathError
			}
			checked, loadError := load.Load([]string{main})
			if loadError != nil {
				return loadError
			}
			program, lowerError := lower.Lower(test.Context(), checked)
			if lowerError != nil {
				return lowerError
			}
			source := native.C(program)
			code := source
			if mutation.body == "" {
				code = strings.ReplaceAll(code, "adamic_release(", "(void)(")
				if code == source {
					return errors.New("release mutant changed nothing")
				}
			} else {
				anchor := "int main(int argc, char **argv) {\n"
				if strings.Count(code, anchor) != 1 {
					return errors.New("main anchor changed")
				}
				code = "#include <stdlib.h>\n" +
					mutation.body +
					strings.Replace(code, anchor, anchor+"\tcss_memory_probe(argc);\n", 1)
			}
			if buildError := native.Build(
				code,
				filepath.Join(dir, "ordinary"),
				native_runtime.Options{},
			); buildError != nil {
				return buildError
			}
			return native.Build(code, filepath.Join(dir, "sanitized"), native_runtime.Options{Sanitize: true})
		})
		composedMemoryProducts[index] = composedMemoryNatives{
			filepath.Join(directory, "ordinary"),
			filepath.Join(directory, "sanitized"),
		}
	})
	if composedMemoryProducts[index].ordinary == "" {
		test.Fatalf(
			"composed memory mutant %d unavailable: its build failed earlier in this process (see that test's log)",
			index,
		)
	}
	return composedMemoryProducts[index]
}

// composedMemoryCheck runs one mutation's natives: the ordinary build keeps the printer's output, and only its
// sanitizer catches the sanitized build.
func composedMemoryCheck(test *testing.T, index int) {
	test.Helper()
	if runtime.GOOS != "linux" {
		test.Skip("Linux sanitizer harness proof")
	}
	mutation := composedMemoryMutations[index]
	natives := composedMemoryProduct(test, index)
	cases := filepath.Join(test.TempDir(), "cases.txt")
	if writeError := os.WriteFile(
		cases,
		[]byte(">Ca{color:red;margin:0.50px}\n>Sa{--x:{b:c};color:rgb(1,2,3)}\n"),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	expected := printerAnswers(test, cases, "default")
	ordinary := execute(test, nil, natives.ordinary, cases)
	if ordinary.exitCode != 0 || len(ordinary.stderr) != 0 || string(ordinary.stdout) != expected {
		test.Fatalf(
			"ordinary output must survive: %d %s %s",
			ordinary.exitCode,
			ordinary.stderr,
			firstDifference(string(ordinary.stdout), expected),
		)
	}
	options := "ASAN_OPTIONS=detect_leaks=0"
	if mutation.body == "" {
		clean := execute(test, []string{options}, natives.sanitized, cases)
		if clean.exitCode != 0 || len(clean.stderr) != 0 || string(clean.stdout) != expected {
			test.Fatalf("only leak detection should catch omitted releases: %d %s", clean.exitCode, clean.stderr)
		}
		options = "ASAN_OPTIONS=detect_leaks=1"
	}
	caught := execute(test, []string{options}, natives.sanitized, cases)
	if caught.exitCode == 0 || !strings.Contains(string(caught.stderr), mutation.report) {
		test.Fatalf("memory mutant survived: %d %s", caught.exitCode, caught.stderr)
	}
	for _, line := range strings.Split(string(caught.stderr), "\n") {
		if strings.Contains(line, "SUMMARY:") || strings.Contains(line, "runtime error:") {
			test.Logf("only %s caught: %s", mutation.name, line)
		}
	}
}

func TestProduct_CssComposedMemoryAddressMutant(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux sanitizer harness proof")
	}
	composedMemoryProduct(test, 0)
}
func TestProduct_CssComposedMemoryUndefinedBehaviorMutant(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux sanitizer harness proof")
	}
	composedMemoryProduct(test, 1)
}
func TestProduct_CssComposedMemoryLeakMutant(test *testing.T) {
	test.Parallel()
	if runtime.GOOS != "linux" {
		test.Skip("Linux sanitizer harness proof")
	}
	composedMemoryProduct(test, 2)
}

// Every memory mutation has its product and its test: composedMemoryOnce and composedMemoryProducts hold three.
func TestComposedMemoryChecksCanFailCoversEveryMutation(test *testing.T) {
	test.Parallel()
	if len(composedMemoryMutations) != len(composedMemoryProducts) {
		test.Fatalf(
			"%d memory mutations, %d products and tests: add a TestProduct_ and a TestComposedMemoryChecksCanFail_ per mutation",
			len(composedMemoryMutations),
			len(composedMemoryProducts),
		)
	}
}

func TestComposedMemoryChecksCanFail_AddressSanitizer(test *testing.T) {
	test.Parallel()
	composedMemoryCheck(test, 0)
}
func TestComposedMemoryChecksCanFail_UndefinedBehaviorSanitizer(test *testing.T) {
	test.Parallel()
	composedMemoryCheck(test, 1)
}
func TestComposedMemoryChecksCanFail_LeakSanitizer(test *testing.T) {
	test.Parallel()
	composedMemoryCheck(test, 2)
}
