package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A revision's path is read in whichever layout the revision holds: the new one's path where it is there, its old
// spelling in a revision from before the layout move, and the new path when neither is there. Mutant: revisionPath
// answers path alone, and the old revision's compiler and adaptations are never found.
func TestRevisionPathReadsEitherSideOfTheLayoutMove(test *testing.T) {
	test.Parallel()
	before, after := test.TempDir(), test.TempDir()
	for tree, files := range map[string][]string{
		before: {"command/adamic/main.go", "stage3/apply.py", "oracle/json_types.go"},
		after:  {"go/command/adamic/main.go", "adamic/language/apply.py", "go/tests/oracle/node/json_types.go"},
	} {
		for _, file := range files {
			full := filepath.Join(tree, filepath.FromSlash(file))
			if makeError := os.MkdirAll(filepath.Dir(full), 0o755); makeError != nil {
				test.Fatal(makeError)
			}
			if writeError := os.WriteFile(full, []byte("x\n"), 0o600); writeError != nil {
				test.Fatal(writeError)
			}
		}
	}
	for _, example := range []struct {
		tree string
		path string
		want string
	}{
		{before, "go/command/adamic", "command/adamic"},
		{before, "adamic/language/apply.py", "stage3/apply.py"},
		{before, "go/tests/oracle/node/json_types.go", "oracle/json_types.go"},
		{after, "go/command/adamic", "go/command/adamic"},
		{after, "adamic/language/apply.py", "adamic/language/apply.py"},
		{before, "adamic/language/api", "adamic/language/api"},
	} {
		if got := revisionPath(example.tree, example.path); got != example.want {
			test.Errorf("revisionPath(%s, %s) = %s, want %s", example.tree, example.path, got, example.want)
		}
	}
}

// A path at a commit is read in whichever layout the commit holds: the manifest's generator at tests/admission/ in a
// commit from before the layout move, at go/tests/admission/ after it, and the new path when neither commit holds
// it. Mutant: revisionBlobPath answers path alone, and the base's generator blob is never found.
func TestRevisionBlobPathReadsEitherSideOfTheLayoutMove(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	commit := func(removed string, added string) string {
		if removed != "" {
			if removeError := os.Remove(filepath.Join(root, filepath.FromSlash(removed))); removeError != nil {
				test.Fatal(removeError)
			}
		}
		full := filepath.Join(root, filepath.FromSlash(added))
		if makeError := os.MkdirAll(filepath.Dir(full), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(full, []byte("# generator\n"), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		for _, arguments := range [][]string{{"add", "-A"}, {"commit", "-qm", added}} {
			if _, gitError := git(root, arguments...); gitError != nil {
				test.Fatal(gitError)
			}
		}
		sha, gitError := git(root, "rev-parse", "HEAD")
		if gitError != nil {
			test.Fatal(gitError)
		}
		return sha
	}
	for _, arguments := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@example.invalid"},
		{"config", "user.name", "Test"},
		{"config", "commit.gpgsign", "false"},
	} {
		if _, gitError := git(root, arguments...); gitError != nil {
			test.Fatal(gitError)
		}
	}
	before := commit("", "tests/admission/manifest.py")
	after := commit("tests/admission/manifest.py", "go/tests/admission/manifest.py")
	for _, example := range []struct {
		revision string
		path     string
		want     string
	}{
		{before, "go/tests/admission/manifest.py", "tests/admission/manifest.py"},
		{after, "go/tests/admission/manifest.py", "go/tests/admission/manifest.py"},
		{before, "go/tests/admission/absent.py", "go/tests/admission/absent.py"},
	} {
		if got := revisionBlobPath(root, example.revision, example.path); got != example.want {
			test.Errorf("revisionBlobPath(%s, %s) = %s, want %s", example.revision, example.path, got, example.want)
		}
	}
}
