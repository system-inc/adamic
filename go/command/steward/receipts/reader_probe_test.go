package receipts

import (
	"strings"
	"testing"
)

// TestReaderProbe is a reviewer's probe of #492: each row is something a run saw, and a tree or a job in which it
// would see something else. A row where the receipt still stands is a hole.
func TestReaderProbe(test *testing.T) {
	at := func(name string) string { return `AT_FDCWD</w/tree/lib>, "` + name + `"` }
	for _, row := range []struct {
		name, lines string
		edits       []string
		change      func(job *Job)
	}{
		{"control: a file it read", `201 openat(` + at("a.txt") + `, O_RDONLY) = 3</w/tree/lib/a.txt>`,
			[]string{"100644 c2 lib/a.txt", "100644 c9 lib/a.txt"}, nil},
		{"read by an open that may create", `201 openat(` + at("a.txt") + `, O_RDONLY|O_CREAT, 0644) = 3</w/tree/lib/a.txt>`,
			[]string{"100644 c2 lib/a.txt", "100644 c9 lib/a.txt"}, nil},
		{"appended to, then read", `201 openat(` + at("a.txt") + `, O_WRONLY|O_CREAT|O_APPEND, 0644) = 3</w/tree/lib/a.txt>
201 openat(` + at("a.txt") + `, O_RDONLY) = 3</w/tree/lib/a.txt>`,
			[]string{"100644 c2 lib/a.txt", "100644 c9 lib/a.txt"}, nil},
		{"moved to its own folder, then read", `201 mkdirat(` + at("/tmp/x") + `, 0755) = 0
201 renameat(` + at("a.txt") + `, AT_FDCWD</w/tree/lib>, "/tmp/x/a") = 0
201 openat(` + at("/tmp/x/a") + `, O_RDONLY) = 3</tmp/x/a>`,
			[]string{"100644 c2 lib/a.txt", "100644 c9 lib/a.txt"}, nil},
		{"missing below a folder that isn't there, now a link to one that holds it",
			`201 openat(` + at("gone/b.txt") + `, O_RDONLY) = -1 ENOENT (No such file)`,
			[]string{"", "120000 f1 lib/gone deep"}, nil},
		{"missing below a folder that isn't there, now a file",
			`201 openat(` + at("gone/b.txt") + `, O_RDONLY) = -1 ENOENT (No such file)`,
			[]string{"", "100644 f1 lib/gone"}, nil},
		{"below a file, now gone", `201 openat(` + at("a.txt/b") + `, O_RDONLY) = -1 ENOTDIR (Not a directory)`,
			[]string{"100644 c2 lib/a.txt\n", ""}, nil},
		{"a move to a folder that isn't there, now there", `201 chdir("gone") = -1 ENOENT (No such file)`,
			[]string{"", "040000 f1 lib/gone"}, nil},
		{"no repository at a folder, now a submodule",
			`201 newfstatat(` + at("deep/.git") + `, 0x7f, 0) = -1 ENOENT (No such file)`,
			[]string{"040000 c4 lib/deep", "160000 c4 lib/deep"}, nil},
		{"another package removed it through a linked folder",
			`201 openat(` + at("deep/b.txt") + `, O_RDONLY) = 3</w/tree/lib/deep/b.txt>`, nil,
			func(job *Job) { job.Wrote["/w/tree/folder/b.txt"] = "other.test" }},
		{"another package moved a folder over the one it's in",
			`201 openat(` + at("deep/b.txt") + `, O_RDONLY) = 3</w/tree/lib/deep/b.txt>`, nil,
			func(job *Job) { job.Wrote["/w/tree/lib/deep"] = "other.test" }},
	} {
		recording := ranIn(test, row.lines)
		job := jobOf(test, recording)
		if row.change != nil {
			row.change(job)
		}
		questions, refusals := job.Judge(recording.Runs[0])
		receipt := ReceiptOf(questions, job.Table)
		stands, matchError := receipt.Matches(treeOf(test, "t2", row.edits...))
		if matchError != nil {
			test.Fatal(matchError)
		}
		verdict := "caught"
		if stands && len(refusals) == 0 {
			verdict = "HOLE"
		}
		test.Logf("PROBE %-7s %s: asks %q, refused by %q", verdict, row.name,
			strings.ReplaceAll(questions.Text(), "\n", "; "), refusedBy(refusals))
	}
}
