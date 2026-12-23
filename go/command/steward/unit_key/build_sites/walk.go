package build_sites

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strconv"
	"strings"
)

// The build-site walker (#bgy89ez). A unit is keyed on the files its test binary compiles, but some adamic tests build
// or run another package at run time: buildcache.GoTest(t, "cohere", out, "./internal/gitignore", ...), exec.Command
// ("go", "test", "-c", "./internal/oracle"). When that package is outside the unit's key, an edit to it moves no key
// and the unit passes stale. The walker reads a package's Go source for every such place and resolves what it builds
// or runs as far as the source says, by syntax alone: go/types would need the imports compiled. It never decides
// covered or wide. It reports, and fails closed: a role it can't read is said in the site's Unknown, never dropped and
// never guessed.

// Walk reads one package directory's files (name to content, every file the caller gives, whatever its build
// constraints), with the readings of the packages it imports that the caller holds, by import path, and returns its
// reading.
func Walk(
	importPath string,
	files map[string][]byte,
	imported map[string]*Reading,
) (*Reading, error) {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	fileSet := token.NewFileSet()
	groups := map[string]*walkGroup{}
	reading := &Reading{
		ImportPath:     importPath,
		Wrappers:       map[string]Wrapper{},
		Built:          map[string]bool{},
		BuiltVariables: map[string]bool{},
		Lists:          map[string][]string{},
		OwnFiles:       map[string]bool{},
		Functions:      map[string]string{},
	}
	copies := map[string][]functionCopy{}
	for _, name := range names {
		file, parseFileError := parser.ParseFile(fileSet, name, files[name], parser.SkipObjectResolution)
		if parseFileError != nil {
			return nil, fmt.Errorf("walking %s: %s doesn't parse: %w", importPath, name, parseFileError)
		}
		// A directory holds a package and its external test package, and can hold a file of another package that a
		// build constraint leaves out (a generator's package main): each is its own namespace.
		group := groups[file.Name.Name]
		if group == nil {
			group = &walkGroup{
				importPath:     importPath,
				fileSet:        fileSet,
				functions:      map[string][]*ast.FuncDecl{},
				constants:      map[string]walkConstant{},
				variables:      map[string]bool{},
				wrappers:       map[string]Wrapper{},
				built:          map[string]bool{},
				builtVariables: map[string]bool{},
			}
			groups[file.Name.Name] = group
		}
		group.files = append(group.files, walkFile{
			name:    name,
			file:    file,
			imports: fileImports(file),
			source:  files[name],
		})
		for _, declaration := range file.Decls {
			if function, ok := declaration.(*ast.FuncDecl); ok {
				start, end := fileSet.Position(function.Pos()).Offset, fileSet.Position(function.End()).Offset
				copies[functionName(function)] = append(copies[functionName(function)], functionCopy{
					file:   name,
					source: files[name][start:end],
				})
			}
		}
	}
	for name, held := range copies {
		reading.Functions[name] = functionHash(held)
	}
	// The package's own groups are walked first, so its external test package reads them as an import.
	order := make([]string, 0, len(groups))
	for name := range groups {
		order = append(order, name)
	}
	sort.Slice(order, func(first, second int) bool {
		firstTest, secondTest := strings.HasSuffix(order[first], "_test"), strings.HasSuffix(order[second], "_test")
		if firstTest != secondTest {
			return secondTest
		}
		return order[first] < order[second]
	})
	for _, name := range order {
		group := groups[name]
		group.imported = imported
		if strings.HasSuffix(name, "_test") {
			group.imported = map[string]*Reading{importPath: reading}
			for importedPath, held := range imported {
				if importedPath != importPath {
					group.imported[importedPath] = held
				}
			}
		}
		if walkError := group.walk(); walkError != nil {
			return nil, walkError
		}
		reading.Sites = append(reading.Sites, group.sites...)
		reading.ReachesInputs = reading.ReachesInputs || group.reachesInputs
		for function, wrapper := range group.wrappers {
			if _, taken := reading.Wrappers[function]; !taken {
				reading.Wrappers[function] = wrapper
			}
		}
		for function := range group.built {
			reading.Built[function] = true
		}
		for variable := range group.builtVariables {
			reading.BuiltVariables[variable] = true
		}
		if strings.HasSuffix(name, "_test") {
			continue // no package imports an external test package
		}
		for declared := range group.ownFiles {
			if group.definitions[declared] == 1 && !definedElsewhere(groups, name, declared) {
				reading.OwnFiles[declared] = true
			}
		}
		for function, list := range group.lists() {
			if !definedElsewhere(groups, name, function) {
				reading.Lists[function] = list
			}
		}
	}
	sort.SliceStable(reading.Sites, func(first, second int) bool {
		if reading.Sites[first].File != reading.Sites[second].File {
			return reading.Sites[first].File < reading.Sites[second].File
		}
		return reading.Sites[first].Line < reading.Sites[second].Line
	})
	return reading, nil
}

// definedElsewhere says a package clause of the directory that isn't name's, nor an external test package's, defines
// the function or the type too: which of them an import means is the build's to say, so neither is read.
func definedElsewhere(groups map[string]*walkGroup, name, defined string) bool {
	for other, group := range groups {
		if other == name || strings.HasSuffix(other, "_test") {
			continue
		}
		// Its files are asked, since a group walked after this one hasn't noted its functions yet.
		for _, held := range group.files {
			for _, declaration := range held.file.Decls {
				switch typed := declaration.(type) {
				case *ast.FuncDecl:
					if typed.Recv == nil && typed.Name.Name == defined {
						return true
					}
				case *ast.GenDecl:
					for _, spec := range typed.Specs {
						if typeSpec, isTypeSpec := spec.(*ast.TypeSpec); isTypeSpec && typeSpec.Name.Name == defined {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// A functionCopy is one definition of a named function: a name can be defined in several files, each under its own
// build constraint.
type functionCopy struct {
	file   string
	source []byte
}

// functionHash is a function's source hash: the sha256 of its one definition's bytes, or, when files under different
// build constraints each define it, of every definition's bytes in file order, each ended by a NUL, so an edit to any
// copy moves it.
func functionHash(copies []functionCopy) string {
	if len(copies) == 1 {
		sum := sha256.Sum256(copies[0].source)
		return hex.EncodeToString(sum[:])
	}
	sort.SliceStable(copies, func(first, second int) bool { return copies[first].file < copies[second].file })
	// Hashing writes in sequence is hashing their concatenation, so the sources are joined and summed in one call.
	var joined []byte
	for _, held := range copies {
		joined = append(joined, held.source...)
		joined = append(joined, 0)
	}
	sum := sha256.Sum256(joined)
	return hex.EncodeToString(sum[:])
}

// functionName is a declaration's name in Functions: its own, or "Type.Method" for a method.
func functionName(function *ast.FuncDecl) string {
	if function.Recv == nil || len(function.Recv.List) == 0 {
		return function.Name.Name
	}
	receiver := function.Recv.List[0].Type
	for {
		switch typed := receiver.(type) {
		case *ast.StarExpr:
			receiver = typed.X
			continue
		case *ast.IndexExpr:
			receiver = typed.X
			continue
		case *ast.IndexListExpr:
			receiver = typed.X
			continue
		case *ast.ParenExpr:
			receiver = typed.X
			continue
		case *ast.Ident:
			return typed.Name + "." + function.Name.Name
		}
		return function.Name.Name
	}
}

// fileImports is a file's imports by the name its code calls them by: the local name, or the import path's last
// element. A blank or dot import names nothing a call can be resolved through.
func fileImports(file *ast.File) map[string]string {
	imports := map[string]string{}
	for _, spec := range file.Imports {
		importPath, unquoteError := strconv.Unquote(spec.Path.Value)
		if unquoteError != nil {
			continue
		}
		name := path.Base(importPath)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name != "_" && name != "." {
			imports[name] = importPath
		}
	}
	return imports
}

type walkFile struct {
	name    string
	file    *ast.File
	imports map[string]string
	source  []byte
}

// A walkConstant is a package-level constant's expression, read in its file's scope.
type walkConstant struct {
	value ast.Expr // nil for a constant whose value repeats the spec before it (iota)
	scope *walkScope
}

type walkVariableAssignment struct {
	scope  *walkScope
	value  ast.Expr // nil when there's no value to read
	result int      // with a multi-value call, which result; -1 otherwise
	place  *ast.FuncLit
}

// callText is a call's own source text, from its first byte to its last, in the file's source: what its hash is of.
func callText(fileSet *token.FileSet, source []byte, call *ast.CallExpr) []byte {
	return writtenText(fileSet, source, call)
}

// writtenText is what a syntax tree spans in the file's source, from its first byte to its last.
func writtenText(fileSet *token.FileSet, source []byte, written ast.Node) []byte {
	start, end := fileSet.Position(written.Pos()).Offset, fileSet.Position(written.End()).Offset
	return source[start:end]
}

// callTextHash is a call's hash (Site.CallHash): the sha256 of its source text (callText), in hex.
func callTextHash(text []byte) string {
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])
}
