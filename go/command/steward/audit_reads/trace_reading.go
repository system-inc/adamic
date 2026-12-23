// Package audit_reads holds a traced fill's real reads to the unit keys of the tree it ran (#bq4y1pd): every file the
// tree tracks that a unit's test binary, or a process it started, read and that the unit's key holds neither by its
// content nor by its name is a finding. A key that leaves out a file its tests read passes stale when that file moves,
// which is the class that switched verdict reuse off on Dec 20. A finding is a gap a declaration closes, a reads line
// or a compiler, and the audit never adds it to a key itself: the declared keys stay the key, and the trace audits
// them.
package audit_reads

import (
	"bufio"
	"errors"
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
	// showed the directory it ran in, a path that doesn't read as the tracer spells paths.
	Doubts []string
	// Losses are what the tracer lost, each said in words: its loss line in the trace (lossPid), and the reasons of its
	// lost file (ReadLost). A trace that lost anything clears no unit (Adamic Loom's term 1).
	Losses []string
	// ListingsHeard says the trace holds a getdents, so each listing is said by its own and a directory only opened is
	// looked up, never listed. In a trace that holds none, as go's test logs never do, an open may be a listing's one
	// sign, so every directory opened is judged as listed.
	ListingsHeard bool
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
	// Started counts each program a process of the run ran by the program that ran it, the run's own binary among them.
	Started map[Start]int
}

// A Start is one program run by another: By started a process that ran Program, or, with InPlace, became it, as env
// becomes the program it is given. By is the program of the process that forked or that ran the one before, "" when the
// trace never showed one.
type Start struct {
	By      string
	Program string
	InPlace bool
}

// Reads are the ways a run read one path, each by the first process that did it, a zero Reader for a way it never did:
// read its content (or ran it), listed it, opened it as a directory, looked it up.
type Reads struct {
	Content   Reader
	Listing   Reader
	Directory Reader
	Lookup    Reader
}

// An Access is how a run reached one path: its reads there, the first process that wrote it, a zero Reader when none
// did, and its reads before that write. What the run reads there after it wrote is its own output, never the tree's.
type Access struct {
	Reads
	Write       Reader
	BeforeWrite Reads
}

// An UnplacedRead is a path a thread the trace never placed under a parent reached, by any access, so no unit can be
// told to have reached it.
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

// lossPid is the thread Loom's BPF tracer names in the line it ends a lost trace with (adamic-loom's
// ebpftrace.UnplacedLine, `0 openat(AT_FDCWD, "/", O_RDONLY) = 3`): no process has the id 0, so Settle refuses the
// trace as one holding a call it never placed, and the audit reads the line as the loss it marks.
const lossPid = 0

// A numberedLine is a trace's line as its reader took it, with its number from 1.
type numberedLine struct {
	number int
	line   build_cache.TraceLine
}

// traceReading is a trace part read: which thread belongs to which process, each process's parent, working directory
// and program, the run each process under a test binary belongs to, and the calls of threads not yet placed.
type traceReading struct {
	lines     *build_cache.TraceReader
	started   bool
	process   map[int]int
	directory map[int]string
	program   map[int]string
	// became says a process has run a program since it was forked, so its next one takes its place.
	became map[int]bool
	run    map[int]int
	// links are each run's hard links, by the run's place in the trace's runs.
	links   map[int]hardLinks
	waiting map[int][]numberedLine
	trace   Trace
	// root is the trace's first thread, the command the tracer ran, and rootEnded whether the trace showed it end;
	// unfinished are the threads whose call the reader holds unfinished and that haven't ended since.
	root       int
	rootEnded  bool
	unfinished map[int]int
}

// ReadTrace reads a trace in strace's format, Loom's BPF tracer's (ebpftrace) or strace's own, whole. Its first thread
// is the command the tracer ran; every other is placed by the fork that made it, a thread joining its caller's process
// and a process starting in its parent's working directory with its parent's program. A path a call names relative is
// taken from the directory its descriptor argument decodes to (AT_FDCWD</dir>, as the tracers write it) or else from
// its process's working directory as the trace shows it. An error is a trace that can't be read at all.
func ReadTrace(trace io.Reader) (Trace, error) {
	reading := &traceReading{
		lines:      build_cache.NewTraceReader(),
		process:    map[int]int{},
		directory:  map[int]string{},
		program:    map[int]string{},
		became:     map[int]bool{},
		run:        map[int]int{},
		links:      map[int]hardLinks{},
		waiting:    map[int][]numberedLine{},
		unfinished: map[int]int{},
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
	reading.cutShort()
	for _, pid := range slices.Sorted(maps.Keys(reading.waiting)) {
		for _, waiting := range reading.waiting[pid] {
			name, pathError := waiting.line.Call.Path("")
			if pathError != nil {
				reading.unreadPath(waiting, pathError)
				continue
			}
			if name != "" && waiting.line.Call.Access() != build_cache.TraceNoAccess {
				reading.trace.Unplaced = append(reading.trace.Unplaced, UnplacedRead{Pid: pid, Path: name})
			}
		}
	}
	return reading.trace, nil
}

// cutShort says how the trace ends short of its command's end, each a doubt: its first thread, the command the tracer
// ran, never shown ending, and each call a thread left unfinished that neither finished nor ended with its thread. A
// trace cut at any line reads so, since a command's own end is always its last word.
func (reading *traceReading) cutShort() {
	if reading.started && !reading.rootEnded {
		reading.trace.Doubts = append(reading.trace.Doubts, fmt.Sprintf(
			"the trace never shows thread %d, the command the tracer ran, ending, so it was cut short",
			reading.root,
		))
	}
	for _, pid := range slices.Sorted(maps.Keys(reading.unfinished)) {
		reading.trace.Doubts = append(reading.trace.Doubts, fmt.Sprintf(
			"line %d holds a call of thread %d that the trace never finished, so it was cut short",
			reading.unfinished[pid],
			pid,
		))
	}
}

// unreadPath says a path the line names doesn't read as the tracer spells paths, so what it reached can't be told.
func (reading *traceReading) unreadPath(waiting numberedLine, pathError error) {
	reading.trace.Doubts = append(reading.trace.Doubts, fmt.Sprintf(
		"line %d, of thread %d, names a path that doesn't read as the tracer spells one, and may hide a read: %v",
		waiting.number,
		waiting.line.Pid,
		pathError,
	))
}

// line takes the trace's line number, text.
func (reading *traceReading) line(number int, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	line := reading.lines.Line(text)
	switch line.Kind {
	case build_cache.TraceUnread:
		// An unread line that names an exec may hide a test binary's run, whichever thread wrote it.
		process, placed := reading.process[line.Pid]
		_, underRun := reading.run[process]
		if line.Pid == 0 || !placed || underRun || strings.Contains(text, "exec") {
			reading.trace.Unread = append(reading.trace.Unread, UnreadLine{Number: number, Pid: line.Pid, Text: text})
		}
	case build_cache.TraceHeld:
		reading.unfinished[line.Pid] = number
	case build_cache.TraceEnded:
		delete(reading.unfinished, line.Pid)
		if reading.started && line.Pid == reading.root {
			reading.rootEnded = true
		}
		reading.ended(line.Pid)
	case build_cache.TraceCalled:
		delete(reading.unfinished, line.Pid)
		reading.call(numberedLine{number: number, line: line})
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

// call takes a completed call: one of a thread the trace hasn't placed waits for the fork that places it, and the
// tracer's loss line is a loss.
func (reading *traceReading) call(numbered numberedLine) {
	line := numbered.line
	if line.Pid == lossPid {
		reading.trace.Losses = append(reading.trace.Losses, fmt.Sprintf(
			"line %d is the tracer's loss line, a call of thread %d, so the trace lost records, as many as its lost "+
				"file says, and clears no unit",
			numbered.number,
			lossPid,
		))
		return
	}
	if line.Call.Access() == build_cache.TraceListing {
		reading.trace.ListingsHeard = true
	}
	if !reading.started {
		reading.started = true
		reading.root = line.Pid
		reading.process[line.Pid] = line.Pid
	}
	process, placed := reading.process[line.Pid]
	if !placed {
		reading.waiting[line.Pid] = append(reading.waiting[line.Pid], numbered)
		return
	}
	_, underRun := reading.run[process]
	if child, thread, forked := line.Call.Forked(); forked {
		reading.forked(process, child, thread)
		return
	}
	moved, isMove, movedError := line.Call.Moved(reading.directory[process])
	if movedError != nil {
		// A directory that doesn't read is no directory the trace shows: a relative path after it can't be placed, and
		// a test binary exec'd in it is said to have run in none.
		reading.directory[process] = ""
		if underRun {
			reading.unreadPath(numbered, movedError)
		}
		return
	}
	if isMove {
		reading.directory[process] = moved
		return
	}
	executes := line.Call.Name == "execve" || line.Call.Name == "execveat"
	name, pathError := line.Call.Path(reading.directory[process])
	written, writtenError := line.Call.Written(reading.directory[process])
	listed, isListing, listedError := line.Call.Listed()
	resolved, resolvedError := line.Call.Resolved()
	if pathError = errors.Join(pathError, writtenError, listedError, resolvedError); pathError != nil {
		if underRun || executes {
			reading.unreadPath(numbered, pathError)
		}
		return
	}
	if isListing {
		name = listed
	}
	access := line.Call.Access()
	if access == build_cache.TraceListing && name == "" && underRun {
		reading.trace.Doubts = append(reading.trace.Doubts, fmt.Sprintf(
			"line %d, of thread %d, lists a directory the trace doesn't name, and may hide a listing",
			numbered.number,
			line.Pid,
		))
	}
	if name == "" && written == "" || access == build_cache.TraceNoAccess {
		return
	}
	if executes {
		reading.executed(process, name)
		resolved = line.Executed
		_, underRun = reading.run[process]
	}
	if !underRun {
		return
	}
	// A read is held to the path as the kernel reached it as well as the path as spelled: a read through a link reads
	// its target, which the key must hold beside the link (Adamic Loom's M2 on #dx89306).
	reader := Reader{Pid: process, Program: path.Base(reading.program[process])}
	for _, each := range accessesOf(line.Call) {
		if name != "" {
			reading.reached(process, name, each, reader)
		}
		if resolved != "" && resolved != name {
			reading.reached(process, resolved, each, reader)
		}
	}
	if written != "" {
		reading.reached(process, written, build_cache.TraceWrite, reader)
	}
	links := reading.links[reading.run[process]]
	for _, at := range []string{name, resolved} {
		if first := links.writtenThrough(line.Call, at); first != "" {
			reading.reached(process, first, build_cache.TraceWrite, reader)
		}
	}
	links.follow(line.Call, name, written)
}

// accessesOf are how a call that succeeded reached the first path it names, a read before a write: the call reader's
// one access, but for two calls. A hard link writes its second path alone. Its first gets a second name, and a read by
// that name reads the same file at a path no key could name, so the link itself stands for the read. An open to read
// and write is both, since the trace holds the open and neither what was read by it nor what was written, unless it
// cuts the file short, which leaves nothing of the tree's to read.
func accessesOf(call build_cache.TraceCall) []build_cache.TraceAccess {
	opensToReadAndWrite := strings.HasPrefix(call.Name, "open") && strings.Contains(call.Arguments, "O_RDWR")
	switch {
	case call.Name == "link" || call.Name == "linkat":
		return []build_cache.TraceAccess{build_cache.TraceContent}
	case opensToReadAndWrite && strings.Contains(call.Arguments, "O_TRUNC"):
		return []build_cache.TraceAccess{build_cache.TraceWrite}
	case opensToReadAndWrite:
		return []build_cache.TraceAccess{build_cache.TraceContent, build_cache.TraceWrite}
	}
	return []build_cache.TraceAccess{call.Access()}
}

// reached notes that reader, of process's run, reached name by access.
func (reading *traceReading) reached(process int, name string, access build_cache.TraceAccess, reader Reader) {
	index := reading.run[process]
	held := reading.trace.Runs[index].Accesses[name]
	switch {
	case access == build_cache.TraceContent && held.Content.Pid == 0:
		held.Content = reader
	case access == build_cache.TraceListing && held.Listing.Pid == 0:
		held.Listing = reader
	case access == build_cache.TraceDirectory && held.Directory.Pid == 0:
		held.Directory = reader
	case access == build_cache.TraceWrite && held.Write.Pid == 0:
		held.Write, held.BeforeWrite = reader, held.Reads
	case access == build_cache.TraceLookup && held.Lookup.Pid == 0:
		held.Lookup = reader
	}
	reading.trace.Runs[index].Accesses[name] = held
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
		delete(reading.became, child)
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
	start := Start{By: reading.program[process], Program: program, InPlace: reading.became[process]}
	reading.program[process] = program
	reading.became[process] = true
	index, underRun := reading.run[process]
	if underRun {
		reading.trace.Runs[index].Started[start]++
	}
	if underRun || !strings.HasSuffix(program, testBinarySuffix) {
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
	reading.links[len(reading.trace.Runs)] = hardLinks{}
	reading.trace.Runs = append(reading.trace.Runs, TestRun{
		Pid:       process,
		Program:   program,
		Directory: reading.directory[process],
		Accesses:  map[string]Access{},
		Started:   map[Start]int{},
	})
}
