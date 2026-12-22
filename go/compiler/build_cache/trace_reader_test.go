package build_cache

import (
	"testing"
)

// A trace reader takes each line as what it is, joins a call strace split around another thread's lines, and its
// calls say what they name: the path from a decoded directory or the process's own, whether they read it, the path a
// rename, link or symlink writes, the child a fork made and the directory a chdir moved to. A symlink names no path but
// the link it makes. Mutants: a resumed call left unjoined, a thread read as a process, a write or a lookup read as a
// content read, a symlink's target read as a path it names.
func TestATraceReaderTakesEachLineAndItsCallsSayWhatTheyName(test *testing.T) {
	test.Parallel()
	reader := NewTraceReader()
	for _, row := range []struct {
		text string
		kind TraceLineKind
		pid  int
	}{
		{`12 openat(AT_FDCWD</a>, "b", O_RDONLY <unfinished ...>`, TraceHeld, 12},
		{`13 --- SIGCHLD {si_signo=SIGCHLD} ---`, TraceSignal, 13},
		{`13 +++ killed by SIGKILL +++`, TraceEnded, 13},
		{`14 <... openat resumed>) = 3</a/b>`, TraceUnread, 14},
		{`no pid at all`, TraceUnread, 0},
	} {
		if line := reader.Line(row.text); line.Kind != row.kind || line.Pid != row.pid {
			test.Errorf("%q is kind %d of thread %d, want %d of %d", row.text, line.Kind, line.Pid, row.kind, row.pid)
		}
	}
	resumed := reader.Line(`12 <... openat resumed>) = 3</a/b>`)
	if resumedPath, pathError := resumed.Call.Path("/elsewhere"); resumed.Kind != TraceCalled ||
		resumedPath != "/a/b" ||
		pathError != nil ||
		resumed.Call.Access() != TraceContent {
		test.Errorf("the resumed openat is %+v, want a read of /a/b", resumed)
	}
	if ended := reader.Line(`12 +++ exited with 3 +++`); ended.Kind != TraceEnded || ended.Status != 3 {
		test.Errorf("the exit is %+v, want status 3", ended)
	}
	if killed := reader.Line(`13 +++ killed by SIGKILL +++`); killed.Status != -1 {
		test.Errorf("the kill is %+v, want status -1", killed)
	}
	for _, row := range []struct {
		text      string
		directory string
		path      string
		access    TraceAccess
	}{
		{`1 stat("c", 0x7f) = 0`, "/d", "/d/c", TraceLookup},
		{`1 stat("c", 0x7f) = 0`, "", "", TraceLookup},
		{`1 openat(AT_FDCWD, "/o", O_RDONLY|O_DIRECTORY) = 3`, "/d", "/o", TraceDirectory},
		{`1 readlink("/l", "t", 4096) = 1`, "/d", "/l", TraceContent},
		{`1 readlinkat(AT_FDCWD, "/l", "t", 4096) = 1`, "/d", "/l", TraceContent},
		{`1 newfstatat(AT_FDCWD, "/s", 0x7f, 0) = 0`, "/d", "/s", TraceLookup},
		{`1 openat(AT_FDCWD, "/w", O_WRONLY|O_CREAT|O_TRUNC, 0666) = 3`, "/d", "/w", TraceWrite},
		{`1 openat(AT_FDCWD, "/r", O_RDWR) = 3`, "/d", "/r", TraceContent},
		{`1 openat(AT_FDCWD, "/m", O_RDONLY) = -1 ENOENT (No such file or directory)`, "/d", "/m", TraceNoAccess},
		{`1 execve("/bin/sh", 0x0, 0x0) = 0 <executed "/usr/bin/dash">`, "/d", "/bin/sh", TraceContent},
		{`1 symlink("/target", "/link") = 0`, "/d", "", TraceWrite},
		{`1 symlinkat("/target", AT_FDCWD</d>, "/link") = 0`, "/d", "", TraceWrite},
	} {
		line := reader.Line(row.text)
		if path, pathError := line.Call.Path(row.directory); path != row.path ||
			pathError != nil ||
			line.Call.Access() != row.access {
			test.Errorf("%q in %q names %q (%v) and is access %d, want %q and %d", row.text, row.directory, path,
				pathError, line.Call.Access(), row.path, row.access)
		}
	}
	for _, row := range []struct {
		text    string
		written string
		fail    bool
	}{
		{`1 rename("a", "b") = 0`, "/d/b", false},
		{`1 renameat2(AT_FDCWD</d>, "/a", 5</e>, "b", RENAME_NOREPLACE) = 0`, "/e/b", false},
		{`1 linkat(AT_FDCWD</d>, "a", AT_FDCWD</d>, "/t/w\303\251", 0) = 0`, "/t/w\u00e9", false},
		{`1 symlink("/target", "link") = 0`, "/d/link", false},
		{`1 symlinkat("../\9", AT_FDCWD</e>, "link") = 0`, "/e/link", false},
		{`1 rename("a", "\9") = 0`, "", true},
		{`1 unlink("/a") = 0`, "", false},
	} {
		written, writtenError := reader.Line(row.text).Call.Written("/d")
		if written != row.written || (writtenError != nil) != row.fail {
			test.Errorf("%q writes %q (%v), want %q, an error %t", row.text, written, writtenError, row.written,
				row.fail)
		}
	}
	for _, row := range []struct {
		text   string
		child  int
		thread bool
		forked bool
	}{
		{`1 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 7`, 7, false, true},
		{`1 clone(child_stack=0x7f, flags=CLONE_VM|CLONE_THREAD|CLONE_SIGHAND) = 8`, 8, true, true},
		{`1 clone(child_stack=NULL, flags=SIGCHLD) = -1 EAGAIN (Resource temporarily unavailable)`, 0, false, false},
		{`1 stat("/x", 0x7f) = 0`, 0, false, false},
	} {
		child, thread, forked := reader.Line(row.text).Call.Forked()
		if child != row.child || thread != row.thread || forked != row.forked {
			test.Errorf("%q forked %d, thread %t, %t; want %d, %t, %t", row.text, child, thread, forked, row.child,
				row.thread, row.forked)
		}
	}
	for _, row := range []struct {
		text  string
		moved string
		ok    bool
	}{
		{`1 chdir("sub") = 0`, "/d/sub", true},
		{`1 chdir("/abs") = 0`, "/abs", true},
		{`1 chdir("gone") = -1 ENOENT (No such file or directory)`, "", false},
		{`1 fchdir(3</e\303\251>) = 0`, "/e\u00e9", true},
		{`1 stat("/x", 0x7f) = 0`, "", false},
	} {
		moved, ok, movedError := reader.Line(row.text).Call.Moved("/d")
		if moved != row.moved || ok != row.ok || movedError != nil {
			test.Errorf("%q moved to %q, %t; want %q, %t", row.text, moved, ok, row.moved, row.ok)
		}
	}
}

// A call's paths are read exactly as Loom's BPF tracer spells them (ebpftrace.Unquote): an octal escape of one to three
// digits, as it writes the fewest, is its byte, where strconv takes exactly three; and an escape no tracer writes, a
// byte it never writes bare, or a backslash ending a path is the path's error, never its text. Settle's own reading
// keeps such a path's text as it always has. Mutant: Path read with Settle's unescape (the one-digit escape stays
// text).
func TestATraceCallReadsItsPathsExactlyAsTheTracerSpellsThem(test *testing.T) {
	test.Parallel()
	reader := NewTraceReader()
	for _, row := range []struct {
		text string
		path string
		fail bool
	}{
		{`1 openat(AT_FDCWD, "/t/odd\1name", O_RDONLY) = 3`, "/t/odd\x01name", false},
		{`1 openat(AT_FDCWD, "/t/w\303\251.txt", O_RDONLY) = 3`, "/t/w\u00e9.txt", false},
		{`1 openat(AT_FDCWD, "/t/\0011", O_RDONLY) = 3`, "/t/\x011", false},
		{`1 openat(AT_FDCWD, "/t/tab\there", O_RDONLY) = 3`, "/t/tab\there", false},
		{`1 openat(AT_FDCWD</t/\x41>, "b", O_RDONLY) = 3`, "/t/A/b", false},
		{`1 openat(AT_FDCWD, "/t/\9", O_RDONLY) = 3`, "", true},
		{`1 openat(AT_FDCWD, "/t/\400", O_RDONLY) = 3`, "", true},
		{"1 openat(AT_FDCWD, \"/t/\xff\", O_RDONLY) = 3", "", true},
		{`1 openat(AT_FDCWD</t/a<b>, "c", O_RDONLY) = 3`, "", true},
	} {
		path, pathError := reader.Line(row.text).Call.Path("/d")
		if path != row.path || (pathError != nil) != row.fail {
			test.Errorf("%q names %q (%v), want %q, an error %t", row.text, path, pathError, row.path, row.fail)
		}
	}
	if name, _, _ := target("openat", `AT_FDCWD, "/t/odd\1name", O_RDONLY`, "/d"); name != `/t/odd\1name` {
		test.Errorf("Settle's target reads %q, want the escape kept as its text, as it always has", name)
	}
}

// A call says where it landed and what it listed, each path read exactly: an open's returned descriptor decodes to
// the file it reached through every link, none for a file since deleted; a getdents lists its descriptor's directory;
// and a successful exec's line says the file the kernel ran. Mutants: the decoded descriptor left unread (an open
// through a link names no target), and the executed file left unread.
func TestATraceCallSaysWhereItLandedAndWhatItListed(test *testing.T) {
	test.Parallel()
	reader := NewTraceReader()
	for _, row := range []struct {
		text     string
		resolved string
	}{
		{`1 openat(AT_FDCWD, "/t/link", O_RDONLY) = 3</t/target>`, "/t/target"},
		{`1 openat(AT_FDCWD, "/t/gone", O_RDONLY) = 3</t/gone (deleted)>`, ""},
		{`1 openat(AT_FDCWD, "/t/plain", O_RDONLY) = 3`, ""},
	} {
		if resolved, resolvedError := reader.Line(row.text).Call.Resolved(); resolved != row.resolved ||
			resolvedError != nil {
			test.Errorf("%q landed on %q (%v), want %q", row.text, resolved, resolvedError, row.resolved)
		}
	}
	getdents := reader.Line(`1 getdents64(4</t/d\303\251>, 0x7f /* 2 entries */, 32768) = 48`).Call
	listed, isListing, listedError := getdents.Listed()
	if listed != "/t/d\u00e9" || !isListing || listedError != nil || getdents.Access() != TraceListing {
		test.Errorf("the getdents lists %q, %t (%v), want %q", listed, isListing, listedError, "/t/d\u00e9")
	}
	executed := reader.Line(`1 execve("/bin/sh", 0x0, 0x0) = 0 <executed "/usr/bin/dash">`)
	if executed.Executed != "/usr/bin/dash" {
		test.Errorf("the exec ran %q, want /usr/bin/dash", executed.Executed)
	}
	if plain := reader.Line(`1 execve("/bin/sh", 0x0, 0x0) = 0`); plain.Executed != "" {
		test.Errorf("an exec whose line names no file ran %q, want none", plain.Executed)
	}
}
