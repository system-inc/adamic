package receipts

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
)

// treeLines are the tree the hand-written runs ran on, as git lists it: a mode, an id and a path, and a link's text.
const treeLines = `100644 a1 .gitattributes
100644 b1 go.mod
040000 c1 lib
100644 c2 lib/a.txt
100755 c3 lib/run.sh
040000 c4 lib/deep
100644 c5 lib/deep/b.txt
120000 d1 link.txt lib/a.txt
120000 d2 folder lib/deep
120000 d3 away /etc/hosts
160000 e1 sub
100644 e2 sub/x.txt`

// treeOf is a table of lines, each line edited by edits: an old text and its new one, "" for a line taken out.
func treeOf(test *testing.T, id string, edits ...string) *Table {
	test.Helper()
	lines := treeLines + "\n"
	for index := 0; index < len(edits); index += 2 {
		if edits[index] != "" && !strings.Contains(lines, edits[index]) {
			test.Fatalf("the tree holds no %q", edits[index])
		}
		if edits[index] == "" {
			lines += edits[index+1] + "\n"
			continue
		}
		lines = strings.Replace(lines, edits[index], edits[index+1], 1)
	}
	table := newTable(id)
	for _, line := range strings.Split(lines, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		table.add(fields[2], entry{fields[0], fields[1]})
		if fields[0] == linkMode {
			table.links[fields[2]] = fields[3]
		}
		if fields[0] == submoduleMode {
			table.repositories[fields[2]] = true
		}
	}
	for _, names := range table.names {
		slices.Sort(names)
	}
	return table
}

func asked(kindsAndPaths ...string) Questions {
	questions := Questions{}
	for _, each := range kindsAndPaths {
		kind, path, _ := strings.Cut(each, " ")
		questions[Question{QuestionKind(kind), path}] = true
	}
	return questions
}

// The questions are written sorted, a line each whatever a path holds, and read back as they were. Text that was cut,
// or that holds what this version doesn't write, is an error and never fewer questions. Mutants: a path left unquoted;
// a text not written so taken all the same.
func TestQuestionsReadBackAsTheyWereWritten(test *testing.T) {
	test.Parallel()
	questions := asked("there lib/gone.txt", "content lib/a.txt", "names .", "content a\nthere b", `content "q"`)
	text := questions.Text()
	want := "content \"\\\"q\\\"\"\ncontent \"a\\nthere b\"\ncontent lib/a.txt\nnames .\nthere lib/gone.txt\n"
	if text != want {
		test.Errorf("the questions are written\n%s\nwant\n%s", text, want)
	}
	read, readError := ParseQuestions(text)
	if readError != nil || read.Text() != text || len(read) != len(questions) {
		test.Errorf("they read back as %v (%v)", read, readError)
	}
	for _, broken := range []string{
		text[:len(text)-1], "content b\ncontent a\n", "what a\n", "content\n", "content \"a\n",
	} {
		if _, brokenError := ParseQuestions(broken); brokenError == nil {
			test.Errorf("%q reads as questions", broken)
		}
	}
}

// A receipt matches another tree only where everything it asked is answered as it was: what a file holds and its mode,
// a link's text, a folder's names, all that is below one, and that nothing is where nothing was. A change to what it
// didn't ask leaves it matching. Mutants: a file's mode left out of its answer; a new name in a folder left out; what
// is there now left unasked where nothing was; the answers of a receipt never compared.
func TestAReceiptMatchesOnlyWhereEveryAnswerIsTheSame(test *testing.T) {
	test.Parallel()
	receipt := ReceiptOf(asked("content lib/a.txt", "content lib/run.sh", "content link.txt", "names lib",
		"under lib/deep", "there gone.txt", "there sub"), treeOf(test, "t1"))
	for _, row := range []struct {
		name    string
		edits   []string
		matches bool
	}{
		{"nothing changed", nil, true},
		{"a file it read", []string{"100644 c2 lib/a.txt", "100644 c9 lib/a.txt"}, false},
		{"a file made runnable", []string{"100644 c2 lib/a.txt", "100755 c2 lib/a.txt"}, false},
		{"a file taken out", []string{"100644 c2 lib/a.txt\n", ""}, false},
		{"a link's text", []string{"120000 d1 link.txt", "120000 d9 link.txt"}, false},
		{"a file added where it listed", []string{"", "100644 f1 lib/new.txt"}, false},
		{"a name become a folder", []string{"100755 c3 lib/run.sh", "040000 c3 lib/run.sh"}, false},
		{"a folder it asked whole", []string{"040000 c4 lib/deep", "040000 c9 lib/deep"}, false},
		{"something where nothing was", []string{"", "100644 f1 gone.txt"}, false},
		{"a submodule moved, whose folder it only looked for", []string{"160000 e1 sub", "160000 e9 sub"}, true},
		{"a file it never asked of", []string{"100644 b1 go.mod", "100644 b9 go.mod"}, true},
	} {
		matches, matchError := receipt.Matches(treeOf(test, "t2", row.edits...))
		if matchError != nil || matches != row.matches {
			test.Errorf("%s: it matches %t (%v), want %t", row.name, matches, matchError, row.matches)
		}
	}
	receipt.Questions = receipt.Questions[:len(receipt.Questions)-1]
	if matches, matchError := receipt.Matches(treeOf(test, "t1")); matches || matchError == nil {
		test.Errorf("a receipt whose questions were cut matches %t (%v)", matches, matchError)
	}
}

// What the table answers moves exactly when what git prints does, for each shape and each thing a path can be: a file,
// a runnable one, a link, a folder, a submodule and nothing. So the table may stand for git's own answer. Mutants: a
// submodule answered without its commit; a file's id left out of what is under it.
func TestTheTableMovesExactlyWhenGitsAnswerDoes(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Git("init", "--quiet", "sub")
	inner := gate_fixture.RepositoryAt(test, filepath.Join(repository.Root, "sub"))
	inner.Commit(map[string]string{"x.txt": "one"})
	if linkError := os.Symlink("lib/a.txt", filepath.Join(repository.Root, "link")); linkError != nil {
		test.Fatal(linkError)
	}
	paths := []string{"lib/a.txt", "lib/run.sh", "link", "lib", "sub", "lib/gone.txt"}
	shapes := [][]string{{"ls-files", "-s", "-v", "-z"}, {"ls-files", "--stage", "-z"}}
	for _, path := range paths {
		shapes = append(shapes, []string{"--literal-pathspecs", "ls-files", "-s", "-v", "-z", "--", path})
	}
	open := func(commit string) *Table {
		test.Helper()
		table, tableError := OpenTable(repository.Root, commit, closure.RunCommand)
		if tableError != nil {
			test.Fatal(tableError)
		}
		return table
	}
	table := open(repository.Commit(map[string]string{"lib/a.txt": "one", "lib/run.sh": "run", "other.txt": "one"}))
	if table.Kind("sub/x.txt") != EntryFile || table.Kind("link") != EntryLink || table.links["link"] != "lib/a.txt" {
		test.Fatalf("the table holds %v", table.entries)
	}
	printed := map[int]string{}
	for index, shape := range shapes {
		printed[index] = repository.Git(shape...)
	}
	moved := map[int]int{}
	for _, change := range []struct {
		name string
		make func()
	}{
		{"a file", func() { repository.Commit(map[string]string{"lib/a.txt": "two"}) }},
		{"a mode", func() {
			if modeError := os.Chmod(filepath.Join(repository.Root, "lib", "run.sh"), 0o755); modeError != nil {
				test.Fatal(modeError)
			}
			repository.Commit(nil)
		}},
		{"a link", func() {
			if linkError := os.Symlink("lib/run.sh", filepath.Join(repository.Root, "link2")); linkError != nil {
				test.Fatal(linkError)
			}
			if renameError := os.Rename(filepath.Join(repository.Root, "link2"), filepath.Join(repository.Root,
				"link")); renameError != nil {
				test.Fatal(renameError)
			}
			repository.Commit(nil)
		}},
		{"a submodule", func() { inner.Commit(map[string]string{"x.txt": "two"}); repository.Commit(nil) }},
		{"a file where nothing was", func() { repository.Commit(map[string]string{"lib/gone.txt": "here"}) }},
		{"another file", func() { repository.Commit(map[string]string{"other.txt": "two"}) }},
	} {
		change.make()
		next := open(repository.Git("rev-parse", "HEAD"))
		for index, shape := range shapes {
			questions, isShape := GitQuestions(shape, ".", false)
			if !isShape {
				test.Fatalf("%q is no shape", shape)
			}
			now := repository.Git(shape...)
			answers := answersOf(questions, table) != answersOf(questions, next)
			if answers != (now != printed[index]) {
				test.Errorf("%s: git's answer to %q moved %t, and the table's %t", change.name, shape,
					now != printed[index], answers)
			}
			if now != printed[index] {
				moved[index]++
			}
			printed[index] = now
		}
		table = next
	}
	for index, shape := range shapes {
		if moved[index] == 0 {
			test.Errorf("nothing here moved git's answer to %q, so it's held to nothing", shape)
		}
	}
}

// Only the exact shapes are answered: a flag more, another order, a path that leaves the repository, or a comparison
// that found a change gets no receipt, and neither does a question whose answer is the commit's. Mutant: a command that
// only begins as a shape does taken for it.
func TestOnlyTheExactGitShapesAreAnswered(test *testing.T) {
	test.Parallel()
	literal := "--literal-pathspecs ls-files -s -v -z -- "
	for _, row := range []struct {
		arguments   string
		saidNothing bool
		want        string
		answered    bool
	}{
		{"ls-files -s -v -z", false, "under sub\n", true},
		{"ls-files --recurse-submodules -z", false, "under sub\n", true},
		{literal + "a.txt b", false, "under sub/a.txt\nunder sub/b\n", true},
		{"--literal-pathspecs diff-files --ignore-submodules --name-only -z -- a.txt", true, "", true},
		{"--literal-pathspecs diff-files --ignore-submodules --name-only -z -- a.txt", false, "", false},
		{literal + "../../b", false, "", false},
		{literal + "/etc", false, "", false},
		{strings.TrimSpace(literal), false, "", false},
		{"ls-files -s -v -z --others", false, "", false},
		{"ls-files -v -s -z", false, "", false},
		{"ls-files -s -v -z -- a.txt", false, "", false},
		{"rev-parse HEAD", false, "", false},
		{"status --porcelain", true, "", false},
	} {
		questions, answered := GitQuestions(strings.Fields(row.arguments), "sub", row.saidNothing)
		if answered != row.answered || answered && questions.Text() != row.want {
			test.Errorf("git %s is answered %t by %q, want %t by %q", row.arguments, answered, questions.Text(),
				row.answered, row.want)
		}
	}
}

// ranIn is a trace in the tracer's form of one test binary, pid 201, that go, pid 100, ran in /w/tree/lib, with lines.
func ranIn(test *testing.T, lines string) Recording {
	test.Helper()
	recording, readError := ReadRecording(strings.NewReader(`100 execve("/usr/go/bin/go", 0x0, 0x0) = 0
100 chdir("/w/tree") = 0
100 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 201
201 chdir("/w/tree/lib") = 0
201 execve("/tmp/b/lib.test", 0x0, 0x0) = 0 <executed "/tmp/b/lib.test">
`+lines+`
201 +++ exited with 0 +++
100 +++ exited with 0 +++
`), (&Job{Root: "/w/tree", Table: treeOf(test, "t1")}).LinkAt)
	if readError != nil {
		test.Fatal(readError)
	}
	if len(recording.Runs) != 1 || recording.Runs[0].Folder != "/w/tree/lib" {
		test.Fatalf("the trace holds the runs %v, want lib's", recording.Runs)
	}
	return recording
}

// jobOf is the job recording ran in, its tree treeLines' at /w/tree.
func jobOf(test *testing.T, recording Recording) *Job {
	test.Helper()
	return &Job{
		Root:      "/w/tree",
		Table:     treeOf(test, "t1"),
		Wrote:     recording.Wrote,
		Machine:   []string{"/usr", "/proc"},
		Temporary: []string{"/tmp"},
		Cache:     "/tmp/cache",
		GoCache:   "/tmp/go-build",
	}
}

// refusedBy is each of refusals as its rule and path.
func refusedBy(refusals []Refusal) []string {
	said := []string{}
	for _, refusal := range refusals {
		said = append(said, string(refusal.Rule)+" "+refusal.Path)
	}
	return said
}

// Each thing a run does asks its own question: a read, a look and a run ask what the file holds, a listing asks the
// names, a look that found nothing asks whether something is there now, and one through a link asks the link too. What
// the run made itself asks nothing. Mutants: a failed look passed over, as an audit does; a look at a file taken for a
// question of whether it's there; a link's own text left unasked; a child's reads left out; a `..` after a link taken
// back beside it; a link a `..` came out of left unasked; a pipe taken for a file, read or written; a descriptor just
// opened not known by its number; what it made in a folder of the tree, or through a link, not asking for them.
func TestEachThingARunDoesAsksItsQuestion(test *testing.T) {
	test.Parallel()
	at := func(name string) string { return `AT_FDCWD</w/tree/lib>, "` + name + `"` }
	for _, row := range []struct{ name, lines, want string }{
		{"a read", `201 openat(` + at("a.txt") + `, O_RDONLY|O_CLOEXEC) = 3</w/tree/lib/a.txt>`, "content lib/a.txt\n"},
		{"a look", `201 newfstatat(` + at("a.txt") + `, 0x7f, 0) = 0`, "content lib/a.txt\n"},
		{"a look that found nothing", `201 newfstatat(` + at("gone.txt") + `, 0x7f, 0) = -1 ENOENT (No such file)`,
			"there lib\nthere lib/gone.txt\n"},
		{"a look below a file", `201 openat(` + at("a.txt/b") + `, O_RDONLY) = -1 ENOTDIR (Not a directory)`,
			"there lib\nthere lib/a.txt\n"},
		{"a look below a folder that isn't there",
			`201 newfstatat(` + at("gone/a/b") + `, 0x7f, 0) = -1 ENOENT (No such file)`,
			"there lib\nthere lib/gone\n"},
		{"a look at a folder", `201 newfstatat(` + at("deep") + `, 0x7f, 0) = 0`, "there lib/deep\n"},
		{"a listing", `201 openat(` + at("deep") + `, O_RDONLY|O_DIRECTORY) = 3</w/tree/lib/deep>
201 getdents64(3</w/tree/lib/deep>, 0x7f, 32768) = 80`, "names lib/deep\nthere lib/deep\n"},
		{"a read through a link", `201 openat(` + at("../link.txt") + `, O_RDONLY) = 3</w/tree/lib/a.txt>`,
			"content lib/a.txt\ncontent link.txt\n"},
		{"a read through a linked folder", `201 newfstatat(` + at("../folder/b.txt") + `, 0x7f, 0) = 0`,
			"content folder\ncontent lib/deep/b.txt\n"},
		{"a link looked at itself", `201 newfstatat(` + at("../link.txt") + `, 0x7f, AT_SYMLINK_NOFOLLOW) = 0`,
			"content link.txt\n"},
		{"a child's read, after it moved", `201 clone(child_stack=NULL, flags=SIGCHLD) = 203
203 chdir("/w/tree/lib/deep") = 0
203 execve("/usr/bin/cat", 0x0, 0x0) = 0 <executed "/usr/bin/cat">
203 openat(AT_FDCWD, "b.txt", O_RDONLY) = 3</w/tree/lib/deep/b.txt>`, "content lib/deep/b.txt\nthere lib/deep\n"},
		{"a script it ran", `201 clone(child_stack=NULL, flags=SIGCHLD) = 203
203 execve("/w/tree/lib/run.sh", 0x0, 0x0) = 0 <executed "/w/tree/lib/run.sh">`, "content lib/run.sh\n"},
		{"what it made in a folder of its own", `201 mkdirat(` + at("/tmp/x") + `, 0755) = 0
201 openat(` + at("/tmp/x/a") + `, O_RDWR|O_CREAT|O_EXCL, 0600) = 3</tmp/x/a>
201 openat(` + at("/tmp/x/a") + `, O_RDONLY) = 3</tmp/x/a>
201 newfstatat(` + at("/tmp/x/b") + `, 0x7f, 0) = -1 ENOENT (No such file)`, ""},
		{"what it made in a folder of the tree",
			`201 openat(` + at("deep/new.txt") + `, O_WRONLY|O_CREAT|O_TRUNC, 0644) = 3</w/tree/lib/deep/new.txt>`,
			"there lib/deep\nthere lib/deep/new.txt\n"},
		{"what it made through a linked folder",
			`201 openat(` + at("../folder/new.txt") + `, O_WRONLY|O_CREAT|O_TRUNC, 0644) = 3</w/tree/lib/deep/new.txt>`,
			"content folder\nthere lib/deep\nthere lib/deep/new.txt\n"},
		{"a look into the tree through a link of its own", `201 mkdirat(` + at("/tmp/x") + `, 0755) = 0
201 symlinkat("/w/tree/lib", AT_FDCWD</w/tree/lib>, "/tmp/x/l") = 0
201 newfstatat(` + at("/tmp/x/l/a.txt") + `, 0x7f, 0) = 0`, "content lib/a.txt\n"},
		{"a look at each folder the tree lies in", `201 newfstatat(` + at("/") + `, 0x7f, AT_SYMLINK_NOFOLLOW) = 0
201 newfstatat(` + at("/w") + `, 0x7f, AT_SYMLINK_NOFOLLOW) = 0`, ""},
		{"a look back out of a linked folder", `201 newfstatat(` + at("../folder/../a.txt") + `, 0x7f, 0) = 0`,
			"content folder\ncontent lib/a.txt\n"},
		{"a look back out of a linked folder it moved into", `201 chdir("../folder") = 0
201 newfstatat(AT_FDCWD, "../a.txt", 0x7f, 0) = 0`, "content folder\ncontent lib/a.txt\nthere lib/deep\n"},
		{"a look back out of a link of its own", `201 mkdirat(` + at("/tmp/x") + `, 0755) = 0
201 symlinkat("/w/tree/lib/deep", AT_FDCWD</w/tree/lib>, "/tmp/x/l") = 0
201 newfstatat(` + at("/tmp/x/l/../a.txt") + `, 0x7f, 0) = 0
201 unlinkat(` + at("/tmp/x/l") + `, 0) = 0`, "content lib/a.txt\n"},
		{"the text of a link in /proc", `201 readlinkat(AT_FDCWD, "/proc/self/exe", 0x7f, 4096) = 20
201 readlinkat(AT_FDCWD, "/proc/self/fd/3", 0x7f, 4096) = 20`, ""},
		{"its own input and error output, pipes", `201 openat(AT_FDCWD, "/dev/stdin", O_RDONLY) = 4<pipe:[76]>
201 openat(AT_FDCWD, "/dev/stderr", O_WRONLY|O_CREAT|O_TRUNC, 0666) = 5<pipe:[77]>`, ""},
		{"a log beside it that is written to a pipe", `100 symlinkat("/dev/stderr", AT_FDCWD, "/tmp/log") = 0
100 openat(AT_FDCWD, "/tmp/log", O_WRONLY|O_CREAT|O_APPEND, 0666) = 5<pipe:[77]>`, ""},
		{"its own input, a file", `201 openat(AT_FDCWD, "/dev/stdin", O_RDONLY) = 4</w/tree/lib/a.txt>`,
			"content lib/a.txt\n"},
		{"the mode of a file of its own, by the descriptor it's open at", `201 mkdirat(` + at("/tmp/x") + `, 0755) = 0
201 openat(` + at("/tmp/x/a") + `, O_RDWR|O_CREAT|O_EXCL, 0600) = 3</tmp/x/a>
201 openat(` + at("/tmp/x/a") + `, O_RDONLY|O_NOFOLLOW|O_CLOEXEC|O_PATH) = 4</tmp/x/a>
201 newfstatat(4</tmp/x/a>, "", 0x7f, AT_EMPTY_PATH) = 0
201 chmod("/proc/self/fd/4", 0644) = 0`, ""},
		{"its own program by /proc", `201 newfstatat(AT_FDCWD, "/proc/self/exe", 0x7f, 0) = 0`, ""},
		{"an empty path", `201 newfstatat(` + at("") + `, 0x7f, 0) = -1 ENOENT (No such file)
201 stat("", 0x7f) = -1 ENOENT (No such file)`, ""},
		{"whether its folder is a repository", `201 newfstatat(` + at("../.git") + `, 0x7f, 0) = 0
201 newfstatat(` + at(".git") + `, 0x7f, 0) = -1 ENOENT (No such file)`, "repository lib\n"},
		{"a repository looked for below a file", `201 newfstatat(` + at("a.txt/.git") + `, 0x7f, 0) = -1 ENOTDIR (Not)`,
			"there lib\nthere lib/a.txt\n"},
		{"a submodule's repository", `201 newfstatat(` + at("../sub/.git") + `, 0x7f, 0) = 0`, "repository sub\n"},
	} {
		recording := ranIn(test, row.lines)
		questions, refusals := jobOf(test, recording).Judge(recording.Runs[0])
		if want := "content .gitattributes\n"; len(refusals) > 0 ||
			strings.Replace(questions.Text(), want, "", 1) != row.want || !strings.Contains(questions.Text(), want) {
			test.Errorf("%s asks\n%s\nand is refused by %q, want no refusal, and beside .gitattributes\n%s", row.name,
				questions.Text(), refusedBy(refusals), row.want)
		}
	}
}

// The table follows a path as it is spelled: a `..` after a link comes out of the folder the link leads to, and the
// link is one it went through. Mutant: the path tidied before a link is followed.
func TestAPathIsFollowedAsItIsSpelled(test *testing.T) {
	test.Parallel()
	table := treeOf(test, "t1")
	for _, row := range []struct{ name, at, links, outside string }{
		{"lib/../go.mod", "go.mod", "", ""},
		{"folder/../a.txt", "lib/a.txt", "folder", ""},
		{"folder/../../link.txt", "lib/a.txt", "folder link.txt", ""},
		{"lib/../../go.work", ".", "", "../go.work"},
	} {
		landed := table.Land(row.name, true)
		if landed.at != row.at || strings.Join(landed.links, " ") != row.links || landed.outside != row.outside {
			test.Errorf("%s lands at %q through %q, outside at %q, want %q through %q, outside at %q", row.name,
				landed.at, landed.links, landed.outside, row.at, row.links, row.outside)
		}
	}
}

// A run is its test binary and what that starts, and nothing beside it in the trace. traced asks git for the whole
// repository before its command and again once the tests have ended, to settle what they built. Held as the test's,
// that listing would move with every edit anywhere. Mutant: what starts once a test has ended taken for its run.
func TestWhatSettlesAfterATestIsNoPartOfItsRun(test *testing.T) {
	test.Parallel()
	asksGit := func(pid string) string {
		return `100 clone(child_stack=NULL, flags=SIGCHLD) = ` + pid + `
` + pid + ` execve("/usr/bin/git", 0x0, 0x0) = 0 <executed "/usr/bin/git">
` + pid + ` openat(AT_FDCWD, ".git/index", O_RDONLY) = 3</w/tree/.git/index>
` + pid + ` openat(AT_FDCWD, "lib/deep/b.txt", O_RDONLY) = 3</w/tree/lib/deep/b.txt>
` + pid + ` +++ exited with 0 +++
`
	}
	recording, readError := ReadRecording(strings.NewReader(`100 execve("/tmp/b/traced", 0x0, 0x0) = 0
100 chdir("/w/tree") = 0
`+asksGit("140")+`100 clone(child_stack=NULL, flags=SIGCHLD) = 201
201 chdir("/w/tree/lib") = 0
201 execve("/tmp/b/lib.test", 0x0, 0x0) = 0 <executed "/tmp/b/lib.test">
201 openat(AT_FDCWD, "a.txt", O_RDONLY) = 3</w/tree/lib/a.txt>
201 +++ exited with 0 +++
`+asksGit("300")+`100 openat(AT_FDCWD, "lib", O_RDONLY|O_DIRECTORY) = 3</w/tree/lib>
100 getdents64(3</w/tree/lib>, 0x7f, 32768) = 80
100 +++ exited with 0 +++
`), (&Job{Root: "/w/tree", Table: treeOf(test, "t1")}).LinkAt)
	if readError != nil {
		test.Fatal(readError)
	}
	if len(recording.Runs) != 1 {
		test.Fatalf("the trace holds the runs %v, want lib's alone", recording.Runs)
	}
	questions, refusals := jobOf(test, recording).Judge(recording.Runs[0])
	if want := "content .gitattributes\ncontent lib/a.txt\n"; questions.Text() != want || len(refusals) > 0 {
		test.Errorf("a test beside a settling process asks\n%s\nand is refused by %q, want no refusal, and\n%s",
			questions.Text(), refusedBy(refusals), want)
	}
}

// A receipt asks no less than its run did: where a run would see something else, in another tree or because something
// in its job changed what it saw, its receipt doesn't match or was never given. Each row is one way it could. Mutants:
// a tracked file the run wrote left unsaid; an open that may make a file taken for one that did; what a run moved left
// unsaid; a look that found nothing asked whole, or without the folder it ended in; a folder put in another's place
// left unsaid; a write not followed through the tree's links, or the run's own; a folder never asked whether it's a
// repository; a look, a write, another package's write or a `..` by way of a link in /proc taken for the machine's own,
// where a link of the tree leads there too; a descriptor taken for the file it was opened at after it may be another's.
func TestAReceiptAsksNoLessThanItsRunDid(test *testing.T) {
	test.Parallel()
	at := func(name string) string { return `AT_FDCWD</w/tree/lib>, "` + name + `"` }
	missing := func(name string) string { return `201 openat(` + at(name) + `, O_RDONLY) = -1 ENOENT (No such file)` }
	reads := func(name string) string {
		return `201 openat(` + at(name) + `, O_RDONLY) = 3</w/tree/lib/` + name + `>`
	}
	folder := `201 mkdirat(` + at("/tmp/x") + `, 0755) = 0
`
	pathOf := func(name string) string {
		return `201 openat(` + at(name) + `, O_RDONLY|O_NOFOLLOW|O_CLOEXEC|O_PATH) = 3</w/tree/lib/` + name + `>
`
	}
	mode := `201 chmod("/proc/self/fd/3", 0644) = 0`
	linked := func(job *Job) { job.Table = treeOf(test, "t1", "", "120000 f1 lib/own /proc/self/cwd/..") }
	otherWrote := func(name string) func(job *Job) { return func(job *Job) { job.Wrote[name] = "other.test" } }
	for _, row := range []struct {
		name, lines string
		edits       []string
		change      func(job *Job)
		// want is the refusal, "" for a run that gets a receipt, which then mustn't match the edited tree.
		want string
	}{
		{"a file it read", reads("a.txt"), []string{"100644 c2 lib/a.txt", "100644 c9 lib/a.txt"}, nil, ""},
		{"a file read by an open that may make it",
			`201 openat(` + at("a.txt") + `, O_RDONLY|O_CREAT, 0644) = 3</w/tree/lib/a.txt>`, nil, nil,
			"WroteTracked lib/a.txt"},
		{"a file added to, then read",
			`201 openat(` + at("a.txt") + `, O_WRONLY|O_CREAT|O_APPEND, 0644) = 3</w/tree/lib/a.txt>
` + reads("a.txt"), nil, nil, "WroteTracked lib/a.txt"},
		{"a file moved to its own folder, then read",
			folder + `201 renameat(` + at("a.txt") + `, AT_FDCWD, "/tmp/x/a") = 0
201 openat(AT_FDCWD, "/tmp/x/a", O_RDONLY) = 3</tmp/x/a>`, nil, nil, "WroteTracked lib/a.txt"},
		{"a file removed through its own link", folder + `201 symlinkat("/w/tree/lib", AT_FDCWD, "/tmp/x/l") = 0
201 unlinkat(AT_FDCWD, "/tmp/x/l/a.txt", 0) = 0`, nil, nil, "WroteTracked lib/a.txt"},
		{"a file's second name moved, then written",
			folder + `201 linkat(` + at("a.txt") + `, AT_FDCWD, "/tmp/x/a", 0) = 0
201 renameat(AT_FDCWD, "/tmp/x/a", AT_FDCWD, "/tmp/x/b") = 0
201 openat(AT_FDCWD, "/tmp/x/b", O_WRONLY) = 3</tmp/x/b>`, nil, nil, "WroteTracked lib/a.txt"},
		{"a file outside read by an open that may make it",
			`201 openat(AT_FDCWD, "/srv/me/lock", O_RDONLY|O_CREAT, 0644) = 3</srv/me/lock>`, nil, nil,
			"Outside /srv/me/lock"},
		{"a file outside moved to its own folder",
			folder + `201 renameat(AT_FDCWD, "/srv/me/a", AT_FDCWD, "/tmp/x/a") = 0`,
			nil, nil, "Outside /srv/me/a"},
		{"nothing below a folder that isn't there, now a link to one that holds it", missing("gone/b.txt"),
			[]string{"", "120000 f1 lib/gone deep"}, nil, ""},
		{"nothing below a folder that isn't there, now a file", missing("gone/b.txt"),
			[]string{"", "100644 f1 lib/gone"}, nil, ""},
		{"a move to a folder that isn't there, now there", `201 chdir("gone") = -1 ENOENT (No such file)`,
			[]string{"", "040000 f1 lib/gone"}, nil, ""},
		{"nothing in a folder, now a link to another", missing("deep/none.txt"),
			[]string{"040000 c4 lib/deep", "120000 c4 lib/deep ../sub"}, nil, ""},
		{"nothing below a file, now gone", `201 openat(` + at("a.txt/b") + `, O_RDONLY) = -1 ENOTDIR (Not a directory)`,
			[]string{"100644 c2 lib/a.txt\n", ""}, nil, ""},
		{"nothing below a folder another package made", missing("gone/b.txt"), nil, otherWrote("/w/tree/lib/gone"),
			"SawOtherwise lib/gone/b.txt: the run saw nothing, and the job held something there that git doesn't"},
		{"no repository at a folder, now a submodule", missing("deep/.git"),
			[]string{"040000 c4 lib/deep", "160000 c4 lib/deep"}, nil, ""},
		{"no repository at a folder another package made one in", missing("deep/.git"), nil,
			otherWrote("/w/tree/lib/deep/.git"), "Git lib/deep/.git"},
		{"a file it read, its error output a pipe",
			`201 openat(AT_FDCWD, "/dev/stderr", O_WRONLY|O_CREAT|O_TRUNC, 0666) = 3<pipe:[77]>
` + reads("a.txt"), []string{"100644 c2 lib/a.txt", "100644 c9 lib/a.txt"}, nil, ""},
		{"a file by the folder /proc says it's in",
			`201 newfstatat(AT_FDCWD, "/proc/self/cwd/a.txt", 0x7f, 0) = 0`, nil, nil,
			"ThroughProcess /proc/self/cwd/a.txt"},
		{"a file by the descriptor it's open at", `201 newfstatat(AT_FDCWD, "/dev/fd/3", 0x7f, 0) = 0`, nil, nil,
			"ThroughProcess /dev/fd/3"},
		{"a file beside the folder /proc says it's in",
			`201 newfstatat(AT_FDCWD, "/proc/self/cwd/../go.mod", 0x7f, 0) = 0`, nil, nil,
			"ThroughProcess /proc/self/cwd/.."},
		{"a file removed by the folder /proc says it's in",
			`201 unlinkat(AT_FDCWD, "/proc/self/cwd/a.txt", 0) = 0`, nil, nil,
			"ThroughProcess /proc/self/cwd/a.txt; WroteTracked .gitattributes"},
		{"a file emptied by the descriptor it's open at", `201 truncate("/proc/self/fd/3", 0) = 0`, nil, nil,
			"ThroughProcess /proc/self/fd/3/..; WroteTracked .gitattributes"},
		{"a file written by the descriptor it's open at",
			`201 openat(AT_FDCWD, "/proc/self/fd/3", O_WRONLY|O_TRUNC) = 4</w/tree/lib/a.txt>`, nil, nil,
			"WroteTracked lib/a.txt"},
		{"a file whose mode was changed by the descriptor just opened", pathOf("a.txt") + mode, nil, nil,
			"WroteTracked lib/a.txt"},
		{"one changed by a descriptor opened again", pathOf("a.txt") + pathOf("deep/b.txt") + mode, nil, nil,
			"WroteTracked lib/deep/b.txt"},
		{"one changed by a descriptor opened two calls before",
			pathOf("a.txt") + missing("gone") + "\n" + mode, nil, nil,
			"ThroughProcess /proc/self/fd/3/..; WroteTracked .gitattributes"},
		{"a file by a link of the tree that leads through /proc",
			`201 newfstatat(` + at("own/a.txt") + `, 0x7f, 0) = 0`, nil, linked,
			"ThroughProcess /proc/self/cwd/../a.txt"},
		{"a file removed by a link of the tree that leads through /proc",
			`201 unlinkat(` + at("own/a.txt") + `, 0) = 0`, nil, linked,
			"ThroughProcess /w/tree/lib/own/a.txt; WroteTracked .gitattributes"},
		{"a file another package may have removed by /proc", reads("a.txt"), nil,
			// It may have been any file, so whatever is asked first is refused.
			otherWrote("/proc/self/cwd/a.txt"), "WroteTracked .gitattributes"},
		{"a file another package wrote through a linked folder", reads("deep/b.txt"), nil,
			otherWrote("/w/tree/folder/b.txt"), "WroteTracked lib/deep/b.txt"},
		{"a file in a folder another package put in place", reads("deep/b.txt"), nil, otherWrote("/w/tree/lib/deep"),
			"WroteTracked lib/deep/b.txt"},
	} {
		test.Run(row.name, func(test *testing.T) {
			test.Parallel()
			recording := ranIn(test, row.lines)
			job := jobOf(test, recording)
			if row.change != nil {
				row.change(job)
			}
			questions, refusals := job.Judge(recording.Runs[0])
			if said := strings.Join(refusedBy(refusals), "; "); said != row.want {
				test.Fatalf("it is refused by %q, want %q", said, row.want)
			}
			if row.want != "" {
				return
			}
			receipt := ReceiptOf(questions, job.Table)
			for _, tree := range []*Table{treeOf(test, "t1"), treeOf(test, "t2", row.edits...)} {
				isOwn := reflect.DeepEqual(tree, job.Table)
				if matches, matchError := receipt.Matches(tree); matchError != nil || matches != isOwn {
					test.Errorf("the receipt of\n%s\nmatches %t (%v), on its own tree %t", questions.Text(), matches,
						matchError, isOwn)
				}
			}
		})
	}
}

// A run gets no receipt where the tree can't answer for what it saw, each by its own rule. Mutants: what the run was
// shown never held to the table; an untracked file in a listed folder left unsaid; a file another package wrote left
// unsaid; a look beside the tree's folder left out; an error that says too little taken for nothing there; a file a
// repository doesn't hold in its own folder taken for a question of whether there is a repository.
func TestARunTheTreeCantAnswerForGetsNoReceipt(test *testing.T) {
	test.Parallel()
	open := func(name string) string {
		return `201 openat(AT_FDCWD</w/tree/lib>, "` + name + `", O_RDONLY) = 3<` + name + `>`
	}
	listing := `201 getdents64(3</w/tree/lib>, 0x7f, 32768) = 80`
	for _, row := range []struct {
		name, lines string
		change      func(job *Job)
		want        string
	}{
		{"an untracked file", open("/w/tree/lib/left.txt"), nil, "Untracked lib/left.txt"},
		{"an installed package", open("/w/tree/lib/node_modules/p/i.js"), nil, "NodeModules lib/node_modules/p/i.js"},
		{"a file git holds that wasn't there",
			`201 openat(AT_FDCWD, "a.txt", O_RDONLY) = -1 ENOENT (No such file)`, nil,
			"SawOtherwise lib/a.txt: the run saw nothing, and git holds File"},
		{"nothing where the job then laid a file",
			`201 openat(AT_FDCWD, "late.txt", O_RDONLY) = -1 ENOENT (No such file)`,
			func(job *Job) { job.Untracked = []string{"lib/late.txt"} },
			"SawOtherwise lib/late.txt: the run saw nothing, and the job held something there that git doesn't"},
		{"a file git says is a folder",
			`201 openat(AT_FDCWD, "deep", O_RDONLY|O_DIRECTORY) = -1 ENOTDIR (Not a directory)`, nil,
			"SawOtherwise lib/deep: the run saw no folder, and git holds Folder"},
		{"a listed folder with an untracked file", listing, func(job *Job) { job.Untracked = []string{"lib/left/a"} },
			"ListedUntracked lib/left"},
		{"a listed folder another package wrote in", listing,
			func(job *Job) { job.Wrote["/w/tree/lib/t.tmp"] = "other.test" }, "ListedUntracked lib/t.tmp"},
		{"a file another package wrote", open("/w/tree/lib/a.txt"),
			func(job *Job) { job.Wrote["/w/tree/lib/a.txt"] = "other.test" }, "WroteTracked lib/a.txt"},
		{"a file it wrote itself", `201 openat(AT_FDCWD, "a.txt", O_RDWR) = 3</w/tree/lib/a.txt>`, nil,
			"WroteTracked lib/a.txt"},
		{"a file it wrote by a second name", `201 linkat(AT_FDCWD, "a.txt", AT_FDCWD, "/tmp/second", 0) = 0
201 openat(AT_FDCWD, "/tmp/second", O_WRONLY|O_TRUNC) = 3</tmp/second>`, nil, "WroteTracked lib/a.txt"},
		{"git's own files", open("/w/tree/.git/HEAD"), nil, "Git .git/HEAD"},
		{"one the repository doesn't hold",
			`201 openat(AT_FDCWD, "/w/tree/.git/shallow", O_RDONLY) = -1 ENOENT (No such file)`, nil,
			"Git .git/shallow"},
		{"one a submodule's doesn't hold",
			`201 openat(AT_FDCWD, "/w/tree/sub/.git/shallow", O_RDONLY) = -1 ENOENT (No such file)`, nil,
			"Git sub/.git/shallow"},
		{"a look beside the tree", `201 newfstatat(AT_FDCWD, "/w/go.work", 0x7f, 0) = -1 ENOENT (No such file)`, nil,
			"AboveTree /w/go.work"},
		{"a file of someone else's", open("/srv/me/config"), nil, "Outside /srv/me/config"},
		{"a file in the temporary folder it didn't make", open("/tmp/theirs"), nil, "Outside /tmp/theirs"},
		{"a link out of the tree", open("/w/tree/away"), nil, "Outside /etc/hosts"},
		{"a file it may not read", `201 openat(AT_FDCWD, "a.txt", O_RDONLY) = -1 EACCES (Permission denied)`, nil,
			"Failed lib/a.txt: EACCES from openat"},
		{"a mount", `201 mount("/a", "/b", 0x0, 0x0, 0x0) = 0`, nil, "Moved mount"},
		{"go's build cache", open("/tmp/go-build/aa/b-d"), nil, "GoCache /tmp/go-build/aa/b-d"},
		{"the cache's own", open("/tmp/cache/native-units/u"), nil, "Cache native-units/u"},
	} {
		recording := ranIn(test, row.lines)
		job := jobOf(test, recording)
		if row.change != nil {
			row.change(job)
		}
		_, refusals := job.Judge(recording.Runs[0])
		if said := refusedBy(refusals); !slices.Equal(said, []string{row.want}) {
			test.Errorf("%s is refused by %q, want %q alone", row.name, said, row.want)
		}
	}
}

// A product a run used asks for everything it declares, and for what each product it holds does: its files, its folders
// whole, every module file, and a go build's folders by their names. One that can't be read back, or holds one that
// can't, gives no receipt, and one looked for and not found asks nothing. Mutants: the products it holds left alone; a
// go build's folders left unasked.
func TestAProductAsksForAllItDeclares(test *testing.T) {
	test.Parallel()
	outer, inner, gone := strings.Repeat("1", 64), strings.Repeat("2", 64), strings.Repeat("3", 64)
	used := func(key string) string {
		at := "/tmp/cache/local/" + key + "/out"
		return `201 openat(AT_FDCWD, "` + at + `", O_RDONLY) = 3<` + at + `>`
	}
	compiler := Product{Name: "go build ./sub tool", Files: []string{"sub/x.txt"}, NamesModules: true}
	reader := Product{Name: "reader", Files: []string{"lib/deep", "link.txt"}, Flags: []string{"-O2",
		"product " + compiler.Name + " " + inner}}
	for _, row := range []struct {
		name, lines string
		products    Products
		want        string
		refused     []string
	}{
		{"one that holds another", used(outer), Products{outer: reader, inner: compiler},
			"content .gitattributes\ncontent go.mod\ncontent lib/a.txt\ncontent link.txt\ncontent sub/x.txt\n" +
				"names sub\nunder lib/deep\n", []string{}},
		{"one whose product can't be read back", used(outer), Products{outer: reader}, "",
			[]string{"Product " + inner}},
		{"one no record names", used(gone), nil, "", []string{"Product " + gone}},
		{"one that declares what git doesn't hold", used(outer),
			Products{outer: {Name: "stray", Files: []string{"lib/left"}}}, "",
			[]string{"Product stray declares lib/left, which git doesn't hold"}},
		{"one that wasn't there", `201 newfstatat(AT_FDCWD, "/tmp/cache/local/` + gone + `", 0x7f, 0) = -1 ENOENT (No)`,
			nil, "content .gitattributes\n", []string{}},
	} {
		recording := ranIn(test, row.lines)
		job := jobOf(test, recording)
		job.Products = row.products
		questions, refusals := job.Judge(recording.Runs[0])
		said := refusedBy(refusals)
		if !slices.Equal(said, row.refused) || len(said) == 0 && questions.Text() != row.want {
			test.Errorf("%s asks\n%s\nand is refused by %q, want %q and\n%s", row.name, questions.Text(), said,
				row.refused, row.want)
		}
	}
}

// The records of a cache give back what each product declared, by the key its folder has on the tree it was built on,
// and a record of another tree's gives none. Mutant: a record taken with no product under its key.
func TestAProductsRecordIsReadBackByItsKey(test *testing.T) {
	test.Parallel()
	local := filepath.Join(test.TempDir(), "local")
	// A stand-in for build_cache.Key, which the command hands in: a record's key is what it holds, hashed.
	keyOf := func(record []byte) (string, error) { return fmt.Sprintf("%x", sha256.Sum256(record)), nil }
	records := map[string]string{
		"kept":    `{"Name":"kept","Files":["lib/a.txt"],"Flags":["-O2"],"Toolchain":null,"Modules":null}`,
		"modules": `{"Name":"modules","Files":null,"Flags":null,"Toolchain":null,"Modules":{"Main":"go.mod"}}`,
		"gone":    `{"Name":"gone","Files":null,"Flags":["-O2"],"Toolchain":null,"Modules":null}`,
	}
	want := Products{}
	for name, record := range records {
		// Ignored: this stand-in never fails.
		key, _ := keyOf([]byte(record))
		folder := filepath.Join(local, key)
		if name == "gone" {
			folder = local
		}
		if makeError := os.MkdirAll(folder, 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(filepath.Join(local, name+".json"), []byte(record), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		switch name {
		case "kept":
			want[key] = Product{"kept", []string{"lib/a.txt"}, []string{"-O2"}, false}
		case "modules":
			want[key] = Product{"modules", nil, nil, true}
		}
	}
	products, productsError := ReadProducts(filepath.Dir(local), keyOf)
	if productsError != nil || !reflect.DeepEqual(products, want) {
		test.Fatalf("the cache gives back %v (%v), want %v", products, productsError, want)
	}
}

// A recording that lost anything, or leaves anything unsaid about the tree, gives no run a receipt. Mutant: a trace cut
// short taken for whole.
func TestARecordingThatIsntWholeGivesNoReceipt(test *testing.T) {
	test.Parallel()
	whole := audit_reads.Trace{Unplaced: []audit_reads.UnplacedRead{{Pid: 9, Path: "/usr/lib/a.so"}}}
	if refusal, isBroken := NotWhole(whole, "/w/tree"); isBroken {
		test.Errorf("a whole recording is refused: %v", refusal)
	}
	for name, trace := range map[string]audit_reads.Trace{
		"lost":     {Losses: []string{"12 records"}},
		"doubted":  {Doubts: []string{"cut short"}},
		"unread":   {Unread: []audit_reads.UnreadLine{{Number: 3, Text: "what"}}},
		"unplaced": {Unplaced: []audit_reads.UnplacedRead{{Pid: 9, Path: "/w/tree/lib/a.txt"}}},
	} {
		if refusal, isBroken := NotWhole(trace, "/w/tree"); !isBroken || refusal.Rule != RuleNotWhole {
			test.Errorf("a recording that %s something is refused by %v, %t", name, refusal, isBroken)
		}
	}
}
