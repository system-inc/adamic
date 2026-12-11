package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

// BuildLean refuses a wasm32-wasi target before it reads anything, so the WASI_SYSROOT runtime_products'
// leanEnvironment lets its reach name, read by Flags for wasm32-wasi alone, is never read on its path: the census
// follows every call and can't tell Flags is called only after the refusal, so this holds it. Handed wasm32-wasi while
// WASI_SYSROOT names a directory that isn't there, with a compiler and a source that aren't there either, it fails with
// its own refusal, not ValidateOptions' (WASI_SYSROOT is not a directory) or a read's, and makes nothing beside its
// output, not even its build directory. Mutants: BuildLean validating its options first; the refusal moved after the
// source's read.
// Not parallel: test.Setenv changes the process environment variable WASI_SYSROOT.
func TestBuildLeanRefusesATargetFirst(test *testing.T) {
	directory := test.TempDir()
	test.Setenv("WASI_SYSROOT", filepath.Join(directory, "absent-sysroot"))
	output := filepath.Join(directory, "output")
	if createDirectoryError := os.Mkdir(output, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	buildLeanError := BuildLean(
		filepath.Join(directory, "absent-clang"),
		filepath.Join(directory, "absent.c"),
		filepath.Join(directory, "absent-archive"),
		filepath.Join(output, "native"),
		native_runtime.Options{Target: "wasm32-wasi"},
		nil,
	)
	if buildLeanError == nil || !strings.HasPrefix(
		buildLeanError.Error(),
		"native: a lean build is one native translation unit, with no wasm32-wasi target",
	) {
		test.Fatalf("a wasm32-wasi lean build: %v, want BuildLean's refusal of a target", buildLeanError)
	}
	entries, readDirectoryError := os.ReadDir(output)
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	if len(entries) > 0 {
		test.Fatalf("a refused lean build made %v beside its output", entries)
	}
}

// BuildLean runs only the compiler it's handed by an absolute path: a bare name would be found on `PATH` or under the
// tools directories, which no key names. Refused before it reads anything or makes its build directory.
func TestBuildLeanRefusesACompilerByName(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	output := filepath.Join(directory, "output")
	if createDirectoryError := os.Mkdir(output, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	buildLeanError := BuildLean(
		"clang",
		filepath.Join(directory, "absent.c"),
		filepath.Join(directory, "absent-archive"),
		filepath.Join(output, "native"),
		native_runtime.Options{},
		nil,
	)
	if buildLeanError == nil ||
		!strings.Contains(buildLeanError.Error(), "runs the compiler it's handed by its absolute path") {
		test.Fatalf("a lean build handed clang by name: %v, want its refusal", buildLeanError)
	}
	if entries, readDirectoryError := os.ReadDir(output); readDirectoryError != nil || len(entries) > 0 {
		test.Fatalf("a refused lean build made %v beside its output: %v", entries, readDirectoryError)
	}
}
