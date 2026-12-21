package build_floor

import (
	"fmt"
	"go/parser"
	"go/token"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/unit_key_main/build_sites"
)

// A closureDirectory is one directory of a unit's closure as the walk reads it: its import path, and each Go file's
// value by its name in the directory.
type closureDirectory struct {
	importPath string
	values     map[string]string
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
