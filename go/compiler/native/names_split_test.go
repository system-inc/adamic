package native_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/compiler/lower"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/listed_program"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// stableSplitPrograms are the programs stableSplitProduct builds. Every product of them names them all, so the build
// floor reads what it's built from.
func stableSplitPrograms() []string {
	return []string{"go/tests/oracle/testdata/async_methods.a", "go/tests/oracle/testdata/entries_record_alias.a"}
}

func stableSplitProduct(test *testing.T, name string) string {
	test.Helper()
	absolute := listed_program.Checked(
		test,
		"../../..",
		stableSplitPrograms(),
		"go/tests/oracle/testdata/"+name+".a",
	)
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work.sum
	inputs := build_cache.Inputs{
		Name: "stable identity split " + name,
		Files: slices.Concat(compiler_inputs.Lowering(), stableSplitPrograms(), []string{
			"go/compiler/native/names_split_test.go",
			"go/tests/oracle/node/node.mjs",
		}),
		Modules:   build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
		Flags:     native_runtime.Flags(native_runtime.Options{Split: true, Sanitize: true, Count: true, Jobs: 2}),
		Toolchain: []string{build_cache.CompilerReport("clang")},
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		checked, loadError := load.Load([]string{absolute})
		if loadError != nil {
			return loadError
		}
		program, lowerError := lower.Lower(context.Background(), checked)
		if lowerError != nil {
			return lowerError
		}
		if name == "async_methods" {
			found := false
			for _, function := range program.Functions {
				if function.Name == "Worker_work" {
					found = true
					if function.Source.Module != "async_methods.a" ||
						len(function.Source.Declaration) != 2 ||
						function.Source.Declaration[0] != "Worker" ||
						function.Source.Declaration[1] != "work" {
						test.Fatal("async method lost source identity")
					}
				}
			}
			if !found {
				test.Fatal("missing async method identity witness")
			}
		} else {
			found := false
			for _, local := range program.Locals {
				if local.Global && local.Name == "alias" {
					found = true
					if local.Source.Module != "entries_record_alias.a" || len(local.Source.Declaration) == 0 {
						test.Fatal("record alias lost source identity")
					}
				}
			}
			if !found {
				test.Fatal("missing record alias identity witness")
			}
		}
		code := native.C(program)
		if writeError := os.WriteFile(filepath.Join(directory, "program.c"), []byte(code), 0o600); writeError != nil {
			return writeError
		}
		if writeError := os.WriteFile(
			filepath.Join(directory, "program.mjs"),
			[]byte(javascript.JavaScript(program)),
			0o600,
		); writeError != nil {
			return writeError
		}
		return native.Build(
			code,
			filepath.Join(directory, "program"),
			native_runtime.Options{Split: true, Sanitize: true, Count: true, Jobs: 2},
		)
	})
}

func stableSplitWitness(test *testing.T, name string) {
	test.Helper()
	directory := stableSplitProduct(test, name)
	run := func(command string, arguments ...string) []byte {
		test.Helper()
		osCommand := exec.CommandContext(test.Context(), command, arguments...)
		osCommand.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
		output, stderr, captureError := child_guard.Capture(test_deadline.Context(test), osCommand)
		if captureError != nil {
			test.Fatalf("%s: %v\n%s", command, captureError, stderr)
		}
		return output
	}
	// This package's tests load go/tests/oracle's fixtures across its testdata by computed names, as here and in
	// emit_speed_test.go, environment_placement_test.go and host_shapes_test.go's reflect_get, so they declare it
	// whole.
	// Reads: go/tests/oracle/testdata/*
	entry, absolutePathError := filepath.Abs("../../tests/oracle/testdata/" + name + ".a")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := run("node", "--disable-warning=ExperimentalWarning", "../../tests/oracle/node/node.mjs", entry)
	for _, actual := range [][]byte{run(
		"node",
		"--disable-warning=ExperimentalWarning",
		"../../tests/oracle/node/node.mjs",
		filepath.Join(directory, "program.mjs"),
	), run(filepath.Join(directory, "program"))} {
		if string(actual) != string(truth) {
			test.Fatalf("split/backend output %q, Node %q", actual, truth)
		}
	}
	code, readError := os.ReadFile(filepath.Join(directory, "program.c"))
	if readError != nil {
		test.Fatal(readError)
	}
	if report := leak_check.Report(test, string(code), filepath.Join(directory, "program")); report != "" {
		test.Fatal(report)
	}
	test.Logf("%s: split, Node, JavaScript, ASan/UBSan and leak check passed", name)
}
func TestProduct_StableIdentityAsyncMethods(test *testing.T) {
	test.Parallel()
	stableSplitProduct(test, "async_methods")
}
func TestProduct_StableIdentityEntriesRecordAlias(test *testing.T) {
	test.Parallel()
	stableSplitProduct(test, "entries_record_alias")
}
func TestStableIdentityAsyncMethodsSplit(test *testing.T) {
	test.Parallel()
	stableSplitWitness(test, "async_methods")
}
func TestStableIdentityEntriesRecordAliasSplit(test *testing.T) {
	test.Parallel()
	stableSplitWitness(test, "entries_record_alias")
}
