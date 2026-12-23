package wasm

import (
	"os"
	"os/exec"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	_ "github.com/system-inc/adamic/go/compiler/compiler_job_server"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/internal/worker/test_tools"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Select tools before parallel tests; no builds or verdicts live in TestMain.
func TestMain(suite *testing.M) { test_tools.ConfigureWasi(); os.Exit(suite.Run()) }

func wasiClang(test *testing.T) string {
	test.Helper()
	if validateOptionsError := native_runtime.ValidateOptions(
		native_runtime.Options{Target: "wasm32-wasi"},
	); validateOptionsError != nil {
		test.Fatal(validateOptionsError)
	}
	compiler, wasiClangError := native_runtime.WasiClang()
	if wasiClangError != nil {
		test.Fatal(wasiClangError)
	}
	return compiler
}

// Compilation, fixture bytes and generated reference observations are inputs,
// built ahead. The harness and each planted mutant still run in every test.
func integrationInputs(test *testing.T, name string) build_cache.Inputs {
	test.Helper()
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	// Reads: libraries/cohere
	inputs, goBuildInInputsError := build_cache.GoBuildInInputs("", "adamic", "./go/command/adamic", nil, nil)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	compiler := inputs
	// This lists the whole folder, so a file added or removed there moves the key.
	// Reads paths: go/internal/worker/wasm/*
	inputs.Name = name
	inputs.Files = append(
		append([]string{}, inputs.Files...),
		"go/internal/worker/wasm",
		"go/command/adamic/testdata/wasi",
		"go/compiler/native/wasm",
	)
	request, runtimeRequestForError := native_runtime.RuntimeRequestFor(
		native_runtime.Options{Target: "wasm32-wasi", Count: true},
	)
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	inputs.Flags = append(append([]string{}, inputs.Flags...), request.Portable...)
	inputs.Toolchain = append(
		append([]string{}, inputs.Toolchain...),
		build_cache.Tool(wasiClang(test), "--target="+request.Options.Target, "--version"),
		build_cache.Tool(request.Archiver, "--version"),
		build_cache.Tool("node", "--version"),
	)
	held, holdingError := build_cache.HoldingProducts(build_cache.Absolute("<repository>"), inputs, compiler)
	if holdingError != nil {
		test.Fatal(holdingError)
	}
	return held
}

func commandRunner(test *testing.T, root string) func(string, ...string) []byte {
	test.Helper()
	return func(name string, arguments ...string) []byte {
		test.Helper()
		command := exec.CommandContext(test.Context(), name, arguments...)
		command.Dir = root
		stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
		if captureError != nil {
			test.Fatalf("%s %v: %v\n%s%s", name, arguments, captureError, stdout, stderr)
		}
		return append(stdout, stderr...)
	}
}
