package build_cache

import (
	"strconv"
	"strings"
)

// A TraceCall is a completed call as a trace in strace's format spells it (parseCall): its name, its arguments, what it
// returned, the path a returned descriptor decodes to, and the error it failed with, each still escaped as the trace
// wrote it. Settle reads every call through it, and so does any other reader of a trace (steward's audit-reads), so a
// call is read one way wherever it is read.
type TraceCall struct {
	Name, Arguments, Value, Opened, Errno string
}

// Path is the absolute path the call names (target): a relative one is taken from the directory its descriptor
// argument decodes to, or else from directory, the calling process's working directory. It is "" for a call that names
// no path, and for a relative one when neither says where it starts.
func (call TraceCall) Path(directory string) string {
	name, _, _ := target(call.Name, call.Arguments, directory)
	return name
}

// Reads says the call succeeded and read what its path names, as readKind tells a read: its content, whether and as
// what it is there, or the program it runs. A call that only writes, and one that failed, reads nothing.
func (call TraceCall) Reads() bool {
	if call.Value == "-1" {
		return false
	}
	_, rest, _ := target(call.Name, call.Arguments, "")
	return readKind(call.Name, rest, false)&^readWrite != 0
}

// Forked is the child a fork call made, and whether it is a thread of the caller's process (CLONE_THREAD) rather than a
// process of its own. It is false for any other call, and for a fork that made no child.
func (call TraceCall) Forked() (child int, thread bool, forked bool) {
	if !forkCalls[call.Name] {
		return 0, false, false
	}
	child, parseError := strconv.Atoi(call.Value)
	if parseError != nil || child <= 0 {
		return 0, false, false
	}
	return child, strings.Contains(call.Arguments, "CLONE_THREAD"), true
}

// Moved is the working directory a chdir or an fchdir that succeeded moved its process to, a relative chdir taken from
// directory, the one it moved from. It is false for any other call, and for one that moved nowhere the trace says.
func (call TraceCall) Moved(directory string) (string, bool) {
	switch call.Name {
	case "fchdir":
		decoded, ok := descriptorPath(call.Arguments)
		if !ok || call.Value != "0" {
			return "", false
		}
		return unescape(decoded), true
	case "chdir":
		if call.Value == "-1" {
			return "", false
		}
		name := call.Path(directory)
		return name, name != ""
	}
	return "", false
}
