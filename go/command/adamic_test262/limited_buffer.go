package main

import "bytes"

// limitedBuffer keeps the start of a stream and drops the rest, so a test that prints without end
// cannot fill memory before its timeout.
type limitedBuffer struct {
	kept     bytes.Buffer
	limit    int
	exceeded bool
}

func (buffer *limitedBuffer) Write(data []byte) (int, error) {
	written := len(data)
	room := buffer.limit - buffer.kept.Len()
	if written > room {
		buffer.exceeded = true
	}
	if room > 0 {
		buffer.kept.Write(data[:min(len(data), room)])
	}
	return written, nil
}

func (buffer *limitedBuffer) String() string { return buffer.kept.String() }
