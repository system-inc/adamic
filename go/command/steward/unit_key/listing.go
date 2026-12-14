package unit_key

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// listedFields are the fields of `go list -json` the key reads. Deps is the transitive imports go lists for a package,
// by the name go prints each under, a test variant's carrying its bracketed suffix.
const listedFields = "-json=ImportPath,Dir,Standard,ForTest,Name,GoFiles,CgoFiles,CFiles,CXXFiles,HFiles,SFiles," +
	"SysoFiles,EmbedFiles,IgnoredGoFiles,IgnoredOtherFiles,TestGoFiles,XTestGoFiles,TestEmbedFiles,XTestEmbedFiles," +
	"Imports,Deps,Module,Error,DepsErrors"

// A listing is the whole checkout's `go list -deps -test -json ./...`, read once: every package any test binary of the
// tree links, and the module path and the workspace file go reads there.
type listing struct {
	module    string
	workspace string
	byName    map[string]*listedPackage
	ordered   []*listedPackage
}

// readListing asks go for the listing, the module's path and the workspace file, in the tree at root.
func readListing(root string, run Runner) (*listing, error) {
	output, listError := run(root, "go", "list", "-buildvcs=false", "-deps", "-test", listedFields, "./...")
	if listError != nil {
		return nil, fmt.Errorf("go list -deps -test ./...: %w", listError)
	}
	held := &listing{byName: map[string]*listedPackage{}}
	decoder := json.NewDecoder(bytes.NewReader(output))
	for decoder.More() {
		var listed listedPackage
		if decodeError := decoder.Decode(&listed); decodeError != nil {
			return nil, fmt.Errorf("go list output: %w", decodeError)
		}
		held.byName[listed.ImportPath] = &listed
		held.ordered = append(held.ordered, &listed)
	}
	moduleOutput, moduleError := run(root, "go", "list", "-buildvcs=false", "-m")
	if moduleError != nil {
		return nil, fmt.Errorf("go list -m: %w", moduleError)
	}
	held.module = strings.TrimSpace(strings.SplitN(string(moduleOutput), "\n", 2)[0])
	if held.module == "" {
		return nil, fmt.Errorf("go list -m named no module in %s", root)
	}
	workspaceOutput, workspaceError := run(root, "go", "env", "GOWORK")
	if workspaceError != nil {
		return nil, fmt.Errorf("go env GOWORK: %w", workspaceError)
	}
	if workspace := strings.TrimSpace(string(workspaceOutput)); workspace != "" && workspace != "off" {
		held.workspace = workspace
	}
	return held, nil
}

// closureOf is the packages a test binary of importPath links, as go prints them: the generated main of its tests with
// every package it imports, test variants included, or the package alone with its imports when it has no tests. A name
// go gave in Deps and didn't list, or a package that failed to load, is an error: the closure can't be named.
func (held *listing) closureOf(importPath string) ([]*listedPackage, error) {
	root := held.byName[importPath+".test"]
	if root == nil {
		root = held.byName[importPath]
	}
	if root == nil {
		return nil, fmt.Errorf("go list -deps -test ./... doesn't list %s", importPath)
	}
	closure := []*listedPackage{root}
	for _, name := range root.Deps {
		dependency := held.byName[name]
		if dependency == nil {
			return nil, fmt.Errorf("%s depends on %s, which go list -deps -test ./... doesn't list", importPath, name)
		}
		closure = append(closure, dependency)
	}
	for _, listed := range closure {
		if listed.Error != nil {
			return nil, fmt.Errorf(
				"%s's closure holds %s, which go couldn't load: %s",
				importPath,
				listed.ImportPath,
				listed.Error.Error,
			)
		}
	}
	return closure, nil
}
