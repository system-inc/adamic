package build_floor

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/unit_key/build_sites"
)

// A closureDirectory is one directory of a unit's closure as the walk reads it: its import path, and each Go file's
// value by its name in the directory.
type closureDirectory struct {
	importPath string
	values     map[string]string
}

// files are the names of the directory's Go files, sorted, its test files among them when tests.
func (directory *closureDirectory) files(tests bool) []string {
	names := slices.Sorted(maps.Keys(directory.values))
	if tests {
		return names
	}
	return slices.DeleteFunc(names, func(name string) bool { return strings.HasSuffix(name, "_test.go") })
}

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

// isSinkPackage says whether a package is one whose functions are the sinks themselves: build_cache's and toolchain's.
func isSinkPackage(importPath string) bool {
	return importPath == build_sites.BuildCacheImport ||
		strings.HasPrefix(importPath, build_sites.BuildCacheImport+"/") ||
		importPath == build_sites.ToolchainImport
}

// fileImports are a Go file's imports.
func fileImports(file string) ([]string, error) {
	parsed, parseError := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
	if parseError != nil {
		return nil, parseError
	}
	imports := []string{}
	for _, spec := range parsed.Imports {
		imported, unquoteError := strconv.Unquote(spec.Path.Value)
		if unquoteError != nil {
			return nil, fmt.Errorf("%s: import %s", file, spec.Path.Value)
		}
		imports = append(imports, imported)
	}
	return imports, nil
}
