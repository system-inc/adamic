// Package apple_imports says whether a program's import graph reaches one of Apple's modules (apple/...), parsed from
// its source. It is the first of the two keys a darwin program is known by (Language's rules 5 and 6 on #an8zcp1); the
// second is the compiler's typed platform stop, platform.MissingExitCode, and neither a diagnostic's words nor a path
// grants it. Two readers hold programs to it: the admission delta at a revision, through git, and go/internal/acheck in
// the tree it checks. Each says how a file is found and read; the parse and the walk are this package's alone. The same
// graph says which files a program is loaded from (ProgramFiles), for a product that is built from one to declare.
package apple_imports

import (
	"os"
	"path/filepath"
)

// New is a graph over the files exists says are there, each read by read. Files are slash-separated and relative to
// the tree's root.
func New(exists func(file string) bool, read func(file string) (string, error)) *Graph {
	return &Graph{exists: exists, read: read, imports: map[string][]string{}}
}

// OnDisk is a graph over the regular files of the tree at root.
func OnDisk(root string) *Graph {
	return New(func(file string) bool {
		info, statError := os.Stat(filepath.Join(root, filepath.FromSlash(file)))
		return statError == nil && info.Mode().IsRegular()
	}, func(file string) (string, error) {
		content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		return string(content), readError
	})
}

// ProgramFiles are the files of the tree at root that the program at program is loaded from, by their paths from root:
// the program and every file its relative imports lead to (Graph.Files). A product built from a program declares them,
// so an edit to any moves its key. Both paths are absolute or from the working directory.
func ProgramFiles(root, program string) ([]string, error) {
	absoluteRoot, rootError := filepath.Abs(root)
	if rootError != nil {
		return nil, rootError
	}
	absoluteProgram, programError := filepath.Abs(program)
	if programError != nil {
		return nil, programError
	}
	relative, relativePathError := filepath.Rel(absoluteRoot, absoluteProgram)
	if relativePathError != nil {
		return nil, relativePathError
	}
	return OnDisk(absoluteRoot).Files(filepath.ToSlash(relative))
}
