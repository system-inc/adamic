package worker

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func workerdEnvironmentWasmProduct(test *testing.T, build bool) string {
	test.Helper()
	requireWasm(test)
	inputs, goBuildInInputsError := build_cache.GoBuildInInputs("", "adamic", "./go/command/adamic", nil, nil)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	inputs.Files = slices.Clone(inputs.Files)
	inputs.Flags = slices.Clone(inputs.Flags)
	inputs.Toolchain = slices.Clone(inputs.Toolchain)
	inputs.Name = "workerd string environment with Wasm compute and independent twin"
	inputs.Files = append(
		inputs.Files,
		"go/internal/worker/environment_wasm_workerd_test.go",
		"go/tests/workers/environment-wasm/handler.a",
		"go/tests/workers/environment-wasm/twin/worker.ts",
	)
	inputs.Toolchain = append(inputs.Toolchain, build_cache.Tool("node", "--version"))
	request, runtimeRequestForError := native_runtime.RuntimeRequestFor(
		native_runtime.Options{Release: true, Target: "wasm32-wasi"},
	)
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	inputs.Flags = append(inputs.Flags, request.Portable...)
	inputs.Flags = append(inputs.Flags, "selected compute")
	inputs.Toolchain = append(
		inputs.Toolchain,
		build_cache.Tool(request.Compiler, "--target="+request.Options.Target, "--version"),
		build_cache.Tool(request.Archiver, "--version"),
	)
	if !build {
		return findWorkerProduct(test, inputs)
	}
	compiler := workerCompilerProduct(test, nil, false)
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		command := exec.CommandContext(
			test.Context(),
			compiler,
			"worker",
			"go/tests/workers/environment-wasm/handler.a",
			"--out",
			filepath.Join(directory, "worker"),
			"--wasm",
			"compute",
		)
		command.Dir = root
		if report, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
			return fmt.Errorf("environment/Wasm Worker build: %w\n%s", combinedOutputError, report)
		}
		twin := filepath.Join(directory, "twin")
		if createDirectoryError := os.Mkdir(twin, 0o755); createDirectoryError != nil {
			return createDirectoryError
		}
		command = exec.CommandContext(
			test.Context(),
			"node",
			"--disable-warning=ExperimentalWarning",
			"--input-type=module",
			"-e",
			`import {readFileSync} from 'node:fs'; import {stripTypeScriptTypes} from 'node:module'; process.stdout.write(stripTypeScriptTypes(readFileSync(process.argv[1],'utf8')));`,
			filepath.Join(root, "go/tests/workers/environment-wasm/twin/worker.ts"),
		)
		source, outputError := command.Output()
		if outputError != nil {
			return outputError
		}
		return os.WriteFile(filepath.Join(twin, "worker.mjs"), source, 0o644)
	})
}
func TestProduct_WorkerdEnvironmentWasm(test *testing.T) {
	test.Parallel()
	requireWorkerd(test)
	workerdEnvironmentWasmProduct(test, true)
}
func TestWorkerdEnvironmentWasmPairing(test *testing.T) {
	test.Parallel()
	requireWorkerd(test)
	product := workerdEnvironmentWasmProduct(test, false)
	// Reads: go/tests/workers/environment-wasm/*
	// Reads: go/tests/workers/replay.mjs
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, kind := range []string{"worker", "twin"} {
		server, startWorkerdWithBindingsError := startWorkerdWithBindings(
			test,
			filepath.Join(product, kind),
			"127.0.0.1:0",
			`(name="PREFIX",text="zone"),(name="EXTRA",text="SECRET_UNDECLARED_f391")`,
		)
		if startWorkerdWithBindingsError != nil {
			test.Fatal(startWorkerdWithBindingsError)
		}
		command := exec.CommandContext(
			test.Context(),
			"node",
			filepath.Join(root, "go/tests/workers/replay.mjs"),
			"--url",
			"http://"+server.address,
			filepath.Join(root, "go/tests/workers/environment-wasm/corpus/requests.jsonl"),
			"--compare",
			filepath.Join(root, "go/tests/workers/environment-wasm/corpus/responses.jsonl"),
		)
		if report, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
			test.Fatalf("environment/Wasm %s corpus: %v\n%s", kind, combinedOutputError, report)
		}
	}
}
func TestWorkerdEnvironmentWasmMissingBinding(test *testing.T) {
	test.Parallel()
	requireWorkerd(test)
	product := workerdEnvironmentWasmProduct(test, false)
	const message = `environment binding "PREFIX" is missing or not a string`
	for _, kind := range []string{"worker", "twin"} {
		server, startWorkerdWithBindingsError := startWorkerdWithBindings(
			test,
			filepath.Join(product, kind),
			"127.0.0.1:0",
			`(name="EXTRA",text="SECRET_UNDECLARED_f391")`,
		)
		if startWorkerdWithBindingsError != nil {
			test.Fatal(startWorkerdWithBindingsError)
		}
		request, newRequestWithContextError := http.NewRequestWithContext(
			test.Context(),
			"GET",
			"http://"+server.address+"/two",
			nil,
		)
		if newRequestWithContextError != nil {
			test.Fatal(newRequestWithContextError)
		}
		response, requestError := http.DefaultClient.Do(request)
		if requestError != nil {
			test.Fatal(requestError)
		}
		body, readError := io.ReadAll(response.Body)
		if closeError := response.Body.Close(); closeError != nil {
			test.Fatal(closeError)
		}
		if readError != nil {
			test.Fatal(readError)
		}
		if response.StatusCode != 500 || string(body) != "internal error" {
			test.Fatalf("environment/Wasm missing binding: status %d body %q", response.StatusCode, body)
		}
		var log []byte
		deadline := time.Now().Add(time.Second)
		for {
			log, readError = os.ReadFile(server.logPath)
			if readError != nil {
				test.Fatal(readError)
			}
			if strings.Contains(string(log), message) || time.Now().After(deadline) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if strings.TrimSpace(string(log)) != message {
			test.Fatalf("environment/Wasm missing binding log: %q", log)
		}
	}
}
