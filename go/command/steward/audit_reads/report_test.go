package audit_reads

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fillTrace is the recorded fill this file audits, written by hand in the form Loom's BPF tracer writes: go, pid 100,
// runs lib's test binary (201, with a thread 202 and a child 203 that runs a shell) and tool's (301). Besides go's own
// reads of the tree, which are no test's, they read: lib's testdata and a file lib's key holds by name, both held;
// shared/gap.txt, which lib's key leaves out; shared/child.txt, read by lib's child after a chdir, also left out; go's
// module cache, /proc, lib's own binary in /tmp and the shell; and tool's own file, a Go source of the toolchain and a
// file of a submodule. lib writes shared/written.txt and misses missing.txt, neither of them a read.
const fillTrace = "testdata/fill.txt"

// fillModule is the module of the tree the fill ran.
const fillModule = "example.test/m"

// fillKeys are the tree the fill ran and its units' keys, given by hand: lib's key holds its own files, its testdata
// file and go.mod by content and shared/declared.txt by name, and none of the rest of shared; tool's holds its own.
func fillKeys() GivenKeys {
	return GivenKeys{
		UnitDirectories: map[string]string{"lib": fillModule + "/lib", "tool": fillModule + "/tool"},
		TrackedFiles: map[string]bool{
			"go.mod":                true,
			"README.md":             true,
			"lib/lib.go":            true,
			"lib/lib_test.go":       true,
			"lib/testdata/held.txt": true,
			"shared/declared.txt":   true,
			"shared/gap.txt":        true,
			"shared/child.txt":      true,
			"shared/written.txt":    true,
			"tool/tool.go":          true,
			"tool/tool_test.go":     true,
		},
		Submodules: []string{"libraries/sub"},
		Holdings: map[string]Held{
			fillModule + "/lib": {
				Content: map[string]bool{
					"go.mod":                true,
					"lib/lib.go":            true,
					"lib/lib_test.go":       true,
					"lib/testdata/held.txt": true,
				},
				Names: map[string]bool{"shared/declared.txt": true},
			},
			fillModule + "/tool": {
				Content: map[string]bool{"go.mod": true, "tool/tool.go": true, "tool/tool_test.go": true},
			},
		},
	}
}

// readFixture is the trace at file, read.
func readFixture(test *testing.T, file string) Trace {
	test.Helper()
	opened, openError := os.Open(filepath.FromSlash(file))
	if openError != nil {
		test.Fatal(openError)
	}
	defer opened.Close()
	trace, traceError := ReadTrace(opened)
	if traceError != nil {
		test.Fatal(traceError)
	}
	return trace
}

// readText is trace, the text of a trace, read.
func readText(test *testing.T, trace string) Trace {
	test.Helper()
	read, traceError := ReadTrace(strings.NewReader(trace))
	if traceError != nil {
		test.Fatal(traceError)
	}
	return read
}

// audited is the report of trace held to keys, which must be one.
func audited(test *testing.T, trace Trace, keys Keys) Report {
	test.Helper()
	report, auditError := Audit(trace, keys)
	if auditError != nil {
		test.Fatal(auditError)
	}
	return report
}

// findingLines are a report's findings as the command prints them, unit, file and process.
func findingLines(report Report) []string {
	lines := []string{}
	for _, finding := range report.Findings {
		lines = append(lines, finding.Unit+"\t"+finding.File+"\t"+finding.Process.String())
	}
	return lines
}

// The fill's audit names exactly the two files lib's tests read that its key leaves out, the one lib's test binary
// read and the one its child read after a chdir, each with the process that read it, and nothing go read for the build;
// it holds the reads the keys hold, by content and by name; and it counts every read of anything but a tracked file
// apart, by place, go's module cache among them. Mutants: the key comparison dropped (the gap goes unnamed), children
// not followed (the child's read is lost), and the module cache classed as a tree file (it is named as a finding).
func TestAnAuditNamesEachTrackedFileATestReadThatItsKeyLeavesOut(test *testing.T) {
	test.Parallel()
	report := audited(test, readFixture(test, fillTrace), fillKeys())
	want := []string{
		fillModule + "/lib\tshared/child.txt\t203 sh",
		fillModule + "/lib\tshared/gap.txt\t201 lib.test",
	}
	if got := findingLines(report); !slices.Equal(got, want) {
		test.Errorf("the findings are %q, want %q", got, want)
	}
	if report.Runs != 2 || report.Held != 3 {
		test.Errorf("the audit read %d runs holding %d reads, want 2 runs holding 3", report.Runs, report.Held)
	}
	wantApart := map[Place]int{
		PlaceUntracked:   1,
		PlaceSubmodule:   1,
		PlaceModuleCache: 1,
		PlaceGo:          1,
		PlaceTemporary:   2,
		PlaceKernel:      1,
		PlaceSystem:      1,
	}
	if !maps.Equal(report.Apart, wantApart) {
		test.Errorf("the reads apart are %v, want %v", report.Apart, wantApart)
	}
	if len(report.Doubts) != 0 {
		test.Errorf("the fill's audit doubts %q, want none", report.Doubts)
	}
}

// A fill whose keys hold every tracked file its tests read has no finding and no doubt.
func TestAnAuditOfKeysThatHoldEveryReadNamesNothing(test *testing.T) {
	test.Parallel()
	keys := fillKeys()
	keys.Holdings[fillModule+"/lib"].Content["shared/gap.txt"] = true
	keys.Holdings[fillModule+"/lib"].Names["shared/child.txt"] = true
	report := audited(test, readFixture(test, fillTrace), keys)
	if len(report.Findings) != 0 || len(report.Doubts) != 0 {
		test.Errorf("the audit names %q and doubts %q, want neither", findingLines(report), report.Doubts)
	}
}

// A unit keyed on the whole tree holds every tracked file, and one the key refuses has no key to hold its reads to:
// its run is a doubt, never a finding.
func TestAnAuditHoldsAWholeTreeKeyToEveryFileAndDoubtsAUnitWithNoKey(test *testing.T) {
	test.Parallel()
	keys := fillKeys()
	keys.Holdings[fillModule+"/lib"] = Held{Whole: true}
	report := audited(test, readFixture(test, fillTrace), keys)
	if len(report.Findings) != 0 {
		test.Errorf("a key of the whole tree leaves out %q", findingLines(report))
	}
	delete(keys.Holdings, fillModule+"/lib")
	report = audited(test, readFixture(test, fillTrace), keys)
	if len(report.Findings) != 0 || report.Runs != 1 || len(report.Doubts) != 1 ||
		!strings.Contains(report.Doubts[0], fillModule+"/lib has no key") {
		test.Errorf("a unit with no key: findings %q, %d runs, doubts %q", findingLines(report), report.Runs,
			report.Doubts)
	}
}

// Each way a trace may hide a finding is a doubt said in words: a tracked file read by a thread the trace never placed,
// a line under a test's run that the reader can't read, and a test binary run where the trace never showed its
// directory. A read by an unplaced thread of anything but a tracked file, and a line of no test's, hide none.
func TestAnAuditSaysEveryDoubtTheTraceLeaves(test *testing.T) {
	test.Parallel()
	trace := readText(test, strings.Join([]string{
		`100 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 201`,
		`100 a line of go's that no reader knows`,
		`201 chdir("/work/adamic/lib") = 0`,
		`201 execve("/tmp/b001/lib.test", 0x0, 0x0) = 0`,
		`201 a line of lib's test that no reader knows`,
		`999 openat(AT_FDCWD, "/work/adamic/README.md", O_RDONLY) = 3</work/adamic/README.md>`,
		`999 openat(AT_FDCWD, "/tmp/scratch", O_RDONLY) = 3</tmp/scratch>`,
		`100 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 301`,
		`301 execve("/tmp/b002/tool.test", 0x0, 0x0) = 0`,
	}, "\n"))
	report := audited(test, trace, fillKeys())
	want := []string{
		"process 301 ran the test binary /tmp/b002/tool.test in a directory the trace never showed",
		"thread 999, which the trace never placed under a parent, read README.md",
		"line 5, of thread 201, isn't one the trace's reader knows",
	}
	if len(report.Doubts) != len(want) {
		test.Fatalf("the doubts are %q, want %d", report.Doubts, len(want))
	}
	for index, doubt := range report.Doubts {
		if !strings.HasPrefix(doubt, want[index]) {
			test.Errorf("doubt %d is %q, want it to start %q", index, doubt, want[index])
		}
	}
}

// The tree's root is the one every run names: a trace with no test binary's run, one whose runs fit no unit, and one
// whose runs fit two different roots are each refused, never read against a root guessed.
func TestAnAuditRefusesATraceWhoseRunsNameNoOneRoot(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name  string
		trace string
		want  string
	}{
		{"no run", `100 openat(AT_FDCWD, "/work/adamic/go.mod", O_RDONLY) = 3`, "holds no test binary's run"},
		{
			"no unit's run",
			"100 chdir(\"/work/elsewhere\") = 0\n100 execve(\"/tmp/b001/other.test\", 0x0, 0x0) = 0",
			"ran a unit of the tree",
		},
		{
			"two roots",
			strings.Join([]string{
				`100 clone(child_stack=NULL, flags=SIGCHLD) = 201`,
				`201 chdir("/one/lib") = 0`,
				`201 execve("/tmp/b001/lib.test", 0x0, 0x0) = 0`,
				`100 clone(child_stack=NULL, flags=SIGCHLD) = 301`,
				`301 chdir("/two/tool") = 0`,
				`301 execve("/tmp/b002/tool.test", 0x0, 0x0) = 0`,
			}, "\n"),
			"agree on no one root",
		},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			_, auditError := Audit(readText(test, row.trace), fillKeys())
			if auditError == nil || !strings.Contains(auditError.Error(), row.want) {
				test.Errorf("the audit's error is %v, want one saying %q", auditError, row.want)
			}
		})
	}
}
