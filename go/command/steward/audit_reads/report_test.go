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
// runs lib's test binary (201, with a thread 202 and a child 203 that runs a shell) and tool's (301), and ends. Besides
// go's own reads of the tree, which are no test's, lib's run reads its testdata and lists it, held; looks up
// a file its key holds by name, held; reads shared/gap.txt, which no part of its key holds, a file its key holds by
// name alone, go.mod, which only its modules part holds, and a file the submodule libraries/sub tracks, which it
// doesn't declare; looks up shared/looked.txt, which its key doesn't hold; reads shared/link.txt, which its key holds,
// landing on shared/target.txt, which it doesn't; readlinks shared/other-link.txt, which it doesn't hold; lists shared,
// a directory its reads part holds as no set; and, in its child after a chdir, reads shared/child.txt. It reads git's
// `HEAD`, go's module cache, /proc, its own binary in /tmp and the shell, which the kernel ran as /usr/bin/dash, writes
// an untracked file and misses another. tool's run reads its own file, a Go source of the toolchain and a file of the
// submodule it declares, and looks up a path the submodule doesn't track.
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
// reads its testdata file and shared/link.txt, its modules go.mod, a reads glob its testdata whole, and it holds two
// files of shared by name; tool's holds its own files and, by a reads line, the submodule libraries/sub.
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
		"shared/link.txt",
		"shared/target.txt",
		"shared/other-link.txt",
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
		Sets:     unit_key.SetMatcher{Globs: []string{"lib/testdata/*"}},
	}
	lib.Declared.Add(matched("reads", "lib/testdata/held.txt", "shared/link.txt"))
	tool := Held{
		Declared: matched("closure", "tool/tool.go", "tool/tool_test.go"),
		Beyond:   matched("modules", "go.mod"),
		Sets:     unit_key.SetMatcher{Gitlinks: []string{"libraries/sub"}},
	}
	tool.Declared.Add(matched("reads", "libraries/sub"))
	return GivenKeys{
		UnitDirectories: map[string]string{"lib": fillModule + "/lib", "tool": fillModule + "/tool"},
		TrackedFiles:    tracked,
		Submodules:      []string{"libraries/sub"},
		Holdings:        map[string]Held{fillModule + "/lib": lib, fillModule + "/tool": tool},
	}
}

// fillLines are the fill's lines, read.
func fillLines(test *testing.T) []string {
	test.Helper()
	content, readError := os.ReadFile(filepath.FromSlash(fillTrace))
	if readError != nil {
		test.Fatal(readError)
	}
	return strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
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

// readLines is a trace of lines, read.
func readLines(test *testing.T, lines []string) Trace {
	test.Helper()
	return readText(test, strings.Join(lines, "\n"))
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

// The fill's audit holds each read to what lib's key holds as it was reached, so it names every path lib's tests
// reached that the key doesn't hold so: a file no part holds, one its child read after a chdir, one held by name alone,
// one held only by the modules part, a file a submodule tracks, a link's target read through a link the key holds, a
// link it readlinks, a lookup of a file the key holds neither by content nor by name, and a listing of a directory its
// reads part holds as no set; each with the process that reached it and why. A listing of its testdata, which a reads
// glob holds, and a lookup of a name it holds are held; go's own reads of the tree are no test's; and every read of
// anything else is counted apart, by place, a path the submodule doesn't track among them. Mutants: the key comparison
// dropped (the gap goes unnamed), children not followed (the child's read is lost), the module cache classed as a tree
// file (it is named), a read held beyond the declared parts counted held (go.mod goes unnamed), a content read of a
// name counted held (shared/named.txt goes unnamed), a file a submodule tracks classed apart, the resolved path left
// unread (the link's target goes unnamed), any lookup held (shared/looked.txt goes unnamed), and any listing held
// (shared goes unnamed).
func TestAnAuditNamesEachTrackedFileATestReadThatItsKeyLeavesOut(test *testing.T) {
	test.Parallel()
	report := audited(test, readLines(test, fillLines(test)), fillKeys())
	lib := fillModule + "/lib\t"
	none := "no part of the key holds it"
	want := []string{
		lib + "go.mod\t201 lib.test\tits modules part holds the entries its build reaches and not the file, so an " +
			"edit elsewhere in it may not move the key",
		lib + "libraries/sub/other.txt\t201 lib.test\t" + none,
		lib + "shared\t201 lib.test\tlisted, and no part of the key holds it as a set, so an entry added to it " +
			"may not move the key",
		lib + "shared/child.txt\t203 sh\t" + none,
		lib + "shared/gap.txt\t201 lib.test\t" + none,
		lib + "shared/looked.txt\t201 lib.test\tlooked up, and no part of the key holds it by content or by name",
		lib + "shared/named.txt\t201 lib.test\theld by name alone, so an edit to it moves nothing",
		lib + "shared/other-link.txt\t201 lib.test\t" + none,
		lib + "shared/target.txt\t201 lib.test\t" + none,
	}
	if got := findingLines(report.Findings); !slices.Equal(got, want) {
		test.Errorf("the findings are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if report.Runs != 2 || report.Held != 6 {
		test.Errorf("the audit read %d runs holding %d reads, want 2 runs holding 6", report.Runs, report.Held)
	}
	wantApart := map[Place]int{
		PlaceUntracked:   1,
		PlaceSubmodule:   1,
		PlaceGit:         1,
		PlaceModuleCache: 1,
		PlaceGo:          1,
		PlaceTemporary:   2,
		PlaceKernel:      1,
		PlaceSystem:      2,
	}
	if !maps.Equal(report.Apart, wantApart) {
		test.Errorf("the reads apart are %v, want %v", report.Apart, wantApart)
	}
	if len(report.Doubts) != 0 {
		test.Errorf("the fill's audit doubts %q, want none", report.Doubts)
	}
}

// A fill whose keys hold every path its tests reach, as they reach it, has no finding and no doubt.
func TestAnAuditOfKeysThatHoldEveryReadNamesNothing(test *testing.T) {
	test.Parallel()
	keys := fillKeys()
	lib := keys.Holdings[fillModule+"/lib"]
	lib.Declared.Add(matched("reads", "go.mod", "libraries/sub", "shared/child.txt", "shared/gap.txt",
		"shared/named.txt", "shared/looked.txt", "shared/target.txt", "shared/other-link.txt"))
	lib.Sets.Globs = append(lib.Sets.Globs, "shared/*")
	keys.Holdings[fillModule+"/lib"] = lib
	report := audited(test, readLines(test, fillLines(test)), keys)
	if len(report.Findings)+len(report.Doubts) != 0 {
		test.Errorf("the audit names %q and doubts %q, want neither", findingLines(report.Findings), report.Doubts)
	}
}

// A module file is held where the key hashes it whole, and only the entries of the modules a build reaches are where it
// doesn't, so a test that reads one of those reads what its key leaves out: the file is a finding as any other is.
// Mutant: a module file held by entries counted as held whole.
func TestAModuleFileIsHeldOnlyWhereTheKeyHashesIt(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		name  string
		whole bool
		kind  FindingKind
		why   string
	}{
		{"by entries", false, FindingFile, "its modules part holds the entries"},
		{"whole", true, FindingModules, "held only beyond the unit's declared parts: its modules part reads go.mod"},
	} {
		keys := fillKeys()
		lib := keys.Holdings[fillModule+"/lib"]
		lib.ModulesWhole = row.whole
		keys.Holdings[fillModule+"/lib"] = lib
		found := false
		for _, finding := range audited(test, readLines(test, fillLines(test)), keys).Findings {
			if finding.File != "go.mod" {
				continue
			}
			found = true
			if finding.Kind != row.kind || !strings.HasPrefix(finding.Why, row.why) {
				test.Errorf("%s: go.mod is a %s finding, %q, want a %s one saying %q", row.name, finding.Kind,
					finding.Why, row.kind, row.why)
			}
		}
		if !found {
			test.Errorf("%s: go.mod is no finding, want one said", row.name)
		}
	}
}

// A unit keyed on the whole tree still declares only what its declared parts hold, so its undeclared content reads
// stay findings, each held beyond them (Adamic Loom's ruling 1 on #v5qe2nm), and its listing of a directory its reads
// part holds as no set stays one; its lookup is held. A unit the key refuses has no key to hold its reads to: its run
// is a doubt, never a finding.
func TestAnAuditHoldsAWholeTreeKeyToItsDeclaredPartsAndDoubtsAUnitWithNoKey(test *testing.T) {
	test.Parallel()
	keys := fillKeys()
	lib := keys.Holdings[fillModule+"/lib"]
	lib.Beyond.Add(unit_key.PathMatcher{Anything: "it keys on its whole tree: lib imports os/exec"})
	keys.Holdings[fillModule+"/lib"] = lib
	report := audited(test, readLines(test, fillLines(test)), keys)
	files := []string{}
	for _, finding := range report.Findings {
		files = append(files, finding.File)
		if finding.File != "shared" &&
			!strings.HasPrefix(finding.Why, "held only beyond the unit's declared parts: it keys on its whole tree") {
			test.Errorf("%s is %q, want it held only beyond the declared parts", finding.File, finding.Why)
		}
	}
	wantFiles := []string{"go.mod", "libraries/sub/other.txt", "shared", "shared/child.txt", "shared/gap.txt",
		"shared/named.txt", "shared/other-link.txt", "shared/target.txt"}
	if !slices.Equal(files, wantFiles) {
		test.Errorf("a key of the whole tree leaves out %q, want %q", files, wantFiles)
	}
	delete(keys.Holdings, fillModule+"/lib")
	report = audited(test, readLines(test, fillLines(test)), keys)
	if len(report.Findings) != 0 || report.Runs != 1 || len(report.Doubts) != 1 ||
		!strings.Contains(report.Doubts[0], fillModule+"/lib has no key") {
		test.Errorf("a unit with no key: findings %q, %d runs, doubts %q", findingLines(report.Findings), report.Runs,
			report.Doubts)
	}
}

// A trace clears only the units it saw run (Adamic Loom's M1 on #dx89306): the fill with tool's run taken out, as a
// cached result or a lost exec line would leave it, audits lib as before and says tool has no run. Mutant: the units
// with no run left unsaid, so the audit reads clean of tool.
func TestAnAuditDoubtsEveryUnitTheTraceHoldsNoRunOf(test *testing.T) {
	test.Parallel()
	lines := slices.DeleteFunc(fillLines(test), func(line string) bool { return strings.HasPrefix(line, "301 ") })
	report := audited(test, readLines(test, lines), fillKeys())
	want := fillModule + "/tool has no test binary's run in the trace, so the trace clears nothing of it"
	if !slices.Equal(report.Doubts, []string{want}) || report.Runs != 1 {
		test.Errorf("with tool's run taken out the audit read %d runs and doubts %q, want 1 run and %q", report.Runs,
			report.Doubts, want)
	}
}

// A trace cut short is never read whole (Adamic Loom's M3 on #dx89306): the fill with its last 20 lines cut never
// shows its command ending, and a call left unfinished by a thread that never ended is a doubt naming its line.
// Mutant: the command's end never asked for, so the cut fill doubts nothing of how it ends.
func TestAnAuditDoubtsATraceCutShort(test *testing.T) {
	test.Parallel()
	lines := fillLines(test)
	cut := audited(test, readLines(test, lines[:len(lines)-20]), fillKeys())
	wantEnd := "the trace never shows thread 100, the command the tracer ran, ending, so it was cut short"
	if !slices.Contains(cut.Doubts, wantEnd) {
		test.Errorf("the fill cut by 20 lines doubts %q, want it to say %q", cut.Doubts, wantEnd)
	}
	held := audited(test, readLines(test, append(slices.Clone(lines),
		`301 openat(AT_FDCWD, "/work/adamic/tool/tool.go", O_RDONLY <unfinished ...>`)), fillKeys())
	want := "line 45 holds a call of thread 301 that the trace never finished, so it was cut short"
	if !slices.Equal(held.Doubts, []string{want}) {
		test.Errorf("the fill with a call left unfinished doubts %q, want %q", held.Doubts, want)
	}
}

// Each way a trace may hide a finding is a doubt said in words: a test binary run where the trace never showed its
// directory, a tracked file a run wrote, a unit with no run, a tracked file read by a thread the trace never placed,
// a line under a test's run that the reader can't read, and a line it can't read that names an exec, whatever thread
// wrote it. A read by an unplaced thread of anything but a tracked file, and another line of no test's, hide none.
func TestAnAuditSaysEveryDoubtTheTraceLeaves(test *testing.T) {
	test.Parallel()
	report := audited(test, readLines(test, []string{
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
		`100 an execve line of go's that no reader knows`,
		`100 +++ exited with 0 +++`,
	}), fillKeys())
	want := []string{
		"process 301 ran the test binary /tmp/b002/tool.test in a directory the trace never showed",
		"process 201 lib.test of " + fillModule + "/lib wrote shared/gap.txt, a tracked file",
		fillModule + "/tool has no test binary's run in the trace",
		"thread 999, which the trace never placed under a parent, read README.md",
		"line 5, of thread 201, isn't one the trace's reader knows",
		"line 12, of thread 100, isn't one the trace's reader knows",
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

// cleanRun is a trace of lib's and tool's test binaries reading only what their keys declare, the lines extra in
// lib's run, ending with the command's end: on its own, it audits clean.
func cleanRun(extra ...string) []string {
	lines := []string{
		`100 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 201`,
		`201 chdir("/work/adamic/lib") = 0`,
		`201 execve("/tmp/b001/lib.test", 0x0, 0x0) = 0`,
		`201 openat(AT_FDCWD, "/work/adamic/lib/testdata/held.txt", O_RDONLY) = 3`,
		`100 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 301`,
		`301 chdir("/work/adamic/tool") = 0`,
		`301 execve("/tmp/b002/tool.test", 0x0, 0x0) = 0`,
	}
	return append(append(lines, extra...), `100 +++ exited with 0 +++`)
}

// A trace that lost anything clears no unit (Adamic Loom's term 1): the tracer's loss line it ends a lost trace with,
// a call of thread 0, and each reason of its lost file are doubts, said first, with the lost file's count of reasons,
// though every read the trace holds is held. Without them the same trace audits clean. Mutant: the losses left out of
// the report's doubts.
func TestAnAuditDoubtsEveryLossTheTracerSays(test *testing.T) {
	test.Parallel()
	clean := audited(test, readLines(test, cleanRun()), fillKeys())
	if len(clean.Findings)+len(clean.Doubts) != 0 || clean.Held != 1 {
		test.Fatalf("the run alone audits %q and doubts %q holding %d, want it clean", findingLines(clean.Findings),
			clean.Doubts, clean.Held)
	}
	lostTrace := readLines(test, append(cleanRun(), `0 openat(AT_FDCWD, "/", O_RDONLY) = 3`))
	reasons, lostError := ReadLost(strings.NewReader(
		"the ring buffer had no room for 12 records\n\n3 descriptors would not walk to a path in the kernel\n",
	))
	if lostError != nil {
		test.Fatal(lostError)
	}
	lostTrace.Losses = append(lostTrace.Losses, reasons...)
	report := audited(test, lostTrace, fillKeys())
	want := []string{
		"line 9 is the tracer's loss line, a call of thread 0, so the trace lost records",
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
	report := audited(test, readLines(test, cleanRun(
		`201 openat(AT_FDCWD, "/work/adamic/shared/odd\1name.txt", O_RDONLY) = 3`,
		`201 openat(AT_FDCWD, "/work/adamic/shared/odd\9name.txt", O_RDONLY) = 3`,
	)), keys)
	want := []string{fillModule + "/lib\tshared/odd\x01name.txt\t201 lib.test\tno part of the key holds it"}
	if got := findingLines(report.Findings); !slices.Equal(got, want) {
		test.Errorf("the findings are %q, want %q", got, want)
	}
	if len(report.Doubts) != 1 ||
		!strings.HasPrefix(report.Doubts[0], "line 9, of thread 201, names a path that doesn't read as the tracer") {
		test.Errorf("the doubts are %q, want line 9's path that doesn't read", report.Doubts)
	}
}

// A listing of a package's folder is held by the key's folders part, which values each name directly in it, and never
// by the files the key holds beneath it (Adamic Loom's delta read on #dx89306, seq 313872): a package directory beneath
// it owns its own files, so a package added there gives the listing an entry that only the folder's names say. lib
// lists its folder, which holds the package lib/inner, and lib/inner: under a key whose folders part holds lib,
// lib/inner alone is a finding, and under one with no folders both are. Mutants: a listing held by a file the key holds
// beneath it, so lib's goes unnamed under the second, and the folders part unread, so lib's is named under the first.
func TestAnAuditHoldsAListingOfAPackagesFolderByTheFoldersPartAlone(test *testing.T) {
	test.Parallel()
	named := func(directory string) string {
		return fillModule + "/lib\t" + directory + "\t201 lib.test\tlisted, and no part of the key holds it as a " +
			"set, so an entry added to it may not move the key"
	}
	for _, row := range []struct {
		folders []string
		want    []string
	}{
		{[]string{"lib"}, []string{named("lib/inner")}},
		{nil, []string{named("lib"), named("lib/inner")}},
	} {
		keys := fillKeys()
		keys.TrackedFiles["lib/inner/inner.go"] = true
		held := keys.Holdings[fillModule+"/lib"]
		held.Sets.Folders = row.folders
		keys.Holdings[fillModule+"/lib"] = held
		report := audited(test, readLines(test, cleanRun(
			`201 openat(AT_FDCWD, "/work/adamic/lib", O_RDONLY|O_DIRECTORY|O_CLOEXEC) = 5</work/adamic/lib>`,
			`201 openat(AT_FDCWD, "/work/adamic/lib/inner", O_RDONLY|O_DIRECTORY|O_CLOEXEC) = `+
				`6</work/adamic/lib/inner>`,
		)), keys)
		if got := findingLines(report.Findings); !slices.Equal(got, row.want) || len(report.Doubts) != 0 {
			test.Errorf("with the folders %q the findings are %q and the doubts %q, want %q and none", row.folders, got,
				report.Doubts, row.want)
		}
	}
}

// The tree tracks nothing inside a submodule, so no glob values a name there, and a listing inside one is held by the
// submodule's commit alone. lib's key holds every name of the tree and tool's holds the submodule: each lists it, and
// lib's listing is a finding. Mutant: a directory inside a submodule held by a glob, so lib's goes unnamed.
func TestAnAuditHoldsAListingInsideASubmoduleByItsCommitAlone(test *testing.T) {
	test.Parallel()
	keys := fillKeys()
	for directory, sets := range map[string]unit_key.SetMatcher{
		"lib":  {Globs: []string{"*"}, Submodules: []string{"libraries/sub"}},
		"tool": {Gitlinks: []string{"libraries/sub"}, Submodules: []string{"libraries/sub"}},
	} {
		held := keys.Holdings[fillModule+"/"+directory]
		held.Sets = sets
		keys.Holdings[fillModule+"/"+directory] = held
	}
	line := `201 openat(AT_FDCWD, "/work/adamic/libraries/sub", O_RDONLY|O_DIRECTORY|O_CLOEXEC) = ` +
		`5</work/adamic/libraries/sub>`
	report := audited(test, readLines(test, cleanRun(line)), keys)
	want := []string{
		fillModule + "/lib\tlibraries/sub\t201 lib.test\tlisted, and no part of the key holds it as a set, so " +
			"an entry added to it may not move the key",
	}
	if got := findingLines(report.Findings); !slices.Equal(got, want) || len(report.Doubts) != 0 {
		test.Errorf("the findings are %q and the doubts %q, want %q and none", got, report.Doubts, want)
	}
	if listed, rule := keys.Holdings[fillModule+"/tool"].Sets.Holds("libraries/sub"); !listed {
		test.Errorf("tool's listing of the submodule is held %t (%s), want held by its commit", listed, rule)
	}
}

// A lookup of a directory whose only content is a package of its own is held by nothing (Adamic Loom's delta read on
// #dx89306, seq 313907): taking the package out takes the directory out, and lib's key, which holds no file of it,
// doesn't move. lib looks up lib/inner, whose only file is lib/inner/inner.go, and it's a finding; a lookup of its
// testdata, which its key holds a file beneath, is held. Mutant: every lookup of a tree directory held, so lib/inner
// goes unnamed.
func TestAnAuditHoldsNoLookupOfADirectoryWhoseOnlyContentIsANestedPackage(test *testing.T) {
	test.Parallel()
	keys := fillKeys()
	keys.TrackedFiles["lib/inner/inner.go"] = true
	report := audited(test, readLines(test, cleanRun(
		`201 newfstatat(AT_FDCWD, "/work/adamic/lib/inner", 0x7ffd, 0) = 0`,
		`201 newfstatat(AT_FDCWD, "/work/adamic/lib/testdata", 0x7ffd, 0) = 0`,
	)), keys)
	want := []string{fillModule + "/lib\tlib/inner\t201 lib.test\tlooked up, and no part of the key holds it by " +
		"content or by name"}
	if got := findingLines(report.Findings); !slices.Equal(got, want) || len(report.Doubts) != 0 || report.Held != 2 {
		test.Errorf("the findings are %q, the doubts %q and %d held, want %q, none and 2", got, report.Doubts,
			report.Held, want)
	}
}

// A symlink's first argument is what the link says, a path the call never touches: lib makes a link in its scratch to
// shared/gap.txt, which writes nothing in the tree, so its read of that file is judged and named. The link itself is
// written, so one made in the tree at a tracked path is a doubt. Mutant: the target read as the path a symlink names,
// so shared/gap.txt is doubted as written and its read goes unnamed.
func TestAnAuditTakesASymlinksTargetForNoWrite(test *testing.T) {
	test.Parallel()
	report := audited(test, readLines(test, cleanRun(
		`201 symlinkat("/work/adamic/shared/gap.txt", AT_FDCWD</work/adamic/lib>, "/tmp/scratch/link") = 0`,
		`201 openat(AT_FDCWD, "/work/adamic/shared/gap.txt", O_RDONLY) = 3`,
		`201 symlink("/tmp/scratch/elsewhere", "/work/adamic/shared/link.txt") = 0`,
	)), fillKeys())
	want := []string{fillModule + "/lib\tshared/gap.txt\t201 lib.test\tno part of the key holds it"}
	if got := findingLines(report.Findings); !slices.Equal(got, want) {
		test.Errorf("the findings are %q, want %q", got, want)
	}
	if len(report.Doubts) != 1 || !strings.Contains(report.Doubts[0], "wrote shared/link.txt, a tracked file") {
		test.Errorf("the doubts are %q, want the link made at shared/link.txt alone", report.Doubts)
	}
}

// A rename writes its second path: lib writes a file in its scratch and renames it over shared/declared.txt, a tracked
// file, which is a doubt. Mutant: a call's second path left unread, so the tracked file is replaced unsaid.
func TestAnAuditDoubtsATrackedFileARenameReplaces(test *testing.T) {
	test.Parallel()
	report := audited(test, readLines(test, cleanRun(
		`201 openat(AT_FDCWD, "/tmp/scratch/new", O_WRONLY|O_CREAT|O_TRUNC, 0666) = 3`,
		`201 renameat(AT_FDCWD, "/tmp/scratch/new", AT_FDCWD, "/work/adamic/shared/declared.txt") = 0`,
	)), fillKeys())
	if len(report.Findings) != 0 || len(report.Doubts) != 1 ||
		!strings.Contains(report.Doubts[0], "wrote shared/declared.txt, a tracked file") {
		test.Errorf("the audit names %q and doubts %q, want shared/declared.txt doubted as written",
			findingLines(report.Findings), report.Doubts)
	}
}

// What a run read of a tracked file before it wrote it is the tree's, and is judged as any read is: lib looks up
// shared/looked.txt, reads shared/gap.txt, writes both and reads both again. Each is a doubt and a finding by its read
// before the write, the lookup as a lookup, though a content read followed it. Mutant: a written file's reads all left
// unjudged, so neither is named.
func TestAnAuditJudgesAFilesReadsUpToItsRunsWrite(test *testing.T) {
	test.Parallel()
	report := audited(test, readLines(test, cleanRun(
		`201 newfstatat(AT_FDCWD, "/work/adamic/shared/looked.txt", 0x7ffd, 0) = 0`,
		`201 openat(AT_FDCWD, "/work/adamic/shared/gap.txt", O_RDONLY) = 3`,
		`201 openat(AT_FDCWD, "/work/adamic/shared/looked.txt", O_WRONLY|O_TRUNC) = 3`,
		`201 openat(AT_FDCWD, "/work/adamic/shared/gap.txt", O_WRONLY|O_TRUNC) = 3`,
		`201 openat(AT_FDCWD, "/work/adamic/shared/looked.txt", O_RDONLY) = 3`,
		`201 openat(AT_FDCWD, "/work/adamic/shared/gap.txt", O_RDONLY) = 3`,
	)), fillKeys())
	want := []string{
		fillModule + "/lib\tshared/gap.txt\t201 lib.test\tno part of the key holds it",
		fillModule + "/lib\tshared/looked.txt\t201 lib.test\tlooked up, and no part of the key holds it by content " +
			"or by name",
	}
	if got := findingLines(report.Findings); !slices.Equal(got, want) || len(report.Doubts) != 2 {
		test.Errorf("the findings are %q and the doubts %q, want %q and both files doubted as written", got,
			report.Doubts, want)
	}
}

// A directory only opened reads none of its names, so it's looked up and never listed: lib walks through shared to a
// file its key holds, as a program that opens each folder of a path does (wasmtime), and lists its own testdata, and
// neither is a finding. Its own folder, opened and then listed, is one. A trace that holds no getdents can't tell the
// two apart, and there every directory opened is judged as listed, as go's test logs need. Mutant: every directory
// opened judged as listed, so shared is named. Mutant: every trace read as one that says its listings, so a trace that
// holds none names nothing.
func TestAnAuditTakesADirectoryOnlyOpenedForNoListing(test *testing.T) {
	test.Parallel()
	keys := fillKeys()
	keys.TrackedFiles["lib/inner/inner.go"] = true
	walk := []string{
		`201 openat(AT_FDCWD, "/work/adamic/shared", O_RDONLY|O_DIRECTORY|O_CLOEXEC) = 5</work/adamic/shared>`,
		`201 openat(5</work/adamic/shared>, "link.txt", O_RDONLY|O_CLOEXEC) = 6</work/adamic/shared/link.txt>`,
		`201 openat(AT_FDCWD, "/work/adamic/shared", O_RDONLY|O_CLOEXEC) = 7</work/adamic/shared>`,
	}
	listed := "\t201 lib.test\tlisted, and no part of the key holds it as a set, so an entry added to it may not " +
		"move the key"
	for _, row := range []struct {
		name  string
		lines []string
		want  []string
	}{
		{"with its listings heard", append(slices.Clone(walk),
			`201 getdents64(8</work/adamic/lib/testdata>, 0x7ff0 /* 3 entries */, 32768) = 80`), []string{}},
		{"one of them its own folder's", append(slices.Clone(walk),
			`201 openat(AT_FDCWD, "/work/adamic/lib", O_RDONLY|O_DIRECTORY|O_CLOEXEC) = 8</work/adamic/lib>`,
			`201 getdents64(8</work/adamic/lib>, 0x7ff0 /* 5 entries */, 32768) = 120`),
			[]string{fillModule + "/lib\tlib" + listed}},
		{"with none heard", walk, []string{fillModule + "/lib\tshared" + listed}},
	} {
		report := audited(test, readLines(test, cleanRun(row.lines...)), keys)
		if got := findingLines(report.Findings); !slices.Equal(got, row.want) || len(report.Doubts) != 0 {
			test.Errorf("%s: the findings are %q and the doubts %q, want %q and none", row.name, got, report.Doubts,
				row.want)
		}
	}
}

// A listing whose directory the trace doesn't name is a doubt, since the directory's open says no listing.
// Mutant: such a listing passed over, so the audit reads clean of it.
func TestAnAuditDoubtsAListingOfADirectoryTheTraceDoesntName(test *testing.T) {
	test.Parallel()
	report := audited(test, readLines(test, cleanRun(
		`201 openat(AT_FDCWD, "/work/adamic/shared", O_RDONLY|O_DIRECTORY|O_CLOEXEC) = 5`,
		`201 getdents64(5, 0x7ff0 /* 8 entries */, 32768) = 240`,
	)), fillKeys())
	want := []string{"line 9, of thread 201, lists a directory the trace doesn't name, and may hide a listing"}
	if len(report.Findings) != 0 || !slices.Equal(report.Doubts, want) {
		test.Errorf("the audit names %q and doubts %q, want %q doubted alone", findingLines(report.Findings),
			report.Doubts, want)
	}
}

// A hard link's first path is shared, never written: lib links shared/gap.txt into its scratch and reads it there by
// its new name, which reads the tracked file, so shared/gap.txt is a finding and no doubt. A file its key holds, linked
// out, is held. Mutant: a hard link's first path taken for one it writes, so shared/gap.txt is doubted as written and
// the read of it goes unnamed.
func TestAnAuditTakesAHardLinksFirstPathForARead(test *testing.T) {
	test.Parallel()
	report := audited(test, readLines(test, cleanRun(
		`201 linkat(AT_FDCWD, "/work/adamic/shared/gap.txt", AT_FDCWD, "/tmp/scratch/gap", 0) = 0`,
		`201 openat(AT_FDCWD, "/tmp/scratch/gap", O_RDONLY) = 3</tmp/scratch/gap>`,
		`201 link("/work/adamic/shared/link.txt", "/tmp/scratch/held") = 0`,
	)), fillKeys())
	want := []string{fillModule + "/lib\tshared/gap.txt\t201 lib.test\tno part of the key holds it"}
	if got := findingLines(report.Findings); !slices.Equal(got, want) || len(report.Doubts) != 0 {
		test.Errorf("the findings are %q and the doubts %q, want %q and none", got, report.Doubts, want)
	}
	if report.Held != 2 {
		test.Errorf("the audit holds %d reads, want lib's testdata and the link its key holds", report.Held)
	}
}

// A write by a hard link's new name writes the tracked file, so it is a doubt: opened to write, opened to read and
// write, or cut short, and by the name a rename of the link, or of the folder it's in, gave it. A name the run took
// away, or replaced, is another file's from then on, and a write there is none of the tracked file's. Mutant: a write
// by a second name passed over, so the tracked file changes unsaid.
func TestAnAuditDoubtsATrackedFileWrittenThroughAHardLink(test *testing.T) {
	test.Parallel()
	const written = `201 openat(AT_FDCWD, "/tmp/scratch/held", O_WRONLY|O_TRUNC) = 3</tmp/scratch/held>`
	for _, row := range []struct {
		name    string
		lines   []string
		doubted bool
	}{
		{"opened to write", []string{written}, true},
		{"opened to read and write", []string{`201 openat(AT_FDCWD, "/tmp/scratch/held", O_RDWR) = 3`}, true},
		{"cut short", []string{`201 truncate("/tmp/scratch/held", 0) = 0`}, true},
		{"linked again", []string{
			`201 link("/tmp/scratch/held", "/tmp/scratch/again") = 0`,
			`201 openat(AT_FDCWD, "/tmp/scratch/again", O_WRONLY) = 3`,
		}, true},
		{"its folder renamed", []string{
			`201 rename("/tmp/scratch", "/tmp/moved") = 0`,
			`201 openat(AT_FDCWD, "/tmp/moved/held", O_WRONLY) = 3`,
		}, true},
		{"only read", []string{`201 openat(AT_FDCWD, "/tmp/scratch/held", O_RDONLY) = 3`}, false},
		{"taken away and made anew", []string{`201 unlink("/tmp/scratch/held") = 0`, written}, false},
		{"replaced by a rename", []string{`201 rename("/tmp/scratch/new", "/tmp/scratch/held") = 0`, written}, false},
	} {
		lines := append([]string{`201 link("/work/adamic/shared/link.txt", "/tmp/scratch/held") = 0`}, row.lines...)
		report := audited(test, readLines(test, cleanRun(lines...)), fillKeys())
		doubted := len(report.Doubts) == 1 &&
			strings.Contains(report.Doubts[0], "wrote shared/link.txt, a tracked file")
		if doubted != row.doubted || !row.doubted && len(report.Doubts) != 0 || len(report.Findings) != 0 {
			test.Errorf("%s: the audit names %q and doubts %q, want shared/link.txt doubted %t and nothing else",
				row.name, findingLines(report.Findings), report.Doubts, row.doubted)
		}
	}
}

// A tracked file opened to read and to write is both: a read held to the key and a doubt, whether the open would make
// the file or not, and a write alone when it cuts the file short. The recording hears the open and never the write, so
// a test that opens a file so and never writes it is doubted as well. Mutant: such an open taken for a read alone, so
// a file it changes is said unchanged.
func TestAnAuditDoubtsATrackedFileOpenedToReadAndWrite(test *testing.T) {
	test.Parallel()
	const gap = fillModule + "/lib\tshared/gap.txt\t201 lib.test\tno part of the key holds it"
	for _, row := range []struct {
		flags string
		want  []string
	}{
		{"O_RDWR|O_CLOEXEC", []string{gap}},
		{"O_RDWR|O_CREAT, 0644", []string{gap}},
		{"O_RDWR|O_TRUNC", []string{}},
	} {
		report := audited(test, readLines(test, cleanRun(
			`201 openat(AT_FDCWD, "/work/adamic/shared/gap.txt", `+row.flags+`) = 3</work/adamic/shared/gap.txt>`,
			`201 openat(AT_FDCWD, "/work/adamic/shared/gap.txt", O_RDONLY) = 4</work/adamic/shared/gap.txt>`,
		)), fillKeys())
		if got := findingLines(report.Findings); !slices.Equal(got, row.want) || len(report.Doubts) != 1 ||
			!strings.Contains(report.Doubts[0], "wrote shared/gap.txt, a tracked file") {
			test.Errorf("%s: the findings are %q and the doubts %q, want %q and the file doubted as written", row.flags,
				got, report.Doubts, row.want)
		}
	}
}
