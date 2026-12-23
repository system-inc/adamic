package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// These run the real node under --timeout, beside fakes that sleep past it, and the command has the one --timeout for
// both. The limit is waited out, so it starts short, and a machine running every package at once can keep node from
// finishing inside it. The report names each command that timed out, so a run in which one that should have finished
// did says only that the box was slow, and it runs again with the limit doubled (tooSlow). The fakes sleep longer than
// any limit here, so a sleep can't pass for a run that finished.

// firstSleeperLimit is the limit such a test starts at, and widestSleeperLimit the one from which a run is judged
// whatever timed out in it.
const (
	firstSleeperLimit  = 4 * time.Second
	widestSleeperLimit = time.Minute
)

// timedOutBeside names the commands that timed out in programs' runs, the first time or in the retry alone, other than
// the ones meant to. TimedOut holds the first run's alone. The retry's are in the reason a retried program is void for,
// so a command that made the first run and missed the retry is named only there.
func timedOutBeside(programs []entry, meant ...string) []string {
	var beside []string
	for _, program := range programs {
		timedOut := slices.Clone(program.TimedOut)
		if retried, isTimeout := strings.CutSuffix(program.VoidReason, " timeout"); isTimeout && program.Retried {
			timedOut = append(timedOut, strings.Split(retried, ", ")...)
		}
		for _, command := range timedOut {
			if !slices.Contains(meant, command) {
				beside = append(beside, command)
			}
		}
	}
	return beside
}

// A command that should have finished is seen whichever run it timed out in, and one meant to time out never is. The
// second row is a run beside 200 busy processes: node made the first run and missed the limit in the retry (J-m1gdjey).
// Mutant: timedOutBeside reading TimedOut alone, and the second row names nothing.
func TestATimeoutIsSeenInTheRetryToo(test *testing.T) {
	test.Parallel()
	for _, testCase := range []struct {
		name    string
		program entry
		want    []string
	}{
		{"in the first run", entry{TimedOut: []string{"node", "native compile"}, Retried: true}, []string{"node"}},
		{
			"in the retry alone",
			entry{
				TimedOut:   []string{"native compile"},
				Retried:    true,
				VoidReason: "node, native compile timeout",
			},
			[]string{"node"},
		},
		{
			"none but the one meant to",
			entry{TimedOut: []string{"native compile"}, Retried: true, VoidReason: "native compile timeout"},
			nil,
		},
		{"a compile, which is never retried", entry{VoidReason: "compile timeout"}, nil},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			if got := timedOutBeside([]entry{testCase.program}, "native compile"); !slices.Equal(got, testCase.want) {
				test.Fatalf("beside the native compile %q timed out, want %q", got, testCase.want)
			}
		})
	}
}

// tooSlow says to run again with the limit doubled, because the commands named, which should have finished, timed out.
func tooSlow(test *testing.T, limit time.Duration, commands []string) bool {
	test.Helper()
	if len(commands) == 0 || limit >= widestSleeperLimit {
		return false
	}
	test.Logf("the box was too slow for a %s limit: %q timed out, so it runs again with twice that", limit, commands)
	return true
}

// A runtime build that times out under the gate's load is retried alone before its timeout counts, so a clean head
// reads as a pass, with the timeout and the retry said (#pajbaba, seen on #ny0c3gb's proof at --workers 4). The head's
// first native build sleeps past the limit and every later one doesn't. Mutant
// (timeout-retry.mutants.md, never-run-again): no program run again alone, and the run is void.
func TestRuntimeTimeoutRetriedAloneIsNotCounted(test *testing.T) {
	test.Parallel()
	for limit := firstSleeperLimit; ; limit *= 2 {
		dir, sha, base, head := commandFixture(test)
		writeExecutable(
			test,
			head,
			"#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\njs) echo \"console.log('42');\";;\nbuild) slept=\"$(dirname \"$0\")/slept\"; if [ ! -e \"$slept\" ]; then : > \"$slept\"; sleep 1000; fi; printf '#!/bin/sh\\necho 42\\n' > \"$4.tmp\" && chmod +x \"$4.tmp\" && mv \"$4.tmp\" \"$4\";;\nesac\n",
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
			limit.String(),
		)
		var report report
		if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
			test.Fatalf("%v: %s %s", decodeError, observation.Stdout, observation.Stderr)
		}
		slowed := timedOutBeside(report.Programs, "native compile")
		if report.StillTimedOutRuns > 0 {
			slowed = append(slowed, "the retry alone")
		}
		if tooSlow(test, limit, slowed) {
			continue
		}
		if observation.Exit != 0 ||
			report.Void ||
			report.Verdict != "pass" ||
			report.TimedOutRuns != 1 ||
			report.RetriedRuns != 1 ||
			report.StillTimedOutRuns != 0 {
			test.Fatalf(
				"exit %d, void %v, verdict %s, timed out %d, retried %d, still %d, want a pass, one retried: %s",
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
		const summary = "runtime timeouts: 1 runs timed out, 1 retried alone, 0 timed out again"
		if !strings.Contains(observation.Stderr, summary) {
			test.Fatalf("the summary doesn't say the timeout and its retry: %s", observation.Stderr)
		}
		return
	}
}

// A program whose commands time out and are never run again, the retries' bound being zero, is void, and every
// command that timed out is its reason, not just the first. Mutant (timeout-retry.mutants.md, only-the-first-named):
// timedOut naming only the first command, and the reason loses native compile.
func TestEveryTimeoutIsItsReason(test *testing.T) {
	test.Parallel()
	dir, sha, base, head := commandFixture(test)
	writeExecutable(
		test,
		head,
		"#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\njs) sleep 1000;;\nbuild) sleep 1000;;\nesac\n",
	)
	for limit := firstSleeperLimit; ; limit *= 2 {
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
			limit.String(),
			"--alone-budget",
			"0s",
		)
		var report report
		if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
			test.Fatalf("%v: %s %s", decodeError, observation.Stdout, observation.Stderr)
		}
		if tooSlow(test, limit, timedOutBeside(report.Programs, "javascript compile", "native compile")) {
			continue
		}
		const reason = "corpus/input.a: javascript compile, native compile timeout, not run again: the retries' 0s are spent"
		if observation.Exit != 3 ||
			!report.Void ||
			report.Verdict != "void" ||
			report.VoidReason != reason ||
			report.RetriedRuns != 0 {
			test.Fatalf(
				"exit %d, void %v, verdict %s, reason %q, retried %d, want exit 3 and %q: %s",
				observation.Exit,
				report.Void,
				report.Verdict,
				report.VoidReason,
				report.RetriedRuns,
				reason,
				observation.Stderr,
			)
		}
		return
	}
}

// A checked-boundary witness whose repair's build times out and is never run again is unjudged: the program is void
// with the repair's timeout as its reason, never a red. That was the one fail on #ny0c3gb's proof
// (views_v3/values-lie.ts, repair_agree false under load). Mutant (timeout-retry.mutants.md, repair-left-out): the
// repair's timeouts left out of the reasons, and the run fails.
func TestRepairTimeoutVoidsNotFails(test *testing.T) {
	test.Parallel()
	for limit := firstSleeperLimit; ; limit *= 2 {
		observation, report := checkedBoundaryCommandWith(
			test,
			true,
			"input.a",
			"sleep 1000;",
			"--timeout",
			limit.String(),
			"--alone-budget",
			"0s",
		)
		if tooSlow(test, limit, timedOutBeside(report.Programs, "repair native compile")) {
			continue
		}
		if observation.Exit != 3 ||
			!report.Void ||
			report.Verdict != "void" ||
			!strings.Contains(report.VoidReason, "repair native compile timeout, not run again") ||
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
		if !reflect.DeepEqual(report.Programs[0].TimedOut, []string{"repair native compile"}) {
			test.Fatalf("the program's record: timed out %q", report.Programs[0].TimedOut)
		}
		return
	}
}

// A repair that never finishes, alone too and where its Node run finished, is red, naming it.
func TestARepairThatHangsIsRed(test *testing.T) {
	test.Parallel()
	for limit := firstSleeperLimit; ; limit *= 2 {
		long := limit + 4*time.Second
		observation, report := checkedBoundaryCommandWith(
			test,
			true,
			"input.a",
			"sleep 1000;",
			"--timeout",
			limit.String(),
			"--alone-compile-timeout",
			long.String(),
		)
		record := report.Programs[0]
		if record.Hung == "" && tooSlow(test, limit, timedOutBeside(report.Programs, "repair native compile")) {
			continue
		}
		want := fmt.Sprintf("repair native compile didn't finish in %s alone, where Node took ", long)
		if observation.Exit != 1 || report.Verdict != "fail" || !strings.HasPrefix(record.Hung, want) {
			test.Fatalf("exit %d, verdict %s, hung %q, want a red for the repair: %s", observation.Exit,
				report.Verdict, record.Hung, observation.Stderr)
		}
		if report.RetriedRuns != 1 || report.StillTimedOutRuns != 1 {
			test.Fatalf("retried %d, still %d, want the repair's run once", report.RetriedRuns,
				report.StillTimedOutRuns)
		}
		return
	}
}
