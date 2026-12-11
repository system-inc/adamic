package oracle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/native"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func TestViewsDeepChain(test *testing.T) {
	test.Parallel()
	loomViewsDAgrees(test, "go/tests/oracle/testdata/views_deep_chain.ts")
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/views_deep_chain.ts"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	got, binary := nativelyUncached(test, program)
	if got.exitCode != 0 || string(got.stdout) != "true\n" {
		test.Fatalf("deep chain: %#v", got)
	}
	if report := leaksUncached(test, program, binary); report != "" {
		test.Fatalf("chain release: %s", report)
	}
}

// Restore D's recursive matcher in a private runtime. The source and the
// receiver tag stay unchanged, so Node observes the same checked-view cast.
func TestViewsDeepChainRecursiveWalkMutant(test *testing.T) {
	test.Parallel()
	if os.Getenv("ADAMIC_ORACLE_WASI") != "1" {
		test.Skip("set ADAMIC_ORACLE_WASI=1")
	}
	path, absolutePathError := filepath.Abs(filepath.Join(repository, "go/tests/oracle/testdata/views_deep_chain.ts"))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	want := onNode(test, path)
	if want.exitCode != 0 || string(want.stdout) != "true\n" {
		test.Fatalf("Node: %#v", want)
	}
	source := native.C(program)
	if !strings.Contains(source, "adamic_view_untagged_plain_select(") {
		test.Fatal("checked-view matcher was not emitted")
	}
	if diff := disagreement(want, onWasi(test, source)); diff != "" {
		test.Fatalf("control: %s", diff)
	}
	directory := test.TempDir()
	// Reads: go/compiler/native_runtime/c/*
	files, readDirectoryError := os.ReadDir(filepath.Join(repository, "go/compiler/native_runtime/c"))
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	recursive, readError := os.ReadFile(
		filepath.Join(repository, "go/tests/oracle/testdata/views_recursive_walk.c.txt"),
	)
	if readError != nil {
		test.Fatal(readError)
	}
	for _, file := range files {
		if file.IsDir() {
			continue
		}
		data, readError := os.ReadFile(filepath.Join(repository, "go/compiler/native_runtime/c", file.Name()))
		if readError != nil {
			test.Fatal(readError)
		}
		if file.Name() == "view_unions_untagged.c" {
			text := string(data)
			start, end := strings.Index(
				text,
				"// Each frame owns",
			), strings.Index(text, "size_t adamic_view_untagged_plain_select")
			if start < 0 || end <= start {
				test.Fatal("matcher boundaries moved")
			}
			data = []byte(text[:start] + string(recursive) + text[end:])
		}
		if writeError := os.WriteFile(filepath.Join(directory, file.Name()), data, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	options := native_runtime.Options{Target: "wasm32-wasi"}
	library, runtimeLibraryForSourceError := native_runtime.RuntimeLibraryForSource(directory, source, options)
	if runtimeLibraryForSourceError != nil {
		test.Fatal(runtimeLibraryForSourceError)
	}
	binary := filepath.Join(test.TempDir(), "mutant.wasm")
	if buildWithRuntimeError := native.BuildWithRuntime(
		source,
		binary,
		options,
		library,
	); buildWithRuntimeError != nil {
		test.Fatal(buildWithRuntimeError)
	}
	got := execute(
		test,
		"node",
		"--disable-warning=ExperimentalWarning",
		filepath.Join(repository, "go/tests/oracle/node/wasi.mjs"),
		binary,
	)
	if got.exitCode != 70 || string(got.stderr) != "adamic: panic: RangeError: Maximum call stack size exceeded\n" {
		test.Fatalf("recursive walk failed for an unexpected reason: %#v", got)
	}
	if diff := disagreement(want, got); diff == "" {
		test.Fatal("recursive walk mutant matched Node")
	}
	test.Logf(
		"Node exit %d stdout %q; recursive walk exit %d stdout %q stderr %q",
		want.exitCode,
		want.stdout,
		got.exitCode,
		got.stdout,
		got.stderr,
	)
}
