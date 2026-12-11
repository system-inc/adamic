package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// These run the real node under --timeout, beside fakes that sleep past it, so the limit leaves node room on a
// loaded box: at 1s, node itself timed out on Lunatic and its timeout joined the reasons (J-tax3dmj). The fakes sleep
// 10s against 4s, so a sleep can't pass for a run that finished.

// A runtime build that times out under the gate's load is retried alone before its timeout counts, so a clean head
// reads as a pass, with the timeout and the retry said (#pajbaba, seen on #ny0c3gb's proof at --workers 4). The head's
// first native build sleeps past the limit and every later one doesn't. Mutant
// (timeout-retry.mutants.md, (a)): observeAlone returning the first run's timeouts as still timed out, and the run is
// void.
func TestRuntimeTimeoutRetriedAloneIsNotCounted(test *testing.T) {
	test.Parallel()
	dir, sha, base, head := commandFixture(test)
	writeExecutable(
		test,
		head,
		"#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\njs) echo \"console.log('42');\";;\nbuild) slept=\"$(dirname \"$0\")/slept\"; if [ ! -e \"$slept\" ]; then : > \"$slept\"; sleep 10; fi; printf '#!/bin/sh\\necho 42\\n' > \"$4.tmp\" && chmod +x \"$4.tmp\" && mv \"$4.tmp\" \"$4\";;\nesac\n",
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
		"4s",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatalf("%v: %s %s", decodeError, observation.Stdout, observation.Stderr)
	}
	if observation.Exit != 0 ||
		report.Void ||
		report.Verdict != "pass" ||
		report.TimedOutRuns != 1 ||
		report.RetriedRuns != 1 ||
		report.StillTimedOutRuns != 0 {
		test.Fatalf(
			"exit %d, void %v, verdict %s, timed out %d, retried %d, still %d, want a pass with one retried timeout: %s",
			observation.Exit,
			report.Void,
			report.Verdict,
			report.TimedOutRuns,
			report.RetriedRuns,
			report.StillTimedOutRuns,
			observation.Stderr,
		)
	}
	if record := report.Programs[0]; !record.Retried ||
		!reflect.DeepEqual(record.TimedOut, []string{"native compile"}) ||
		record.Agree == nil ||
		!*record.Agree {
		test.Fatalf(
			"the program's record: retried %v, timed out %q, agree %v",
			record.Retried,
			record.TimedOut,
			record.Agree,
		)
	}
	if !strings.Contains(observation.Stderr, "runtime timeouts: 1 runs timed out, 1 retried alone, 0 timed out again") {
		test.Fatalf("the summary doesn't say the timeout and its retry: %s", observation.Stderr)
	}
}

// A program whose commands time out again alone is void, and every command that timed out is its reason, not just the
// first. Mutant (b): timedOut naming only the first command, and the reason loses native compile.
func TestEveryTimeoutIsItsReason(test *testing.T) {
	test.Parallel()
	dir, sha, base, head := commandFixture(test)
	writeExecutable(
		test,
		head,
		"#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\njs) sleep 10;;\nbuild) sleep 10;;\nesac\n",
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
		"4s",
	)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatalf("%v: %s %s", decodeError, observation.Stdout, observation.Stderr)
	}
	const reason = "corpus/input.a: javascript compile, native compile timeout"
	if observation.Exit != 3 ||
		!report.Void ||
		report.Verdict != "void" ||
		report.VoidReason != reason ||
		report.StillTimedOutRuns != 1 {
		test.Fatalf(
			"exit %d, void %v, verdict %s, reason %q, still %d, want exit 3 and %q: %s",
			observation.Exit,
			report.Void,
			report.Verdict,
			report.VoidReason,
			report.StillTimedOutRuns,
			reason,
			observation.Stderr,
		)
	}
}

// A checked-boundary witness whose repair's build times out, alone too, is unjudged: the program is void with the
// repair's timeout as its reason, never a red. That was the one fail on #ny0c3gb's proof (views_v3/values-lie.ts,
// repair_agree false under load). Mutant (c): the repair's timeouts left out of the reasons, and the run fails.
func TestRepairTimeoutVoidsNotFails(test *testing.T) {
	test.Parallel()
	observation, report := checkedBoundaryCommandWith(test, true, "input.a", "sleep 10;", "--timeout", "4s")
	if observation.Exit != 3 ||
		!report.Void ||
		report.Verdict != "void" ||
		!strings.HasSuffix(report.VoidReason, "repair native compile timeout") ||
		report.Programs[0].NegativeWitness {
		test.Fatalf(
			"exit %d, void %v, verdict %s, reason %q, witness %v, want exit 3 and the repair's timeout: %s",
			observation.Exit,
			report.Void,
			report.Verdict,
			report.VoidReason,
			report.Programs[0].NegativeWitness,
			observation.Stderr,
		)
	}
	if !reflect.DeepEqual(report.Programs[0].TimedOut, []string{"repair native compile"}) ||
		!report.Programs[0].Retried {
		test.Fatalf(
			"the program's record: timed out %q, retried %v",
			report.Programs[0].TimedOut,
			report.Programs[0].Retried,
		)
	}
}
