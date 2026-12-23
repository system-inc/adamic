package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// nonHaltingReportScript is a native program's shell lines for a UBSan runtime error that doesn't halt: the report on
// stderr, and the program runs on to exit 0 with its stdout whole.
const nonHaltingReportScript = "echo 'main.c:3:5: runtime error: signed integer overflow' >&2\n" +
	"echo 'SUMMARY: UndefinedBehaviorSanitizer: undefined-behavior main.c:3:5' >&2\n"

const reportSummary = "SUMMARY: UndefinedBehaviorSanitizer: undefined-behavior main.c:3:5"

// deltaNativeCommand runs the delta over commandFixture's one program, newly accepted at head, whose compiler emits
// javascript and a native program of the shell lines native, with files committed over the fixture's.
func deltaNativeCommand(test *testing.T, javascript, native string, files map[string]string) (observation, report) {
	test.Helper()
	dir, sha, base, head := commandFixture(test)
	writeExecutable(
		test,
		head,
		"#!/bin/sh\ncase \"$1\" in\nadmission-lower) exit 0;;\nc) echo C;;\njs) echo \""+javascript+
			"\";;\nbuild) cat > \"$4.tmp\" <<'NATIVE'\n#!/bin/sh\n"+native+
			"NATIVE\nchmod +x \"$4.tmp\" && mv \"$4.tmp\" \"$4\";;\nesac\n",
	)
	for path, text := range files {
		if writeError := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		if _, gitError := git(dir, "add", path); gitError != nil {
			test.Fatal(gitError)
		}
	}
	if len(files) > 0 {
		if _, gitError := git(dir, "commit", "-qm", "delta input"); gitError != nil {
			test.Fatal(gitError)
		}
		committed, gitError := git(dir, "rev-parse", "HEAD")
		if gitError != nil {
			test.Fatal(gitError)
		}
		sha = committed
	}
	run := invokeCommand(
		test,
		dir,
		"--base", sha,
		"--head", sha,
		"--base-binary", base,
		"--head-binary", head,
		"--corpus", "corpus",
		"--json",
	)
	var result report
	if decodeError := json.Unmarshal([]byte(run.Stdout), &result); decodeError != nil {
		test.Fatal(decodeError, run.Stderr, run.Stdout)
	}
	return run, result
}

// failedForAMemoryError holds a run to the delta's failure for the fixture's one program: the verdict, the program
// named, and its report printed.
func failedForAMemoryError(test *testing.T, run observation, result report) {
	test.Helper()
	if run.Exit == 0 ||
		result.Verdict != "fail" ||
		!slices.Equal(result.MemoryUnsafePaths, []string{"corpus/input.a"}) ||
		!result.Programs[0].MemoryUnsafe {
		test.Fatalf("exit %d, verdict %q, memory errors %v: %s", run.Exit, result.Verdict, result.MemoryUnsafePaths,
			run.Stderr)
	}
	for _, said := range []string{
		"memory errors: 1\n",
		"disagreeing corpus/input.a:",
		"memory-unsafe",
		"\n" + reportSummary + "\n",
		"admitted corpus/input.a (adhoc): a memory error in its native run\n",
	} {
		if !strings.Contains(run.Stderr, said) {
			test.Fatalf("stderr is missing %q: %s", said, run.Stderr)
		}
	}
}

// A newly admitted program whose native run agrees with Node in exit and stdout and writes a sanitizer's report fails
// the delta. Mutant (delta-memory.mutants.md): a memory error no longer disagrees, so the run passes.
func TestDeltaAgreeingRunWithASanitizersReportFails(test *testing.T) {
	test.Parallel()
	run, result := deltaNativeCommand(test, "console.log('42');", "echo 42\n"+nonHaltingReportScript, nil)
	failedForAMemoryError(test, run, result)
	if result.NodeAgreements != 0 || result.Admitted != 1 {
		test.Fatalf("%d agreements and %d admitted, want the run counted as no agreement", result.NodeAgreements,
			result.Admitted)
	}
}

// A ruling never rules a memory error: a ruled backend divergence whose row holds its native run exactly, a
// sanitizer's report and all, fails. Mutant (delta-memory.mutants.md): a ruled program's report passes.
func TestDeltaRuledRunWithASanitizersReportFails(test *testing.T) {
	test.Parallel()
	divergences, encodeError := json.Marshal(ruledBackendDivergenceList{
		Comment: "Adding a row is a ruling routed to @system_adamic",
		Divergences: []ruledBackendDivergence{{
			Fixture: "corpus/input.a",
			Ruling:  "Adamic, on #tqm95v6",
			Reason:  "the backends are ruled to print what the source on Node can't",
			Node:    &backendOutcome{Stdout: "42\n"},
			Native: backendOutcome{
				Stdout: "backends\n",
				Stderr: "main.c:3:5: runtime error: signed integer overflow\n" + reportSummary + "\n",
			},
			JavaScript: backendOutcome{Stdout: "backends\n"},
		}},
	})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	run, result := deltaNativeCommand(
		test,
		"console.log('backends');",
		"echo backends\n"+nonHaltingReportScript,
		map[string]string{
			"go/tests/oracle/testdata/backend_divergences.json": string(divergences),
			// The fixture's Node prints by what the file holds, so the emitted JavaScript can print the row's line.
			"go/tests/oracle/node/node.mjs": "import {readFileSync} from 'node:fs';" +
				"console.log(readFileSync(process.argv[2],'utf8').includes('backends')?'backends':'42');\n",
		},
	)
	failedForAMemoryError(test, run, result)
	if result.RuledBackendDivergences != 0 || !result.Programs[0].RuledBackendDivergence {
		test.Fatalf("%d ruled divergences counted, matched %t, want the ruling matched and not counted",
			result.RuledBackendDivergences, result.Programs[0].RuledBackendDivergence)
	}
}

// A negative witness's repair that agrees with Node and writes a sanitizer's report proves nothing, so the witness is
// refused and the repair's report is printed. Mutant (delta-memory.mutants.md): the repair's report unread, so
// repair_agree reads true.
func TestDeltaRepairRunWithASanitizersReportFails(test *testing.T) {
	test.Parallel()
	run, result := checkedBoundaryCommandWith(
		test,
		true,
		"input.a",
		`printf '#!/bin/sh\necho 42\necho "`+reportSummary+
			`" >&2\n' > "$4.tmp" && chmod +x "$4.tmp" && mv "$4.tmp" "$4" && exit 0;`,
	)
	if run.Exit == 0 ||
		result.Verdict != "fail" ||
		result.AcceptedWitnesses != 0 ||
		result.Programs[0].NegativeWitness ||
		result.Programs[0].RepairAgree == nil ||
		*result.Programs[0].RepairAgree {
		test.Fatal("a repair with a memory error proved its witness", run, result)
	}
	if !slices.Equal(result.MemoryUnsafePaths, []string{"corpus/input.a"}) ||
		result.Programs[0].RepairNative == nil ||
		!strings.Contains(run.Stderr, ", in its repair's run\n"+reportSummary+"\n") {
		test.Fatal("the repair's report isn't kept and printed", run, result)
	}
}
