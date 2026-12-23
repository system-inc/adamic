package child_guard

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"syscall"
	"testing"
	"time"
)

// slowWriter is a destination that holds its first write until its pipe's reads have been ended, as a reader does that
// a busy machine leaves waiting for its turn. holding closes when that write has begun.
type slowWriter struct {
	kept    bytes.Buffer
	pipe    *capturePipe
	holding chan struct{}
	once    sync.Once
}

func (writer *slowWriter) Write(data []byte) (int, error) {
	writer.once.Do(func() {
		close(writer.holding)
		raw, rawError := writer.pipe.read.SyscallConn()
		if rawError != nil {
			return
		}
		// A read of the pipe is refused once its deadline has passed or it is closed, and takes nothing until then.
		for raw.Read(func(uintptr) bool { return true }) == nil {
			time.Sleep(time.Millisecond)
		}
	})
	return writer.kept.Write(data)
}

// A line that was in the pipe before the capture's context ended is in what the capture returns, however late its
// reader comes to it, whether a writer still holds the pipe or the last one is gone. Mutant: the pipes closed with
// what they hold.
func TestAnEndedCaptureKeepsTheLineItsReaderHadntReached(test *testing.T) {
	test.Parallel()
	for name, writerGone := range map[string]bool{
		"a writer still holds the pipe": false,
		"the last writer is gone":       true,
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			slow := &slowWriter{holding: make(chan struct{})}
			pipe, pipeError := newCapturePipe(slow)
			if pipeError != nil {
				test.Fatal(pipeError)
			}
			slow.pipe = pipe
			finished := make(chan struct{})
			go func() { pipe.copy(); close(finished) }()
			if _, writeError := pipe.write.WriteString("first\n"); writeError != nil {
				test.Fatal(writeError)
			}
			<-slow.holding
			if _, writeError := pipe.write.WriteString("late\n"); writeError != nil {
				test.Fatal(writeError)
			}
			if writerGone {
				closeLastWriter(test, pipe)
			}
			cancelContext, cancel := context.WithCancel(context.Background())
			cancel()
			pipes := []*capturePipe{pipe}
			captureEndError := captureEnd(cancelContext, finished, func() bool { return endReads(finished, pipes) })
			if got := slow.kept.String(); got != "first\nlate\n" || pipe.copyError != nil {
				test.Errorf("the capture kept %q and ended with %v, want both lines", got, pipe.copyError)
			}
			if held := errors.Is(captureEndError, context.Canceled); held == writerGone {
				test.Errorf("the reads ended with %v, with the last writer gone %t", captureEndError, writerGone)
			}
			closePipe(test, pipe, !writerGone)
		})
	}
}

// A writer that never stops can't keep an ended capture reading: it takes at most what a pipe can hold, and returns.
func TestAnEndedCaptureLeavesAWriterThatNeverStops(test *testing.T) {
	test.Parallel()
	var kept bytes.Buffer
	pipe, pipeError := newCapturePipe(&kept)
	if pipeError != nil {
		test.Fatal(pipeError)
	}
	finished := make(chan struct{})
	go func() { pipe.copy(); close(finished) }()
	written := make(chan struct{})
	started := make(chan struct{})
	go func() {
		defer close(written)
		line := bytes.Repeat([]byte("x"), 4096)
		if _, writeError := pipe.write.Write(line); writeError != nil {
			test.Error(writeError)
		}
		close(started)
		for {
			// The write fails once the read end is closed below, which is what ends this writer.
			if _, writeError := pipe.write.Write(line); writeError != nil {
				return
			}
		}
	}()
	<-started
	cancelContext, cancel := context.WithCancel(context.Background())
	cancel()
	pipes := []*capturePipe{pipe}
	captureEndError := captureEnd(cancelContext, finished, func() bool { return endReads(finished, pipes) })
	if !errors.Is(captureEndError, context.Canceled) || kept.Len() == 0 {
		test.Errorf("the reads ended with %v after %d bytes, want the context's error", captureEndError, kept.Len())
	}
	if closeError := pipe.read.Close(); closeError != nil {
		test.Error(closeError)
	}
	<-written
	if closeError := pipe.write.Close(); closeError != nil {
		test.Error(closeError)
	}
}

// closeLastWriter closes pipe's write end with no other holder left. A child another test starts holds a copy of every
// open file until it runs its program, so the pipe would still have a writer for that moment. On Linux go starts a
// child with the fork lock held until the child runs it, since the fork itself waits for that (`CLONE_VFORK`). So with
// the lock taken no child has a copy, and none gets one. A Mac's fork doesn't wait, and there a moment is left.
func closeLastWriter(test *testing.T, pipe *capturePipe) {
	test.Helper()
	syscall.ForkLock.RLock()
	closeError := pipe.write.Close()
	syscall.ForkLock.RUnlock()
	if closeError != nil {
		test.Fatal(closeError)
	}
}

// closePipe closes pipe's read end, and its write end too when it is still open.
func closePipe(test *testing.T, pipe *capturePipe, writeOpen bool) {
	test.Helper()
	if closeError := pipe.read.Close(); closeError != nil {
		test.Error(closeError)
	}
	if !writeOpen {
		return
	}
	if closeError := pipe.write.Close(); closeError != nil {
		test.Error(closeError)
	}
}
