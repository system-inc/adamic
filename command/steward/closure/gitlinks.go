package closure

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A Gitlink is a submodule the tree pins: its path from the tree's root, the commit it is pinned at, and the url its
// parent's .gitmodules names for it.
type Gitlink struct {
	Path   string `json:"path"`
	Commit string `json:"commit"`
	Url    string `json:"url"`
}

// An indexEntry is one line of `git ls-files -s -z`: a file's or a gitlink's mode, object and path.
type indexEntry struct {
	Mode   string
	Object string
	Path   string
}

// gitlinkMode is the mode git gives a submodule's gitlink, a commit in place of a file.
const gitlinkMode = "160000"

// indexEntryLine is `<mode> <object> <stage>\t<path>`, the form `git ls-files -s` prints each entry in.
var indexEntryLine = regexp.MustCompile(`^([0-7]{6}) ([0-9a-f]{40,64}) ([0-3])\t(.+)$`)

// fullCommit is a commit named in full, as a gitlink and a corpus pin name one.
var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// indexEntries is every entry of the index of the repository at directory, in git's order. An entry at a stage other
// than 0, a conflict's, is refused, since the index then pins nothing at that path.
func indexEntries(directory string, run Runner) ([]indexEntry, error) {
	output, listError := run(directory, "git", "ls-files", "-s", "-z")
	if listError != nil {
		return nil, listError
	}
	entries := []indexEntry{}
	for _, line := range strings.Split(string(output), "\x00") {
		if line == "" {
			continue
		}
		parts := indexEntryLine.FindStringSubmatch(line)
		if parts == nil {
			return nil, fmt.Errorf("git ls-files -s in %s printed %q, no index entry", directory, line)
		}
		if parts[3] != "0" {
			return nil, fmt.Errorf("%s is unmerged in the index of %s", parts[4], directory)
		}
		entries = append(entries, indexEntry{Mode: parts[1], Object: parts[2], Path: parts[4]})
	}
	return entries, nil
}

// readGitlinks is every gitlink of the repository at directory, whose index entries are entries, and of every
// submodule inside it, however deep, each by its path from top, sorted by path. Each submodule must be laid as a
// repository of its own at its pin, since its own gitlinks are in its index and nowhere in its parent's: one laid at
// another commit, or laid without its repository, is refused by name rather than read as holding none.
func readGitlinks(top string, directory string, entries []indexEntry, run Runner) ([]Gitlink, error) {
	pinned := []indexEntry{}
	for _, entry := range entries {
		if entry.Mode == gitlinkMode {
			pinned = append(pinned, entry)
		}
	}
	if len(pinned) == 0 {
		return []Gitlink{}, nil
	}
	prefix, insideError := insideRoot(top, directory)
	if insideError != nil {
		return nil, insideError
	}
	urls, urlsError := submoduleUrls(directory, run)
	if urlsError != nil {
		return nil, urlsError
	}
	gitlinks := []Gitlink{}
	for _, entry := range pinned {
		path := joinedPath(prefix, entry.Path)
		if !fullCommit.MatchString(entry.Object) {
			return nil, fmt.Errorf("the gitlink %s names %q, no commit", path, entry.Object)
		}
		url, named := urls[entry.Path]
		if !named {
			return nil, fmt.Errorf("the gitlink %s at %s has no url in the .gitmodules beside it", path, entry.Object)
		}
		gitlinks = append(gitlinks, Gitlink{Path: path, Commit: entry.Object, Url: url})

		submodule := filepath.Join(directory, filepath.FromSlash(entry.Path))
		if _, statError := os.Lstat(filepath.Join(submodule, ".git")); statError != nil {
			if errors.Is(statError, os.ErrNotExist) {
				return nil, fmt.Errorf("the submodule %s isn't laid as a repository, so the gitlinks it pins can't "+
					"be read", path)
			}
			return nil, statError
		}
		head, headError := run(submodule, "git", "rev-parse", "--verify", "HEAD^{commit}")
		if headError != nil {
			return nil, headError
		}
		if laid := strings.TrimSpace(string(head)); laid != entry.Object {
			return nil, fmt.Errorf("the submodule %s is laid at %s, and the tree pins %s", path, laid, entry.Object)
		}
		inner, innerEntriesError := indexEntries(submodule, run)
		if innerEntriesError != nil {
			return nil, innerEntriesError
		}
		nested, nestedError := readGitlinks(top, submodule, inner, run)
		if nestedError != nil {
			return nil, nestedError
		}
		gitlinks = append(gitlinks, nested...)
	}
	slices.SortFunc(
		gitlinks,
		func(first Gitlink, second Gitlink) int { return strings.Compare(first.Path, second.Path) },
	)
	return gitlinks, nil
}

// submoduleUrls is the url .gitmodules names for each submodule path, in the repository at directory, as git reads
// the file.
func submoduleUrls(directory string, run Runner) (map[string]string, error) {
	if _, statError := os.Lstat(filepath.Join(directory, ".gitmodules")); statError != nil {
		return nil, fmt.Errorf("%s pins submodules and holds no .gitmodules: %w", directory, statError)
	}
	output, configurationError := run(directory, "git", "config", "--file", ".gitmodules", "-z", "--get-regexp",
		`^submodule\..*\.(path|url)$`)
	if configurationError != nil {
		return nil, configurationError
	}
	// Each record is `submodule.<name>.<path or url>\n<value>`, and a name may hold dots, so the key is cut at its end.
	paths, urls := map[string]string{}, map[string]string{}
	for _, record := range bytes.Split(output, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		key, value, cut := strings.Cut(string(record), "\n")
		if !cut {
			return nil, fmt.Errorf("git config read %q in %s/.gitmodules, no key and value", record, directory)
		}
		if name, isPath := strings.CutSuffix(key, ".path"); isPath {
			paths[name] = value
		} else if name, isUrl := strings.CutSuffix(key, ".url"); isUrl {
			urls[name] = value
		}
	}
	byPath := map[string]string{}
	for name, path := range paths {
		url, named := urls[name]
		if !named {
			return nil, fmt.Errorf("%s/.gitmodules names the path %s with no url", directory, path)
		}
		byPath[path] = url
	}
	return byPath, nil
}
