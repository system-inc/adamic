package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

// Ask Go itself which tests ran. A regex-only check would miss Go's slash splitting rules. The probe
// (testdata/selectorprobe, a module of its own, built with `GOWORK` off) is a test binary built ahead, and
// test2json is too, so the unit runs Go's own test selection without running go.
func TestAnchoredSelectors(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	probe, test2json := selectorProbe(test)
	asked := []unit{
		{Package: "selectorprobe", Test: "TestParent/go/tests/oracle/testdata/a.a"},
		{Package: "selectorprobe", Test: "TestParent/go/tests/oracle/testdata/b+.a"},
		{Package: "selectorprobe", Test: "TestParent/go/compiler/load/testdata/0.1/compile/main.a"},
	}
	var all []result
	for index, pattern := range patterns(asked) {
		log := filepath.Join(directory, "run-"+string(rune('a'+index))+".jsonl")
		file, createError := os.Create(log)
		if createError != nil {
			test.Fatal(createError)
		}
		command := exec.CommandContext(
			test.Context(),
			test2json,
			append(
				[]string{
					"-t",
					"-p",
					"selectorprobe",
					probe,
					"-test.v=test2json",
					"-test.count=1",
					"-test.run=" + pattern,
				},
				test_deadline.ChildTimeout(test)...,
			)...,
		)
		command.Dir = filepath.Dir(probe)
		var stderr bytes.Buffer
		runError := child_guard.CaptureTo(test_deadline.Context(test), command, file, &stderr)
		closeError := file.Close()
		if runError != nil {
			test.Fatalf("%v\n%s", runError, stderr.String())
		}
		if closeError != nil {
			test.Fatal(closeError)
		}
		events, _, _, readLogError := readLog(log)
		if readLogError != nil {
			test.Fatal(readLogError)
		}
		all = append(all, events...)
	}
	var leaves []string
	for _, result := range all {
		if result.Test != "" && result.Test != "TestParent" {
			leaves = append(leaves, result.Test)
		}
	}
	sort.Strings(leaves)
	want := []string{
		"TestParent/go/compiler/load/testdata/0.1/compile/main.a",
		"TestParent/go/tests/oracle/testdata/a.a",
		"TestParent/go/tests/oracle/testdata/b+.a",
	}
	if !reflect.DeepEqual(leaves, want) {
		test.Fatalf("Go executed %v, want exactly %v", leaves, want)
	}
}

// selectorProbe is testdata/selectorprobe's test binary and go's test2json, both products built ahead.
func selectorProbe(test *testing.T) (string, string) {
	test.Helper()
	// The product's key reads the module files go selects versions by, so an edit to one can move it.
	// Reads: go.mod
	// Reads: go.sum
	// Reads: go.work
	// Reads: go.work.sum
	// Reads: libraries/cohere
	probe := build_cache.GoTest(
		test,
		"go/command/adamic_gate/testdata/selectorprobe",
		"selectorprobe.test",
		".",
		nil,
		"GOWORK=off",
	)
	return probe, build_cache.GoBuild(test, "test2json", "cmd/test2json", nil)
}

func TestProduct_SelectorProbe(test *testing.T) {
	test.Parallel()
	selectorProbe(test)
}

func TestCoverageRejectsOverlapAndUnplannedTests(test *testing.T) {
	test.Parallel()
	plan := plan{Count: 2, Units: []unit{
		{Package: "p", Test: "TestParent/one", Shard: 0},
		{Package: "p", Test: "TestParent/two", Shard: 1},
		{Package: "p", Test: "TestWhole", Shard: 0},
	}}
	shards := newCoverage()
	first := []result{
		{Package: "p", Test: "TestParent", Action: "pass"},
		{Package: "p", Test: "TestParent/one", Action: "pass"},
		{Package: "p", Test: "TestWhole", Action: "pass"},
		{Package: "p", Test: "TestWhole/child", Action: "pass"},
	}
	second := []result{
		{Package: "p", Test: "TestParent", Action: "pass"},
		{Package: "p", Test: "TestParent/two", Action: "pass"},
	}
	if problems := shards.validateResults(plan, 0, first); len(problems) > 0 {
		test.Fatal(problems)
	}
	if problems := shards.validateResults(plan, 1, second); len(problems) > 0 {
		test.Fatal(problems)
	}
	for _, unit := range plan.Units {
		if !shards.produced[unit.key()] {
			test.Fatalf("missing evidence for %s", unit.key())
		}
	}
	overlap := shards.validateResults(plan, 0, []result{first[1]})
	if len(overlap) != 1 || !strings.Contains(strings.Join(overlap, "\n"), "ran twice") {
		test.Fatalf("overlap accepted: %v", overlap)
	}
	unknown := shards.validateResults(plan, 0, []result{{Package: "p", Test: "TestUnexpected", Action: "pass"}})
	if len(unknown) != 1 || !strings.Contains(unknown[0], "unplanned") {
		test.Fatal(unknown)
	}
	missing := newCoverage()
	missing.validateResults(plan, 0, []result{first[0]})
	if missing.produced[plan.Units[0].key()] {
		test.Fatal("an ancestor satisfied missing child coverage")
	}
}

func TestRawEvidenceKeepsSkipReasonsAndFailures(test *testing.T) {
	test.Parallel()
	path := filepath.Join(test.TempDir(), "test.jsonl")
	log := `{"Action":"output","Package":"p","Test":"TestSkip","Output":"    probe_test.go:7: needs external corpus\n"}
{"Action":"skip","Package":"p","Test":"TestSkip","Elapsed":0.1}
{"Action":"output","Package":"p","Test":"TestFail","Output":"wrong byte 7\n"}
{"Action":"fail","Package":"p","Test":"TestFail","Elapsed":0.2}
{"Action":"output","Package":"p","Output":"gate cache: native hits=1 misses=0\n"}
`
	if writeError := os.WriteFile(path, []byte(log), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	results, cache, count, readLogError := readLog(path)
	if readLogError != nil {
		test.Fatal(readLogError)
	}
	if count != 2 ||
		len(results) != 2 ||
		!strings.Contains(results[0].Reason, "needs external corpus") ||
		results[1].Output != "wrong byte 7\n" {
		test.Fatalf("lost raw evidence: %v", results)
	}
	if len(cache) != 1 || cacheHits.FindStringSubmatch(cache[0])[2] != "1" {
		test.Fatal("lost hit evidence")
	}
	if writeError := os.WriteFile(path, []byte("truncated JSON"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	if _, _, _, readLogError := readLog(path); readLogError == nil {
		test.Fatal("corrupt log accepted")
	}
}

// A merge's count errors are the same bytes on every run: twelve disagreeing packages each way, asked 50 times, come
// back in package order every time. Ranging over the maps instead would reorder them on nearly every call.
func TestInvocationCountErrorsAreInPackageOrder(test *testing.T) {
	test.Parallel()
	declared, observed := map[string]int{}, map[string]int{}
	for index := range 12 {
		declared["declared/"+string(rune('a'+index))] = 1
		observed["observed/"+string(rune('a'+index))] = 1
	}
	first := invocationCountErrors(declared, observed)
	if len(first) != 24 ||
		!sort.SliceIsSorted(first[:12], func(left, right int) bool { return first[left] < first[right] }) ||
		!sort.SliceIsSorted(first[12:], func(left, right int) bool { return first[12+left] < first[12+right] }) {
		test.Fatalf("errors out of package order: %q", first)
	}
	for range 50 {
		if again := invocationCountErrors(declared, observed); !reflect.DeepEqual(again, first) {
			test.Fatalf("errors moved between calls:\n%q\n%q", first, again)
		}
	}
}
