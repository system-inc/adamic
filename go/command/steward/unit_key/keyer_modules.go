package unit_key

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/compiler/build_cache/module_graph"
)

// moduleKeyOf is the part of a key that holds the Go modules the build of packages reaches (#xywf356): the packages of
// a unit's closure and of each compiler's the unit declares. It is by entries, one for each module the packages come
// from and one for the graph, valued from the tracked go.mod, go.sum and go.work.sum files and what go selects, so a
// bump of a module none of them reaches moves no key; and by the module files whole, with the reason, wherever entries
// can't stand for what go builds with: moduleEntries says when. Both are as sound as the files whole were, since the
// fallback is the key every unit had before entries.
func (keyer *Keyer) moduleKeyOf(packages []*listedPackage) (moduleKeying, error) {
	return keyer.moduleKeyOfRunning(packages, "")
}

// moduleKeyOfRunning is moduleKeyOf for a unit whose tests may build or run go at run time (runsGo says where, empty
// when they don't). A go command a test runs builds with modules the unit's closure doesn't reach, which entries hold
// none of, so such a unit's modules are keyed by the module files whole, with that as the reason.
func (keyer *Keyer) moduleKeyOfRunning(packages []*listedPackage, runsGo string) (moduleKeying, error) {
	if runsGo != "" {
		return keyer.keyModulesWhole(packages, "its tests run go at run time: "+runsGo)
	}
	var closure []module_graph.Module
	var listed []listedModule
	seen := map[string]bool{}
	for _, each := range packages {
		if each.Module == nil || seen[each.Module.Path] {
			continue
		}
		seen[each.Module.Path] = true
		listed = append(listed, *each.Module)
		closure = append(closure, module_graph.Module{
			Path:    each.Module.Path,
			Version: each.Module.Version,
			Main:    each.Module.Main,
			Replace: each.Module.Replace,
		})
	}
	slices.SortFunc(listed, func(left, right listedModule) int { return strings.Compare(left.Path, right.Path) })
	signature, signatureError := json.Marshal(listed)
	if signatureError != nil {
		return moduleKeying{}, signatureError
	}
	keyer.mutex.Lock()
	held, asked := keyer.moduleKeys[string(signature)]
	keyer.mutex.Unlock()
	if asked {
		return held, nil
	}
	made, madeError := keyer.keyModules(packages, closure)
	if madeError != nil {
		return moduleKeying{}, madeError
	}
	keyer.mutex.Lock()
	keyer.moduleKeys[string(signature)] = made
	keyer.mutex.Unlock()
	return made, nil
}

// keyModules is moduleKeyOf's key for the modules closure, which the packages come from.
func (keyer *Keyer) keyModules(packages []*listedPackage, closure []module_graph.Module) (moduleKeying, error) {
	entries, refusal := keyer.moduleEntries(closure)
	if refusal == nil {
		pairs := [][2]string{{entries.Graph.Name, entries.Graph.Value}}
		for _, entry := range entries.Modules {
			pairs = append(pairs, [2]string{entry.Name, entry.Value})
		}
		hash, hashError := pairsHash(pairs)
		matcher := partMatcher("modules", slices.Sorted(maps.Keys(keyer.graphFiles())))
		return moduleKeying{hash: hash, way: modulesByEntries, matcher: &matcher}, hashError
	}
	return keyer.keyModulesWhole(packages, refusal.reason)
}

// keyModulesWhole is the key of the modules of packages by the module files whole, for the reason.
func (keyer *Keyer) keyModulesWhole(packages []*listedPackage, whole string) (moduleKeying, error) {
	files, filesError := keyer.moduleFilesWhole(packages)
	if filesError != nil {
		return moduleKeying{}, filesError
	}
	names := slices.Sorted(maps.Keys(files))
	pairs := make([][2]string, 0, len(names))
	matcher := PathMatcher{Files: map[string]string{}}
	for _, name := range names {
		value, valueError := keyer.tree.Value(files[name])
		if valueError != nil {
			return moduleKeying{}, fmt.Errorf("module file %s: %w", name, valueError)
		}
		pairs = append(pairs, [2]string{name, value})
		relative, inside, relativeError := keyer.tree.Relative(files[name])
		if relativeError != nil {
			return moduleKeying{}, relativeError
		}
		if inside {
			matcher.Files[relative] = "modules"
		}
	}
	hash, hashError := pairsHash(pairs)
	return moduleKeying{hash: hash, way: modulesByFiles, whole: whole, matcher: &matcher}, hashError
}

// A moduleRefusal is why entries can't stand for what go builds with. Its presence is the answer, never its words: a
// refusal that said nothing would still be one.
type moduleRefusal struct {
	reason string
}

// refusedBecause is a refusal that always says something, whatever its cause said.
func refusedBecause(reason string) *moduleRefusal {
	if reason == "" {
		return &moduleRefusal{reason: "entries can't stand for the modules go builds with"}
	}
	return &moduleRefusal{reason: reason}
}

// moduleEntries are the entries of the modules closure on the tree, or why they can't stand for what go builds with:
// the graph go builds in isn't the tree's (graphOf), go can't say what it selects (selected), or module_graph.Value
// refuses the closure, a graph it can't read whole in the tracked files, main modules that aren't go.work's members, a
// replacement the tree doesn't state or an absolute one, or a selection the graph's files don't pin.
func (keyer *Keyer) moduleEntries(closure []module_graph.Module) (module_graph.Entries, *moduleRefusal) {
	work, refusal := keyer.graphOf()
	if refusal != nil {
		return module_graph.Entries{}, refusal
	}
	selection, selectedError := keyer.selected()
	if selectedError != nil {
		return module_graph.Entries{}, refusedBecause(selectedError.Error())
	}
	module := "."
	if work {
		module = ""
	}
	entries, valueError := module_graph.Value(keyer.tree.File, work, module, closure, selection)
	if valueError != nil {
		return module_graph.Entries{}, refusedBecause(valueError.Error())
	}
	return entries, nil
}

// graphOf says which module graph the tree's builds run in, once: the root go.work's when go says that is the
// workspace, else the root module's alone (`GOWORK=off`), or why no entry can stand for it: -modfile, -mod=mod or a
// vendor mode (module_graph.RefusedFlags, and a tracked vendor/modules.txt), or a workspace that isn't the tree's root
// go.work, which the graph doesn't read: one outside the tree, which a runner's copy of the root go.work is, counts as
// the tree's when go reads it as the same workspace (module_graph.SameWorkspace).
func (keyer *Keyer) graphOf() (bool, *moduleRefusal) {
	keyer.graphOnce.Do(func() { keyer.graphWork, keyer.graphRefusal = keyer.readGraph() })
	return keyer.graphWork, keyer.graphRefusal
}

// readGraph is graphOf's answer, asked of go, the index and the disk.
func (keyer *Keyer) readGraph() (bool, *moduleRefusal) {
	flags, flagsError := keyer.run(keyer.tree.Root(), "go", "env", "GOFLAGS")
	if flagsError != nil {
		return false, refusedBecause(fmt.Sprintf("go env GOFLAGS: %v", flagsError))
	}
	if refusal := module_graph.RefusedFlags(strings.Fields(string(flags))); refusal != "" {
		return false, refusedBecause(refusal)
	}
	for _, tracked := range keyer.tree.Paths() {
		if tracked == "vendor/modules.txt" || strings.HasSuffix(tracked, "/vendor/modules.txt") {
			return false, refusedBecause(tracked + " builds from vendored copies")
		}
	}
	// go builds from vendor/ when the file is on disk, tracked or not, as build_cache reads it.
	if _, statError := os.Stat(filepath.Join(keyer.tree.Root(), "vendor", "modules.txt")); statError == nil {
		return false, refusedBecause("vendor/modules.txt builds from vendored copies")
	}
	workspace := keyer.listing.workspace
	if workspace == "" {
		return false, nil
	}
	relative, inside, relativeError := keyer.tree.Relative(workspace)
	switch {
	case relativeError != nil:
		return false, refusedBecause(fmt.Sprintf("GOWORK names %s: %v", workspace, relativeError))
	case inside && relative != "go.work":
		return false, refusedBecause(fmt.Sprintf("GOWORK names %s, which isn't the tree's root go.work", workspace))
	case !inside && !module_graph.SameWorkspace(keyer.workEdit, workspace, filepath.Join(keyer.tree.Root(), "go.work")):
		return false, refusedBecause(fmt.Sprintf(
			"GOWORK names %s, outside the tree, which doesn't say what the tree's root go.work says",
			workspace,
		))
	}
	return true, nil
}

// workEdit is go work edit -json at path, for module_graph's reading of a go.work.
func (keyer *Keyer) workEdit(path string) ([]byte, error) {
	return keyer.run(keyer.tree.Root(), "go", "work", "edit", "-json", path)
}

// selected is what go selects in the tree's module graph, asked once: go list -m -json all under the workspace the
// listing ran in, offline, never changing a go.mod. A module's entry holds it, since go raises a selection through a
// go.mod outside the tree, which no line of the tree moves for. An error is a graph go can't answer for, whose entries
// can't be made.
func (keyer *Keyer) selected() (module_graph.Selection, error) {
	keyer.selectionOnce.Do(func() {
		output, runError := keyer.run(keyer.tree.Root(), "go", "list", "-mod=readonly", "-m", "-json", "all")
		if runError != nil {
			keyer.selectionError = fmt.Errorf("go list -m all, which says what go selects: %w", runError)
			return
		}
		keyer.selection, keyer.selectionError = module_graph.ReadSelection(output)
	})
	return keyer.selection, keyer.selectionError
}

// moduleFilesWhole are the module files whole that a key held before entries: each contributing package's module's
// go.mod and, beside it, its go.sum when the tree tracks it, and, in a workspace, go.work and its go.work.sum, each by
// its name to its absolute path.
func (keyer *Keyer) moduleFilesWhole(packages []*listedPackage) (map[string]string, error) {
	files := map[string]string{}
	for _, listed := range packages {
		if !listed.contributes() {
			continue
		}
		module, moduleError := keyer.moduleFilesOf(listed)
		if moduleError != nil {
			return nil, moduleError
		}
		maps.Copy(files, module)
	}
	if keyer.listing.workspace != "" {
		files["go.work"] = keyer.listing.workspace
		sum, sumError := keyer.sumFile("go.work.sum", keyer.listing.workspace+".sum")
		if sumError != nil {
			return nil, sumError
		}
		maps.Copy(files, sum)
	}
	return files, nil
}

// graphFiles are the tracked files the module graph's entries read, by their path from the tree's root: each listed
// module's go.mod and the go.sum beside it, and the workspace's go.work and its go.work.sum. A go.mod or go.sum beside
// a package that no listed module owns, a fixture's, is no part of the graph.
func (keyer *Keyer) graphFiles() map[string]bool {
	keyer.graphFilesOnce.Do(func() {
		keyer.graphFilesSet = map[string]bool{}
		add := func(absolute string) {
			if relative, inside, relativeError := keyer.tree.Relative(absolute); relativeError == nil && inside {
				keyer.graphFilesSet[relative] = true
			}
		}
		for _, listed := range keyer.listing.ordered {
			if listed.Module == nil || listed.Module.GoMod == "" {
				continue
			}
			add(listed.Module.GoMod)
			add(filepath.Join(filepath.Dir(listed.Module.GoMod), "go.sum"))
		}
		if keyer.listing.workspace != "" {
			add(keyer.listing.workspace)
			add(keyer.listing.workspace + ".sum")
		}
	})
	return keyer.graphFilesSet
}
