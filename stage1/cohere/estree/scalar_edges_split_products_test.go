package estree

import (
	"bytes"
	"context"
	"github.com/system-inc/adamic/internal/native_runtime"
	"github.com/system-inc/adamic/stage1/cohere/estree/oracles"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/javascript"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
	"github.com/system-inc/adamic/internal/native"
)

const testScalarEdgesShards = 4

// Contiguous ranges are recomputed from the live pinned corpus, including additions.
func scalarEdgeRanges(count int) [testScalarEdgesShards][2]int {
	var ranges [testScalarEdgesShards][2]int
	for index := range ranges {
		ranges[index] = [2]int{index * count / testScalarEdgesShards, (index + 1) * count / testScalarEdgesShards}
	}
	return ranges
}

func scalarEdgeInputs() build_cache.Inputs {
	return build_cache.Inputs{
		Name:      "scalar-edges-lowered",
		Files:     []string{"stage1/cohere/estree", "stage1/typescript", "internal", "cohere", "go.mod"},
		Toolchain: []string{runtime.Version()},
	}
}

func scalarEdgeLowered(test *testing.T, main string) string {
	test.Helper()
	return build_cache.Product(test, scalarEdgeInputs(), func(dir string) error {
		program, loadError := load.Load([]string{main})
		if loadError != nil {
			return loadError
		}
		ir, lowerError := lower.Lower(context.Background(), program)
		if lowerError != nil {
			return lowerError
		}
		if writeError := os.WriteFile(filepath.Join(dir, "port.c"), []byte(native.C(ir)), 0o644); writeError != nil {
			return writeError
		}
		return os.WriteFile(filepath.Join(dir, "port.mjs"), []byte(javascript.JavaScript(ir)), 0o644)
	})
}

func scalarEdgeNative(test *testing.T, lowered string) string {
	test.Helper()
	inputs := scalarEdgeInputs()
	inputs.Name = "scalar-edges-sanitized-native-v2"
	inputs.Toolchain = append(inputs.Toolchain, build_cache.CompilerReport("clang"))
	inputs.Flags = append(
		native_runtime.Flags(native_runtime.Options{Sanitize: true, Split: true}),
		[]string{"Sanitize=true", "Split=true", "ADAMIC_NATIVE_SPLIT=" + os.Getenv("ADAMIC_NATIVE_SPLIT")}...,
	)
	product := build_cache.Product(test, inputs, func(dir string) error {
		source, readError := os.ReadFile(filepath.Join(lowered, "port.c"))
		if readError != nil {
			return readError
		}
		return native.Build(
			string(source),
			filepath.Join(dir, "port"),
			native_runtime.Options{Sanitize: true, Split: true},
		)
	})
	return filepath.Join(product, "port")
}

func scalarEdgeProducts(test *testing.T, main string) (string, string) {
	test.Helper()
	lowered := scalarEdgeLowered(test, main)
	return scalarEdgeNative(test, lowered), filepath.Join(lowered, "port.mjs")
}

func scalarEdgeOracle(test *testing.T) string { test.Helper(); return oracles.ScalarEdgesOracle(test) }

type scalarEdgeReady struct{ Oracle, Binary, Script string }

var scalarEdgePreparation struct {
	once  sync.Once
	ready scalarEdgeReady
}

// Every selected test prepares its products before starting its case deadline.
// Product owns cross-process caching; Once shares the products within this process.
func scalarEdgePrepare(test *testing.T) scalarEdgeReady {
	test.Helper()
	scalarEdgePreparation.once.Do(func() {
		main, absolutePathError := filepath.Abs("main.ts")
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		ready := scalarEdgeReady{Oracle: scalarEdgeOracle(test)}
		ready.Binary, ready.Script = scalarEdgeProducts(test, main)
		scalarEdgePreparation.ready = ready
	})
	ready := scalarEdgePreparation.ready
	if ready.Oracle == "" || ready.Binary == "" || ready.Script == "" {
		test.Fatal("scalar-edge preparation failed")
	}
	return ready
}

func scalarEdgeCommand(callerContext context.Context, name string, arguments ...string) *exec.Cmd {
	command := exec.CommandContext(callerContext, name, arguments...)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		killError := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if killError == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return killError
	}
	return command
}

func TestScalarEdges_Setup(test *testing.T) {
	test.Parallel()
	scalarEdgePrepare(test)
}

// Retain the original selection as a preparation-only compatibility entry point.
func TestScalarEdges(test *testing.T) {
	test.Parallel()
	scalarEdgePrepare(test)
}

func scalarEdgeExecute(test *testing.T, callerContext context.Context, name string, arguments ...string) []byte {
	test.Helper()
	command := scalarEdgeCommand(callerContext, name, arguments...)
	var output bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &output
	command.Stderr = &stderr
	if runError := command.Run(); runError != nil || stderr.Len() != 0 {
		test.Fatalf("%s %v: %v\n%s", name, arguments, runError, &stderr)
	}
	return output.Bytes()
}

func scalarEdgeNode(test *testing.T, callerContext context.Context, path string, arguments ...string) []byte {
	test.Helper()
	argv := []string{"--disable-warning=ExperimentalWarning", filepath.Join(root(test), "oracle/node.mjs"), path}
	return scalarEdgeExecute(test, callerContext, "node", append(argv, arguments...)...)
}

func TestScalarEdgesUnion(test *testing.T) {
	test.Parallel()
	cases := scalarCases()
	ranges := scalarEdgeRanges(len(cases))
	seen := make([]int, len(cases))
	for _, span := range ranges {
		for index := span[0]; index < span[1]; index++ {
			seen[index]++
		}
	}
	for index, occurrences := range seen {
		if occurrences != 1 {
			test.Fatalf("case %d appears %d times", index, occurrences)
		}
	}
	// This table is also the top-level test enumeration, so changing N alone fails.
	tests := []func(*testing.T){TestScalarEdges_000, TestScalarEdges_001, TestScalarEdges_002, TestScalarEdges_003}
	if len(tests) != testScalarEdgesShards {
		test.Fatalf("%d tests for %d shards", len(tests), testScalarEdgesShards)
	}
	test.Logf("union: %d cases, each exactly once; %d shards", len(cases), len(tests))
}

func TestScalarEdgesPlantedFailure(test *testing.T) {
	test.Parallel()
	ready := scalarEdgePrepare(test)
	timeoutContext, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	oracle := ready.Oracle
	cases := scalarCases()
	caught := -1
	catches := 0
	for shard, span := range scalarEdgeRanges(len(cases)) {
		list := manifest(test, cases[span[0]:span[1]])
		want := scalarEdgeExecute(test, timeoutContext, oracle, "--manifest", list)
		if span[0] == 0 && span[1] > 0 {
			listing, readError := os.ReadFile(list)
			if readError != nil {
				test.Fatal(readError)
			}
			path := strings.Split(string(listing), "\n")[0]
			if writeError := os.WriteFile(path, []byte("0;"), 0o644); writeError != nil {
				test.Fatal(writeError)
			}
		}
		got := scalarEdgeExecute(test, timeoutContext, oracle, "--manifest", list)
		if firstDifference(want, got) != "" {
			catches++
			caught = shard
		}
	}
	if catches != 1 || caught != 0 {
		test.Fatalf("planted case caught %d times in shard %d", catches, caught)
	}
	test.Log("planted failure: case 0 changed to 0; caught only by TestScalarEdges_000")
}

func scalarEdgeShard(test *testing.T, shard int) {
	test.Helper()
	main, absolutePathError := filepath.Abs("main.ts")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	ready := scalarEdgePrepare(test)
	// Only case work below is charged to the shard deadline.
	timeoutContext, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	started := time.Now()
	defer func() { test.Logf("shard-%03d cases: %.3fs", shard, time.Since(started).Seconds()) }()
	oracle, binary, script := ready.Oracle, ready.Binary, ready.Script
	cases := scalarCases()
	span := scalarEdgeRanges(len(cases))[shard]
	list := manifest(test, cases[span[0]:span[1]])
	want := scalarEdgeExecute(test, timeoutContext, oracle, "--manifest", list)
	for name, got := range map[string][]byte{
		"source Node":      scalarEdgeNode(test, timeoutContext, main, "--manifest", list),
		"sanitized native": scalarEdgeExecute(test, timeoutContext, binary, "--manifest", list),
		"emitted JS":       scalarEdgeNode(test, timeoutContext, script, "--manifest", list),
	} {
		if diff := firstDifference(want, got); diff != "" {
			test.Fatalf("%s: %s", name, diff)
		}
	}
	test.Logf(
		"%d scalar edge files, %d bytes identical on Go, source Node, sanitized native and emitted JS",
		span[1]-span[0],
		len(want),
	)
}

func TestScalarEdges_000(test *testing.T) {
	test.Parallel()
	scalarEdgeShard(test, 0)
}
func TestScalarEdges_001(test *testing.T) {
	test.Parallel()
	scalarEdgeShard(test, 1)
}
func TestScalarEdges_002(test *testing.T) {
	test.Parallel()
	scalarEdgeShard(test, 2)
}
func TestScalarEdges_003(test *testing.T) {
	test.Parallel()
	scalarEdgeShard(test, 3)
}

// Build-phase units use the same recipes and keys as standalone shards.
func TestProduct_EstreeFindsScalarEdgesOracle(test *testing.T) {
	test.Parallel()
	scalarEdgeOracle(test)
}
