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
)

func workerdEnvironmentProduct(test *testing.T, build bool) string {
	test.Helper()
	inputs, goBuildInInputsError := build_cache.GoBuildInInputs("", "adamic", "./go/command/adamic", nil, nil)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	inputs.Files = slices.Clone(inputs.Files)
	inputs.Flags = slices.Clone(inputs.Flags)
	inputs.Toolchain = slices.Clone(inputs.Toolchain)
	inputs.Name = "workerd string environment and independent twin"
	inputs.Files = append(
		inputs.Files,
		"go/internal/worker/environment_workerd_test.go",
		"go/tests/workers/environment/handler.a",
		"go/tests/workers/environment/sync-handler.a",
		"go/tests/workers/environment/twin/worker.ts",
	)
	inputs.Toolchain = append(inputs.Toolchain, build_cache.Tool("node", "--version"))
	if !build {
		return findWorkerProduct(test, inputs)
	}
	compiler := workerCompilerProduct(test, nil, false)
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return build_cache.Product(test, inputs, func(directory string) error {
		for _, variant := range []struct{ entry, out string }{{"handler.a", "worker"}, {"sync-handler.a", "sync"}} {
			command := exec.CommandContext(
				test.Context(),
				compiler,
				"worker",
				"go/tests/workers/environment/"+variant.entry,
				"--out",
				filepath.Join(directory, variant.out),
			)
			command.Dir = root
			if report, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
				return fmt.Errorf("environment Worker build: %w\n%s", combinedOutputError, report)
			}
		}
		twin := filepath.Join(directory, "twin")
		if createDirectoryError := os.Mkdir(twin, 0o755); createDirectoryError != nil {
			return createDirectoryError
		}
		command := exec.CommandContext(
			test.Context(),
			"node",
			"--disable-warning=ExperimentalWarning",
			"--input-type=module",
			"-e",
			`import {readFileSync} from 'node:fs'; import {stripTypeScriptTypes} from 'node:module'; process.stdout.write(stripTypeScriptTypes(readFileSync(process.argv[1],'utf8')));`,
			filepath.Join(root, "go/tests/workers/environment/twin/worker.ts"),
		)
		source, outputError := command.Output()
		if outputError != nil {
			return outputError
		}
		return os.WriteFile(filepath.Join(twin, "worker.mjs"), source, 0o644)
	})
}
func TestProduct_WorkerdEnvironment(test *testing.T) {
	test.Parallel()
	requireWorkerd(test)
	workerdEnvironmentProduct(test, true)
}
func TestWorkerdEnvironmentHandler(test *testing.T) {
	test.Parallel()
	requireWorkerd(test)
	product := workerdEnvironmentProduct(test, false)
	// Reads: go/tests/workers/environment/*
	// Reads: go/tests/workers/replay.mjs
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	const bindings = `(name="GREETING", text="hello"),(name="EXTRA",text="SECRET_EXTRA_1fa9"),(name="ZONE",text="world")`
	for _, kind := range []string{"worker", "sync", "twin"} {
		server, startWorkerdWithBindingsError := startWorkerdWithBindings(
			test,
			filepath.Join(product, kind),
			"127.0.0.1:0",
			bindings,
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
			filepath.Join(root, "go/tests/workers/environment/corpus/requests.jsonl"),
			"--compare",
			filepath.Join(root, "go/tests/workers/environment/corpus/responses.jsonl"),
		)
		if report, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
			test.Fatalf("environment %s corpus: %v\n%s", kind, combinedOutputError, report)
		}
	}
}
func TestWorkerdEnvironmentPrivacy(test *testing.T) {
	test.Parallel()
	requireWorkerd(test)
	product := workerdEnvironmentProduct(test, false)
	const secret = "SECRET_BINDING_8ad3f1"
	const message = `environment binding "GREETING" is missing or not a string`
	for _, kind := range []string{"worker", "sync", "twin"} {
		for _, bad := range []string{"", `,(name="GREETING",json="827451")`} {
			bindings := `(name="ZONE",text="` + secret + `"),(name="EXTRA",text="` + secret + `_other")` + bad
			server, startWorkerdWithBindingsError := startWorkerdWithBindings(
				test,
				filepath.Join(product, kind),
				"127.0.0.1:0",
				bindings,
			)
			if startWorkerdWithBindingsError != nil {
				test.Fatal(startWorkerdWithBindingsError)
			}
			response, getError := http.Get("http://" + server.address + "/private")
			if getError != nil {
				test.Fatal(getError)
			}
			body, readError := io.ReadAll(response.Body)
			if closeError := response.Body.Close(); closeError != nil {
				test.Fatal(closeError)
			}
			if readError != nil {
				test.Fatal(readError)
			}
			if response.StatusCode != 500 || string(body) != "internal error" {
				test.Fatalf("environment privacy response: status %d body %q", response.StatusCode, body)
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
			if strings.TrimSpace(string(log)) != message ||
				strings.Contains(string(log), secret) ||
				strings.Contains(string(body), secret) ||
				strings.Contains(string(log), "827451") ||
				strings.Contains(string(body), "827451") {
				test.Fatalf("environment privacy log/response: %q / %q", log, body)
			}
		}
	}
}
