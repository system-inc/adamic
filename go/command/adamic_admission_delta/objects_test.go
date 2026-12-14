package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On Loom's integrate road the checkout's repository holds the base and the history laid beside it holds the head, so
// a run from the checkout finds the head only through --objects, naming the history's object directory. Here the
// checkout is commandFixture's repository and the history a clone of it with one more commit, which adds a program.
// Without --objects the run refuses as the road's did, git's "unknown revision" for the head; with it the run reads
// the head whole from the history's objects: resolves it, checks it out, diffs it against the base and classifies its
// programs. Mutant: GIT_ALTERNATE_OBJECT_DIRECTORIES left off executeWith's git, and the run with --objects refuses
// too.
func TestObjectsFindAHeadOnlyTheHistoryHolds(test *testing.T) {
	test.Parallel()
	dir, sha, _, head := commandFixture(test)
	history := filepath.Join(test.TempDir(), "history")
	if _, cloneError := git(dir, "clone", "--quiet", "--no-local", dir, history); cloneError != nil {
		test.Fatal(cloneError)
	}
	if writeError := os.WriteFile(
		filepath.Join(history, "corpus", "added.a"),
		[]byte("console.log('42');\n"),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	for _, gitArguments := range [][]string{
		{"config", "user.email", "test@example.invalid"},
		{"config", "user.name", "Test"},
		{"add", "."},
		{"commit", "-qm", "the change"},
	} {
		if _, gitError := git(history, gitArguments...); gitError != nil {
			test.Fatal(gitError)
		}
	}
	candidate, gitError := git(history, "rev-parse", "HEAD")
	if gitError != nil {
		test.Fatal(gitError)
	}
	if _, gitError := git(dir, "cat-file", "-e", candidate+"^{commit}"); gitError == nil {
		test.Fatalf("the checkout's repository holds %s, so the run would find it without --objects", candidate)
	}
	blob, gitError := git(history, "rev-parse", "HEAD:corpus/input.a")
	if gitError != nil {
		test.Fatal(gitError)
	}
	data, encodeError := json.Marshal(manifest{Sha: candidate, Generator: "generator.py", Corpora: []corpus{
		{Name: "witnesses", Programs: []program{{Path: "corpus/input.a", Blob: blob}}},
	}})
	if encodeError != nil {
		test.Fatal(encodeError)
	}
	manifestPath := filepath.Join(test.TempDir(), "manifest.json")
	if writeError := os.WriteFile(manifestPath, data, 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	// Both compilers accept every program, so nothing is newly admitted and nothing runs on Node or natively: the
	// run judges how it reads the head, and nothing of the box's toolchain.
	arguments := []string{"--base", sha, "--head", candidate, "--base-binary", head, "--head-binary", head,
		"--manifest", manifestPath, "--json"}
	refused := invokeCommand(test, dir, arguments...)
	if refused.Exit != 1 || !strings.Contains(refused.Stderr, "unknown revision") {
		test.Fatalf("with no --objects the run exited %d, want 1 with git's unknown revision for the head\n%s",
			refused.Exit, refused.Stderr)
	}
	historyObjects := filepath.Join(history, ".git", "objects")
	observation := invokeCommand(test, dir, append(arguments, "--objects", historyObjects)...)
	var report report
	if decodeError := json.Unmarshal([]byte(observation.Stdout), &report); decodeError != nil {
		test.Fatalf("with --objects the run printed no report (%v), exit %d\n%s", decodeError, observation.Exit,
			observation.Stderr)
	}
	if observation.Exit != 0 || report.Verdict != "pass" || report.Head != candidate || report.Base != sha {
		test.Fatalf("with --objects the run exited %d, verdict %q, head %s and base %s; want 0, pass, %s and %s\n%s",
			observation.Exit, report.Verdict, report.Head, report.Base, candidate, sha, observation.Stderr)
	}
	if report.DiffCount != 1 || report.Diff[0].Path != "corpus/added.a" {
		test.Fatalf("the diff from the base to the head is %+v, want the one program the head adds", report.Diff)
	}
	classes := map[string]string{}
	for _, record := range report.Programs {
		classes[record.Path] = record.Class
	}
	if classes["corpus/added.a"] != "accepted-by-both" || classes["corpus/input.a"] != "accepted-by-both" {
		test.Fatalf("the programs' classes are %v, want both read from the head's checkout and accepted by both",
			classes)
	}
	missing := invokeCommand(test, dir, append(arguments, "--objects", filepath.Join(history, "no-objects"))...)
	if missing.Exit != 1 || !strings.Contains(missing.Stderr, "--objects") {
		test.Fatalf("an --objects that isn't there exited %d, want 1 naming the flag\n%s", missing.Exit,
			missing.Stderr)
	}
}
