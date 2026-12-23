package receipts

import (
	"bufio"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// A Recording is one trace of tests: each test binary's run, and every path any process wrote, the go command's own
// among them, by the program that did. It says nothing of whether the trace is whole, which audit_reads' reader of the
// same trace does (its doubts, losses, and unread and unplaced lines).
//
// It differs from that reader in what it keeps. An audit asks which files a key leaves out, so it drops a call that
// failed. Here a look that found nothing is as much a question as one that found a file.
type Recording struct {
	Runs  []*Run
	Wrote map[string]string
}

// A process is one the trace has placed: the folder it's in, the program it runs and the run it belongs to, if any.
type process struct {
	folder  string
	program string
	run     *Run
}

// recordingReader reads a trace: the process each thread belongs to, and the calls of threads no fork has placed yet.
type recordingReader struct {
	recording Recording
	threads   map[int]*process
	waiting   map[int][]build_cache.TraceLine
	started   bool
}

// ReadRecording reads trace, in the format audit_reads.ReadTrace reads. An error is a trace that can't be read at all.
func ReadRecording(trace io.Reader) (Recording, error) {
	reader := &recordingReader{
		recording: Recording{Wrote: map[string]string{}},
		threads:   map[int]*process{},
		waiting:   map[int][]build_cache.TraceLine{},
	}
	lines := build_cache.NewTraceReader()
	scanner := bufio.NewScanner(trace)
	scanner.Buffer(make([]byte, 1<<20), 1<<26)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		line := lines.Line(scanner.Text())
		switch line.Kind {
		case build_cache.TraceEnded:
			// A pid given out again is placed again by the fork that makes it.
			delete(reader.threads, line.Pid)
		case build_cache.TraceCalled:
			reader.take(line)
		}
	}
	return reader.recording, scanner.Err()
}

// take places the thread of line, or holds line until a fork does, and reads its call.
func (reader *recordingReader) take(line build_cache.TraceLine) {
	if !reader.started {
		reader.started = true
		reader.threads[line.Pid] = &process{}
	}
	caller := reader.threads[line.Pid]
	if caller == nil {
		reader.waiting[line.Pid] = append(reader.waiting[line.Pid], line)
		return
	}
	child, isThread, isFork := line.Call.Forked()
	if !isFork {
		reader.call(caller, line)
		return
	}
	if isThread {
		reader.threads[child] = caller
	} else {
		started := *caller
		reader.threads[child] = &started
	}
	waiting := reader.waiting[child]
	delete(reader.waiting, child)
	for _, earlier := range waiting {
		reader.take(earlier)
	}
}

// errorName is the name of the error a failed call gave, "" for one that succeeded.
func errorName(call build_cache.TraceCall) string {
	if call.Value != "-1" {
		return ""
	}
	name, _, _ := strings.Cut(strings.TrimSpace(call.Errno), " ")
	if name == "" {
		return "an error it doesn't name"
	}
	return name
}

// movers are the calls that change what paths name.
var movers = []string{"mount", "umount2", "move_mount", "fsmount", "open_tree", "mount_setattr", "pivot_root", "chroot",
	"setns"}

// changers are the calls that write the path they name and make nothing there.
var changers = []string{"unlink", "unlinkat", "rmdir", "truncate", "chmod", "fchmodat", "fchmodat2", "chown", "lchown",
	"fchownat", "utime", "utimes", "utimensat", "futimesat", "setxattr", "lsetxattr", "removexattr", "lremovexattr"}

// makers are the calls that make something where nothing was, so one that succeeds was shown nothing there.
var makers = []string{"mkdir", "mkdirat", "mknod", "mknodat"}

// call reads one call of caller's, noting what its run saw and made. A path that doesn't read as the tracer spells one
// is audit_reads' doubt to say, and is passed over here.
func (reader *recordingReader) call(caller *process, line build_cache.TraceLine) {
	call, failed := line.Call, errorName(line.Call)
	if moved, isMove, movedError := call.Moved(caller.folder); isMove || movedError != nil {
		if caller.run != nil && moved != "" {
			caller.run.saw(moved, false, caller.program, func(seen *sight) { seen.Exists, seen.Folder = true, true })
		}
		caller.folder = moved
		return
	}
	if listed, isListing, listedError := call.Listed(); isListing || listedError != nil {
		if caller.run != nil && failed == "" && listed != "" {
			caller.run.saw(listed, false, caller.program, func(seen *sight) {
				seen.Exists, seen.Folder, seen.Listed = true, true, true
			})
		}
		return
	}
	if slices.Contains(movers, call.Name) || call.Name == "unshare" && strings.Contains(call.Arguments, "CLONE_NEWNS") {
		if caller.run != nil && failed == "" {
			caller.run.Moved = call.Name
		}
		return
	}
	name, nameError := call.Path(caller.folder)
	written, writtenError := call.Written(caller.folder)
	if nameError != nil || writtenError != nil || name == "" && written == "" {
		return
	}
	if call.Name == "execve" || call.Name == "execveat" {
		reader.executed(caller, name, line.Executed, failed)
		return
	}
	if written != "" {
		reader.second(caller, call, name, written, failed)
		return
	}
	itself := stopsAtLink(call)
	if failed != "" {
		if caller.run != nil {
			caller.run.saw(name, itself, caller.program, func(seen *sight) { seen.fail(call, failed) })
		}
		return
	}
	switch {
	case slices.Contains(changers, call.Name):
		reader.wrote(caller, name, false)
	case slices.Contains(makers, call.Name):
		reader.made(caller, name)
	case strings.HasPrefix(call.Name, "open") || call.Name == "creat":
		reader.opened(caller, call, name, itself)
	case caller.run != nil:
		caller.run.saw(name, itself, caller.program, func(seen *sight) {
			seen.Exists, seen.Content = true, true
			seen.Link = seen.Link || strings.HasPrefix(call.Name, "readlink")
		})
	}
}

// stopsAtLink says call looks at a link itself where its path names one.
func stopsAtLink(call build_cache.TraceCall) bool {
	return strings.HasPrefix(call.Name, "readlink") ||
		slices.Contains([]string{"lstat", "lchown", "lgetxattr", "llistxattr", "lsetxattr", "lremovexattr", "unlink",
			"unlinkat", "rmdir", "mkdir", "mkdirat", "mknod", "mknodat"}, call.Name) ||
		strings.Contains(call.Arguments, "AT_SYMLINK_NOFOLLOW") || strings.Contains(call.Arguments, "O_NOFOLLOW") ||
		strings.Contains(call.Arguments, "O_EXCL")
}

// fail notes what a failed call's error showed: nothing there, or what is there. Any other error says too little.
func (seen *sight) fail(call build_cache.TraceCall, failed string) {
	switch {
	case failed == "ENOENT":
		seen.Missing = true
	case failed == "ENOTDIR":
		seen.NotFolder = true
	case failed == "EEXIST":
		seen.Exists = true
	case failed == "EISDIR" || failed == "ENOTEMPTY":
		seen.Exists, seen.Folder = true, true
	case failed == "EINVAL" && strings.HasPrefix(call.Name, "readlink"):
		// It is there, and it's no link, which its content or its kind says too.
		seen.Exists, seen.Content = true, true
	case failed == "ELOOP" && strings.Contains(call.Arguments, "O_NOFOLLOW"):
		seen.Exists, seen.Link, seen.Content = true, true, true
	case failed == "EINTR":
		// The call was cut off and says nothing. What the program asked, it asked again.
	default:
		if seen.Failed == "" {
			seen.Failed = failed + " from " + call.Name
		}
	}
}

// executed takes caller's exec of name, ran being the file the kernel ran: a test binary's, outside every run, starts a
// run in the folder caller is in.
func (reader *recordingReader) executed(caller *process, name string, ran string, failed string) {
	if caller.run == nil && failed == "" && strings.HasSuffix(name, ".test") {
		caller.run = newRun(caller.folder, name)
		reader.recording.Runs = append(reader.recording.Runs, caller.run)
	}
	if failed == "" {
		caller.program = path.Base(name)
	}
	if caller.run == nil {
		return
	}
	for _, each := range slices.Compact([]string{name, ran}) {
		if each == "" {
			continue
		}
		caller.run.saw(each, false, caller.program, func(seen *sight) {
			if failed != "" {
				seen.fail(build_cache.TraceCall{Name: "execve"}, failed)
				return
			}
			seen.Exists, seen.Content = true, true
		})
	}
}

// opened takes an open of name that succeeded: a read, a write, both, or a folder opened to look in.
func (reader *recordingReader) opened(caller *process, call build_cache.TraceCall, name string, itself bool) {
	has := func(flag string) bool { return strings.Contains(call.Arguments, flag) }
	// Ignored: a landing that doesn't read is audit_reads' doubt.
	landed, _ := call.Resolved()
	writes := call.Name == "creat" || has("O_WRONLY") || has("O_RDWR") || has("O_TRUNC") || has("O_CREAT")
	reads := !(call.Name == "creat" || has("O_WRONLY") || has("O_TRUNC"))
	if caller.run != nil && !has("O_EXCL") {
		// An open that would make the file never says whether it did. Only one that couldn't was shown the file.
		sure := !has("O_CREAT") && call.Name != "creat"
		if !sure && has("O_RDWR") && !has("O_TRUNC") {
			caller.run.saw(name, itself, caller.program, func(seen *sight) { seen.Unsure = true })
		}
		for _, at := range []lookAt{{name, itself}, {landed, true}} {
			if at.Path == "" || !sure && !reader.wasThere(caller.run, at.Path) {
				continue
			}
			caller.run.saw(at.Path, at.Itself, caller.program, func(seen *sight) {
				seen.Exists = true
				seen.Folder = seen.Folder || has("O_DIRECTORY")
				seen.Content = seen.Content || reads && !has("O_DIRECTORY")
			})
		}
	}
	if !writes {
		return
	}
	if has("O_EXCL") && has("O_CREAT") {
		reader.made(caller, name)
		return
	}
	for _, each := range slices.Compact([]string{name, landed}) {
		if each != "" {
			reader.wrote(caller, each, has("O_CREAT") || call.Name == "creat")
		}
	}
}

// wasThere says run was shown something at name already.
func (reader *recordingReader) wasThere(run *Run, name string) bool {
	for _, itself := range []bool{false, true} {
		if seen := run.sights[lookAt{name, itself}]; seen != nil && seen.Exists && !seen.Missing {
			return true
		}
	}
	return false
}

// second takes a call that names two paths: a rename, a link or a symlink, whose second is what it makes.
func (reader *recordingReader) second(caller *process, call build_cache.TraceCall, name, written, failed string) {
	if failed != "" {
		if caller.run == nil {
			return
		}
		// Which of the two the error is of isn't said, but for one that something is at the second already.
		at := name
		if failed == "EEXIST" || name == "" {
			at = written
		}
		caller.run.saw(at, true, caller.program, func(seen *sight) {
			if failed == "ENOENT" && name != "" {
				seen.Failed = "ENOENT from " + call.Name
				return
			}
			seen.fail(call, failed)
		})
		return
	}
	switch {
	case strings.HasPrefix(call.Name, "symlink"):
		reader.made(caller, written)
		if quoted, quoteError := strconv.QuotedPrefix(call.Arguments); quoteError == nil && caller.run != nil {
			if text, textError := strconv.Unquote(quoted); textError == nil {
				caller.run.ownLinks[written] = text
			}
		}
	case strings.HasPrefix(call.Name, "link"):
		if caller.run != nil {
			caller.run.saw(name, true, caller.program, func(seen *sight) { seen.Exists, seen.Content = true, true })
			caller.run.secondNames[written] = name
		}
		reader.made(caller, written)
	default:
		reader.wrote(caller, name, false)
		reader.wrote(caller, written, true)
		if caller.run != nil {
			if text, isLink := caller.run.ownLinks[name]; isLink {
				caller.run.ownLinks[written] = text
			}
		}
	}
}

// made notes that caller made name where nothing was.
func (reader *recordingReader) made(caller *process, name string) {
	if caller.run != nil {
		caller.run.saw(name, true, caller.program, func(seen *sight) { seen.Missing, seen.Made = true, true })
	}
	reader.wrote(caller, name, true)
}

// wrote notes that caller wrote name, by whichever name the file has, and whether what is there is its own from now on.
func (reader *recordingReader) wrote(caller *process, name string, makes bool) {
	program := caller.program
	if caller.run != nil {
		if first := caller.run.secondNames[name]; first != "" {
			reader.recording.note(first, program)
		}
		if makes {
			caller.run.made[name] = true
		}
	}
	reader.recording.note(name, program)
}

// note adds name to the paths written, by the first program that wrote it.
//
// Mutates: the recording gains the path.
func (recording Recording) note(name string, program string) {
	if _, isKnown := recording.Wrote[name]; !isKnown {
		recording.Wrote[name] = program
	}
}

// String is a run as a line names it.
func (run *Run) String() string {
	return fmt.Sprintf("%s in %s", path.Base(run.Program), run.Folder)
}
