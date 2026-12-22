package compiler_census

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const (
	nativePath      = "github.com/system-inc/adamic/go/compiler/native"
	runtimePath     = "github.com/system-inc/adamic/go/compiler/native_runtime"
	ccjobserverPath = "github.com/system-inc/adamic/go/compiler/compiler_job_server"
)

// nativeBuilds are the functions that run clang under the process's jobserver (native_runtime.UseJobserver), by the
// package that holds them: go/compiler/native's builds of a program, and go/compiler/native_runtime's of its archive
// and the header scan behind a request.
var nativeBuilds = map[string][]string{
	nativePath:  {"Build", "BuildFlags", "BuildSharedProbe", "BuildTsGo", "BuildSplitTsGo"},
	runtimePath: {"RuntimeLibrary", "RuntimeLibraryForSource", "RuntimeRequestFor"},
}

// Every package that builds C through native or native_runtime imports go/compiler/compiler_job_server, so its builds
// compile under the jobserver Loom names (#yzwm4rj): neither reads the environment for it, so a package that calls a
// native build without the import would build unbounded under Loom. A call from a package's own code needs the import
// in its own code, since its binary links no test file; a call from its tests needs it in any of its files. A package
// whose code imports a package that imports it is bounded too, by that package's init, so only direct callers are held.
// Mutant: the import taken out of a package that builds (go/tests/oracle's).
func TestEveryNativeBuildIsBoundedByTheProcessJobserver(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	type directory struct {
		callsCode, callsTest     []string
		importsCode, importsTest bool
	}
	directories := map[string]*directory{}
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		relative = filepath.ToSlash(relative)
		if entry.IsDir() {
			if relative == "libraries/cohere" ||
				relative == "go/compiler/compiler_job_server" ||
				entry.Name() == "testdata" ||
				entry.Name() == "node_modules" ||
				strings.HasPrefix(entry.Name(), ".") && relative != "." {
				return filepath.SkipDir
			}
			return nil
		}
		// native's and native_runtime's own files build through their own functions, under the jobserver they're handed
		// or the process's.
		if !strings.HasSuffix(relative, ".go") ||
			filepath.ToSlash(filepath.Dir(relative)) == "go/compiler/native" ||
			filepath.ToSlash(filepath.Dir(relative)) == "go/compiler/native_runtime" {
			return nil
		}
		files := token.NewFileSet()
		parsed, parseFileError := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if parseFileError != nil {
			return parseFileError
		}
		test := strings.HasSuffix(relative, "_test.go")
		place := filepath.ToSlash(filepath.Dir(relative))
		if directories[place] == nil {
			directories[place] = &directory{}
		}
		found := directories[place]
		// buildsNamed are the names this file imports a package of nativeBuilds under, each with that package's builds.
		buildsNamed := map[string][]string{}
		for _, imported := range parsed.Imports {
			importPath, unquoteError := strconv.Unquote(imported.Path.Value)
			if unquoteError != nil {
				return fmt.Errorf("%s: an import path that isn't a string: %w", relative, unquoteError)
			}
			switch importPath {
			case ccjobserverPath:
				if test {
					found.importsTest = true
				} else {
					found.importsCode = true
				}
			case nativePath, runtimePath:
				name := strings.TrimPrefix(importPath, "github.com/system-inc/adamic/go/compiler/")
				if imported.Name != nil {
					name = imported.Name.Name
				}
				buildsNamed[name] = nativeBuilds[importPath]
			}
		}
		if len(buildsNamed) == 0 {
			return nil
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			selector, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if name, ok := selector.X.(*ast.Ident); ok && slices.Contains(buildsNamed[name.Name], selector.Sel.Name) {
				site := files.Position(selector.Pos()).String()
				site = strings.TrimPrefix(site, root+string(filepath.Separator)) +
					" " +
					name.Name +
					"." +
					selector.Sel.Name
				if test {
					found.callsTest = append(found.callsTest, site)
				} else {
					found.callsCode = append(found.callsCode, site)
				}
			}
			return true
		})
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	places := make([]string, 0, len(directories))
	for place := range directories {
		places = append(places, place)
	}
	sort.Strings(places)
	builders := 0
	for _, place := range places {
		found := directories[place]
		switch {
		case len(found.callsCode) > 0 && !found.importsCode:
			test.Errorf(
				"%s builds C through native in its own code (%s) and its code doesn't import %s, so Loom's jobserver doesn't bound it",
				place,
				found.callsCode[0],
				ccjobserverPath,
			)
		case len(found.callsTest) > 0 && !found.importsCode && !found.importsTest:
			test.Errorf(
				"%s's tests build C through native (%s) and none of its files imports %s, so Loom's jobserver doesn't bound them",
				place,
				found.callsTest[0],
				ccjobserverPath,
			)
		}
		if len(found.callsCode)+len(found.callsTest) > 0 {
			builders++
		}
	}
	// The walk must find the builders it holds, or the census holds nothing.
	if builders < 10 {
		test.Fatalf("only %d packages build C through native: the census isn't reading the tree", builders)
	}
}
