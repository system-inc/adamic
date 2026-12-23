package oracle

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/compiler_inputs"
	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/leak_check"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

var recordUnionNullMutant = flag.Bool("record-union-null-mutant", false, "run the throwaway null-pointer record store")

func init() {
	for _, name := range []string{"null", "presence"} {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{"go/tests/oracle/testdata/records_union_" + name + ".a", true, false})
	}
}

// recordUnionSlotsInputs are what the product is built from: the compiler, both programs and the test code that lowers
// them. Its flags and tools are each variant's, which recordUnionSlotsProduct adds.
func recordUnionSlotsInputs() build_cache.Inputs {
	// compiler_inputs.Lowering names go/compiler and go/internal whole, so an edit to any file there moves the product.
	// Reads: go/compiler/*
	// Reads: go/internal/*
	// It names go.work and folders of cohere too, and a folder in a submodule is held by the submodule's commit alone.
	// Reads: go.work
	// Reads: libraries/cohere
	return build_cache.Inputs{
		Name: "record-union-slots",
		Files: slices.Concat(compiler_inputs.Lowering(), loweringCode, []string{
			"go/tests/oracle/record_union_slots_test.go",
			"go/tests/oracle/testdata/records_union_null.a",
			"go/tests/oracle/testdata/records_union_presence.a",
		}),
		Modules: build_cache.DeclaredModules(compiler_inputs.LoweringModules()),
	}
}

// Mutant: either program taken out of recordUnionSlotsInputs, and an edit to it keeps the key.
func TestTheRecordUnionSlotsProductIsKeyedByItsPrograms(test *testing.T) {
	test.Parallel()
	inputs := recordUnionSlotsInputs()
	for _, file := range []string{
		"go/tests/oracle/testdata/records_union_null.a",
		"go/tests/oracle/testdata/records_union_presence.a",
		"go/tests/oracle/record_union_slots_test.go",
	} {
		if checkKeyError := compiler_inputs.CheckKeyMovesWith(file, slices.Clone(inputs.Files), func(
			root string,
		) (string, error) {
			return build_cache.Key(root, inputs)
		}); checkKeyError != nil {
			test.Error(checkKeyError)
		}
	}
}

// Only this declared product builds the fixture binaries and the changed store.
// Runtime archives retain their existing oracle owners in product-order.json.
func recordUnionSlotsProduct(test *testing.T) string {
	test.Helper()
	inputs := recordUnionSlotsInputs()
	variants := []struct {
		name    string
		options native_runtime.Options
	}{
		{"sanitized", native_runtime.Options{Sanitize: true}},
		{"release", native_runtime.Options{}},
		{"counted", native_runtime.Options{Count: true}},
	}
	for _, variant := range variants {
		request, runtimeRequestForError := native_runtime.RuntimeRequestFor(variant.options)
		if runtimeRequestForError != nil {
			test.Fatal(runtimeRequestForError)
		}
		inputs.Flags = append(inputs.Flags, request.Portable...)
		inputs.Toolchain = append(
			inputs.Toolchain,
			build_cache.Tool(request.Compiler, "--target="+request.Options.Target, "--version"),
			build_cache.Tool(request.Archiver, "--version"),
		)
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		for _, name := range []string{"null", "presence"} {
			path, absolutePathError := filepath.Abs(
				filepath.Join(repository, "go/tests/oracle/testdata/records_union_"+name+".a"),
			)
			if absolutePathError != nil {
				return absolutePathError
			}
			program, loweredError := lowered(test, path)
			if loweredError != nil {
				return loweredError
			}
			code := native.C(program)
			for _, variant := range variants {
				if buildError := native.Build(
					code,
					filepath.Join(directory, name+"-"+variant.name),
					variant.options,
				); buildError != nil {
					return buildError
				}
			}
			if name == "null" {
				// Change only the value being written. Keep the null comparison's singleton.
				const store = " = &adamic_null;"
				if strings.Count(code, store) != 1 {
					return fmt.Errorf("expected one null store, found %d", strings.Count(code, store))
				}
				mutant := strings.Replace(code, store, " = NULL;", 1)
				if buildError := native.Build(
					mutant,
					filepath.Join(directory, "null-mutant"),
					native_runtime.Options{Sanitize: true},
				); buildError != nil {
					return buildError
				}
			}
		}
		return nil
	})
}

func TestProduct_RecordUnionSlots(test *testing.T) {
	test.Parallel()
	recordUnionSlotsProduct(test)
}

func checkRecordUnionSlots(test *testing.T, name, expected string) {
	test.Helper()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/records_union_"+name+".a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	truth := onNode(test, path)
	if truth.exitCode != 0 || len(truth.stderr) != 0 || string(truth.stdout) != expected {
		test.Fatalf("Node result: %+v", truth)
	}
	directory := recordUnionSlotsProduct(test)
	for _, variant := range []string{"sanitized", "release", "counted"} {
		binary := name + "-" + variant
		if *recordUnionNullMutant && name == "null" && variant == "sanitized" {
			binary = "null-mutant"
		}
		got := executeWith(
			test,
			[]string{"ASAN_OPTIONS=detect_leaks=1:halt_on_error=1", "UBSAN_OPTIONS=halt_on_error=1"},
			filepath.Join(directory, binary),
		)
		if variant == "counted" {
			if report := leak_check.Unbalanced(leakRun(got)); report != "" {
				test.Fatal(report)
			}
			got.stderr = nil // Counts are checked independently of program output.
		}
		if diff := disagreement(truth, got); diff != "" {
			test.Fatalf(
				"%s versus Node: %s; got stdout %q stderr %q exit %d; want stdout %q",
				variant,
				diff,
				got.stdout,
				got.stderr,
				got.exitCode,
				truth.stdout,
			)
		}
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	if got := onJavaScriptBackend(test, program); disagreement(truth, got) != "" {
		test.Fatalf("JavaScript versus Node: %+v; want %+v", got, truth)
	}
	test.Logf("Node, release, ASan, counted and JavaScript agree: %q", truth.stdout)
}

// Ruling: Adamic.md#records.union-record-slot.
func TestRecordUnionSlotsNull(test *testing.T) {
	test.Parallel()
	checkRecordUnionSlots(test, "null", "true\nfalse\nobject\n")
}

// Ruling: Adamic.md#records.union-record-slot.
func TestRecordUnionSlotsPresence(test *testing.T) {
	test.Parallel()
	checkRecordUnionSlots(test, "presence", "a\n\ntrue\nfalse\n{}\n{}\ntrue\nfalse\n")
}

// Ruling: Adamic.md#records.union-record-slot.
func TestRecordUnionSlotsNullPointerMutant(test *testing.T) {
	test.Parallel()
	recordUnionSlotsProduct(test)
	got := execute(
		test,
		os.Args[0],
		append(
			[]string{"-test.run=^TestRecordUnionSlotsNull$", "-test.v", "-record-union-null-mutant"},
			test_deadline.ChildTimeout(test)...,
		)...,
	)
	if got.exitCode == 0 ||
		!bytes.Contains(got.stdout, []byte("--- FAIL: TestRecordUnionSlotsNull")) ||
		!bytes.Contains(got.stdout, []byte("sanitized versus Node: stdout differs")) {
		test.Fatalf("mutant did not fail its own oracle: %+v", got)
	}
	test.Logf("%s", got.stdout)
}
