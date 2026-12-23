package tracked

// The independent review's adversarial cases for a source with no .git (#cyasrr4), kept as tests: hostile names
// survive -z parsing, and each change git sees is seen here.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"

	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
)

func gg(test *testing.T, dir string, arguments ...string) string {
	test.Helper()
	command := toolchain.GitCommand(append(
		[]string{"-C", dir, "-c", "user.name=x", "-c", "user.email=x@x", "-c", "commit.gpgsign=false"},
		arguments...,
	)...)
	out, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("git %v: %v %s", arguments, combinedOutputError, out)
	}
	return string(out)
}

func TestAdversarialEntries(test *testing.T) {
	test.Parallel()
	repo := test.TempDir()
	gg(test, repo, "init", "-q")
	names := []string{
		"tab\there.md",
		"new\nline.md",
		" lead space.md",
		"trail space .md",
		"\"quoted\".md",
		"unié.md",
		"Case.md",
	}
	// done fails the test at a step of its setup that didn't land.
	done := func(stepError error) {
		test.Helper()
		if stepError != nil {
			test.Fatal(stepError)
		}
	}
	for _, name := range names {
		done(os.WriteFile(filepath.Join(repo, name), []byte(name), 0o644))
	}
	done(child_guard.WriteProgram(filepath.Join(repo, "run.sh"), []byte("#!/bin/sh\n")))
	done(os.Symlink("Case.md", filepath.Join(repo, "link")))
	gg(test, repo, "add", ".")
	gg(test, repo, "commit", "-qm", "1")
	source := test.TempDir()
	if writeError := Write(repo, source); writeError != nil {
		test.Fatal(writeError)
	}
	// unpack via git archive
	// The directories reach the shell as its positional parameters, never as text it parses.
	arch := exec.Command("sh", "-c", `git -C "$1" archive HEAD | tar -x -C "$2"`, "sh", repo, source)
	arch.Env = toolchain.GitEnvironment()
	if out, combinedOutputError := arch.CombinedOutput(); combinedOutputError != nil {
		test.Fatal(combinedOutputError, string(out))
	}
	entries, filesError := Files(source)
	if filesError != nil {
		test.Fatal(filesError)
	}
	var paths []string
	for _, entry := range entries {
		paths = append(paths, entry.Mode+" "+entry.Path)
	}
	test.Logf("entries: %q", paths)
	missing, changed, changedError := Changed(source, entries)
	test.Logf("clean: missing=%q changed=%q err=%v", missing, changed, changedError)
	if len(missing)+len(changed) != 0 || changedError != nil {
		test.Errorf("clean tree not clean")
	}
	if len(entries) != len(names)+2 {
		test.Errorf("%d entries for %d files", len(entries), len(names)+2)
	}
	check := func(name string, mutate func(), want ...string) {
		test.Helper()
		mutate()
		nowMissing, nowChanged, changedError := Changed(source, entries)
		test.Logf("%s: missing=%q changed=%q err=%v", name, nowMissing, nowChanged, changedError)
		if changedError != nil || len(nowMissing) != 0 || strings.Join(nowChanged, "|") != strings.Join(want, "|") {
			test.Errorf("%s: changed %q, git would say %q", name, nowChanged, want)
		}
	}
	inSource := func(name string) string { return filepath.Join(source, name) }
	check("group-only x on 100644 file (git: unchanged)", func() { done(os.Chmod(inSource("Case.md"), 0o654)) })
	done(os.Chmod(inSource("Case.md"), 0o644))
	check(
		"other-x only on 100755 file (git: mode change)",
		func() { done(os.Chmod(inSource("run.sh"), 0o645)) },
		"run.sh",
	)
	done(os.Chmod(inSource("run.sh"), 0o755))
	check("symlink retargeted", func() {
		done(os.Remove(inSource("link")))
		done(os.Symlink("tab\there.md", inSource("link")))
	}, "link")
	check(
		"symlink replaced by regular file with target text",
		func() {
			done(os.Remove(inSource("link")))
			done(os.WriteFile(inSource("link"), []byte("Case.md"), 0o644))
		},
		"link",
	)
	done(os.Remove(inSource("link")))
	done(os.Symlink("Case.md", inSource("link")))
	check(
		"tab-name content changed",
		func() { done(os.WriteFile(inSource("tab\there.md"), []byte("zz"), 0o644)) },
		"tab\there.md",
	)
}
