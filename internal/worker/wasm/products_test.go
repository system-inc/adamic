package wasm

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/buildcache"
	_ "github.com/system-inc/adamic/internal/ccjobserver"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/internal/worker/testtools"
)

// Select tools before parallel tests; no builds or verdicts live in TestMain.
func TestMain(m *testing.M) { testtools.ConfigureWASI(); os.Exit(m.Run()) }

func wasiClang(test *testing.T) string {
	test.Helper()
	if err := native_runtime.ValidateOptions(native_runtime.Options{Target: "wasm32-wasi"}); err != nil {
		test.Fatal(err)
	}
	compiler, err := native_runtime.WASIClang()
	if err != nil {
		test.Fatal(err)
	}
	return compiler
}

// Compilation, fixture bytes and generated reference observations are inputs,
// built ahead. The harness and each planted mutant still run in every test.
func integrationInputs(test *testing.T, name string) buildcache.Inputs {
	test.Helper()
	inputs, err := buildcache.GoBuildInInputs("", "adamic", "./cmd/adamic", nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	inputs.Name = name
	inputs.Files = append(
		append([]string{}, inputs.Files...),
		"internal/worker/wasm",
		"cmd/adamic/testdata/wasi",
		"internal/native/wasm",
	)
	request, err := native_runtime.RuntimeRequestFor(native_runtime.Options{Target: "wasm32-wasi", Count: true})
	if err != nil {
		test.Fatal(err)
	}
	inputs.Flags = append(append([]string{}, inputs.Flags...), request.Portable...)
	inputs.Toolchain = append(
		append([]string{}, inputs.Toolchain...),
		buildcache.Tool(wasiClang(test), "--target="+request.Options.Target, "--version"),
		buildcache.Tool(request.Archiver, "--version"),
		buildcache.Tool("node", "--version"),
	)
	return inputs
}

func commandRunner(test *testing.T, root string) func(string, ...string) []byte {
	test.Helper()
	return func(name string, args ...string) []byte {
		test.Helper()
		ctx, cancel := context.WithTimeout(test.Context(), 3*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Dir = root
		output, err := cmd.CombinedOutput()
		if err != nil {
			test.Fatalf("%s %v: %v\n%s", name, args, err, output)
		}
		return output
	}
}
