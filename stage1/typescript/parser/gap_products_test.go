package parser

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/compiler_inputs"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// gapNative is a gap program's native build as a keyed product, built ahead by its TestProduct_ below, so no gap test
// compiles C inside its own run (#tze35sy). TestClosedStrongAstParentGap built a sanitized and a counted native in its
// run, 29.1 s of stage1/typescript/parser's 72.7 s unit on Adam at load 58 (Nov 5), and the package's other gaps each
// built one. relative is the program's path in this package; directory, when set, is a directory of the program's own
// that it imports from, keyed whole. The key is the lowering compiler's files, the program's, this file, the options
// and what clang reads.
func gapNative(test *testing.T, relative, directory string, options native_runtime.Options) string {
	test.Helper()
	files := append(
		compiler_inputs.Lowering(),
		"stage1/typescript/parser/"+relative,
		"stage1/typescript/parser/gap_products_test.go",
	)
	if directory != "" {
		files = append(files, "stage1/typescript/parser/"+directory)
	}
	flags := append(
		[]string{"load.Load", "lower.Lower", "native.C", fmt.Sprintf("options=%+v", options)},
		native_runtime.Flags(options)...,
	)
	for _, name := range []string{
		"ADAMIC_NATIVE_SPLIT",
		"CPATH",
		"C_INCLUDE_PATH",
		"LIBRARY_PATH",
		"SDKROOT",
		"MACOSX_DEPLOYMENT_TARGET",
	} {
		flags = append(flags, name+"="+os.Getenv(name))
	}
	inputs := build_cache.Inputs{
		Name:      fmt.Sprintf("parser gap %s native %+v", relative, options),
		Files:     files,
		Flags:     flags,
		Toolchain: []string{runtime.Version(), build_cache.CompilerReport("clang")},
	}
	product := build_cache.Product(test, inputs, func(out string) error {
		path, absolutePathError := filepath.Abs(relative)
		if absolutePathError != nil {
			return absolutePathError
		}
		program, loadError := load.Load([]string{path})
		if loadError != nil {
			return fmt.Errorf("Load: %w", loadError)
		}
		lowered, lowerError := lower.Lower(context.Background(), program)
		if lowerError != nil {
			return fmt.Errorf("Lower: %w", lowerError)
		}
		return native.Build(native.C(lowered), filepath.Join(out, "native"), options)
	})
	return filepath.Join(product, "native")
}

func TestProduct_GapStrongAstParentSanitized(test *testing.T) {
	test.Parallel()
	gapNative(test, "gaps/1_strong_ast_parent.ts", "", native_runtime.Options{Sanitize: true})
}

func TestProduct_GapStrongAstParentCounted(test *testing.T) {
	test.Parallel()
	gapNative(test, "gaps/1_strong_ast_parent.ts", "", native_runtime.Options{Count: true})
}

func TestProduct_GapPushSpreadSanitized(test *testing.T) {
	test.Parallel()
	gapNative(test, "gaps/2_push_spread.ts", "", native_runtime.Options{Sanitize: true})
}

func TestProduct_GapOptionalFunctionValueSanitized(test *testing.T) {
	test.Parallel()
	gapNative(test, "gaps/5_optional_function_value.ts", "", native_runtime.Options{Sanitize: true})
}

func TestProduct_GapConditionalEmptyArraySanitized(test *testing.T) {
	test.Parallel()
	gapNative(test, "gaps/6_conditional_empty_array.ts", "", native_runtime.Options{Sanitize: true})
}

func TestProduct_TypeOnlyImportCycleSanitized(test *testing.T) {
	test.Parallel()
	gapNative(
		test,
		"testdata/type_import_cycle/entry.a",
		"testdata/type_import_cycle",
		native_runtime.Options{Sanitize: true},
	)
}
