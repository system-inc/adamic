package main

import "github.com/system-inc/adamic/go/internal/apple_imports"

type revisionImports struct {
	root, revision string
	files          map[string]bool
	graph          *apple_imports.Graph
}

// apple says whether file's import graph at this revision reaches an apple/ module (go/internal/apple_imports).
func (imports *revisionImports) apple(file string) (bool, error) {
	return imports.graph.Reaches(file)
}
