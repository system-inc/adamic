package worker

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

func workerdAsyncProduct(test *testing.T, build bool) string {
	test.Helper()
	inputs, goBuildInInputsError := build_cache.GoBuildInInputs("", "adamic", "./go/command/adamic", nil, nil)
	if goBuildInInputsError != nil {
		test.Fatal(goBuildInInputsError)
	}
	inputs.Files = slices.Clone(inputs.Files)
	inputs.Flags = slices.Clone(inputs.Flags)
	inputs.Toolchain = slices.Clone(inputs.Toolchain)
	inputs.Name = "workerd async handler and independent twin"
	inputs.Files = append(
		inputs.Files,
		"go/internal/worker/async_workerd_test.go",
		"go/tests/workers/async/handler.a",
		"go/tests/workers/async/twin/worker.ts",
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
		command := exec.CommandContext(
			test.Context(),
			compiler,
			"worker",
			"go/tests/workers/async/handler.a",
			"--out",
			filepath.Join(directory, "worker"),
		)
		command.Dir = root
		if report, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
			return fmt.Errorf("async Worker build: %w\n%s", combinedOutputError, report)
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
			filepath.Join(root, "go/tests/workers/async/twin/worker.ts"),
		)
		source, outputError := command.Output()
		if outputError != nil {
			return fmt.Errorf("async twin build: %w", outputError)
		}
		return os.WriteFile(filepath.Join(twin, "worker.mjs"), source, 0o644)
	})
}
func TestProduct_WorkerdAsync(test *testing.T) {
	test.Parallel()
	requireWorkerd(test)
	workerdAsyncProduct(test, true)
}
func TestWorkerdAsyncHandler(test *testing.T) {
	test.Parallel()
	requireWorkerd(test)
	product := workerdAsyncProduct(test, false)
	// Reads: go/tests/workers/async/*
	// Reads: go/tests/workers/replay.mjs
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	for _, name := range []string{"worker", "twin"} {
		server, startWorkerdError := startWorkerd(test, filepath.Join(product, name), "127.0.0.1:0")
		if startWorkerdError != nil {
			test.Fatal(startWorkerdError)
		}
		command := exec.CommandContext(
			test.Context(),
			"node",
			filepath.Join(root, "go/tests/workers/replay.mjs"),
			"--url",
			"http://"+server.address,
			filepath.Join(root, "go/tests/workers/async/corpus/requests.jsonl"),
			"--compare",
			filepath.Join(root, "go/tests/workers/async/corpus/responses.jsonl"),
		)
		if report, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
			test.Fatalf("async %s corpus: %v\n%s", name, combinedOutputError, report)
		}
		deadline := time.Now().Add(time.Second)
		for {
			log, readError := os.ReadFile(server.logPath)
			if readError != nil {
				test.Fatal(readError)
			}
			if strings.Contains(string(log), "after await") &&
				strings.Contains(string(log), "helper panic") &&
				strings.Contains(string(log), "helper rejected") &&
				strings.Contains(string(log), "helper threw") {
				break
			}
			if time.Now().After(deadline) {
				test.Fatalf("async %s rejection log missing: %s", name, log)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}
