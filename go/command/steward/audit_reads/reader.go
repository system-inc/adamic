package audit_reads

import (
	"strconv"
)

// A Reader is the process that read a path: its pid and the program it was running, by its base name.
type Reader struct {
	Pid     int
	Program string
}

// String is the reader as a finding names it: its pid and its program.
func (reader Reader) String() string {
	if reader.Program == "" {
		return strconv.Itoa(reader.Pid)
	}
	return strconv.Itoa(reader.Pid) + " " + reader.Program
}
