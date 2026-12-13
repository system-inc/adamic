package plan

import (
	"slices"
	"strings"
	"testing"
)

// changeSizeOf is a change-size.json holding fields, as the gate's own spells it.
func changeSizeOf(fields string) string {
	return "{\"version\": 1" + fields + "}\n"
}

// linesOf is a text of count lines.
func linesOf(count int) string {
	return strings.Repeat("line\n", count)
}

// commitSaying is made's commit of files, its message message.
func commitSaying(made fixture, message string, files map[string]string) string {
	made.test.Helper()
	made.commit(files)
	made.git("commit", "--quiet", "--amend", "--allow-empty", "--message", message)
	return made.git("rev-parse", "HEAD")
}

// The size check names each of the base's bounds a change goes past, files and lines each, a binary file counting
// toward the files with no lines, and a change that says `large: <why>` in one of its commits goes past them as notes
// naming the why. Mutants: a binary file left out of the files, and four files read as the three the bound takes; the
// statement read from the change's oldest commit alone, and the change that says it in its newest is red.
func TestSizeNamesEachBoundAChangeGoesPast(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(map[string]string{
		"go.mod":         goModule,
		changeSizePath:   changeSizeOf(`, "files": 3, "lines": 10`),
		"kept/kept.txt":  linesOf(2),
		"kept/other.txt": linesOf(2),
	})
	files := made.commit(map[string]string{
		"a.txt":      linesOf(1),
		"b.txt":      linesOf(1),
		"c.txt":      linesOf(1),
		"binary.bin": "\x00\x01\x02",
	})
	found, checkError := checkSize(made.judged(base, files))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if got := places(found.reds); !slices.Equal(got, []string{". TooLarge"}) ||
		!strings.HasPrefix(found.reds[0].Message, "the change touches 4 files, past the 3") {
		test.Errorf("four files found %v (%v), want one TooLarge on the files", got, found.reds)
	}

	made.git("checkout", "--quiet", "--detach", base)
	lines := made.commit(map[string]string{"kept/kept.txt": linesOf(12)})
	found, checkError = checkSize(made.judged(base, lines))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if len(found.reds) != 0 {
		test.Errorf("ten lines added found %v, want nothing at the bound of 10", found.reds)
	}
	more := made.commit(map[string]string{"kept/other.txt": linesOf(3)})
	found, checkError = checkSize(made.judged(base, more))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if len(found.reds) != 1 || !strings.HasPrefix(found.reds[0].Message, "the change adds and deletes 11 lines") {
		test.Errorf("eleven lines found %v, want one TooLarge on the lines", found.reds)
	}

	stated := commitSaying(made, "move the folder\n\nlarge: one move, split it and each half breaks\n",
		map[string]string{"d.txt": linesOf(1), "e.txt": linesOf(1), "f.txt": linesOf(1)})
	found, checkError = checkSize(made.judged(base, stated))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if len(found.reds) != 0 || len(found.notes) != 2 {
		test.Fatalf("a change that says large found %v and notes %v, want two notes alone", found.reds, found.notes)
	}
	for _, note := range found.notes {
		if note.Rule != "LargeStated" || !strings.HasSuffix(note.Message, `"one move, split it and each half breaks"`) {
			test.Errorf("the note is %s %q, want LargeStated naming the why", note.Rule, note.Message)
		}
	}
}

// A change is held to the base's bound and never its own: one that raises the bound for itself is still red, one
// whose base holds no change-size.json is bounded by nothing, and a `large:` line with no why says nothing. Mutant:
// the bound read at the candidate, and the change that raised its own passes.
func TestSizeHoldsAChangeToTheBasesBoundNotItsOwn(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(map[string]string{"go.mod": goModule, changeSizePath: changeSizeOf(`, "files": 2`)})
	raised := commitSaying(made, "raise the bound\n\nlarge:\n", map[string]string{
		changeSizePath: changeSizeOf(`, "files": 100`),
		"a.txt":        linesOf(1),
		"b.txt":        linesOf(1),
	})
	found, checkError := checkSize(made.judged(base, raised))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if got := places(found.reds); !slices.Equal(got, []string{". TooLarge"}) {
		test.Errorf("a change that raised its own bound found %v, want TooLarge", got)
	}

	unbounded := newFixture(test)
	unboundedBase := unbounded.commit(map[string]string{"go.mod": goModule})
	wide := unbounded.commit(map[string]string{"a.txt": "a\n", "b.txt": "b\n", "c.txt": "c\n"})
	found, checkError = checkSize(unbounded.judged(unboundedBase, wide))
	if checkError != nil || len(found.reds)+len(found.notes) != 0 {
		test.Errorf("a base with no bound found %v and %v (%v), want nothing", found.reds, found.notes, checkError)
	}
}

// A base whose change-size.json isn't one keeps the check from judging, so it doesn't run, which Plan ends refused,
// never red, even when the candidate mends the file: not JSON, another version, a bound that isn't a positive whole
// number, a field it doesn't know. Mutant: a file that doesn't parse reads as bounding nothing, and the change passes.
func TestSizeCantRunOnABaseBoundThatDoesntParse(test *testing.T) {
	test.Parallel()
	for _, broken := range []string{
		"{\"version\": 1, \"files\": \n",
		"{\"version\": 2, \"files\": 3}\n",
		"{\"version\": 1, \"files\": 0}\n",
		"{\"version\": 1, \"lines\": 1.5}\n",
		"{\"version\": 1, \"files\": 3, \"heavy\": 1000}\n",
		"[]\n",
	} {
		made := newFixture(test)
		base := made.commit(map[string]string{"go.mod": goModule, changeSizePath: broken})
		candidate := made.commit(map[string]string{changeSizePath: changeSizeOf(`, "files": 400`)})
		_, checkError := checkSize(made.judged(base, candidate))
		if checkError == nil || !strings.Contains(checkError.Error(), "doesn't parse") {
			test.Errorf("a base bound of %q ran (%v), want the check not to run", broken, checkError)
		}
	}
	for _, bound := range []struct {
		content string
		want    sizeBound
	}{
		{changeSizeOf(""), sizeBound{}},
		{changeSizeOf(`, "lines": 5000`), sizeBound{lines: 5000}},
		{changeSizeOf(`, "files": 400, "lines": 5000`), sizeBound{files: 400, lines: 5000}},
	} {
		parsed, parseError := parseSizeBound([]byte(bound.content))
		if parseError != nil || parsed != bound.want {
			test.Errorf("%q parsed as %+v (%v), want %+v", bound.content, parsed, parseError, bound.want)
		}
	}
}

// queueMerge is the merge GitHub's merge queue makes of the pull request at head onto base: two parents, its message
// GitHub's "Merge pull request" line and the pull request's title.
func queueMerge(made fixture, base string, head string, title string) string {
	made.test.Helper()
	made.git("checkout", "--quiet", "--detach", base)
	made.git("merge", "--quiet", "--no-ff", "--message", "Merge pull request #7 from system-inc/move\n\n"+title, head)
	return made.git("rev-parse", "HEAD")
}

// On the queue's road the statement is the pull request's own: a `large:` line in one of its commits, under the merge
// the queue makes, passes, and one in the pull request's title alone, which the merge's message carries, states
// nothing. Mutants: merges read too, and the title's large passes; the merge's first parent read alone, and the pull
// request's own commit goes unread.
func TestSizeReadsLargeFromThePullRequestsOwnCommitsUnderTheQueuesMerge(test *testing.T) {
	test.Parallel()
	made := newFixture(test)
	base := made.commit(map[string]string{"go.mod": goModule, changeSizePath: changeSizeOf(`, "files": 2`)})
	moved := map[string]string{"a.txt": linesOf(1), "b.txt": linesOf(1), "c.txt": linesOf(1)}
	stated := commitSaying(made, "move three files\n\nlarge: one move, each half breaks the build\n", moved)
	made.git("checkout", "--quiet", "--detach", base)
	main := made.commit(map[string]string{"main.txt": linesOf(1)})
	merge := queueMerge(made, main, stated, "move three files")
	found, checkError := checkSize(made.judged(main, merge))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if len(found.reds) != 0 || len(found.notes) != 1 || found.notes[0].Rule != "LargeStated" {
		test.Errorf("the pull request's own large found %v and notes %v, want one LargeStated note", found.reds,
			found.notes)
	}

	made.git("checkout", "--quiet", "--detach", base)
	unstated := commitSaying(made, "move three files\n", moved)
	titled := queueMerge(made, main, unstated, "large: one move, said in the title alone")
	found, checkError = checkSize(made.judged(main, titled))
	if checkError != nil {
		test.Fatal(checkError)
	}
	if got := places(found.reds); !slices.Equal(got, []string{". TooLarge"}) {
		test.Errorf("a large in the title alone found %v and notes %v, want TooLarge", got, found.notes)
	}
}
