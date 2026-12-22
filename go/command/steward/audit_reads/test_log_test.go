package audit_reads

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// layTestLog writes lines, each ended by a newline, as the test log of the package at directory in folder.
func layTestLog(test *testing.T, folder string, directory string, lines ...string) {
	test.Helper()
	name := filepath.Join(folder, filepath.FromSlash(directory), TestLogName)
	if makeError := os.MkdirAll(filepath.Dir(name), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(name, []byte(strings.Join(lines, "\n")+"\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

// A test log's reads are held to its package's key as a traced run's are: by path from the package's directory, or
// from the one the last chdir moved to, each file through a link to where it lands, an open as a content read, a stat
// as a lookup and an open of a directory as a listing. lib's log reads its testdata, which its key holds, and
// shared/link.txt, which it holds, landing on shared/target.txt, which it doesn't, and names each path the key leaves
// out, go.mod as one its modules part alone holds; tool, which ran and left no log, is a doubt. Mutants: the key
// comparison dropped (shared/gap.txt goes unnamed); the links left unfollowed (shared/target.txt goes unnamed).
func TestATestLogsReadsAreHeldToItsPackagesKey(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	if makeError := os.Mkdir(filepath.Join(root, "shared"), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(filepath.Join(root, "shared", "target.txt"), nil, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if linkError := os.Symlink("target.txt", filepath.Join(root, "shared", "link.txt")); linkError != nil {
		test.Fatal(linkError)
	}
	folder := test.TempDir()
	layTestLog(test, folder, "lib",
		"# test log",
		"getenv HOME",
		"open testdata/held.txt",
		"open ../shared/gap.txt",
		"open ../shared/gap.txt",
		"stat ../shared/looked.txt",
		"open ../go.mod",
		"open /etc/hosts",
		"chdir "+root+"/shared",
		"open link.txt",
		"open child.txt",
		"open "+root+"/shared",
	)
	keys := fillKeys()
	trace, cut, logsError := ReadTestLogs(folder, root, keys.Units())
	if logsError != nil {
		test.Fatal(logsError)
	}
	if len(cut) != 0 {
		test.Errorf("the logs of %q read as cut short, want none", cut)
	}
	report := audited(test, trace, keys)
	lib := fillModule + "/lib\t"
	none := "no part of the key holds it"
	want := []string{
		lib + "go.mod\t1 lib.test\theld only beyond the unit's declared parts: its modules part reads go.mod",
		lib + "shared\t1 lib.test\tlisted, and its reads part holds it as no set, so an entry added to it moves " +
			"nothing",
		lib + "shared/child.txt\t1 lib.test\t" + none,
		lib + "shared/gap.txt\t1 lib.test\t" + none,
		lib + "shared/looked.txt\t1 lib.test\tlooked up, and no part of the key holds it by content or by name",
		lib + "shared/target.txt\t1 lib.test\t" + none,
	}
	if got := findingLines(report.Findings); !slices.Equal(got, want) {
		test.Errorf("the findings are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	kinds := []FindingKind{}
	for _, finding := range report.Findings {
		kinds = append(kinds, finding.Kind)
	}
	wantKinds := []FindingKind{FindingModules, FindingListing, FindingFile, FindingFile, FindingLookup, FindingFile}
	if !slices.Equal(kinds, wantKinds) {
		test.Errorf("the findings are of kinds %q, want %q", kinds, wantKinds)
	}
	if !slices.Equal(report.Units, []string{fillModule + "/lib"}) || len(report.Doubts) != 1 ||
		!strings.HasPrefix(report.Doubts[0], fillModule+"/tool has no test binary's run") {
		test.Errorf("the audit judged %q and doubts %q, want lib judged and tool, which left no log, doubted",
			report.Units, report.Doubts)
	}
}

// The open of `.` that testing's Chdir makes, to come back to, is no listing of the package's directory, and only
// where the log shows that Chdir whole: a test's own listing of `.` stays, right before a Chdir, before an os.Chdir,
// which reads no `PWD` after it moves, and at the log's end. Mutants: the open a Chdir makes kept; every open of `.`
// left out.
func TestOnlyTheOpenAChdirMakesIsLeftOut(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name string
		log  []string
		want []string
	}{
		{
			"a Chdir",
			[]string{"open .", "getenv PWD", "chdir /tree", "getenv PWD", "getenv PWD", "open file"},
			[]string{"chdir /tree", "open file"},
		},
		{
			"a listing, then a Chdir",
			[]string{"open .", "open .", "getenv PWD", "chdir /tree", "getenv PWD", "open file"},
			[]string{"open .", "chdir /tree", "open file"},
		},
		{
			"a listing, then an os.Chdir",
			[]string{"open .", "getenv PWD", "chdir /tree", "open file"},
			[]string{"open .", "chdir /tree", "open file"},
		},
		{
			"a listing at the end",
			[]string{"open file", "open .", "getenv PWD"},
			[]string{"open file", "open ."},
		},
	} {
		log := strings.Join(append([]string{"# test log"}, row.log...), "\n") + "\n"
		lines, whole, readError := testLogLines(strings.NewReader(log))
		if want := append([]string{"# test log"}, row.want...); readError != nil || !whole ||
			!slices.Equal(lines, want) {
			test.Errorf("%s: the log keeps %q, whole %t (%v), want %q, whole", row.name, lines, whole, readError, want)
		}
	}
}

// chdirHelperVariable names the directory TestChdirHelper moves to, set only in the child TestAChdirLeavesTheLines
// starts.
const chdirHelperVariable = "AUDIT_READS_CHDIR_HELPER"

// TestChdirHelper is the child TestAChdirLeavesTheLinesTheReaderKnows runs: it moves with testing's Chdir.
func TestChdirHelper(test *testing.T) {
	directory := os.Getenv(chdirHelperVariable)
	if directory == "" {
		test.Skip("runs as the child of TestAChdirLeavesTheLinesTheReaderKnows")
	}
	test.Chdir(directory)
}

// testing's Chdir leaves in a real test log, written by this test's own binary, the lines the reader knows it by, so a
// go that writes others turns this red instead of naming a listing no test made.
func TestAChdirLeavesTheLinesTheReaderKnows(test *testing.T) {
	test.Parallel()
	name := filepath.Join(test.TempDir(), TestLogName)
	command := exec.Command(os.Args[0], "-test.run=^TestChdirHelper$", "-test.testlogfile="+name)
	command.Env = append(os.Environ(), chdirHelperVariable+"="+test.TempDir())
	if said, runError := command.CombinedOutput(); runError != nil {
		test.Fatalf("the child failed: %v\n%s", runError, said)
	}
	content, readError := os.ReadFile(name)
	if readError != nil {
		test.Fatal(readError)
	}
	lines, whole, linesError := testLogLines(strings.NewReader(string(content)))
	if linesError != nil || !whole || !strings.Contains(string(content), "\nopen .\n") ||
		slices.Contains(lines, "open .") {
		test.Errorf("the log keeps %q, whole %t (%v), want it whole and its Chdir's open of . left out of\n%s", lines,
			whole, linesError, content)
	}
}

// A log is whole only when it opens with its header and its last line is ended, as go's testing leaves it: one that is
// empty, that ends inside a line or that opens with another line was cut, and its package is said, its reads kept.
// Mutant: every log read as whole.
func TestATestLogCutShortIsSaid(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name  string
		log   string
		whole bool
	}{
		{"whole", "# test log\nopen held.txt\n", true},
		{"with no read", "# test log\n", true},
		{"empty", "", false},
		{"cut inside a line", "# test log\nopen held.txt\nopen he", false},
		{"with no header", "open held.txt\n", false},
	} {
		if _, whole, readError := testLogLines(strings.NewReader(row.log)); whole != row.whole || readError != nil {
			test.Errorf("a log %s reads as whole %t (%v), want %t", row.name, whole, readError, row.whole)
		}
	}
	folder := test.TempDir()
	layTestLog(test, folder, "lib", "open testdata/held.txt")
	trace, cut, logsError := ReadTestLogs(folder, test.TempDir(), fillKeys().Units())
	if logsError != nil || !slices.Equal(cut, []string{fillModule + "/lib"}) || len(trace.Runs) != 1 ||
		len(trace.Runs[0].Accesses) != 1 {
		test.Errorf("a log with no header gives %+v, cut %q (%v), want lib's one read and lib cut", trace.Runs, cut,
			logsError)
	}
}
