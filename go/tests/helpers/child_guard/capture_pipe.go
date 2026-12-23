package child_guard

import (
	"errors"
	"io"
	"os"
	"syscall"
	"time"
)

// mostWaiting is more than a pipe holds: Linux gives one 64 KiB, and lets a process that isn't root ask for 1 MiB.
const mostWaiting = 1 << 20

// A capturePipe is one pipe a capture reads its command's output from, and where what it reads goes.
type capturePipe struct {
	read, write *os.File
	output      io.Writer
	// copyError is why copy stopped before the pipe's end, nil once it has read to there.
	copyError error
}

// newCapturePipe is a pipe read into output, nil to discard what it carries.
func newCapturePipe(output io.Writer) (*capturePipe, error) {
	read, write, pipeError := os.Pipe()
	if pipeError != nil {
		return nil, pipeError
	}
	pipe := &capturePipe{read: read, write: write, output: output}
	if output == nil {
		pipe.output = io.Discard
	}
	return pipe, nil
}

// copy reads the pipe into its output until the last writer closes it, or stop ends the read.
func (pipe *capturePipe) copy() {
	_, pipe.copyError = io.Copy(pipe.output, pipe.read)
	if pipe.copyError != nil && !errors.Is(pipe.copyError, os.ErrDeadlineExceeded) {
		// A failing destination must not leave the child blocked on a full pipe.
		// Ignored: this drain only keeps the child writing; the destination's failure is already the error this read
		// reports, and the drain ends with the pipe either way.
		io.Copy(io.Discard, pipe.read)
	}
}

// stop ends copy's read at once and leaves what is in the pipe where it is, for takeWaiting.
func (pipe *capturePipe) stop() {
	if deadlineError := pipe.read.SetReadDeadline(time.Unix(1, 0)); deadlineError != nil {
		// A pipe with no deadline to set can only be closed, and what is in it is lost.
		// Ignored: the read end is only read, so a close that fails loses nothing more.
		pipe.read.Close()
	}
}

// takeWaiting reads what is in the pipe now into its output, once copy has stopped, and waits for nothing more. held is
// whether a writer may still have the pipe open. A line was written before the stop only if it was in the pipe by then,
// so taking mostWaiting bytes takes every one, and a writer that never stops can't keep this reading.
func (pipe *capturePipe) takeWaiting() (held bool) {
	if !errors.Is(pipe.copyError, os.ErrDeadlineExceeded) {
		return pipe.copyError != nil
	}
	pipe.copyError = nil
	if deadlineError := pipe.read.SetReadDeadline(time.Time{}); deadlineError != nil {
		pipe.copyError = deadlineError
		return true
	}
	raw, rawError := pipe.read.SyscallConn()
	if rawError != nil {
		pipe.copyError = rawError
		return true
	}
	waiting := make([]byte, 64<<10)
	for taken := 0; taken < mostWaiting; {
		count := 0
		var readError error
		// The read end is non-blocking, and answering true has Read return at once when nothing is waiting.
		rawError := raw.Read(func(descriptor uintptr) bool {
			count, readError = syscall.Read(int(descriptor), waiting)
			return true
		})
		switch {
		case rawError != nil:
			pipe.copyError = rawError
			return true
		case errors.Is(readError, syscall.EINTR):
			continue
		case errors.Is(readError, syscall.EAGAIN):
			return true
		case readError != nil:
			pipe.copyError = readError
			return true
		case count == 0:
			return false
		}
		taken += count
		if _, writeError := pipe.output.Write(waiting[:count]); writeError != nil {
			pipe.copyError = writeError
			return true
		}
	}
	return true
}

// endReads stops the copies of pipes, waits for them, and then takes what each pipe still holds. finished closes once
// every copy has returned. held is whether a writer may still have one open.
func endReads(finished <-chan struct{}, pipes []*capturePipe) (held bool) {
	for _, pipe := range pipes {
		pipe.stop()
	}
	<-finished
	for _, pipe := range pipes {
		if pipe.takeWaiting() {
			held = true
		}
	}
	return held
}
