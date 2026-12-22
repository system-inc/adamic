package oracle

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native/runtime_products"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func programRegionRuntimeShard(test *testing.T, variant, group int) {
	test.Helper()
	for index, set := range runtime_products.Sets {
		if index%3 == group {
			runtime_products.ProgramArchive(test, runtime_products.ProgramVariants[variant].Options, set.Features)
		}
	}
}

// programRegionArchive keys the runtime archive a program region recipe's binary links: under options, for C that turns
// on features. A recipe holds that key (build_cache.HoldingProducts), and with it the C compiler, the archiver, the
// system headers and the flags its own C is compiled with.
func programRegionArchive(test *testing.T, options native_runtime.Options, features []string) build_cache.Inputs {
	test.Helper()
	request, runtimeRequestForError := native_runtime.RuntimeRequestFor(options, features...)
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	return runtime_products.Inputs(request)
}

// programRegionFeatures fails a build whose C turns on other features than its recipe named, since it would link an
// archive whose key the recipe doesn't hold.
func programRegionFeatures(code string, named []string) error {
	if features := native_runtime.Features(code); !slices.Equal(features, named) {
		return fmt.Errorf("the C turns on %q and its recipe names %q: name what it turns on", features, named)
	}
	return nil
}

// A changed clang moves the key of the archive a program region binary links, and so the binary's. Mutant: any one
// recipe's archive not held, and a changed clang keeps every flag of its key.
func TestAProgramRegionBinaryIsKeyedByTheCompilerOfItsArchive(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	for name, inputsWith := range map[string]func(build_cache.Inputs) (build_cache.Inputs, error){
		"host": func(archive build_cache.Inputs) (build_cache.Inputs, error) {
			return programHostInputs(root, true, archive)
		},
		"million": func(archive build_cache.Inputs) (build_cache.Inputs, error) {
			return programMillionInputs(root, true, false, archive)
		},
		"parse": func(archive build_cache.Inputs) (build_cache.Inputs, error) {
			return programParseBuildInputs(root, true, false, archive)
		},
	} {
		before, beforeError := inputsWith(build_cache.Inputs{Name: "native-runtime", Toolchain: []string{"clang 20"}})
		after, afterError := inputsWith(build_cache.Inputs{Name: "native-runtime", Toolchain: []string{"clang 21"}})
		if inputsError := errors.Join(beforeError, afterError); inputsError != nil {
			test.Fatal(inputsError)
		}
		if slices.Equal(before.Flags, after.Flags) {
			test.Errorf("a changed clang keeps every flag of %s's key", name)
		}
	}
}

func programRegionBuild(test *testing.T, code, output string, options native_runtime.Options) error {
	test.Helper()
	if !options.ProgramRegion {
		return native.Build(code, output, options)
	}
	library := filepath.Join(runtime_products.ProgramArchive(test, options, native_runtime.Features(code)), "runtime.a")
	return native.BuildWithRuntime(code, output, options, library)
}
func TestProduct_ProgramRuntimesSanitized0(test *testing.T) {
	test.Parallel()
	programRegionRuntimeShard(test, 0, 0)
}
func TestProduct_ProgramRuntimesSanitized1(test *testing.T) {
	test.Parallel()
	programRegionRuntimeShard(test, 0, 1)
}
func TestProduct_ProgramRuntimesSanitized2(test *testing.T) {
	test.Parallel()
	programRegionRuntimeShard(test, 0, 2)
}
func TestProduct_ProgramRuntimesRelease0(test *testing.T) {
	test.Parallel()
	programRegionRuntimeShard(test, 1, 0)
}
func TestProduct_ProgramRuntimesRelease1(test *testing.T) {
	test.Parallel()
	programRegionRuntimeShard(test, 1, 1)
}
func TestProduct_ProgramRuntimesRelease2(test *testing.T) {
	test.Parallel()
	programRegionRuntimeShard(test, 1, 2)
}
func TestProduct_ProgramRuntimesCounted0(test *testing.T) {
	test.Parallel()
	programRegionRuntimeShard(test, 2, 0)
}
func TestProduct_ProgramRuntimesCounted1(test *testing.T) {
	test.Parallel()
	programRegionRuntimeShard(test, 2, 1)
}
func TestProduct_ProgramRuntimesCounted2(test *testing.T) {
	test.Parallel()
	programRegionRuntimeShard(test, 2, 2)
}
