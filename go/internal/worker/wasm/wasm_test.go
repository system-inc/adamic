package wasm

import (
	"encoding/json"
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

// Not parallel: builds several reactors and runs the lifetime and independent mutant probes.
func workersWasmProduct(test *testing.T) string {
	test.Helper()
	return build_cache.Product(test, integrationInputs(test, "workersWASMProduct"), func(directory string) error {
		root, absolutePathError := filepath.Abs("../../../..")
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		write := func(path, text string) {
			test.Helper()
			if writeError := os.WriteFile(path, []byte(text), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
		run := commandRunner(test, root)
		compiler := build_cache.AdamicBuiltElsewhere(test)
		fixtures := map[string]string{
			"driver":  "go/command/adamic/testdata/wasi/request.a",
			"counted": "go/compiler/native/wasm/request.a",
			"grow":    "go/internal/worker/wasm/grow.a",
			"panic":   "go/internal/worker/wasm/panic.a",
		}
		for name, source := range fixtures {
			arguments := []string{
				"build",
				"--target",
				"wasm32-wasi",
				source,
				"-o",
				filepath.Join(directory, name+".wasm"),
			}
			if name != "panic" {
				arguments = append(arguments, "--count")
			}
			run(compiler, arguments...)
		}
		inputs := []string{"", "request", "echo", "reassign", "世界 🌍", strings.Repeat("x", 1024), "a\x00b", "\ufeffbom"}
		requests := make([]string, 1000)
		for index := range requests {
			requests[index] = inputs[index%len(inputs)]
		}
		data, encodeError := json.Marshal(requests)
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		write(filepath.Join(directory, "requests.json"), string(data))
		run(
			"node",
			"--disable-warning=ExperimentalWarning",
			"go/internal/worker/wasm/reference.mjs",
			filepath.Join(directory, "driver.wasm"),
			filepath.Join(root, "go/command/adamic/testdata/wasi/request-host.mjs"),
			filepath.Join(directory, "requests.json"),
			filepath.Join(directory, "expected.json"),
		)
		write(filepath.Join(directory, "grow-requests.json"), `["世界🌍"]`)
		run(
			"node",
			"--disable-warning=ExperimentalWarning",
			"go/internal/worker/wasm/reference.mjs",
			filepath.Join(directory, "grow.wasm"),
			filepath.Join(root, "go/command/adamic/testdata/wasi/request-host.mjs"),
			filepath.Join(directory, "grow-requests.json"),
			filepath.Join(directory, "grow-expected.json"),
		)
		// Also execute the complete original driver's source-oracle host unchanged.
		run(
			"node",
			"--disable-warning=ExperimentalWarning",
			"go/command/adamic/testdata/wasi/request-host.mjs",
			filepath.Join(directory, "driver.wasm"),
			filepath.Join(root, "go/command/adamic/testdata/wasi/request.a"),
			filepath.Join(directory, "driver-stdout"),
		)
		generated := filepath.Join(directory, "generated")
		run("node", "go/internal/worker/wasm/generate.mjs", generated)
		binary, readError := os.ReadFile(filepath.Join(directory, "panic.wasm"))
		if readError != nil {
			test.Fatal(readError)
		}
		if writeError := os.WriteFile(filepath.Join(generated, "handler.wasm"), binary, 0o644); writeError != nil {
			test.Fatal(writeError)
		}

		// The oracle helper scripts name this build directory; only their JSON
		// observations are portable inputs to the fresh harness.
		for _, name := range []string{"expected.json.mjs", "grow-expected.json.mjs"} {
			if removeError := os.Remove(filepath.Join(directory, name)); removeError != nil {
				return removeError
			}
		}
		return nil
	})
}

// Not parallel: prepares shared `WASI` module inputs before the harnesses.
func TestProduct_WorkersWasmInputs(test *testing.T) { workersWasmProduct(test) }

func TestWorkersWasm(test *testing.T) {
	test.Parallel()
	root, absolutePathError := filepath.Abs("../../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	product := workersWasmProduct(test)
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
	// A small real Wasm trap probe observes recreation independently of proc_exit.
	trapSource := filepath.Join(directory, "trap.c")
	write(trapSource, `
#include <stddef.h>
static unsigned char input[32];
static unsigned char output[1];
static unsigned calls;
__attribute__((export_name("_initialize"))) void initialize(void) { calls = 0; }
__attribute__((export_name("malloc"))) void *allocate(size_t size) { (void)size; return input; }
__attribute__((export_name("free"))) void deallocate(void *pointer) { (void)pointer; }
__attribute__((export_name("adamic_request"))) void *request(unsigned char *bytes, size_t length) {
 calls++;
 if (length && bytes[0] == 't') __builtin_trap();
 output[0] = (unsigned char)('0' + calls);
 return output;
}
__attribute__((export_name("adamic_response_bytes"))) void *response_bytes(void *value) { return value; }
__attribute__((export_name("adamic_response_length"))) size_t response_length(void *value) { (void)value; return 1; }
__attribute__((export_name("adamic_release"))) void release(void *value) { (void)value; }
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
	test.Log(string(run("node", "go/internal/worker/wasm/harness.mjs", directory)))
	// Mutants operate on independent copies, never on the checked-in host.
	mutants := []struct{ name, file, before, after, mode, diagnosis string }{
		{
			"stderr",
			"wasi.mjs",
			"else logger.error(line);",
			"else { /* swallowed stderr */ }",
			"panic",
			"panic stderr lost",
		},
		{
			"stale-view",
			"host.mjs",
			"const response = api.adamic_request(input, bytes.length) >>> 0;",
			"const stale = api.memory.buffer;\n        const response = api.adamic_request(input, bytes.length) >>> 0;",
			"compare",
			"detached",
		},
		{
			"release",
			"host.mjs",
			"api.adamic_release(response);",
			"/* omitted release */",
			"lifetime",
			"warmup retained counted values",
		},
		{
			"dead-instance",
			"host.mjs",
			"instance = undefined;",
			"/* kept terminated instance */",
			"panic",
			"terminated instance reused",
		},
	}
	for _, mutant := range mutants {
		test.Run(mutant.name, func(test *testing.T) {
			test.Parallel()
			scratch := test.TempDir()
			for _, name := range []string{"harness.mjs", "host.mjs", "wasi.mjs", "bridge.mjs"} {
				data, readError := os.ReadFile(filepath.Join(root, "go/internal/worker/wasm", name))
				if readError != nil {
					test.Fatal(readError)
				}
				source := string(data)
				if name == mutant.file {
					if !strings.Contains(source, mutant.before) {
						test.Fatal("mutant target missing")
					}
					source = strings.ReplaceAll(source, mutant.before, mutant.after)
					if mutant.name == "stale-view" {
						source = strings.Replace(
							source,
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
				filepath.Join(scratch, "harness.mjs"),
				directory,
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
