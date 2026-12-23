package build_floor

import (
	"fmt"
	"go/parser"
	"go/token"
	"maps"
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

// remembered is what the floor remembers of the directory at path under, for its files names: the path, and each file's
// name and value.
func (directory *closureDirectory) remembered(path string, names []string) string {
	remembered := path
	for _, name := range names {
		remembered += "\x00" + name + "\x00" + directory.values[name]
	}
	return remembered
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
