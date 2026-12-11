// Package apple_imports says whether a program's import graph reaches one of Apple's modules (apple/...), parsed from
// its source. It is the first of the two keys a darwin program is known by (Language's rules 5 and 6 on #an8zcp1); the
// second is the compiler's typed platform stop, platform.MissingExitCode, and neither a diagnostic's words nor a path
// grants it. Two readers hold programs to it: the admission delta at a revision, through git, and go/internal/acheck in
// the tree it checks. Each says how a file is found and read; the parse and the walk are this package's alone.
package apple_imports

// New is a graph over the files exists says are there, each read by read. Files are slash-separated and relative to
// the tree's root.
func New(exists func(file string) bool, read func(file string) (string, error)) *Graph {
	return &Graph{exists: exists, read: read, imports: map[string][]string{}}
}
