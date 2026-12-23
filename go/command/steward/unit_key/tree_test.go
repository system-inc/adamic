package unit_key

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/gate/gate_fixture"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// The objects the canned index lines name. A gitlink's object is the commit a submodule is pinned at, which no object
// store of the test holds.
const (
	treeTestBlob   = "0123456789abcdef0123456789abcdef01234567"
	treeTestCommit = "89abcdef0123456789abcdef0123456789abcdef"
)

// The commands OpenTree runs, as a canned runner is keyed by them.
const (
	treeStatusCommand = "git status --porcelain=v1 -z --untracked-files=no"
	treeIndexCommand  = "git ls-files -s -z"
	treeObjectCommand = "git rev-parse --verify HEAD^{tree}"
)

// A cannedRunner answers the commands a test names, keyed by `<program> <arguments>`, and refuses any other, so a test
// says every command it expects. It records the directory each command ran in.
type cannedRunner struct {
	answers     map[string]string
	failures    map[string]error
	directories []string
}

func (canned *cannedRunner) run(directory string, name string, arguments ...string) ([]byte, error) {
	canned.directories = append(canned.directories, directory)
	command := name + " " + strings.Join(arguments, " ")
	if failure, failed := canned.failures[command]; failed {
		return nil, failure
	}
	answer, held := canned.answers[command]
	if !held {
		return nil, fmt.Errorf("the canned runner holds no answer for %q", command)
	}
	return []byte(answer), nil
}

// treeTestIndexLine is one entry of `git ls-files -s -z` output.
func treeTestIndexLine(mode string, object string, stage string, path string) string {
	return mode + " " + object + " " + stage + "\t" + path + "\x00"
}

// newTreeTestCannedRunner is a runner for a clean checkout whose index prints index.
func newTreeTestCannedRunner(index string) *cannedRunner {
	return &cannedRunner{
		answers: map[string]string{
			treeStatusCommand: "",
			treeIndexCommand:  index,
			treeObjectCommand: treeTestBlob + "\n",
		},
		failures: map[string]error{},
	}
}

// treeTestHash is the hex sha256 of content.
func treeTestHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// writeTreeTestFile writes content at path under root, its directories made first.
func writeTreeTestFile(test *testing.T, root string, path string, content string) {
	test.Helper()
	file := filepath.Join(root, filepath.FromSlash(path))
	if makeError := os.MkdirAll(filepath.Dir(file), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(file, []byte(content), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
}

// linkTreeTestFile makes link a symbolic link to target.
func linkTreeTestFile(test *testing.T, target string, link string) {
	test.Helper()
	if linkError := os.Symlink(target, link); linkError != nil {
		test.Fatal(linkError)
	}
}

// resolveTreeTestDirectory is directory with every symbolic link on the way followed, the spelling a tree names its
// root by (a temporary directory is under a link on some machines).
func resolveTreeTestDirectory(test *testing.T, directory string) string {
	test.Helper()
	resolved, resolveError := filepath.EvalSymlinks(directory)
	if resolveError != nil {
		test.Fatal(resolveError)
	}
	return resolved
}

// newTreeTestRepository is a clean checkout holding every kind of entry a tree values: plain files, an executable, a
// symbolic link and a gitlink.
func newTreeTestRepository(test *testing.T) gate_fixture.Repository {
	test.Helper()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{
		"a.txt":     "alpha\n",
		"dir/b.txt": "beta\n",
		"z.txt":     "zeta\n",
		"run.sh":    "#!/bin/sh\n",
	})
	if chmodError := os.Chmod(filepath.Join(repository.Root, "run.sh"), 0o755); chmodError != nil {
		test.Fatal(chmodError)
	}
	linkTreeTestFile(test, "a.txt", filepath.Join(repository.Root, "link"))
	// The submodule's directory is there and empty, as a checkout that never laid it holds it, so the commit keeps the
	// pin rather than reading the submodule as deleted.
	if makeError := os.MkdirAll(filepath.Join(repository.Root, "sub"), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	repository.Git("update-index", "--add", "--cacheinfo", "160000,"+treeTestCommit+",sub")
	repository.Commit(nil)
	return repository
}

// openTestTree opens the tree of repository's checkout with the real git.
func openTestTree(test *testing.T, repository gate_fixture.Repository) *Tree {
	test.Helper()
	tree, openError := OpenTree(repository.Root, closure.RunCommand)
	if openError != nil {
		test.Fatal(openError)
	}
	return tree
}

func TestAnOpenTreeListsEveryTrackedPathSorted(test *testing.T) {
	test.Parallel()
	tree := openTestTree(test, newTreeTestRepository(test))
	want := []string{"a.txt", "dir/b.txt", "link", "run.sh", "sub", "z.txt"}
	if !slices.Equal(tree.Paths(), want) {
		test.Errorf("paths %q, want %q (a gitlink's own path and a link's among them)", tree.Paths(), want)
	}
}

// Git prints its index in byte order, which is also the order sorted here, so the order is held against a git that
// printed the paths in another.
func TestAnOpenTreeSortsPathsWhateverOrderGitPrintedThem(test *testing.T) {
	test.Parallel()
	index := treeTestIndexLine("100644", treeTestBlob, "0", "z.txt") +
		treeTestIndexLine("100644", treeTestBlob, "0", "a.txt") +
		treeTestIndexLine("100644", treeTestBlob, "0", "m/n.txt") +
		treeTestIndexLine("100644", treeTestBlob, "0", "a/y.txt")
	canned := newTreeTestCannedRunner(index)
	tree, openError := OpenTree(test.TempDir(), canned.run)
	if openError != nil {
		test.Fatal(openError)
	}
	want := []string{"a.txt", "a/y.txt", "m/n.txt", "z.txt"}
	if !slices.Equal(tree.Paths(), want) {
		test.Errorf("paths %q, want %q", tree.Paths(), want)
	}
}

func TestAnOpenTreeNamesItsRootWithEveryLinkFollowed(test *testing.T) {
	test.Parallel()
	repository := newTreeTestRepository(test)
	linked := filepath.Join(resolveTreeTestDirectory(test, test.TempDir()), "checkout")
	linkTreeTestFile(test, repository.Root, linked)
	tree, openError := OpenTree(linked, closure.RunCommand)
	if openError != nil {
		test.Fatal(openError)
	}
	want := resolveTreeTestDirectory(test, repository.Root)
	if tree.Root() != want {
		test.Errorf("root %q, want %q, the checkout the link leads to", tree.Root(), want)
	}
}

func TestATreesObjectIsTheTreeObjectOfHead(test *testing.T) {
	test.Parallel()
	repository := newTreeTestRepository(test)
	tree := openTestTree(test, repository)
	want := repository.Git("rev-parse", "HEAD^{tree}")
	if len(want) != 40 {
		test.Fatalf("git named the tree object %q, want a full object name", want)
	}
	if tree.Object() != want {
		test.Errorf("object %q, want the tree object of HEAD %q", tree.Object(), want)
	}
}

func TestATreesGitlinksHoldEachSubmodulesCommit(test *testing.T) {
	test.Parallel()
	tree := openTestTree(test, newTreeTestRepository(test))
	want := map[string]string{"sub": treeTestCommit}
	if !maps.Equal(tree.Gitlinks(), want) {
		test.Errorf("gitlinks %v, want %v, and no file among them", tree.Gitlinks(), want)
	}
}

func TestAnOpenTreeRefusesATreeThatIsNotItsCommit(test *testing.T) {
	test.Parallel()
	scenarios := []struct {
		name   string
		change func(test *testing.T, repository gate_fixture.Repository)
	}{
		{"a tracked file edited", func(test *testing.T, repository gate_fixture.Repository) {
			writeTreeTestFile(test, repository.Root, "a.txt", "edited\n")
		}},
		{"a tracked file made executable", func(test *testing.T, repository gate_fixture.Repository) {
			// Not WriteProgram: the mode is the change git has to see, and nothing runs it
			if chmodError := os.Chmod(filepath.Join(repository.Root, "a.txt"), 0o755); chmodError != nil {
				test.Fatal(chmodError)
			}
		}},
		{"a staged change", func(test *testing.T, repository gate_fixture.Repository) {
			writeTreeTestFile(test, repository.Root, "a.txt", "edited\n")
			repository.Git("add", "a.txt")
		}},
		{"a staged new file", func(test *testing.T, repository gate_fixture.Repository) {
			writeTreeTestFile(test, repository.Root, "new.txt", "new\n")
			repository.Git("add", "new.txt")
		}},
		{"a deleted tracked file", func(test *testing.T, repository gate_fixture.Repository) {
			if removeError := os.Remove(filepath.Join(repository.Root, "dir", "b.txt")); removeError != nil {
				test.Fatal(removeError)
			}
		}},
		{"a staged deletion", func(test *testing.T, repository gate_fixture.Repository) {
			repository.Git("rm", "--quiet", "z.txt")
		}},
	}
	for _, scenario := range scenarios {
		test.Run(scenario.name, func(subtest *testing.T) {
			subtest.Parallel()
			repository := newTreeTestRepository(subtest)
			scenario.change(subtest, repository)
			tree, openError := OpenTree(repository.Root, closure.RunCommand)
			if openError == nil {
				subtest.Fatalf(
					"OpenTree opened a tree with %s, which its index doesn't describe: %v",
					scenario.name,
					tree.Paths(),
				)
			}
			if !strings.Contains(openError.Error(), "isn't its commit") {
				subtest.Errorf("error %q, want it to say the tree isn't its commit", openError)
			}
		})
	}
}

func TestAnOpenTreeIgnoresAnUntrackedFile(test *testing.T) {
	test.Parallel()
	repository := newTreeTestRepository(test)
	writeTreeTestFile(test, repository.Root, "scratch.txt", "untracked\n")
	writeTreeTestFile(test, repository.Root, "scratch/inner.txt", "untracked\n")
	tree, openError := OpenTree(repository.Root, closure.RunCommand)
	if openError != nil {
		test.Fatalf("OpenTree refused a tree whose only difference is an untracked file: %v", openError)
	}
	if slices.Contains(tree.Paths(), "scratch.txt") || slices.Contains(tree.Paths(), "scratch/inner.txt") {
		test.Errorf("paths %q hold an untracked file", tree.Paths())
	}
}

func TestAnOpenTreeRefusesAnUnmergedEntry(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{"a.txt": "base\n"})
	base := repository.Git("branch", "--show-current")
	repository.Git("checkout", "--quiet", "-b", "side")
	repository.Commit(map[string]string{"a.txt": "side\n"})
	repository.Git("checkout", "--quiet", base)
	repository.Commit(map[string]string{"a.txt": "main\n"})
	// The merge conflicts, so git exits with an error and leaves a.txt unmerged in the index. The error is the setup
	// working, so it is not read.
	merge := toolchain.GitCommandIn(repository.Root, "merge", "--no-edit", "side")
	merge.Env = append(merge.Env, "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid")
	// A merge that conflicts exits non-zero, which is the case under test.
	if mergeError := merge.Run(); mergeError == nil {
		test.Fatal("the merge was clean, so the fixture isn't the case under test")
	}
	if unmerged := repository.Git("ls-files", "--unmerged"); unmerged == "" {
		test.Fatal("the merge left no unmerged entry, so the fixture isn't the case under test")
	}
	if _, openError := OpenTree(repository.Root, closure.RunCommand); openError == nil {
		test.Error("OpenTree opened a tree with an unmerged entry")
	}
}

// Git's status already says an unmerged tree isn't its commit, so the index's own stage is held against a git that
// printed a clean status beside a staged entry.
func TestAnOpenTreeRefusesAnIndexEntryAtAHigherStage(test *testing.T) {
	test.Parallel()
	index := treeTestIndexLine("100644", treeTestBlob, "0", "a.txt") +
		treeTestIndexLine("100644", treeTestBlob, "2", "conflict.txt")
	canned := newTreeTestCannedRunner(index)
	_, openError := OpenTree(test.TempDir(), canned.run)
	if openError == nil {
		test.Fatal("OpenTree opened a tree with an entry at stage 2")
	}
	if !strings.Contains(openError.Error(), "conflict.txt is unmerged") {
		test.Errorf("error %q, want it to name conflict.txt as unmerged", openError)
	}
}

func TestAnOpenTreeRefusesAnIndexLineItCannotRead(test *testing.T) {
	test.Parallel()
	canned := newTreeTestCannedRunner("this is not an index entry\x00")
	_, openError := OpenTree(test.TempDir(), canned.run)
	if openError == nil {
		test.Fatal("OpenTree opened a tree whose index line it can't read")
	}
	if !strings.Contains(openError.Error(), "no index entry") {
		test.Errorf("error %q, want it to say the line is no index entry", openError)
	}
}

func TestAnOpenTreeRefusesAGitThatFails(test *testing.T) {
	test.Parallel()
	scenarios := []struct {
		command string
		want    string
	}{
		{treeStatusCommand, "the tree's status"},
		{treeIndexCommand, "the tree's index"},
		{treeObjectCommand, "the tree's git tree object"},
	}
	for _, scenario := range scenarios {
		test.Run(scenario.command, func(subtest *testing.T) {
			subtest.Parallel()
			canned := newTreeTestCannedRunner(treeTestIndexLine("100644", treeTestBlob, "0", "a.txt"))
			canned.failures[scenario.command] = errors.New("git says no")
			_, openError := OpenTree(subtest.TempDir(), canned.run)
			if openError == nil {
				subtest.Fatalf("OpenTree opened a tree when %q failed", scenario.command)
			}
			if !strings.Contains(openError.Error(), scenario.want) ||
				!errors.Is(openError, canned.failures[scenario.command]) {
				subtest.Errorf("error %q, want it to say %q and wrap git's own", openError, scenario.want)
			}
		})
	}
}

func TestAnOpenTreeRefusesARepositoryWithNoCommit(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	_, openError := OpenTree(repository.Root, closure.RunCommand)
	if openError == nil {
		test.Error("OpenTree opened a repository with no commit, which has no tree object to name")
	}
}

func TestAValueOfATrackedFileIsItsModeAndBlobId(test *testing.T) {
	test.Parallel()
	repository := newTreeTestRepository(test)
	tree := openTestTree(test, repository)
	scenarios := []struct {
		path string
		mode string
	}{
		{"a.txt", "100644"},
		{"dir/b.txt", "100644"},
		{"run.sh", "100755"},
		{"link", "120000"},
	}
	for _, scenario := range scenarios {
		want := "git " + scenario.mode + " " + repository.Git("rev-parse", "HEAD:"+scenario.path)
		file := filepath.Join(tree.Root(), filepath.FromSlash(scenario.path))
		value, valueError := tree.Value(file)
		if valueError != nil {
			test.Fatal(valueError)
		}
		if value != want {
			test.Errorf("value of %s %q, want %q", scenario.path, value, want)
		}
		byPath, pathError := tree.PathValue(scenario.path)
		if pathError != nil {
			test.Fatal(pathError)
		}
		if byPath != value {
			test.Errorf("PathValue(%q) %q, want the file's own value %q", scenario.path, byPath, value)
		}
	}
}

func TestAValueMovesWhenAFileIsMadeExecutable(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{"tool.sh": "echo tool\n"})
	blob := repository.Git("rev-parse", "HEAD:tool.sh")
	before, beforeError := openTestTree(test, repository).PathValue("tool.sh")
	if beforeError != nil {
		test.Fatal(beforeError)
	}
	if chmodError := os.Chmod(filepath.Join(repository.Root, "tool.sh"), 0o755); chmodError != nil {
		test.Fatal(chmodError)
	}
	repository.Commit(nil)
	if changed := repository.Git("rev-parse", "HEAD:tool.sh"); changed != blob {
		test.Fatalf(
			"the mode change moved the blob to %s from %s, so the fixture changed more than the mode",
			changed,
			blob,
		)
	}
	after, afterError := openTestTree(test, repository).PathValue("tool.sh")
	if afterError != nil {
		test.Fatal(afterError)
	}
	if before != "git 100644 "+blob || after != "git 100755 "+blob {
		test.Errorf(
			"values %q before and %q after, want the same blob %s under modes 100644 and 100755",
			before,
			after,
			blob,
		)
	}
}

func TestAValueOfAFileTheIndexDoesNotHoldIsAHashOfItsBytes(test *testing.T) {
	test.Parallel()
	repository := newTreeTestRepository(test)
	tree := openTestTree(test, repository)
	outside := resolveTreeTestDirectory(test, test.TempDir())
	// The outside file shares a tracked file's name and bytes, so only its place outside the root says it isn't the
	// tracked one.
	writeTreeTestFile(test, repository.Root, "untracked.txt", "fresh\n")
	writeTreeTestFile(test, outside, "a.txt", "alpha\n")
	writeTreeTestFile(test, outside, "module/mod.go", "package mod\n")
	scenarios := []struct {
		name    string
		file    string
		content string
	}{
		{"an untracked file inside the root", filepath.Join(tree.Root(), "untracked.txt"), "fresh\n"},
		{"a file outside the root named as a tracked one", filepath.Join(outside, "a.txt"), "alpha\n"},
		{"a file outside the root", filepath.Join(outside, "module", "mod.go"), "package mod\n"},
	}
	for _, scenario := range scenarios {
		value, valueError := tree.Value(scenario.file)
		if valueError != nil {
			test.Fatal(valueError)
		}
		if want := "sha256 " + treeTestHash(scenario.content); value != want {
			test.Errorf("value of %s %q, want %q", scenario.name, value, want)
		}
	}
}

func TestAValueOfASymlinkTheIndexDoesNotHoldIsItsTarget(test *testing.T) {
	test.Parallel()
	repository := newTreeTestRepository(test)
	tree := openTestTree(test, repository)
	outside := resolveTreeTestDirectory(test, test.TempDir())
	// The first link leads nowhere and the second to a file whose bytes differ from its target's name, so a value that
	// followed a link would be an error or a hash.
	linkTreeTestFile(test, "no-such-file", filepath.Join(tree.Root(), "dangling"))
	linkTreeTestFile(test, "a.txt", filepath.Join(tree.Root(), "to-a"))
	linkTreeTestFile(test, "../elsewhere", filepath.Join(outside, "away"))
	scenarios := []struct {
		file string
		want string
	}{
		{filepath.Join(tree.Root(), "dangling"), "symlink no-such-file"},
		{filepath.Join(tree.Root(), "to-a"), "symlink a.txt"},
		{filepath.Join(outside, "away"), "symlink ../elsewhere"},
	}
	for _, scenario := range scenarios {
		value, valueError := tree.Value(scenario.file)
		if valueError != nil {
			test.Fatalf("value of %s: %v", scenario.file, valueError)
		}
		if value != scenario.want {
			test.Errorf("value of %s %q, want %q", scenario.file, value, scenario.want)
		}
	}
}

func TestAValueOfAMissingFileIsAnErrorNamingIt(test *testing.T) {
	test.Parallel()
	tree := openTestTree(test, newTreeTestRepository(test))
	missing := filepath.Join(tree.Root(), "nothing-here.txt")
	value, valueError := tree.Value(missing)
	if valueError == nil {
		test.Fatalf("value of a file that isn't there %q, want an error", value)
	}
	if !strings.Contains(valueError.Error(), "nothing-here.txt") {
		test.Errorf("error %q, want it to name the file", valueError)
	}
}

func TestAGitlinksPathIsNeitherTrackedNorValuedAsAnEntry(test *testing.T) {
	test.Parallel()
	tree := openTestTree(test, newTreeTestRepository(test))
	gitlink := filepath.Join(tree.Root(), "sub")
	tracked, trackedError := tree.Tracked(gitlink)
	if trackedError != nil {
		test.Fatal(trackedError)
	}
	if tracked {
		test.Error("the tree tracks the gitlink's path as a file")
	}
	// What the path holds on disk is a directory, so its value is an error or a hash of bytes, never the index entry
	// "git 160000 <commit>" that would stand for a file the key can't see inside.
	if value, valueError := tree.Value(gitlink); valueError == nil && strings.HasPrefix(value, "git ") {
		test.Errorf("value of the gitlink's path %q, want no index entry", value)
	}
}

func TestATreeTracksOnlyTheIndexsFilesInsideTheRoot(test *testing.T) {
	test.Parallel()
	repository := newTreeTestRepository(test)
	tree := openTestTree(test, repository)
	outside := resolveTreeTestDirectory(test, test.TempDir())
	writeTreeTestFile(test, repository.Root, "untracked.txt", "fresh\n")
	writeTreeTestFile(test, outside, "a.txt", "alpha\n")
	scenarios := []struct {
		name string
		file string
		want bool
	}{
		{"a tracked file", filepath.Join(tree.Root(), "a.txt"), true},
		{"a tracked file in a directory", filepath.Join(tree.Root(), "dir", "b.txt"), true},
		{"a tracked link, which is named by itself", filepath.Join(tree.Root(), "link"), true},
		{"a gitlink's path", filepath.Join(tree.Root(), "sub"), false},
		{"an untracked file", filepath.Join(tree.Root(), "untracked.txt"), false},
		{"a file outside the root with a tracked file's name", filepath.Join(outside, "a.txt"), false},
	}
	for _, scenario := range scenarios {
		tracked, trackedError := tree.Tracked(scenario.file)
		if trackedError != nil {
			test.Fatalf("%s: %v", scenario.name, trackedError)
		}
		if tracked != scenario.want {
			test.Errorf("Tracked for %s is %v, want %v", scenario.name, tracked, scenario.want)
		}
	}
}

func TestARelativeFollowsADirectorysLinksAndSaysWhetherTheFileIsInsideTheRoot(test *testing.T) {
	test.Parallel()
	repository := gate_fixture.NewRepository(test)
	repository.Commit(map[string]string{"real/f.txt": "inside\n", "a.txt": "alpha\n"})
	tree := openTestTree(test, repository)
	root := tree.Root()
	outside := resolveTreeTestDirectory(test, test.TempDir())
	writeTreeTestFile(test, outside, "g.txt", "outside\n")
	// A link inside the root to a directory inside it, one to a directory outside it, one from outside into the root,
	// a link to a file outside that is named as itself, and a directory whose name merely begins with two dots.
	linkTreeTestFile(test, filepath.Join(root, "real"), filepath.Join(root, "alias"))
	linkTreeTestFile(test, outside, filepath.Join(root, "outer"))
	linkTreeTestFile(test, filepath.Join(root, "real"), filepath.Join(outside, "inward"))
	linkTreeTestFile(test, filepath.Join(outside, "g.txt"), filepath.Join(root, "escape"))
	if makeError := os.MkdirAll(filepath.Join(root, "..odd"), 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	scenarios := []struct {
		name         string
		file         string
		wantRelative string
		wantInside   bool
	}{
		{"a file in a directory of the root", filepath.Join(root, "real", "f.txt"), "real/f.txt", true},
		{"a file through a link to a directory inside", filepath.Join(root, "alias", "f.txt"), "real/f.txt", true},
		{"a file through a link to a directory outside", filepath.Join(root, "outer", "g.txt"), "", false},
		{
			"a file through a link from outside into the root",
			filepath.Join(outside, "inward", "f.txt"),
			"real/f.txt",
			true,
		},
		{"a file outside the root", filepath.Join(outside, "g.txt"), "", false},
		{"a link to a file outside, named by itself", filepath.Join(root, "escape"), "escape", true},
		{"a directory whose name begins with two dots", filepath.Join(root, "..odd", "f.txt"), "..odd/f.txt", true},
		{"the root's own parent", filepath.Dir(root), "", false},
		{"a file beside the root", filepath.Join(filepath.Dir(root), "beside.txt"), "", false},
	}
	for _, scenario := range scenarios {
		relative, inside, relativeError := tree.Relative(scenario.file)
		if relativeError != nil {
			test.Fatalf("%s: %v", scenario.name, relativeError)
		}
		if relative != scenario.wantRelative || inside != scenario.wantInside {
			test.Errorf("Relative for %s is (%q, %v), want (%q, %v)", scenario.name, relative, inside,
				scenario.wantRelative, scenario.wantInside)
		}
	}
	if _, _, relativeError := tree.Relative(filepath.Join(root, "no-such-directory", "f.txt")); relativeError == nil {
		test.Error("Relative for a file in a directory that isn't there returned no error")
	}
}
