package main

import (
	"os"
	"path/filepath"
	"strings"
)

// formerLayout is where a revision from before the layout move (#bbx919d) kept what the move put under go/ and
// adamic/language/, each a folder of the new layout and its old spelling. A run across the move lays its base in the
// old layout and its head in the new one.
var formerLayout = [][2]string{
	{"go/command/", "command/"},
	{"go/tests/oracle/node/", "oracle/"},
	{"adamic/language/", "stage3/"},
	{"go/tests/admission/", "tests/admission/"},
}

// revisionPath is path, slash-separated from a revision's root, as the revision laid at tree holds it: path itself when
// the tree holds it, else its spelling in formerLayout when the tree holds that, else path, for the reader to say
// what is missing.
func revisionPath(tree string, path string) string {
	if _, statError := os.Lstat(filepath.Join(tree, filepath.FromSlash(path))); statError == nil {
		return path
	}
	for _, former := range formerLayout {
		inside, found := strings.CutPrefix(path, former[0])
		if !found {
			continue
		}
		if _, statError := os.Lstat(filepath.Join(tree, filepath.FromSlash(former[1]+inside))); statError == nil {
			return former[1] + inside
		}
	}
	return path
}

// revisionBlobPath is path, slash-separated from the root, as the commit revision holds it in the repository at root:
// path itself when revision holds it, else its spelling in formerLayout when revision holds that, else path, for git
// to say what is missing. The manifest's generator is read at the base this way, which before the move held it at
// tests/admission/.
func revisionBlobPath(root string, revision string, path string) string {
	if _, gitError := git(root, "cat-file", "-e", revision+":"+path); gitError == nil {
		return path
	}
	for _, former := range formerLayout {
		inside, found := strings.CutPrefix(path, former[0])
		if !found {
			continue
		}
		if _, gitError := git(root, "cat-file", "-e", revision+":"+former[1]+inside); gitError == nil {
			return former[1] + inside
		}
	}
	return path
}
