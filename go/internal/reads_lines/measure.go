package reads_lines

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/internal/reads_lines/reads_comment"
)

// A scaffold, never landed: what a directory's reference graph says of its test files, for the measure of #0g4eykb's two
// causes.

// A MeasuredFile says why a test file would stay in a consumer's key: a declaration in it that a product test, TestMain,
// an init or a package variable reaches; one only a test whose name a string spells reaches; one nothing reaches; or a
// directory the graph can't place.
type MeasuredFile struct {
	Product  bool
	Spelled  bool
	Unknown  bool
	Unplaced bool
}

// measuredGoFiles are the Go files of names outside testdata, by their directory.
func measuredGoFiles(names []string) map[string][]string {
	byDirectory := map[string][]string{}
	for _, name := range names {
		if strings.HasSuffix(name, ".go") && !slices.Contains(strings.Split(name, "/"), "testdata") {
			byDirectory[path.Dir(name)] = append(byDirectory[path.Dir(name)], name)
		}
	}
	return byDirectory
}

// MeasureTestFiles are the test files of names, a tree's tracked files, each with what keeps it.
func MeasureTestFiles(root string, names []string) (map[string]MeasuredFile, error) {
	byDirectory := measuredGoFiles(names)
	var all []string
	for _, files := range byDirectory {
		all = append(all, files...)
	}
	slices.Sort(all)
	spelled, spelledError := spelledTestsIn(root, all)
	if spelledError != nil {
		return nil, spelledError
	}
	measured := map[string]MeasuredFile{}
	for _, files := range byDirectory {
		with, withError := newReferenceGraph(root, files, spelled)
		if withError != nil {
			return nil, withError
		}
		without, withoutError := newReferenceGraph(root, files, spelledTests{whole: map[string]bool{}})
		if withoutError != nil {
			return nil, withoutError
		}
		for _, name := range files {
			if !strings.HasSuffix(name, "_test.go") {
				continue
			}
			said := MeasuredFile{Unplaced: with.unplaced}
			for _, group := range without.groups[name] {
				for _, node := range group.nodes {
					said.Product = said.Product || without.product[node]
					said.Unknown = said.Unknown || !without.product[node] && !without.guard[node]
				}
			}
			for _, group := range with.groups[name] {
				for _, node := range group.nodes {
					said.Spelled = said.Spelled || with.product[node]
				}
			}
			said.Spelled = said.Spelled && !said.Product
			measured[name] = said
		}
	}
	return measured, nil
}

// A MeasuredReach is what the tests named reach in their directory's test files, with what every run of the binary
// reaches: the files, the packages those files import, and the reads their reached declarations' comments declare.
type MeasuredReach struct {
	Files        []string
	Imports      []string
	Declarations []reads_comment.Declaration
	Unplaced     bool
}

// MeasureReach is what tests reach in directory, whose Go files are among names.
// apart leaves out the initializers and init functions nothing reaches by name, as a package holding tests alone would.
func MeasureReach(root string, names []string, directory string, tests []string, apart bool) (MeasuredReach, error) {
	files := measuredGoFiles(names)[directory]
	graph, graphError := newReferenceGraph(root, files, spelledTests{whole: map[string]bool{}})
	if graphError != nil || graph.unplaced {
		return MeasuredReach{Unplaced: true}, graphError
	}
	reached := map[*declarationNode]bool{}
	var queue []*declarationNode
	start := func(nodes []*declarationNode) {
		for _, node := range nodes {
			if !reached[node] {
				reached[node] = true
				queue = append(queue, node)
			}
		}
	}
	if !apart {
		start(graph.byName["init"])
	}
	start(graph.byName["TestMain"])
	for _, node := range graph.nodes {
		if node.initializer && !apart {
			start([]*declarationNode{node})
		}
	}
	for _, test := range tests {
		start(graph.byName[test])
	}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		for name := range node.references {
			start(graph.byName[name])
		}
	}
	var said MeasuredReach
	for _, name := range files {
		var spans []*declarationNode
		for _, group := range graph.groups[name] {
			for _, node := range group.nodes {
				if reached[node] {
					spans = append(spans, node)
				}
			}
		}
		if len(spans) == 0 {
			continue
		}
		said.Files = append(said.Files, name)
		for _, imported := range graph.parsed[name].Imports {
			if unquoted, unquoteError := strconv.Unquote(imported.Path.Value); unquoteError == nil {
				said.Imports = append(said.Imports, unquoted)
			}
		}
		source, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if readError != nil {
			return MeasuredReach{}, readError
		}
		tokens := graph.files.File(graph.parsed[name].Pos())
		for _, comment := range commentsOf(name, source) {
			position := tokens.Pos(comment.offset)
			for _, span := range spans {
				if position >= span.start && position < span.end {
					said.Declarations = append(said.Declarations, comment.Declaration)
					break
				}
			}
		}
	}
	slices.Sort(said.Imports)
	said.Imports = slices.Compact(said.Imports)
	return said, nil
}
