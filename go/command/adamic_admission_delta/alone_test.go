package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// These run real commands past an ordinary --timeout, as timeout_retry_test.go's do, so each runs again with the
// limit doubled when a slow box kept a command that should have finished past it.

// aloneDelta runs the delta over commandFixture's manifest, whose one program head's script builds, and reads its
// report.
func aloneDelta(test *testing.T, head func(marks string) string, extra ...string) (observation, report) {
	test.Helper()
	dir, sha, base, compiler := commandFixture(test)
	writeExecutable(test, compiler, head(test.TempDir()))
	run := invokeCommand(test, dir, append([]string{
		"--base", sha,
		"--head", sha,
		"--base-binary", base,
		"--head-binary", compiler,
		"--manifest", filepath.Join(dir, "manifest.json"),
		"--json",
	}, extra...)...)
	var result report
	if decodeError := json.Unmarshal([]byte(run.Stdout), &result); decodeError != nil {
		test.Fatalf("%v: %s %s", decodeError, run.Stdout, run.Stderr)
	}
	return run, result
}

// nativeHead is a head compiler whose native program runs the shell lines native.
func nativeHead(native string) string {
	return "#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\njs) echo \"console.log('42');\";;\n" +
		"build) cat > \"$4.tmp\" <<'NATIVE'\n#!/bin/sh\n" + native +
		"\nNATIVE\nchmod +x \"$4.tmp\" && mv \"$4.tmp\" \"$4\";;\nesac\n"
}

// A program slower than the ordinary limit that agrees with Node passes: it runs again alone under the long limit,
// and the summary and the report name it and how long it took. Mutants (alone.mutants.md): the run alone under the
// ordinary limit, so it still times out; the summary's line dropped.
func TestASlowProgramThatAgreesPassesAlone(test *testing.T) {
	test.Parallel()
	for limit := firstSleeperLimit; ; limit *= 2 {
		run, result := aloneDelta(test, func(string) string {
			return nativeHead(fmt.Sprintf("sleep %d\necho 42", int((2 * limit).Seconds())))
		}, "--timeout", limit.String())
		if tooSlow(test, limit, timedOutBeside(result.Programs, "native")) {
			continue
		}
		record := result.Programs[0]
		if run.Exit != 0 || result.Verdict != "pass" || record.Agree == nil || !*record.Agree || !record.Retried ||
			!reflect.DeepEqual(record.TimedOut, []string{"native"}) {
			test.Fatalf("exit %d, verdict %s, record %+v, want the slow program agreeing alone: %s", run.Exit,
				result.Verdict, record, run.Stderr)
		}
		if len(result.RanAgain) != 1 || result.RanAgain[0].Path != "corpus/input.a" ||
			!reflect.DeepEqual(result.RanAgain[0].TimedOut, []string{"native"}) ||
			result.RanAgain[0].Seconds < limit.Seconds() {
			test.Fatalf("ran again %+v, want input.a, its native run, and how long it took", result.RanAgain)
		}
		if line := stderrLine(run.Stderr, "ran again alone: "); !strings.HasPrefix(line,
			"ran again alone: corpus/input.a, whose native timed out: took ") || !strings.Contains(line, "(native ") {
			test.Fatalf("the summary's line: %q in %s", line, run.Stderr)
		}
		return
	}
}

// A lowering that timed out beside the other workers is classified again alone, under the long compile limit, so it
// voids nothing. Mutant (alone.mutants.md): no lowering run again.
func TestASlowLoweringIsClassifiedAgainAlone(test *testing.T) {
	test.Parallel()
	for limit := firstSleeperLimit; ; limit *= 2 {
		run, result := aloneDelta(test, func(marks string) string {
			slept := filepath.Join(marks, "slept")
			return fmt.Sprintf(
				"#!/bin/sh\ncase \"$1\" in\nadmission-lower) if [ ! -e %s ]; then : > %s; sleep 1000; fi; exit 0;;\n"+
					"js) echo \"console.log('42');\";;\nbuild) printf '#!/bin/sh\\necho 42\\n' > \"$4.tmp\" && "+
					"chmod +x \"$4.tmp\" && mv \"$4.tmp\" \"$4\";;\nesac\n",
				slept,
				slept,
			)
		}, "--compile-timeout", limit.String())
		if run.Exit != 0 || result.Verdict != "pass" || result.Admitted != 1 || len(result.RanAgain) != 1 ||
			!reflect.DeepEqual(result.RanAgain[0].TimedOut, []string{"compile"}) {
			test.Fatalf("exit %d, verdict %s, admitted %d, ran again %+v, want the lowering run again: %s", run.Exit,
				result.Verdict, result.Admitted, result.RanAgain, run.Stderr)
		}
		return
	}
}

// One of ours that doesn't finish alone, under its whole long limit, where Node finished inside the ordinary one, is
// red, naming both times. Where Node was slower than the ordinary limit too, it says nothing and the program is void.
// Mutants (alone.mutants.md): a hang read as any other timeout, so the first row is void; Node's time not asked, so
// the second is red.
func TestAHangWhereNodeFinishedIsRed(test *testing.T) {
	test.Parallel()
	test.Run("node finished inside the ordinary limit", func(test *testing.T) {
		test.Parallel()
		for limit := firstSleeperLimit; ; limit *= 2 {
			long := limit + 4*time.Second
			run, result := aloneDelta(
				test,
				func(string) string { return nativeHead("sleep 1000") },
				"--timeout", limit.String(),
				"--alone-timeout", long.String(),
			)
			record := result.Programs[0]
			if record.Hung == "" && tooSlow(test, limit, timedOutBeside(result.Programs, "native")) {
				continue
			}
			want := fmt.Sprintf("native didn't finish in %s alone, where Node took ", long)
			if run.Exit != 1 || result.Verdict != "fail" || result.Void || !strings.HasPrefix(record.Hung, want) {
				test.Fatalf("exit %d, verdict %s, void %v, hung %q, want a red naming both times: %s", run.Exit,
					result.Verdict, result.Void, record.Hung, run.Stderr)
			}
			for _, said := range []string{"didn't finish corpus/input.a: " + want, "): " + want} {
				if !strings.Contains(run.Stderr, said) {
					test.Fatalf("stderr is missing %q: %s", said, run.Stderr)
				}
			}
			return
		}
	})
	test.Run("node slower than the ordinary limit", func(test *testing.T) {
		test.Parallel()
		limit := firstSleeperLimit
		dir, _, base, head := commandFixture(test)
		// Node and the JavaScript backend take half as long again as the ordinary limit, and the native program hangs.
		script := fmt.Sprintf("setTimeout(() => console.log('42'), %d);\n", (limit + limit/2).Milliseconds())
		if writeError := os.WriteFile(
			filepath.Join(dir, "go/tests/oracle/node/node.mjs"),
			[]byte(script),
			0o644,
		); writeError != nil {
			test.Fatal(writeError)
		}
		for _, gitArguments := range [][]string{{"add", "go/tests/oracle/node/node.mjs"}, {"commit", "-qm", "slow"}} {
			if _, gitError := git(dir, gitArguments...); gitError != nil {
				test.Fatal(gitError)
			}
		}
		writeExecutable(test, head, nativeHead("sleep 1000"))
		run := invokeCommand(test, dir,
			"--base", "HEAD",
			"--base-binary", base,
			"--head-binary", head,
			"--corpus", "corpus",
			"--json",
			"--timeout", limit.String(),
			"--alone-timeout", (3 * limit).String(),
		)
		var result report
		if decodeError := json.Unmarshal([]byte(run.Stdout), &result); decodeError != nil {
			test.Fatalf("%v: %s %s", decodeError, run.Stdout, run.Stderr)
		}
		if run.Exit != 3 || !result.Void || result.Programs[0].Hung != "" ||
			result.VoidReason != "corpus/input.a: native timeout" {
			test.Fatalf("exit %d, void %v, hung %q, reason %q, want the native timeout void: %s", run.Exit,
				result.Void, result.Programs[0].Hung, result.VoidReason, run.Stderr)
		}
	})
}

// loggedNative is a program's native lines that write name to log in the comparison's run, not the leak run's.
func loggedNative(name, log string) string {
	return `native: case "$ASAN_OPTIONS" in *detect_leaks=0*) echo ` + name + " >> " + log + ";; esac\n"
}

// A program that timed out waits until every other program has had its run, then runs by itself. Mutant
// (alone.mutants.md): run again by the worker at once, and the second a comes before b and c.
func TestARunAloneWaitsForEveryOtherRun(test *testing.T) {
	test.Parallel()
	for limit := firstSleeperLimit; ; limit *= 2 {
		marks := test.TempDir()
		log, mark := filepath.Join(marks, "log"), filepath.Join(marks, "slept")
		dir, sha, head := agreementFixture(test, []agreementSource{
			{"corpus/a.a", "print: 42\n" + loggedNative("a", log) +
				"native: if [ ! -e " + mark + " ]; then : > " + mark + "; sleep 1000; fi\nnative: echo 42\n"},
			{"corpus/b.a", "print: 42\n" + loggedNative("b", log) + "native: echo 42\n"},
			{"corpus/c.a", "print: 42\n" + loggedNative("c", log) + "native: echo 42\n"},
		})
		run, result := agreementCommand(test, dir, sha, head, "--workers", "1", "--timeout", limit.String())
		if result.TimedOutRuns != 1 && limit < widestSleeperLimit {
			continue
		}
		written, readError := os.ReadFile(log)
		if readError != nil {
			test.Fatal(readError)
		}
		if run.Exit != 0 || result.Agreeing != 3 || string(written) != "a\nb\nc\na\n" {
			test.Fatalf("exit %d, agreeing %d, native runs in order %q, want a again after b and c: %s", run.Exit,
				result.Agreeing, written, run.Stderr)
		}
		return
	}
}

// The retries together have a bound: the program running as it ends is cut and stays void, and the ones after it
// aren't run again, each named. A program under an open task's sidecar takes none of it. Mutants (alone.mutants.md):
// a command not cut to what's left, so the first hang runs its whole long limit and reads red; the bound never spent,
// so b runs again; a sidecar not asked, so p runs again and takes the time.
func TestWhatTheBoundLeavesStaysVoid(test *testing.T) {
	test.Parallel()
	const hangs = "print: 42\nnative: sleep 1000\n"
	for limit := firstSleeperLimit; ; limit *= 2 {
		dir, sha, head := agreementFixtureWith(test,
			[]agreementSource{{"corpus/p.a", hangs}, {"corpus/q.a", hangs}, {"corpus/r.a", hangs}},
			map[string]string{"corpus/p.pending": "awaits #" + openTestTask + ": it hangs\n"},
		)
		bound := 2 * limit
		run, result := agreementCommand(test, dir, sha, head,
			"--workers", "3",
			"--timeout", limit.String(),
			"--alone-timeout", time.Minute.String(),
			"--alone-budget", bound.String(),
		)
		judgments := map[string]string{}
		for _, judged := range result.Programs {
			judgments[judged.Path] = judged.Judgment
		}
		if result.TimedOutRuns != 3 && limit < widestSleeperLimit {
			continue
		}
		if want := map[string]string{"corpus/p.a": "pending", "corpus/q.a": "void", "corpus/r.a": "void"}; run.Exit != 3 ||
			!reflect.DeepEqual(judgments, want) {
			test.Fatalf("exit %d, judgments %v, want %v: %s", run.Exit, judgments, want, run.Stderr)
		}
		notRun := fmt.Sprintf("corpus/r.a: native timeout, not run again: the retries' %s are spent", bound)
		if !strings.Contains(result.VoidReason, "corpus/q.a: ") || !strings.Contains(result.VoidReason, notRun) {
			test.Fatalf("void reason %q, want q named and %q", result.VoidReason, notRun)
		}
		if len(result.RanAgain) != 1 || result.RanAgain[0].Path != "corpus/q.a" {
			test.Fatalf("ran again %+v, want q alone: %s", result.RanAgain, run.Stderr)
		}
		return
	}
}

// The agreement run's leak run is run again alone too: one slower than the ordinary limit leaves its program agreeing.
// Mutant (alone.mutants.md): a leak run's timeout not set aside, and the program is void.
func TestASlowLeakRunRunsAgainAlone(test *testing.T) {
	test.Parallel()
	for limit := firstSleeperLimit; ; limit *= 2 {
		dir, sha, head := agreementFixture(test, []agreementSource{{
			"corpus/slow.a",
			fmt.Sprintf("print: 42\nnative: case \"$ASAN_OPTIONS\" in *detect_leaks=1*) sleep %d;; esac\n"+
				"native: echo 42\n", int((2 * limit).Seconds())),
		}})
		run, result := agreementCommand(test, dir, sha, head, "--timeout", limit.String())
		if result.TimedOutRuns != 0 && limit < widestSleeperLimit {
			continue
		}
		if run.Exit != 0 || result.Agreeing != 1 || len(result.RanAgain) != 1 ||
			!reflect.DeepEqual(result.RanAgain[0].TimedOut, []string{"native leak run"}) {
			test.Fatalf("exit %d, agreeing %d, ran again %+v, want the leak run run again: %s", run.Exit,
				result.Agreeing, result.RanAgain, run.Stderr)
		}
		return
	}
}

// A program that showed a memory error isn't run again, since a second run need not show it. Mutant
// (alone.mutants.md): the memory error not asked.
func TestAMemoryErrorIsNotRunAgain(test *testing.T) {
	test.Parallel()
	crashed := &observation{Exit: -1, Error: "crash"}
	for name, testCase := range map[string]struct {
		record entry
		want   bool
	}{
		"nothing timed out":   {entry{}, false},
		"a timeout":           {entry{TimedOut: []string{"javascript"}}, true},
		"beside a crash":      {entry{TimedOut: []string{"javascript"}, Native: crashed}, false},
		"beside its repair's": {entry{TimedOut: []string{"javascript"}, RepairNative: crashed}, false},
	} {
		if got := testCase.record.runsAgain(); got != testCase.want {
			test.Errorf("%s: run again %v, want %v", name, got, testCase.want)
		}
	}
}
