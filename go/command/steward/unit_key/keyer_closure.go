package unit_key

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// A packageClosure is a package's closure as the key holds it: the hash over each file's name and value, and the files,
// each name to its absolute path. Unrun are the absolute paths of its Go files that no package of the closure compiles:
// one a package embeds, bytes the binary carries, and a test file of a dependency's own directory, which the go command
// reads and no consumer's test binary compiles. The key holds them, and the build floor doesn't walk them, since they
// never run there. matcher is its files that sit in the tree, by their paths from its root, as the closure part holds
// them.
type packageClosure struct {
	key      string
	files    map[string]string
	unrun    []string
	packages []*listedPackage
	matcher  PathMatcher
}

// closureOf is importPath's closure, read once. It is a hash over the sorted (name, value) of every source file of the
// packages its test binary links, its test files and the files they embed included, and the test files that sit in the
// directory of each package it links (testFiles). A source file is named by its package's import path and its name
// there. The standard library is left out: the Go version in the tools covers it.
// The modules those packages come from are no part of it: moduleKeyOf holds them, by their entries or, where those
// can't stand for what go builds with, by the module files whole.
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
	compiled := map[string]bool{}
	embeddedGo := map[string]string{}
	testHeld := map[string]string{}
	for _, listed := range packages {
		if !listed.contributes() {
			continue
		}
		for name, file := range listed.files() {
			files[name] = file
		}
		for name, file := range listed.testFiles() {
			files[name] = file
			testHeld[file] = file
		}
		for _, file := range listed.compiledFiles() {
			compiled[closureFile(listed, file)] = true
		}
		for _, file := range listed.EmbedFiles {
			if strings.HasSuffix(file, ".go") {
				embeddedGo[closureFile(listed, file)] = filepath.Join(listed.Directory, file)
			}
		}
	}
	unrunSet := map[string]bool{}
	for _, held := range []map[string]string{embeddedGo, testHeld} {
		for file, path := range held {
			if !compiled[file] {
				unrunSet[path] = true
			}
		}
	}
	unrun := slices.Sorted(maps.Keys(unrunSet))
	if len(files) == 0 {
		return nil, fmt.Errorf("go list found no files for %s", importPath)
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	pairs := make([][2]string, 0, len(names))
	// The part's matcher is the very files it values, those in the tree: one from go's module cache is no file the tree
	// holds.
	matcher := PathMatcher{Files: map[string]string{}}
	for _, name := range names {
		value, valueError := keyer.tree.Value(files[name])
		if valueError != nil {
			return nil, fmt.Errorf("closure file %s of %s: %w", name, importPath, valueError)
		}
		pairs = append(pairs, [2]string{name, value})
		relative, inside, relativeError := keyer.tree.Relative(files[name])
		if relativeError != nil {
			return nil, relativeError
		}
		if inside {
			matcher.Files[relative] = "closure"
		}
	}
	key, hashError := pairsHash(pairs)
	if hashError != nil {
		return nil, hashError
	}
	made := &packageClosure{key: key, files: files, unrun: unrun, packages: packages, matcher: matcher}
	keyer.mutex.Lock()
	keyer.closures[importPath] = made
	keyer.mutex.Unlock()
	return made, nil
}

// moduleFilesOf are a package's module's go.mod and, beside it, its go.sum when the tree tracks it: a go line or a
// replace moves the build even when every source file is the same. Each is named by its module's path.
func (keyer *Keyer) moduleFilesOf(listed *listedPackage) (map[string]string, error) {
	held := map[string]string{}
	if listed.Module == nil || listed.Module.GoMod == "" {
		return held, nil
	}
	held[listed.Module.Path+"/go.mod"] = listed.Module.GoMod
	if filepath.Base(listed.Module.GoMod) != "go.mod" {
		return held, nil
	}
	sum, sumError := keyer.sumFile(
		listed.Module.Path+"/go.sum",
		filepath.Join(filepath.Dir(listed.Module.GoMod), "go.sum"),
	)
	if sumError != nil {
		return nil, sumError
	}
	maps.Copy(held, sum)
	return held, nil
}

// sumFile is a go.sum or the go.work.sum by its name when the tree tracks it, and nothing when it doesn't.
func (keyer *Keyer) sumFile(name string, file string) (map[string]string, error) {
	held := map[string]string{}
	tracked, trackedError := keyer.tree.Tracked(file)
	if trackedError != nil {
		return nil, fmt.Errorf("closure file %s: %w", name, trackedError)
	}
	if tracked {
		held[name] = file
	}
	return held, nil
}

// checkoutFiles are the closure's files that sit in the tree, each by its path from the root, sorted and each once:
// what a unit that builds this package at run time reads, its closure part's matcher. Files from go's module cache are
// left out, since a package outside the tree is no file the tree holds.
func (keyer *Keyer) checkoutFiles(importPath string) ([]string, error) {
	held, closureError := keyer.closureOf(importPath)
	if closureError != nil {
		return nil, closureError
	}
	return held.matcher.files(), nil
}
