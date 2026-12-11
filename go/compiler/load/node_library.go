package load

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"sync"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/compiler"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
)

const NodeTypesVersion = "25.3.3"
const nodeTypesDirectory = "bundled:///node/node_modules/@types/node"
const nodeTypesRoot = "bundled:///node/node_modules/@types"

// The exact published package travels with the compiler, independent of its
// working directory. Build-time integrity tests hold every embedded byte.
func nodeTypesIndex() (tspath.RootedFilePath, error) {
	if validateNodeHostAxiomsError := validateNodeHostAxioms(embeddedNodeTypes); validateNodeHostAxiomsError != nil {
		return "", validateNodeHostAxiomsError
	}
	return nodeTypesIndexFromFileSystem(embeddedNodeTypes)
}

func nodeTypesIndexFromFileSystem(files fs.FS) (tspath.RootedFilePath, error) {
	data, readFileError := fs.ReadFile(files, "node_types/node_modules/@types/node/package.json")
	if readFileError != nil {
		return "", fmt.Errorf("load: this compiler is missing its bundled Node declarations; reinstall Adamic")
	}
	var pin struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if json.Unmarshal(data, &pin) != nil || pin.Name != "@types/node" || pin.Version != NodeTypesVersion {
		return "", fmt.Errorf(
			"load: this compiler's bundled Node declarations are not @types/node %s; reinstall Adamic",
			NodeTypesVersion,
		)
	}
	if _, readFileError := fs.ReadFile(files, "node_types/node_modules/@types/node/index.d.ts"); readFileError != nil {
		return "", fmt.Errorf(
			"load: this compiler's bundled Node declarations are incomplete (missing index.d.ts); reinstall Adamic",
		)
	}
	return tspath.RootedDirectoryPathFromNormalized(nodeTypesDirectory).ResolveFile("index.d.ts"), nil
}

// moduleDeclaration is a published declaration file's declare module "name" line.
var moduleDeclaration = regexp.MustCompile(`(?m)^declare module "([^"]+)"`)

// Read module names from the pinned published declarations, so builtin subpaths
// and prefix-only modules follow the bundled Node version rather than a hand list.
var nodeBuiltinModules = sync.OnceValue(func() map[string]bool {
	modules := map[string]bool{}
	walkDirectoryError := fs.WalkDir(embeddedNodeTypes, "node_types/node_modules/@types/node", func(
		name string,
		entry fs.DirEntry,
		pathError error,
	) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".d.ts") {
			return nil
		}
		data, readFileError := embeddedNodeTypes.ReadFile(name)
		if readFileError != nil {
			return readFileError
		}
		for _, match := range moduleDeclaration.FindAllSubmatch(data, -1) {
			modules[string(match[1])] = true
		}
		return nil
	})
	if walkDirectoryError != nil {
		// Invariant: the embedded Node declarations are fixed at build time, where the integrity tests read every
		// byte, and the walk reads only files it listed.
		panic(walkDirectoryError)
	}
	return modules
})

// UsesNodeModules reports whether a program is given Node's declarations: it names the node type library, or one of its
// files imports or exports from a node: specifier, requires a builtin by one string, or imports a builtin's types. Load
// asks it of every program's first build (load.go), and the Node project, go/compiler/load/projects/node/tsconfig.json,
// lists the files whose first build it answers yes for (go/compiler/load/projects), so the project cohere checks a file
// in and the program Load builds for it have the same declarations.
func UsesNodeModules(program *compiler.Program) bool {
	// A project may request Node globals without importing a node: module.
	// The caller package is hidden in favor of our pinned embedded declarations,
	// so an explicit type-library request needs the same bundled root setup.
	for _, name := range program.Options().Types {
		if name == "node" {
			return true
		}
	}
	var visit ast.Visitor
	visit = func(node *ast.Node) bool {
		switch node.Kind {
		case ast.KindImportDeclaration, ast.KindExportDeclaration:
			if specifier := node.ModuleSpecifier(); specifier != nil && strings.HasPrefix(specifier.Text(), "node:") {
				return true
			}
		case ast.KindCallExpression:
			call := node.AsCallExpression()
			if ast.IsIdentifier(call.Expression) &&
				call.Expression.Text() == "require" &&
				call.Arguments != nil &&
				len(call.Arguments.Nodes) == 1 {
				argument := call.Arguments.Nodes[0]
				if argument.Kind == ast.KindStringLiteral && nodeBuiltinModules()[argument.Text()] {
					return true
				}
			}
		case ast.KindImportType:
			argument := node.AsImportTypeNode().Argument
			if argument.Kind == ast.KindLiteralType {
				literal := argument.AsLiteralTypeNode().Literal
				if literal.Kind == ast.KindStringLiteral && nodeBuiltinModules()[literal.Text()] {
					return true
				}
			}
		}
		return node.ForEachChild(visit)
	}
	for _, file := range program.GetSourceFiles() {
		if file.AsNode().ForEachChild(visit) {
			return true
		}
	}
	return false
}

// Unit lowerers use declaration identity, not the spelling of an imported name.
func IsNodeLibrary(file *ast.SourceFile) bool {
	return file != nil &&
		strings.HasPrefix(file.FileName().AsString(), nodeTypesDirectory+"/") &&
		strings.HasSuffix(file.FileName().AsString(), ".d.ts")
}
