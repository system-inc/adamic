package unit_key

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// A packageClosure is a package's closure as the key holds it: the hash over each file's name and value, and the files, each
// name to its absolute path.
type packageClosure struct {
	key      string
	files    map[string]string
	packages []*listedPackage
}

// contributes says a listed package adds files to a closure: a package with a directory that isn't the standard
// library's and isn't a test binary's generated main.
func (listed *listedPackage) contributes() bool {
	return !listed.Standard && listed.Dir != "" && !strings.HasSuffix(owner(listed.ImportPath), ".test")
}

// closureOf is importPath's closure, read once. It is a hash over the sorted (name, value) of every source file of the
// packages its test binary links, its test files and the files they embed included, and of the module files the go
// command builds them under: each module's go.mod and go.sum, and the workspace's go.work and go.work.sum. A source
// file is named by its package's import path and its name there, a module file by its module path, the workspace's by
// "go.work". A go.sum and the go.work.sum are named only when the tree tracks them, so one go wrote on a box never keys a
// unit by the box that ran it. The standard library is left out: the Go version in the tools covers it.
func (keyer *Keyer) closureOf(importPath string) (*packageClosure, error) {
	keyer.mutex.Lock()
	held, asked := keyer.closures[importPath]
	keyer.mutex.Unlock()
	if asked {
		return held, nil
	}
	packages, listError := keyer.listing.closureOf(importPath)
	if listError != nil {
		return nil, listError
	}
	files := map[string]string{}
	for _, listed := range packages {
		if !listed.contributes() {
			continue
		}
		for name, file := range listed.files() {
			files[name] = file
		}
		if moduleError := keyer.addModuleFiles(listed, files); moduleError != nil {
			return nil, moduleError
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("go list found no files for %s", importPath)
	}
	if keyer.listing.workspace != "" {
		files["go.work"] = keyer.listing.workspace
		if sumError := keyer.addSum("go.work.sum", keyer.listing.workspace+".sum", files); sumError != nil {
			return nil, sumError
		}
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	pairs := make([][2]string, 0, len(names))
	for _, name := range names {
		value, valueError := keyer.tree.Value(files[name])
		if valueError != nil {
			return nil, fmt.Errorf("closure file %s of %s: %w", name, importPath, valueError)
		}
		pairs = append(pairs, [2]string{name, value})
	}
	key, hashError := pairsHash(pairs)
	if hashError != nil {
		return nil, hashError
	}
	made := &packageClosure{key: key, files: files, packages: packages}
	keyer.mutex.Lock()
	keyer.closures[importPath] = made
	keyer.mutex.Unlock()
	return made, nil
}

// addModuleFiles adds a package's module's go.mod and, beside it, its go.sum when the tree tracks it: a go line or a
// replace moves the build even when every source file is the same.
func (keyer *Keyer) addModuleFiles(listed *listedPackage, files map[string]string) error {
	if listed.Module == nil || listed.Module.GoMod == "" {
		return nil
	}
	files[listed.Module.Path+"/go.mod"] = listed.Module.GoMod
	if filepath.Base(listed.Module.GoMod) != "go.mod" {
		return nil
	}
	return keyer.addSum(listed.Module.Path+"/go.sum", filepath.Join(filepath.Dir(listed.Module.GoMod), "go.sum"), files)
}

// addSum names a go.sum or the go.work.sum when the tree tracks it.
func (keyer *Keyer) addSum(name string, file string, files map[string]string) error {
	tracked, trackedError := keyer.tree.Tracked(file)
	if trackedError != nil {
		return fmt.Errorf("closure file %s: %w", name, trackedError)
	}
	if tracked {
		files[name] = file
	}
	return nil
}

// checkoutFiles are the closure's files that sit in the tree, each by its path from the root, sorted and each once:
// what a unit that builds this package at run time reads. Files from go's module cache are left out, since a package
// outside the tree is no file the tree holds.
func (keyer *Keyer) checkoutFiles(importPath string) ([]string, error) {
	held, closureError := keyer.closureOf(importPath)
	if closureError != nil {
		return nil, closureError
	}
	inside := map[string]bool{}
	for _, file := range held.files {
		relative, within, relativeError := keyer.tree.Relative(file)
		if relativeError != nil {
			return nil, relativeError
		}
		if within {
			inside[relative] = true
		}
	}
	return slices.Sorted(maps.Keys(inside)), nil
}
