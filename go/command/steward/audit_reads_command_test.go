package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
)

// auditFillTrace is audit_reads' recorded fill, which this command reads as a person or Loom gives it one.
const auditFillTrace = "audit_reads/testdata/fill.txt"

// auditFillModule is the module of the tree the recorded fill ran.
const auditFillModule = "example.test/m"

// auditFillKeys are the recorded fill's tree and keys, given: lib's key declares every tracked file its tests read but
// shared/gap.txt, holds the two it only looks up by name, and holds its testdata and shared by reads globs; tool's
// declares its own file and the submodule it reads.
func auditFillKeys() audit_reads.GivenKeys {
	tracked := map[string]bool{}
	for _, file := range []string{
		"go.mod",
		"lib/lib.go",
		"lib/testdata/held.txt",
		"shared/declared.txt",
		"shared/gap.txt",
		"shared/child.txt",
		"shared/named.txt",
		"shared/looked.txt",
		"shared/link.txt",
		"shared/target.txt",
		"shared/other-link.txt",
		"tool/tool.go",
		"libraries/sub/other.txt",
		"libraries/sub/data.txt",
	} {
		tracked[file] = true
	}
	declared := func(files ...string) unit_key.PathMatcher {
		matcher := unit_key.PathMatcher{Files: map[string]string{}}
		for _, file := range files {
			matcher.Files[file] = "reads"
		}
		return matcher
	}
	return audit_reads.GivenKeys{
		UnitDirectories: map[string]string{"lib": auditFillModule + "/lib", "tool": auditFillModule + "/tool"},
		TrackedFiles:    tracked,
		Submodules:      []string{"libraries/sub"},
		Holdings: map[string]audit_reads.Held{
			auditFillModule + "/lib": {
				Declared: declared(
					"lib/testdata/held.txt",
					"shared/child.txt",
					"shared/named.txt",
					"shared/link.txt",
					"shared/target.txt",
					"shared/other-link.txt",
					"go.mod",
					"libraries/sub",
				),
				Names: map[string]bool{"shared/declared.txt": true, "shared/looked.txt": true},
				Sets: unit_key.SetMatcher{
					Owners:   map[string]bool{"lib": true},
					Globs:    []string{"lib/testdata/*", "shared/*"},
					Packages: map[string]bool{"lib": true, "tool": true},
				},
			},
			auditFillModule + "/tool": {Declared: declared("tool/tool.go", "libraries/sub")},
		},
	}
}

// auditCommandTools are the project's tools with audit-reads keying the tree as keys, or refused with keysError, and
// what they were last asked to key, the root and the commit.
func auditCommandTools(keys audit_reads.Keys, keysError error) (projectCommandTools, func() [2]string) {
	var asked [2]string
	tools := projectCommandTools{auditKeys: func(root string, commit string) (audit_reads.Keys, error) {
		asked = [2]string{root, commit}
		return keys, keysError
	}}
	return tools, func() [2]string { return asked }
}

// auditCommandToolsOnly are auditCommandTools, for a call that never reads what they were asked.
func auditCommandToolsOnly(keys audit_reads.Keys, keysError error) projectCommandTools {
	tools, _ := auditCommandTools(keys, keysError)
	return tools
}

// audit-reads prints each finding as unit, file, process and why, then the count line, and exits 1; keys that hold
// every read leave the count line alone and exit 0; and the commit it is given is the one it keys.
func TestAuditReadsPrintsEachFindingAndExitsOneAndZeroWhenTheKeysHoldEveryRead(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	trace, absoluteError := filepath.Abs(auditFillTrace)
	if absoluteError != nil {
		test.Fatal(absoluteError)
	}
	tools, asked := auditCommandTools(auditFillKeys(), nil)
	ran := runCommand(root, map[string]string{}, tools, "audit-reads", trace, "--commit", "c0ffee")
	apart := "apart: untracked 1, submodule 1, git 1, module cache 1, go 1, temporary 2, kernel 1, system 2, other 0"
	want := auditFillModule + "/lib\tshared/gap.txt\t201 lib.test\tno part of the key holds it\n" +
		"audit-reads: reads outside a key 1, units with one 1, tree reads held 14, test runs 2; " + apart +
		"; doubts 0\n"
	if !ran.isProjectCommand || ran.exitCode != 1 || ran.standardOutput != want {
		test.Errorf("audit-reads exited %d and printed\n%s\nwant 1 and\n%s\n%s", ran.exitCode, ran.standardOutput, want,
			ran.standardError)
	}
	if asked() != [2]string{root, "c0ffee"} {
		test.Errorf("audit-reads keyed %q, want the root and the commit it was given", asked())
	}
	keys := auditFillKeys()
	keys.Holdings[auditFillModule+"/lib"].Declared.Files["shared/gap.txt"] = "reads"
	tools, _ = auditCommandTools(keys, nil)
	ran = runCommand(root, map[string]string{}, tools, "audit-reads", trace)
	want = "audit-reads: reads outside a key 0, units with one 0, tree reads held 15, test runs 2; " + apart +
		"; doubts 0\n"
	if ran.exitCode != 0 || ran.standardOutput != want || ran.standardError != "" {
		test.Errorf("audit-reads exited %d and printed\n%s%s\nwant 0 and\n%s", ran.exitCode, ran.standardOutput,
			ran.standardError, want)
	}
}

// audit-reads is refused with exit 2 for a trace it can't read, a tree it can't key, a call it isn't given one trace
// by, and a trace whose doubts leave it unable to say every key holds every read, each said on standard error.
func TestAuditReadsIsRefusedForWhatItCantRead(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	trace, absoluteError := filepath.Abs(auditFillTrace)
	if absoluteError != nil {
		test.Fatal(absoluteError)
	}
	doubtful := filepath.Join(root, "doubtful.txt")
	if writeError := os.WriteFile(doubtful, []byte(strings.Join([]string{
		`100 clone(child_stack=NULL, flags=SIGCHLD) = 201`,
		`201 chdir("/work/adamic/lib") = 0`,
		`201 execve("/tmp/b001/lib.test", 0x0, 0x0) = 0`,
		`999 openat(AT_FDCWD, "/work/adamic/shared/gap.txt", O_RDONLY) = 3`,
	}, "\n")), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	for _, row := range []struct {
		name      string
		tools     projectCommandTools
		arguments []string
		want      string
	}{
		{
			"a trace that isn't there",
			auditCommandToolsOnly(auditFillKeys(), nil),
			[]string{filepath.Join(root, "absent.txt")},
			"refused: the trace can't be read",
		},
		{
			"a tree it can't key",
			auditCommandToolsOnly(nil, errors.New("go list failed")),
			[]string{trace},
			"refused: the tree can't be keyed: go list failed",
		},
		// The library may refuse a call with no trace before audit-reads reads it, in its own words.
		{"no trace", auditCommandToolsOnly(auditFillKeys(), nil), nil, ""},
		{
			"a doubt and no finding",
			auditCommandToolsOnly(auditFillKeys(), nil),
			[]string{doubtful},
			"doubts stand",
		},
	} {
		ran := runCommand(root, map[string]string{}, row.tools, append([]string{"audit-reads"}, row.arguments...)...)
		if ran.exitCode != 2 || !strings.Contains(ran.standardError, row.want) {
			test.Errorf("%s: audit-reads exited %d and said %q, want 2 and %q", row.name, ran.exitCode,
				ran.standardError, row.want)
		}
	}
}

// A lost file beside the trace with any reason in it is a loss: audit-reads says each and the count on standard error
// and is refused, exit 2, though the keys hold every read. A lost file that isn't there is nothing lost, as the tracer
// writes none for a trace that lost nothing.
func TestAuditReadsIsRefusedForATraceThatLostAnything(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	trace, absoluteError := filepath.Abs(auditFillTrace)
	if absoluteError != nil {
		test.Fatal(absoluteError)
	}
	keys := auditFillKeys()
	keys.Holdings[auditFillModule+"/lib"].Declared.Files["shared/gap.txt"] = "reads"
	lost := filepath.Join(root, "trace.lost")
	reason := []byte("the ring buffer had no room for 12 records\n")
	if writeError := os.WriteFile(lost, reason, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	ran := runCommand(root, map[string]string{}, auditCommandToolsOnly(keys, nil), "audit-reads", trace, "--lost",
		lost)
	for _, said := range []string{
		"doubt: the tracer's lost file holds 1 reasons it lost records",
		"doubt: the tracer lost: the ring buffer had no room for 12 records",
		"refused: 2 doubts stand",
	} {
		if !strings.Contains(ran.standardError, said) {
			test.Errorf("audit-reads said\n%s\nwant it to say %q", ran.standardError, said)
		}
	}
	if ran.exitCode != 2 {
		test.Errorf("audit-reads of a lost trace exited %d, want 2", ran.exitCode)
	}
	ran = runCommand(root, map[string]string{}, auditCommandToolsOnly(keys, nil), "audit-reads", trace, "--lost",
		filepath.Join(root, "absent.lost"))
	if ran.exitCode != 0 {
		test.Errorf("audit-reads with no lost file exited %d, want 0\n%s", ran.exitCode, ran.standardError)
	}
}
