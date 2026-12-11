// traced runs a command whose tests build products, under strace, and keys each product by what its build read
// (#vt46geg): only Workshop builds products, and only a traced build is placed under its key.
//
//	go run ./go/compiler/build_cache/cmd/traced -- go test -count=1 -run '^TestProduct_' ./go/tests/oracle/...
//
// Run it inside the adamic tree, with the environment the command builds in (ADAMIC_BUILD_CACHE_DIR,
// ADAMIC_BUILD_OUTPUT_DIR, `GOFLAGS`). Workshop's tree builder sets ADAMIC_BUILD_STORE=traced, which refuses any
// product built outside a trace; what settles stays in the cache, which Loom ships, read sets and all, and nothing is
// written to the store. With ADAMIC_BUILD_OUTPUT_DIR set, the run reads the cache and writes everything there instead,
// the trace too, for Loom to copy into the cache. The command runs under strace -f with ADAMIC_BUILD_TRACE naming a
// trace directory under the build cache (or the output directory), so every process that builds a product marks it in
// the trace and journals it; the trace streams through a pipe into build_cache.Settle, never to disk.
// `GOENV` is off unless set, so go never reads a configuration file in the home directory, which no key can name.
//
// The tree is taken as git sees it (`HEAD`, status, each submodule) before the run and after: a read set is valued when
// the run ends, so a run whose tree changed meanwhile refuses every product, as does one that wrote into the tree.
// traced -tree-state <file> takes it and writes it to the file, nothing more; a run with ADAMIC_TRACE_TREE_STATE naming
// that file starts from it rather than taking its own (Loom's build-tree, once for each wave of product tests that
// start together, so a wave's start never forks git in the hundreds, #2q48btg).
//
// traced -machinery reads paths on stdin, one a line, slash-separated from the tree's root, and prints those that are
// the build machinery (build_cache.IsMachinery), nothing more, on any system: Loom seeds a tree from another only when
// the diff between them names none (#kjgmzt8), asking this tree's traced and main's, so the machinery is defined once,
// here, and grows with the split's exclusions. A traced without the flag exits 2, and Loom then seeds strictly.
//
// It prints one line per settled product (its key, how many reads, and how far its declared Files drift from them) and
// one per refused product, naming what it read that no key can name; refused products are Loom's to fix and are never
// placed. It exits with the command's status, or 3 when the command passed and a product was refused. Linux only:
// strace 6 with --seccomp-bpf and --decode-fds=path.
//
// 4: the source is unpacked and not proven closed to this process (build_cache.ErrorSourceNotClosed), so it can't be
// run traced; Loom reads it as a void, sourceUnrunnable, never retried. Exit 4 means that only together with the
// report's one line saying the command never started (outcome neverStarted, the refusal's words its reason), since the
// command can exit 4 itself. traced writes that line before starting anything, from -tree-state or from a run's tree
// state before its command, and exits 4 only once it is written: with no report, or one it can't write, it exits 2. The
// command is never told where the report is (ADAMIC_TRACE_REPORT is unset before it starts), and a run that started its
// command writes the report whole after the command and every process it started has ended, over anything written to it
// meanwhile, and exits 2 when it can't, so a command never leaves that line beside traced's exit 4.
//
// With ADAMIC_TRACE_REPORT naming a file, it also writes there one JSON line per product (build_cache.Report: name,
// nameKey, key and reads when settled, reason when refused), for Loom's tree builder. A run that can't be keyed at all
// writes one line more, outcome lost, first; one that can't trace or settle (exit 2) writes only that line; one strace
// failed under before the command exited (exit 2) writes it first, then whatever settled before. The file is emptied
// before the command runs, so a report left by an earlier run never reads as this one's. Every line names the run
// (trace, the base name of its trace directory, which the sets it recorded carry too), and a retry of a refused run
// names that id in ADAMIC_TRACE_RETIRE: traced then gives up every read set that run recorded, together, before
// starting the command, unless a reader outside it would lose a value it recorded (build_cache.RetireTraces).
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/build_cache/location"
)

// The calls strace reports: every call that names a path (open, stat, access, readlink, exec, chdir, ...), directory
// listings, fchdir and forks, failed calls too (a missing file the build looked for is a read). Filtered in the
// kernel (--seccomp-bpf), so untraced calls cost nothing; --decode-fds=path prints descriptors as their paths. Every
// call Settle parses is here (TestSettleParsesOnlyAskedCalls): once strace is gone this list is what Loom's BPF tracer
// records, so a call Settle reads and nobody asks for is a read no trace holds (getdents, #9tr6c6j).
var straceArguments = []string{"-f", "--seccomp-bpf", "--decode-fds=path", "-q", "-e", "signal=none", "-e",
	"trace=%file,getdents,getdents64,fchdir,clone,clone3,fork,vfork"}

func main() {
	flag.Usage = func() {
		complain(
			"usage: traced -- <command> [arguments...]\n       traced -tree-state <file>\n       traced -machinery < paths",
		)
		flag.PrintDefaults()
	}
	treeState := flag.String(
		"tree-state",
		"",
		"write the tree's state to this file and exit, for every run of a wave to start from (ADAMIC_TRACE_TREE_STATE)",
	)
	machinery := flag.Bool(
		"machinery",
		false,
		"read paths on stdin, one a line, and print those that are the build machinery (build_cache.IsMachinery), for Loom's seed rule",
	)
	flag.Parse()
	if *machinery {
		if flag.NArg() != 0 || *treeState != "" {
			flag.Usage()
			os.Exit(2)
		}
		if printMachineryError := printMachinery(os.Stdin, os.Stdout); printMachineryError != nil {
			complain("traced:", printMachineryError)
			os.Exit(2)
		}
		return
	}
	if *treeState != "" && flag.NArg() == 0 {
		if writeTreeStateError := writeTreeState(*treeState); writeTreeStateError != nil {
			complain("traced:", writeTreeStateError)
			if errors.Is(writeTreeStateError, build_cache.ErrorSourceNotClosed) {
				report, traceReportError := traceReport()
				if traceReportError != nil {
					complain("traced:", traceReportError)
					os.Exit(2)
				}
				exitNeverStarted(report, writeTreeStateError)
			}
			os.Exit(2)
		}
		return
	}
	if flag.NArg() == 0 || *treeState != "" {
		flag.Usage()
		os.Exit(2)
	}
	report, traceReportError := traceReport()
	if traceReportError != nil {
		complain("traced:", traceReportError)
		os.Exit(2)
	}
	if report != "" {
		if writeError := os.WriteFile(report, nil, 0o644); writeError != nil {
			complain("traced: ADAMIC_TRACE_REPORT:", writeError)
			os.Exit(2)
		}
	}
	status, runError := run(flag.Args(), report)
	if runError != nil {
		complain("traced:", runError)
		// Only the tree's state before the run is TreeState's own error (Settle words the state after it as a lost
		// line), so a refusal here is one from before strace started anything.
		if errors.Is(runError, build_cache.ErrorSourceNotClosed) {
			exitNeverStarted(report, runError)
		}
		if report != "" {
			if writeReportError := build_cache.WriteReport(
				report,
				[]build_cache.Report{{Outcome: build_cache.ReportLost, Reason: "traced: " + runError.Error()}},
			); writeReportError != nil {
				complain("traced: ADAMIC_TRACE_REPORT:", writeReportError)
			}
		}
		os.Exit(2)
	}
	os.Exit(status)
}

// complain writes one line to standard error, where traced says what went wrong and why its status is what it is.
func complain(words ...any) {
	// Ignored: standard error is the one place traced can say this, so a write there that fails leaves nowhere else to
	// say it, and the exit status and the report still carry the verdict.
	fmt.Fprintln(os.Stderr, words...)
}

// printMachinery writes each line of paths that names the build machinery, in order, to out.
func printMachinery(paths io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(paths)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	writer := bufio.NewWriter(out)
	for scanner.Scan() {
		if build_cache.IsMachinery(scanner.Text()) {
			fmt.Fprintln(writer, scanner.Text())
		}
	}
	if scanError := scanner.Err(); scanError != nil {
		return scanError
	}
	return writer.Flush()
}

func run(command []string, report string) (int, error) {
	if runtime.GOOS != "linux" {
		return 0, errors.New(
			"tracing is strace's, on Linux (Workshop); here a product builds only with ADAMIC_BUILD_STORE=off, for this machine alone",
		)
	}
	probe := exec.Command("strace", append(append([]string{}, straceArguments...), "-o", "/dev/null", "true")...)
	if output, combinedOutputError := probe.CombinedOutput(); combinedOutputError != nil {
		return 0, fmt.Errorf(
			"this strace can't trace as Settle needs (strace 6 with --seccomp-bpf and --decode-fds=path): %w\n%s",
			combinedOutputError,
			output,
		)
	}
	// The trace, its journal and what settled are written where the run writes its products (location.Output): the
	// build cache, or the output directory of a run that only reads the cache, which Loom copies into it afterwards.
	cache, outputError := location.Output()
	if outputError != nil {
		return 0, outputError
	}
	if createDirectoryError := os.MkdirAll(filepath.Join(cache, "traces"), 0o755); createDirectoryError != nil {
		return 0, createDirectoryError
	}
	directory, temporaryDirectoryError := os.MkdirTemp(
		filepath.Join(cache, "traces"),
		time.Now().UTC().Format("20060102T150405Z")+"-",
	)
	if temporaryDirectoryError != nil {
		return 0, temporaryDirectoryError
	}
	pipe := filepath.Join(directory, "trace.fifo")
	if mkfifoError := syscall.Mkfifo(pipe, 0o600); mkfifoError != nil {
		return 0, mkfifoError
	}
	before, treeStateBeforeError := treeStateBefore(build_cache.TreeState)
	if treeStateBeforeError != nil {
		return 0, fmt.Errorf("the tree's state before the run: %w", treeStateBeforeError)
	}
	// Settle sees the environment the command runs in: the same cache, the same store, the same trace.
	if setTraceError := os.Setenv("ADAMIC_BUILD_TRACE", directory); setTraceError != nil {
		return 0, fmt.Errorf("naming the trace in ADAMIC_BUILD_TRACE: %w", setTraceError)
	}
	if os.Getenv("GOENV") == "" {
		if setGoEnvironmentError := os.Setenv("GOENV", "off"); setGoEnvironmentError != nil {
			return 0, fmt.Errorf("turning GOENV off: %w", setGoEnvironmentError)
		}
	}
	// A retry gives up the sets of the run it follows, which was refused, before it starts, so it builds the products
	// that run left again and records its own sets of them (build_cache.RetireTraces). Only the trace ids it names are
	// retired, and what it can't retire it leaves as it was: the run goes on and a ring refuses as it always did. It
	// comes after every refusal that ends the run before its command starts, so a retry that never runs gives up
	// nothing.
	traces, retireRequestedError := build_cache.RetireRequested()
	if retireRequestedError != nil {
		complain("traced: retiring nothing:", retireRequestedError)
	}
	if len(traces) > 0 {
		if retired, why := build_cache.RetireTraces(cache, traces, filepath.Base(directory)); why != "" {
			complain(fmt.Sprintf("traced: kept the read sets of trace %s: %s", strings.Join(traces, ", "), why))
		} else {
			complain(fmt.Sprintf(
				"traced: retired %d read sets of trace %s before this run",
				retired,
				strings.Join(traces, ", "),
			))
		}
	}
	type settled struct {
		settlement  build_cache.Settlement
		settleError error
	}
	done := make(chan settled, 1)
	go func() {
		// Opening blocks until strace opens the pipe to write; the trace ends when strace exits.
		reader, openError := os.Open(pipe)
		if openError != nil {
			done <- settled{settleError: openError}
			return
		}
		// Ignored: this is the read end of the trace's pipe, closed once Settle has read it to its end or given up on
		// it, so a failing close loses nothing Settle read and changes nothing it decided.
		defer reader.Close()
		settlement, settleError := build_cache.Settle(directory, reader, before, report)
		done <- settled{settlement, settleError}
	}()
	strace := exec.Command(
		"strace",
		append(append(append([]string{}, straceArguments...), "-o", pipe, "--"), command...)...,
	)
	complaints := &straceComplaints{}
	strace.Stdin, strace.Stdout, strace.Stderr = os.Stdin, os.Stdout, io.MultiWriter(os.Stderr, complaints)
	status := 0
	if runError := strace.Run(); runError != nil {
		var exit *exec.ExitError
		if !errors.As(runError, &exit) {
			// strace never opened the pipe: open it ourselves so the reader ends.
			if writer, openError := os.OpenFile(pipe, os.O_WRONLY, 0); openError == nil {
				// Ignored: nothing is written through this end, and the descriptor is released even when close
				// reports an error, so the reader still sees the pipe end.
				writer.Close()
			}
			<-done
			return 0, runError
		}
		status = exit.ExitCode()
	}
	result := <-done
	if result.settleError != nil {
		return 0, fmt.Errorf("settling %s: %w", directory, result.settleError)
	}
	// strace exits with the command's status, but exits 1 when ptrace(PTRACE_LISTEN) fails on a tracee already gone,
	// which loses nothing: a tracee still running would never have been resumed, and the run couldn't have ended
	// (home-7's dry run, Oct 11: 3 of 454 tests exited 1 though go test passed and their products settled). Then the
	// run's status is the command's own exit, as the trace holds it. After any other complaint of strace's, the trace
	// may be missing events, so strace's status stands and the run reads as failed.
	if result.settlement.CommandExited && status != result.settlement.CommandStatus && complaints.onlyListen() {
		complain(fmt.Sprintf(
			"traced: strace exited %d after %d failed PTRACE_LISTEN on tracees already gone; the command exited %d, the run's status",
			status,
			len(complaints.lines),
			result.settlement.CommandStatus,
		))
		status = result.settlement.CommandStatus
	}
	lost := tracerLost(result.settlement.CommandExited, status, complaints)
	if lost != "" {
		complain("traced:", lost)
		result.settlement.Reports = append(
			[]build_cache.Report{{Outcome: build_cache.ReportLost, Reason: "traced: " + lost}},
			result.settlement.Reports...,
		)
	}
	if report != "" {
		// Every line names the run it belongs to, the id its sets carry, so a retry can ask for them to be given up.
		for index := range result.settlement.Reports {
			result.settlement.Reports[index].Trace = filepath.Base(directory)
		}
		if writeReportError := build_cache.WriteReport(report, result.settlement.Reports); writeReportError != nil {
			return 0, fmt.Errorf("ADAMIC_TRACE_REPORT: %w", writeReportError)
		}
	}
	lines := append(append([]string{}, result.settlement.Settled...), result.settlement.Refused...)
	if result.settlement.TestReads != "" {
		lines = append(lines, result.settlement.TestReads)
	}
	text := strings.Join(lines, "\n") + "\n"
	// The products settled and the report is written, so neither copy of these lines below decides the run: one
	// that can't be written is said on standard error and the run's status stands.
	if writeError := os.WriteFile(filepath.Join(directory, "settled.txt"), []byte(text), 0o644); writeError != nil {
		complain("traced: settled.txt:", writeError)
	}
	if _, printError := fmt.Printf(
		"%straced: %d settled, %d refused; journal and report in %s\n",
		text,
		len(result.settlement.Settled),
		len(result.settlement.Refused),
		directory,
	); printError != nil {
		complain("traced: printing what settled:", printError)
	}
	if lost != "" {
		return 2, nil
	}
	if status == 0 && len(result.settlement.Refused) > 0 {
		status = 3
	}
	return status, nil
}

// writeTreeState takes the tree's state and writes it to path whole: it lands under its own name only once written, so
// a run starting from it never reads half of one.
func writeTreeState(path string) error {
	state, treeStateError := build_cache.TreeState()
	if treeStateError != nil {
		return fmt.Errorf("the tree's state: %w", treeStateError)
	}
	partial := path + ".partial"
	if writeError := os.WriteFile(partial, []byte(state), 0o644); writeError != nil {
		return writeError
	}
	return os.Rename(partial, path)
}

// traceReport is the file ADAMIC_TRACE_REPORT names, made absolute, or "". The variable is unset, so nothing the
// command runs sees it, or can find the report traced writes its verdict to; traced passes the path on (Settle) rather
// than read the variable again. A variable that can't be unset is its error.
func traceReport() (string, error) {
	report := os.Getenv("ADAMIC_TRACE_REPORT")
	if unsetError := os.Unsetenv("ADAMIC_TRACE_REPORT"); unsetError != nil {
		return "", fmt.Errorf("ADAMIC_TRACE_REPORT: %w", unsetError)
	}
	if report != "" {
		if absolute, absolutePathError := filepath.Abs(report); absolutePathError == nil {
			report = absolute
		}
	}
	return report, nil
}

// exitNeverStarted ends traced before it started any command, the source being unpacked and not proven closed
// (build_cache.ErrorSourceNotClosed), with neverStarted's status.
func exitNeverStarted(report string, sourceError error) {
	os.Exit(neverStarted(report, sourceError))
}

// neverStarted writes report's one line, outcome neverStarted with err's words, and is 4, which together with that
// line is Loom's sourceUnrunnable. With no report, or one it can't write, it is 2, traced's own failure, with why on
// stderr: exit 4 never stands without the line that says the command never started.
func neverStarted(report string, sourceError error) int {
	if report == "" {
		complain("traced: no ADAMIC_TRACE_REPORT to say the command never started")
		return 2
	}
	if writeError := build_cache.WriteReport(
		report,
		[]build_cache.Report{{Outcome: build_cache.ReportNeverStarted, Reason: "traced: " + sourceError.Error()}},
	); writeError != nil {
		complain("traced: ADAMIC_TRACE_REPORT:", writeError)
		return 2
	}
	return 4
}

// treeStateBefore is the tree's state before the run: the one ADAMIC_TRACE_TREE_STATE's file holds, taken by
// -tree-state before the wave this run starts in, or one take takes now. A state taken earlier only widens what must
// hold still until the run ends, so a change since it was taken still refuses every product. The variable is unset
// either way, so nothing the command runs sees it, or keys the file it names.
func treeStateBefore(take func() (string, error)) (string, error) {
	path := os.Getenv("ADAMIC_TRACE_TREE_STATE")
	if unsetError := os.Unsetenv("ADAMIC_TRACE_TREE_STATE"); unsetError != nil {
		return "", fmt.Errorf("ADAMIC_TRACE_TREE_STATE: %w", unsetError)
	}
	if path == "" {
		return take()
	}
	state, readError := os.ReadFile(path)
	if readError != nil {
		return "", fmt.Errorf("ADAMIC_TRACE_TREE_STATE: %w", readError)
	}
	if len(state) == 0 {
		return "", fmt.Errorf("ADAMIC_TRACE_TREE_STATE: %s holds no state", path)
	}
	return string(state), nil
}

// tracerLost is why a run was lost to strace itself, or "": strace complained and failed before the trace held the
// command's exit, so the trace is cut short and the command died with it or ran on untraced (Workshop, Oct 14,
// #j4hwdks: strace 6.8's PTRACE_LISTEN failing on WSL2 mid-fill, the fill reading 0 settled, 0 refused, its product
// never recorded and a read-mode unit failing on it). It's the tracer's failure, never the command's: the report's
// first line says the run was lost and traced exits 2, as for a run it couldn't trace, so the caller traces it again.
// What settled before strace failed stands, each product's build traced whole.
func tracerLost(commandExited bool, status int, complaints *straceComplaints) string {
	if commandExited || status == 0 || len(complaints.lines) == 0 {
		return ""
	}
	return fmt.Sprintf(
		"strace exited %d before the command did, after %s, so the trace is cut short",
		status,
		strings.Join(complaints.lines, "; "),
	)
}

// straceComplaints keeps strace's own lines from the stderr it shares with the command: each one it prints as
// "strace: ...".
type straceComplaints struct {
	partial []byte
	lines   []string
}

func (complaints *straceComplaints) Write(data []byte) (int, error) {
	complaints.partial = append(complaints.partial, data...)
	for {
		end := bytes.IndexByte(complaints.partial, '\n')
		if end < 0 {
			return len(data), nil
		}
		if line := string(complaints.partial[:end]); strings.HasPrefix(line, "strace: ") {
			complaints.lines = append(complaints.lines, line)
		}
		complaints.partial = complaints.partial[end+1:]
	}
}

var listenFailed = regexp.MustCompile(`^strace: ptrace\(PTRACE_LISTEN,pid:\d+,sig:\d+\): Input/output error$`)

// onlyListen says strace complained, and only of PTRACE_LISTEN failing with `EIO`.
func (complaints *straceComplaints) onlyListen() bool {
	for _, line := range complaints.lines {
		if !listenFailed.MatchString(line) {
			return false
		}
	}
	return len(complaints.lines) > 0
}
