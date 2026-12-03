package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/internal/buildcache"
	"github.com/system-inc/adamic/internal/native/runtimeproducts"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// Oracle owns these shared archives. The product units find them ahead;
// runner shards only read them, lower their program and link it.
func regExpRunnerRuntime(test testing.TB, options native_runtime.Options) (string, native_runtime.RuntimeRequest) {
	test.Helper()
	request, runtimeRequestForError := native_runtime.RuntimeRequestFor(options)
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	if declaredError := runtimeproducts.Declared(request); declaredError != nil {
		test.Fatal(declaredError)
	}
	directory, builtAheadError := buildcache.BuiltAhead(runtimeproducts.Inputs(request), fmt.Errorf(
		"RegExp runner runtime not built ahead for options %+v; run TestProduct_RegExpRunner tests first",
		options,
	))
	if builtAheadError != nil {
		test.Fatal(builtAheadError)
	}
	return directory, request
}

func TestProduct_RegExpRunnerNative(test *testing.T) {
	test.Parallel()
	runtimeproducts.Find(test, "sanitized", 0, "internal/oracle TestProduct_NativeRuntimesSanitized0")
}
func TestProduct_RegExpRunnerWASI(test *testing.T) {
	test.Parallel()
	runtimeproducts.Find(test, "wasm", 0, "internal/oracle TestProduct_NativeRuntimesWASI0")
}

func regExpCompilerEngine(test testing.TB, corpus string) *engine {
	test.Helper()
	tools, resolveToolsError := resolveTools()
	if resolveToolsError != nil {
		test.Fatal(resolveToolsError)
	}
	worker := &compilerWorker{}
	test.Cleanup(worker.close)
	return &engine{test262: corpus, work: test.TempDir(), adapt: true, jobs: 1,
		tools: tools, compiler: worker, log: io.Discard}
}

func regExpRunnerEngine(test testing.TB, corpus string) *engine {
	test.Helper()
	engine := regExpCompilerEngine(test, corpus)
	directory, _ := regExpRunnerRuntime(test, native_runtime.Options{Sanitize: true})
	engine.runtimeLibrary = func(source string, _ native_runtime.Options) (string, error) {
		if features := native_runtime.Features(
			source,
		); len(features) != 0 || strings.Contains(source, "#define ADAMIC_REGEXP_RUNTIME_COMPILER 1\n") {
			return "", fmt.Errorf("undeclared RegExp runner runtime features: %v", features)
		}
		return filepath.Join(directory, "runtime.a"), nil
	}
	engine.include = directory
	return engine
}

func regExpFixture(test testing.TB, corpus, name string) classified {
	test.Helper()
	path := "built-ins/RegExp/" + name + ".js"
	text, readError := os.ReadFile(filepath.Join(corpus, "test", path))
	if readError != nil {
		test.Fatal(readError)
	}
	return classify(path, string(text), true)
}
