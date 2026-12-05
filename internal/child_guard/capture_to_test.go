package child_guard

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type capturePrefix struct {
	kept    []byte
	total   int
	limit   int
	failure error
}

func (prefix *capturePrefix) Write(data []byte) (int, error) {
	prefix.total += len(data)
	if prefix.failure != nil {
		return 0, prefix.failure
	}
	remaining := prefix.limit - len(prefix.kept)
	prefix.kept = append(prefix.kept, data[:min(remaining, len(data))]...)
	return len(data), nil
}

func TestCaptureToBoundedWriters(test *testing.T) {
	test.Parallel()
	timeoutContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, diagnostic := capturePrefix{limit: 4096}, capturePrefix{limit: 4096}
	if captureToError := CaptureTo(timeoutContext, child("large"), &out, &diagnostic); captureToError != nil {
		test.Fatal(captureToError)
	}
	want := strings.Repeat(strings.Repeat("x", 1023)+"\n", 4)
	for name, writer := range map[string]*capturePrefix{"stdout": &out, "stderr": &diagnostic} {
		if writer.total != 1<<20 || string(writer.kept) != want {
			test.Fatalf(
				"%s: drained %d bytes, kept %d, want 1 MiB drained and its 4096-byte prefix",
				name,
				writer.total,
				len(writer.kept),
			)
		}
	}
}

func TestCaptureToDrainsAfterWriterError(test *testing.T) {
	test.Parallel()
	timeoutContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	failure := errors.New("destination failed")
	out := capturePrefix{failure: failure}
	command := child("large")
	captureToError := CaptureTo(timeoutContext, command, &out, nil)
	if !errors.Is(captureToError, failure) ||
		timeoutContext.Err() != nil ||
		command.ProcessState == nil ||
		!command.ProcessState.Success() {
		test.Fatalf(
			"destination failure must still drain and reap child: err=%v context=%v state=%v",
			captureToError,
			timeoutContext.Err(),
			command.ProcessState,
		)
	}
}
