package oracle

import (
	"bytes"
	"fmt"
	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/leak_check"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Each allocator witness is a solo Node/native/JavaScript, `WASI` and count case.
func init() {
	for _, name := range []string{"slab_sizes", "reuse_handover_fresh"} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{"go/tests/oracle/testdata/" + name + ".a", true, false})
	}
}

// The ordinary oracle checks malloc under ASan and slabs in release. This
// independent product also poisons slab slots, so class-size errors meet ASan.
func allocatorSlabProduct(test *testing.T) string {
	test.Helper()
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/slab_sizes.a"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	code := native.C(program)
	options := native_runtime.Options{Sanitize: true, Count: true}
	request, runtimeRequestForError := native_runtime.RuntimeRequestFor(options, native_runtime.Features(code)...)
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	inputs := build_cache.Inputs{
		Name: "allocator-slab-sizes",
		Files: slices.Concat(compiler_inputs.Lowering(), loweringCode, nodeCode, []string{
			"go/tests/oracle/allocator_witnesses_test.go",
			"go/tests/oracle/testdata/slab_sizes.a",
		}),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Flags:   append(request.Portable, code, "ADAMIC_SLABS=1"),
		Toolchain: []string{
			build_cache.Tool(request.Compiler, "--target="+request.Options.Target, "--version"),
			build_cache.Tool(request.Archiver, "--version"),
			build_cache.Tool("node", "--version"),
		},
	}
	return build_cache.Product(test, inputs, func(output string) error {
		truth := onNode(test, path)
		if truth.exitCode != 0 || len(truth.stderr) != 0 {
			return fmt.Errorf("Node failed: %+v", truth)
		}
		if writeError := os.WriteFile(filepath.Join(output, "truth"), truth.stdout, 0o600); writeError != nil {
			return writeError
		}
		snapshot := test.TempDir()
		// Reads: go/compiler/native_runtime/c/*
		files, readDirectoryError := os.ReadDir(filepath.Join(repository, "go/compiler/native_runtime/c"))
		if readDirectoryError != nil {
			return readDirectoryError
		}
		for _, file := range files {
			if file.IsDir() {
				continue
			}
			data, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c", file.Name()))
			if readError != nil {
				return readError
			}
			if file.Name() == "adamic.h" || filepath.Ext(file.Name()) == ".c" {
				data = append([]byte("#define ADAMIC_SLABS 1\n"), data...)
			}
			if writeError := os.WriteFile(filepath.Join(snapshot, file.Name()), data, 0o600); writeError != nil {
				return writeError
			}
		}
		library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(snapshot, code, options)
		if runtimeLibraryForSourceError != nil {
			return runtimeLibraryForSourceError
		}
		if buildWithRuntimeError := native.BuildWithRuntime(
			code,
			filepath.Join(output, "control"),
			options,
			library,
		); buildWithRuntimeError != nil {
			return buildWithRuntimeError
		}
		// Only heap.c is recompiled for the undersize mutant. Keep every other
		// object and the exact shipping headers from the control archive.
		changed := test.TempDir()
		headers, readDirectoryError := os.ReadDir(filepath.Dir(library))
		if readDirectoryError != nil {
			return readDirectoryError
		}
		for _, header := range headers {
			if filepath.Ext(header.Name()) != ".h" {
				continue
			}
			data, readError := os.ReadFile(filepath.Join(filepath.Dir(library), header.Name()))
			if readError != nil {
				return readError
			}
			if writeError := os.WriteFile(filepath.Join(changed, header.Name()), data, 0o600); writeError != nil {
				return writeError
			}
		}
		heap, readError := os.ReadFile(filepath.Join(snapshot, "heap.c"))
		if readError != nil {
			return readError
		}
		old := "heap = take((size - 1) / GRANULE, &number);"
		if strings.Count(string(heap), old) != 1 {
			return fmt.Errorf("missing allocation-size seam")
		}
		text := strings.Replace(
			string(heap),
			old,
			"heap = take((size - 1) / GRANULE == 0 ? 0 : (size - 1) / GRANULE - 1, &number);",
			1,
		)
		if writeError := os.WriteFile(filepath.Join(changed, "heap.c"), []byte(text), 0o600); writeError != nil {
			return writeError
		}
		object := filepath.Join(changed, "heap.o")
		// The scratch directory's name carries the build and a random suffix, so as native compiles its own runtime
		// (library.go) it's mapped out of everything the compile records of a path, under each spelling of it, and
		// heap.c is compiled from inside it by its bare name, which is what the sanitizers' source locations record:
		// either one left out made two builds of one key differ (#d32jbpx).
		flags := append(native_runtime.SourceFlags(code, options), "-ffile-prefix-map="+changed+"=/adamic-runtime")
		if real, resolveSymlinksError := filepath.EvalSymlinks(
			changed,
		); resolveSymlinksError == nil && real != changed {
			flags = append(flags, "-ffile-prefix-map="+real+"=/adamic-runtime")
		}
		flags = append(flags, "-I", changed, "-c", "heap.c", "-o", object)
		if data, combinedOutputError := toolchain.CommandIn(
			changed,
			request.Compiler,
			flags...,
		).CombinedOutput(); combinedOutputError != nil {
			return fmt.Errorf("mutant must compile: %w: %s", combinedOutputError, data)
		}
		archive, readError := os.ReadFile(library)
		if readError != nil {
			return readError
		}
		mutant := filepath.Join(changed, "runtime.a")
		if writeError := os.WriteFile(mutant, archive, 0o600); writeError != nil {
			return writeError
		}
		if data, combinedOutputError := toolchain.Command(
			request.Archiver,
			"r",
			mutant,
			object,
		).CombinedOutput(); combinedOutputError != nil {
			return fmt.Errorf("mutant archive: %w: %s", combinedOutputError, data)
		}
		return native.BuildWithRuntime(code, filepath.Join(output, "undersize"), options, mutant)
	})
}
func TestProduct_AllocatorSlabSizes(test *testing.T) { test.Parallel(); allocatorSlabProduct(test) }
func TestAllocatorSlabSizesSanitized(test *testing.T) {
	test.Parallel()
	product := allocatorSlabProduct(test)
	truth, readError := os.ReadFile(filepath.Join(product, "truth"))
	if readError != nil {
		test.Fatal(readError)
	}
	result := executeWith(
		test,
		[]string{"ASAN_OPTIONS=detect_leaks=1:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"},
		filepath.Join(product, "control"),
	)
	if report := leak_check.Unbalanced(leakRun(result)); report != "" {
		test.Fatal(report)
	}
	if !bytes.Equal(result.stdout, truth) || len(leak_check.CountsLine.ReplaceAll(result.stderr, nil)) != 0 {
		test.Fatalf("Node %q, slab result %+v", truth, result)
	}
}
func TestAllocatorSlabSizesUndersizeMutant(test *testing.T) {
	test.Parallel()
	result := executeWith(
		test,
		[]string{"ASAN_OPTIONS=detect_leaks=0:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"},
		filepath.Join(allocatorSlabProduct(test), "undersize"),
	)
	if result.exitCode == 0 || !bytes.Contains(result.stderr, []byte("ERROR: AddressSanitizer: use-after-poison")) {
		test.Fatalf("undersize mutant not caught by ASan: %+v", result)
	}
	test.Log("caught undersized slab storage by ASan use-after-poison")
}

// Giving a fresh temporary up before later arguments finish strands it when
// a later argument throws. Plant that compiler defect only through an overlay.
var allocatorFreshMutation = build_cache.Mutation{
	File:   "go/compiler/native/emitter_reuse.go",
	Before: "if slices.Contains(nativeEmitter.owned, value) {\n\t\treturn value\n\t}",
	After:  "if index := slices.Index(nativeEmitter.owned, value); index >= 0 {\n\t\tnativeEmitter.owned = slices.Delete(nativeEmitter.owned, index, index+1)\n\t\treturn value\n\t}",
}

func allocatorFreshCompiler(test *testing.T) string {
	test.Helper()
	return build_cache.GoBuildInMutated(
		test,
		"",
		"allocator-fresh-mutant",
		"./go/command/adamic",
		nil,
		[]build_cache.Mutation{allocatorFreshMutation},
	)
}
func TestProduct_AllocatorFreshHandoverCompiler(test *testing.T) {
	test.Parallel()
	allocatorFreshCompiler(test)
}
func TestAllocatorFreshHandoverMutant(test *testing.T) {
	test.Parallel()
	fixture, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/reuse_handover_fresh.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	binary := filepath.Join(test.TempDir(), "fresh-mutant")
	built := executeWith(
		test,
		nil,
		allocatorFreshCompiler(test),
		"build",
		fixture,
		"-o",
		binary,
		"--sanitize",
		"--count",
	)
	if built.exitCode != 0 {
		test.Fatalf("mutant must compile: %+v", built)
	}
	result := executeWith(
		test,
		[]string{"ASAN_OPTIONS=detect_leaks=1:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"},
		binary,
	)
	if result.exitCode == 0 || !bytes.Contains(result.stderr, []byte("LeakSanitizer: detected memory leaks")) {
		test.Fatalf("early fresh handover not caught by leaks: %+v", result)
	}
	test.Log("caught compiler fresh handover before argument completion by LeakSanitizer")
}
