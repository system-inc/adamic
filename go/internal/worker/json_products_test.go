package worker

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
)

func workerJsonRefused(key string) bool {
	return key == "decode/json_decode_coverage_empty.a" || key == "decode/json_decode_empty_object.a"
}

func workerJsonKeys() []string {
	keys := []string{"decode/corpus", "encode/corpus", "decode/fast_risks.a"}
	for _, mode := range []string{"decode", "encode"} {
		// Reads: go/tests/oracle/testdata/json_*.a
		paths, globError := filepath.Glob("../../tests/oracle/testdata/json_" + mode + "_*.a")
		if globError != nil {
			panic(globError)
		}
		for _, path := range paths {
			key := mode + "/" + filepath.Base(path)
			if !workerJsonRefused(key) {
				keys = append(keys, key)
			}
		}
	}
	return keys
}

// Only compilation is cached. Each behavior unit reruns Node, native, source
// oracle and planted runtime mutants with fresh observations.
func workerJsonProduct(test *testing.T, key string, build bool) string {
	test.Helper()
	mode, name, ok := strings.Cut(key, "/")
	if !ok {
		test.Fatal(key)
	}
	inputs, goBuildInInputsError := build_cache.GoBuildInInputs("", "adamic", "./go/command/adamic", nil, nil)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	// The builder runs the compiler's product, so this product's key holds that one's.
	compilerInputs := inputs
	inputs.Name = "worker-json-" + key
	inputs.Files = slices.Clone(inputs.Files)
	inputs.Flags = slices.Clone(inputs.Flags)
	inputs.Toolchain = slices.Clone(inputs.Toolchain)
	inputs.Files = append(inputs.Files, "go/internal/worker/json_products_test.go")
	fixture := "go/tests/oracle/testdata/" + name
	if key == "decode/fast_risks.a" {
		fixture = "go/internal/worker/testdata/json_decode/fast_risks.a"
	}
	if name == "corpus" {
		fixture = "go/internal/worker/testdata/json_" + mode + "/native.a"
		inputs.Files = append(inputs.Files, "go/internal/worker/testdata/json_"+mode+"/worker.a")
	}
	inputs.Files = append(inputs.Files, fixture)
	if name == "corpus" {
		inputs.Files = append(inputs.Files, "go/internal/worker/testdata/json_"+mode+"/cases.a")
	}
	request, runtimeRequestForError := native_runtime.RuntimeRequestFor(native_runtime.Options{Release: true})
	if runtimeRequestForError != nil {
		test.Fatal(runtimeRequestForError)
	}
	inputs.Flags = append(inputs.Flags, request.Portable...)
	inputs.Toolchain = append(
		inputs.Toolchain,
		build_cache.Tool(request.Compiler, "--target="+request.Options.Target, "--version"),
		build_cache.Tool(request.Archiver, "--version"),
		build_cache.Tool("node", "--version"),
	)
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	inputs, holdingProductsError := build_cache.HoldingProducts(root, inputs, compilerInputs)
	if holdingProductsError != nil {
		test.Fatal(holdingProductsError)
	}
	if !build {
		return findWorkerProduct(test, inputs)
	}
	compiler := workerCompilerProduct(test, nil, false)
	return build_cache.Product(test, inputs, func(directory string) error {
		source, readError := os.ReadFile(filepath.Join(root, fixture))
		if readError != nil {
			return readError
		}
		entry := filepath.Join(directory, "entry.a")
		if name == "corpus" {
			entry = filepath.Join(root, "go/internal/worker/testdata/json_"+mode+"/worker.a")
		} else {
			source = append(source, []byte(
				"\nimport type { HttpRequest, HttpResponse } from 'adamic/http';\nexport function handle(request: HttpRequest): HttpResponse { return {status:200,headers:[],body:request.body}; }\n",
			)...)
			if writeError := os.WriteFile(entry, source, 0o644); writeError != nil {
				return writeError
			}
		}
		for _, commandArguments := range [][]string{
			{"build", fixture, "-o", filepath.Join(directory, "native")},
			{"worker", entry, "--out", filepath.Join(directory, "worker")},
		} {
			command := exec.CommandContext(test.Context(), compiler, commandArguments...)
			command.Dir = root
			if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
				return fmt.Errorf("%v: %w\n%s", commandArguments, combinedOutputError, output)
			}
		}
		return nil
	})
}

func runWorkerJsonProductsShard(test *testing.T, shard int) {
	for _, key := range workerJsonKeys() {
		if familyOwns("TestProduct_WorkerJSON", shard, key) {
			// Not parallel: build products share compiler and runtime inputs, so a shard builds them one at a time.
			test.Run(key, func(test *testing.T) { workerJsonProduct(test, key, true) })
		}
	}
}
