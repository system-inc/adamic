package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// A crash this change fixes is judged by head alone (Compiler's rule on #ppgk12h); a crash at head, and a
// base failure that may be the box's, still fail as compiler crashes or errors.
func TestCrashFixedClassification(test *testing.T) {
	test.Parallel()
	panicked := observation{Exit: 2, Stderr: "panic: Unhandled case in Node.Text: *ast.ComputedPropertyName\n"}
	compilerBug := observation{Exit: 4, Stderr: "adamic: compiler bug: index out of range\n"}
	accepted := observation{Exit: 0}
	refused := observation{Exit: 1, Stderr: "adamic: x: stage 0 can't lower view yet"}
	for _, testCase := range []struct {
		name       string
		base, head observation
		class      string
		fixed      bool
	}{
		{"a panic fixed and accepted", panicked, accepted, "newly-accepted", true},
		{"a compiler bug fixed and refused", compilerBug, refused, "newly-refused", true},
		{"a panic at both", panicked, panicked, "compiler-crash", false},
		{"a panic at head", accepted, panicked, "compiler-crash", false},
		{
			"a runtime fatal error at base, which may be the box's",
			observation{Exit: 2, Stderr: "fatal error: runtime: out of memory\npanic: x\n"},
			accepted,
			"compiler-crash",
			false,
		},
		{"a signal at base", observation{Exit: -1, Error: "crash"}, accepted, "compiler-crash", false},
		{
			"exit 4 with no compiler bug line",
			observation{Exit: 4, Stderr: "missing input\n"},
			accepted,
			"compiler-error",
			false,
		},
		{
			"a panic fixed into an unrecognized error",
			panicked,
			observation{Exit: 1, Stderr: "missing input\n"},
			"compiler-error",
			false,
		},
		{"a panic fixed into a timeout", panicked, observation{Exit: -1, Error: "timeout"}, "compiler-timeout", false},
	} {
		if got := classify(testCase.base, testCase.head); got != testCase.class {
			test.Errorf("%s: classify = %s, want %s", testCase.name, got, testCase.class)
		}
		if got := crashFixed(testCase.base, testCase.head) &&
			strings.HasPrefix(classify(testCase.base, testCase.head), "newly-"); got != testCase.fixed {
			test.Errorf("%s: crash fixed = %v, want %v", testCase.name, got, testCase.fixed)
		}
	}
}

// A fixed crash newly accepted is held to Node like any admission: commandFixture's head prints 41 where Node
// prints 42, so the gate fails on the mismatch, and the fix is still said on its own line.
func TestCrashFixedIsHeldToNode(test *testing.T) {
	test.Parallel()
	dir, sha, _, head := commandFixture(test)
	base := filepath.Join(dir, "panicking")
	writeExecutable(
		test,
		base,
		"#!/bin/sh\necho 'panic: Unhandled case in Node.Text: *ast.ComputedPropertyName' >&2\nexit 2\n",
	)
	observation := invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		base,
		"--head-binary",
		head,
		"--manifest",
		filepath.Join(dir, "manifest.json"),
		"--json",
		"--timeout",
		"2s",
		"--budget",
		"1",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatalf("%v: %s %s", decodeError, observation.Stdout, observation.Stderr)
	}
	if observation.Exit != 1 ||
		report.Verdict != "fail" ||
		report.Admitted != 1 ||
		report.Programs[0].Class != "newly-accepted" ||
		!report.Programs[0].CrashFixed {
		test.Fatalf("a fixed crash wasn't held to Node: exit %d %+v %s", observation.Exit, report, observation.Stderr)
	}
	if program := report.Programs[0]; program.Agree == nil || *program.Agree {
		test.Fatalf("the fixed crash's mismatch wasn't judged: %+v", program)
	}
	if len(report.CrashFixedPaths) != 1 ||
		report.CrashFixedPaths[0] != "corpus/input.a" ||
		!strings.Contains(observation.Stderr, "crashes fixed: 1\n") ||
		!strings.Contains(observation.Stderr, "crash fixed corpus/input.a (witnesses): newly-accepted at head\n") {
		test.Fatalf("the fix isn't said on its own line: %v\n%s", report.CrashFixedPaths, observation.Stderr)
	}
}

// A fixed crash head refuses passes, as any new refusal does, and is still counted.
func TestCrashFixedIntoARefusalPasses(test *testing.T) {
	test.Parallel()
	dir, sha, refusing, _ := commandFixture(test)
	base := filepath.Join(dir, "panicking")
	writeExecutable(
		test,
		base,
		"#!/bin/sh\necho 'panic: Unhandled case in Node.Text: *ast.ComputedPropertyName' >&2\nexit 2\n",
	)
	observation := invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		base,
		"--head-binary",
		refusing,
		"--manifest",
		filepath.Join(dir, "manifest.json"),
		"--json",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatalf("%v: %s %s", decodeError, observation.Stdout, observation.Stderr)
	}
	if observation.Exit != 0 ||
		report.Verdict != "pass" ||
		report.Admitted != 0 ||
		report.Programs[0].Class != "newly-refused" ||
		len(report.CrashFixedPaths) != 1 ||
		!strings.Contains(observation.Stderr, "crashes fixed: 1\n") {
		test.Fatalf("a crash fixed into a refusal: exit %d %+v %s", observation.Exit, report, observation.Stderr)
	}
}

// A crash at head still fails, whatever base did, and is no fix.
func TestCrashAtHeadStillFails(test *testing.T) {
	test.Parallel()
	dir, sha, base, _ := commandFixture(test)
	head := filepath.Join(dir, "panicking")
	writeExecutable(test, head, "#!/bin/sh\necho 'panic: broken' >&2\nexit 2\n")
	observation := invokeCommand(
		test,
		dir,
		"--base",
		sha,
		"--head",
		sha,
		"--base-binary",
		base,
		"--head-binary",
		head,
		"--manifest",
		filepath.Join(dir, "manifest.json"),
		"--json",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatalf("%v: %s %s", decodeError, observation.Stdout, observation.Stderr)
	}
	if observation.Exit != 1 ||
		report.Verdict != "fail" ||
		report.Programs[0].Class != "compiler-crash" ||
		len(report.CrashFixedPaths) != 0 ||
		!strings.Contains(observation.Stderr, "crashes fixed: 0\n") {
		test.Fatalf("a crash at head: exit %d %+v %s", observation.Exit, report, observation.Stderr)
	}
}
