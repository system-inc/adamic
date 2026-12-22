package unit_key

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/command/steward/closure"
)

// Runner runs the program name (git or go) with arguments in directory and returns what it printed on standard output.
// It is handed in, so a test stands in for both.
type Runner = closure.Runner

// gitlinkMode is the mode git gives a submodule's gitlink, a commit in place of a file.
const gitlinkMode = "160000"

// indexEntryLine is `<mode> <object> <stage>\t<path>`, the form `git ls-files -s` prints each entry in.
var indexEntryLine = regexp.MustCompile(`^([0-7]{6}) ([0-9a-f]{40,64}) ([0-3])\t(.+)$`)

// An indexEntry is a tracked path's mode and object, the two things git says a file is.
type indexEntry struct {
	mode   string
	object string
}

// A Tree is the judged checkout as git's index holds it: every tracked path with its mode and blob id, and the commit
// each submodule is pinned at. It is the one place a file's value is read, so a key never hashes a file the index
// already names.
//
// A file is valued by its index entry, "git <mode> <object>", which is exact because the tree equals its index (Open
// refuses one that doesn't). A file the index doesn't hold is valued by a hash of its bytes, "sha256 <hex>", or by its
// target when it is a link, "symlink <target>": a module's file in go's module cache, a file inside a submodule, and
// one a plan lays beside the tree. The two prefixes keep one kind of value from standing for the other.
type Tree struct {
	root     string
	entries  map[string]indexEntry
	paths    []string
	gitlinks map[string]string
	object   string

	mutex       sync.Mutex
	directories map[string]string
	values      map[string]string
}

// OpenTree reads the checkout at root: its index entries, the git tree object of its commit, and whether any tracked
// file differs from that commit. A tree that isn't its commit, a file modified or deleted or an entry staged, is
// refused, since an index entry names the committed bytes and the working file may hold others. An unmerged entry is
// refused too.
func OpenTree(root string, run Runner) (*Tree, error) {
	absolute, absoluteError := filepath.Abs(root)
	if absoluteError != nil {
		return nil, absoluteError
	}
	resolved, resolveError := filepath.EvalSymlinks(absolute)
	if resolveError != nil {
		return nil, resolveError
	}
	status, statusError := run(resolved, "git", "status", "--porcelain=v1", "-z", "--untracked-files=no")
	if statusError != nil {
		return nil, fmt.Errorf("the tree's status: %w", statusError)
	}
	if changed := strings.TrimRight(string(status), "\x00"); changed != "" {
		first, _, _ := strings.Cut(changed, "\x00")
		return nil, fmt.Errorf(
			"the tree at %s isn't its commit (git status says %q first), so its index names bytes it doesn't hold",
			resolved,
			first,
		)
	}
	listing, listingError := run(resolved, "git", "ls-files", "-s", "-z")
	if listingError != nil {
		return nil, fmt.Errorf("the tree's index: %w", listingError)
	}
	tree := &Tree{
		root:        resolved,
		entries:     map[string]indexEntry{},
		gitlinks:    map[string]string{},
		directories: map[string]string{},
		values:      map[string]string{},
	}
	for _, line := range strings.Split(string(listing), "\x00") {
		if line == "" {
			continue
		}
		parts := indexEntryLine.FindStringSubmatch(line)
		if parts == nil {
			return nil, fmt.Errorf("git ls-files -s printed %q, no index entry", line)
		}
		if parts[3] != "0" {
			return nil, fmt.Errorf("%s is unmerged in the index of %s", parts[4], resolved)
		}
		tree.entries[parts[4]] = indexEntry{mode: parts[1], object: parts[2]}
		tree.paths = append(tree.paths, parts[4])
		if parts[1] == gitlinkMode {
			tree.gitlinks[parts[4]] = parts[2]
		}
	}
	slices.Sort(tree.paths)
	object, objectError := run(resolved, "git", "rev-parse", "--verify", "HEAD^{tree}")
	if objectError != nil {
		return nil, fmt.Errorf("the tree's git tree object: %w", objectError)
	}
	tree.object = strings.TrimSpace(string(object))
	return tree, nil
}

// Root is the checkout's directory, every symbolic link on the way followed.
func (tree *Tree) Root() string {
	return tree.root
}

// Object is the git tree object of the checkout's commit, which hashes every tracked file and every gitlink's commit.
func (tree *Tree) Object() string {
	return tree.object
}

// Paths is every tracked path, a gitlink's own among them, sorted.
func (tree *Tree) Paths() []string {
	return tree.paths
}

// Gitlinks is each submodule's path to the commit the tree pins.
func (tree *Tree) Gitlinks() map[string]string {
	return tree.gitlinks
}

// inSubmodule says directory, a path from the root, is a submodule's or lies in one, where the tree tracks no name.
func (tree *Tree) inSubmodule(directory string) bool {
	for gitlink := range tree.gitlinks {
		if directory == gitlink || strings.HasPrefix(directory, gitlink+"/") {
			return true
		}
	}
	return false
}

// Relative is file, an absolute path, as a path from the root with every link on the way followed, and whether it lies
// inside the root. The file's own name is never followed, so a link is named by itself.
func (tree *Tree) Relative(file string) (string, bool, error) {
	resolved, resolveError := tree.resolved(file)
	if resolveError != nil {
		return "", false, resolveError
	}
	relative, relativeError := filepath.Rel(tree.root, resolved)
	if relativeError != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", false, nil
	}
	return filepath.ToSlash(relative), true, nil
}

// resolved is file with its directory's links followed, asked once a directory.
func (tree *Tree) resolved(file string) (string, error) {
	directory := filepath.Dir(file)
	tree.mutex.Lock()
	followed, asked := tree.directories[directory]
	tree.mutex.Unlock()
	if !asked {
		var followError error
		followed, followError = filepath.EvalSymlinks(directory)
		if followError != nil {
			return "", followError
		}
		tree.mutex.Lock()
		tree.directories[directory] = followed
		tree.mutex.Unlock()
	}
	return filepath.Join(followed, filepath.Base(file)), nil
}

// Tracked says the tree tracks file, an absolute path: an index entry that isn't a gitlink.
func (tree *Tree) Tracked(file string) (bool, error) {
	relative, inside, relativeError := tree.Relative(file)
	if relativeError != nil {
		return false, relativeError
	}
	held, tracked := tree.entries[relative]
	return inside && tracked && held.mode != gitlinkMode, nil
}

// Value is file's value, an absolute path's: its index entry when the tree tracks it, else a hash of what it holds.
func (tree *Tree) Value(file string) (string, error) {
	tree.mutex.Lock()
	value, held := tree.values[file]
	tree.mutex.Unlock()
	if held {
		return value, nil
	}
	relative, inside, relativeError := tree.Relative(file)
	if relativeError != nil {
		return "", relativeError
	}
	if entry, tracked := tree.entries[relative]; inside && tracked && entry.mode != gitlinkMode {
		value = "git " + entry.mode + " " + entry.object
	} else {
		var valueError error
		if value, valueError = contentValue(file); valueError != nil {
			return "", valueError
		}
	}
	tree.mutex.Lock()
	tree.values[file] = value
	tree.mutex.Unlock()
	return value, nil
}

// contentValue is a file the index doesn't hold, by what it holds: "symlink <target>" for a link, which is never
// followed, else "sha256 <hex>" of its bytes.
func contentValue(file string) (string, error) {
	info, lstatError := os.Lstat(file)
	if lstatError != nil {
		return "", lstatError
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, readlinkError := os.Readlink(file)
		if readlinkError != nil {
			return "", readlinkError
		}
		return "symlink " + target, nil
	}
	content, readError := os.ReadFile(file)
	if readError != nil {
		if errors.Is(readError, os.ErrNotExist) {
			return "", fmt.Errorf("%s is named by the key and isn't there: %w", file, readError)
		}
		return "", readError
	}
	sum := sha256.Sum256(content)
	return "sha256 " + hex.EncodeToString(sum[:]), nil
}

// PathValue is a tracked or untracked path's value by its path from the root.
func (tree *Tree) PathValue(relative string) (string, error) {
	return tree.Value(filepath.Join(tree.root, filepath.FromSlash(relative)))
}

// File is the bytes of the file at relative, a path from the root, for module_graph, which reads every file through a
// reader: false when the tree holds no such file. A file the tree tracks is read from the checkout, which equals its
// commit. A file inside a submodule, a path below a gitlink, is read too: the gitlink's commit pins it, as it pins
// every file there, and a workspace's members and the modules it replaces sit in submodules. Any other file the tree
// holds that the index doesn't track is an error, since go reads it and the commit doesn't hold it, so no entry can
// stand for it, and the path of a gitlink itself is no file and an error too.
func (tree *Tree) File(relative string) ([]byte, bool, error) {
	content, readError := os.ReadFile(filepath.Join(tree.root, filepath.FromSlash(relative)))
	if errors.Is(readError, fs.ErrNotExist) {
		return nil, false, nil
	}
	if readError != nil {
		return nil, false, readError
	}
	if entry, tracked := tree.entries[relative]; tracked && entry.mode != gitlinkMode {
		return content, true, nil
	}
	if _, tracked := tree.entries[relative]; !tracked {
		for gitlink := range tree.gitlinks {
			if strings.HasPrefix(relative, gitlink+"/") {
				return content, true, nil
			}
		}
	}
	return nil, false, fmt.Errorf("%s is in the tree and git doesn't track it as a file, and go reads it", relative)
}
