package unit_key

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// listedFields are the fields of `go list -json` the key reads. Deps is the transitive imports go lists for a package,
// by the name go prints each under, a test variant's carrying its bracketed suffix.
const listedFields = "-json=ImportPath,Dir,Standard,ForTest,Name,GoFiles,CgoFiles,CFiles,CXXFiles,HFiles,SFiles," +
	"SysoFiles,EmbedFiles,IgnoredGoFiles,IgnoredOtherFiles,TestGoFiles,XTestGoFiles,TestEmbedFiles,XTestEmbedFiles," +
	"Imports,Deps,Module,Error,DepsErrors"

// A listedPackage is one entry of `go list -deps -test -json ./...`: a package, or a test variant of one, or the
// generated main of a package's test binary.
type listedPackage struct {
	ImportPath        string
	Dir               string
	Standard          bool
	ForTest           string
	Name              string
	GoFiles           []string
	CgoFiles          []string
	CFiles            []string
	CXXFiles          []string
	HFiles            []string
	SFiles            []string
	SysoFiles         []string
	EmbedFiles        []string
	IgnoredGoFiles    []string
	IgnoredOtherFiles []string
	TestGoFiles       []string
	XTestGoFiles      []string
	TestEmbedFiles    []string
	XTestEmbedFiles   []string
	Imports           []string
	Deps              []string
	Module            *listedModule
	Error             *listedError
	DepsErrors        []*listedError
}

// A listedModule is the module a listed package belongs to: its path, its go.mod (a file in the tree, or in go's module
// cache) and whether it is one of the tree's own.
type listedModule struct {
	Path  string
	Main  bool
	GoMod string
}

// A listedError is a package go couldn't load.
type listedError struct {
	Err string
}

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
			return nil, fmt.Errorf("%s's closure holds %s, which go couldn't load: %s", importPath, listed.ImportPath, listed.Error.Err)
		}
	}
	return closure, nil
}

// owner is the import path a package or variant's files are named by, its name without go's bracketed suffix.
func owner(importPath string) string {
	name, _, _ := strings.Cut(importPath, " ")
	return name
}

// ignoredFiles is a listed package's files its build constraints leave out: a file another build compiles, or one an
// edit to its constraint would compile in. A package's own ignored test files count, which are those of its test
// variants, P [P.test] and P_test [P.test]; a dependency's, which no test binary but its own compiles, never move a
// unit's key.
func ignoredFiles(listed *listedPackage) []string {
	name := owner(listed.ImportPath)
	ownTests := listed.ForTest != "" && (name == listed.ForTest || name == listed.ForTest+"_test")
	files := slices.Clone(listed.IgnoredOtherFiles)
	for _, file := range listed.IgnoredGoFiles {
		if ownTests || !strings.HasSuffix(file, "_test.go") {
			files = append(files, file)
		}
	}
	return files
}

// files are the files one listed package contributes to a closure, each by its name (its import path and the file's
// name there) to its absolute path. The generated main of a test binary and a standard package contribute none. A
// package's test files come in through its test variants, whose GoFiles hold them, and a package listed with its own
// test fields contributes none of those, since no test binary but its own compiles them.
func (listed *listedPackage) files() map[string]string {
	held := map[string]string{}
	if listed.Standard || listed.Dir == "" || strings.HasSuffix(owner(listed.ImportPath), ".test") {
		return held
	}
	name := owner(listed.ImportPath)
	for _, group := range [][]string{
		listed.GoFiles, listed.CgoFiles, listed.CFiles, listed.CXXFiles, listed.HFiles, listed.SFiles, listed.SysoFiles,
		listed.EmbedFiles, ignoredFiles(listed),
	} {
		for _, file := range group {
			held[name+"/"+filepath.ToSlash(file)] = filepath.Join(listed.Dir, file)
		}
	}
	return held
}
