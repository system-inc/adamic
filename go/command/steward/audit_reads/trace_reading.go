// Package audit_reads holds a traced fill's real reads to the unit keys of the tree it ran (#bq4y1pd): every file the
// tree tracks that a unit's test binary, or a process it started, read and that the unit's key holds neither by its
// content nor by its name is a finding. A key that leaves out a file its tests read passes stale when that file moves,
// which is the class that switched verdict reuse off on Dec 20. A finding is a gap a declaration closes, a reads line
// or a compiler, and the audit never adds it to a key itself: the declared keys stay the key, and the trace audits
// them.
package audit_reads

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// A Trace is what a traced fill's trace says of the tests it ran: each test binary's run with what it and every
// process it started read, the reads of processes the trace never placed, and the lines it couldn't read.
type Trace struct {
	Runs     []TestRun
	Unplaced []UnplacedRead
	Unread   []UnreadLine
	// Doubts are what the trace leaves unsaid about a run, each said in words: a test binary run where the trace never
	// showed the directory it ran in.
	Doubts []string
}

// A TestRun is one test binary's process, the one that exec'd a <package>.test: its pid, the program as the exec named
// it, the working directory it ran in, which go test makes the package's own, and every path it and the processes it
// started reached, each with how. A test binary started by another test's process is no run of its own: what it
// reads is the outer test's, whose unit ran it.
type TestRun struct {
	Pid       int
	Program   string
	Directory string
	Accesses  map[string]Access
}

// An Access is how a run reached one path, each way by the first process that did it, a zero Reader for a way it never
// did: read its content (or ran it), looked it up, wrote it. WroteFirst is a write before any content read, so what
// the run then read there is its own output, never the tree's.
type Access struct {
	Content    Reader
	Lookup     Reader
	Write      Reader
	WroteFirst bool
}

// An UnplacedRead is a path whose content a thread the trace never placed under a parent read, so no unit can be told
// to have read it.
type UnplacedRead struct {
	Pid  int
	Path string
}

// An UnreadLine is a line of the trace in no form its reader knows, by its number from 1, made by a thread under a test
// binary's run or one the trace hadn't placed (Pid 0 when the line names no thread): it may hide a read.
type UnreadLine struct {
	Number int
	Pid    int
	Text   string
}

// testBinarySuffix ends the name of every test binary go test builds, <package>.test.
const testBinarySuffix = ".test"

// traceReading is a trace part read: which thread belongs to which process, each process's parent, working directory
// and program, the run each process under a test binary belongs to, and the calls of threads not yet placed.
type traceReading struct {
	lines     *build_cache.TraceReader
	started   bool
	process   map[int]int
	directory map[int]string
	program   map[int]string
	run       map[int]int
	waiting   map[int][]build_cache.TraceLine
	trace     Trace
}

// ReadTrace reads a trace in strace's format, Loom's BPF tracer's (ebpftrace) or strace's own, whole. Its first thread
// is the command the tracer ran; every other is placed by the fork that made it, a thread joining its caller's process
// and a process starting in its parent's working directory with its parent's program. A path a call names relative is
// taken from the directory its descriptor argument decodes to (AT_FDCWD</dir>, as the tracers write it) or else from
// its process's working directory as the trace shows it. An error is a trace that can't be read at all.
func ReadTrace(trace io.Reader) (Trace, error) {
	reading := &traceReading{
		lines:     build_cache.NewTraceReader(),
		process:   map[int]int{},
		directory: map[int]string{},
		program:   map[int]string{},
		run:       map[int]int{},
		waiting:   map[int][]build_cache.TraceLine{},
	}
	scanner := bufio.NewScanner(trace)
	scanner.Buffer(make([]byte, 1<<20), 1<<26)
	number := 0
	for scanner.Scan() {
		number++
		reading.line(number, scanner.Text())
	}
	if scanError := scanner.Err(); scanError != nil {
		return Trace{}, fmt.Errorf("the trace's line %d: %w", number+1, scanError)
	}
	for _, pid := range slices.Sorted(maps.Keys(reading.waiting)) {
		for _, line := range reading.waiting[pid] {
			if name := line.Call.Path(""); name != "" && line.Call.Access() == build_cache.TraceContent {
				reading.trace.Unplaced = append(reading.trace.Unplaced, UnplacedRead{Pid: pid, Path: name})
			}
		}
	}
	return reading.trace, nil
}

// line takes the trace's line number, text.
func (reading *traceReading) line(number int, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	line := reading.lines.Line(text)
	switch line.Kind {
	case build_cache.TraceUnread:
		process, placed := reading.process[line.Pid]
		if _, underRun := reading.run[process]; line.Pid == 0 || !placed || underRun {
			reading.trace.Unread = append(reading.trace.Unread, UnreadLine{Number: number, Pid: line.Pid, Text: text})
		}
	case build_cache.TraceEnded:
		reading.ended(line.Pid)
	case build_cache.TraceCalled:
		reading.call(line)
	}
}

// ended lets a thread go: a pid the system gives out again is placed again by the fork that makes it, never read as
// the thread that ended. A process's own thread ends last, so its process goes with it.
func (reading *traceReading) ended(pid int) {
	process, placed := reading.process[pid]
	delete(reading.process, pid)
	if !placed || process != pid {
		return
	}
	delete(reading.directory, pid)
	delete(reading.program, pid)
	delete(reading.run, pid)
}

// call takes a completed call: one of a thread the trace hasn't placed waits for the fork that places it.
func (reading *traceReading) call(line build_cache.TraceLine) {
	if !reading.started {
		reading.started = true
		reading.process[line.Pid] = line.Pid
	}
	process, placed := reading.process[line.Pid]
	if !placed {
		reading.waiting[line.Pid] = append(reading.waiting[line.Pid], line)
		return
	}
	if child, thread, forked := line.Call.Forked(); forked {
		reading.forked(process, child, thread)
		return
	}
	if moved, ok := line.Call.Moved(reading.directory[process]); ok {
		reading.directory[process] = moved
		return
	}
	name := line.Call.Path(reading.directory[process])
	access := line.Call.Access()
	if name == "" || access == build_cache.TraceNoAccess {
		return
	}
	if line.Call.Name == "execve" || line.Call.Name == "execveat" {
		reading.executed(process, name)
	}
	index, underRun := reading.run[process]
	if !underRun {
		return
	}
	reader := Reader{Pid: process, Program: path.Base(reading.program[process])}
	reached := reading.trace.Runs[index].Accesses[name]
	switch {
	case access == build_cache.TraceContent && reached.Content.Pid == 0:
		reached.Content = reader
	case access == build_cache.TraceWrite && reached.Write.Pid == 0:
		reached.Write, reached.WroteFirst = reader, reached.Content.Pid == 0
	case access == build_cache.TraceLookup && reached.Lookup.Pid == 0:
		reached.Lookup = reader
	}
	reading.trace.Runs[index].Accesses[name] = reached
}

// forked places child, a thread of process or a process of its own that process started, and takes the calls it made
// before the trace placed it.
func (reading *traceReading) forked(process, child int, thread bool) {
	if thread {
		reading.process[child] = process
	} else {
		reading.process[child] = child
		reading.directory[child] = reading.directory[process]
		reading.program[child] = reading.program[process]
		delete(reading.run, child)
		if index, underRun := reading.run[process]; underRun {
			reading.run[child] = index
		}
	}
	waiting := reading.waiting[child]
	delete(reading.waiting, child)
	for _, earlier := range waiting {
		reading.call(earlier)
	}
}

// executed takes process's exec of program: a test binary exec'd outside every run is a run of its own, in the
// directory the process is in.
func (reading *traceReading) executed(process int, program string) {
	reading.program[process] = program
	if _, underRun := reading.run[process]; underRun || !strings.HasSuffix(program, testBinarySuffix) {
		return
	}
	if reading.directory[process] == "" {
		reading.trace.Doubts = append(reading.trace.Doubts, fmt.Sprintf(
			"process %d ran the test binary %s in a directory the trace never showed, so no unit can be told to be its",
			process,
			program,
		))
		return
	}
	reading.run[process] = len(reading.trace.Runs)
	reading.trace.Runs = append(reading.trace.Runs, TestRun{
		Pid:       process,
		Program:   program,
		Directory: reading.directory[process],
		Accesses:  map[string]Access{},
	})
}
