package plan

import (
	"bytes"
	"errors"
	"go/build"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// packagesIn is every package directory of the root module a commit's tree holds, relative to its root, on any of
// compiler_census.Platforms: the directories go list ./... lists on one of them, each decided by
// reads_lines.PackageListed with the platform's `GOOS` and `GOARCH` and cgo on.
//
// The tree is read from git's objects, never a checkout, so the base is listed with no tree laid for it: a base laid
// from git alone lacks its submodule, and go list there can't load a module whose go.mod replaces into
// ./libraries/cohere, while build.ImportDir reads only the directory's Go files.
func packagesIn(git renames.Git, entries []treeEntry) (map[string]bool, error) {
	source := sourceTree{
		files:       map[string][]byte{},
		children:    map[string][]fs.FileInfo{},
		directories: map[string]bool{".": true},
		modules:     map[string]bool{},
	}
	var objects []string
	goDirectories := map[string]bool{}
	for _, entry := range entries {
		if !entry.isBlob() {
			continue
		}
		name := path.Base(entry.path)
		if name == "go.mod" {
			source.modules[path.Dir(entry.path)] = true
		}
		// A symbolic link's blob is its target, which no build reads as Go.
		if !strings.HasSuffix(name, ".go") || entry.mode == "120000" {
			continue
		}
		objects = append(objects, entry.object)
		goDirectories[path.Dir(entry.path)] = true
	}
	contents, readError := gate.ReadBlobs(git, objects)
	if readError != nil {
		return nil, readError
	}
	for _, entry := range entries {
		if !entry.isBlob() || entry.mode == "120000" || !strings.HasSuffix(entry.path, ".go") {
			continue
		}
		content, read := contents[entry.object]
		if !read {
			return nil, errors.New("git cat-file gave no contents for " + entry.path)
		}
		source.add(entry.path, content)
	}
	holdsModule := func(directory string) (bool, error) { return source.modules[directory], nil }
	packages := map[string]bool{}
	for directory := range goDirectories {
		for _, platform := range compiler_census.Platforms {
			listed, listedError := reads_lines.PackageListed(source.context(platform), "/", directory, holdsModule)
			if listedError != nil {
				return nil, listedError
			}
			if listed {
				packages[directory] = true
				break
			}
		}
	}
	return packages, nil
}

// sourceTree is a commit's Go files held in memory, laid out as directories for build.Context to read: each file's
// bytes by its path relative to the root, each directory's entries, every directory, and the directories that hold a
// go.mod.
type sourceTree struct {
	files       map[string][]byte
	children    map[string][]fs.FileInfo
	directories map[string]bool
	modules     map[string]bool
}

// add puts a file into the tree, with every directory above it.
func (source sourceTree) add(name string, content []byte) {
	source.files[name] = content
	child := sourceEntry{name: path.Base(name), size: int64(len(content))}
	for directory := path.Dir(name); ; directory = path.Dir(directory) {
		source.children[directory] = append(source.children[directory], child)
		if source.directories[directory] {
			return
		}
		source.directories[directory] = true
		child = sourceEntry{name: path.Base(directory), directory: true}
	}
}

// context is the build context that reads the tree for platform, with cgo on, rooted at /.
func (source sourceTree) context(platform compiler_census.Platform) build.Context {
	context := build.Default
	context.GOOS = platform.OperatingSystem
	context.GOARCH = platform.Architecture
	context.CgoEnabled = true
	// Paths are the tree's own, rooted at /, so nothing of the machine's `GOROOT` or `GOPATH` is ever under one.
	context.JoinPath = path.Join
	context.IsAbsPath = path.IsAbs
	context.HasSubdir = func(string, string) (string, bool) { return "", false }
	context.IsDir = func(name string) bool { return source.directories[relativeName(name)] }
	context.ReadDir = func(name string) ([]fs.FileInfo, error) {
		if !source.directories[relativeName(name)] {
			return nil, fs.ErrNotExist
		}
		return source.children[relativeName(name)], nil
	}
	context.OpenFile = func(name string) (io.ReadCloser, error) {
		content, held := source.files[relativeName(name)]
		if !held {
			return nil, fs.ErrNotExist
		}
		return io.NopCloser(bytes.NewReader(content)), nil
	}
	return context
}

// relativeName is a path build.Context hands back, rooted at /, relative to the tree's root, "." for the root.
func relativeName(name string) string {
	relative := strings.TrimPrefix(path.Clean(name), "/")
	if relative == "" {
		return "."
	}
	return relative
}
