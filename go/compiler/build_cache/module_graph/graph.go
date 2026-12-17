// Package module_graph values the Go modules a build reaches from what the tree holds, so a product's key can name the
// modules its build reaches rather than go.mod and go.sum whole, which a bump of a module no product uses moves for
// every product (#xywf356). It reads every file through a Reader its caller hands in and runs no go, since a Loom
// runner's go is a stand-in, so build_cache values a checkout or an unpacked source and steward's unit keys value git's
// index with the same code.
package module_graph

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

// An Entry is one value a key holds: what it names, and its value.
type Entry struct {
	Name  string
	Value string
}

// Entries are a build's module part of its key: its graph's entry, `go module graph <graph>`, and one entry per module
// of its closure, `go module <graph> <module path>`, in path order. <graph> is work, the tree's root go.work, or
// module <dir> when `GOWORK=off`.
type Entries struct {
	Graph   Entry
	Modules []Entry
}

// A moduleGraph is what a build's module graph reads from the tree, each file parsed once. Its go.mod files are the
// workspace's members, or the build's module when `GOWORK=off`, and every directory their replace lines, and
// go.work's, name (ReplacedDirectories); its sum files are each of those directories' go.sum, and go.work.sum for a
// workspace.
type moduleGraph struct {
	// name is the graph as its entries name it: work, or module <dir>.
	name string
	// files are the graph's go.mod files, and go.work for a workspace, sorted by path.
	files []moduleFile
	// sums are the graph's sum files, sorted by path.
	sums []moduleFile
}

// A moduleFile is one file of a module graph, by its path relative to the tree: a go.mod or go.work by its directives,
// a sum file by its lines, or absent.
type moduleFile struct {
	path       string
	absent     bool
	directives []goModDirective
	lines      []string
}

// Value is the module entries of a build whose go list -deps closure names the non-main modules closure, by path,
// directory replacements included, valued on the tree read reads, by paths relative to its root: the root go.work's
// graph when work, else the graph of the module at module, a directory relative to the root (`GOWORK=off`).
func Value(read Reader, work bool, module string, closure []string) (Entries, error) {
	graph, readGraphError := readGraph(read, work, module)
	if readGraphError != nil {
		return Entries{}, readGraphError
	}
	entries := Entries{Graph: Entry{Name: "go module graph " + graph.name, Value: graph.graphValue()}}
	for _, modulePath := range slices.Compact(slices.Sorted(slices.Values(closure))) {
		entries.Modules = append(
			entries.Modules,
			Entry{Name: "go module " + graph.name + " " + modulePath, Value: graph.moduleValue(modulePath)},
		)
	}
	return entries, nil
}

// readGraph reads the module graph of the tree read reads, as Value names it.
func readGraph(read Reader, work bool, module string) (moduleGraph, error) {
	graph := moduleGraph{name: "module " + path.Clean(module)}
	members := []string{path.Clean(module)}
	if work {
		graph.name = "work"
		workspace, readError := readModuleFile(read, "go.work")
		if readError != nil {
			return moduleGraph{}, readError
		}
		if workspace.absent {
			return moduleGraph{}, errors.New("the tree has no go.work")
		}
		graph.files = append(graph.files, workspace)
		members = nil
		for _, directive := range workspace.directives {
			if directive.verb.text != "use" {
				continue
			}
			if len(directive.arguments) != 1 {
				return moduleGraph{}, fmt.Errorf(
					"go.work line %d: a use go doesn't read: %s",
					directive.line,
					strings.TrimSpace(directive.text),
				)
			}
			member := directive.arguments[0].text
			if !path.IsAbs(member) {
				member = path.Clean(member)
			}
			members = append(members, member)
		}
	}
	// The root is a place for a workspace, so go.work's replace lines are read, and so is the root go.mod's even when
	// the root is no member: a directory too many keys more than the build reads, never less.
	places := slices.Clone(members)
	if work && !slices.Contains(places, ".") {
		places = append([]string{"."}, places...)
	}
	replaced, replacedDirectoriesError := ReplacedDirectories(read, places...)
	if replacedDirectoriesError != nil {
		return moduleGraph{}, replacedDirectoriesError
	}
	var directories []string
	for _, directory := range append(members, replaced...) {
		if path.IsAbs(directory) || directory == ".." || strings.HasPrefix(directory, "../") {
			return moduleGraph{}, fmt.Errorf("the module graph reads %s, outside the tree", directory)
		}
		if !slices.Contains(directories, directory) {
			directories = append(directories, directory)
		}
	}
	sumNames := []string{}
	for _, directory := range directories {
		goMod, readError := readModuleFile(read, path.Join(directory, "go.mod"))
		if readError != nil {
			return moduleGraph{}, readError
		}
		graph.files = append(graph.files, goMod)
		sumNames = append(sumNames, path.Join(directory, "go.sum"))
	}
	if work {
		sumNames = append(sumNames, "go.work.sum")
	}
	for _, name := range sumNames {
		sums, readError := readSumFile(read, name)
		if readError != nil {
			return moduleGraph{}, readError
		}
		graph.sums = append(graph.sums, sums)
	}
	byPath := func(left, right moduleFile) int { return strings.Compare(left.path, right.path) }
	slices.SortFunc(graph.files, byPath)
	slices.SortFunc(graph.sums, byPath)
	return graph, nil
}

// readModuleFile is the go.mod or go.work at name by its directives.
func readModuleFile(read Reader, name string) (moduleFile, error) {
	content, there, readError := read(name)
	if readError != nil || !there {
		return moduleFile{path: name, absent: !there}, readError
	}
	directives, goModDirectivesError := goModDirectives(content)
	if goModDirectivesError != nil {
		return moduleFile{}, fmt.Errorf("%s: %w", name, goModDirectivesError)
	}
	return moduleFile{path: name, directives: directives}, nil
}

// readSumFile is the go.sum or go.work.sum at name by its lines, each with its fields single-spaced, a blank line left
// out.
func readSumFile(read Reader, name string) (moduleFile, error) {
	content, there, readError := read(name)
	if readError != nil || !there {
		return moduleFile{path: name, absent: !there}, readError
	}
	sums := moduleFile{path: name}
	for line := range strings.Lines(string(content)) {
		if fields := strings.Fields(line); len(fields) > 0 {
			sums.lines = append(sums.lines, strings.Join(fields, " "))
		}
	}
	return sums, nil
}

// moduleValue is the value of the module at modulePath, exactly that path and never one it prefixes
// (golang.org/x/tools is not golang.org/x/tools/gopls): each require, exclude and replace line of the graph's files
// naming it, with its file, and each sum line, with its file, for it at a version those lines name, and for a
// replacement's new path at its version. A module selected at a version no file of the graph names isn't pinned here.
func (graph moduleGraph) moduleValue(modulePath string) string {
	var lines []string
	// pinned is each module and version, joined by a space, whose sums the value holds.
	pinned := map[string]bool{}
	for _, file := range graph.files {
		for _, directive := range file.directives {
			if !directive.names(modulePath) {
				continue
			}
			lines = append(lines, file.path+": "+directive.String())
			for _, pin := range directive.pins() {
				pinned[pin] = true
			}
		}
	}
	for _, sums := range graph.sums {
		for _, line := range sums.lines {
			fields := strings.Fields(line)
			if len(fields) == 3 && pinned[fields[0]+" "+strings.TrimSuffix(fields[1], "/go.mod")] {
				lines = append(lines, sums.path+": "+line)
			}
		}
	}
	return strings.Join(lines, "\n")
}

// graphValue is the value of the graph itself: its name, each of its go.mod files, and go.work, by path, and each
// directive of one that names no module (module, go, toolchain, godebug, tool, ignore, retract, and go.work's use),
// comments dropped. So a go, toolchain or godebug line anywhere in the graph moves every product the graph builds.
func (graph moduleGraph) graphValue() string {
	lines := []string{graph.name}
	for _, file := range graph.files {
		if file.absent {
			lines = append(lines, file.path+" absent")
			continue
		}
		lines = append(lines, file.path)
		for _, directive := range file.directives {
			if !moduleVerbs[directive.verb.text] {
				lines = append(lines, "\t"+directive.String())
			}
		}
	}
	return strings.Join(lines, "\n")
}
