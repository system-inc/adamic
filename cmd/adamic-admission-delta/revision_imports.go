package main

import "github.com/system-inc/adamic/internal/apple_imports"

type revisionImports struct {
	root, revision string
	files          map[string]bool
	graph          *apple_imports.Graph
}

// apple says whether file's import graph at this revision reaches an apple/ module (internal/apple_imports).
func (imports *revisionImports) apple(file string) (bool, error) {
	return imports.graph.Reaches(file)
}
