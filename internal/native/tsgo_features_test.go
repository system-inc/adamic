package native

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/internal/toolchain"
)

// The checker-archive build includes tsgo_runtime.h, and with it adamic.h, before main.c's own
// #defines, so the features it turns on have to arrive as flags. Without them the
// closure-convention method tables meet adamic.h's older entry type and clang refuses the C.
func TestTSGoBuildSeesTheProgramsFeatures(test *testing.T) {
	test.Parallel()
	loaded, err := load.Load([]string{filepath.Join("..", "oracle", "testdata", "arguments_length_extended.a")})
	if err != nil {
		test.Fatal(err)
	}
	program, err := lower.Lower(context.Background(), loaded)
	if err != nil {
		test.Fatal(err)
	}
	source := C(program)
	directory := test.TempDir()
	entries, err := native_runtime.Sources.ReadDir("c")
	if err != nil {
		test.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		contents, err := native_runtime.Sources.ReadFile("c/" + entry.Name())
		if err != nil {
			test.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, entry.Name()), contents, 0o644); err != nil {
			test.Fatal(err)
		}
	}
	main := filepath.Join(directory, "main.c")
	if err := os.WriteFile(main, []byte("#include \"tsgo_runtime.h\"\n"+source), 0o644); err != nil {
		test.Fatal(err)
	}
	compile := func(flags []string) error {
		arguments := append(append([]string{"-fsyntax-only", "-I" + directory}, flags...), main)
		output, err := toolchain.Command("clang", arguments...).CombinedOutput()
		if err != nil {
			return &compileError{output}
		}
		return nil
	}
	if len(native_runtime.FeatureFlags(source)) == 0 {
		test.Fatal("arguments_length_extended.a no longer turns on a runtime feature; pick a program that does")
	}
	if err := compile(tsgoFlags(source, native_runtime.Options{})); err != nil {
		test.Fatalf("the checker-archive build's main.c doesn't compile with the program's features: %v", err)
	}
	// The test can fail: without the flags, the same C is the gate's red.
	if err := compile(append(native_runtime.Flags(native_runtime.Options{}), "-DADAMIC_TSGO")); err == nil {
		test.Fatal("main.c compiled without its feature flags, so this test no longer covers the include order")
	}
}

type compileError struct{ output []byte }

func (e *compileError) Error() string { return string(e.output) }
