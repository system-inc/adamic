package plan

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/internal/compiler_census"
	"github.com/system-inc/adamic/go/tests/helpers/lean_census"
)

// launchHouse reads the candidate's house packages, the root module's, as a declared launcher can import them: each
// Go file by its directory, read and parsed when first asked for, and what each package launches, kept once read.
type launchHouse struct {
	git         renames.Git
	fileSet     *token.FileSet
	directories map[string][]treeEntry
	builtFiles  map[string][]launchSource
	launching   map[string]string
}

// newLaunchHouse is the house of a tree's entries: its Go files, each a blob and no symbolic link, by directory.
func newLaunchHouse(git renames.Git, entries []treeEntry) *launchHouse {
	house := &launchHouse{
		git:         git,
		fileSet:     token.NewFileSet(),
		directories: map[string][]treeEntry{},
		builtFiles:  map[string][]launchSource{},
		launching:   map[string]string{},
	}
	for _, entry := range entries {
		if entry.isBlob() && entry.mode != "120000" && strings.HasSuffix(entry.path, ".go") {
			house.directories[path.Dir(entry.path)] = append(house.directories[path.Dir(entry.path)], entry)
		}
	}
	return house
}

// launchHouseDirectory is the directory of the house package importPath names, and false for any other import:
// go/compiler/toolchain among them, whose launchers are launch roads, read where they're called.
func launchHouseDirectory(importPath string) (string, bool) {
	directory, isHouse := strings.CutPrefix(importPath, lean_census.ModulePath+"/")
	if !isHouse || importPath == toolchainImport {
		return "", false
	}
	return directory, true
}

// read is entries, each read and parsed.
func (house *launchHouse) read(entries []treeEntry) ([]launchSource, error) {
	objects := make([]string, 0, len(entries))
	for _, entry := range entries {
		objects = append(objects, entry.object)
	}
	contents, readError := gate.ReadBlobs(house.git, objects)
	if readError != nil {
		return nil, readError
	}
	sources := make([]launchSource, 0, len(entries))
	for _, entry := range entries {
		content, isRead := contents[entry.object]
		if !isRead {
			return nil, fmt.Errorf("git cat-file gave no contents for %s", entry.path)
		}
		file, parseError := parser.ParseFile(house.fileSet, entry.path, content, parser.SkipObjectResolution)
		sources = append(sources, launchSource{
			path:       entry.path,
			content:    content,
			file:       file,
			fileSet:    house.fileSet,
			parseError: parseError,
		})
	}
	return sources, nil
}

// built is the Go files of the package in directory an importer builds: its own directory's, its tests left out,
// each built on one of compiler_census.Platforms, so a generator kept out of every build by its constraints is none.
// A file whose constraints can't be read counts.
func (house *launchHouse) built(directory string) ([]launchSource, error) {
	if sources, isBuilt := house.builtFiles[directory]; isBuilt {
		return sources, nil
	}
	var entries []treeEntry
	for _, entry := range house.directories[directory] {
		if !strings.HasSuffix(entry.path, "_test.go") {
			entries = append(entries, entry)
		}
	}
	read, readError := house.read(entries)
	if readError != nil {
		return nil, readError
	}
	tree := sourceTree{
		files:       map[string][]byte{},
		children:    map[string][]fs.FileInfo{},
		directories: map[string]bool{".": true},
		modules:     map[string]bool{},
	}
	for _, source := range read {
		tree.add(source.path, source.content)
	}
	var sources []launchSource
	for _, source := range read {
		if slices.ContainsFunc(compiler_census.Platforms, func(platform compiler_census.Platform) bool {
			context := tree.context(platform)
			matched, matchError := context.MatchFile("/"+directory, path.Base(source.path))
			return matched || matchError != nil
		}) {
			sources = append(sources, source)
		}
	}
	house.builtFiles[directory] = sources
	return sources, nil
}

// packageName is the name the package in directory declares, "" when no file of it built and parsed says one.
func (house *launchHouse) packageName(directory string) (string, error) {
	sources, builtError := house.built(directory)
	if builtError != nil {
		return "", builtError
	}
	for _, source := range sources {
		if source.parseError == nil {
			return source.file.Name.Name, nil
		}
	}
	return "", nil
}

// importNames is the name each import of source's file is known by when the file names none: a house package's by
// what it declares, any other's by its path's last element.
func (house *launchHouse) importNames(source launchSource) (launchImporter, error) {
	names := launchImporter{}
	for _, spec := range source.file.Imports {
		importPath, unquoteError := strconv.Unquote(spec.Path.Value)
		if unquoteError != nil {
			continue
		}
		names[importPath] = path.Base(importPath)
		if directory, isHouse := launchHouseDirectory(importPath); isHouse {
			name, nameError := house.packageName(directory)
			if nameError != nil {
				return nil, nameError
			}
			if name != "" {
				names[importPath] = name
			}
		}
	}
	return names, nil
}

// launches is where the house package in directory launches, as "<file> <why>", read through the house packages its
// built files import, or "" when nothing of it launches: a file that imports os/exec or cgo, names a launch road or
// a raw system call, imports one of their packages unnamed, or imports a house package that launches. A package the
// tree holds no built file of, or a file that doesn't parse, launches, since what it runs can't be read. visiting is
// the packages whose reading led here, so an import that leads back is no launch of its own.
func (house *launchHouse) launches(directory string, visiting []string) (string, error) {
	if where, isRead := house.launching[directory]; isRead {
		return where, nil
	}
	sources, builtError := house.built(directory)
	if builtError != nil {
		return "", builtError
	}
	where := ""
	if len(sources) == 0 {
		where = directory + " holds no Go file a gate platform builds, so what it launches can't be read"
	}
	for _, source := range sources {
		if where != "" {
			break
		}
		fileWhere, fileError := house.fileLaunches(directory, source, visiting)
		if fileError != nil {
			return "", fileError
		}
		where = fileWhere
	}
	house.launching[directory] = where
	return where, nil
}

// fileLaunches is where one built file of the house package in directory launches, as launches says it, or "".
func (house *launchHouse) fileLaunches(directory string, source launchSource, visiting []string) (string, error) {
	if source.parseError != nil {
		return source.path + " doesn't parse, so what it launches can't be read", nil
	}
	var info *launchSelections
	for _, spec := range source.file.Imports {
		importPath, unquoteError := strconv.Unquote(spec.Path.Value)
		if unquoteError != nil {
			return source.path + " has an import that can't be read", nil
		}
		if importPath == "os/exec" || importPath == "C" {
			return source.path + " imports " + importPath, nil
		}
		if isLaunchRoad(importPath) {
			if spec.Name != nil && (spec.Name.Name == "." || spec.Name.Name == "_") {
				return fmt.Sprintf("%s imports %s as %s", source.path, importPath, spec.Name.Name), nil
			}
			if info == nil {
				names, namesError := house.importNames(source)
				if namesError != nil {
					return "", namesError
				}
				info = launchSelectionsOf(source, names)
			}
			if member, calls := info.launchMember(importPath); calls {
				return fmt.Sprintf("%s calls %s.%s", source.path, importPath, member), nil
			}
			continue
		}
		imported, isHouse := launchHouseDirectory(importPath)
		if !isHouse || imported == directory || slices.Contains(visiting, imported) {
			continue
		}
		inner, innerError := house.launches(imported, append(slices.Clone(visiting), directory))
		if innerError != nil {
			return "", innerError
		}
		if inner != "" {
			return fmt.Sprintf("%s imports %s, where %s", source.path, imported, inner), nil
		}
	}
	return "", nil
}

// declared says whether the package in directory declares member, and whether naming it can reach a launch: a
// function, a variable, or a type with methods declared on it, where a constant or a type with none can't.
func (house *launchHouse) declared(directory string, member string) (bool, bool, error) {
	sources, builtError := house.built(directory)
	if builtError != nil {
		return false, false, builtError
	}
	isDeclared, reaches := false, false
	for _, source := range sources {
		if source.parseError != nil {
			continue
		}
		for _, declaration := range source.file.Decls {
			switch typed := declaration.(type) {
			case *ast.FuncDecl:
				if typed.Recv == nil && typed.Name.Name == member {
					isDeclared, reaches = true, true
				}
				if typed.Recv != nil && len(typed.Recv.List) > 0 &&
					launchReceiverTypeName(typed.Recv.List[0].Type) == member {
					reaches = true
				}
			case *ast.GenDecl:
				for _, spec := range typed.Specs {
					switch typedSpec := spec.(type) {
					case *ast.TypeSpec:
						isDeclared = isDeclared || typedSpec.Name.Name == member
					case *ast.ValueSpec:
						for _, name := range typedSpec.Names {
							if name.Name == member {
								isDeclared = true
								reaches = reaches || typed.Tok == token.VAR
							}
						}
					}
				}
			}
		}
	}
	return isDeclared, isDeclared && reaches, nil
}

// launchReceiverTypeName is the name of a method's receiver type, its pointer, parentheses and type arguments taken
// away.
func launchReceiverTypeName(expression ast.Expr) string {
	switch typed := expression.(type) {
	case *ast.StarExpr:
		return launchReceiverTypeName(typed.X)
	case *ast.ParenExpr:
		return launchReceiverTypeName(typed.X)
	case *ast.IndexExpr:
		return launchReceiverTypeName(typed.X)
	case *ast.IndexListExpr:
		return launchReceiverTypeName(typed.X)
	case *ast.Ident:
		return typed.Name
	}
	return ""
}
