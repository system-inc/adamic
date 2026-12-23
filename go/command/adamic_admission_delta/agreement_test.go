package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// agreementCompiler is a fake head compiler for the agreement mode. Its lowering refuses a program holding the line
// refuse and accepts every other. It compiles a program to JavaScript as the program's own text, or, where the program
// holds js-print or js-stop lines, as those lines alone, made print and stop lines. It builds a program natively as a
// shell script of the program's native lines, and only with --sanitize after -o <out>: an unsanitized build fails, so a
// mode that forgot the sanitizers would disagree everywhere. Both builds write `@ROOT@` as the directory they
// compile in, the checkout, as a real stop names its program's file there.
const agreementCompiler = `#!/bin/sh
case "$1" in
admission-lower)
	if grep -qx refuse "$2"; then echo "adamic: $2: stage 0 can't lower this yet" >&2; exit 1; fi
	exit 0;;
js)
	if grep -q -e '^js-print: ' -e '^js-stop: ' "$2"; then sed -n -e "s|@ROOT@|$(pwd)|g" -e 's/^js-print: /print: /p' -e 's/^js-stop: /stop: /p' "$2"; else cat "$2"; fi;;
build)
	if [ "$5" != --sanitize ]; then echo "adamic: this native build is not sanitized" >&2; exit 1; fi
	{ echo '#!/bin/sh'; sed -n -e "s|@ROOT@|$(pwd)|g" -e 's/^native: //p' "$2"; } > "$4.tmp" && chmod +x "$4.tmp" && mv "$4.tmp" "$4";;
esac
`

// agreementNode is the fixture's go/tests/oracle/node/node.mjs: it prints a program's print lines, so Node and the
// JavaScript backend print what a program's print lines say, and at a stop line it writes the line's message to stderr
// and stops with exit 70, as a backend's checked stop does. A print-env line prints the variable it names, or unset. An
// exit-code line sets the exit code it names and runs on, as a program's own process.exitCode does. It sets the exit
// code rather than exiting, so what it printed to a pipe is whole.
const agreementNode = "import {readFileSync} from 'node:fs';\nfor (const line of readFileSync(process.argv[2], 'utf8').split('\\n')) {\n  if (line.startsWith('print: ')) console.log(line.slice('print: '.length));\n  else if (line.startsWith('print-env: ')) console.log(process.env[line.slice('print-env: '.length)] ?? 'unset');\n  else if (line.startsWith('exit-code: ')) process.exitCode = Number(line.slice('exit-code: '.length));\n  else if (line.startsWith('stop: ')) { process.stderr.write(line.slice('stop: '.length) + '\\n'); process.exitCode = 70; break; }\n}\n"

// The four kinds of program the agreement mode tells apart, as agreementCompiler and agreementNode run them.
const (
	agreeingSource    = "print: 42\nnative: echo 42\n"
	ruledSource       = "print: node\njs-print: backends\nnative: echo backends\n"
	disagreeingSource = "print: 42\nnative: echo 41\n"
	refusedSource     = "refuse\n"
)

type agreementSource struct {
	path, source string
}

// agreementFixture is commandFixture's repository with programs committed at head, in one corpus of a manifest that
// lists them in the order given, and agreementCompiler as head's compiler. The divergence list rules corpus/ruled.a:
// Node prints node and both backends print backends.
func agreementFixture(test *testing.T, programs []agreementSource) (string, string, string) {
	test.Helper()
	return agreementFixtureWith(test, programs, nil)
}

// agreementFixtureWith is agreementFixture with other files committed beside the programs, a sidecar or a list, that
// the manifest doesn't name.
func agreementFixtureWith(
	test *testing.T,
	programs []agreementSource,
	others map[string]string,
) (string, string, string) {
	test.Helper()
	dir, _, _, head := commandFixture(test)
	writeExecutable(test, head, agreementCompiler)
	divergences, encodeError := json.Marshal(ruledBackendDivergenceList{
		Comment: "Adding a row is a ruling routed to @system_adamic",
		Divergences: []ruledBackendDivergence{{
			Fixture:    "corpus/ruled.a",
			Ruling:     "Adamic, on #tqm95v6",
			Reason:     "the backends are ruled to print what the source on Node can't",
			Node:       &backendOutcome{Stdout: "node\n"},
			Native:     backendOutcome{Stdout: "backends\n"},
			JavaScript: backendOutcome{Stdout: "backends\n"},
		}},
	})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	files := map[string]string{
		"go/tests/oracle/node/node.mjs":                     agreementNode,
		"go/tests/oracle/testdata/backend_divergences.json": string(divergences),
	}
	for path, text := range others {
		files[path] = text
	}
	for _, program := range programs {
		files[program.path] = program.source
	}
	for path, text := range files {
		if createDirectoryError := os.MkdirAll(
			filepath.Dir(filepath.Join(dir, path)),
			0o755,
		); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		if _, gitError := git(dir, "add", path); gitError != nil {
			test.Fatal(gitError)
		}
	}
	if _, gitError := git(dir, "commit", "-qm", "agreement programs"); gitError != nil {
		test.Fatal(gitError)
	}
	sha, gitError := git(dir, "rev-parse", "HEAD")
	if gitError != nil {
		test.Fatal(gitError)
	}
	listed := corpus{Name: "fixtures", Programs: []program{}}
	for _, source := range programs {
		blob, gitError := git(dir, "rev-parse", "HEAD:"+source.path)
		if gitError != nil {
			test.Fatal(gitError)
		}
		listed.Programs = append(listed.Programs, program{Path: source.path, Blob: blob})
	}
	data, encodeError := json.Marshal(manifest{Sha: sha, Corpora: []corpus{listed}})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	if writeError := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	return dir, sha, head
}

// openTestTask is the one task the fixtures' --open-tasks holds open, the task their pending sidecars name.
const openTestTask = "abc1234"

// agreementCommand runs the agreement mode on the fixture's head and manifest, with --open-tasks holding
// openTestTask and extra arguments after it, and reads its JSON report.
func agreementCommand(test *testing.T, dir, sha, head string, extra ...string) (observation, agreementReport) {
	test.Helper()
	openTasks := filepath.Join(test.TempDir(), "open-tasks")
	if writeError := os.WriteFile(openTasks, []byte(openTestTask+"\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	observation := invokeCommand(test, dir, append([]string{
		"--agreement",
		"--head",
		sha,
		"--head-binary",
		head,
		"--manifest",
		filepath.Join(dir, "manifest.json"),
		"--open-tasks",
		openTasks,
		"--json",
	}, extra...)...)
	var report agreementReport
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatalf("%v: %s %s", decodeError, observation.Stdout, observation.Stderr)
	}
	return observation, report
}

// stderrLine is the line of stderr that starts with prefix, or "".
func stderrLine(stderr, prefix string) string {
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(line, prefix) {
			return line
		}
	}
	return ""
}

// Every program head accepts is run and judged, with no base: one agrees, one is a ruled backend divergence, one
// disagrees, and the one head refuses is counted and never run. The disagreement fails the run, named on its own line
// before the summary, which is the last line. Without it the same corpus passes. Mutant (agreement.mutants.md): the
// tally's comparison dropped, so every accepted program counts as agreeing, and the run reads agreeing 3 and exits 0.
func TestAgreementCountsEachJudgment(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixture(test, []agreementSource{
		{"corpus/agree.a", agreeingSource},
		{"corpus/ruled.a", ruledSource},
		{"corpus/disagree.a", disagreeingSource},
		{"corpus/refused.a", refusedSource},
	})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 1 ||
		report.Verdict != "fail" ||
		report.Compared != 3 ||
		report.Agreeing != 1 ||
		report.Ruled != 1 ||
		report.Disagreeing != 1 ||
		report.MemoryUnsafe != 0 ||
		report.Refused != 1 {
		test.Fatalf(
			"exit %d, %+v, want exit 1 with one each of agreeing, ruled, disagreeing and refused: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	if !strings.HasSuffix(
		observation.Stderr,
		"\nagreement: compared 3, agreeing 1, ruled 1, checked stops 0, pending 0, disagreeing 1, memory-unsafe 0, refused 1\n",
	) {
		test.Fatalf("the summary isn't the last line of stderr: %s", observation.Stderr)
	}
	if len(report.Disagreements) != 1 ||
		report.Disagreements[0].Path != "corpus/disagree.a" ||
		report.Disagreements[0].MemoryUnsafe ||
		report.Disagreements[0].Native.Stdout != "41\n" ||
		report.Disagreements[0].Node.Stdout != "42\n" {
		test.Fatalf("disagreements: %+v", report.Disagreements)
	}
	line := stderrLine(observation.Stderr, "disagreeing corpus/disagree.a:")
	if !strings.HasPrefix(
		line,
		`disagreeing corpus/disagree.a: exit node 0, javascript 0, native 0; stdout node "42", javascript "42", native "41"`,
	) || strings.HasSuffix(line, "memory-unsafe") {
		test.Fatalf("the disagreement's line: %q in %s", line, observation.Stderr)
	}
	judgments := map[string]string{}
	for _, judged := range report.Programs {
		judgments[judged.Path] = judged.Judgment
	}
	if want := map[string]string{
		"corpus/agree.a":    "agreeing",
		"corpus/ruled.a":    "ruled",
		"corpus/disagree.a": "disagreeing",
		"corpus/refused.a":  "refused",
	}; !reflect.DeepEqual(judgments, want) {
		test.Fatalf("judgments %v, want %v", judgments, want)
	}
	// Every program judged by what it did carries its outcome hash; the refused one, never run, has none.
	for _, judged := range report.Programs {
		if hashed := len(judged.OutcomeHash) == 64; hashed != (judged.Judgment != "refused") {
			test.Errorf("%s, %s, has outcome hash %q", judged.Path, judged.Judgment, judged.OutcomeHash)
		}
	}
	dir, sha, head = agreementFixture(test, []agreementSource{
		{"corpus/agree.a", agreeingSource},
		{"corpus/ruled.a", ruledSource},
		{"corpus/refused.a", refusedSource},
	})
	observation, report = agreementCommand(test, dir, sha, head)
	if observation.Exit != 0 || report.Verdict != "pass" || report.Disagreeing != 0 || !strings.HasSuffix(
		observation.Stderr,
		"\nagreement: compared 2, agreeing 1, ruled 1, checked stops 0, pending 0, disagreeing 0, memory-unsafe 0, refused 1\n",
	) {
		test.Fatalf(
			"a corpus with no disagreement: exit %d, %+v, want exit 0: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
}

// A disagreement is memory-unsafe when the native run's stderr shows a sanitizer's report or the native process died
// on a signal: here AddressSanitizer's line beside an exit 1, and a `SIGKILL`. Each is counted, flagged in the report
// and said at the end of its line.
func TestAgreementMemoryUnsafe(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixture(test, []agreementSource{
		{
			"corpus/sanitizer.a",
			"print: 42\nnative: echo 42\nnative: echo '==1==ERROR: AddressSanitizer: heap-use-after-free on address 0x1' >&2\nnative: exit 1\n",
		},
		{"corpus/signal.a", "print: 42\nnative: echo 42\nnative: kill -KILL $$\n"},
	})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 1 || report.Disagreeing != 2 || report.MemoryUnsafe != 2 || !strings.HasSuffix(
		observation.Stderr,
		"\nagreement: compared 2, agreeing 0, ruled 0, checked stops 0, pending 0, disagreeing 2, memory-unsafe 2, refused 0\n",
	) {
		test.Fatalf(
			"exit %d, %+v, want two memory-unsafe disagreements: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	for _, disagreement := range report.Disagreements {
		if !disagreement.MemoryUnsafe {
			test.Errorf("%s isn't flagged memory-unsafe: %+v", disagreement.Path, disagreement.Native)
		}
		if disagreement.Path == "corpus/signal.a" && disagreement.Native.Error != "crash" {
			test.Errorf("the signal's native run: %+v, want a crash", disagreement.Native)
		}
		if line := stderrLine(
			observation.Stderr,
			"disagreeing "+disagreement.Path+":",
		); !strings.HasSuffix(line, "; memory-unsafe") {
			test.Errorf("%s's line doesn't say memory-unsafe: %q", disagreement.Path, line)
		}
	}
	if line := stderrLine(observation.Stderr, "disagreeing corpus/sanitizer.a:"); !strings.Contains(
		line,
		`exit node 0, javascript 0, native 1; stderr node "", javascript "", native "==1==ERROR: AddressSanitizer: heap-use-after-free on address 0x1"`,
	) {
		test.Errorf("the sanitizer's line: %q", line)
	}
}

// nonHaltingReport is a fake native program's lines for a UBSan runtime error that doesn't halt: the report on stderr,
// and the program runs on to exit 0 with its stdout whole.
const nonHaltingReport = "native: echo 'main.c:3:5: runtime error: signed integer overflow' >&2\n" +
	"native: echo 'SUMMARY: UndefinedBehaviorSanitizer: undefined-behavior main.c:3:5' >&2\n"

// A program whose native run agrees with Node in exit and stdout, all outputsAgree compares, and still writes a
// sanitizer's report is a memory-unsafe disagreement holding the report, never agreeing. Mutant
// (agreeing-unsafe.mutants.md): an agreeing run's report unread, so ubsan.a reads agreeing.
func TestAgreementAgreeingRunWithASanitizersReportIsMemoryUnsafe(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixture(test, []agreementSource{
		{"corpus/ubsan.a", agreeingSource + nonHaltingReport},
		{"corpus/clean.a", agreeingSource},
	})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 1 || report.Agreeing != 1 || report.Disagreeing != 1 || report.MemoryUnsafe != 1 {
		test.Fatalf(
			"exit %d, %+v, want clean.a agreeing and ubsan.a a memory-unsafe disagreement: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	if len(report.Disagreements) != 1 ||
		report.Disagreements[0].Path != "corpus/ubsan.a" ||
		!report.Disagreements[0].MemoryUnsafe ||
		report.Disagreements[0].Native.Exit != 0 ||
		!strings.Contains(report.Disagreements[0].Native.Stderr, "UndefinedBehaviorSanitizer") {
		test.Fatalf("disagreements %+v, want ubsan.a memory-unsafe with its native run's report", report.Disagreements)
	}
	line := stderrLine(observation.Stderr, "disagreeing corpus/ubsan.a:")
	if !strings.HasSuffix(line, "; memory-unsafe, in a run whose exit and stdout agreed") ||
		!strings.Contains(line, "exit node 0, javascript 0, native 0") {
		test.Fatalf("ubsan.a's line: %q in %s", line, observation.Stderr)
	}
}

// A ruling never rules a memory error: a ruled backend divergence whose row holds its native run exactly, a
// sanitizer's report and all, is a memory-unsafe disagreement. Mutant (agreeing-unsafe.mutants.md): a ruled program's
// report unread, so ruled.a reads ruled and the run exits 0.
func TestAgreementRuledRunWithASanitizersReportIsMemoryUnsafe(test *testing.T) {
	test.Parallel()
	divergences, encodeError := json.Marshal(ruledBackendDivergenceList{
		Comment: "Adding a row is a ruling routed to @system_adamic",
		Divergences: []ruledBackendDivergence{{
			Fixture: "corpus/ruled.a",
			Ruling:  "Adamic, on #tqm95v6",
			Reason:  "the backends are ruled to print what the source on Node can't",
			Node:    &backendOutcome{Stdout: "node\n"},
			Native: backendOutcome{
				Stdout: "backends\n",
				Stderr: "main.c:3:5: runtime error: signed integer overflow\n" +
					"SUMMARY: UndefinedBehaviorSanitizer: undefined-behavior main.c:3:5\n",
			},
			JavaScript: backendOutcome{Stdout: "backends\n"},
		}},
	})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	dir, sha, head := agreementFixtureWith(test, []agreementSource{
		{"corpus/ruled.a", ruledSource + nonHaltingReport},
	}, map[string]string{"go/tests/oracle/testdata/backend_divergences.json": string(divergences)})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 1 || report.Ruled != 0 || report.Disagreeing != 1 || report.MemoryUnsafe != 1 {
		test.Fatalf(
			"exit %d, %+v, want ruled.a a memory-unsafe disagreement: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
}

// --shard k/n keeps the programs whose position in the manifest's order is k-1 modulo n, each path counted once at its
// first listing, so the shards are disjoint and together cover the corpus, and a shard alone is partial.
func TestAgreementShardsPartitionTheCorpus(test *testing.T) {
	test.Parallel()
	twice := []corpus{
		{Name: "first", Programs: []program{{Path: "a"}, {Path: "b"}}},
		{Name: "second", Programs: []program{{Path: "b"}, {Path: "c"}}},
	}
	if kept := shardByIndex(
		twice,
		2,
		2,
	); len(kept) != 2 || !reflect.DeepEqual(kept[0].Programs, []program{{Path: "b"}}) || len(kept[1].Programs) != 0 {
		test.Fatalf("a path listed twice: shard 2/2 kept %+v, want b once, from its first listing", kept)
	}
	var programs []agreementSource
	var paths []string
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		programs = append(programs, agreementSource{"corpus/" + name + ".a", agreeingSource})
		paths = append(paths, "corpus/"+name+".a")
	}
	dir, sha, head := agreementFixture(test, programs)
	want := map[string][]string{
		"1/3": {"corpus/a.a", "corpus/d.a"},
		"2/3": {"corpus/b.a", "corpus/e.a"},
		"3/3": {"corpus/c.a"},
	}
	var covered []string
	for _, shard := range []string{"1/3", "2/3", "3/3"} {
		observation, report := agreementCommand(test, dir, sha, head, "--shard", shard)
		var kept []string
		for _, judged := range report.Programs {
			kept = append(kept, judged.Path)
		}
		if observation.Exit != 0 ||
			report.Verdict != "partial" ||
			report.CompleteCorpus ||
			report.Shard != shard ||
			!reflect.DeepEqual(kept, want[shard]) ||
			report.Agreeing != len(want[shard]) {
			test.Fatalf(
				"shard %s: exit %d, verdict %s, kept %v, want %v: %s",
				shard,
				observation.Exit,
				report.Verdict,
				kept,
				want[shard],
				observation.Stderr,
			)
		}
		covered = append(covered, kept...)
	}
	sort.Strings(covered)
	if !reflect.DeepEqual(covered, paths) {
		test.Fatalf("the shards together hold %v, want each of %v once", covered, paths)
	}
}

// The mode judges head alone, so --base is refused and --head must be named, and a shard is k/n with 1 <= k <= n. Each
// is a usage error, said before anything runs, exiting 1 as every usage error of the command does.
func TestAgreementFlagErrors(test *testing.T) {
	test.Parallel()
	dir := test.TempDir()
	for _, testCase := range []struct {
		name      string
		arguments []string
		want      string
	}{
		{
			"with --base",
			[]string{"--agreement", "--base", "main", "--head", "HEAD", "--manifest", "manifest.json"},
			"--agreement refuses --base",
		},
		{"without --head", []string{"--agreement", "--manifest", "manifest.json"}, "--agreement requires --head"},
		{
			"shard zero",
			[]string{"--agreement", "--head", "HEAD", "--manifest", "manifest.json", "--shard", "0/2"},
			`invalid shard "0/2"`,
		},
		{
			"shard past its count",
			[]string{"--agreement", "--head", "HEAD", "--manifest", "manifest.json", "--shard", "3/2"},
			`invalid shard "3/2"`,
		},
		{
			"shard without a count",
			[]string{"--agreement", "--head", "HEAD", "--manifest", "manifest.json", "--shard", "2"},
			"shard must be i/N",
		},
		{
			"shard not a number",
			[]string{"--agreement", "--head", "HEAD", "--manifest", "manifest.json", "--shard", "a/2"},
			`invalid shard "a/2"`,
		},
		{
			"without --open-tasks",
			[]string{"--agreement", "--head", "HEAD", "--manifest", "manifest.json"},
			"--agreement requires --open-tasks",
		},
		{
			"--open-tasks without --agreement",
			[]string{"--base", "main", "--open-tasks", "open-tasks"},
			"--open-tasks is read only by --agreement",
		},
	} {
		observation := invokeCommand(test, dir, testCase.arguments...)
		if observation.Exit != 1 || !strings.Contains(observation.Stderr, testCase.want) {
			test.Errorf(
				"%s: exit %d, stderr %q, want exit 1 saying %q",
				testCase.name,
				observation.Exit,
				observation.Stderr,
				testCase.want,
			)
		}
	}
}

// The native program runs with ASAN_OPTIONS=detect_leaks=0, as the oracle's comparison run does, so a leak at exit,
// which a ruled stop's exit 70 always has, never reaches stderr. The fake native reports a leak and exits 23 unless its
// environment names leak detection, off as the comparison's does, or on as the leak pass's does, where this fake has
// nothing to report, and the program must read as agreeing. Mutant (agreement.mutants.md): the agreement mode's
// nativeEnvironment dropped, and the program disagrees.
func TestAgreementNativeRunsWithoutLeakDetection(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixture(test, []agreementSource{{
		"corpus/leaks.a",
		"print: 42\nnative: echo 42\nnative: case \"$ASAN_OPTIONS\" in *detect_leaks=0*|*detect_leaks=1*) ;; *) echo '==1==ERROR: LeakSanitizer: detected memory leaks' >&2; exit 23;; esac\n",
	}})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 0 || report.Agreeing != 1 || report.Disagreeing != 0 || !strings.HasSuffix(
		observation.Stderr,
		"\nagreement: compared 1, agreeing 1, ruled 0, checked stops 0, pending 0, disagreeing 0, memory-unsafe 0, refused 0\n",
	) {
		test.Fatalf(
			"exit %d, %+v, want the program agreeing with leak detection off: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
}

// leakingNative is a native line that writes LeakSanitizer's report and exits 23, as LeakSanitizer ends a program that
// leaked, only when its environment turns leak detection on: the comparison run, with detect_leaks=0, never shows it,
// and the leak pass's run, with detect_leaks=1, always does.
const leakingNative = "native: case \"$ASAN_OPTIONS\" in *detect_leaks=1*) echo '==1==ERROR: LeakSanitizer: detected memory leaks' >&2; exit 23;; esac\n"

// leakPassJudgment is the one program's judgment in a run of the agreement mode on it, failing the test unless the run
// judged exactly one.
func leakPassJudgment(test *testing.T, report agreementReport, observation observation) string {
	test.Helper()
	if len(report.Programs) != 1 {
		test.Fatalf("programs %+v, want one: %s", report.Programs, observation.Stderr)
	}
	return report.Programs[0].Judgment
}

// A program that agrees with Node and exits 0 finished, so the leak pass runs its native binary again with
// detect_leaks=1, and the leak reported there makes it a memory-unsafe disagreement, its report kept as the
// disagreement's native run and said on its line. Mutant (agreement.mutants.md): the leak pass skipped, so leaks.a
// reads agreeing and the run exits 0.
func TestAgreementLeakPassFindsALeak(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixture(
		test,
		[]agreementSource{{"corpus/leaks.a", "print: 42\nnative: echo 42\n" + leakingNative}},
	)
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 1 ||
		report.Agreeing != 0 ||
		report.Disagreeing != 1 ||
		report.MemoryUnsafe != 1 ||
		!strings.HasSuffix(
			observation.Stderr,
			"\nagreement: compared 1, agreeing 0, ruled 0, checked stops 0, pending 0, disagreeing 1, memory-unsafe 1, refused 0\n",
		) {
		test.Fatalf(
			"exit %d, %+v, want leaks.a a memory-unsafe disagreement: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	if judgment := leakPassJudgment(test, report, observation); judgment != "disagreeing" {
		test.Fatalf("leaks.a judged %s, want disagreeing", judgment)
	}
	if len(report.Disagreements) != 1 ||
		!report.Disagreements[0].MemoryUnsafe ||
		report.Disagreements[0].Native.Exit != 23 ||
		!strings.Contains(report.Disagreements[0].Native.Stderr, "ERROR: LeakSanitizer") {
		test.Fatalf(
			"disagreements %+v, want leaks.a memory-unsafe with the leak run's report as its native run",
			report.Disagreements,
		)
	}
	if line := stderrLine(observation.Stderr, "disagreeing corpus/leaks.a:"); !strings.HasSuffix(
		line,
		"; memory-unsafe, in the leak run with detect_leaks=1",
	) || !strings.Contains(line, "LeakSanitizer") {
		test.Fatalf("leaks.a's line: %q in %s", line, observation.Stderr)
	}
}

// A program that sets its own exit code, 3, and returns finished too, so the leak pass asks it, and its leak makes it a
// memory-unsafe disagreement: only a stop is skipped, never an exit the program chose (Compiler, Nov 30). Mutants
// (agreement.mutants.md): the leak pass skipped, or its skip widened to every nonzero exit, and exit3.a reads agreeing.
func TestAgreementLeakPassAsksAProgramThatSetsItsOwnExit(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixture(test, []agreementSource{
		{"corpus/exit3.a", "print: 42\nexit-code: 3\nnative: echo 42\n" + leakingNative + "native: exit 3\n"},
	})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 1 ||
		report.Agreeing != 0 ||
		report.Disagreeing != 1 ||
		report.MemoryUnsafe != 1 ||
		!strings.HasSuffix(
			observation.Stderr,
			"\nagreement: compared 1, agreeing 0, ruled 0, checked stops 0, pending 0, disagreeing 1, memory-unsafe 1, refused 0\n",
		) {
		test.Fatalf(
			"exit %d, %+v, want exit3.a a memory-unsafe disagreement: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	if len(report.Disagreements) != 1 ||
		report.Disagreements[0].Node.Exit != 3 ||
		!report.Disagreements[0].MemoryUnsafe ||
		!strings.Contains(report.Disagreements[0].Native.Stderr, "ERROR: LeakSanitizer") {
		test.Fatalf(
			"disagreements %+v, want exit3.a, exit 3 on Node, memory-unsafe with the leak run's report",
			report.Disagreements,
		)
	}
}

// A program that stops, exit 70 on Node and both backends alike as an uncaught throw or a ruled stop does, stopped
// holding what it held, so the leak pass never asks it: its native leaks under detect_leaks=1, and it still reads
// agreeing. Mutant: leakCheckStopped's exit 70 case made `case false:`, so stop.a is asked and reads memory-unsafe.
func TestAgreementLeakPassSkipsAStop(test *testing.T) {
	test.Parallel()
	const message = "adamic: panic: Error: thrown and never caught"
	dir, sha, head := agreementFixture(test, []agreementSource{{"corpus/stop.a", "print: 1\nstop: " +
		message +
		"\nnative: echo 1\n" +
		leakingNative +
		"native: echo '" +
		message +
		"' >&2\nnative: exit 70\n"}})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 0 ||
		report.Agreeing != 1 ||
		report.Disagreeing != 0 ||
		report.MemoryUnsafe != 0 ||
		!strings.HasSuffix(
			observation.Stderr,
			"\nagreement: compared 1, agreeing 1, ruled 0, checked stops 0, pending 0, disagreeing 0, memory-unsafe 0, refused 0\n",
		) {
		test.Fatalf(
			"exit %d, %+v, want stop.a agreeing, never asked about leaks: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	if judgment := leakPassJudgment(test, report, observation); judgment != "agreeing" {
		test.Fatalf("stop.a judged %s, want agreeing", judgment)
	}
}

// A program that agrees and lets go of everything stays agreeing after the leak pass: its run with detect_leaks=1
// writes a line to stderr that isn't LeakSanitizer's report, and only the report is read. Mutant: leakRunUnsafe's
// report check made `leak.Stderr != ""`, so clean.a reads memory-unsafe.
func TestAgreementLeakPassPassesAProgramThatLetsGo(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixture(test, []agreementSource{{
		"corpus/clean.a",
		"print: 42\nnative: echo 42\nnative: case \"$ASAN_OPTIONS\" in *detect_leaks=1*) echo 'asked about leaks, none held' >&2;; esac\n",
	}})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 0 ||
		report.Agreeing != 1 ||
		report.Disagreeing != 0 ||
		report.MemoryUnsafe != 0 ||
		report.Void ||
		!strings.HasSuffix(
			observation.Stderr,
			"\nagreement: compared 1, agreeing 1, ruled 0, checked stops 0, pending 0, disagreeing 0, memory-unsafe 0, refused 0\n",
		) {
		test.Fatalf("exit %d, %+v, want clean.a agreeing: %s", observation.Exit, report, observation.Stderr)
	}
	if judgment := leakPassJudgment(test, report, observation); judgment != "agreeing" {
		test.Fatalf("clean.a judged %s, want agreeing", judgment)
	}
}

// Accepted programs run on --workers at once, and the output follows the manifest's order whatever order they finish
// in: the first program's native sleeps, so with four workers it finishes last, and the summary, the disagreement
// lines, the report's disagreements and its programs read as they do with one worker. Mutant (agreement.mutants.md):
// the disagreements collected in the worker as each program is judged, and they come out of order.
func TestAgreementWorkersKeepManifestOrder(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixture(test, []agreementSource{
		{"corpus/z.a", "print: 42\nnative: sleep 1\nnative: echo 41\n"},
		{"corpus/a.a", agreeingSource},
		{"corpus/m.a", disagreeingSource},
		{"corpus/b.a", "print: 42\nnative: echo 40\n"},
		{"corpus/r.a", refusedSource},
	})
	type outcome struct {
		summary       string
		lines         []string
		disagreements []string
		programs      []string
	}
	read := func(workers string) outcome {
		observation, report := agreementCommand(test, dir, sha, head, "--workers", workers)
		if observation.Exit != 1 {
			test.Fatalf("--workers %s: exit %d, want 1: %s", workers, observation.Exit, observation.Stderr)
		}
		var seen outcome
		stderr := strings.Split(strings.TrimSuffix(observation.Stderr, "\n"), "\n")
		seen.summary = stderr[len(stderr)-1]
		for _, line := range stderr {
			if strings.HasPrefix(line, "disagreeing ") {
				seen.lines = append(seen.lines, line)
			}
		}
		for _, disagreement := range report.Disagreements {
			seen.disagreements = append(seen.disagreements, disagreement.Path)
		}
		for _, judged := range report.Programs {
			seen.programs = append(seen.programs, judged.Path)
		}
		return seen
	}
	one, four := read("1"), read("4")
	if !reflect.DeepEqual(one, four) {
		test.Fatalf("--workers 1 read %+v, --workers 4 read %+v", one, four)
	}
	if want := []string{"corpus/z.a", "corpus/m.a", "corpus/b.a"}; !reflect.DeepEqual(four.disagreements, want) ||
		len(four.lines) != 3 ||
		!strings.HasPrefix(four.lines[0], "disagreeing corpus/z.a:") {
		test.Fatalf("disagreements %v and lines %q, want %v in manifest order", four.disagreements, four.lines, want)
	}
	const wantSummary = "agreement: compared 4, agreeing 1, ruled 0, checked stops 0, pending 0, disagreeing 3, memory-unsafe 0, refused 1"
	if four.summary != wantSummary {
		test.Fatalf("summary %q", four.summary)
	}
}

// heldStopSource is a program both backends stop on alike, exit 70 with message on stderr after printing 1, where
// Node prints 1 and 2 and exits 0: a both-stop.
func heldStopSource(message string) string {
	return "print: 1\nprint: 2\njs-print: 1\njs-stop: " +
		message +
		"\nnative: echo 1\nnative: echo '" +
		message +
		"' >&2\nnative: exit 70\n"
}

// heldStopsFile is a held-stop list whose rows hold each path given at the stop message given.
func heldStopsFile(test *testing.T, stops map[string]string) string {
	test.Helper()
	list := heldStopList{
		Comment: "Adding a row is a ruling, and a row names the test that holds its stop",
		Stops:   []heldStop{},
	}
	for path, message := range stops {
		list.Stops = append(list.Stops, heldStop{
			Path:   path,
			Stderr: message + "\n",
			Hatch:  "cast, line 1: print: 1",
			Test:   "go/command/adamic_admission_delta/agreement_test.go: TestAgreementHeldStops",
		})
	}
	data, encodeError := json.Marshal(list)
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	return string(data)
}

// A held stop is a hatch's own message, so the list refuses a row whose stderr is a sanitizer's report or a signal,
// each of which would otherwise excuse a memory error as a checked stop (Compiler on #ceffqvn).
func TestHeldStopsRefuseASanitizersReport(test *testing.T) {
	test.Parallel()
	for _, stderr := range []string{
		"==1==ERROR: AddressSanitizer: heap-use-after-free on address 0x1",
		"string_trim_impl.h:18:34: runtime error: member access within null pointer",
		"SUMMARY: UndefinedBehaviorSanitizer: undefined-behavior",
		"AddressSanitizer:DEADLYSIGNAL",
	} {
		path := filepath.Join(test.TempDir(), "held-stops.json")
		if writeError := os.WriteFile(
			path,
			[]byte(heldStopsFile(test, map[string]string{"corpus/held.a": stderr})),
			0o600,
		); writeError != nil {
			test.Fatal(writeError)
		}
		if _, readHeldStopsError := readHeldStops(
			path,
		); readHeldStopsError == nil ||
			!strings.Contains(readHeldStopsError.Error(), "sanitizer's report or a signal") {
			test.Errorf("a row holding %q: got %v, want it refused", stderr, readHeldStopsError)
		}
	}
	path := filepath.Join(test.TempDir(), "held-stops.json")
	if writeError := os.WriteFile(path, []byte(heldStopsFile(
		test,
		map[string]string{"corpus/held.a": "adamic: panic: field read failed: x.y is not a string"},
	)), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	if _, readHeldStopsError := readHeldStops(path); readHeldStopsError != nil {
		test.Errorf("a hatch's own message: %v, want it read", readHeldStopsError)
	}
}

// A row names the hatch its program uses and the test that holds it by its repository path, or the list is refused: a
// row with no hatch, an unknown kind, no line, a language hatch citing no ruling, or a test named by its file alone.
// A language hatch citing its ruling, and a hatch with a detail, are read. Mutant (agreement.mutants.md): the hatch
// check dropped, so the rows without one are read.
func TestHeldStopsRefuseARowWithoutItsHatch(test *testing.T) {
	test.Parallel()
	write := func(stop heldStop) error {
		stop.Path, stop.Stderr = "corpus/held.a", "adamic: panic: held\n"
		data, encodeError := json.Marshal(heldStopList{Comment: "Adding a row is a ruling", Stops: []heldStop{stop}})
		if encodeError != nil {
			test.Fatal(encodeError)
		}
		path := filepath.Join(test.TempDir(), "held-stops.json")
		if writeError := os.WriteFile(path, data, 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		_, readHeldStopsError := readHeldStops(path)
		return readHeldStopsError
	}
	const holdingTest = "go/command/adamic_admission_delta/agreement_test.go: TestAgreementHeldStops"
	for name, stop := range map[string]heldStop{
		"no hatch":        {Test: holdingTest},
		"an unknown kind": {Hatch: "other, line 3: const viewed = base as View;", Test: holdingTest},
		"no line":         {Hatch: "cast: const viewed = base as View;", Test: holdingTest},
		"no line text":    {Hatch: "cast, line 3: ", Test: holdingTest},
		"a language hatch, no ruling": {
			Hatch: "language (stale narrowing), line 3: report(cell.value);",
			Test:  holdingTest,
		},
		"a test named by its file": {
			Hatch: "cast, line 3: const viewed = base as View;",
			Test:  "agreement_test.go: TestAgreementHeldStops",
		},
		"a test outside a repository": {
			Hatch: "cast, line 3: const viewed = base as View;",
			Test:  "../agreement_test.go: TestAgreementHeldStops",
		},
	} {
		if writeError := write(stop); writeError == nil {
			test.Errorf("a row with %s: read, want it refused", name)
		}
	}
	for name, stop := range map[string]heldStop{
		"a cast": {Hatch: "cast, line 3: const viewed = base as View;", Test: holdingTest},
		"a detail": {
			Hatch: "index-write (an index signature stores a string), line 4: bag[key] = 1;",
			Test:  holdingTest,
		},
		"a language hatch citing its ruling": {
			Hatch: `language (Adamic.md#library.array-writes, "array writes only at"), line 7: xs[5] = 1;`,
			Test:  holdingTest,
		},
	} {
		if writeError := write(stop); writeError != nil {
			test.Errorf("a row with %s: %v, want it read", name, writeError)
		}
	}
}

// A stop that names its own file names it inside the run's checkout, a random scratch directory: the row writes the
// checkout as {root}, so it holds the stop, and the program's outcome hash is the same from one checkout to the next.
// Mutants (agreement.mutants.md): the row's {root} not expanded, so rooted.a disagrees; the hash's checkout not
// written {root}, so two runs of the same program hash apart.
func TestAgreementHeldStopNamesItsRoot(test *testing.T) {
	test.Parallel()
	const message = "adamic: panic: predicate isCat at @ROOT@/corpus/rooted.a:1:1 true branch"
	list := heldStopsFile(test, map[string]string{"corpus/rooted.a": strings.ReplaceAll(message, "@ROOT@", "{root}")})
	read := func() agreementProgram {
		dir, sha, head := agreementFixtureWith(
			test,
			[]agreementSource{{"corpus/rooted.a", heldStopSource(message)}},
			map[string]string{"go/tests/admission/held-stops.json": list},
		)
		observation, report := agreementCommand(test, dir, sha, head)
		if observation.Exit != 0 ||
			report.CheckedStops != 1 ||
			len(report.Programs) != 1 ||
			report.Programs[0].Judgment != "checked-stop" {
			test.Fatalf("exit %d, %+v, want rooted.a a checked stop: %s", observation.Exit, report, observation.Stderr)
		}
		return report.Programs[0]
	}
	if first, second := read(), read(); first.OutcomeHash != second.OutcomeHash || len(first.OutcomeHash) != 64 {
		test.Fatalf(
			"one program's stop from two checkouts hashes %q and %q, want one hash",
			first.OutcomeHash,
			second.OutcomeHash,
		)
	}
	stop := observation{Exit: 70, Stderr: "adamic: panic: at /tmp/a/head/corpus/rooted.a\n"}
	moved := observation{Exit: 70, Stderr: "adamic: panic: at /tmp/b/head/corpus/rooted.a\n"}
	if outcomeHash(
		"/tmp/a/head",
		observation{},
		stop,
		stop,
	) != outcomeHash("/tmp/b/head", observation{}, moved, moved) {
		test.Fatal("the same stop in two checkouts hashes apart")
	}
	if outcomeHash(
		"/tmp/a/head",
		observation{},
		stop,
		stop,
	) == outcomeHash("/tmp/a/head", observation{}, moved, moved) {
		test.Fatal("a stop naming another directory hashes as the checkout's own")
	}
}

// A both-stop counts as a checked stop only at a path the held-stop list names, with the backends' stderr the row's
// byte for byte: held.a is one; changed.a stops with a message one byte off its row's, and unlisted.a has no row, so
// both disagree and fail the run. Without them the run passes, a checked stop never red. Mutant
// (agreement.mutants.md): the stderr comparison dropped, so changed.a's listed path alone makes it a checked stop.
func TestAgreementHeldStops(test *testing.T) {
	test.Parallel()
	const message = "adamic: panic: held for the test"
	list := heldStopsFile(test, map[string]string{"corpus/held.a": message, "corpus/changed.a": message})
	dir, sha, head := agreementFixtureWith(test, []agreementSource{
		{"corpus/held.a", heldStopSource(message)},
		{"corpus/changed.a", heldStopSource("adamic: panic: held for the tesd")},
		{"corpus/unlisted.a", heldStopSource(message)},
	}, map[string]string{"go/tests/admission/held-stops.json": list})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 1 ||
		report.CheckedStops != 1 ||
		report.Disagreeing != 2 ||
		report.Compared != 3 ||
		!strings.HasSuffix(
			observation.Stderr,
			"\nagreement: compared 3, agreeing 0, ruled 0, checked stops 1, pending 0, disagreeing 2, memory-unsafe 0, refused 0\n",
		) {
		test.Fatalf(
			"exit %d, %+v, want one checked stop and two disagreements: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	judgments := map[string]string{}
	for _, judged := range report.Programs {
		judgments[judged.Path] = judged.Judgment
	}
	if want := map[string]string{
		"corpus/held.a":     "checked-stop",
		"corpus/changed.a":  "disagreeing",
		"corpus/unlisted.a": "disagreeing",
	}; !reflect.DeepEqual(judgments, want) {
		test.Fatalf("judgments %v, want %v", judgments, want)
	}
	dir, sha, head = agreementFixtureWith(
		test,
		[]agreementSource{{"corpus/held.a", heldStopSource(message)}},
		map[string]string{"go/tests/admission/held-stops.json": list},
	)
	observation, report = agreementCommand(test, dir, sha, head)
	if observation.Exit != 0 || report.Verdict != "pass" || report.CheckedStops != 1 || !strings.HasSuffix(
		observation.Stderr,
		"\nagreement: compared 1, agreeing 0, ruled 0, checked stops 1, pending 0, disagreeing 0, memory-unsafe 0, refused 0\n",
	) {
		test.Fatalf(
			"a corpus whose only stop is held: exit %d, %+v, want exit 0: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
}

// A program that disagrees and has a pending sidecar naming a task is pending, its task in its entry and on its own
// line, counted apart and never red. A sidecar naming a branch names no task to check, so its program disagrees. An
// agreeing program with a sidecar is agreeing. Mutant (agreement.mutants.md): the branch form excused, so branch.a is
// pending too and the run exits 0.
func TestAgreementPendingSidecars(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixtureWith(test, []agreementSource{
		{"corpus/task.a", disagreeingSource},
		{"corpus/branch.a", disagreeingSource},
		{"corpus/agree.a", agreeingSource},
	}, map[string]string{
		"corpus/task.pending":   "awaits #abc1234: reason\n",
		"corpus/branch.pending": "awaits some/branch: reason\n",
		"corpus/agree.pending":  "awaits #abc1234: reason\n",
	})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 1 ||
		report.Pending != 1 ||
		report.Disagreeing != 1 ||
		report.Agreeing != 1 ||
		report.Compared != 3 ||
		!strings.HasSuffix(
			observation.Stderr,
			"\nagreement: compared 3, agreeing 1, ruled 0, checked stops 0, pending 1, disagreeing 1, memory-unsafe 0, refused 0\n",
		) {
		test.Fatalf(
			"exit %d, %+v, want one each of pending, disagreeing and agreeing: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	type judgment struct{ judgment, task string }
	judgments := map[string]judgment{}
	for _, judged := range report.Programs {
		judgments[judged.Path] = judgment{judged.Judgment, judged.Task}
	}
	if want := map[string]judgment{
		"corpus/task.a":   {"pending", "abc1234"},
		"corpus/branch.a": {"disagreeing", ""},
		"corpus/agree.a":  {"agreeing", ""},
	}; !reflect.DeepEqual(judgments, want) {
		test.Fatalf("judgments %v, want %v", judgments, want)
	}
	if len(report.Disagreements) != 1 || report.Disagreements[0].Path != "corpus/branch.a" {
		test.Fatalf("disagreements: %+v, want branch.a alone", report.Disagreements)
	}
	if line := stderrLine(
		observation.Stderr,
		"pending corpus/task.a:",
	); line != "pending corpus/task.a: awaits #abc1234" {
		test.Fatalf("the pending line: %q in %s", line, observation.Stderr)
	}
}

// A sidecar never excuses a memory error: a program whose native run shows a sanitizer's report, filed by its sidecar
// under an open task, disagrees and is counted memory-unsafe, since that is how #sq84qqh's five release segfaults hid
// as library gaps.
func TestAgreementPendingNeverExcusesAMemoryError(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixtureWith(test, []agreementSource{
		{
			"corpus/unsafe.a",
			"print: 42\nnative: echo 42\nnative: echo '==1==ERROR: AddressSanitizer: heap-use-after-free on address 0x1' >&2\nnative: exit 1\n",
		},
	}, map[string]string{"corpus/unsafe.pending": "awaits #abc1234: reason\n"})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 1 ||
		report.Pending != 0 ||
		report.Disagreeing != 1 ||
		report.MemoryUnsafe != 1 ||
		!strings.HasSuffix(
			observation.Stderr,
			"\nagreement: compared 1, agreeing 0, ruled 0, checked stops 0, pending 0, disagreeing 1, memory-unsafe 1, refused 0\n",
		) {
		test.Fatalf(
			"exit %d, %+v, want one memory-unsafe disagreement, its sidecar not excusing it: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
}

// A sidecar naming a task --open-tasks doesn't hold excuses nothing: its program is judged as if it had none, so it
// disagrees, and a `closed sidecar` line and the report's closed_sidecars name it. The open task's sidecar still
// excuses. This is how two live wrong answers hid for three weeks under a sidecar naming a Done task (#92cnfpf).
// Mutant (agreement.mutants.md): the open check dropped, so closed.a reads pending and the run exits 0.
func TestAgreementClosedTaskSidecarExcusesNothing(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixtureWith(test, []agreementSource{
		{"corpus/open.a", disagreeingSource},
		{"corpus/closed.a", disagreeingSource},
	}, map[string]string{
		"corpus/open.pending":   "awaits #" + openTestTask + ": reason\n",
		"corpus/closed.pending": "awaits #zzz9999: reason\n",
	})
	observation, report := agreementCommand(test, dir, sha, head)
	if observation.Exit != 1 || report.Pending != 1 || report.Disagreeing != 1 || !strings.HasSuffix(
		observation.Stderr,
		"\nagreement: compared 2, agreeing 0, ruled 0, checked stops 0, pending 1, disagreeing 1, memory-unsafe 0, refused 0\n",
	) {
		test.Fatalf(
			"exit %d, %+v, want the open task's program pending and the closed task's disagreeing: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	if !reflect.DeepEqual(report.ClosedSidecars, []string{"corpus/closed.a"}) {
		test.Fatalf("closed_sidecars %v, want closed.a alone", report.ClosedSidecars)
	}
	for _, judged := range report.Programs {
		if judged.Path == "corpus/closed.a" && (judged.Judgment != "disagreeing" || judged.Task != "") {
			test.Fatalf("closed.a judged %+v, want disagreeing with no task", judged)
		}
	}
	if line := stderrLine(
		observation.Stderr,
		"closed sidecar corpus/closed.a:",
	); line != "closed sidecar corpus/closed.a: names #zzz9999, which isn't open, so it excuses nothing" {
		test.Fatalf("the closed sidecar line: %q in %s", line, observation.Stderr)
	}
}

// --open-tasks is one task id a line without its #: blank lines are skipped, an empty file holds no task open, and a
// line in any other form is refused, since a list in the wrong form would read every task as closed.
func TestReadOpenTasks(test *testing.T) {
	test.Parallel()
	dir := test.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if writeError := os.WriteFile(path, []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		return path
	}
	open, readOpenTasksError := readOpenTasks(write("good", "abc1234\n\n  92cnfpf \nshqn1d0"))
	if readOpenTasksError != nil ||
		!reflect.DeepEqual(open, map[string]bool{"abc1234": true, "92cnfpf": true, "shqn1d0": true}) {
		test.Fatalf("good list: %v, %v", open, readOpenTasksError)
	}
	if open, readOpenTasksError := readOpenTasks(write("empty", "")); readOpenTasksError != nil || len(open) != 0 {
		test.Fatalf("empty list: %v, %v, want none open", open, readOpenTasksError)
	}
	for _, bad := range []string{"#abc1234\n", "abc\n", "ABC1234\n", "abc1234 def5678\n"} {
		if _, readOpenTasksError := readOpenTasks(
			write("bad", bad),
		); readOpenTasksError == nil || !strings.Contains(readOpenTasksError.Error(), "is no task id") {
			test.Errorf("%q: %v, want refused as no task id", bad, readOpenTasksError)
		}
	}
	if _, readOpenTasksError := readOpenTasks(filepath.Join(dir, "missing")); readOpenTasksError == nil {
		test.Errorf("a missing list read, want refused")
	}
}

// The outcome hash covers each of the three runs' exit, stdout and stderr: a change in any one backend's stderr alone
// changes it, a byte moved from one stream to the next changes it, and the same runs hash alike. In a run, an agreeing
// program whose native stderr changes, which agreement never reads, still shows the change in its hash.
func TestAgreementOutcomeHash(test *testing.T) {
	test.Parallel()
	node, javascript, native := observation{Stdout: "42\n"}, observation{Stdout: "42\n"}, observation{Stdout: "42\n"}
	same := outcomeHash("", node, javascript, native)
	if len(same) != 64 || outcomeHash("", node, javascript, native) != same {
		test.Fatalf("hash %q isn't one hex SHA-256 the same runs make alike", same)
	}
	seen := map[string]string{same: "the runs as they were"}
	changed := func(observation observation) observation {
		observation.Stderr = "warning\n"
		return observation
	}
	for name, hash := range map[string]string{
		"node's stderr":                     outcomeHash("", changed(node), javascript, native),
		"javascript's stderr":               outcomeHash("", node, changed(javascript), native),
		"native's stderr":                   outcomeHash("", node, javascript, changed(native)),
		"native's newline moved to stderr":  outcomeHash("", node, javascript, observation{Stdout: "42", Stderr: "\n"}),
		"native's exit":                     outcomeHash("", node, javascript, observation{Exit: 1, Stdout: "42\n"}),
		"javascript's stdout moved to node": outcomeHash("", observation{Stdout: "42\n42\n"}, observation{}, native),
	} {
		if other, collides := seen[hash]; collides {
			test.Errorf("%s hashes as %s does", name, other)
		}
		seen[hash] = name
	}
	read := func(warning string) agreementProgram {
		dir, sha, head := agreementFixture(
			test,
			[]agreementSource{{"corpus/warns.a", "print: 42\nnative: echo 42\nnative: echo " + warning + " >&2\n"}},
		)
		observation, report := agreementCommand(test, dir, sha, head)
		if observation.Exit != 0 || len(report.Programs) != 1 || report.Programs[0].Judgment != "agreeing" {
			test.Fatalf(
				"exit %d, %+v, want warns.a agreeing: %s",
				observation.Exit,
				report.Programs,
				observation.Stderr,
			)
		}
		return report.Programs[0]
	}
	if warning, warnings := read(
		"warning",
	), read("warnings"); warning.OutcomeHash == warnings.OutcomeHash || len(warning.OutcomeHash) != 64 {
		test.Fatalf("native's stderr changed and the hash didn't: %q, %q", warning.OutcomeHash, warnings.OutcomeHash)
	}
}

// Node's run of a program that decodes or encodes JSON sees the JSON types tool as ADAMIC_JSON_TYPES, as the oracle's
// own runs do, and a program without JSON never does, so node.mjs never goes run the tool in a checkout without
// cohere (#x0zh2gq). json.a prints the variable on Node and the tool's path on both backends, so it agrees only when
// Node saw it; plain.a, the same lines with no JSON, disagrees with Node printing unset. Mutant (agreement.mutants.md):
// the variable never set, so json.a disagrees too.
func TestAgreementGivesNodeTheJsonTypesTool(test *testing.T) {
	test.Parallel()
	tool := filepath.Join(test.TempDir(), "json-types")
	lines := "print-env: ADAMIC_JSON_TYPES\njs-print: " + tool + "\nnative: echo " + tool + "\n"
	dir, sha, head := agreementFixture(test, []agreementSource{
		{"corpus/json.a", "// decodeJson\n" + lines},
		{"corpus/plain.a", lines},
	})
	observation, report := agreementCommand(test, dir, sha, head, "--json-types", tool)
	judgments := map[string]string{}
	for _, judged := range report.Programs {
		judgments[judged.Path] = judged.Judgment
	}
	if want := map[string]string{
		"corpus/json.a":  "agreeing",
		"corpus/plain.a": "disagreeing",
	}; !reflect.DeepEqual(judgments, want) {
		test.Fatalf("judgments %v, want %v: %s", judgments, want, observation.Stderr)
	}
	if len(report.Disagreements) != 1 || report.Disagreements[0].Node.Stdout != "unset\n" {
		test.Fatalf("plain.a's Node run: %+v, want it to print unset", report.Disagreements)
	}
}

// A native build is a compile, so it runs under --compile-timeout, not the runtime's --timeout: slow.a's build sleeps
// twice the runtime limit, well inside the compile limit, and agrees. Node and the program have to finish inside the
// runtime limit, so a run where a slow box kept one of them past it is run again with both times doubled. Before any
// program builds, one program of a single line builds natively, so a cold build cache makes the runtime's archives
// once; when that build fails, the run is void, naming it, and no program is judged as if its own build had failed
// (#x0zh2gq: every native build of a cold box timed out under the runtime limit). Mutants (agreement.mutants.md): the
// native build under the runtime limit, so slow.a is void; the warm-up's failure ignored, so the run reads every
// program as failing to build natively.
func TestAgreementNativeBuildsUnderTheCompileLimit(test *testing.T) {
	test.Parallel()
	dir, sha, head := agreementFixture(test, []agreementSource{{"corpus/slow.a", "print: 42\nnative: echo 42\n"}})
	slow := filepath.Join(test.TempDir(), "slow-adamic")
	var observation observation
	var report agreementReport
	for limit := time.Second; ; limit *= 2 {
		writeExecutable(test, slow, fmt.Sprintf(
			"#!/bin/sh\nif [ \"$1\" = build ]; then sleep %d; fi\nexec %s \"$@\"\n",
			int((2*limit).Seconds()),
			head,
		))
		observation, report = agreementCommand(test, dir, sha, slow, "--timeout", limit.String())
		var slowed []string
		if report.Void && !strings.Contains(report.VoidReason, "native compile") {
			slowed = append(slowed, report.VoidReason)
		}
		if !tooSlow(test, limit, slowed) {
			break
		}
	}
	if observation.Exit != 0 || report.Agreeing != 1 || report.Void {
		test.Fatalf(
			"exit %d, %+v, want slow.a agreeing under the compile limit: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
	cold := filepath.Join(test.TempDir(), "cold-adamic")
	writeExecutable(
		test,
		cold,
		"#!/bin/sh\ncase \"$2\" in */warm.a) echo 'adamic: the runtime archives failed to build' >&2; exit 1;; esac\n"+
			"exec "+
			head+
			" \"$@\"\n",
	)
	observation, report = agreementCommand(test, dir, sha, cold)
	if observation.Exit != 3 ||
		!report.Void ||
		!strings.Contains(report.VoidReason, "the native runtime didn't build") ||
		report.Disagreeing != 0 {
		test.Fatalf(
			"exit %d, %+v, want the run void on its warm-up's failure: %s",
			observation.Exit,
			report,
			observation.Stderr,
		)
	}
}

// The leak run turns leak detection on in exactly one variable, or refuses: a comparison environment spelled any other
// way would leave the leak run with leaks off and every program reading clean (Compiler's must on #anpw271). Mutant
// (leak-pass.mutants.md, leak-detection-unchecked): the count check dropped, so a respelled environment runs unchanged.
func TestLeakDetectionOnRefusesAnEnvironmentItCannotTurn(test *testing.T) {
	test.Parallel()
	turned, leakDetectionOnError := leakDetectionOn(
		[]string{"PATH=/bin", "ASAN_OPTIONS=halt_on_error=1:detect_leaks=0"},
	)
	if leakDetectionOnError != nil ||
		len(turned) != 2 ||
		turned[0] != "PATH=/bin" ||
		turned[1] != "ASAN_OPTIONS=halt_on_error=1:detect_leaks=1" {
		test.Fatalf(
			"one variable: got %q, %v; want detect_leaks=1 in the second and nothing else changed",
			turned,
			leakDetectionOnError,
		)
	}
	for _, environment := range [][]string{
		{"ASAN_OPTIONS=detect_leaks=false"},
		{"PATH=/bin"},
		{"ASAN_OPTIONS=detect_leaks=0", "LSAN_OPTIONS=detect_leaks=0"},
	} {
		if turned, leakDetectionOnError := leakDetectionOn(environment); leakDetectionOnError == nil {
			test.Errorf(
				"%q: got %q and no error; want a refusal, since detect_leaks=0 isn't in exactly one variable",
				environment,
				turned,
			)
		}
	}
}
