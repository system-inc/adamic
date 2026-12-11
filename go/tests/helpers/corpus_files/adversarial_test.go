package corpus_files

// The independent review's adversarial cases for a source with no .git (#cyasrr4), kept as tests.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

func committingGit(test *testing.T, dir string, arguments ...string) string {
	test.Helper()
	command := toolchain.GitCommand(append([]string{
		"-C",
		dir,
		"-c",
		"user.name=x",
		"-c",
		"user.email=x@x",
		"-c",
		"commit.gpgsign=false",
		"-c",
		"protocol.file.allow=always",
	}, arguments...)...)
	out, combinedOutputError := command.CombinedOutput()
	if combinedOutputError != nil {
		test.Fatalf("git %v: %v %s", arguments, combinedOutputError, out)
	}
	return strings.TrimSpace(string(out))
}

func writeUnder(test *testing.T, root, name, text string) {
	test.Helper()
	writeFile(test, filepath.Join(root, name), text)
}

// Copy a checkout's worktree (minus .git) into dst.
func unpack(test *testing.T, source, destination string) {
	test.Helper()
	walkError := filepath.WalkDir(source, func(walked string, entry os.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativeError := filepath.Rel(source, walked)
		if relativeError != nil {
			return relativeError
		}
		if entry.Name() == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		data, readError := os.ReadFile(walked)
		if readError != nil {
			return readError
		}
		writeUnder(test, destination, relative, string(data))
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
}

// A1: Repository mode, a manifest from an older commit than the tree: a corpus file added since is named, never
// silently dropped from a selection smaller than git's.
func TestAdversarialStaleManifestRepository(test *testing.T) {
	test.Parallel()
	repo := test.TempDir()
	committingGit(test, repo, "init", "-q")
	writeUnder(test, repo, "docs/a.md", "a\n")
	committingGit(test, repo, "add", ".")
	committingGit(test, repo, "commit", "-qm", "1")
	source := test.TempDir()
	if writeError := tracked.Write(repo, source); writeError != nil { // manifest at commit 1
		test.Fatal(writeError)
	}
	writeUnder(test, repo, "docs/b.md", "this one would fail\n")
	committingGit(test, repo, "add", ".")
	committingGit(test, repo, "commit", "-qm", "2")
	unpack(test, repo, source) // tree at commit 2
	viaGit, _, _, selectFilesError := selectFiles(repo, "", []string{"docs"}, []string{"*.md"}, nil)
	if selectFilesError != nil {
		test.Fatal(selectFilesError)
	}
	viaManifest, _, _, selectFilesError := selectFiles(source, "", []string{"docs"}, []string{"*.md"}, nil)
	test.Logf("git: %d files %v", len(viaGit), viaGit)
	test.Logf("stale manifest: %d files %v err=%v", len(viaManifest), viaManifest, selectFilesError)
	if selectFilesError == nil || !strings.Contains(selectFilesError.Error(), "docs/b.md") {
		test.Errorf(
			"a stale manifest passes Repository with %d files where git selects %d",
			len(viaManifest),
			len(viaGit),
		)
	}
}

// A2: Upstream mode: `HEAD` names the pin and matches the parent's gitlink, but files (and the tree) are another
// commit's. The commit object binds them: the listing rebuilds a tree the pinned commit doesn't name.
func TestAdversarialHeadNotBoundToFiles(test *testing.T) {
	test.Parallel()
	sub := test.TempDir()
	committingGit(test, sub, "init", "-q")
	writeUnder(test, sub, "x/a.css", "a{}\n")
	committingGit(test, sub, "add", ".")
	committingGit(test, sub, "commit", "-qm", "1")
	old := committingGit(test, sub, "rev-parse", "HEAD")
	oldFiles := committingGit(test, sub, "ls-tree", "-r", "--full-tree", "HEAD")
	_ = oldFiles
	writeUnder(test, sub, "x/a.css", "b{}\n")
	committingGit(test, sub, "commit", "-qam", "2")
	pin := committingGit(test, sub, "rev-parse", "HEAD")
	parent := test.TempDir()
	committingGit(test, parent, "init", "-q")
	writeUnder(test, parent, "readme", "r\n")
	committingGit(test, parent, "add", ".")
	committingGit(test, parent, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "cohere")
	committingGit(test, parent, "commit", "-qm", "p")
	source := test.TempDir()
	if writeError := tracked.Write(parent, source); writeError != nil {
		test.Fatal(writeError)
	}
	// Replace cohere's files with the old commit's listing and the tree with old content; `HEAD` stays the pin.
	listing, listingError := toolchain.GitCommand("-C", sub, "ls-tree", "-r", "-z", "--full-tree", old).Output()
	if listingError != nil {
		test.Fatal(listingError)
	}
	if writeError := os.WriteFile(filepath.Join(source, ".tracked/cohere/files"), listing, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	writeUnder(test, source, "readme", "r\n")
	writeUnder(test, source, "cohere/x/a.css", "a{}\n")
	files, head, _, selectFilesError := selectFiles(
		filepath.Join(source, "cohere"),
		pin,
		[]string{"x"},
		[]string{"*.css"},
		nil,
	)
	test.Logf("head=%s pin=%s files=%v err=%v", head, pin, files, selectFilesError)
	if selectFilesError == nil || !strings.Contains(selectFilesError.Error(), "aren't that commit's") {
		test.Errorf("Upstream passes on pin %s while the tree and files are commit %s: %v", pin, old, selectFilesError)
	}
}

// A3: an extra file under a root is refused by Upstream, as git status does, and by Repository too, since without
// .git it can't be told from a file a stale manifest left out.
func TestAdversarialUntracked(test *testing.T) {
	test.Parallel()
	repo := test.TempDir()
	committingGit(test, repo, "init", "-q")
	writeUnder(test, repo, "r/a.md", "a\n")
	committingGit(test, repo, "add", ".")
	committingGit(test, repo, "commit", "-qm", "1")
	pin := committingGit(test, repo, "rev-parse", "HEAD")
	source := test.TempDir()
	if writeError := tracked.Write(repo, source); writeError != nil {
		test.Fatal(writeError)
	}
	unpack(test, repo, source)
	writeUnder(test, source, "r/extra.md", "x\n")
	_, _, _, uError := selectFiles(source, pin, []string{"r"}, []string{"*.md"}, nil)
	files, _, _, rError := selectFiles(source, "", []string{"r"}, []string{"*.md"}, nil)
	test.Logf("upstream: %v ; repository: %v %v", uError, files, rError)
	if uError == nil ||
		!strings.Contains(uError.Error(), "r/extra.md") ||
		rError == nil ||
		!strings.Contains(rError.Error(), "r/extra.md") {
		test.Errorf("an extra file passed: upstream %v, repository %v", uError, rError)
	}
}

// A4: broken .git file (worktree pointing nowhere) with a valid manifest present: must not fall back.
func TestAdversarialBrokenGitFile(test *testing.T) {
	test.Parallel()
	repo := test.TempDir()
	committingGit(test, repo, "init", "-q")
	writeUnder(test, repo, "r/a.md", "a\n")
	committingGit(test, repo, "add", ".")
	committingGit(test, repo, "commit", "-qm", "1")
	source := test.TempDir()
	if writeError := tracked.Write(repo, source); writeError != nil {
		test.Fatal(writeError)
	}
	unpack(test, repo, source)
	writeUnder(test, source, ".git", "gitdir: /nonexistent/worktrees/x\n")
	_, _, _, selectFilesError := selectFiles(source, "", []string{"r"}, []string{"*.md"}, nil)
	test.Logf("broken .git: %v", selectFilesError)
	if selectFilesError == nil {
		test.Errorf("broken .git fell back to the manifest")
	}
	// shallow clone answers through git
	shallow := filepath.Join(test.TempDir(), "s")
	committingGit(test, repo, "clone", "-q", "--depth", "1", "file://"+repo, shallow)
	if _, _, _, selectFilesError := selectFiles(
		shallow,
		"",
		[]string{"r"},
		[]string{"*.md"},
		nil,
	); selectFilesError != nil {
		test.Errorf("shallow: %v", selectFilesError)
	}
}
