package native

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/bounded_run"
)

// Every translation unit is a separate product and test, including optional
// runtime features. The inventory test makes adding a C file require an owner.
func gccRuntimeUnit(test *testing.T, name string) string {
	return gccRuntimeProduct(test, name, "")
}

func gccRuntimeProduct(test *testing.T, name, mutant string) string {
	test.Helper()
	compiler := gccAuditCompiler(test)
	files, flags, _, _, gccAuditRuntimeInputsError := gccAuditRuntimeInputs(
		native_runtime.Options{Count: true, ProgramRegion: true},
	)
	if gccAuditRuntimeInputsError != nil {
		test.Fatal(gccAuditRuntimeInputsError)
	}
	// --target= is clang's, and gcc refuses it: a gcc portability build is the host's, so it names no triple.
	flags = slices.DeleteFunc(flags, func(flag string) bool {
		return flag == "-Wcast-function-type-strict" ||
			flag == "-Wno-self-assign" ||
			flag == "-Werror" ||
			strings.HasPrefix(flag, "-Werror=") ||
			strings.HasPrefix(flag, "--target=")
	})
	flags = append(
		flags,
		"-Werror=array-bounds",
		"-Werror=maybe-uninitialized",
		"-Werror=stringop-overflow",
		"-Werror=infinite-recursion",
	)
	headers, headersReadError := native_runtime.HeadersRead(files, flags, compiler)
	if headersReadError != nil {
		test.Fatal(headersReadError)
	}
	inputs := build_cache.Inputs{
		Name: "gcc-runtime-" + name + mutant,
		Files: []string{
			"go.mod",
			"go/compiler/native_runtime/c",
			"go/compiler/bridge/typescript_go/tsgo.h",
			"go/compiler/native/gcc_runtime_test.go",
			"go/compiler/native/gcc_units_test.go",
			"go/compiler/native/gcc_invariants_test.go",
			"go/compiler/native/native.go",
			"go/compiler/native_runtime/options.go",
			"go/compiler/native_runtime/library.go",
			"go/compiler/native_runtime/runtime_request.go",
			"go/compiler/native_runtime/target.go",
		},
		Flags:     native_runtime.PortableKeyParts(files, flags, compiler, headers),
		Toolchain: []string{build_cache.Tool(compiler, "--version")},
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		found := false
		for _, file := range files {
			if file.Name == name {
				found = true
				if mutant != "" {
					text := string(file.Contents)
					before, after := "", ""
					if mutant == "recursion" {
						before = "double adamic_math_sin(double x) {"
						after = before + "\n return adamic_math_sin(x);"
					} else {
						spec := gccInvariants[mutant]
						before = spec.guard
						after = "/* guard removed */"
					}
					if strings.Count(text, before) != 1 {
						return fmt.Errorf("GCC mutant seam missing: %s", mutant)
					}
					file.Contents = []byte(strings.Replace(text, before, after, 1))
				}
			}
			if strings.HasSuffix(file.Name, ".h") || file.Name == name {
				if writeError := os.WriteFile(
					filepath.Join(directory, file.Name),
					file.Contents,
					0o600,
				); writeError != nil {
					return writeError
				}
			}
		}
		if !found {
			return fmt.Errorf("runtime unit disappeared: %s", name)
		}
		arguments := append(
			append(slices.Clone(flags), native_runtime.PrefixMaps(directory, "/adamic-runtime")...),
			"-c",
			name,
			"-o",
			"unit.o",
		)
		command, release := bounded_run.Command(45*time.Second, compiler, arguments...)
		defer release()
		command.Dir = directory
		output, combinedOutputError := command.CombinedOutput()
		if mutant == "" {
			if combinedOutputError != nil {
				return fmt.Errorf("GCC %s: %w\n%s", name, combinedOutputError, output)
			}
		} else {
			diagnostic := gccMutantDiagnostic(mutant)
			if combinedOutputError == nil {
				return fmt.Errorf("GCC mutant %s survived: it compiled\n%s", mutant, output)
			}
			if !strings.Contains(string(output), diagnostic) {
				return fmt.Errorf("GCC mutant %s survived: %w\n%s", mutant, combinedOutputError, output)
			}
		}
		return os.WriteFile(filepath.Join(directory, "diagnostics"), output, 0o600)
	})
}

func checkGccRuntimeUnit(test *testing.T, name string) {
	test.Helper()
	directory := gccRuntimeUnit(test, name)
	diagnostics, readError := os.ReadFile(filepath.Join(directory, "diagnostics"))
	if readError != nil {
		test.Fatal(readError)
	}
	if len(diagnostics) != 0 {
		test.Logf("GCC advisory warnings for %s:\n%s", name, diagnostics)
	}
}
func TestGccRuntimeInventory(test *testing.T) {
	test.Parallel()
	files, readRuntimeError := native_runtime.ReadRuntime(native_runtime.Sources, "c")
	if readRuntimeError != nil {
		test.Fatal(readRuntimeError)
	}
	var names []string
	for _, file := range files {
		if strings.HasSuffix(file.Name, ".c") {
			names = append(names, file.Name)
		}
	}
	if !slices.Equal(names, gccRuntimeUnits) {
		test.Fatalf(
			"give each runtime C file its own audit product and test: got %v; pinned %v",
			names,
			gccRuntimeUnits,
		)
	}
}

func gccMutantDiagnostic(mutant string) string {
	switch mutant {
	case "DTOA":
		return "-Werror=array-bounds"
	case "Reduction":
		return "-Werror=maybe-uninitialized"
	case "Map":
		return "-Werror=stringop-overflow"
	case "recursion":
		return "-Werror=infinite-recursion"
	}
	panic(mutant)
}
func checkGccDiagnosticMutant(test *testing.T, name, mutant string) {
	test.Helper()
	data, readError := os.ReadFile(filepath.Join(gccRuntimeProduct(test, name, mutant), "diagnostics"))
	if readError != nil {
		test.Fatal(readError)
	}
	if !strings.Contains(string(data), gccMutantDiagnostic(mutant)) {
		test.Fatalf("mutant not caught: %s", data)
	}
	test.Logf("%s rejected: %s", mutant, gccMutantDiagnostic(mutant))
}
func TestProduct_GccDiagnosticDtoaMutant(test *testing.T) {
	test.Parallel()
	gccRuntimeProduct(test, "dtoa.c", "DTOA")
}
func TestProduct_GccDiagnosticReductionMutant(test *testing.T) {
	test.Parallel()
	gccRuntimeProduct(test, "ieee754.c", "Reduction")
}
func TestProduct_GccDiagnosticMapMutant(test *testing.T) {
	test.Parallel()
	gccRuntimeProduct(test, "map.c", "Map")
}
func TestProduct_GccDiagnosticRecursionMutant(test *testing.T) {
	test.Parallel()
	gccRuntimeProduct(test, "ieee754.c", "recursion")
}
func TestGccDiagnosticDtoaMutant(test *testing.T) {
	test.Parallel()
	checkGccDiagnosticMutant(test, "dtoa.c", "DTOA")
}
func TestGccDiagnosticReductionMutant(test *testing.T) {
	test.Parallel()
	checkGccDiagnosticMutant(test, "ieee754.c", "Reduction")
}
func TestGccDiagnosticMapMutant(test *testing.T) {
	test.Parallel()
	checkGccDiagnosticMutant(test, "map.c", "Map")
}
func TestGccDiagnosticRecursionMutant(test *testing.T) {
	test.Parallel()
	checkGccDiagnosticMutant(test, "ieee754.c", "recursion")
}

// Match the existing portability tests' executable lookup and version query,
// and require `GNU` GCC: clang under the gcc name is not this audit.
func gccAuditCompiler(test *testing.T) string {
	test.Helper()
	if goruntime.GOOS != "linux" {
		test.Skip("GNU gcc audits run on Linux; macOS gcc is clang")
	}
	compiler, lookPathError := exec.LookPath("gcc")
	if lookPathError != nil {
		test.Fatal(lookPathError)
	}
	command, release := bounded_run.Command(5*time.Second, compiler, "--version")
	defer release()
	version, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil || !strings.Contains(string(version), "Free Software Foundation") {
		test.Fatalf("GNU GCC required: %v\n%s", combinedOutputError, version)
	}
	return compiler
}

// Cover compiler-only regex and checker bridge bodies as well as emitter features.
// The bridge `ABI` header is keyed and copied with the runtime, just as BuildTsGo does.
func gccAuditRuntimeInputs(
	options native_runtime.Options,
) ([]native_runtime.RuntimeFile, []string, string, string, error) {
	var features []string
	for _, feature := range native_runtime.RuntimeFeatures() {
		features = append(features, "-D"+feature+"=1")
	}
	features = append(features, "-DADAMIC_REGEXP_RUNTIME_COMPILER=1", "-DADAMIC_TSGO=1")
	files, flags, compiler, version, runtimeInputsError := native_runtime.RuntimeInputs("", options, features)
	if runtimeInputsError != nil {
		return nil, nil, "", "", runtimeInputsError
	}
	header, readError := os.ReadFile("../bridge/typescript_go/tsgo.h")
	if readError != nil {
		return nil, nil, "", "", readError
	}
	files = append(files, native_runtime.RuntimeFile{Name: "tsgo.h", Contents: header})
	return files, flags, compiler, version, nil
}
