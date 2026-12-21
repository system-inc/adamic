package build_cache

import (
	"testing"
)

// A trace reader takes each line as what it is, joins a call strace split around another thread's lines, and its
// calls say what they name: the path from a decoded directory or the process's own, whether they read it, the child a
// fork made and the directory a chdir moved to. Mutants: a resumed call left unjoined, a thread read as a process, a
// write read as a read.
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
	if resumed.Kind != TraceCalled || resumed.Call.Path("/elsewhere") != "/a/b" || !resumed.Call.Reads() {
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
		reads     bool
	}{
		{`1 stat("c", 0x7f) = 0`, "/d", "/d/c", true},
		{`1 stat("c", 0x7f) = 0`, "", "", true},
		{`1 openat(AT_FDCWD, "/w", O_WRONLY|O_CREAT|O_TRUNC, 0666) = 3`, "/d", "/w", false},
		{`1 openat(AT_FDCWD, "/r", O_RDWR) = 3`, "/d", "/r", true},
		{`1 openat(AT_FDCWD, "/m", O_RDONLY) = -1 ENOENT (No such file or directory)`, "/d", "/m", false},
		{`1 execve("/bin/sh", 0x0, 0x0) = 0 <executed "/usr/bin/dash">`, "/d", "/bin/sh", true},
	} {
		line := reader.Line(row.text)
		if line.Call.Path(row.directory) != row.path || line.Call.Reads() != row.reads {
			test.Errorf("%q in %q names %q and reads %t, want %q and %t", row.text, row.directory,
				line.Call.Path(row.directory), line.Call.Reads(), row.path, row.reads)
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
		moved, ok := reader.Line(row.text).Call.Moved("/d")
		if moved != row.moved || ok != row.ok {
			test.Errorf("%q moved to %q, %t; want %q, %t", row.text, moved, ok, row.moved, row.ok)
		}
	}
}
