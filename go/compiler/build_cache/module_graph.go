package build_cache

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A moduleGraph is what a build's module graph reads from the tree, each file parsed once, so a product can be keyed
// by the modules its build reaches rather than by go.mod and go.sum whole, which a bump of a module no product uses
// moves for every product (#xywf356). Its go.mod files are the workspace's members, or the build's module when
// `GOWORK=off`, and every directory their replace lines, and go.work's, name (localReplacements); its sum files are
// each of those directories' go.sum, and go.work.sum for a workspace. It reads tracked files alone and runs no go,
// since a Loom runner's go is a stand-in: a file git doesn't track reads as absent, as treeValue reads one.
type moduleGraph struct {
	// name is the graph as its entries name it: work, the tree's root go.work, or module <dir> when `GOWORK=off`.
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

// moduleVerbs are the directives that name a module by its path first, each of which belongs to that module's value
// alone: every other directive belongs to the graph's.
var moduleVerbs = map[string]bool{"require": true, "exclude": true, "replace": true}

// readModuleGraph reads the module graph of the tree at root: the root go.work's when work, else that of the module
// at module, a directory relative to root.
func readModuleGraph(root string, work bool, module string) (moduleGraph, error) {
	graph := moduleGraph{name: "module " + filepath.ToSlash(filepath.Clean(module))}
	members := []string{filepath.Join(root, module)}
	if work {
		graph.name = "work"
		workspace, readError := readModuleFile(root, "go.work")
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
			members = append(members, filepath.Join(root, directive.arguments[0].text))
		}
	}
	// The root is a place for a workspace, so go.work's replace lines are read, and so is the root go.mod's even when
	// the root is no member: a directory too many keys more than the build reads, never less.
	places := slices.Clone(members)
	if work && !slices.Contains(places, root) {
		places = append([]string{root}, places...)
	}
	replaced, localReplacementsError := localReplacements(root, places...)
	if localReplacementsError != nil {
		return moduleGraph{}, localReplacementsError
	}
	var directories []string
	for _, directory := range append(members, replaced...) {
		if !inside(root, directory) {
			return moduleGraph{}, fmt.Errorf("the module graph reads %s, outside the tree", directory)
		}
		if relative := filepath.ToSlash(mustRelative(root, directory)); !slices.Contains(directories, relative) {
			directories = append(directories, relative)
		}
	}
	sumNames := []string{}
	for _, directory := range directories {
		goMod, readError := readModuleFile(root, filepath.ToSlash(filepath.Join(directory, "go.mod")))
		if readError != nil {
			return moduleGraph{}, readError
		}
		graph.files = append(graph.files, goMod)
		sumNames = append(sumNames, filepath.ToSlash(filepath.Join(directory, "go.sum")))
	}
	if work {
		sumNames = append(sumNames, "go.work.sum")
	}
	for _, name := range sumNames {
		sums, readError := readSumFile(root, name)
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

// readModuleFile is the go.mod or go.work at name, relative to root, by its directives.
func readModuleFile(root, name string) (moduleFile, error) {
	content, absent, readError := readTrackedFile(root, name)
	if readError != nil || absent {
		return moduleFile{path: name, absent: absent}, readError
	}
	directives, goModDirectivesError := goModDirectives(content)
	if goModDirectivesError != nil {
		return moduleFile{}, fmt.Errorf("%s: %w", name, goModDirectivesError)
	}
	return moduleFile{path: name, directives: directives}, nil
}

// readSumFile is the go.sum or go.work.sum at name, relative to root, by its lines, each with its fields single-spaced,
// a blank line left out.
func readSumFile(root, name string) (moduleFile, error) {
	content, absent, readError := readTrackedFile(root, name)
	if readError != nil || absent {
		return moduleFile{path: name, absent: absent}, readError
	}
	sums := moduleFile{path: name}
	for line := range strings.Lines(string(content)) {
		if fields := strings.Fields(line); len(fields) > 0 {
			sums.lines = append(sums.lines, strings.Join(fields, " "))
		}
	}
	return sums, nil
}

// readTrackedFile is the content of the file at name, relative to root, or absent when it isn't there or git doesn't
// track it.
func readTrackedFile(root, name string) ([]byte, bool, error) {
	path := filepath.Join(root, filepath.FromSlash(name))
	content, readError := os.ReadFile(path)
	if errors.Is(readError, fs.ErrNotExist) {
		return nil, true, nil
	}
	if readError != nil {
		return nil, false, readError
	}
	if !Tracked(root, path, false) {
		return nil, true, nil
	}
	return content, false, nil
}

// moduleValue is the value of the module at path, exactly that path and never one it prefixes (golang.org/x/tools is
// not golang.org/x/tools/gopls): each require, exclude and replace line of the graph's files naming it, with its file,
// and each sum line, with its file, for it at a version those lines name, and for a replacement's new path at its
// version. A module selected at a version no file of the graph names isn't pinned here.
func (graph moduleGraph) moduleValue(path string) string {
	var lines []string
	// pinned is each module and version, joined by a space, whose sums the value holds.
	pinned := map[string]bool{}
	for _, file := range graph.files {
		for _, directive := range file.directives {
			if !directive.names(path) {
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

// names says whether the directive is a require, exclude or replace of exactly the module at path.
func (directive goModDirective) names(path string) bool {
	return moduleVerbs[directive.verb.text] && len(directive.arguments) > 0 && directive.arguments[0].text == path
}

// pins are the modules at versions a require, exclude or replace directive names, each its path and version joined by
// a space: a replacement's old side when it names a version, and its new side when that is a module.
func (directive goModDirective) pins() []string {
	arguments := directive.arguments
	if directive.verb.text != "replace" {
		if len(arguments) < 2 {
			return nil
		}
		return []string{arguments[0].text + " " + arguments[1].text}
	}
	arrow, arrowError := directive.arrow()
	if arrowError != nil {
		return nil
	}
	var pins []string
	if arrow == 2 {
		pins = append(pins, arguments[0].text+" "+arguments[1].text)
	}
	if len(arguments) == arrow+3 {
		pins = append(pins, arguments[arrow+1].text+" "+arguments[arrow+2].text)
	}
	return pins
}

// String is the directive as one line, comments dropped and a block's verb carried in: each token as written, a
// quoted one quoted again, so a quoted ( stays a path.
func (directive goModDirective) String() string {
	words := []string{directive.verb.spelled()}
	for _, token := range directive.arguments {
		words = append(words, token.spelled())
	}
	return strings.Join(words, " ")
}

// spelled is the token as a directive's line spells it: quoted when it was a string.
func (token goModToken) spelled() string {
	if token.quoted {
		return strconv.Quote(token.text)
	}
	return token.text
}
