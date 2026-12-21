package native

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

func gccArithmeticProduct(test *testing.T) string {
	test.Helper()
	compiler := gccAuditCompiler(test)
	cpu, why, ok := fusingProcessor()
	if !ok {
		test.Skip(why)
	}
	// --target= is clang's, and gcc refuses it: a gcc portability build is the host's, so it names no triple.
	flags := slices.DeleteFunc(native_runtime.Flags(native_runtime.Options{Cpu: cpu}), func(flag string) bool {
		return flag == "-Wcast-function-type-strict" ||
			flag == "-Wno-self-assign" ||
			strings.HasPrefix(flag, "--target=")
	})
	files := []native_runtime.RuntimeFile{{Name: "main.c", Contents: []byte(fusedHarness)}}
	headers, headersReadError := native_runtime.HeadersRead(files, flags, compiler)
	if headersReadError != nil {
		test.Fatal(headersReadError)
	}
	// Reads: go.mod
	inputs := build_cache.Inputs{
		Name: "gcc-arithmetic",
		Files: []string{
			"go.mod",
			"go/compiler/bridge/typescript_go/tsgo.h",
			"go/compiler/native/gcc_arithmetic_test.go",
			"go/compiler/native/contract_test.go",
			"go/compiler/native/native.go",
			"go/compiler/native_runtime/options.go",
			"go/compiler/native_runtime/library.go",
			"go/compiler/native_runtime/runtime_request.go",
			"go/compiler/native_runtime/target.go",
		},
		Flags:     native_runtime.PortableKeyParts(files, flags, compiler, headers),
		Toolchain: []string{build_cache.Tool(compiler, "--version"), build_cache.Tool("node", "--version")},
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		if writeError := os.WriteFile(
			filepath.Join(directory, "main.c"),
			[]byte(fusedHarness),
			0o600,
		); writeError != nil {
			return writeError
		}
		for _, variant := range []string{"control", "mutant"} {
			selected := slices.Clone(flags)
			if variant == "mutant" {
				for index, flag := range selected {
					if flag == "-ffp-contract=off" {
						selected[index] = "-ffp-contract=fast"
					}
				}
			}
			arguments := append(
				append(selected, native_runtime.PrefixMaps(directory, "/adamic-gcc-arithmetic")...),
				"main.c",
				"-o",
				variant,
			)
			command := exec.CommandContext(test.Context(), compiler, arguments...)
			command.Dir = directory
			// gcc's output read to its end, with no timer deciding when (child_guard.CaptureCombined, #vrtg2dq).
			var output bytes.Buffer
			captureError := child_guard.CaptureCombined(test_deadline.Context(test), command, &output)
			if captureError != nil {
				return fmt.Errorf("GCC arithmetic %s: %w %s", variant, captureError, output.Bytes())
			}
		}
		return nil
	})
}
func checkGccArithmetic(test *testing.T, mutant bool) {
	test.Helper()
	variant := "control"
	if mutant {
		variant = "mutant"
	}
	truth := inlineArrayRun(test, "node", "-e", "const a=.1,b=10,c=1,x=1/3; console.log(a*b-c,x*3-c,x*x-x*x)")
	got := inlineArrayRun(test, filepath.Join(gccArithmeticProduct(test), variant))
	if truth.exit != 0 || string(truth.stdout) != "0 0 0\n" || got.exit != 0 || len(got.stderr) != 0 {
		test.Fatalf("Node %+v GCC %+v", truth, got)
	}
	same := string(got.stdout) == string(truth.stdout)
	if same == mutant {
		test.Fatalf("%s: Node %q GCC %q", variant, truth.stdout, got.stdout)
	}
	test.Logf(
		"Node %q GCC %s %q",
		strings.TrimSpace(string(truth.stdout)),
		variant,
		strings.TrimSpace(string(got.stdout)),
	)
}
func TestProduct_GccArithmetic(test *testing.T) { test.Parallel(); gccArithmeticProduct(test) }
func TestGccArithmeticUnfused(test *testing.T)  { test.Parallel(); checkGccArithmetic(test, false) }
func TestGccArithmeticContractionMutant(test *testing.T) {
	test.Parallel()
	checkGccArithmetic(test, true)
}
