package a_check

import (
	"bytes"
	"fmt"
	"go/build"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// The modes git records an entry with that aren't a file's: a symbolic link, and a submodule's commit.
const (
	linkMode    = "120000"
	gitlinkMode = "160000"
)

// commitTree is one commit's tree as the step reads it through git, never from a checkout: each blob's object and
// mode by its path, its Go files by their directory, and which of its directories are packages, each asked once.
type commitTree struct {
	git      renames.Git
	objects  map[string]string
	modes    map[string]string
	goFiles  map[string][]string
	packages map[string]bool
}

// readCommitTree lists commit's tree, recursively. A submodule's commit is no blob of it, and is left out.
func readCommitTree(git renames.Git, commit string) (commitTree, error) {
	tree := commitTree{
		git:      git,
		objects:  map[string]string{},
		modes:    map[string]string{},
		goFiles:  map[string][]string{},
		packages: map[string]bool{},
	}
	output, listError := git(nil, "ls-tree", "-r", "-z", "--full-tree", commit)
	if listError != nil {
		return tree, listError
	}
	for line := range strings.SplitSeq(string(output), "\x00") {
		if line == "" {
			continue
		}
		// `<mode> <type> <object>\t<path>`
		description, entryPath, found := strings.Cut(line, "\t")
		words := strings.Fields(description)
		if !found || len(words) != 3 {
			return tree, fmt.Errorf("git ls-tree printed %q, not a tree entry", line)
		}
		if words[0] == gitlinkMode {
			continue
		}
		tree.objects[entryPath] = words[2]
		tree.modes[entryPath] = words[0]
		// A symbolic link's blob is its target, which no build reads as Go.
		if strings.HasSuffix(entryPath, ".go") && words[0] != linkMode {
			tree.goFiles[path.Dir(entryPath)] = append(tree.goFiles[path.Dir(entryPath)], entryPath)
		}
	}
	return tree, nil
}

// isFileMode says a mode is a file's, plain or executable.
func isFileMode(mode string) bool {
	return mode == "100644" || mode == "100755"
}

// holdsFile says the tree holds a file at file, slash-separated from the root.
func (tree commitTree) holdsFile(file string) bool {
	return isFileMode(tree.modes[file])
}

// readFile is the content of the tree's file at file.
func (tree commitTree) readFile(file string) (string, error) {
	if !tree.holdsFile(file) {
		return "", fmt.Errorf("the tree holds no file at %s", file)
	}
	contents, readError := gate.ReadBlobs(tree.git, []string{tree.objects[file]})
	if readError != nil {
		return "", readError
	}
	content, read := contents[tree.objects[file]]
	if !read {
		return "", fmt.Errorf("git cat-file gave no contents for %s", file)
	}
	return string(content), nil
}

// owned says a Go package of the tree owns file: the package of its directory, or the nearest above it short of the
// root, as reads_lines.NearestPackage finds it and run.py's packageOwner and Plan's coverage own a path. A file a
// package embeds from below it is owned the same way, but for the root's own package: Plan's coverage owns a file the
// root embeds from below it by the root, and here it is outside every package, so a .a the root embeds is checked.
func (tree commitTree) owned(file string) (bool, error) {
	_, isOwned, ownerError := reads_lines.NearestPackage(path.Dir(file), tree.isPackage)
	return isOwned, ownerError
}

// isPackage says whether go list ./... lists directory as a package of the root module on any of
// compiler_census.Platforms, as Plan's coverage decides it (reads_lines.PackageListed), reading only that directory's
// Go files.
func (tree commitTree) isPackage(directory string) (bool, error) {
	if known, asked := tree.packages[directory]; asked {
		return known, nil
	}
	files := tree.goFiles[directory]
	if len(files) == 0 {
		tree.packages[directory] = false
		return false, nil
	}
	objects := make([]string, 0, len(files))
	for _, file := range files {
		objects = append(objects, tree.objects[file])
	}
	contents, readError := gate.ReadBlobs(tree.git, objects)
	if readError != nil {
		return false, readError
	}
	named := map[string][]byte{}
	for _, file := range files {
		content, read := contents[tree.objects[file]]
		if !read {
			return false, fmt.Errorf("git cat-file gave no contents for %s", file)
		}
		named[path.Base(file)] = content
	}
	for _, platform := range compiler_census.Platforms {
		listed, listedError := reads_lines.PackageListed(directoryContext(platform, directory, named), "/", directory,
			tree.holdsModule)
		if listedError != nil {
			return false, listedError
		}
		if listed {
			tree.packages[directory] = true
			return true, nil
		}
	}
	tree.packages[directory] = false
	return false, nil
}

// holdsModule says whether directory holds a go.mod, a module of its own below the root's.
func (tree commitTree) holdsModule(directory string) (bool, error) {
	_, held := tree.objects[path.Join(directory, "go.mod")]
	return held, nil
}

// directoryContext is the build context that reads one directory of a tree for platform, with cgo on, rooted at /:
// the directory holds files, each by its name, and nothing else is there.
func directoryContext(
	platform compiler_census.Platform,
	directory string,
	files map[string][]byte,
) build.Context {
	located := path.Join("/", directory)
	context := build.Default
	context.GOOS = platform.OperatingSystem
	context.GOARCH = platform.Architecture
	context.CgoEnabled = true
	// Paths are the tree's own, rooted at /, so nothing of the machine's `GOROOT` or `GOPATH` is ever under one.
	context.JoinPath = path.Join
	context.IsAbsPath = path.IsAbs
	context.HasSubdir = func(string, string) (string, bool) { return "", false }
	context.IsDir = func(name string) bool { return path.Clean(name) == located }
	context.ReadDir = func(name string) ([]fs.FileInfo, error) {
		if path.Clean(name) != located {
			return nil, fs.ErrNotExist
		}
		var entries []fs.FileInfo
		for _, fileName := range slices.Sorted(maps.Keys(files)) {
			entries = append(entries, directoryEntry{name: fileName, size: int64(len(files[fileName]))})
		}
		return entries, nil
	}
	context.OpenFile = func(name string) (io.ReadCloser, error) {
		content, held := files[path.Base(name)]
		if !held || path.Dir(path.Clean(name)) != located {
			return nil, fs.ErrNotExist
		}
		return io.NopCloser(bytes.NewReader(content)), nil
	}
	return context
}
