package bounded_run

import (
	"bytes"
	"sync"
)

// Copies may still be winding down after the bounded reap grace. Snapshot under
// a lock so a returned capture never races with a late writer.
type captureBuffer struct {
	mutex sync.Mutex
	bytes.Buffer
}

func (buffer *captureBuffer) Write(data []byte) (int, error) {
	buffer.mutex.Lock()
	defer buffer.mutex.Unlock()
	return buffer.Buffer.Write(data)
}

func (buffer *captureBuffer) Bytes() []byte {
	buffer.mutex.Lock()
	defer buffer.mutex.Unlock()
	return append([]byte(nil), buffer.Buffer.Bytes()...)
}
