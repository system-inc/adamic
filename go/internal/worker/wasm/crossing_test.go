package wasm

import (
	"errors"
	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Not parallel: full lifetime checks and independent mutant processes share the toolchain.
func crossingProduct(test *testing.T) string {
	test.Helper()
	return build_cache.Product(test, integrationInputs(test, "crossingProduct"), func(directory string) error {
		root, absolutePathError := filepath.Abs("../../../..")
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		run := commandRunner(test, root)
		compiler := build_cache.AdamicBuiltElsewhere(test)
		run(
			compiler,
			"build",
			"--target",
			"wasm32-wasi",
			"go/internal/worker/wasm/crossing.a",
			"-o",
			filepath.Join(directory, "crossing.wasm"),
			"--reactor",
			"--count",
			"--abi-json",
			filepath.Join(directory, "abi.json"),
		)
		generated := filepath.Join(directory, "crossing.mjs")
		run("node", "go/internal/worker/wasm/generate-crossing.mjs", filepath.Join(directory, "abi.json"), generated)

		return nil
	})
}

// Not parallel: prepares shared `WASI` module inputs before the harnesses.
func TestProduct_GeneratedCrossingInputs(test *testing.T) { crossingProduct(test) }

func TestGeneratedCrossing(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs("../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	product := crossingProduct(test)
	directory := test.TempDir()
	if copyFileSystemError := os.CopyFS(directory, os.DirFS(product)); copyFileSystemError != nil {
		test.Fatal(copyFileSystemError)
	}
	run := commandRunner(test, root)
	write := func(path, text string) {
		test.Helper()
		if writeError := os.WriteFile(path, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	reference := filepath.Join(root, "go/compiler/native/wasm/exports.mjs")
	generated := filepath.Join(directory, "crossing.mjs")
	trapSource := filepath.Join(directory, "trap.c")
	write(trapSource, `
#include <stddef.h>
static unsigned calls;
__attribute__((export_name("_initialize"))) void initialize(void) { calls = 0; }
__attribute__((export_name("adamic_export_numberValue"))) double number_value(double value) {
 calls++; if (value < 0) __builtin_trap(); return calls;
}
__attribute__((export_name("adamic_alloc"))) unsigned allocate(unsigned size) { (void)size; return 0; }
__attribute__((export_name("adamic_free"))) void deallocate(unsigned pointer) { (void)pointer; }
__attribute__((export_name("adamic_result_bytes"))) unsigned result_bytes(unsigned handle) { (void)handle; return 0; }
__attribute__((export_name("adamic_result_length"))) unsigned result_length(unsigned handle) { (void)handle; return 0; }
__attribute__((export_name("adamic_result_release"))) void result_release(unsigned handle) { (void)handle; }
`)
	run(
		wasiClang(test),
		"--target=wasm32-unknown-unknown",
		"-nostdlib",
		"-Wl,--no-entry",
		"-Wl,--export-memory",
		trapSource,
		"-o",
		filepath.Join(directory, "trap.wasm"),
	)
	write(
		filepath.Join(directory, "trap.json"),
		`{"version":1,"exports":[{"name":"numberValue","parameters":[{"name":"value","type":{"kind":"number"}}],"returns":{"kind":"number"}}]}`,
	)
	run(
		"node",
		"go/internal/worker/wasm/generate-crossing.mjs",
		filepath.Join(directory, "trap.json"),
		filepath.Join(directory, "trap-crossing.mjs"),
	)
	test.Log(string(run("node", "go/internal/worker/wasm/crossing-harness.mjs", directory, reference, generated)))
	mutants := []struct{ name, file, before, after, mode, diagnosis string }{
		{"nested-alignment", "crossing.mjs", `encoder0.boolean(argument0["inner"]["flag"]);
encoder0.number(argument0["inner"]["score"]);`, `const nestedOrigin = encoder0.offset;
encoder0.boolean(argument0["inner"]["flag"]);
const padding = (8 - (encoder0.offset - nestedOrigin) % 8) % 8;
encoder0.reserve(padding + 8);
encoder0.offset += padding;
new DataView(encoder0.buffer.buffer).setFloat64(encoder0.offset, argument0["inner"]["score"], true);
encoder0.offset += 8;`, "compare", "recordValue input bytes differ"},
		{
			"lone-surrogate",
			"wtf8.mjs",
			"const unit = text.charCodeAt(index);",
			"let unit = text.charCodeAt(index);\n    if ((unit >= 0xdc00 && unit < 0xe000) || (unit >= 0xd800 && unit < 0xdc00 && !(text.charCodeAt(index + 1) >= 0xdc00 && text.charCodeAt(index + 1) < 0xe000))) unit = 0xfffd;",
			"compare",
			"input bytes differ",
		},
		{
			"result-release",
			"crossing.mjs",
			"context.invoke('adamic_result_release', handle);",
			"; /* result handle leaked */",
			"lifetime",
			"memory grew after warmup",
		},
		{
			"stale-view",
			"crossing.mjs",
			"const returned = context.invoke(\"adamic_export_grow\", input0, bytes0.length, argument1);",
			"const stale = api.memory.buffer;\nconst returned = context.invoke(\"adamic_export_grow\", input0, bytes0.length, argument1);",
			"growth",
			"detached",
		},
		{
			"input-double-free",
			"crossing.mjs",
			"context.invoke('adamic_free', input0);",
			"context.invoke('adamic_free', input0); context.invoke('adamic_free', input0);",
			"compare",
			"input freed twice",
		},
		{
			"input-not-freed",
			"crossing.mjs",
			"context.invoke('adamic_free', input0);",
			"; /* input leaked */",
			"compare",
			"input allocation leaked",
		},
	}
	for _, mutant := range mutants {
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			scratch := test.TempDir()
			for _, name := range []string{"crossing.mjs", "wtf8.mjs", "crossing-runtime.mjs", "wasi.mjs"} {
				data, readError := os.ReadFile(filepath.Join(directory, name))
				if readError != nil {
					test.Fatal(readError)
				}
				source := string(data)
				if name == mutant.file {
					if !strings.Contains(source, mutant.before) {
						test.Fatalf("mutant target missing: %s", mutant.before)
					}
					source = strings.ReplaceAll(source, mutant.before, mutant.after)
					if mutant.name == "stale-view" {
						start := strings.Index(source, "const stale = api.memory.buffer;")
						source = source[:start] + strings.Replace(
							source[start:],
							"new Uint8Array(api.memory.buffer, pointer, length)",
							"new Uint8Array(stale, pointer, length)",
							1,
						)
					}
				}
				if writeError := os.WriteFile(filepath.Join(scratch, name), []byte(source), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
			}
			command := exec.CommandContext(
				test.Context(),
				"node",
				filepath.Join(root, "go/internal/worker/wasm/crossing-harness.mjs"),
				directory,
				reference,
				filepath.Join(scratch, "crossing.mjs"),
				mutant.mode,
			)
			stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test), command)
			output := append(stdout, stderr...)
			var exited *exec.ExitError
			if !errors.As(captureError, &exited) || !strings.Contains(string(output), mutant.diagnosis) {
				test.Fatalf("mutant must fail its intended check: %v\n%s", captureError, output)
			}
			test.Logf("caught %s: %s", mutant.name, mutant.diagnosis)
		})
	}
}
