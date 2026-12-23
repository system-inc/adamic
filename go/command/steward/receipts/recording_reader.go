package receipts

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/compiler/build_cache"
)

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
	// justOpened is what each thread's last call opened, forgotten at its next one that names a path: the trace holds
	// no close and no dup, so a descriptor's number tells its file no longer than that.
	justOpened map[int]descriptor
	// links are the links any process was heard making, each by its text, and linkAt says what any other holds.
	links  map[string]string
	linkAt func(name string) (string, bool)
}

// landed is spelled, a path as a call of caller's named it, with each `..` taken as the kernel takes it: out of where
// the path so far leads, which after a link is the folder the link's target is in. The run asks what such a link holds,
// since one that leads elsewhere takes the path elsewhere. A link no `..` comes out of stays as it is spelled.
func (reader *recordingReader) landed(caller *process, spelled string) string {
	waiting := strings.Split(spelled, "/")
	if spelled == "" {
		return ""
	}
	if !slices.Contains(waiting, "..") {
		return path.Clean(spelled)
	}
	current, crossed := "/", 0
	for len(waiting) > 0 {
		if waiting[0] != ".." {
			current = path.Join(current, waiting[0])
			waiting = waiting[1:]
			continue
		}
		if isThroughProcess(current, false) {
			// Where the link leads was the process's to know, so the path ends here, below it.
			return current + "/.."
		}
		text, isLink := reader.linkOf(caller, current)
		if !isLink || crossed == mostLinks {
			current = path.Dir(current)
			waiting = waiting[1:]
			continue
		}
		crossed++
		if caller.run != nil {
			caller.run.saw(current, true, caller.program, func(seen *sight) {
				seen.Exists, seen.Content, seen.Link = true, true, true
			})
		}
		current = path.Dir(current)
		if path.IsAbs(text) {
			current = "/"
		}
		// The `..` still waits, to be taken out of where the link leads.
		waiting = append(strings.Split(text, "/"), waiting...)
	}
	return current
}

// linkOf is what the link at name holds, and whether one is there: one a process was heard making, or else as linkAt
// says.
func (reader *recordingReader) linkOf(caller *process, name string) (string, bool) {
	followed := name
	if caller.run != nil {
		followed = caller.run.followed(name, false)
	}
	if text, isMade := reader.links[followed]; isMade {
		return text, true
	}
	return reader.linkAt(followed)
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

// emptyPath matches the arguments of a call whose path is empty: its first text, after a folder's descriptor or not.
var emptyPath = regexp.MustCompile(`^[^"]*""`)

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
//
// Mutates: caller is the process the trace is following, which this moves on.
func (reader *recordingReader) call(caller *process, line build_cache.TraceLine) {
	call, failed := line.Call, errorName(line.Call)
	before := reader.justOpened[line.Pid]
	if !emptyPath.MatchString(call.Arguments) {
		delete(reader.justOpened, line.Pid)
	}
	if moved, isMove, movedError := call.Moved(caller.folder); isMove || movedError != nil {
		// Ignored: a path that doesn't read is Moved's error too.
		if spelled, _, _ := call.Spelled(caller.folder); spelled != "" {
			moved = reader.landed(caller, spelled)
		}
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
	spelled, spelledSecond, spelledError := call.Spelled(caller.folder)
	if spelledError != nil || spelled == "" && spelledSecond == "" {
		return
	}
	name, written := reader.landed(caller, spelled), reader.landed(caller, spelledSecond)
	if call.Name == "execve" || call.Name == "execveat" {
		reader.executed(caller, name, line.Executed, failed)
		return
	}
	if written != "" {
		reader.second(caller, call, name, written, failed)
		return
	}
	itself := stopsAtLink(call)
	if failed == "ENOENT" && emptyPath.MatchString(call.Arguments) {
		// An empty path is refused before anything is looked at, and it reads as the folder it's taken from.
		return
	}
	if failed != "" {
		if caller.run != nil {
			caller.run.saw(name, itself, caller.program, func(seen *sight) { seen.fail(call, failed) })
		}
		return
	}
	switch {
	case slices.Contains(changers, call.Name) && !itself && before.isNamedBy(name):
		// A C library changes a mode without following a link so: it opens the path, and names what it opened.
		reader.wrote(caller, before.path, false, false)
	case slices.Contains(changers, call.Name):
		reader.wrote(caller, name, !itself, false)
	case slices.Contains(makers, call.Name):
		reader.made(caller, name)
	case strings.HasPrefix(call.Name, "open") || call.Name == "creat":
		reader.opened(caller, call, lookAt{name, itself})
		// Ignored: a landing that doesn't read is audit_reads' doubt.
		landed, _ := call.Resolved()
		reader.justOpened[line.Pid] = descriptor{call.Value, landed}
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

// executed takes caller's exec of name, ran being the file the kernel ran: a test binary's, outside every run, starts a
// run in the folder caller is in.
//
// Mutates: caller is the process the trace is following, which this moves on.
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

// opened takes an open of what spelled names that succeeded: a read, a write, both, or a folder opened to look in.
func (reader *recordingReader) opened(caller *process, call build_cache.TraceCall, spelled lookAt) {
	has := func(flag string) bool { return strings.Contains(call.Arguments, flag) }
	// Ignored: a landing that doesn't read is audit_reads' doubt.
	landed, _ := call.Resolved()
	isFile, at := !noFile.MatchString(call.Opened), spelled
	if caller.run != nil {
		at.Path = caller.run.followed(spelled.Path, !spelled.Itself)
	}
	switch isLink := !at.Itself && isProcessLink(at.Path); {
	case isLink && !isFile:
		// What passes through a pipe is no file's, and the trace holds the process at its other end.
		return
	case isLink && landed != "":
		// The trace says which file the link led to, so the open is one of that file.
		at = lookAt{landed, true}
	default:
		at = spelled
	}
	writes := call.Name == "creat" || has("O_WRONLY") || has("O_RDWR") || has("O_TRUNC") || has("O_CREAT")
	reads := !(call.Name == "creat" || has("O_WRONLY") || has("O_TRUNC"))
	if caller.run != nil && !has("O_EXCL") {
		// An open that would make the file never says whether it did. Only one that couldn't was shown the file. One
		// that doesn't empty the file may have found it, whichever way it opened it: it reads it, or adds to it.
		sure := !has("O_CREAT") && call.Name != "creat"
		if !sure && call.Name != "creat" && !has("O_TRUNC") {
			caller.run.saw(at.Path, at.Itself, caller.program, func(seen *sight) { seen.Unsure = true })
		}
		for _, each := range []lookAt{at, {landed, true}} {
			if each.Path == "" || !sure && !reader.wasThere(caller.run, each.Path) {
				continue
			}
			caller.run.saw(each.Path, each.Itself, caller.program, func(seen *sight) {
				seen.Exists = true
				seen.Folder = seen.Folder || has("O_DIRECTORY")
				seen.Content = seen.Content || reads && !has("O_DIRECTORY")
			})
		}
	}
	if !writes || !isFile {
		return
	}
	if has("O_EXCL") && has("O_CREAT") {
		reader.made(caller, at.Path)
		return
	}
	makes := has("O_CREAT") || call.Name == "creat"
	if landed != "" {
		reader.wrote(caller, landed, false, makes)
	}
	if landed == "" || !isThroughProcess(at.Path, at.Itself) {
		reader.wrote(caller, at.Path, !at.Itself, makes)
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
		if quoted, quoteError := strconv.QuotedPrefix(call.Arguments); quoteError == nil {
			if text, textError := strconv.Unquote(quoted); textError == nil {
				reader.links[written] = text
				if caller.run != nil {
					caller.run.ownLinks[written] = text
				}
			}
		}
	case strings.HasPrefix(call.Name, "link"):
		if caller.run != nil {
			caller.run.saw(name, true, caller.program, func(seen *sight) { seen.Exists, seen.Content = true, true })
			caller.run.secondNames[written] = name
		}
		reader.made(caller, written)
	default:
		if caller.run != nil {
			// What was moved was there, and the run finds it again where it put it.
			caller.run.saw(name, true, caller.program, func(seen *sight) { seen.Exists, seen.Content = true, true })
		}
		reader.wrote(caller, name, false, false)
		reader.wrote(caller, written, false, true)
		if caller.run != nil && caller.run.secondNames[name] != "" {
			caller.run.secondNames[written] = caller.run.secondNames[name]
		}
		if text, isLink := reader.links[name]; isLink {
			reader.links[written] = text
			if caller.run != nil && caller.run.ownLinks[name] != "" {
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
	reader.wrote(caller, name, false, true)
}

// wrote notes that caller wrote name, by whichever name the file has, and whether what is there is its own from now on.
// follows says the call wrote what a link at name leads to, and not the link.
func (reader *recordingReader) wrote(caller *process, name string, follows bool, makes bool) {
	written := []string{name, reader.target(name, follows)}
	if caller.run != nil {
		if first := caller.run.secondNames[name]; first != "" {
			written = append(written, first)
		}
	}
	for _, each := range slices.Compact(written) {
		if caller.run != nil {
			caller.run.wrote[each] = caller.program
			if makes {
				caller.run.made[each] = true
			}
		}
		reader.recording.note(each, caller.program)
	}
}

// target is where a write to name goes: through each link a process was heard making, and, where it follows a link at
// its end, through the ones the tree and the disk hold there too. A link of the tree's on the way is the table's to
// follow (Job.ready).
func (reader *recordingReader) target(name string, follows bool) string {
	at := throughLinks(reader.links, name, follows)
	if !follows {
		return at
	}
	for range mostLinks {
		if isThroughProcess(at, false) {
			// Where the link leads was the process's to know, so the write ends below it, as a path does.
			return at + "/.."
		}
		text, isLink := reader.linkAt(at)
		if !isLink {
			break
		}
		if !path.IsAbs(text) {
			text = path.Join(path.Dir(at), text)
		}
		at = throughLinks(reader.links, path.Clean(text), true)
	}
	return at
}
