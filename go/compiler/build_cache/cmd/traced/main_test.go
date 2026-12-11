package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// strace's own lines are kept from the stderr it shares with the command, however the writes split them, and the
// command's status replaces strace's only when every one of them is PTRACE_LISTEN failing on a tracee already gone
// (home-7's dry run, Oct 11). Mutants: any complaint accepted; no complaint accepted as one.
func TestOnlyAFailedListenLetsTheCommandsStatusStand(test *testing.T) {
	test.Parallel()
	listen := "strace: ptrace(PTRACE_LISTEN,pid:572077,sig:0): Input/output error\n"
	for _, each := range []struct {
		name   string
		writes []string
		only   bool
	}{
		{
			"one failed listen among the command's output",
			[]string{"ok  \tgithub.com/x\t1.0s\n", listen[:20], listen[20:], "--- PASS\n"},
			true,
		},
		{"two failed listens", []string{listen, listen}, true},
		{"nothing from strace", []string{"ok  \tgithub.com/x\t1.0s\n"}, false},
		{"another complaint", []string{listen, "strace: Process 12 detached\n"}, false},
		{"a listen failing otherwise", []string{"strace: ptrace(PTRACE_LISTEN,pid:5,sig:0): No such process\n"}, false},
	} {
		complaints := &straceComplaints{}
		for _, write := range each.writes {
			if _, writeError := complaints.Write([]byte(write)); writeError != nil {
				test.Fatal(writeError)
			}
		}
		if got := complaints.onlyListen(); got != each.only {
			test.Errorf("%s: onlyListen %v (lines %q)", each.name, got, complaints.lines)
		}
	}
}

// A run starts from the state ADAMIC_TRACE_TREE_STATE's file holds rather than taking its own, refuses a file that is
// missing or empty, and takes its own when the variable is unset; the variable never reaches the command (#2q48btg).
// Mutants: the file's state ignored for one taken; an empty file read as a state; the variable left set.
// Not parallel: test.Setenv(ADAMIC_TRACE_TREE_STATE), which is process-wide.
func TestARunStartsFromTheWavesTreeState(test *testing.T) {
	taken := 0
	take := func() (string, error) {
		taken++
		return "taken now\n", nil
	}
	directory := test.TempDir()
	wave, empty := filepath.Join(directory, "wave"), filepath.Join(directory, "empty")
	if writeError := os.WriteFile(wave, []byte("HEAD abc\nrepository /cohere\n"), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if writeError := os.WriteFile(empty, nil, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	for _, each := range []struct {
		name, path, state string
		fails             bool
		taken             int
	}{
		{"the wave's state", wave, "HEAD abc\nrepository /cohere\n", false, 0},
		{"no variable", "", "taken now\n", false, 1},
		{"an empty file", empty, "", true, 0},
		{"a missing file", filepath.Join(directory, "gone"), "", true, 0},
	} {
		taken = 0
		test.Setenv("ADAMIC_TRACE_TREE_STATE", each.path)
		state, treeStateBeforeError := treeStateBefore(take)
		if (treeStateBeforeError != nil) != each.fails || state != each.state || taken != each.taken {
			test.Errorf("%s: state %q, err %v, taken %d times", each.name, state, treeStateBeforeError, taken)
		}
		if _, set := os.LookupEnv("ADAMIC_TRACE_TREE_STATE"); set {
			test.Errorf("%s: ADAMIC_TRACE_TREE_STATE is still set for the command", each.name)
		}
	}
}

// The report's file is read once, made absolute, and taken out of the environment the command inherits, so the command
// can't find the report traced writes its verdict to (a neverStarted line beside exit 4 is traced's alone).
// Mutants: the variable left set; the path left relative.
// Not parallel: test.Setenv(ADAMIC_TRACE_REPORT), which is process-wide.
func TestTheReportsFileNeverReachesTheCommand(test *testing.T) {
	test.Setenv("ADAMIC_TRACE_REPORT", "logs/product-1.trace.jsonl")
	report, traceReportError := traceReport()
	if traceReportError != nil {
		test.Fatal(traceReportError)
	}
	if !filepath.IsAbs(report) || !strings.HasSuffix(report, filepath.Join("logs", "product-1.trace.jsonl")) {
		test.Errorf("the report's file read as %q", report)
	}
	if _, set := os.LookupEnv("ADAMIC_TRACE_REPORT"); set {
		test.Error("ADAMIC_TRACE_REPORT is still set for the command")
	}
}

// traced exits 4 for a source never started only once the report holds the neverStarted line with the refusal's
// words; with no report, or one it can't write, it is 2, traced's own.
// Mutant: the write error ignored: "a report it can't write" goes red.
func TestNeverStartedIsFourOnlyOnceTheReportSaysSo(test *testing.T) {
	test.Parallel()
	refusal := errors.New("the tree's state before the run: not closed")
	directory := test.TempDir()
	for _, each := range []struct {
		name, report string
		status       int
		line         string
	}{
		{"a report it writes", filepath.Join(directory, "report.jsonl"), 4,
			`{"outcome":"neverStarted","reason":"traced: the tree's state before the run: not closed"}` + "\n"},
		{"no report", "", 2, ""},
		{"a report it can't write", filepath.Join(directory, "missing", "report.jsonl"), 2, ""},
	} {
		if status := neverStarted(each.report, refusal); status != each.status {
			test.Errorf("%s: status %d, want %d", each.name, status, each.status)
		}
		if each.line != "" {
			if content, readError := os.ReadFile(each.report); readError != nil || string(content) != each.line {
				test.Errorf("%s: the report holds %q (%v), want %q", each.name, content, readError, each.line)
			}
		}
	}
}

// A run strace complained and failed under before the trace held the command's exit is lost to the tracer (#j4hwdks),
// never a settled-nothing fill; a run whose command exited, one strace passed, and one strace failed silently (the
// command killed) aren't. Mutants: the command's exit ignored; strace's status ignored; a failure with no complaint
// read as lost.
func TestARunStraceFailedUnderIsLostToTheTracer(test *testing.T) {
	test.Parallel()
	listen := &straceComplaints{lines: []string{"strace: ptrace(PTRACE_LISTEN,pid:3683302,sig:0): Input/output error"}}
	for _, each := range []struct {
		name       string
		exited     bool
		status     int
		complaints *straceComplaints
		lost       bool
	}{
		{"strace failed before the command exited", false, 1, listen, true},
		{"the command exited in the trace", true, 1, listen, false},
		{"strace exited 0", false, 0, listen, false},
		{"strace failed with nothing to say", false, 137, &straceComplaints{}, false},
	} {
		why := tracerLost(each.exited, each.status, each.complaints)
		if (why != "") != each.lost || each.lost && !strings.Contains(why, "PTRACE_LISTEN") {
			test.Errorf("%s: lost %q", each.name, why)
		}
	}
}

// traced -machinery prints, of the paths it reads, exactly those build_cache.IsMachinery names, in order. Mutants:
// every path printed; none.
func TestMachineryPrintsOnlyTheMachinerysPaths(test *testing.T) {
	test.Parallel()
	var out strings.Builder
	paths := "go.mod\ngo/compiler/build_cache/settle.go\ngo/compiler/build_cache/make_go.go\ngo/compiler/build_cache/cmd/traced/main.go\nstage1/x.go\n"
	if printMachineryError := printMachinery(strings.NewReader(paths), &out); printMachineryError != nil {
		test.Fatal(printMachineryError)
	}
	if want := "go/compiler/build_cache/settle.go\ngo/compiler/build_cache/cmd/traced/main.go\n"; out.String() != want {
		test.Fatalf("printed %q, want %q", out.String(), want)
	}
}
