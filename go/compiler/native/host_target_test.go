package native

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

// Not parallel: test.Setenv changes the process environment variable WASI_SYSROOT.
func TestWasiHostTargetRefusals(test *testing.T) {
	// This is a lexer/public-boundary unit: every Build must refuse before clang.
	// Isolate it from the SDK version probe, tested separately and by the real `WASI` gate: a stand-in clang beside the
	// sysroot reports the pinned release's version (native_runtime's wasiClangVersion) and runs nothing else.
	sdk := test.TempDir()
	sysroot := filepath.Join(sdk, "share", "wasi-sysroot")
	if createDirectoryError := os.MkdirAll(sysroot, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if createDirectoryError := os.MkdirAll(filepath.Join(sdk, "bin"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if writeError := child_guard.WriteProgram(
		filepath.Join(sdk, "bin", "clang"),
		[]byte("#!/bin/sh\necho 'clang version 20.1.8-wasi-sdk (a stand-in)'\n"),
	); writeError != nil {
		test.Fatal(writeError)
	}
	test.Setenv("WASI_SYSROOT", sysroot)
	for name, want := range wasiHostRefusals {
		test.Run(name, func(test *testing.T) {
			// The parent's `WASI_SYSROOT` stays set until every subtest ends, and each only reads it.
			test.Parallel()
			source := "void example(void) { " + name + "(); }"
			var refused *TargetRefused
			if validateBuildError := validateBuild(
				source,
				native_runtime.Options{Target: "wasm32-wasi"},
			); !errors.As(validateBuildError, &refused) || *refused != want {
				test.Fatalf("want %v, got %v", want, validateBuildError)
			}
			output := filepath.Join(test.TempDir(), "refused.wasm")
			for _, buildError := range []error{
				Build(source, output, native_runtime.Options{Target: "wasm32-wasi"}),
				BuildFlags(source, output, native_runtime.Options{Target: "wasm32-wasi"}, nil),
			} {
				if !errors.As(buildError, &refused) || *refused != want {
					test.Fatalf("public build boundary lost refusal: %v", buildError)
				}
			}

			if validateBuildError := validateBuild(source, native_runtime.Options{}); validateBuildError != nil {
				test.Fatal(validateBuildError)
			}
			for _, data := range []string{
				"/* " + name + " */",
				"// " + name + "\n",
				`const char *text = "` + name + `\?";`,
			} {
				if validateBuildError := validateBuild(
					data,
					native_runtime.Options{Target: "wasm32-wasi"},
				); validateBuildError != nil {
					test.Fatalf("data was refused: %v", validateBuildError)
				}
			}
			if !strings.Contains(refused.Error(), want.Reason) {
				test.Fatal(refused)
			}
		})
	}
}

// __filename and __dirname, bound in a bundled image's .ts files, are refused on wasm32-wasi by name, as
// process.argv is (Adamic's ruling, Nov 6, #redxes2): a read's C names its runtime function, and that function's row
// refuses it as the binding the program wrote. TestWasiHostTargetRefusals holds every row to the build boundary.
// Mutants: either row taken out of wasiHostRefusals, or nodeProcessCall mapping its operation to another function.
func TestWasiRefusesCommonJsModuleValuesByName(test *testing.T) {
	test.Parallel()
	for _, one := range []struct {
		operation, function string
		want                TargetRefused
	}{
		{"filename", "adamic_node_filename", TargetRefused{"__filename", "WASI has no executable paths"}},
		{"dirname", "adamic_node_dirname", TargetRefused{"__dirname", "WASI has no executable paths"}},
	} {
		test.Run(one.operation, func(test *testing.T) {
			test.Parallel()
			program := &ir.Program{Source: "commonjs.ts", Main: []ir.Statement{
				ir.WriteLine{Stream: ir.Stdout, Value: ir.ProcessCall{Operation: one.operation, Of: ir.String}},
			}}
			if code := C(program); !strings.Contains(code, one.function+"()") {
				test.Fatalf("a read of %s doesn't call %s", one.want.Member, one.function)
			}
			if refusal, found := wasiHostRefusals[one.function]; !found || refusal != one.want {
				test.Fatalf("want %v, got %v (found %t)", one.want, refusal, found)
			}
		})
	}
}

// A Stats' fields wasm32-wasi's filestat has no answer for are refused by name (#6xfkdwj): a static read
// of each lowers to its own operation (ir.StatsFieldOperations), whose C names its runtime function, and
// that function's row refuses it as the field the program read. TestWasiHostTargetRefusals holds every
// row to the build boundary. Mutants: a row taken out of wasiHostRefusals, or two fields' operations
// sharing one function, and the field reads wasi-libc's zero or type-only mode.
func TestWasiRefusesStatsFieldsByName(test *testing.T) {
	test.Parallel()
	functions := map[string]bool{}
	for _, field := range ir.DynamicKeyedStatsFieldNames {
		test.Run(field, func(test *testing.T) {
			test.Parallel()
			operation, found := ir.StatsFieldOperations[field]
			if !found {
				test.Fatalf("no operation reads %s", field)
			}
			of := ir.Number
			if field == "birthtime" {
				of = ir.Object
			}
			stat := ir.NodeFsFile{
				Operation: "stat",
				Arguments: []ir.Expression{ir.StringConstant{Index: 0}, ir.BooleanConstant{Value: true}},
				Of:        ir.Object,
			}
			read := ir.NodeFsFile{Operation: operation, Arguments: []ir.Expression{stat}, Of: of}
			program := &ir.Program{
				Source:  "stats.ts",
				Strings: []string{"."},
				Main:    []ir.Statement{ir.Evaluate{Value: read}},
			}
			function := "adamic_fs_file_" + operation
			if code := C(program); !strings.Contains(code, function+"(") {
				test.Fatalf("a read of %s doesn't call %s", field, function)
			}
			want := TargetRefused{"fs.Stats." + field, ""}
			if refusal, found := wasiHostRefusals[function]; !found ||
				refusal.Member != want.Member ||
				!strings.Contains(refusal.Reason, "filestat") {
				test.Fatalf("want a refusal of %s, got %v (found %t)", want.Member, refusal, found)
			}
		})
		functions["adamic_fs_file_"+ir.StatsFieldOperations[field]] = true
	}
	if len(functions) != len(ir.DynamicKeyedStatsFieldNames) {
		test.Fatalf("%d fields read through %d functions", len(ir.DynamicKeyedStatsFieldNames), len(functions))
	}
}
