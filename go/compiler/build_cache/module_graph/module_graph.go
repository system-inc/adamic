// Package module_graph values the Go modules a build reaches from what the tree holds, so a product's key can name the
// modules its build reaches rather than go.mod and go.sum whole, which a bump of a module no product uses moves for
// every product (#xywf356). It reads every file through a Reader its caller hands in and runs no go, since a Loom
// runner's go is a stand-in, so build_cache values a checkout or an unpacked source and steward's unit keys value git's
// index with the same code; what go selects, which the files alone can't say, its caller asks go and hands in too (a
// Selection).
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

// A Module is one module of a build's closure as go list -deps -json names it: its path, the version the build
// selects, whether it is a main module, and what replaces it, a directory when the replacement names no version.
type Module struct {
	Path    string
	Version string
	Main    bool
	Replace *Module
}

// A Selection is what go selects of each module of a graph, by its path, as go list -m -json all reports it under the
// tree's own workspace: the version, and what replaces it. A module's value holds its selection beside what the tree's
// files say of it, since go raises a selection through a go.mod outside the tree (a member's bump of a module whose own
// go.mod requires a newer one) and no line of the tree moves (#xywf356). A module go selects no version of is none.
type Selection map[string]Module

// selectionLine is what selection holds of the module at modulePath, as its value names it.
func selectionLine(selection Selection, modulePath string) string {
	selected, found := selection[modulePath]
	switch {
	case !found:
		return "selected none"
	case selected.Replace != nil:
		return strings.TrimSpace(
			"selected " + selected.Version + " => " + selected.Replace.Path + " " + selected.Replace.Version,
		)
	}
	return "selected " + selected.Version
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
	// members are the module paths the workspace's members, or the `GOWORK=off` module, declare.
	members []string
	// applied are the files whose replace directives go applies, by path: go.work's, and the members' go.mod files.
	applied []string
}

// A moduleFile is one file of a module graph, by its path relative to the tree: a go.mod or go.work by its directives,
// a sum file by its lines, or absent.
type moduleFile struct {
	path       string
	absent     bool
	directives []goModDirective
	lines      []string
}

// Value is the module entries of a build whose go list -deps closure names the modules closure, main ones included,
// valued on the tree read reads, by paths relative to its root: the root go.work's graph when work, else the graph of
// the module at module, a directory relative to the root (`GOWORK=off`), with selection what go selects there. Each
// non-main module gets an entry. It refuses, with no entries, a graph it can't read whole inside the tree, a workspace
// whose main modules aren't go.work's members (refusedMainModules), a replacement the tree doesn't state
// (refusedReplacements), and a selection the graph's files don't pin (refusedSelection): its caller keys go.mod and
// go.sum whole instead.
func Value(read Reader, work bool, module string, closure []Module, selection Selection) (Entries, error) {
	graph, readGraphError := readGraph(read, work, module)
	if readGraphError != nil {
		return Entries{}, readGraphError
	}
	if refusal := graph.refusedMainModules(closure); work && refusal != nil {
		return Entries{}, refusal
	}
	if refusal := graph.refusedReplacements(closure); refusal != nil {
		return Entries{}, refusal
	}
	if refusal := graph.refusedSelection(closure); refusal != nil {
		return Entries{}, refusal
	}
	entries := Entries{Graph: Entry{Name: "go module graph " + graph.name, Value: graph.graphValue()}}
	var paths []string
	for _, each := range closure {
		if !each.Main {
			paths = append(paths, each.Path)
		}
	}
	for _, modulePath := range slices.Compact(slices.Sorted(slices.Values(paths))) {
		entries.Modules = append(
			entries.Modules,
			Entry{
				Name:  "go module " + graph.name + " " + modulePath,
				Value: graph.selectedValue(modulePath, selection),
			},
		)
	}
	return entries, nil
}

// Declared is the entries Value gives the modules at modulePaths, main ones left out by their caller, for a build that
// declares the modules it reaches rather than listing them with go: none of Value's refusals but a graph it can't read
// whole in the tree, which ask what the build selects and replaces, and each entry holds selection's version as Value's
// does, so a selection that moves moves it. TestEveryModuleTheWorkspaceSelectsIsOneItsGoModsRequire holds the tree's
// own selection to the guard.
func Declared(read Reader, work bool, module string, modulePaths []string, selection Selection) (Entries, error) {
	graph, readGraphError := readGraph(read, work, module)
	if readGraphError != nil {
		return Entries{}, readGraphError
	}
	entries := Entries{Graph: Entry{Name: "go module graph " + graph.name, Value: graph.graphValue()}}
	for _, modulePath := range slices.Compact(slices.Sorted(slices.Values(modulePaths))) {
		entries.Modules = append(
			entries.Modules,
			Entry{
				Name:  "go module " + graph.name + " " + modulePath,
				Value: graph.selectedValue(modulePath, selection),
			},
		)
	}
	return entries, nil
}

// GraphValue is the value of the graph entry Value gives, on the tree read reads, with none of Value's refusals: what a
// key holding the entry values it by on another tree.
func GraphValue(read Reader, work bool, module string) (string, error) {
	graph, readGraphError := readGraph(read, work, module)
	if readGraphError != nil {
		return "", readGraphError
	}
	return graph.graphValue(), nil
}

// ModuleValue is the value of the entry Value gives the module at modulePath, on the tree read reads with selection
// what go selects there, with none of Value's refusals: what a key holding the entry values it by on another tree.
func ModuleValue(read Reader, work bool, module, modulePath string, selection Selection) (string, error) {
	graph, readGraphError := readGraph(read, work, module)
	if readGraphError != nil {
		return "", readGraphError
	}
	return graph.selectedValue(modulePath, selection), nil
}

// Files are the files the module graph of the tree read reads, as Value names the graph, by path relative to the
// root, sorted: go.work for a workspace, each go.mod and each sum file, whether or not each is there.
func Files(read Reader, work bool, module string) ([]string, error) {
	graph, readGraphError := readGraph(read, work, module)
	if readGraphError != nil {
		return nil, readGraphError
	}
	var files []string
	for _, file := range slices.Concat(graph.files, graph.sums) {
		files = append(files, file.path)
	}
	slices.Sort(files)
	return files, nil
}

// refusedMainModules is why a workspace's build can't be valued by its tree's go.work, nil when it can: a module the
// build takes as a main module that no member of go.work declares, or a member's module it takes as a dependency.
// Loom's `GOWORK` names a go.work outside the tree, so the workspace go builds in is shown to be the tree's by its main
// modules, as far as the closure reaches them.
func (graph moduleGraph) refusedMainModules(closure []Module) error {
	for _, each := range closure {
		switch member := slices.Contains(graph.members, each.Path); {
		case each.Main && !member:
			return fmt.Errorf(
				"%s is a main module of the build, and no member of the tree's go.work declares it: the build's workspace isn't the tree's",
				each.Path,
			)
		case !each.Main && member:
			return fmt.Errorf(
				"%s is declared by a member of the tree's go.work, and the build takes it as a dependency: the build's workspace isn't the tree's",
				each.Path,
			)
		}
	}
	return nil
}

// refusedSelection is why the graph's files don't pin which version the build selects of a module, nil when they do
// (#xywf356, plan 3.1): go selects the highest version any go.mod of the module graph requires, those of modules
// outside the tree included, which no entry holds, so each non-main module's selected version must be the highest the
// graph's go.mod files require for its path. Then equal entries select the same versions. A module a directory
// replaces has no version to compare, and is skipped.
func (graph moduleGraph) refusedSelection(closure []Module) error {
	for _, each := range closure {
		if each.Main || each.Replace != nil && each.Replace.Version == "" {
			continue
		}
		var required []string
		for _, file := range graph.files {
			for _, directive := range file.directives {
				if directive.verb.text == "require" && directive.names(each.Path) && len(directive.arguments) > 1 {
					required = append(required, directive.arguments[1].text)
				}
			}
		}
		// A version that isn't one orders equal to every other that isn't, so it would read as pinned.
		for _, version := range append([]string{each.Version}, required...) {
			if _, valid := versionParts(version); !valid {
				return fmt.Errorf(
					"%s is selected at %q and required at %q, and %q isn't a module version: run go mod tidy or go work sync",
					each.Path,
					each.Version,
					required,
					version,
				)
			}
		}
		highest := ""
		for _, version := range required {
			if highest == "" || compareVersions(version, highest) > 0 {
				highest = version
			}
		}
		switch {
		case highest == "":
			return fmt.Errorf(
				"%s is selected at %s, and no go.mod of the module graph requires it, so a go.mod outside the tree selects it: run go mod tidy or go work sync",
				each.Path,
				each.Version,
			)
		case compareVersions(each.Version, highest) != 0:
			return fmt.Errorf(
				"%s is selected at %s, and the highest version the module graph's go.mod files require is %s: run go mod tidy or go work sync",
				each.Path,
				each.Version,
				highest,
			)
		}
	}
	return nil
}

// refusedReplacements is why a closure module's replacement isn't the tree's, nil when every one is: a module the build
// replaces needs a replace directive go applies (go.work's, else a member's go.mod's: go.work's override the members')
// for its path, at its selected version or every version, naming the same new path and version, a directory as the
// tree spells it. Loom's `GOWORK` names a go.work outside the tree, which could replace a module the tree doesn't, so
// go would build other bytes and no entry would move. A replace in a go.mod go doesn't apply (a replacement's) never
// stands for one. The converse is refused too: a module the build doesn't replace that such a directive replaces at
// its selected version, since go didn't use what the tree states.
func (graph moduleGraph) refusedReplacements(closure []Module) error {
	for _, each := range closure {
		if each.Main {
			continue
		}
		var stated []string
		// statedBy is each stated replacement's directive, by its file and line, for a refusal to name.
		var statedBy []string
		for _, workspace := range []bool{true, false} {
			// A directive naming the selected version wins over one naming every version, as go applies them: versioned
			// holds those, by replacement and by directive.
			var versioned []string
			var versionedBy []string
			for _, file := range graph.files {
				if !slices.Contains(graph.applied, file.path) || (file.path == "go.work") != workspace {
					continue
				}
				for _, directive := range file.directives {
					if directive.verb.text != "replace" || !directive.names(each.Path) {
						continue
					}
					arrow, arrowError := directive.arrow()
					if arrowError != nil || arrow == 2 && directive.arguments[1].text != each.Version {
						continue
					}
					replacement := Module{Path: directive.arguments[arrow+1].text}
					if len(directive.arguments) == arrow+3 {
						replacement.Version = directive.arguments[arrow+2].text
					}
					spelled := replacement.Path + " " + replacement.Version
					by := fmt.Sprintf("%s line %d: %s", file.path, directive.line, directive)
					if arrow == 2 {
						versioned, versionedBy = append(versioned, spelled), append(versionedBy, by)
						continue
					}
					stated, statedBy = append(stated, spelled), append(statedBy, by)
				}
			}
			if len(versioned) > 0 {
				stated, statedBy = versioned, versionedBy
			}
			if len(stated) > 0 {
				break
			}
		}
		switch {
		case each.Replace == nil && len(stated) > 0:
			return fmt.Errorf(
				"%s %s isn't replaced in the build, and the tree replaces it (%s): the build's workspace isn't the tree's",
				each.Path,
				each.Version,
				strings.Join(statedBy, "; "),
			)
		case each.Replace != nil && !slices.Contains(stated, each.Replace.Path+" "+each.Replace.Version):
			return fmt.Errorf(
				"%s %s is replaced by %s %s, and the replace directives the tree's go.work and members apply to it state %q: the build's workspace isn't the tree's",
				each.Path,
				each.Version,
				each.Replace.Path,
				each.Replace.Version,
				stated,
			)
		}
	}
	return nil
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
		graph.applied = append(graph.applied, workspace.path)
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
	var sumNames []string
	// The members come first, so each is read as one, whatever replaces it too.
	for index, directory := range append(members, replaced...) {
		if path.IsAbs(directory) || directory == ".." || strings.HasPrefix(directory, "../") {
			return moduleGraph{}, fmt.Errorf("the module graph reads %s, outside the tree", directory)
		}
		if slices.Contains(directories, directory) {
			continue
		}
		directories = append(directories, directory)
		goMod, readError := readModuleFile(read, path.Join(directory, "go.mod"))
		if readError != nil {
			return moduleGraph{}, readError
		}
		if index < len(members) {
			if goMod.absent {
				return moduleGraph{}, fmt.Errorf("the module graph's member %s has no go.mod the tree holds", directory)
			}
			graph.members = append(graph.members, declaredModule(goMod))
			graph.applied = append(graph.applied, goMod.path)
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

// declaredModule is the module path a go.mod's module directive declares, "" when it declares none.
func declaredModule(file moduleFile) string {
	for _, directive := range file.directives {
		if directive.verb.text == "module" && len(directive.arguments) > 0 {
			return directive.arguments[0].text
		}
	}
	return ""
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

// selectedValue is the value of a module's entry: its lines in the graph's files (moduleValue), then what selection
// says go selects of it.
func (graph moduleGraph) selectedValue(modulePath string, selection Selection) string {
	return strings.TrimPrefix(graph.moduleValue(modulePath)+"\n"+selectionLine(selection, modulePath), "\n")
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
