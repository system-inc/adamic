package reads_lines

import (
	"path"
	"strings"
)

// classifier classes the comments of one tree: each directory's graph is read the first time a comment of its asks.
type classifier struct {
	root    string
	goFiles map[string][]string
	graphs  map[string]*referenceGraph
	spelled spelledTests
}

// newClassifier is a classifier of the tree at root whose Go files, repository-relative and outside testdata, are
// names, and whose strings spell the tests spelled.
func newClassifier(root string, names []string, spelled spelledTests) *classifier {
	held := &classifier{
		root:    root,
		goFiles: map[string][]string{},
		graphs:  map[string]*referenceGraph{},
		spelled: spelled,
	}
	for _, name := range names {
		held.goFiles[path.Dir(name)] = append(held.goFiles[path.Dir(name)], name)
	}
	return held
}

// classOf is comment's class: NonTest outside a _test.go file, Unknown for a test file whose directory isn't the
// package its line is written for (a directory the gate builds none of, whose comments are its parent's), and else
// what its directory's graph says of the declaration it sits in.
func (held *classifier) classOf(comment Comment) (Class, error) {
	if !strings.HasSuffix(comment.File, "_test.go") {
		return NonTest, nil
	}
	directory := path.Dir(comment.File)
	if comment.Package != directory {
		return Unknown, nil
	}
	graph, built := held.graphs[directory]
	if !built {
		var graphError error
		graph, graphError = newReferenceGraph(held.root, held.goFiles[directory], held.spelled)
		if graphError != nil {
			return "", graphError
		}
		held.graphs[directory] = graph
	}
	return graph.classAt(comment.File, comment.offset), nil
}
