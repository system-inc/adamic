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
// no path, and for a relative one when neither says where it starts. Its paths are read exactly as Loom's BPF tracer
// spells them (unquoteExact), never as Settle reads them, so a path holding an escape that doesn't read is its error,
// never a path that names no file. A symlink names none here: its first argument is what the link says, not a path the
// call touches, and the link it makes is Written's.
func (call TraceCall) Path(directory string) (string, error) {
	if call.Name == "symlink" || call.Name == "symlinkat" {
		return "", nil
	}
	name, _, _, decodeError := decodedTarget(call.Name, call.Arguments, directory, exactPaths)
	return name, decodeError
}

// Written is the absolute path a rename, link or symlink writes, its second path argument (secondTarget), taken from
// directory and read exactly as Path takes and reads one. It is "" for any other call. A rename's or a link's first
// path is Path's.
func (call TraceCall) Written(directory string) (string, error) {
	// Ignored: a first path that doesn't read is Path's to say, and a symlink's is no path.
	_, rest, _, _ := decodedTarget(call.Name, call.Arguments, directory, exactPaths)
	return decodedSecondTarget(call.Name, rest, directory, exactPaths)
}

// Spelled is the paths Path and Written name as the call spelled them, every `..` left where it stands. Where a `..`
// after a link leads is the link's to say, so a reader that knows links the disk no longer holds, such as one a test
// made and removed, follows them itself.
func (call TraceCall) Spelled(directory string) (string, string, error) {
	name, rest, decodeError := namedTarget(call.Name, call.Arguments, directory, exactPaths)
	if call.Name == "symlink" || call.Name == "symlinkat" {
		// Its first argument is what the link says, not a path the call touches, so it needn't read as one.
		name, decodeError = "", nil
	}
	if decodeError != nil {
		return "", "", decodeError
	}
	written, secondError := namedSecondTarget(call.Name, rest, directory, exactPaths)
	return name, written, secondError
}

// A TraceAccess is how a call that succeeded reached the path it names, as readKind tells it.
type TraceAccess int

const (
	// TraceNoAccess is a call that failed, or names no path.
	TraceNoAccess TraceAccess = iota
	// TraceLookup asks whether and as what the path is there (a stat, an access, a readlink, a directory opened to look
	// in), never what it holds.
	TraceLookup
	// TraceWrite only writes the path: makes, truncates, renames or removes it.
	TraceWrite
	// TraceListing reads which names a directory holds: a getdents of it.
	TraceListing
	// TraceDirectory opens a directory as one (O_DIRECTORY), which reads none of its names: a getdents of what it
	// opened lists it, and a program that only walks through it to a path beneath it never makes one.
	TraceDirectory
	// TraceContent reads what the path holds, or runs it. A readlink reads a link's content, the path it holds.
	TraceContent
)

// Access is how the call reached the path it names, readKind's read of it: a content read or an exec first, then a
// write, then a directory opened, then a lookup. A readlink is a content read, since it reads the text a link holds,
// which is its blob (Adamic Loom's ruling on #dx89306), where Settle keys it as a lookup of the link (throughLink
// values it by where it points). A call that failed reaches nothing.
func (call TraceCall) Access() TraceAccess {
	if call.Value == "-1" {
		return TraceNoAccess
	}
	switch call.Name {
	case "getdents", "getdents64":
		return TraceListing
	case "readlink", "readlinkat":
		return TraceContent
	}
	_, rest, _ := target(call.Name, call.Arguments, "")
	kind := readKind(call.Name, rest, false)
	switch {
	case kind&(readContent|readExec) != 0:
		return TraceContent
	case kind&readWrite != 0:
		return TraceWrite
	case strings.Contains(rest, "O_DIRECTORY"):
		return TraceDirectory
	}
	return TraceLookup
}

// Listed is the directory a getdents lists, from its descriptor's decoded path read exactly (exactPaths), and whether
// the call is one; its error is a path that doesn't read.
func (call TraceCall) Listed() (string, bool, error) {
	if call.Name != "getdents" && call.Name != "getdents64" {
		return "", false, nil
	}
	decoded, ok := descriptorPath(call.Arguments)
	if !ok {
		return "", false, nil
	}
	listed, decodeError := exactPaths.descriptor(decoded)
	return listed, decodeError == nil, decodeError
}

// Resolved is the absolute path a call's returned descriptor decodes to (`= 3</path>`), read exactly: where an open
// landed with every link on the way followed. It is "" for a call that returned none, and for a file since deleted.
func (call TraceCall) Resolved() (string, error) {
	if call.Opened == "" || strings.HasSuffix(call.Opened, " (deleted)") {
		return "", nil
	}
	resolved, decodeError := exactPaths.descriptor(call.Opened)
	if decodeError != nil || !strings.HasPrefix(resolved, "/") {
		return "", decodeError
	}
	return resolved, nil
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
// directory, the one it moved from, each path read exactly (Path). It is false for any other call, and for one that
// moved nowhere the trace says; its error is a path that doesn't read.
func (call TraceCall) Moved(directory string) (string, bool, error) {
	switch call.Name {
	case "fchdir":
		decoded, ok := descriptorPath(call.Arguments)
		if !ok || call.Value != "0" {
			return "", false, nil
		}
		moved, decodeError := exactPaths.descriptor(decoded)
		return moved, decodeError == nil, decodeError
	case "chdir":
		if call.Value == "-1" {
			return "", false, nil
		}
		name, pathError := call.Path(directory)
		return name, name != "", pathError
	}
	return "", false, nil
}
