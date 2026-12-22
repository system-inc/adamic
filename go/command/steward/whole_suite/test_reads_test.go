package whole_suite

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/steward-go/source/report"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/command/steward/unit_key"
)

// noKeys answers no keys, for a test that isn't about what its suite's packages read, so its run lists no tree for
// them.
func noKeys(func() (*unit_key.Keyer, error)) (audit_reads.Keys, error) {
	return nil, errors.New("this test keys no tree")
}

// layLogs writes logs, each a package's test log by its directory from the tree's root, in folder.
func layLogs(test *testing.T, folder string, logs map[string]string) {
	test.Helper()
	for directory, log := range logs {
		name := filepath.Join(folder, filepath.FromSlash(directory), audit_reads.TestLogName)
		if makeError := os.MkdirAll(filepath.Dir(name), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(name, []byte(log), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
}

// loggingTools is tools, and for a replayed run, whose test binaries write no log, tools with logs laid in the folder
// the suite's script is handed before it is replayed. A real run's logs are its test binaries' own alone.
func loggingTools(test *testing.T, tools *steward.ToolRunner, logs map[string]string) *steward.ToolRunner {
	if !strings.HasSuffix(test.Name(), "/RecordedTools") {
		return tools
	}
	logging := *tools
	logging.Run = func(cancel context.Context, command steward.ToolCommand) (steward.ToolExit, error) {
		for _, argument := range command.Arguments {
			if filepath.Base(argument) == testLogFolderName {
				layLogs(test, argument, logs)
			}
		}
		return tools.Run(cancel, command)
	}
	return &logging
}

// readingTests is the fixture's library's test file with a test that reads a tracked file beside its package, which
// no part of its key holds.
const readingTests = "package shape\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n" +
	"func TestJudgedIsThere(test *testing.T) {\n" +
	"\tif _, readError := os.ReadFile(\"../" + judgedPath + "\"); readError != nil {\n" +
	"\t\ttest.Fatal(readError)\n\t}\n}\n"

// A merge whose library's test reads a tracked file its key doesn't declare passes, since the audit changes no
// verdict, and its Tests step names the file, says the other package has none, and says what a test log can't hear.
// The tree is keyed as a merge's is, its listing read in the image. Mutant: the key comparison dropped (the file goes
// unnamed).
func TestWholeSuiteNamesAReadOutsideAPackagesKey(test *testing.T) {
	test.Parallel()
	gate_fixture.EachRunner(test, func(test *testing.T, tools *steward.ToolRunner) {
		fixture := newSuiteFixture(test)
		files := maps.Clone(otherPackage)
		files["library/shape_test.go"] = readingTests
		merge := fixture.made.Commit(files)
		logging := loggingTools(test, tools, map[string]string{
			"library": "# test log\nopen ../" + judgedPath + "\n",
			"other":   "# test log\n",
		})
		step := steward.Step{Name: TestsName, Phase: report.PhaseTest,
			Run: tests(fixture.block, noJobScratch, keysOfTree)}
		run := verifyOnTheRoad(fixture, step, report.RunReasonIntegrate, merge, logging)
		if run.ExitCode != 0 || endedOf(run) != TestsName+" Passed" {
			test.Fatalf("verify exited %d with %q, want 0 and Tests Passed\n%s", run.ExitCode, endedOf(run),
				run.Said())
		}
		for _, says := range []string{
			"Tests: reads: library read " + judgedPath + ": no part of the key holds it\n",
			"Tests: reads: none outside the key of other\n",
			"Tests: reads: 2 of the 2 packages that ran are judged, 1 with none: 1 files and 0 lookups outside",
			"Tests: reads: " + testLogHears + "\n",
		} {
			if !strings.Contains(run.StandardOutput, says) {
				test.Errorf("the run doesn't say %q\n%s", says, run.Said())
			}
		}
	})
}

// Each package that ran is said by what it read outside its key, and only one that passed, left a whole log and read
// nothing outside it is said to have none: reader names a file, a lookup and its go.mod, which its key holds by entries
// alone, and entries, which read nothing else, names its go.mod too; walker, which listed directories and nothing
// else, names their topmost; clean and module, whose key hashes the go.mod it read, have none; silent left no log,
// cut's was cut and failed failed, each a doubt; and idle, a unit that didn't run, is said nowhere. The counts come
// first. Mutants: the key comparison dropped (the file goes unnamed); a unit with no run left unsaid (silent has no
// doubt); a package with listings said to have none; a module file the key hashes named as a gap; one it holds by
// entries counted as held (entries has none); the counts said last.
func TestEachPackagesReadsOutsideItsKeyAreSaid(test *testing.T) {
	test.Parallel()
	keys := audit_reads.GivenKeys{
		UnitDirectories: map[string]string{},
		TrackedFiles: map[string]bool{
			"go.mod":           true,
			"shared/gap.txt":   true,
			"shared/look.txt":  true,
			"corpus/a/a.txt":   true,
			"corpus/a/b/b.txt": true,
			"ledger/row.txt":   true,
		},
		Holdings: map[string]audit_reads.Held{},
	}
	ended := map[string]bool{}
	for _, name := range []string{"clean", "cut", "entries", "failed", "idle", "module", "reader", "silent", "walker"} {
		unit := "example.test/m/" + name
		keys.UnitDirectories[name] = unit
		keys.TrackedFiles[name+"/own.txt"] = true
		keys.Holdings[unit] = audit_reads.Held{
			Declared: unit_key.PathMatcher{Files: map[string]string{name + "/own.txt": "reads"}},
			Beyond:   unit_key.PathMatcher{Files: map[string]string{"go.mod": "modules"}},
			// The others hold go.mod by entries.
			ModulesWhole: name == "module",
		}
		if name != "idle" {
			ended[unit] = name != "failed"
		}
	}
	const byEntries = "its modules part holds the entries its build reaches and not the file, so an edit elsewhere " +
		"in it may not move the key"
	folder := test.TempDir()
	layLogs(test, folder, map[string]string{
		"clean":   "# test log\nopen own.txt\n",
		"cut":     "# test log\nopen own.txt\nopen ../sha",
		"entries": "# test log\nopen ../go.mod\n",
		"failed":  "# test log\nopen own.txt\n",
		"module":  "# test log\nopen ../go.mod\n",
		"reader":  "# test log\nopen ../shared/gap.txt\nstat ../shared/look.txt\nopen ../go.mod\n",
		"walker":  "# test log\nopen ../corpus\nopen ../corpus/a\nopen ../corpus/a/b\nopen ../ledger\n",
	})
	logs, logsError := audit_reads.NewTestLogs(folder, test.TempDir())
	if logsError != nil {
		test.Fatal(logsError)
	}
	for unit := range ended {
		if takeError := logs.Take(strings.TrimPrefix(unit, "example.test/m/"), unit); takeError != nil {
			test.Fatal(takeError)
		}
	}
	said, readsError := testReadsOf(logs, ended, func() (audit_reads.Keys, error) {
		return keys, nil
	})
	if readsError != nil {
		test.Fatal(readsError)
	}
	want := []string{
		"7 of the 8 packages that ran are judged, 2 with none: 3 files and 1 lookups outside their keys, 4 " +
			"directories listed that their keys hold as no set, 1 module files their keys hash whole, 3 reads held, " +
			"3 doubts",
		"entries read go.mod: " + byEntries,
		"reader read go.mod: " + byEntries,
		"reader read shared/gap.txt: no part of the key holds it",
		"reader read shared/look.txt: looked up, and no part of the key holds it by content or by name",
		"walker listed 4 directories its key holds as no set, so an entry added to one may not move the key, at or " +
			"under corpus, ledger",
		"doubt: example.test/m/silent has no test binary's run in the trace, so the trace clears nothing of it",
		"doubt: cut's test log was cut short, so it may hold less than its tests read",
		"doubt: failed failed, so its tests may have read less than a pass reads",
		"none outside the key of clean, module",
	}
	if !slices.Equal(said, want) {
		test.Errorf("the packages' reads are said as\n%s\nwant\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}
}

// Names go as many to a line as a line's room holds, every one of them said, and one longer than the room has a line
// of its own. A package's directories, sorted, are those under no other of them. Mutant: the room unread (one line
// holds them all).
func TestNamesFillLinesOfTheirRoom(test *testing.T) {
	test.Parallel()
	long := strings.Repeat("l", namesRoom+1)
	half := strings.Repeat("h", namesRoom/2)
	want := []string{"a, " + half, half, long, "b"}
	if got := namesLines([]string{"a", half, half, long, "b"}); !slices.Equal(got, want) {
		test.Errorf("the names go in lines %q, want %q", got, want)
	}
	if got := topmostOf([]string{"b/c/d", "a", "b", "ab", "a/b"}); !slices.Equal(got, []string{"a", "ab", "b"}) {
		test.Errorf("the topmost are %q, want a, ab and b", got)
	}
}
