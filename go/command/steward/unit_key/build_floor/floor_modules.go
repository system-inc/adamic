package build_floor

import (
	"errors"
	"io/fs"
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

// inModules says whether importPath names a package of one of modules.
func inModules(modules map[string]bool, importPath string) bool {
	for module := range modules {
		if importPath == module || strings.HasPrefix(importPath, module+"/") {
			return true
		}
	}
	return false
}
