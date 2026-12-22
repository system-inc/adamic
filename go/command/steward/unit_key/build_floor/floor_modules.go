package build_floor

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// treeModules are the paths of the modules the checkout's root names as the tree's own: the root's, and each its go.mod
// replaces with a directory of the tree. Every other module's packages lie in go's module cache, where no unit's
// closure holds one as a directory of the tree.
func (floor *Floor) treeModules() (map[string]bool, error) {
	content, readError := os.ReadFile(filepath.Join(floor.checkout.Root, "go.mod"))
	if errors.Is(readError, fs.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if readError != nil {
		return nil, readError
	}
	modules := map[string]bool{}
	for _, line := range strings.Split(string(content), "\n") {
		line, _, _ = strings.Cut(line, "//")
		fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "replace "))
		arrow := slices.Index(fields, "=>")
		if arrow > 0 && arrow+1 < len(fields) && strings.HasPrefix(strings.Trim(fields[arrow+1], `"`), "./") {
			modules[strings.Trim(fields[0], `"`)] = true
		}
	}
	root, moduleError := floor.moduleAt(".")
	if moduleError != nil {
		return nil, moduleError
	}
	if root != "" {
		modules[root] = true
	}
	return modules, nil
}

// A fileImport is an import a directory's file names, the first of its files that does.
type fileImport struct {
	file       string
	importPath string
}

// missingImport is the error of the first directory, in order, one of whose files imports a package of one of the
// tree's modules that the closure doesn't hold, or nil when none does. It is asked of a directory whose reading the
// floor remembers as of any other: what is remembered is what its files import, never that a closure held it.
func (floor *Floor) missingImport(
	directories map[string]*closureDirectory,
	byImportPath map[string]string,
	treeModules map[string]bool,
) error {
	for _, directory := range slices.Sorted(maps.Keys(directories)) {
		names := directories[directory].files(true)
		remembered := directories[directory].remembered(directory, names)
		floor.mutex.Lock()
		imports, found := floor.imports[remembered]
		floor.mutex.Unlock()
		if !found {
			seen := map[string]bool{}
			for _, name := range names {
				named, importsError := fileImports(
					filepath.Join(floor.checkout.Root, filepath.FromSlash(directory), name),
				)
				if importsError != nil {
					return importsError
				}
				for _, importPath := range named {
					if !seen[importPath] {
						seen[importPath] = true
						imports = append(imports, fileImport{file: name, importPath: importPath})
					}
				}
			}
			floor.mutex.Lock()
			floor.imports[remembered] = imports
			floor.mutex.Unlock()
		}
		for _, each := range imports {
			if _, known := byImportPath[each.importPath]; !known && inModules(treeModules, each.importPath) {
				return fmt.Errorf("%s/%s imports %s, a package of the tree the unit's closure doesn't hold",
					directory, each.file, each.importPath)
			}
		}
	}
	return nil
}

// inModules says whether importPath names a package of one of modules.
func inModules(modules map[string]bool, importPath string) bool {
	for module := range modules {
		if importPath == module || strings.HasPrefix(importPath, module+"/") {
			return true
		}
	}
	return false
}
