package type_aware

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Prepare products once before parallel check units. ADAMIC_TEST_SHARD=i/n
// selects zero-based shards; unset runs every refusal and mutant check.
const testInspectRequestRefusalsShards = 6

// Not parallel: refusal controls share checker setup and build resources.
func TestInspectRequestRefusals(test *testing.T) {
	started := time.Now()
	repository, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	directory := test.TempDir()
	if path := os.Getenv("ADAMIC_SIX_REQUEST_ARTIFACTS"); path != "" {
		directory, absolutePathError = filepath.Abs(path)
		if absolutePathError != nil {
			test.Fatal(absolutePathError)
		}
		if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
	}
	typeawareHarness := &harness{
		test:         test,
		repository:   repository,
		directory:    directory,
		sixBuilds:    true,
		setupStarted: started,
	}
	traceGroup(test)
	stage0 := typeawareHarness.stage0()
	normal := typeawareHarness.archive(false)
	entry := filepath.Join(repository, "stage1/cohere/type_aware/testdata/fact_cost.ts")
	binary := typeawareHarness.build(stage0, "request", entry, normal, false)
	configuration := filepath.Join(repository, "stage1/cohere/type_aware/testdata/tsconfig.json")
	probe := typeawareHarness.write("probe.ts", "-1;\n")
	var shards []sixShard
	expected := []string{
		"request-valid",
		"released-name",
		"wrong-kind/refused",
		"wrong-kind/mutant",
		"unknown-question/refused",
		"unknown-question/mutant",
	}
	add := func(name string, run func(*harness)) {
		shards = append(shards, sixShard{name: name, ids: []string{name}, run: run})
	}
	add("request-valid", func(harness *harness) {
		harness.must(
			"request-valid",
			exec.Command(binary, configuration, probe, "0", "2", "PrefixUnaryExpression", "raw-type", "2"),
		)
	})
	// A testdata program, so its native is keyed and built ahead (TestProduct_ReleasedNameNative), where a scratch
	// copy was linked inside this check every run (#5gf3w8q).
	releasedEntry := filepath.Join(repository, "stage1/cohere/type_aware/testdata/released_name.ts")
	released := typeawareHarness.build(stage0, "released-name", releasedEntry, normal, false)
	add("released-name", func(harness *harness) {
		stale := harness.run("released-name-run", exec.Command(released, configuration, probe))
		if code, ok := stale.runError.(*exec.ExitError); !ok ||
			code.ExitCode() != 70 ||
			!bytes.Contains(stale.stderr, []byte("invalid or released checker handle")) {
			harness.test.Fatalf("released name escaped: %v %s", stale.runError, stale.stderr)
		}
		harness.test.Log("released type-name query: panic 70, invalid or released checker handle")
	})
	for _, change := range []struct{ name, kind, question, message string }{
		{"wrong-kind", "Identifier", "raw-type", "no exact Identifier node"},
		{"unknown-question", "PrefixUnaryExpression", "unknown", "unsupported checker question"},
	} {
		arguments := []string{configuration, probe, "0", "2", change.kind, change.question, "2"}
		add(change.name+"/refused", func(harness *harness) {
			got := harness.run(change.name+"-refused", exec.Command(binary, arguments...))
			if code, ok := got.runError.(*exec.ExitError); !ok ||
				code.ExitCode() != 70 ||
				!bytes.Contains(got.stderr, []byte(change.message)) {
				harness.test.Fatalf("%s escaped: %v %s", change.name, got.runError, got.stderr)
			}
		})
		// The guard mutant's native is a product over its checker mutant archive (TestProduct_Inspect<Name>Native),
		// where h.build linked it here, keyed by nothing, since its archive isn't the unchanged checker.
		mutant := typeawareHarness.mutantNative(
			"inspect-"+change.name,
			entry,
			checkerMutantArchive(test, change.name),
			false,
		)
		add(change.name+"/mutant", func(harness *harness) {
			harness.must(change.name+"-mutant-run", exec.Command(mutant, arguments...))
			harness.test.Logf("%s guard mutant exits 0", change.name)
		})
	}
	sixRunShards(
		test,
		typeawareHarness,
		expected,
		shards,
		os.Getenv("ADAMIC_TEST_SHARD"),
		testInspectRequestRefusalsShards,
	)
}
