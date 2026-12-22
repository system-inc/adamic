package child_guard

import (
	"bytes"
	"sync"
)

// firstLineWriter keeps what a command writes and calls first once, when a whole line has come. A test that ends its
// context there ends it with the child running, however long the machine took to start it. The buffer is a field, not
// embedded, so io.Copy finds no ReadFrom and every read comes through Write.
type firstLineWriter struct {
	output bytes.Buffer
	first  func()
	once   sync.Once
}

// Write keeps data, and calls first at the first line's end.
func (writer *firstLineWriter) Write(data []byte) (int, error) {
	written, writeError := writer.output.Write(data)
	if bytes.IndexByte(writer.output.Bytes(), '\n') >= 0 {
		writer.once.Do(writer.first)
	}
	return written, writeError
}

// String is what the command wrote, read once the run has returned.
func (writer *firstLineWriter) String() string {
	return writer.output.String()
}
