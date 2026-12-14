package worker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

type workerMutation struct{ name, file, before, after, check, witness string }

var workerMutants = []workerMutation{
	{
		"drop-last-header",
		"go/internal/worker/worker.go",
		"for (const field of output.headers)",
		"for (const field of output.headers.slice(0, -1))",
		"TestWorkerModulesMatchSourceResponses/echo",
		"header append order",
	},
	{
		"reverse-headers",
		"go/internal/worker/worker.go",
		"for (const field of output.headers)",
		"for (const field of [...output.headers].reverse())",
		"TestWorkerModulesMatchSourceResponses/echo",
		"header append order",
	},
	{
		"decode-path",
		"go/internal/worker/worker.go",
		"path: url.pathname,",
		"path: decodeURIComponent(url.pathname),",
		"TestWorkerModulesMatchSourceResponses/echo",
		"echo 0",
	},
	{
		"wrong-handle-export",
		"go/compiler/javascript/javascript.go",
		"name = functionName(program, exported.Function)",
		`name = functionName(program, exported.Function); if exported.Name == "handle" { for function, value := range program.Functions { if value.Name == "other" { name = functionName(program, function) } } }`,
		"TestWorkerModulesMatchSourceResponses/echo",
		"oracle mismatch",
	},
	{
		"panic-200",
		"go/internal/worker/worker.go",
		"new Response('internal error', { status: 500 })",
		"new Response('internal error', { status: 200 })",
		"TestWorkerModulesMatchSourceResponses/panic",
		"panic and recovery",
	},
	{
		"panic-kills-next",
		"go/internal/worker/runtime.mjs",
		"throw new AdamicPanic(message);",
		"globalThis.process.exit(70);",
		"TestWorkerModulesMatchSourceResponses/panic",
		"Node: exit status 70",
	},
	{
		"accept-string-result",
		"go/internal/worker/worker.go",
		"result != responseType",
		"(result != responseType && result.Flags()&checker.TypeFlagsString == 0)",
		"TestSignature/string",
		"accepted=false: <nil>",
	},
	{
		"utf8-code-units",
		"go/internal/worker/utf8.mjs",
		"return encoded(text).length;",
		"return text.length;",
		"TestWorkerRuntimePreservesUtf8AndRefusesIo",
		"AssertionError",
	},
	{
		"accept-lookalike-request",
		"go/internal/worker/worker.go",
		"types.GetTypeOfSymbolAtLocation(signature.Parameters()[0], declaration) != requestType",
		"(types.GetTypeOfSymbolAtLocation(signature.Parameters()[0], declaration) != requestType && types.TypeToString(types.GetTypeOfSymbolAtLocation(signature.Parameters()[0], declaration)) != types.TypeToString(requestType))",
		"TestSignature/lookalike",
		"accepted=false: <nil>",
	},
	{
		"swallow-handler-bug",
		"go/internal/worker/worker.go",
		"if (!(error instanceof AdamicPanic)) throw error;",
		"if (false) throw error;",
		"TestBridgeRethrows",
		"Missing expected rejection",
	},
	{
		"drop-generic-export",
		"go/internal/worker/worker.go",
		"declaration.Kind == ast.KindFunctionDeclaration && len(declaration.TypeParameters()) != 0",
		"false && declaration.Kind == ast.KindFunctionDeclaration && len(declaration.TypeParameters()) != 0",
		"TestGenericExportRefused",
		"generic export was silently lost",
	},
}

func runWorkerMutantsShard(test *testing.T, shard int) {
	requireMutants(test, false)
	for _, mutant := range workerMutants {
		if familyOwns("TestWorkerMutants", shard, mutant.name) {
			test.Run(mutant.name, func(test *testing.T) { test.Parallel(); runWorkerMutant(test, mutant) })
		}
	}
}

func requireMutants(test *testing.T, wasm bool) {
	test.Helper()
	if wasm {
		requireWasm(test)
	}
}

func mutationOf(mutant *workerMutation) []build_cache.Mutation {
	if mutant == nil {
		return nil
	}
	return []build_cache.Mutation{{File: mutant.file, Before: mutant.before, After: mutant.after}}
}

func runWorkerMutant(test *testing.T, mutant workerMutation) {
	test.Helper()
	check := mutant.check
	if check == "TestWasmWorkers/transform" {
		check = familyCaseName("TestWasmWorkers", "transform") + "/transform"
	}
	if check == "TestWasmWorkerMemory" {
		check = "TestWasmWorkerMemory_000/transform"
	}
	if report, mutantCheckError := mutantCheck(test, nil, check); mutantCheckError != nil {
		test.Fatalf("unmutated check failed: %v\n%s", mutantCheckError, report)
	}
	planted := mutant
	report, mutantCheckError := mutantCheck(test, &planted, check)
	assertMutantCaught(test, report, mutantCheckError, check, mutant.witness)
}

// test2json is the path of go's test2json, built once for the package's run into test2jsonDirectory, which TestMain
// removes. Each mutant check, a parallel subtest, execs that one file: asked of `go tool test2json` each time, one
// check's go could exec the file while another's was still writing it into its cache, and an exec of a file open for
// writing fails "text file busy" (J-zdvmf6x: TestWorkerMutants_006/swallow-handler-bug on Home's whole-suite run). It
// is built to a path of the run's own rather than named by `go tool -n test2json`, since go keeps a tool's executable
// only in its own disk cache: through a runner's `GOCACHEPROG` that names a file in go's work directory, removed as go
// exits, and every check failed to start (J-7404rmh).
var test2json = sync.OnceValues(func() (string, error) {
	directory, temporaryDirectoryError := os.MkdirTemp("", "worker-test2json-")
	if temporaryDirectoryError != nil {
		return "", temporaryDirectoryError
	}
	test2jsonDirectory = directory
	path := filepath.Join(directory, "test2json")
	command := toolchain.Command("go", "build", "-o", path, "cmd/test2json")
	// The runner's cache and settings, as every other go this run starts reads them.
	command.Env = append(os.Environ(), command.Env...)
	if output, buildError := command.CombinedOutput(); buildError != nil {
		return "", fmt.Errorf("go build cmd/test2json: %w\n%s", buildError, output)
	}
	return path, nil
})

// test2jsonDirectory is where test2json is built, once it is, and empty before.
var test2jsonDirectory string

func mutantCheck(test *testing.T, mutant *workerMutation, check string) ([]byte, error) {
	test.Helper()
	binary := workerTestProduct(test, mutant, false)
	name := ""
	if mutant != nil {
		name = mutant.name
	}
	stdout, stderr, captureError := child_guard.Capture(test_deadline.Context(test),
		mutantCheckCommand(test, binary, check, name))
	return append(stdout, stderr...), captureError
}

// mutantCheckCommand is the command that runs check in the worker test binary at binary under test2json, the mutant
// named name planted, or none for an empty name: test2json at the one path built for the package's run.
func mutantCheckCommand(test *testing.T, binary string, check string, name string) *exec.Cmd {
	test.Helper()
	path, buildError := test2json()
	if buildError != nil {
		test.Fatalf("test2json: %v", buildError)
	}
	arguments := []string{
		"-t",
		"-p",
		"github.com/system-inc/adamic/go/internal/worker",
		binary,
		"-test.v=test2json",
		"-test.count=1",
		"-test.parallel=1",
		"-test.run=^" + strings.ReplaceAll(check, "/", "$/^") + "$",
	}
	command := toolchain.CommandContextIn(test.Context(), "", path,
		append(arguments, test_deadline.ChildTimeout(test)...)...)
	// Normalize go's CC/CXX defaults without losing the runner's cache,
	// precomputed input index or sandbox settings needed by the test process.
	command.Env = append(os.Environ(), command.Env...)
	command.Env = append(command.Env, "ADAMIC_WORKER_TEST_MUTATION="+name)
	return command
}

func assertMutantCaught(test *testing.T, report []byte, mutantCheckError error, check, witness string) {
	test.Helper()
	var exit *exec.ExitError
	if !errors.As(mutantCheckError, &exit) || exit.ExitCode() != 1 {
		test.Fatalf("expected failed check, got %v\n%s", mutantCheckError, report)
	}
	decoder := json.NewDecoder(bytes.NewReader(report))
	failed := false
	var output strings.Builder
	for {
		var event struct{ Action, Test, Output string }
		if decodeError := decoder.Decode(&event); decodeError == io.EOF {
			break
		} else if decodeError != nil {
			test.Fatalf("invalid test report: %v\n%s", decodeError, report)
		}
		if event.Test == check {
			failed = failed || event.Action == "fail"
			output.WriteString(event.Output)
		}
	}
	if !failed || !strings.Contains(output.String(), witness) {
		test.Fatalf("named check did not fail with %q\n%s", witness, report)
	}
	test.Logf("CAUGHT by %s (%s)", check, witness)
}
