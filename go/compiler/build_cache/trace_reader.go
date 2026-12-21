package build_cache

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// A TraceLineKind is what one line of a trace is to its reader.
type TraceLineKind int

const (
	// TraceUnread is a line in no form strace writes, or the resumption of a call the reader holds no start of.
	TraceUnread TraceLineKind = iota
	// TraceHeld is a call's first half, which another thread's lines interrupted: the reader holds it until the line
	// that resumes it.
	TraceHeld
	// TraceSignal is a signal delivered to the thread, `--- SIG... ---`, which reads nothing.
	TraceSignal
	// TraceEnded is a thread's end, `+++ exited with <status> +++` or `+++ killed by <signal> +++`.
	TraceEnded
	// TraceCalled is a completed call, its two halves joined when the trace split it.
	TraceCalled
)

// A TraceLine is one line of a trace as its reader takes it: what it is, the thread that wrote it, a thread's exit
// status (-1 when a signal ended it), a completed call, and, for an exec that succeeded, the file the kernel ran as
// Loom's BPF tracer writes it after the result (Executed, ebpftrace.ExecutedText), every link the spelled name went
// through resolved, "" when the line says none.
type TraceLine struct {
	Kind     TraceLineKind
	Pid      int
	Status   int
	Call     TraceCall
	Executed string
}

// executedPrefix opens the text a successful exec's line ends in after its result (adamic-loom's ebpftrace
// executedPrefix): ` <executed "<path>">`, the path quoted with every escape in three octal digits.
const executedPrefix = ` <executed "`

// executedPath is the path ExecutedText put at the end of rest, and whether it has one (ebpftrace.ExecutedPath).
func executedPath(rest string) (string, bool) {
	start := strings.LastIndex(rest, executedPrefix)
	if start < 0 || !strings.HasSuffix(rest, `">`) {
		return "", false
	}
	path, unquoteError := strconv.Unquote(rest[start+len(executedPrefix)-1 : len(rest)-1])
	if unquoteError != nil {
		return "", false
	}
	return path, true
}

// A TraceReader reads a trace in strace's format line by line, in order: strace's own (cmd/traced) and Loom's BPF
// tracer's, which writes the same. It holds each call a line left unfinished until the line that resumes it, so Settle
// and every other reader of a trace (steward's audit-reads) take a split call whole in one way.
type TraceReader struct {
	unfinished map[int]string
}

// NewTraceReader is a reader at a trace's start, holding no call.
func NewTraceReader() *TraceReader {
	return &TraceReader{unfinished: map[int]string{}}
}

// Line is what text, the trace's next line, is. The reader holds the start of a call text leaves unfinished, and lets
// go of the one text resumes.
func (reader *TraceReader) Line(text string) TraceLine {
	number, rest, ok := splitTraceLine(text)
	if !ok {
		return TraceLine{Kind: TraceUnread}
	}
	// Ignored: number is digits alone (splitTraceLine), which parse unless past int's range, where no pid is.
	pid, _ := strconv.Atoi(number)
	if isExit(rest) {
		status := -1
		if code, exited := strings.CutPrefix(rest, "+++ exited with "); exited {
			// Ignored: isExit took the code as digits alone, and an exit status is at most 255.
			status, _ = strconv.Atoi(strings.TrimSuffix(code, " +++"))
		}
		return TraceLine{Kind: TraceEnded, Pid: pid, Status: status}
	}
	if strings.HasPrefix(rest, "--- ") && strings.HasSuffix(rest, " ---") {
		return TraceLine{Kind: TraceSignal, Pid: pid}
	}
	if strings.HasSuffix(rest, "<unfinished ...>") {
		reader.unfinished[pid] = strings.TrimSpace(strings.TrimSuffix(rest, "<unfinished ...>"))
		return TraceLine{Kind: TraceHeld, Pid: pid}
	}
	if tail, resumed := resumedTail(rest); resumed {
		start, ok := reader.unfinished[pid]
		if !ok {
			return TraceLine{Kind: TraceUnread, Pid: pid}
		}
		delete(reader.unfinished, pid)
		if strings.HasPrefix(tail, ")") || strings.HasPrefix(tail, ",") {
			rest = start + tail
		} else {
			rest = start + " " + tail
		}
	}
	call, ok := parseCall(rest)
	if !ok {
		return TraceLine{Kind: TraceUnread, Pid: pid}
	}
	line := TraceLine{Kind: TraceCalled, Pid: pid, Call: call}
	if call.Name == "execve" || call.Name == "execveat" {
		line.Executed, _ = executedPath(rest)
	}
	return line
}

// Unfinished are the threads whose call the reader still holds unfinished, sorted: at a trace's end, each is a call
// the trace never finished, so a trace cut short.
func (reader *TraceReader) Unfinished() []int {
	return slices.Sorted(maps.Keys(reader.unfinished))
}
