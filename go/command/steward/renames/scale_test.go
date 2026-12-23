package renames

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// largeMove is the size of a move a test builds on disk: files that each move on their own, as the compiler/ and
// testing/ move's 3,530 did, and the text files that name them.
type largeMove struct {
	// moves are files that leave internal/ for compiler/, internal/ itself staying, so each is a move of its own.
	moves int
	// readers are text files of lines that name paths, as many again of them dated records.
	readers int
	// lines is how many lines each reader holds.
	lines int
}

// largeMoveRepository builds a repository on disk whose candidate makes a large move, with readers that name its old
// paths in every shape the listing tells apart, and answers its git, base and candidate. Beside the files that move
// alone, five folders move with their package clauses renamed, so import paths and test anchors are read too.
func largeMoveRepository(test *testing.T, shape largeMove) (Git, string, string) {
	test.Helper()
	directory := test.TempDir()
	git := CommandGit(directory, isolatedEnvironment(test))
	runGit(test, git, nil, "init", "--quiet")
	random := rand.New(rand.NewPCG(19, 3530))
	oldFile := func(index int) string {
		return fmt.Sprintf("internal/area%02d/file%04d.go", index%60, index)
	}
	newFile := func(index int) string {
		return "compiler" + strings.TrimPrefix(oldFile(index), "internal")
	}
	write := func(file string, content string) {
		test.Helper()
		full := filepath.Join(directory, filepath.FromSlash(file))
		if makeError := os.MkdirAll(filepath.Dir(full), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(full, []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	move := func(from string, to string) {
		test.Helper()
		target := filepath.Join(directory, filepath.FromSlash(to))
		if makeError := os.MkdirAll(filepath.Dir(target), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if renameError := os.Rename(filepath.Join(directory, filepath.FromSlash(from)), target); renameError != nil {
			test.Fatal(renameError)
		}
	}
	commit := func(message string) string {
		test.Helper()
		runGit(test, git, nil, "add", "--all")
		runGit(test, git, nil, "-c", "commit.gpgsign=false", "commit", "--quiet", "--no-verify", "-m", message)
		return runGit(test, git, nil, "rev-parse", "HEAD")
	}

	write("go.mod", "module example.com/large\n\ngo 1.27\n")
	write("internal/README.md", "internal holds what stays.\n")
	for index := range shape.moves {
		write(oldFile(index), fmt.Sprintf("package area%02d\n\n// File%04d is one file.\nvar File%04d = %d\n",
			index%60, index, index, index))
	}
	for folder := range 5 {
		write(fmt.Sprintf("pkg/old%d/guard.go", folder), guardSource(fmt.Sprintf("old%d", folder)))
		write(fmt.Sprintf("pkg/old%d/notes.md", folder), fmt.Sprintf("notes %d\n", folder))
	}
	// A line of each shape: prose, an old path standing whole, an old path that is part of a longer name or read at a
	// commit, a new path, a moved folder, its import path, and two old paths at once.
	line := func() string {
		index := random.IntN(shape.moves)
		folder := random.IntN(5)
		switch random.IntN(12) {
		case 0:
			return "go test ./" + oldFile(index)
		case 1:
			return "see " + oldFile(index) + ". It reads " + oldFile(random.IntN(shape.moves)) + " too."
		case 2:
			return "the longer " + oldFile(index) + "2 and x" + oldFile(index) + " name other files"
		case 3:
			return "git show 4d86c305:" + oldFile(index)
		case 4:
			return "now at " + newFile(index)
		case 5:
			return fmt.Sprintf("cd $root/pkg/old%d/ && ls", folder)
		case 6:
			return fmt.Sprintf(`{"example.com/large/pkg/old%d": "guard"}`, folder)
		case 7:
			return "cat " + oldFile(index) + "\r"
		default:
			return fmt.Sprintf("line %d of prose that names no path at all, as most lines don't", random.IntN(1000))
		}
	}
	for reader := range shape.readers {
		var text strings.Builder
		var record strings.Builder
		for range shape.lines {
			text.WriteString(line() + "\n")
			record.WriteString(line() + "\n")
		}
		write(fmt.Sprintf("docs/reader%04d.md", reader), text.String())
		write(fmt.Sprintf("notes/run%04d.log", reader), record.String())
	}
	// A mutant test's anchors, each package's old name and a dot in a string literal.
	var mutants strings.Builder
	mutants.WriteString("package mutants\n\nvar anchors = []string{\n")
	for folder := range 5 {
		fmt.Fprintf(&mutants, "\t\"\\t\\told%d.Capture(command)\\n\",\n", folder)
		fmt.Fprintf(&mutants, "\t`raw\n\told%d.Run(command)`,\n", folder)
	}
	mutants.WriteString("}\n")
	write("pkg/mutants/mutants_test.go", mutants.String())
	// Files at the edges of what counts as text: no newline at the end, a NUL in the first 8000 bytes, which makes a
	// file binary, a NUL past them, which doesn't, and an executable script.
	write("docs/unended.md", "see "+oldFile(1))
	write("docs/binary.dat", "\x00 "+oldFile(2)+"\n")
	write("docs/late-nul.txt", strings.Repeat("x", 8100)+"\x00 "+oldFile(3)+"\nthen "+oldFile(4)+"\n")
	write("scripts/run.sh", "#!/bin/sh\ngo test ./"+oldFile(5)+"\n")
	// Not WriteProgram: git records its mode, and nothing runs it
	if chmodError := os.Chmod(filepath.Join(directory, "scripts", "run.sh"), 0o755); chmodError != nil {
		test.Fatal(chmodError)
	}
	// A link whose target names an old path, and files the diff attribute marks binary and text whatever their bytes.
	if linkError := os.Symlink(oldFile(6), filepath.Join(directory, "docs", "link")); linkError != nil {
		test.Fatal(linkError)
	}
	write(".gitattributes", "docs/marked.txt -diff\ndocs/forced.dat diff\n")
	write("docs/marked.txt", "see "+oldFile(7)+"\n")
	write("docs/forced.dat", "\x00 see "+oldFile(8)+"\n")
	base := commit("base")

	for index := range shape.moves {
		move(oldFile(index), newFile(index))
	}
	for folder := range 5 {
		move(fmt.Sprintf("pkg/old%d", folder), fmt.Sprintf("pkg/new_%d", folder))
		write(fmt.Sprintf("pkg/new_%d/guard.go", folder), guardSource(fmt.Sprintf("new_%d", folder)))
	}
	return git, base, commit("candidate")
}

// countedGit counts each git run by its subcommand, its git cat-file --batch runs, and every blob they are asked for.
type countedGit struct {
	git     Git
	runs    map[string]int
	batches int
	asked   int
}

func (counted *countedGit) run(input []byte, arguments ...string) ([]byte, error) {
	counted.runs[arguments[0]]++
	if slices.Equal(arguments, []string{"cat-file", "--batch"}) {
		counted.batches++
		counted.asked += strings.Count(string(input), "\n")
	}
	return counted.git(input, arguments...)
}

func TestALargeMoveIsListedInOnePassOverTheCandidate(test *testing.T) {
	test.Parallel()
	git, base, candidate := largeMoveRepository(test, largeMove{moves: 3000, readers: 40, lines: 50})
	counted := &countedGit{git: git, runs: map[string]int{}}
	listing, listError := List(counted.run, base, candidate)
	if listError != nil {
		test.Fatal(listError)
	}
	if len(listing.Moves) < 3000 || len(listing.Hits) == 0 || len(listing.RecordHits) == 0 {
		test.Fatalf("%d moves, %d hits and %d record hits, want 3,000 moves or more and hits of both kinds",
			len(listing.Moves), len(listing.Hits), len(listing.RecordHits))
	}
	regular := 0
	for _, entry := range strings.Split(runGit(test, git, nil, "ls-tree", "-r", candidate), "\n") {
		if strings.HasPrefix(entry, "100") {
			regular++
		}
	}
	// One pass: every file asked for at most once, in one run of git cat-file --batch at this size, however many
	// moves there are. git grep -F -f runs each of its patterns over the text in turn, so a run of it is a pass a move.
	if counted.runs["grep"] != 0 {
		test.Errorf("git grep ran %d times, want none: it reads the text once a pattern", counted.runs["grep"])
	}
	if counted.asked > regular {
		test.Errorf("%d blobs asked for, want at most the candidate's %d regular files", counted.asked, regular)
	}
	if counted.batches != 1 {
		test.Errorf("%d git cat-file --batch runs, want 1", counted.batches)
	}
}
