package audit_reads

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/unit_key"
)

// fillTrace is the recorded fill this file audits, written by hand in the form Loom's BPF tracer writes: go, pid 100,
// runs lib's test binary (201, with a thread 202 and a child 203 that runs a shell) and tool's (301). Besides go's own
// reads of the tree, which are no test's, lib's run reads its testdata, held; looks up a file its key holds by name,
// held; reads shared/gap.txt, which no part of its key holds, a file its key holds by name alone, go.mod, which only
// its modules part holds, and a file the submodule libraries/sub tracks, which it doesn't declare; looks up
// shared/looked.txt, which its key doesn't hold; and, in its child after a chdir, reads shared/child.txt. It reads
// git's `HEAD`, go's module cache, /proc, its own binary in /tmp and the shell, writes an untracked file and misses
// another. tool's run reads its own file, a Go source of the toolchain and a file of the submodule it declares, and
// looks up a path the submodule doesn't track.
const fillTrace = "testdata/fill.txt"

// fillModule is the module of the tree the fill ran.
const fillModule = "example.test/m"

// matched holds each of files by part.
func matched(part string, files ...string) unit_key.PathMatcher {
	matcher := unit_key.PathMatcher{Files: map[string]string{}}
	for _, file := range files {
		matcher.Files[file] = part
	}
	return matcher
}

// fillKeys are the tree the fill ran and its units' keys, given by hand: lib's closure holds its own Go files, its
// reads its testdata file, its modules go.mod, and it holds two files of shared by name; tool's holds its own files
// and, by a reads line, the submodule libraries/sub.
func fillKeys() GivenKeys {
	tracked := map[string]bool{}
	for _, file := range []string{
		"go.mod",
		"README.md",
		"lib/lib.go",
		"lib/lib_test.go",
		"lib/testdata/held.txt",
		"shared/declared.txt",
		"shared/gap.txt",
		"shared/child.txt",
		"shared/named.txt",
		"shared/looked.txt",
		"tool/tool.go",
		"tool/tool_test.go",
		"libraries/sub/other.txt",
		"libraries/sub/data.txt",
	} {
		tracked[file] = true
	}
	lib := Held{
		Declared: matched("closure", "lib/lib.go", "lib/lib_test.go"),
		Beyond:   matched("modules", "go.mod"),
		Names:    map[string]bool{"shared/declared.txt": true, "shared/named.txt": true},
	}
	lib.Declared.Add(matched("reads", "lib/testdata/held.txt"))
	tool := Held{
		Declared: matched("closure", "tool/tool.go", "tool/tool_test.go"),
		Beyond:   matched("modules", "go.mod"),
	}
	tool.Declared.Add(matched("reads", "libraries/sub"))
	return GivenKeys{
		UnitDirectories: map[string]string{"lib": fillModule + "/lib", "tool": fillModule + "/tool"},
		TrackedFiles:    tracked,
		Submodules:      []string{"libraries/sub"},
		Holdings:        map[string]Held{fillModule + "/lib": lib, fillModule + "/tool": tool},
	}
}

// readFixture is the trace at file, read.
func readFixture(test *testing.T, file string) Trace {
	test.Helper()
	content, readError := os.ReadFile(filepath.FromSlash(file))
	if readError != nil {
		test.Fatal(readError)
	}
	return readText(test, string(content))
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

// findingLines are findings as the command prints them: unit, file, process and why.
func findingLines(findings []Finding) []string {
	lines := []string{}
	for _, finding := range findings {
		lines = append(lines, finding.Unit+"\t"+finding.File+"\t"+finding.Process.String()+"\t"+finding.Why)
	}
	return lines
}

// The fill's audit holds each content read to what lib's declared parts hold, so it names every file lib's tests read
// that they don't declare: one no part holds, one its child read after a chdir, one held by name alone, one held only
// by the modules part, and a file a submodule tracks, by its path; each with the process that read it and why. Its
// lookups are the census's: a name the key holds is held, and a file it doesn't is an under-key. go's own reads of the
// tree are no test's, and every read of anything else is counted apart, by place, a path the submodule doesn't track
// among them. Mutants: the key comparison dropped (the gap goes unnamed), children not followed (the child's read is
// lost), the module cache classed as a tree file (it is named), a read held beyond the declared parts counted held
// (go.mod goes unnamed), a content read of a name counted held (shared/named.txt goes unnamed), and a file a submodule
// tracks classed apart (libraries/sub/other.txt goes unnamed).
func TestAnAuditNamesEachTrackedFileATestReadThatItsKeyLeavesOut(test *testing.T) {
	test.Parallel()
	report := audited(test, readFixture(test, fillTrace), fillKeys())
	lib := fillModule + "/lib\t"
	want := []string{
		lib + "go.mod\t201 lib.test\theld only beyond the unit's declared parts: its modules part reads go.mod",
		lib + "libraries/sub/other.txt\t201 lib.test\tno part of the key holds it",
		lib + "shared/child.txt\t203 sh\tno part of the key holds it",
		lib + "shared/gap.txt\t201 lib.test\tno part of the key holds it",
		lib + "shared/named.txt\t201 lib.test\theld by name alone, so an edit to it moves nothing",
	}
	if got := findingLines(report.Findings); !slices.Equal(got, want) {
		test.Errorf("the findings are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	wantUnder := []string{lib + "shared/looked.txt\t201 lib.test\tlooked up, and no part of the key holds it"}
	if got := findingLines(report.UnderKeys); !slices.Equal(got, wantUnder) {
		test.Errorf("the under-keys are %q, want %q", got, wantUnder)
	}
	if report.Runs != 2 || report.Held != 4 {
		test.Errorf("the audit read %d runs holding %d reads, want 2 runs holding 4", report.Runs, report.Held)
	}
	wantApart := map[Place]int{
		PlaceUntracked:   2,
		PlaceSubmodule:   1,
		PlaceGit:         1,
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

// A fill whose keys declare every tracked file its tests read, and hold every one they look up, has no finding, no
// under-key and no doubt.
func TestAnAuditOfKeysThatHoldEveryReadNamesNothing(test *testing.T) {
	test.Parallel()
	keys := fillKeys()
	lib := keys.Holdings[fillModule+"/lib"]
	lib.Declared.Add(matched("reads", "go.mod", "libraries/sub", "shared/child.txt", "shared/gap.txt",
		"shared/named.txt", "shared/looked.txt"))
	keys.Holdings[fillModule+"/lib"] = lib
	report := audited(test, readFixture(test, fillTrace), keys)
	if len(report.Findings)+len(report.UnderKeys)+len(report.Doubts) != 0 {
		test.Errorf("the audit names %q, counts %q under keys and doubts %q, want none", findingLines(report.Findings),
			findingLines(report.UnderKeys), report.Doubts)
	}
}

// A unit keyed on the whole tree still declares only what its declared parts hold, so its undeclared reads stay
// findings, each held beyond them (Adamic Loom's ruling 1 on #v5qe2nm); its lookups are held. A unit the key refuses
// has no key to hold its reads to: its run is a doubt, never a finding.
func TestAnAuditHoldsAWholeTreeKeyToItsDeclaredPartsAndDoubtsAUnitWithNoKey(test *testing.T) {
	test.Parallel()
	keys := fillKeys()
	lib := keys.Holdings[fillModule+"/lib"]
	lib.Beyond.Add(unit_key.PathMatcher{Anything: "it keys on its whole tree: lib imports os/exec"})
	keys.Holdings[fillModule+"/lib"] = lib
	report := audited(test, readFixture(test, fillTrace), keys)
	if len(report.Findings) != 5 || len(report.UnderKeys) != 0 {
		test.Errorf("a key of the whole tree: findings %q, under-keys %q", findingLines(report.Findings),
			findingLines(report.UnderKeys))
	}
	for _, finding := range report.Findings {
		if !strings.HasPrefix(finding.Why, "held only beyond the unit's declared parts: it keys on its whole tree") {
			test.Errorf("%s is %q, want it held only beyond the declared parts", finding.File, finding.Why)
		}
	}
	delete(keys.Holdings, fillModule+"/lib")
	report = audited(test, readFixture(test, fillTrace), keys)
	if len(report.Findings) != 0 || report.Runs != 1 || len(report.Doubts) != 1 ||
		!strings.Contains(report.Doubts[0], fillModule+"/lib has no key") {
		test.Errorf("a unit with no key: findings %q, %d runs, doubts %q", findingLines(report.Findings), report.Runs,
			report.Doubts)
	}
}

// Each way a trace may hide a finding is a doubt said in words: a test binary run where the trace never showed its
// directory, a tracked file a run wrote, a tracked file read by a thread the trace never placed, and a line under a
// test's run that the reader can't read. A read by an unplaced thread of anything but a tracked file, and a line of no
// test's, hide none.
func TestAnAuditSaysEveryDoubtTheTraceLeaves(test *testing.T) {
	test.Parallel()
	trace := readText(test, strings.Join([]string{
		`100 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 201`,
		`100 a line of go's that no reader knows`,
		`201 chdir("/work/adamic/lib") = 0`,
		`201 execve("/tmp/b001/lib.test", 0x0, 0x0) = 0`,
		`201 a line of lib's test that no reader knows`,
		`201 openat(AT_FDCWD, "/work/adamic/shared/gap.txt", O_WRONLY|O_TRUNC) = 3`,
		`201 openat(AT_FDCWD, "/work/adamic/shared/gap.txt", O_RDONLY) = 3`,
		`999 openat(AT_FDCWD, "/work/adamic/README.md", O_RDONLY) = 3</work/adamic/README.md>`,
		`999 openat(AT_FDCWD, "/tmp/scratch", O_RDONLY) = 3</tmp/scratch>`,
		`100 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 301`,
		`301 execve("/tmp/b002/tool.test", 0x0, 0x0) = 0`,
	}, "\n"))
	report := audited(test, trace, fillKeys())
	want := []string{
		"process 301 ran the test binary /tmp/b002/tool.test in a directory the trace never showed",
		"process 201 lib.test of " + fillModule + "/lib wrote shared/gap.txt, a tracked file",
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
	if len(report.Findings) != 0 {
		test.Errorf("a file the run wrote before it read it is its own output, and the audit names %q",
			findingLines(report.Findings))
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

// lossRun is a trace of lib's test binary reading only what lib's key declares, which audits clean on its own.
var lossRun = []string{
	`100 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 201`,
	`201 chdir("/work/adamic/lib") = 0`,
	`201 execve("/tmp/b001/lib.test", 0x0, 0x0) = 0`,
	`201 openat(AT_FDCWD, "/work/adamic/lib/testdata/held.txt", O_RDONLY) = 3`,
}

// A trace that lost anything clears no unit (Adamic Loom's term 1): the tracer's loss line it ends a lost trace with,
// a call of thread 0, and each reason of its lost file are doubts, said first, with the lost file's count of reasons,
// though every read the trace holds is held. Without them the same trace audits clean. Mutant: the losses left out of
// the report's doubts.
func TestAnAuditDoubtsEveryLossTheTracerSays(test *testing.T) {
	test.Parallel()
	clean := audited(test, readText(test, strings.Join(lossRun, "\n")), fillKeys())
	if len(clean.Findings)+len(clean.Doubts) != 0 || clean.Held != 1 {
		test.Fatalf("the run alone audits %q and doubts %q holding %d, want it clean", findingLines(clean.Findings),
			clean.Doubts, clean.Held)
	}
	lossLine := `0 openat(AT_FDCWD, "/", O_RDONLY) = 3`
	lostTrace := readText(test, strings.Join(append(slices.Clone(lossRun), lossLine), "\n"))
	reasons, lostError := ReadLost(strings.NewReader(
		"the ring buffer had no room for 12 records\n\n3 descriptors would not walk to a path in the kernel\n",
	))
	if lostError != nil {
		test.Fatal(lostError)
	}
	lostTrace.Losses = append(lostTrace.Losses, reasons...)
	report := audited(test, lostTrace, fillKeys())
	want := []string{
		"line 5 is the tracer's loss line, a call of thread 0, so the trace lost records",
		"the tracer's lost file holds 2 reasons it lost records, so the trace clears no unit",
		"the tracer lost: the ring buffer had no room for 12 records",
		"the tracer lost: 3 descriptors would not walk to a path in the kernel",
	}
	if len(report.Doubts) != len(want) || len(report.Findings) != 0 {
		test.Fatalf("a lost trace audits %q and doubts %q, want the %d losses alone", findingLines(report.Findings),
			report.Doubts, len(want))
	}
	for index, doubt := range report.Doubts {
		if !strings.HasPrefix(doubt, want[index]) {
			test.Errorf("doubt %d is %q, want it to start %q", index, doubt, want[index])
		}
	}
	if none, noneError := ReadLost(strings.NewReader("\n")); len(none) != 0 || noneError != nil {
		test.Errorf("a lost file holding no reason reads %q (%v), want nothing lost", none, noneError)
	}
}

// A path is read exactly as Loom's BPF tracer spells it (ebpftrace.Unquote): a control byte it writes as one octal
// digit, \1, names the tracked file whose name holds it, so a read of it the key leaves out is named, never classed
// untracked as a path that names no file. A path holding an escape no tracer writes, under a test's run, is a doubt
// naming its line. Mutant: paths read as Settle reads them (strconv's three digits), so the escaped file goes unnamed.
func TestAnAuditReadsAPathAsTheTracerSpellsIt(test *testing.T) {
	test.Parallel()
	keys := fillKeys()
	keys.TrackedFiles["shared/odd\x01name.txt"] = true
	report := audited(test, readText(test, strings.Join(append(slices.Clone(lossRun),
		`201 openat(AT_FDCWD, "/work/adamic/shared/odd\1name.txt", O_RDONLY) = 3`,
		`201 openat(AT_FDCWD, "/work/adamic/shared/odd\9name.txt", O_RDONLY) = 3`,
	), "\n")), keys)
	want := []string{fillModule + "/lib\tshared/odd\x01name.txt\t201 lib.test\tno part of the key holds it"}
	if got := findingLines(report.Findings); !slices.Equal(got, want) {
		test.Errorf("the findings are %q, want %q", got, want)
	}
	if len(report.Doubts) != 1 ||
		!strings.HasPrefix(report.Doubts[0], "line 6, of thread 201, names a path that doesn't read as the tracer") {
		test.Errorf("the doubts are %q, want line 6's path that doesn't read", report.Doubts)
	}
}

