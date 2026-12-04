package runtimeproducts

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/system-inc/adamic/internal/buildcache"
	"github.com/system-inc/adamic/internal/ccjobserver"
	"github.com/system-inc/adamic/internal/native/agreementproducts"
	"github.com/system-inc/adamic/internal/native_runtime"
)

// modulePath is the repository's module, the prefix of every package of it.
const modulePath = "github.com/system-inc/adamic"

// leanSlice are the packages of the tree a lean build's recipe keys whole, buildcache's own and what it links
// (buildcache's leanRecipeOf): a build may reach them as it likes. internal/native_runtime holds the C the archives
// are built from, embedded (native_runtime.Sources), and the archive's build, and runtimeFiles names its C and its Go
// files, so every embedded file and all the build's code is in the archive's key (#tb722h2 H1 and H2). Its own census
// holds the build to those files (TestTheRuntimeBuildReachesOnlyItsDeclaredFiles), and an archive's path follows it
// from runtimeproducts (buildPath).
var leanSlice = []string{
	modulePath + "/internal/buildcache",
	modulePath + "/internal/buildcache/location",
	modulePath + "/internal/native_runtime",
	modulePath + "/internal/toolchain",
}

// pureConstructors are the standard library calls an initializer may make and still only set its own variable: no
// effect on the process, the environment, the working directory or a file (Node's rail 1, (c)). The one list of them,
// each as go/types names a function.
var pureConstructors = []string{"regexp.MustCompile", "regexp.MustCompilePOSIX", "errors.New", "strings.NewReplacer"}

// schedulingState are internal/native_runtime's package variables that decide when a compile runs, never what one
// writes, each with its reason (Node's and Tests' ruling on b899f0c51c). The census lets code the reach doesn't take
// write one in a declared file, and call a reached function that writes one; a write from an undeclared file is still a
// finding. Each is proven, not argued (TestTheJobserverNeverReachesAnArchivesBytes), and a name is added only on
// buildcache's owner's review.
var schedulingState = map[string]string{
	"jobserver": "the process's compile token pool (#cyew6p3): it bounds how many clang run at once, or fails a compile loudly, never what one writes",
}

// environmentReads are the standard library calls that read the process's environment, each as go/types names a
// function: a lean build's key declares no variable, so a reached one is a finding unless its build lets it be read.
var environmentReads = []string{
	"os.Getenv",
	"os.LookupEnv",
	"os.Environ",
	"os.ExpandEnv",
	"syscall.Getenv",
	"syscall.Environ",
}

// buildLogReading is why a build may read ADAMIC_BUILD_LOG (Performance's ruling, from Runtime's on #gydfg86).
const buildLogReading = "it names only where buildLog appends a timing line, never reaches clang's inputs or the output's bytes, and an unset or unopenable log writes nothing and fails nothing (native_runtime's BuildLog)"

// runtimeEnvironment are the environment variables native_runtime.RuntimeRequest.Build's reach may name, each with its
// reason. Any other read, or one by a name the census can't tell, is a finding.
var runtimeEnvironment = map[string]string{
	"ADAMIC_BUILD_LOG": buildLogReading,
}

// buildPlatformReading is why a native build may read `GOOS` and `GOARCH`, the build's platform
// (native_runtime's BuildPlatform, #5xsd2ha). The key reads them in the same process as the build, so the two can't
// part.
const buildPlatformReading = "the build's platform, resolving an empty target to its triple, which reaches clang as Flags' --target and so every key holding the flags (an agreement native's among native_runtime.Flags, an archive's among its Parts and Portable, native_runtime's TestAProductKeysEachArchApart), and choosing an ELF or a Mach-O link for that platform"

// leanEnvironment are the environment variables native.BuildLean's reach may name, each with its reason: one that never
// reaches the bytes, or one read only on a path the entry refuses before it reaches it. Any other read, or one by a
// name the census can't tell, is a finding.
var leanEnvironment = map[string]string{
	"ADAMIC_BUILD_LOG": buildLogReading,
	"WASI_SYSROOT":     "read by Flags for a wasm32-wasi target alone, which BuildLean refuses before it calls Flags (native's TestBuildLeanRefusesATargetFirst)",
	"GOOS":             buildPlatformReading,
	"GOARCH":           buildPlatformReading,
}

// programStarts are the calls that start or find a program by a name, each as go/types names a function, with the index
// of the argument naming it. A bare name, with no path separator, is found on `PATH` or under the tools directories
// (toolchain.Path), so which program runs is the process's: on a path that must run only what it's handed, that's a
// finding.
var programStarts = map[string]int{
	"os/exec.Command": 0, "os/exec.CommandContext": 1, "os/exec.LookPath": 0,
	modulePath + "/internal/toolchain.Command": 0, modulePath + "/internal/toolchain.CommandIn": 1,
	modulePath + "/internal/toolchain.CommandContextIn": 2, modulePath + "/internal/toolchain.Path": 0,
}

// bareNamers are internal/native_runtime's functions naming a program by a bare name, to be resolved where it's
// started: a call of one reached on a path that must run only what it's handed is a finding, wherever its name goes,
// from the package the census reads or from internal/native_runtime, where native's builds find them.
var bareNamers = []string{"CompilerName", "ArchiverName"}

// censusExports is the export data of internal/native and every package it and its tests import, a product built ahead
// (TestProduct_LeanCensusExports), so the census type-checks with real types and runs no go (Tests' and Node's must 1
// on 4de7029d15, as internal/ir's call-target guard does).
func censusExports(test testing.TB) string {
	test.Helper()
	return buildcache.GoExports(test, "./internal/native")
}

func TestProduct_LeanCensusExports(test *testing.T) {
	test.Parallel()
	censusExports(test)
}

// runtimeCensusExports is censusExports for internal/native_runtime, whose archive's build the runtime's census reads
// (TestTheRuntimeBuildReachesOnlyItsDeclaredFiles) with the package's own test files, which import what
// internal/native's listing may not hold.
func runtimeCensusExports(test testing.TB) string {
	test.Helper()
	return buildcache.GoExports(test, "./internal/native_runtime")
}

func TestProduct_RuntimeCensusExports(test *testing.T) {
	test.Parallel()
	runtimeCensusExports(test)
}

// agreementCensusExports is censusExports for agreementproducts, whose build of the lower agreement C the census
// follows from that package (TestTheAgreementCBuildReachesOnlyItsDeclaredFiles): internal/native's listing holds no
// package only agreementproducts imports.
func agreementCensusExports(test testing.TB) string {
	test.Helper()
	return buildcache.GoExports(test, "./internal/native/agreementproducts")
}

func TestProduct_AgreementCensusExports(test *testing.T) {
	test.Parallel()
	agreementCensusExports(test)
}

// censusImports is what product, a GoExports product's directory, holds: each package's export data by its import path
// (never a variant compiled for a test), the packages of the tree among them, and every package it lists, variants by
// their own path.
func censusImports(
	product string,
) (exports map[string]string, tree []string, listed map[string]bool, censusImportsError error) {
	encoded, readError := os.ReadFile(filepath.Join(product, "listing.json"))
	if readError != nil {
		return nil, nil, nil, readError
	}
	var listing []buildcache.ListedPackage
	if decodeError := json.Unmarshal(encoded, &listing); decodeError != nil {
		return nil, nil, nil, decodeError
	}
	exports, listed = map[string]string{}, map[string]bool{}
	for _, listingPackage := range listing {
		path, _, _ := strings.Cut(listingPackage.ImportPath, " [")
		listed[path] = true
		if listingPackage.Export == "" || path != listingPackage.ImportPath {
			continue
		}
		exports[path] = filepath.Join(product, listingPackage.Export)
		if strings.HasPrefix(path, modulePath+"/") && !strings.HasSuffix(path, ".test") {
			tree = append(tree, path)
		}
	}
	return exports, tree, listed, nil
}

// leanCensus is every way a lean build's code reaches past the files its key declares (Node's rails and musts on
// #earlycut), from entry ("Type.Method" or "Function") in the package of the tree in directory, importPath,
// type-checked with its test files against exports' real types (censusImports), for linux/amd64, as the line builds:
//   - each function, method, variable, constant or type it reaches, or an init or initializer that counts as reached,
//     defined in a file declared doesn't name (a path relative to root, or under a directory it names). A type is
//     reached with every method of it whenever a reached declaration names it: a variable's type, a field's, a
//     parameter's or a result's (M4). An interface call reaches every type of the package's own files that implements
//     it (M3);
//   - each write to a reached package variable, through an index, a selector, a star or its address handed on, from a
//     file declared doesn't name, whatever reaches it, or from code of a declared one the reach doesn't take; each call
//     of a reached function that writes one from code the reach doesn't take; any use in an undeclared file of one a
//     copy shares storage with; and each reached package variable another package could write, an exported one (M1,
//     M2);
//   - each package of the tree it reaches outside leanSlice, and each interface call some type of such a package
//     implements. A package followed names is reached as its census follows it: each function or method of it reached
//     must be one of the entries followed names for it, which a census of that package's own holds, and a package
//     variable of it read directly is a finding;
//   - each read of the environment in reached code (environmentReads), but of a variable environment names by a
//     constant;
//   - when programsByPath, each program reached code starts or finds by a bare name (programStarts given a constant
//     with no path separator), and each call of a function naming one (bareNamers), so the build runs only programs
//     it's handed by their paths;
//   - and each thing the census can't follow, which fails closed: a type error, a call it couldn't type, a call through
//     a function value held in a package variable or a field or its use as a value, a call through a type parameter,
//     reflection, a go:linkname, a cgo or assembly file.
//
// The package's test files are read with its own (rail 1, M2) when its tests build lean, testsBuildLean: a write or an
// init in one runs in the package's test binary alone, so it can reach a lean build only when that binary links a lean
// caller.
//
// The package variables scheduling names (schedulingState) are let be written by code the reach doesn't take in a
// declared file, and by a reached function code outside the reach calls, and be exported.
//
// Empty when the build is complete by its declared files and leanSlice.
func leanCensus(
	root, directory, importPath, entry string,
	declared []string,
	exports map[string]string,
	tree []string,
	testsBuildLean bool,
	scheduling map[string]string,
	environment map[string]string,
	programsByPath bool,
	followed map[string][]string,
) ([]string, error) {
	context := build.Default
	context.GOOS, context.GOARCH, context.CgoEnabled = "linux", "amd64", true
	listed, importError := context.ImportDir(directory, 0)
	if importError != nil {
		return nil, importError
	}
	findings := map[string]bool{}
	for _, name := range append(slices.Clone(listed.CgoFiles), listed.SFiles...) {
		findings[fmt.Sprintf("%s is a cgo or assembly file, which the census can't read: review it", name)] = true
	}
	fileSet := token.NewFileSet()
	var files []*ast.File
	production := map[*ast.File]bool{}
	for index, name := range slices.Concat(listed.GoFiles, listed.CgoFiles, listed.TestGoFiles) {
		file, parseFileError := parser.ParseFile(
			fileSet,
			filepath.Join(directory, name),
			nil,
			parser.ParseComments|parser.SkipObjectResolution,
		)
		if parseFileError != nil {
			return nil, parseFileError
		}
		files = append(files, file)
		production[file] = index < len(listed.GoFiles)+len(listed.CgoFiles)
	}
	// read says whether what file holds runs in a process that can build lean: the package's own files always, its test
	// files when its test binary links a lean caller.
	read := func(file *ast.File) bool { return production[file] || testsBuildLean }
	// Real types, from export data built ahead: a type error, which no build of the package has, is the census reading
	// what the build doesn't, so it fails closed.
	imports := importer.ForCompiler(fileSet, "gc", func(path string) (io.ReadCloser, error) {
		if exported, ok := exports[path]; ok {
			return os.Open(exported)
		}
		return nil, fmt.Errorf("the census's export data holds no %s", path)
	})
	info := &types.Info{
		Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{},
		Types: map[ast.Expr]types.TypeAndValue{}, Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	checkError := func(sourceError error) {
		// described is the error as a finding names it: a type error by its file's base name and line.
		described := sourceError
		var typeError types.Error
		if errors.As(sourceError, &typeError) {
			position := typeError.Fset.Position(typeError.Pos)
			described = fmt.Errorf("%s:%d: %s", filepath.Base(position.Filename), position.Line, typeError.Msg)
		}
		findings[fmt.Sprintf("a type error, which fails the census closed: %v", described)] = true
	}
	// Ignored: Check hands every type error to checkError, which records it as a finding, and its own error is the
	// first of those; a package that didn't check at all is checked's nil, below.
	checked, _ := (&types.Config{Importer: imports, Error: checkError}).Check(importPath, fileSet, files, info)
	if checked == nil {
		return nil, fmt.Errorf("%s didn't type-check at all", directory)
	}
	at := func(node ast.Node) string {
		position := fileSet.Position(node.Pos())
		return fmt.Sprintf("%s:%d", filepath.Base(position.Filename), position.Line)
	}
	fileOf := func(node ast.Node) string { return fileSet.Position(node.Pos()).Filename }
	bodies := map[types.Object]ast.Node{}
	var inits []*ast.FuncDecl
	initializers := map[types.Object]ast.Expr{}
	var entryObject types.Object
	for _, file := range files {
		for _, declaration := range file.Decls {
			switch declaration := declaration.(type) {
			case *ast.FuncDecl:
				if declaration.Recv == nil && declaration.Name.Name == "init" {
					if read(file) {
						inits = append(inits, declaration)
					}
					continue
				}
				object := info.Defs[declaration.Name]
				bodies[object] = declaration
				if production[file] && receiverName(declaration)+declaration.Name.Name == entry {
					entryObject = object
				}
			case *ast.GenDecl:
				for _, spec := range declaration.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						// A reached type's declaration is read, so the types its fields, elements and methods'
						// signatures name are reached with their methods, and the constants its array lengths name
						// (M4).
						bodies[info.Defs[spec.Name]] = spec
					case *ast.ValueSpec:
						for index, name := range spec.Names {
							switch {
							case !read(file):
							case index < len(spec.Values):
								initializers[info.Defs[name]] = spec.Values[index]
							case len(spec.Values) == 1:
								initializers[info.Defs[name]] = spec.Values[0]
							}
							// A reached variable's declared type is reached with its methods (M4), as a function's
							// signature is with its declaration.
							if spec.Type != nil {
								bodies[info.Defs[name]] = spec.Type
							}
						}
					}
				}
			}
		}
	}
	if entryObject == nil {
		return nil, fmt.Errorf("%s defines no %s", directory, entry)
	}
	reached := map[types.Object]bool{}
	var queue []ast.Node
	var mark func(object types.Object)
	mark = func(object types.Object) {
		if object == nil || object.Pkg() != checked || reached[object] {
			return
		}
		switch object := object.(type) {
		case *types.Var:
			if object.IsField() || object.Parent() != checked.Scope() {
				return
			}
		case *types.Const, *types.TypeName:
			if object.Parent() != checked.Scope() {
				return
			}
		}
		reached[object] = true
		if body, ok := bodies[object]; ok {
			queue = append(queue, body)
		}
		if value, ok := initializers[object]; ok {
			queue = append(queue, value)
		}
		// A reached type's methods are all reached: a value of it handed out as an interface is called back through
		// them, as fmt calls a field's String when it prints the value holding it (M4).
		if _, isType := object.(*types.TypeName); isType {
			if named, ok := object.Type().(*types.Named); ok {
				for method := range named.Methods() {
					mark(method)
				}
			}
		}
	}
	// implementers reaches every type of the package's own files that implements iface (M3): an interface call in
	// reached code dispatches to any value of it, wherever that value was made. A type of the tree outside leanSlice
	// that implements it is a finding, since no lean recipe keys its methods.
	implementers := func(iface *types.Interface, method string, node ast.Node) {
		implements := func(goType types.Type) bool {
			return types.Implements(goType, iface) || types.Implements(types.NewPointer(goType), iface)
		}
		for _, name := range checked.Scope().Names() {
			object, isType := checked.Scope().Lookup(name).(*types.TypeName)
			if !isType ||
				object.IsAlias() ||
				types.IsInterface(object.Type()) ||
				!production[fileAt(files, fileSet, object.Pos())] {
				continue
			}
			if named, ok := object.Type().(*types.Named); ok && named.TypeParams().Len() > 0 {
				// A generic type implements iface only once instantiated, so one with a method of the name counts.
				if found, _, _ := types.LookupFieldOrMethod(
					types.NewPointer(object.Type()),
					true,
					checked,
					method,
				); found != nil {
					mark(object)
				}
				continue
			}
			if implements(object.Type()) {
				mark(object)
			}
		}
		for _, path := range tree {
			if path == importPath || slices.Contains(leanSlice, path) {
				continue
			}
			other, importError := imports.Import(path)
			if importError != nil {
				findings[fmt.Sprintf(
					"%s: an interface call of %s, and the census can't read %s's types: %v",
					at(node),
					method,
					path,
					importError,
				)] = true
				continue
			}
			for _, name := range other.Scope().Names() {
				if object, isType := other.Scope().Lookup(name).(*types.TypeName); isType &&
					!object.IsAlias() &&
					!types.IsInterface(object.Type()) &&
					implements(object.Type()) {
					findings[fmt.Sprintf(
						"%s: an interface call of %s, which %s.%s implements, a package of the tree no lean recipe keys",
						at(node),
						method,
						path,
						name,
					)] = true
				}
			}
		}
	}
	walk := func(node ast.Node) {
		ast.Inspect(node, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.Ident:
				switch object := info.Uses[node].(type) {
				case *types.PkgName:
					path := object.Imported().Path()
					switch {
					case path == "reflect":
						findings[fmt.Sprintf(
							"%s: reflection (reflect), which the census can't follow",
							at(node),
						)] = true
					case strings.HasPrefix(path, modulePath+"/") &&
						!slices.Contains(leanSlice, path) &&
						followed[path] == nil:
						findings[fmt.Sprintf(
							"%s: reaches %s, a package of the tree no lean recipe keys",
							at(node),
							path,
						)] = true
					}
				case *types.Var:
					// A function value in a package variable or a field of this package may be set by code outside the
					// reach, so its use fails closed, called or handed on. One in a parameter or a local came from the
					// reached code that set it.
					if _, isFunction := object.Type().Underlying().(*types.Signature); isFunction &&
						object.Pkg() == checked &&
						(object.IsField() || object.Parent() == checked.Scope()) {
						findings[fmt.Sprintf(
							"%s: the function value %s, held in a package variable or a field, which the census can't follow",
							at(node),
							node.Name,
						)] = true
					}
					if other := object.Pkg(); other != nil &&
						other != checked &&
						followed[other.Path()] != nil &&
						!object.IsField() &&
						object.Parent() == other.Scope() {
						findings[fmt.Sprintf(
							"%s: reads %s.%s, a package variable of another package, which no key holds",
							at(node),
							other.Path(),
							object.Name(),
						)] = true
					}
					mark(object)
				case *types.Func:
					if other := object.Pkg(); other != nil &&
						other != checked &&
						followed[other.Path()] != nil &&
						!slices.Contains(followed[other.Path()], followedName(object)) {
						findings[fmt.Sprintf(
							"%s: reaches %s.%s, which no census of %s follows",
							at(node),
							other.Path(),
							followedName(object),
							other.Path(),
						)] = true
					}
					mark(object)
				default:
					mark(object)
				}
			case *ast.SelectorExpr:
				selection := info.Selections[node]
				if selection == nil || selection.Kind() == types.FieldVal {
					return true
				}
				method, _ := selection.Obj().(*types.Func)
				if method == nil {
					return true
				}
				receiver := method.Signature().Recv()
				if receiver == nil {
					return true
				}
				if _, isParameter := types.Unalias(selection.Recv()).(*types.TypeParam); isParameter {
					findings[fmt.Sprintf(
						"%s: a call of %s through a type parameter, which the census can't follow",
						at(node),
						method.Name(),
					)] = true
					return true
				}
				if iface, ok := receiver.Type().Underlying().(*types.Interface); ok {
					implementers(iface, method.Name(), node)
				}
			case *ast.CallExpr:
				if _, typed := info.Types[node.Fun]; !typed {
					findings[fmt.Sprintf("%s: a call the census couldn't type, which it can't follow", at(node))] = true
				}
				if function := calledFunction(
					node,
					info,
				); function != nil && slices.Contains(environmentReads, function.FullName()) {
					name := ""
					if len(node.Args) > 0 {
						if value := info.Types[node.Args[0]].Value; value != nil && value.Kind() == constant.String {
							name = constant.StringVal(value)
						}
					}
					if _, let := environment[name]; name == "" || !let {
						findings[fmt.Sprintf(
							"%s: reads the environment (%s %q), which the build's key doesn't declare",
							at(node),
							function.FullName(),
							name,
						)] = true
					}
				}
				if function := calledFunction(node, info); programsByPath && function != nil {
					if argument, starts := programStarts[function.FullName()]; starts && argument < len(node.Args) {
						if value := info.Types[node.Args[argument]].Value; value != nil &&
							value.Kind() == constant.String &&
							!strings.ContainsRune(constant.StringVal(value), '/') {
							findings[fmt.Sprintf(
								"%s: starts %q by a bare name (%s), which `PATH` or the tools directories resolve, not the build's key",
								at(node),
								constant.StringVal(value),
								function.FullName(),
							)] = true
						}
					}
					// A builtin's function has no package, so it's no bare namer.
					if function.Pkg() != nil &&
						(function.Pkg() == checked || function.Pkg().Path() == modulePath+"/internal/native_runtime") &&
						slices.Contains(bareNamers, function.Name()) {
						findings[fmt.Sprintf(
							"%s: calls %s, naming a program by a bare name, which `PATH` or the tools directories resolve, not the build's key",
							at(node),
							function.Name(),
						)] = true
					}
				}
			}
			return true
		})
	}
	mark(entryObject)
	for {
		for len(queue) > 0 {
			node := queue[0]
			queue = queue[1:]
			walk(node)
		}
		// Rail 1, (b) and (c): an init or an initializer the reach didn't take counts as reached when it writes a
		// variable the reached code reads or calls anything but a pure constructor, so what runs at load can't set what
		// the build reads unseen. One that only sets its own variable from literals reaches the build only through that
		// variable, which (a) takes with the variable.
		grown := false
		for _, declaration := range inits {
			if !reached[info.Defs[declaration.Name]] && effective(declaration.Body, info, reached) {
				reached[info.Defs[declaration.Name]] = true
				findings[fmt.Sprintf(
					"init in %s counts as reached",
					filepath.Base(fileOf(declaration)),
				)] = !declares(root, declared, fileOf(declaration))
				queue = append(queue, declaration.Body)
				grown = true
			}
		}
		for object, value := range initializers {
			if !reached[object] && effective(value, info, reached) {
				mark(object)
				grown = true
			}
		}
		if !grown {
			break
		}
	}
	for object := range reached {
		if object == nil || !object.Pos().IsValid() {
			continue
		}
		file := fileSet.Position(object.Pos()).Filename
		if !declares(root, declared, file) {
			findings[fmt.Sprintf(
				"%s, defined in %s, which the build's key doesn't declare",
				object.Name(),
				filepath.Base(file),
			)] = true
		}
		if content, readError := os.ReadFile(
			file,
		); readError == nil && strings.Contains(string(content), "//go:linkname") {
			findings[fmt.Sprintf("%s holds a go:linkname, which the census can't follow", filepath.Base(file))] = true
		}
		// M2: a reached package variable another package could write is beyond the census, unless scheduling names it.
		if variable, ok := object.(*types.Var); ok && variable.Exported() && !scheduled(variable, checked, scheduling) {
			findings[fmt.Sprintf(
				"%s, which the build reads, is exported, so a package the census doesn't read can write it",
				object.Name(),
			)] = true
		}
	}
	// M1 and M2: a write to a reached package variable, anywhere in the package's files and its test files, whatever
	// reaches it, from a file the build's key doesn't declare. So is any use there of one whose storage a copy shares
	// (a slice, a map, a pointer), since a local holding it writes what the build reads where no write names the
	// variable. In a declared file, whose content is keyed, a write is the build's own inside a reached function, an
	// init or an initializer the reach took, which run as it does; anywhere else the value it stores isn't keyed, an
	// unreached setter's that a test calls before the window (Tests' must on 929af5812d).
	for _, file := range files {
		if !read(file) {
			continue
		}
		if declares(root, declared, fileOf(file)) {
			for _, declaration := range file.Decls {
				if !takenByTheReach(declaration, info, reached) {
					eachWrite(declaration, info, true, func(root types.Object, node ast.Node) {
						if variable, ok := root.(*types.Var); ok &&
							reached[variable] &&
							!scheduled(variable, checked, scheduling) {
							findings[fmt.Sprintf(
								"%s: writes %s, which the build reads, in code the reach doesn't take",
								at(node),
								variable.Name(),
							)] = true
						}
					})
				}
			}
			continue
		}
		eachWrite(file, info, true, func(root types.Object, node ast.Node) {
			if variable, ok := root.(*types.Var); ok && reached[variable] {
				findings[fmt.Sprintf(
					"%s: writes %s, which the build reads, in a file its key doesn't declare",
					at(node),
					variable.Name(),
				)] = true
			}
		})
		ast.Inspect(file, func(node ast.Node) bool {
			if name, ok := node.(*ast.Ident); ok {
				if variable, ok := info.Uses[name].(*types.Var); ok &&
					reached[variable] &&
					sharesStorage(variable.Type()) {
					findings[fmt.Sprintf(
						"%s: uses %s, which the build reads and a copy of which shares its storage, in a file its key doesn't declare",
						at(node),
						variable.Name(),
					)] = true
				}
			}
			return true
		})
	}
	// A reached function that writes a reached variable stores what its caller hands it, so a call from code the reach
	// doesn't take, before the window, would set what the build reads with a value nothing keys (Node's must on
	// b899f0c51c): each such call, or use as a value, in a file the census reads is a finding.
	writers := map[types.Object]string{}
	for object := range reached {
		if function, ok := object.(*types.Func); ok {
			if body, ok := bodies[function]; ok {
				eachWrite(body, info, true, func(root types.Object, _ ast.Node) {
					if variable, ok := root.(*types.Var); ok &&
						reached[variable] &&
						variable.Parent() == checked.Scope() &&
						!scheduled(variable, checked, scheduling) {
						writers[function] = variable.Name()
					}
				})
			}
		}
	}
	for _, file := range files {
		if !read(file) {
			continue
		}
		for _, declaration := range file.Decls {
			if takenByTheReach(declaration, info, reached) {
				continue
			}
			ast.Inspect(declaration, func(node ast.Node) bool {
				if name, ok := node.(*ast.Ident); ok {
					if written, ok := writers[info.Uses[name]]; ok {
						findings[fmt.Sprintf(
							"%s: calls %s, which writes %s that the build reads, from code the reach doesn't take",
							at(node),
							name.Name,
							written,
						)] = true
					}
				}
				return true
			})
		}
	}
	var census []string
	for finding, holds := range findings {
		if holds {
			census = append(census, finding)
		}
	}
	sort.Strings(census)
	return census, nil
}

// followedName is a function's name as a census entry names it: "Function", or "Type.Method" by its receiver's type.
func followedName(function *types.Func) string {
	receiver := function.Signature().Recv()
	if receiver == nil {
		return function.Name()
	}
	goType := receiver.Type()
	if pointer, ok := goType.(*types.Pointer); ok {
		goType = pointer.Elem()
	}
	if named, ok := types.Unalias(goType).(*types.Named); ok {
		return named.Obj().Name() + "." + function.Name()
	}
	return goType.String() + "." + function.Name()
}

// scheduled says whether variable is a package variable of checked that scheduling names.
func scheduled(variable *types.Var, checked *types.Package, scheduling map[string]string) bool {
	_, listed := scheduling[variable.Name()]
	return listed && variable.Parent() == checked.Scope()
}

// takenByTheReach says whether declaration runs as the reach does: a reached function or method, an init, or package
// variables the reach took, every one of them.
func takenByTheReach(declaration ast.Decl, info *types.Info, reached map[types.Object]bool) bool {
	switch declaration := declaration.(type) {
	case *ast.FuncDecl:
		return declaration.Recv == nil && declaration.Name.Name == "init" || reached[info.Defs[declaration.Name]]
	case *ast.GenDecl:
		if declaration.Tok != token.VAR {
			return true
		}
		for _, spec := range declaration.Specs {
			value, isValue := spec.(*ast.ValueSpec)
			if !isValue {
				// Invariant: go/parser puts only value specs in a var declaration.
				panic(fmt.Sprintf("a var declaration holds a %T, not a value spec", spec))
			}
			for _, name := range value.Names {
				if !reached[info.Defs[name]] {
					return false
				}
			}
		}
		return true
	}
	return false
}

// sharesStorage says whether a copy of a value of goType shares storage with it, so writing the copy writes the
// original: a pointer, slice, map, channel, function or interface, or a struct or array holding one.
func sharesStorage(goType types.Type) bool {
	// seen is the types already entered, so a type that holds itself ends the walk.
	seen := map[types.Type]bool{}
	var shares func(types.Type) bool
	shares = func(entered types.Type) bool {
		if seen[entered] {
			return false
		}
		seen[entered] = true
		switch underlying := entered.Underlying().(type) {
		case *types.Pointer, *types.Slice, *types.Map, *types.Chan, *types.Signature, *types.Interface:
			return true
		case *types.Array:
			return shares(underlying.Elem())
		case *types.Struct:
			for field := range underlying.Fields() {
				if shares(field.Type()) {
					return true
				}
			}
		}
		return false
	}
	return shares(goType)
}

// fileAt is the file of files holding position.
func fileAt(files []*ast.File, fileSet *token.FileSet, position token.Pos) *ast.File {
	for _, file := range files {
		if fileSet.File(file.Pos()) == fileSet.File(position) {
			return file
		}
	}
	return nil
}

// effective says whether code, an init's body or an initializer, writes a variable reached holds (M1: through an index,
// a selector, a star or its address) or calls anything but a builtin, a conversion or a pure constructor
// (pureConstructors).
func effective(code ast.Node, info *types.Info, reached map[types.Object]bool) bool {
	found := false
	eachWrite(code, info, false, func(root types.Object, _ ast.Node) {
		if reached[root] {
			found = true
		}
	})
	ast.Inspect(code, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.FuncLit:
			// A function literal is a value until it's called, and a call of it is a call through a value.
			return false
		case *ast.CallExpr:
			if typed, ok := info.Types[node.Fun]; ok && (typed.IsType() || typed.IsBuiltin()) {
				return true
			}
			if function := calledFunction(
				node,
				info,
			); function == nil || !slices.Contains(pureConstructors, function.FullName()) {
				found = true
			}
		}
		return !found
	})
	return found
}

// calledFunction is the function or method call names, or nil for a call through a value.
func calledFunction(call *ast.CallExpr, info *types.Info) *types.Func {
	switch function := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		called, _ := info.Uses[function].(*types.Func)
		return called
	case *ast.SelectorExpr:
		called, _ := info.Uses[function.Sel].(*types.Func)
		return called
	case *ast.IndexExpr:
		return calledFunction(&ast.CallExpr{Fun: function.X}, info)
	case *ast.IndexListExpr:
		return calledFunction(&ast.CallExpr{Fun: function.X}, info)
	}
	return nil
}

// eachWrite calls visit with the root object of each place code writes, and the node writing it (M1): an assignment's
// or an increment's target, a range's assigned key and value, a value whose address is taken, the first argument of
// copy, clear or delete, and the receiver a pointer method takes the address of. A root is the variable a target is
// reached through, by indexes, slices, field selectors and stars: runtimeFeatures for runtimeFeatures[0] = x, r for
// r.L.x = y. Function literals are entered when literals is set.
func eachWrite(code ast.Node, info *types.Info, literals bool, visit func(root types.Object, node ast.Node)) {
	target := func(expression ast.Expr, node ast.Node) {
		if root := writeRoot(expression, info); root != nil {
			visit(root, node)
		}
	}
	ast.Inspect(code, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.FuncLit:
			return literals
		case *ast.AssignStmt:
			if node.Tok != token.DEFINE {
				for _, left := range node.Lhs {
					target(left, node)
				}
			}
		case *ast.IncDecStmt:
			target(node.X, node)
		case *ast.RangeStmt:
			if node.Tok == token.ASSIGN {
				for _, assigned := range []ast.Expr{node.Key, node.Value} {
					if assigned != nil {
						target(assigned, node)
					}
				}
			}
		case *ast.UnaryExpr:
			if node.Op == token.AND {
				target(node.X, node)
			}
		case *ast.CallExpr:
			if builtin, ok := info.Uses[identOf(node.Fun)].(*types.Builtin); ok && len(node.Args) > 0 {
				switch builtin.Name() {
				case "copy", "clear", "delete":
					target(node.Args[0], node)
				}
			}
		case *ast.SelectorExpr:
			// A pointer method called on an addressable value takes its address.
			if selection := info.Selections[node]; selection != nil && selection.Kind() == types.MethodVal {
				if method, ok := selection.Obj().(*types.Func); ok {
					if _, pointer := method.Signature().Recv().Type().(*types.Pointer); pointer {
						if _, already := selection.Recv().Underlying().(*types.Pointer); !already {
							target(node.X, node)
						}
					}
				}
			}
		}
		return true
	})
}

// identOf is the identifier expression names, through parentheses, or nil.
func identOf(expression ast.Expr) *ast.Ident {
	name, _ := ast.Unparen(expression).(*ast.Ident)
	return name
}

// writeRoot is the variable a write to expression writes through, or nil when it isn't one (a call's result).
func writeRoot(expression ast.Expr, info *types.Info) types.Object {
	// written walks from expression down to the variable it writes through.
	written := expression
	for {
		switch place := ast.Unparen(written).(type) {
		case *ast.Ident:
			if object := info.Uses[place]; object != nil {
				return object
			}
			return info.Defs[place]
		case *ast.IndexExpr:
			written = place.X
		case *ast.IndexListExpr:
			written = place.X
		case *ast.SliceExpr:
			written = place.X
		case *ast.StarExpr:
			written = place.X
		case *ast.SelectorExpr:
			if selection := info.Selections[place]; selection != nil {
				if selection.Kind() != types.FieldVal {
					return nil
				}
				written = place.X
				continue
			}
			// A qualified name: another package's variable.
			return info.Uses[place.Sel]
		default:
			return nil
		}
	}
}

// declares says whether file, an absolute path, is one declared names, relative to root, or under a directory it names.
func declares(root string, declared []string, file string) bool {
	relative, relativePathError := filepath.Rel(root, file)
	if relativePathError != nil {
		return false
	}
	relative = filepath.ToSlash(relative)
	for _, name := range declared {
		if relative == name || strings.HasPrefix(relative, strings.TrimSuffix(name, "/")+"/") {
			return true
		}
	}
	return false
}

// receiverName is a method declaration's receiver type's name with a dot, or "" for a function.
func receiverName(declaration *ast.FuncDecl) string {
	if declaration.Recv == nil || len(declaration.Recv.List) == 0 {
		return ""
	}
	receiver := declaration.Recv.List[0].Type
	if star, ok := receiver.(*ast.StarExpr); ok {
		receiver = star.X
	}
	if index, ok := receiver.(*ast.IndexExpr); ok {
		receiver = index.X
	}
	if name, ok := receiver.(*ast.Ident); ok {
		return name.Name + "."
	}
	return ""
}

// censusTypes is the export data the census type-checks against (censusExports, censusImports), and whether
// internal/native's test binary links this package or agreementproducts, the lean callers of native's code.
func censusTypes(test *testing.T) (exports map[string]string, tree []string, testsBuildLean bool) {
	test.Helper()
	exports, tree, listed, censusImportsError := censusImports(censusExports(test))
	if censusImportsError != nil {
		test.Fatal(censusImportsError)
	}
	if !listed[modulePath+"/internal/native"] {
		test.Fatal("the census's export data doesn't list internal/native")
	}
	return exports, tree, listed[modulePath+"/internal/native/runtimeproducts"] ||
		listed[modulePath+"/internal/native/agreementproducts"]
}

// runtimeCensusTypes is censusTypes for internal/native_runtime (runtimeCensusExports): its export data, and whether
// its test binary links this package or agreementproducts, which it can't, since both import it.
func runtimeCensusTypes(test *testing.T) (exports map[string]string, tree []string, testsBuildLean bool) {
	test.Helper()
	exports, tree, listed, censusImportsError := censusImports(runtimeCensusExports(test))
	if censusImportsError != nil {
		test.Fatal(censusImportsError)
	}
	if !listed[modulePath+"/internal/native_runtime"] {
		test.Fatal("the runtime census's export data doesn't list internal/native_runtime")
	}
	return exports, tree, listed[modulePath+"/internal/native/runtimeproducts"] ||
		listed[modulePath+"/internal/native/agreementproducts"]
}

// repositoryRoot is the tree this package sits in, three directories up.
func repositoryRoot(test *testing.T) string {
	test.Helper()
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	return root
}

// An archive's build reaches nothing of internal/native_runtime but the files its key declares (runtimeFiles), and no
// package of the tree but buildcache's slice, so its lean recipe keys all the code that makes it and no compiler file
// (Node's rails on #earlycut): what native_runtime.RuntimeRequest.Build reaches, every init and initializer that writes
// what it reads or calls anything, no environment but runtimeEnvironment's, and nothing the census can't follow. It's
// one of the two tests buildcache's leanCallers names as this package's census, the gate that opens the lean recipe,
// runtimeproducts' import closure, to an archive (#gr5y0yf item 1), with
// TestTheArchivesBuildPathReadsOnlyWhatItsKeyHolds, the other, holding the path to it. Mutants: jobserver.go left out
// of runtimeFiles; an environment read planted in CompileRuntime.
func TestTheRuntimeBuildReachesOnlyItsDeclaredFiles(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	exports, tree, testsBuildLean := runtimeCensusTypes(test)
	census, leanCensusError := leanCensus(
		root,
		filepath.Join(root, "internal", "native_runtime"),
		modulePath+"/internal/native_runtime",
		"RuntimeRequest.Build",
		runtimeFiles,
		exports,
		tree,
		testsBuildLean,
		schedulingState,
		runtimeEnvironment,
		false,
		nil,
	)
	if leanCensusError != nil {
		test.Fatal(leanCensusError)
	}
	if len(census) > 0 {
		test.Fatalf("the runtime archive's build reaches past what its key declares:\n%s", strings.Join(census, "\n"))
	}
}

// buildPath are the entries of an archive's path to its build, by package, each held by a census of its package's own
// (TestTheArchivesBuildPathReadsOnlyWhatItsKeyHolds), and what each may reach of the next: runtimeproducts' product
// tests and supplier, a program region's archive (ProgramArchive) and cmd/adamic's (CommandArchive), native_runtime's
// request and the build its window runs, the resolution a request's options are compared to a variant's by
// (ResolveTarget), and the jobserver handed to it. Every exported function of runtimeproducts is one of its entries.
var buildPath = map[string][]string{
	modulePath + "/internal/native/runtimeproducts": {
		"Build",
		"Supply",
		"Find",
		"Archive",
		"ProgramArchive",
		"CommandArchive",
		"Inputs",
		"Declared",
	},
	modulePath + "/internal/native_runtime": {
		"RuntimeRequestFor",
		"RuntimeRequest.Build",
		"OpenJobserver",
		"UseJobserver",
		"ResolveTarget",
	},
	modulePath + "/internal/ccjobserver": {"Process"},
}

func TestProduct_RuntimeProductsCensusExports(test *testing.T) {
	test.Parallel()
	buildcache.GoExports(test, "./internal/native/runtimeproducts")
}

// runtimeproductsEnvironment, requestEnvironment and jobserverEnvironment are the environment variables each package of
// an archive's path may name, each with its reason: one that never reaches what an archive is built from, or one whose
// value the archive's key holds.
var runtimeproductsEnvironment = map[string]string{
	"ADAMIC_ORACLE_WASI": "decides only whether a wasm variant's product test runs or skips (variantNamed), never what an archive is built from",
}
var requestEnvironment = map[string]string{
	"ADAMIC_BUILD_LOG":      buildLogReading,
	"WASI_SYSROOT":          "a wasm request's --sysroot flag, exactly what the variable holds and none on another request (TestTheSysrootReadIsTheSysrootFlag), a part of the request's Portable the key holds (TestRuntimeProductKeyHoldsEveryPart), relocated from the compiler's installation, and the compiler beside it, which the key holds by its report; otherwise it only refuses a request (ValidateOptions)",
	"ADAMIC_PROGRAM_REGION": "only refuses a request for options a program region can't take (ValidateOptions), never reaches a flag or a byte (TestAProgramRegionOnlyRefusesARequest)",
	"GOOS":                  buildPlatformReading,
	"GOARCH":                buildPlatformReading,
}
var jobserverEnvironment = map[string]string{
	"ADAMIC_CC_JOBSERVER": "names the FIFO of the compile token pool handed to the build: when clang runs, never what it writes (TestTheJobserverNeverReachesAnArchivesBytes)",
}

// requestState are internal/native_runtime's package variables an archive's request reads that code outside its reach
// may write, each with its reason: the build's own scheduling, what decides only when a compile runs or what a request
// remembers of one whose result the key holds, and the embedded runtime the request reads its files from.
var requestState = map[string]string{
	"jobserver":        schedulingState["jobserver"],
	"processJobserver": "the process's compile token pool the header scan behind RuntimeRequestFor runs clang -M under (UseJobserver): when it runs, never what it lists",
	"headerScans":      "the process's memo of the header scan, found by the runtime key of the same sources, flags and compiler and handed out only while each header it lists holds what it hashed (headersHold, TestARewrittenHeaderMovesAHeldScan): what it holds is the request's headers part, which the key holds (TestRuntimeProductKeyHoldsEveryPart)",
	"ErrJobserverSet":  "the error UseJobserver returns for a second jobserver, which fails the process's setup before any compile, never reaches one",
	"Sources":          "the runtime's C, which go:embed fills when the package is built: a request reads its files from it, and each file is a part of the request's key by what it holds (runtimeSourceParts), so whatever it held, its bytes are keyed as they are, never built under another's key",
}

// jobserverState are ccjobserver's package variables that decide when a compile runs, never what one writes.
var jobserverState = map[string]string{
	"process": "the jobserver ADAMIC_CC_JOBSERVER names, handed to the build: when clang runs, never what it writes (TestTheJobserverNeverReachesAnArchivesBytes)",
	"failed":  "why that jobserver couldn't be opened, which fails the build rather than running it unbounded",
}

// productsState are runtimeproducts' exported tables an archive's path reads, each with its reason.
var productsState = map[string]string{
	"Sets":            "decides which archives are asked for and built ahead; each request's features are its key's flags (TestRuntimeProductKeyHoldsEveryFeatureAndOption), so a write elsewhere asks for another archive, never other bytes under one key",
	"Variants":        "decides which options archives are asked for with; each request's options are its key's flags (TestRuntimeProductKeyHoldsEveryFeatureAndOption), so a write elsewhere asks for another archive, never other bytes under one key",
	"ProgramVariants": "decides which options a program region's archives are asked for with (ProgramArchive); each request's options are its key's flags, a program region's -DADAMIC_PROGRAM_REGION among them (TestAProgramRegionKeysItsArchiveApart), so a write elsewhere asks for another archive, never other bytes under one key",
	"CommandVariants": "decides which options cmd/adamic's archives are asked for with (CommandArchive); each request's options are its key's flags, as Inputs holds every portable part of the request (cmd/adamic's TestCommandRuntimeProductKeyHoldsEveryPart), so a write elsewhere asks for another archive, never other bytes under one key",
}

// An archive's path to its build reads nothing in process that its key doesn't hold (Node's must 2 on #gr5y0yf item 1):
// from runtimeproducts' product tests and its supplier, through native_runtime's request and the jobserver to the build
// its window runs, no environment but what each package's list names with its reason, no package variable of another
// package, no package variable written outside its initializer or exported but what each package's state names with
// its reason, and nothing the census can't follow. clang's environment is toolchain.Environment's, buildcache's slice.
// Each package of the path is held by a census of its own from the entries buildPath names, and a reach into another
// package must be one of that package's entries. Its recipe is the import closure (buildcache's leanRecipeOf), so
// declared is each package whole. A program region's archive (ProgramArchive) is one of its entries, so its path is
// held as the rest are: ADAMIC_PROGRAM_REGION is read on it only as the refusal requestEnvironment names, and its
// options reach the archive as a flag (TestAProgramRegionKeysItsArchiveApart). cmd/adamic's archive (CommandArchive) is
// another, its options its key's flags as every variant's are. Every exported function of runtimeproducts is an entry,
// since each is a way into an archive's build from another package. It's the other test buildcache's leanCallers names
// as this package's census, beside TestTheRuntimeBuildReachesOnlyItsDeclaredFiles. Mutants that each fail it: an
// os.Getenv planted in Build; Build reading another package's variable; native_runtime's entries left without
// UseJobserver; ProgramArchive or CommandArchive left out of buildPath.
func TestTheArchivesBuildPathReadsOnlyWhatItsKeyHolds(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	nativeExports, nativeTree, _ := censusTypes(test)
	runtimeExports, runtimeTree, runtimeLean := runtimeCensusTypes(test)
	ownExports, ownTree, _, censusImportsError := censusImports(
		buildcache.GoExports(test, "./internal/native/runtimeproducts"),
	)
	if censusImportsError != nil {
		test.Fatal(censusImportsError)
	}
	followed := maps.Clone(buildPath)
	type pathPackage struct {
		exports     map[string]string
		tree        []string
		lean        bool
		scheduling  map[string]string
		environment map[string]string
	}
	packages := map[string]pathPackage{
		modulePath +
			"/internal/native/runtimeproducts": {ownExports, ownTree, true, productsState, runtimeproductsEnvironment},
		modulePath + "/internal/native_runtime": {
			runtimeExports,
			runtimeTree,
			runtimeLean,
			requestState,
			requestEnvironment,
		},
		modulePath + "/internal/ccjobserver": {
			nativeExports,
			nativeTree,
			false,
			jobserverState,
			jobserverEnvironment,
		},
	}
	var findings []string
	for _, path := range slices.Sorted(maps.Keys(buildPath)) {
		relative := strings.TrimPrefix(path, modulePath+"/")
		held := packages[path]
		for _, entry := range buildPath[path] {
			census, leanCensusError := leanCensus(
				root,
				filepath.Join(root, filepath.FromSlash(relative)),
				path,
				entry,
				[]string{relative},
				held.exports,
				held.tree,
				held.lean,
				held.scheduling,
				held.environment,
				false,
				followed,
			)
			if leanCensusError != nil {
				test.Fatalf("%s %s: %v", relative, entry, leanCensusError)
			}
			for _, finding := range census {
				findings = append(findings, relative+" "+entry+": "+finding)
			}
		}
	}
	findings = append(
		findings,
		unfollowedEntries(test, root, buildPath[modulePath+"/internal/native/runtimeproducts"])...,
	)
	if len(findings) > 0 {
		test.Fatalf("an archive's path to its build reads past what its key holds:\n%s", strings.Join(findings, "\n"))
	}
}

// unfollowedEntries are runtimeproducts' exported functions entries doesn't name, each a way into an archive's build
// from another package that no census follows, read from its files as the line builds them (linux/amd64).
func unfollowedEntries(test *testing.T, root string, entries []string) []string {
	test.Helper()
	context := build.Default
	context.GOOS, context.GOARCH = "linux", "amd64"
	directory := filepath.Join(root, "internal", "native", "runtimeproducts")
	listed, importError := context.ImportDir(directory, 0)
	if importError != nil {
		test.Fatal(importError)
	}
	var findings []string
	for _, name := range listed.GoFiles {
		file, parseFileError := parser.ParseFile(
			token.NewFileSet(),
			filepath.Join(directory, name),
			nil,
			parser.SkipObjectResolution,
		)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if ok &&
				function.Recv == nil &&
				function.Name.IsExported() &&
				!slices.Contains(entries, function.Name.Name) {
				findings = append(findings, fmt.Sprintf(
					"internal/native/runtimeproducts %s: exported, a way into an archive's build, and no entry of buildPath, so no census follows it",
					function.Name.Name,
				))
			}
		}
	}
	return findings
}

// The one environment variable whose value reaches an archive's request, WASI_SYSROOT, reaches it as the --sysroot flag
// and nothing else: a wasm variant's request carries exactly one, holding exactly what the variable holds, as a flag of
// its Parts, the same one relocated to <compiler>/share/wasi-sysroot in its Portable, which its key holds, and its
// compiler is the clang beside it, which the key holds by its report; every other variant's request carries none. Two
// installations in two places carry their own sysroot each, and one Portable. The installations are stand-ins
// (fakeWasiSdk), so it runs where no wasi-sdk is installed. Mutants that each fail it: Flags spelling the flag from
// anything but the variable as it's set (a trailing slash added); a sysroot flag on a native target.
// Not parallel: it sets WASI_SYSROOT, which is process-wide.
func TestTheSysrootReadIsTheSysrootFlag(test *testing.T) {
	var portable []string
	for _, installation := range []string{fakeWasiSdk(test), fakeWasiSdk(test)} {
		test.Setenv("WASI_SYSROOT", filepath.Join(installation, "share", "wasi-sysroot"))
		for _, variant := range Variants {
			request, runtimeRequestForError := native_runtime.RuntimeRequestFor(variant.Options)
			if runtimeRequestForError != nil {
				test.Fatalf("%s: %v", variant.Name, runtimeRequestForError)
			}
			var sysroots []string
			var portableSysroots []string
			for _, part := range request.Parts {
				if strings.HasPrefix(part, "flag --sysroot") {
					sysroots = append(sysroots, part)
				}
			}
			for _, part := range request.Portable {
				if strings.HasPrefix(part, "flag --sysroot") {
					portableSysroots = append(portableSysroots, part)
				}
			}
			if variant.Options.Target != "wasm32-wasi" {
				if len(sysroots) > 0 || len(portableSysroots) > 0 {
					test.Errorf("the %s request carries a sysroot: %q, %q", variant.Name, sysroots, portableSysroots)
				}
				continue
			}
			if want := []string{"flag --sysroot=" + os.Getenv("WASI_SYSROOT")}; !slices.Equal(sysroots, want) {
				test.Errorf("the %s request's sysroot flags are %q, want %q", variant.Name, sysroots, want)
			}
			if want := []string{"flag --sysroot=<compiler>/share/wasi-sysroot"}; !slices.Equal(portableSysroots, want) {
				test.Errorf(
					"the %s request's portable sysroot flags are %q, want %q",
					variant.Name,
					portableSysroots,
					want,
				)
			}
			if want := filepath.Join(installation, "bin", "clang"); request.Compiler != want {
				test.Errorf(
					"the %s request's compiler is %s, want %s beside the sysroot",
					variant.Name,
					request.Compiler,
					want,
				)
			}
			if variant.Name == "wasm" {
				portable = append(portable, strings.Join(request.Portable, "\n"))
			}
		}
	}
	if len(portable) != 2 || portable[0] != portable[1] {
		test.Errorf("two installations' wasm requests key apart:\n%s", strings.Join(portable, "\n--\n"))
	}
}

// ADAMIC_PROGRAM_REGION only ever refuses an archive's request and never changes its bytes: set, every variant's
// request is refused as one a program region can't take (a wasm target, a request reactor), or is the request it is
// unset, every part of its key, its portable parts, compiler, archiver and options alike, and what the request's build
// compiles is its Parts' files and flags with that compiler, so its bytes are the same. The wasm variants ask a
// stand-in installation (fakeWasiSdk), so they're asked where no wasi-sdk is installed. Mutants that each fail it:
// Flags adding -DADAMIC_PROGRAM_REGION when the variable is set; ValidateOptions refusing no variant for it.
// Not parallel: it sets ADAMIC_PROGRAM_REGION and WASI_SYSROOT, which are process-wide.
func TestAProgramRegionOnlyRefusesARequest(test *testing.T) {
	test.Setenv("WASI_SYSROOT", filepath.Join(fakeWasiSdk(test), "share", "wasi-sysroot"))
	refused := 0
	for _, variant := range Variants {
		test.Setenv("ADAMIC_PROGRAM_REGION", "")
		unset, runtimeRequestForError := native_runtime.RuntimeRequestFor(variant.Options)
		if runtimeRequestForError != nil {
			test.Fatalf("%s, the variable unset: %v", variant.Name, runtimeRequestForError)
		}
		test.Setenv("ADAMIC_PROGRAM_REGION", "1")
		set, runtimeRequestForError := native_runtime.RuntimeRequestFor(variant.Options)
		if runtimeRequestForError != nil {
			if !strings.Contains(runtimeRequestForError.Error(), "Program regions require a one-shot native CLI") {
				test.Errorf(
					"%s, the variable set, failed for another reason than a program region's refusal: %v",
					variant.Name,
					runtimeRequestForError,
				)
			}
			refused++
			continue
		}
		if !slices.Equal(set.Parts, unset.Parts) ||
			!slices.Equal(set.Portable, unset.Portable) ||
			set.Compiler != unset.Compiler ||
			set.Archiver != unset.Archiver ||
			set.Options != unset.Options {
			var moved []string
			for _, part := range unset.Parts {
				if !slices.Contains(set.Parts, part) {
					moved = append(moved, "unset alone: "+part)
				}
			}
			for _, part := range set.Parts {
				if !slices.Contains(unset.Parts, part) {
					moved = append(moved, "set alone: "+part)
				}
			}
			test.Errorf(
				"%s: the variable set moved the request (compiler %s, then %s; options %+v, then %+v):\n%s",
				variant.Name,
				unset.Compiler,
				set.Compiler,
				unset.Options,
				set.Options,
				strings.Join(moved, "\n"),
			)
		}
	}
	if refused == 0 {
		test.Error(
			"the variable set refused no variant; want the wasm variants refused, as a program region can't take them",
		)
	}
}

// fakeWasiSdk is a stand-in wasi-sdk installation for a test that asks native for a wasm request: its sysroot under
// share/wasi-sysroot, and bin/clang, which reports the pinned release's version (native_runtime's wasiClangVersion) and
// lists no header for a scan, so a request reads only what the census holds of it, with nothing compiled.
func fakeWasiSdk(test *testing.T) string {
	test.Helper()
	installation, resolveSymlinksError := filepath.EvalSymlinks(test.TempDir())
	if resolveSymlinksError != nil {
		test.Fatal(resolveSymlinksError)
	}
	if createDirectoryError := os.MkdirAll(
		filepath.Join(installation, "share", "wasi-sysroot"),
		0o755,
	); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if createDirectoryError := os.MkdirAll(filepath.Join(installation, "bin"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	clang := "#!/bin/sh\nfor argument in \"$@\"; do\n\tif [ \"$argument\" = --version ]; then\n\t\techo 'clang version 20.1.8-wasi-sdk (a stand-in)'\n\t\texit 0\n\tfi\ndone\n"
	if writeError := os.WriteFile(
		filepath.Join(installation, "bin", "clang"),
		[]byte(clang),
		0o755,
	); writeError != nil {
		test.Fatal(writeError)
	}
	return installation
}

// A program region's archive is keyed apart from the plain one by what the region changes in it, its flag (Node's
// condition 1 on the program region archives): native_runtime.RuntimeRequestFor turns options.ProgramRegion into
// -DADAMIC_PROGRAM_REGION among the request's flags, which RuntimeRequest.Build compiles with and its Portable holds,
// so Inputs holds it. For each region variant, its request and the one with ProgramRegion off differ in Inputs by that
// flag, and by the headers part if the flag reaches what the compile includes, and nothing else, and their name keys
// and their keys for this machine differ. Mutant: Inputs dropping the flag.
func TestAProgramRegionKeysItsArchiveApart(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	const flag = "flag -DADAMIC_PROGRAM_REGION"
	regions := 0
	for _, variant := range ProgramVariants {
		if !variant.Options.ProgramRegion {
			continue
		}
		regions++
		withoutRegion := variant.Options
		withoutRegion.ProgramRegion = false
		region, runtimeRequestForError := native_runtime.RuntimeRequestFor(variant.Options)
		if runtimeRequestForError != nil {
			test.Fatalf("%s: %v", variant.Name, runtimeRequestForError)
		}
		plain, runtimeRequestForError := native_runtime.RuntimeRequestFor(withoutRegion)
		if runtimeRequestForError != nil {
			test.Fatalf("%s without its region: %v", variant.Name, runtimeRequestForError)
		}
		regionInputs, plainInputs := Inputs(region), Inputs(plain)
		if !slices.Contains(regionInputs.Flags, flag) || slices.Contains(plainInputs.Flags, flag) {
			test.Errorf(
				"%s: the region's Inputs hold %q: %v, the plain one's: %v; want the region's alone",
				variant.Name,
				flag,
				slices.Contains(regionInputs.Flags, flag),
				slices.Contains(plainInputs.Flags, flag),
			)
		}
		for _, sides := range [][2]buildcache.Inputs{{regionInputs, plainInputs}, {plainInputs, regionInputs}} {
			for _, part := range sides[0].Flags {
				if part != flag && !strings.HasPrefix(part, "headers ") && !slices.Contains(sides[1].Flags, part) {
					test.Errorf(
						"%s: the requests with and without the region differ by %.80q too, not the region's flag",
						variant.Name,
						part,
					)
				}
			}
		}
		if !slices.Equal(regionInputs.Files, plainInputs.Files) ||
			!slices.Equal(regionInputs.Toolchain, plainInputs.Toolchain) ||
			regionInputs.Name != plainInputs.Name {
			test.Errorf(
				"%s: the requests with and without the region differ beyond their flags: %+v and %+v",
				variant.Name,
				regionInputs,
				plainInputs,
			)
		}
		if buildcache.NameKey(root, regionInputs) == buildcache.NameKey(root, plainInputs) {
			test.Errorf("%s: the region's archive and the plain one share a name key", variant.Name)
		}
		regionKey, keyError := buildcache.Key(root, regionInputs)
		if keyError != nil {
			test.Fatal(keyError)
		}
		plainKey, keyError := buildcache.Key(root, plainInputs)
		if keyError != nil {
			test.Fatal(keyError)
		}
		if regionKey == plainKey {
			test.Errorf("%s: the region's archive and the plain one share a key", variant.Name)
		}
	}
	if regions == 0 {
		test.Fatal("ProgramVariants names no program region")
	}
}

// ProgramArchive and CommandArchive each fail the test that asks for an archive they don't declare, by the guard's own
// words, before any request is made: a feature set Sets doesn't hold, or options their list, ProgramVariants or
// CommandVariants, doesn't. Both lists are apart from Variants: each is refused by Declared, so Supply, which a native
// build mid-test asks, never builds a program region's archive or cmd/adamic's. Mutants that each fail it: either guard
// dropped; a program region's options, or cmd/adamic's debug options, added to Variants.
func TestALeanArchiveRefusesWhatItDoesntDeclare(test *testing.T) {
	test.Parallel()
	for name, ask := range map[string]struct {
		archive  func(test testing.TB, options native_runtime.Options, features []string) string
		options  native_runtime.Options
		features []string
		want     string
	}{
		"a feature set Sets doesn't hold": {
			ProgramArchive,
			ProgramVariants[0].Options,
			[]string{"ADAMIC_NO_SUCH_FEATURE"},
			"undeclared Program runtime feature set: [ADAMIC_NO_SUCH_FEATURE]",
		},
		"options ProgramVariants don't hold": {
			ProgramArchive,
			native_runtime.Options{ProgramRegion: true, Target: "wasm32-wasi"},
			nil,
			"undeclared Program runtime options: ",
		},
		"a feature set Sets doesn't hold for cmd/adamic": {
			CommandArchive,
			CommandVariants[0].Options,
			[]string{"ADAMIC_NO_SUCH_FEATURE"},
			"undeclared Command runtime feature set: [ADAMIC_NO_SUCH_FEATURE]",
		},
		"options CommandVariants don't hold": {
			CommandArchive,
			native_runtime.Options{Debug: true},
			nil,
			"undeclared Command runtime options: ",
		},
	} {
		recorder := &stoppingRecorder{TB: test}
		func() {
			defer recorder.recover()
			directory := ask.archive(recorder, ask.options, ask.features)
			test.Errorf("%s: the archive was built: %s", name, directory)
		}()
		if !strings.Contains(recorder.failed, ask.want) {
			test.Errorf("%s: the archive failed with %q, want %q", name, recorder.failed, ask.want)
		}
	}
	for _, variant := range slices.Concat(ProgramVariants, CommandVariants) {
		if Declared(native_runtime.RuntimeRequest{Options: variant.Options}) == nil {
			test.Errorf(
				"Declared takes %s's options %+v, so Supply would build its archive mid-test",
				variant.Name,
				variant.Options,
			)
		}
	}
}

// A stoppingRecorder is a testing.TB whose Fatal, Fatalf and Skipf record what they're given and stop the caller there,
// as the testing package's do, so a test can read what a helper of this package failed with.
type stoppingRecorder struct {
	testing.TB
	failed string
}

// stopped is what a stoppingRecorder panics with to stop its caller, which recover takes back.
type stopped struct{}

func (recorder *stoppingRecorder) Helper() {
	// A recorder keeps only the message it's given, with no frames of its own to leave out of it.
}

func (recorder *stoppingRecorder) Fatal(arguments ...any) {
	recorder.failed = fmt.Sprint(arguments...)
	panic(stopped{})
}

func (recorder *stoppingRecorder) Fatalf(format string, arguments ...any) {
	recorder.failed = fmt.Sprintf(format, arguments...)
	panic(stopped{})
}

func (recorder *stoppingRecorder) Skipf(format string, arguments ...any) {
	recorder.failed = "skipped: " + fmt.Sprintf(format, arguments...)
	panic(stopped{})
}

// recover, deferred, takes back a stoppingRecorder's stop and lets any other panic go on.
func (recorder *stoppingRecorder) recover() {
	if recovered := recover(); recovered != nil {
		if _, ok := recovered.(stopped); !ok {
			panic(recovered)
		}
	}
}

// internal/oracle makes no runtime archive of its own: none of its files, its test files with them, builds a
// native_runtime.RuntimeRequest, so every archive its tests link is built here, lean, keyed by runtimeproducts' import
// closure (buildcache's leanRecipeOf), which holds no file of internal/oracle (buildcache's
// TestALeanRecipeIsTheCodeThatMakesTheBuild), and an edit of an oracle test leaves every archive's key alone. Its
// program region's archives were built there with buildcache.Product, keyed by oracle's whole test binary, so an edit
// of any oracle test rebuilt all 54; they're asked of ProgramArchive now, by the product shards and the builds that
// link them alike. The scan itself is held on a file of its own holding that old build. Mutant: oracle's program region
// archives built with buildcache.Product again.
func TestOracleMakesNoArchiveOfItsOwn(test *testing.T) {
	test.Parallel()
	findings, asked, archivesMadeInError := archivesMadeIn(
		filepath.Join(repositoryRoot(test), "internal", "oracle"),
		"ProgramArchive",
	)
	if archivesMadeInError != nil {
		test.Fatal(archivesMadeInError)
	}
	if len(findings) > 0 {
		test.Errorf(
			"internal/oracle builds a runtime archive of its own, keyed by its test binary rather than runtimeproducts' lean recipe:\n%s",
			strings.Join(findings, "\n"),
		)
	}
	if asked == 0 {
		test.Error(
			"no file of internal/oracle asks ProgramArchive for a program region's archive, so the scan read nothing it should",
		)
	}
	fixture := test.TempDir()
	old := "package oracle\n\nimport (\n\t\"testing\"\n\n\t\"github.com/system-inc/adamic/internal/buildcache\"\n" +
		"\t\"github.com/system-inc/adamic/internal/ccjobserver\"\n" +
		"\t\"github.com/system-inc/adamic/internal/native/runtimeproducts\"\n" +
		"\t\"github.com/system-inc/adamic/internal/native_runtime\"\n)\n\n" +
		"func programRegionRuntime(t *testing.T, options native_runtime.Options, features []string) string {\n" +
		"\trequest, err := native_runtime.RuntimeRequestFor(options, features...)\n\tif err != nil {\n" +
		"\t\tt.Fatal(err)\n\t}\n\tjobserver, err := ccjobserver.Process()\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n" +
		"\treturn buildcache.Product(t, runtimeproducts.Inputs(request), func(directory string) error { return request.Build(directory, 1, jobserver) })\n}\n"
	if writeError := os.WriteFile(
		filepath.Join(fixture, "program_region_products_test.go"),
		[]byte(old),
		0o644,
	); writeError != nil {
		test.Fatal(writeError)
	}
	if found, _, archivesMadeInError := archivesMadeIn(
		fixture,
		"ProgramArchive",
	); archivesMadeInError != nil || len(found) != 1 {
		test.Errorf(
			"the scan of oracle's old program region build found %q (%v), want its one request.Build",
			found,
			archivesMadeInError,
		)
	}
}

// cmd/adamic makes no runtime archive of its own, as internal/oracle makes none (TestOracleMakesNoArchiveOfItsOwn): the
// one only it reads, its debug build's, is asked of CommandArchive and built here, lean, and each it shares is found by
// buildcache.BuiltElsewhere, built by its owner. Its debug archive was built there with buildcache.Product, keyed by
// cmd/adamic's whole test binary, the compiler with it, so nearly every compiler change rebuilt it. The scan itself is
// held on a file of its own holding that old build. Mutant: cmd/adamic's debug archive built with buildcache.Product
// again.
func TestCommandMakesNoArchiveOfItsOwn(test *testing.T) {
	test.Parallel()
	findings, asked, archivesMadeInError := archivesMadeIn(
		filepath.Join(repositoryRoot(test), "cmd", "adamic"),
		"CommandArchive",
	)
	if archivesMadeInError != nil {
		test.Fatal(archivesMadeInError)
	}
	if len(findings) > 0 {
		test.Errorf(
			"cmd/adamic builds a runtime archive of its own, keyed by its test binary rather than runtimeproducts' lean recipe:\n%s",
			strings.Join(findings, "\n"),
		)
	}
	if asked == 0 {
		test.Error(
			"no file of cmd/adamic asks CommandArchive for its debug build's archive, so the scan read nothing it should",
		)
	}
	fixture := test.TempDir()
	old := "package main\n\nimport (\n\t\"testing\"\n\n\t\"github.com/system-inc/adamic/internal/buildcache\"\n" +
		"\t\"github.com/system-inc/adamic/internal/ccjobserver\"\n" +
		"\t\"github.com/system-inc/adamic/internal/native/runtimeproducts\"\n" +
		"\t\"github.com/system-inc/adamic/internal/native_runtime\"\n)\n\n" +
		"func commandRuntimeProduct(t *testing.T, options native_runtime.Options, owner string) {\n" +
		"\trequest, err := native_runtime.RuntimeRequestFor(options)\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n" +
		"\tjobserver, err := ccjobserver.Process()\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n" +
		"\tbuild := func(directory string) error { return request.Build(directory, 4, jobserver) }\n\tif owner != \"\" {\n\t\tbuildcache.BuiltElsewhere(t, \"the archive\", runtimeproducts.Inputs(request), owner, build)\n\t} else {\n\t\tbuildcache.Product(t, runtimeproducts.Inputs(request), build)\n\t}\n}\n"
	if writeError := os.WriteFile(filepath.Join(fixture, "runtimes_test.go"), []byte(old), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if found, _, archivesMadeInError := archivesMadeIn(
		fixture,
		"CommandArchive",
	); archivesMadeInError != nil || len(found) != 1 {
		test.Errorf(
			"the scan of cmd/adamic's old debug archive build found %q (%v), want its one request.Build",
			found,
			archivesMadeInError,
		)
	}
}

// archivesMadeIn is each place a Go file of directory, test files with them, builds a runtime archive: Build named on a
// request a function there holds, a value of native_runtime.RuntimeRequestFor or a parameter or variable of
// native_runtime.RuntimeRequest's type, and how many calls there ask runtimeproducts' function named asking
// (ProgramArchive or CommandArchive) for one. A Build in a function literal handed straight to
// buildcache.BuiltElsewhere finds an archive and makes none: under the trace that build never runs, and the archive is
// its owner's, as runtimeproducts' Find finds it.
func archivesMadeIn(directory, asking string) (findings []string, asked int, archivesMadeInError error) {
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		return nil, 0, readDirectoryError
	}
	fileSet := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		file, parseFileError := parser.ParseFile(
			fileSet,
			filepath.Join(directory, entry.Name()),
			nil,
			parser.SkipObjectResolution,
		)
		if parseFileError != nil {
			return nil, 0, parseFileError
		}
		nativeName, productsName, buildcacheName := "", "", ""
		for _, imported := range file.Imports {
			path, unquoteError := strconv.Unquote(imported.Path.Value)
			if unquoteError != nil {
				return nil, 0, fmt.Errorf("%s: an import path that isn't a string: %w", entry.Name(), unquoteError)
			}
			name := ""
			if imported.Name != nil {
				name = imported.Name.Name
			}
			switch path {
			case modulePath + "/internal/native_runtime":
				nativeName = cmp.Or(name, "native_runtime")
			case modulePath + "/internal/native/runtimeproducts":
				productsName = cmp.Or(name, "runtimeproducts")
			case modulePath + "/internal/buildcache":
				buildcacheName = cmp.Or(name, "buildcache")
			}
		}
		qualified := func(expression ast.Expr, packagePath, name string) bool {
			selector, ok := ast.Unparen(expression).(*ast.SelectorExpr)
			if !ok || packagePath == "" {
				return false
			}
			qualifier, ok := selector.X.(*ast.Ident)
			return ok && qualifier.Name == packagePath && selector.Sel.Name == name
		}
		isRequest := func(expression ast.Expr) bool {
			// named is the type expression with a pointer's star taken off.
			named := expression
			if star, ok := expression.(*ast.StarExpr); ok {
				named = star.X
			}
			return qualified(named, nativeName, "RuntimeRequest")
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				continue
			}
			requests := map[string]bool{}
			ast.Inspect(function, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.Field:
					if isRequest(node.Type) {
						for _, name := range node.Names {
							requests[name.Name] = true
						}
					}
				case *ast.ValueSpec:
					made := node.Type != nil && isRequest(node.Type)
					for _, value := range node.Values {
						if call, ok := value.(*ast.CallExpr); ok &&
							qualified(call.Fun, nativeName, "RuntimeRequestFor") {
							made = true
						}
					}
					for _, name := range node.Names {
						requests[name.Name] = requests[name.Name] || made
					}
				case *ast.AssignStmt:
					if len(node.Rhs) == 1 && len(node.Lhs) > 0 {
						if call, ok := node.Rhs[0].(*ast.CallExpr); ok &&
							qualified(call.Fun, nativeName, "RuntimeRequestFor") {
							if name, ok := node.Lhs[0].(*ast.Ident); ok {
								requests[name.Name] = true
							}
						}
					}
				}
				return true
			})
			finds := map[*ast.FuncLit]bool{}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.FuncLit:
					return !finds[node]
				case *ast.SelectorExpr:
					if name, ok := node.X.(*ast.Ident); ok && requests[name.Name] && node.Sel.Name == "Build" {
						position := fileSet.Position(node.Pos())
						findings = append(findings, fmt.Sprintf(
							"%s:%d: %s.Build in %s",
							filepath.Base(position.Filename),
							position.Line,
							name.Name,
							function.Name.Name,
						))
					}
				case *ast.CallExpr:
					if qualified(node.Fun, productsName, asking) {
						asked++
					}
					if qualified(node.Fun, buildcacheName, "BuiltElsewhere") {
						for _, argument := range node.Args {
							if literal, ok := argument.(*ast.FuncLit); ok {
								finds[literal] = true
							}
						}
					}
				}
				return true
			})
		}
	}
	return findings, asked, nil
}

// leanRuntimeEntries are internal/native_runtime's functions native.BuildLean calls, each held by a census of the
// runtime's own package from it, to the same files and environment as BuildLean's
// (TestTheLeanBuildReachesOnlyItsDeclaredFiles): its reach into the package is followed entry by entry, never taken
// whole as buildcache's slice is, so a call of any other function there is a finding.
var leanRuntimeEntries = []string{
	"BuildLog",
	"ClangIn",
	"DarwinBuild",
	"Flags",
	"Jobserver.Hold",
	"MathLinkFlags",
	"NativeTargetRefusal",
	"PrefixMaps",
	"ResolveTarget",
	"RuntimeLinkFlags",
	"ShippedRelease",
	"Timed",
	"WasiLinkFlags",
}

// An agreement native's build, native.BuildLean, reaches nothing of internal/native or internal/native_runtime but the
// files its key declares (agreementproducts.NativeFiles), its reach into internal/native_runtime followed from each of
// leanRuntimeEntries, no package of the tree but buildcache's slice, and nothing of the process: no runtime supplier or
// cache, no process jobserver, no environment but leanEnvironment's, and no program but by the path it's handed
// (programsByPath, #egjbcre). So agreementproducts' lean recipe keys all the code that makes the binary. Mutants, each
// a finding: BuildLean taking the process's jobserver (native_runtime.DefaultJobserver, which UseJobserver writes and
// no entry is); reading ADAMIC_NATIVE_SPLIT; taking its archive from the runtime supplier
// (native_runtime.RuntimeLibrary, which SupplyRuntimes reaches and no entry is); target.go left out of NativeFiles; and
// linkOne's compile, or BuildLean's compiler, native_runtime.CompilerName(options) again. The runtime's census keeps
// programsByPath off: RuntimeRequest.Build starts its archiver as ArchiverName names it.
func TestTheLeanBuildReachesOnlyItsDeclaredFiles(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	exports, tree, testsBuildLean := censusTypes(test)
	runtimeExports, runtimeTree, runtimeLean := runtimeCensusTypes(test)
	followed := map[string][]string{modulePath + "/internal/native_runtime": leanRuntimeEntries}
	census, leanCensusError := leanCensus(
		root,
		filepath.Join(root, "internal", "native"),
		modulePath+"/internal/native",
		"BuildLean",
		agreementproducts.NativeFiles,
		exports,
		tree,
		testsBuildLean,
		schedulingState,
		leanEnvironment,
		true,
		followed,
	)
	if leanCensusError != nil {
		test.Fatal(leanCensusError)
	}
	for _, entry := range leanRuntimeEntries {
		held, leanCensusError := leanCensus(
			root,
			filepath.Join(root, "internal", "native_runtime"),
			modulePath+"/internal/native_runtime",
			entry,
			agreementproducts.NativeFiles,
			runtimeExports,
			runtimeTree,
			runtimeLean,
			schedulingState,
			leanEnvironment,
			true,
			followed,
		)
		if leanCensusError != nil {
			test.Fatalf("internal/native_runtime %s: %v", entry, leanCensusError)
		}
		for _, finding := range held {
			census = append(census, "internal/native_runtime "+entry+": "+finding)
		}
	}
	if len(census) > 0 {
		test.Fatalf("an agreement native's build reaches past what its key declares:\n%s", strings.Join(census, "\n"))
	}
}

// The lower agreement C's build, agreementproducts.BuildAgreementC, reaches nothing but its own package, the files its
// key declares, and buildcache's slice, and nothing of the process: no environment at all, no package variable but the
// programs' table, written only by its initializer, and no program but the stage 0 compiler it's handed by its path
// (programsByPath, #egjbcre). So what it lowers is the programs and their plants, keyed as this package's code, and the
// compiler, keyed as the product it's handed. Mutants, each a finding: the build reading ADAMIC_NATIVE_SPLIT; the
// programs' table written outside its initializer; the build running adamic by a bare name.
func TestTheAgreementCBuildReachesOnlyItsDeclaredFiles(test *testing.T) {
	test.Parallel()
	root := repositoryRoot(test)
	exports, tree, _, censusImportsError := censusImports(agreementCensusExports(test))
	if censusImportsError != nil {
		test.Fatal(censusImportsError)
	}
	census, leanCensusError := leanCensus(
		root,
		filepath.Join(root, "internal", "native", "agreementproducts"),
		modulePath+"/internal/native/agreementproducts",
		"BuildAgreementC",
		[]string{"internal/native/agreementproducts"},
		exports,
		tree,
		true,
		nil,
		nil,
		true,
		nil,
	)
	if leanCensusError != nil {
		test.Fatal(leanCensusError)
	}
	if len(census) > 0 {
		test.Fatalf("the lower agreement C's build reaches past what its key declares:\n%s", strings.Join(census, "\n"))
	}
}

// The census follows a build's reach with real types and fails closed on what it can't (Node's rails, Mentat's M1 to M4
// on 4de7029d15, Tests' must on 929af5812d, Node's on b899f0c51c). Each of these names a finding: a function moved into
// an undeclared file; an init there calling os.Setenv, writing a variable the build reads, through an index too, or
// taking its address; a write to one from code nothing reaches, through a selector, a pointer method or clear, or
// through a local copy sharing its storage; an unreached setter writing one in a declared file; a reached setter called
// from code the reach doesn't take; a scheduling variable written from an undeclared file; an exported variable the
// build reads; a test file's write when the package's tests build lean; a call through a function value held in a
// package variable, called or handed on; an interface call, reaching a type of an undeclared file that implements it,
// or one a package of the tree implements; reflection; a package of the tree outside buildcache's slice; a reached
// type's other methods, and the methods of a type reached only as a field's or a variable's; and a type error. A call
// through a parameter given a literal names none, nor does a reached function's write in a declared file, a reached
// setter the reach alone calls, a scheduling variable's setters called from outside, a test file's write when the tests
// don't build lean, or an initializer that only sets its own variable from a literal or a pure constructor in an
// undeclared file. Mutants: rail (c) off (the os.Setenv init passes); rail (b) off; a pure constructor taken as an
// effect; package variables' function values followed silently; a write's root read through bare names alone; an
// address taken, a pointer method's receiver or a builtin's argument not a write; writes from code nothing reaches
// unread; declared files' writes unread, and read in reached functions too; reached setters' outside calls unread; the
// scheduling list ignored; uses of a variable sharing its storage unread, and a slice taken as not sharing it; the
// exported rule off; test files read whether or not the tests build lean, and never; an interface's implementers not
// reached; the tree's implementers unread; a reached type's declaration unread; a reached variable's declared type
// unread; type errors dropped. An environment read names one too, and by a name the census can't tell, but not one of a
// variable the build lets it read; mutant: environment reads unread. With programsByPath on, so does a program started
// by a bare name, through exec or toolchain, and a call of a bare namer, but not a program started by a path; mutant:
// program starts unread. With it off, the runtime's census (TestTheRuntimeBuildReachesOnlyItsDeclaredFiles) reaches
// ArchiverName and names nothing.
func TestTheLeanCensusFollowsTheBuildAndFailsClosed(test *testing.T) {
	test.Parallel()
	base := map[string]string{
		"build.go": "package fixture\n\nimport \"fmt\"\n\ntype Request struct{ L level }\n\ntype level int\n\n" +
			"type config struct{ depth int }\n\n" +
			"func (c *config) reset() { c.depth = 0 }\n\nvar mode = \"fast\"\n\nvar features = []string{\"a\"}\n\n" +
			"var settings config\n\n" +
			"func (r Request) Build() string { return helper() + mode + features[0] + fmt.Sprint(r, settings.depth) }\n",
		"helper.go": "package fixture\n\nfunc helper() string { return \"h\" }\n",
		"tables.go": "package fixture\n\nimport \"regexp\"\n\nvar name = regexp.MustCompile(`x`)\nvar table = map[string]int{\"a\": 1}\n\nfunc unused() {}\n",
	}
	declared := []string{"fixture/build.go", "fixture/helper.go"}
	exports, tree, _ := censusTypes(test)
	for name, testCase := range map[string]struct {
		files map[string]string
		lean  bool
		want  string
	}{
		"complete by its declared files": {nil, true, ""},
		"a function moved to an undeclared": {map[string]string{
			"helper.go": "",
			"moved.go":  "package fixture\n\nfunc helper() string { return \"h\" }\n",
		}, true, "helper, defined in moved.go"},
		"an init calling os.Setenv": {map[string]string{
			"env.go": "package fixture\n\nimport \"os\"\n\nfunc init() { os.Setenv(\"CC\", \"gcc\") }\n",
		}, true, "init in env.go counts as reached"},
		"an init writing what it reads": {
			map[string]string{"set.go": "package fixture\n\nfunc init() { mode = \"slow\" }\n"},
			true,
			"init in set.go counts as reached",
		},
		"an init writing through an index": {
			map[string]string{"set.go": "package fixture\n\nfunc init() { features[0] = \"b\" }\n"},
			true,
			"init in set.go counts as reached",
		},
		"an init taking an address": {
			map[string]string{"set.go": "package fixture\n\nfunc init() { p := &mode; _ = p }\n"},
			true,
			"init in set.go counts as reached",
		},
		"a write from code nothing reaches": {
			map[string]string{"other.go": "package fixture\n\nfunc SetMode(m string) { mode = m }\n"},
			true,
			"writes mode",
		},
		"a write through a selector": {
			map[string]string{"other.go": "package fixture\n\nfunc tune() { settings.depth = 2 }\n"},
			true,
			"writes settings",
		},
		"a pointer method's call": {
			map[string]string{"other.go": "package fixture\n\nfunc tidy() { settings.reset() }\n"},
			true,
			"writes settings",
		},
		"a builtin clearing it": {
			map[string]string{"other.go": "package fixture\n\nfunc wipe() { clear(features) }\n"},
			true,
			"writes features",
		},
		"a copy written in a local": {
			map[string]string{"other.go": "package fixture\n\nfunc alias() { local := features; local[0] = \"b\" }\n"},
			true,
			"uses features",
		},
		"an unreached setter in a declared file": {map[string]string{
			"helper.go": "package fixture\n\nfunc helper() string { return \"h\" }\n\nfunc SetMode(m string) { mode = m }\n",
		}, true, "writes mode, which the build reads, in code the reach doesn't take"},
		"a reached write in a declared file": {
			map[string]string{"helper.go": "package fixture\n\nfunc helper() string { mode = \"m\"; return \"h\" }\n"},
			true,
			"",
		},
		"a reached setter called from outside": {map[string]string{
			"helper.go":       "package fixture\n\nfunc helper() string { setMode(\"m\"); return \"h\" }\n\nfunc setMode(m string) { mode = m }\n",
			"prepare_test.go": "package fixture\n\nfunc prepare() { setMode(\"x\") }\n",
		}, true, "calls setMode, which writes mode that the build reads"},
		"a reached setter called by the reach alone": {map[string]string{
			"helper.go": "package fixture\n\nfunc helper() string { setMode(\"m\"); return \"h\" }\n\nfunc setMode(m string) { mode = m }\n",
		}, true, ""},
		"a scheduling variable's setter called from outside": {map[string]string{
			"helper.go":       "package fixture\n\nvar tokens int\n\nfunc helper() string { take(); return \"h\" }\n\nfunc take() { tokens++ }\n\nfunc SetTokens(n int) { tokens = n }\n",
			"prepare_test.go": "package fixture\n\nfunc prepare() { take(); SetTokens(2) }\n",
		}, true, ""},
		"a scheduling variable written from an undeclared file": {map[string]string{
			"helper.go": "package fixture\n\nvar tokens int\n\nfunc helper() string { take(); return \"h\" }\n\nfunc take() { tokens++ }\n",
			"other.go":  "package fixture\n\nfunc reset() { tokens = 0 }\n",
		}, true, "writes tokens"},
		"an exported variable the build reads": {map[string]string{
			"helper.go": "package fixture\n\nvar Prefix = \"p\"\n\nfunc helper() string { return Prefix }\n",
		}, true, "Prefix, which the build reads, is exported"},
		"a test file's write, tests built lean": {map[string]string{
			"set_test.go": "package fixture\n\nimport \"testing\"\n\nfunc TestSet(t *testing.T) { mode = \"slow\" }\n",
		}, true, "writes mode"},
		"a test file's write, tests never lean": {map[string]string{
			"set_test.go": "package fixture\n\nimport \"testing\"\n\nfunc TestSet(t *testing.T) { mode = \"slow\" }\n",
		}, false, ""},
		"a call through a function value": {map[string]string{
			"helper.go": "package fixture\n\nvar hook func() string\n\nfunc helper() string { return hook() }\n",
		}, true, "the function value hook"},
		"a function value handed on": {map[string]string{
			"helper.go": "package fixture\n\nvar hook func() string\n\nfunc helper() string { return call(hook) }\n\nfunc call(f func() string) string { return f() }\n",
		}, true, "the function value hook"},
		"a call through a parameter": {map[string]string{
			"helper.go": "package fixture\n\nfunc helper() string { return call(func() string { return \"h\" }) }\n\nfunc call(f func() string) string { return f() }\n",
		}, true, ""},
		"an interface call": {map[string]string{
			"helper.go": "package fixture\n\ntype namer interface{ name() string }\n\nvar current namer\n\nfunc helper() string { return current.name() }\n",
			"loud.go":   "package fixture\n\ntype loud struct{}\n\nfunc (loud) name() string { return \"l\" }\n",
		}, true, "loud, defined in loud.go"},
		"an interface call the tree implements": {map[string]string{
			"helper.go": "package fixture\n\nvar failure error\n\nfunc helper() string { return failure.Error() }\n",
		}, true, "a package of the tree no lean recipe keys"},
		"reflection": {map[string]string{
			"helper.go": "package fixture\n\nimport \"reflect\"\n\nfunc helper() string { return reflect.TypeOf(1).Name() }\n",
		}, true, "reflection (reflect)"},
		"a package of the tree": {map[string]string{
			"helper.go": "package fixture\n\nimport \"github.com/system-inc/adamic/internal/ir\"\n\nfunc helper() string { var f ir.Function; _ = f; return \"h\" }\n",
		}, true, "reaches github.com/system-inc/adamic/internal/ir"},
		"a reached type's other methods": {
			map[string]string{"methods.go": "package fixture\n\nfunc (r Request) Other() string { return \"o\" }\n"},
			true,
			"Other, defined in methods.go",
		},
		"a type reached as a field's": {
			map[string]string{"methods.go": "package fixture\n\nfunc (l level) String() string { return \"l\" }\n"},
			true,
			"String, defined in methods.go",
		},
		"a type reached as a variable's": {map[string]string{
			"helper.go":  "package fixture\n\ntype counter int\n\nvar current counter\n\nfunc helper() string { _ = current; return \"h\" }\n",
			"methods.go": "package fixture\n\nfunc (c counter) String() string { return \"c\" }\n",
		}, true, "String, defined in methods.go"},
		"a type error": {
			map[string]string{"helper.go": "package fixture\n\nfunc helper() string { return missing() }\n"},
			true,
			"a type error, which fails the census closed",
		},
		"an environment read": {map[string]string{
			"helper.go": "package fixture\n\nimport \"os\"\n\nfunc helper() string { return os.Getenv(\"CC\") }\n",
		}, true, "reads the environment (os.Getenv \"CC\")"},
		"an environment read by a name it can't tell": {map[string]string{
			"helper.go": "package fixture\n\nimport \"os\"\n\nfunc helper() string { name := \"FIXTURE_LET\"; return os.Getenv(name) }\n",
		}, true, "reads the environment (os.Getenv \"\")"},
		"an environment read the build lets": {map[string]string{
			"helper.go": "package fixture\n\nimport \"os\"\n\nfunc helper() string { return os.Getenv(\"FIXTURE_LET\") }\n",
		}, true, ""},
		"a program started by a bare name": {map[string]string{
			"helper.go": "package fixture\n\nimport \"os/exec\"\n\nfunc helper() string { _ = exec.Command(\"clang\"); return \"h\" }\n",
		}, true, "starts \"clang\" by a bare name (os/exec.Command)"},
		"a tool started by a bare name": {map[string]string{
			"helper.go": "package fixture\n\nimport \"github.com/system-inc/adamic/internal/toolchain\"\n\nfunc helper() string { _ = toolchain.CommandIn(\".\", \"ar\"); return \"h\" }\n",
		}, true, "starts \"ar\" by a bare name (github.com/system-inc/adamic/internal/toolchain.CommandIn)"},
		"a program a bare namer names": {map[string]string{
			"helper.go": "package fixture\n\nimport \"os/exec\"\n\nfunc CompilerName() string { return \"clang\" }\n\nfunc helper() string { compiler := CompilerName(); _ = exec.Command(compiler); return \"h\" }\n",
		}, true, "calls CompilerName, naming a program by a bare name"},
		"a program started by its path": {map[string]string{
			"helper.go": "package fixture\n\nimport \"os/exec\"\n\nfunc helper() string { _ = exec.Command(\"/usr/bin/clang\"); return run(\"/usr/bin/ar\") }\n\nfunc run(program string) string { _ = exec.Command(program); return \"h\" }\n",
		}, true, ""},
	} {
		root := test.TempDir()
		directory := filepath.Join(root, "fixture")
		if createDirectoryError := os.MkdirAll(directory, 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		files := map[string]string{}
		for file, content := range base {
			files[file] = content
		}
		for file, content := range testCase.files {
			files[file] = content
		}
		for file, content := range files {
			if content != "" {
				path := filepath.Join(directory, file)
				if writeError := os.WriteFile(path, []byte(content), 0o644); writeError != nil {
					test.Fatal(writeError)
				}
			}
		}
		census, leanCensusError := leanCensus(
			root,
			directory,
			"example.com/fixture",
			"Request.Build",
			declared,
			exports,
			tree,
			testCase.lean,
			map[string]string{"tokens": "the fixture's token count"},
			map[string]string{"FIXTURE_LET": "the fixture's one variable"},
			true,
			nil,
		)
		if leanCensusError != nil {
			test.Fatalf("%s: %v", name, leanCensusError)
		}
		switch {
		case testCase.want == "" && len(census) > 0:
			test.Errorf("%s: %q, want nothing", name, census)
		case testCase.want != "" &&
			!slices.ContainsFunc(census, func(finding string) bool { return strings.Contains(finding, testCase.want) }):
			test.Errorf("%s: %q, want a finding naming %q", name, census, testCase.want)
		}
	}
}

// archiveProbe names the directory a run of this test binary builds the release archive into, under whatever jobserver
// its environment names (TestTheJobserverNeverReachesAnArchivesBytes).
const archiveProbe = "ADAMIC_RUNTIMEPRODUCTS_ARCHIVE_PROBE"

// The jobserver, schedulingState's one name, decides when a compile runs and never what one writes: the release archive
// built with no jobserver, with one holding a single token, and with one holding eight is the same bytes, every file of
// it (Node's and Tests' condition on b899f0c51c). Each build runs in a process of its own, this binary run again, since
// native opens the jobserver once a process. Mutants: a compile's flags naming whether a jobserver is open; the archive
// listing its objects as they finished.
func TestTheJobserverNeverReachesAnArchivesBytes(test *testing.T) {
	test.Parallel()
	if directory := os.Getenv(archiveProbe); directory != "" {
		request, runtimeRequestForError := native_runtime.RuntimeRequestFor(native_runtime.Options{})
		if runtimeRequestForError != nil {
			test.Fatal(runtimeRequestForError)
		}
		jobserver, processError := ccjobserver.Process()
		if processError != nil {
			test.Fatal(processError)
		}
		if buildError := request.Build(directory, 4, jobserver); buildError != nil {
			test.Fatal(buildError)
		}
		return
	}
	var first map[string][]byte
	for _, tokens := range []int{0, 1, 8} {
		directory := test.TempDir()
		jobserver := ""
		if tokens > 0 {
			jobserver = filepath.Join(test.TempDir(), "jobserver")
			if mkfifoError := syscall.Mkfifo(jobserver, 0o600); mkfifoError != nil {
				test.Fatal(mkfifoError)
			}
			// Held open, as Loom holds it, so the tokens stay in the FIFO while the build takes and gives them back.
			fifo, openError := os.OpenFile(jobserver, os.O_RDWR, 0)
			if openError != nil {
				test.Fatal(openError)
			}
			defer func() {
				if closeError := fifo.Close(); closeError != nil {
					test.Error(closeError)
				}
			}()
			if _, writeError := fifo.Write([]byte(strings.Repeat("+", tokens))); writeError != nil {
				test.Fatal(writeError)
			}
		}
		command := exec.Command(os.Args[0], "-test.run=^TestTheJobserverNeverReachesAnArchivesBytes$", "-test.count=1")
		command.Env = append(os.Environ(), archiveProbe+"="+directory, ccjobserver.Variable+"="+jobserver)
		if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
			test.Fatalf("the release archive with %d tokens: %v\n%s", tokens, combinedOutputError, output)
		}
		built := map[string][]byte{}
		entries, readDirectoryError := os.ReadDir(directory)
		if readDirectoryError != nil {
			test.Fatal(readDirectoryError)
		}
		for _, entry := range entries {
			content, readError := os.ReadFile(filepath.Join(directory, entry.Name()))
			if readError != nil {
				test.Fatal(readError)
			}
			built[entry.Name()] = content
		}
		if _, ok := built["runtime.a"]; !ok {
			test.Fatalf(
				"the release archive with %d tokens holds no runtime.a: %v",
				tokens,
				slices.Sorted(maps.Keys(built)),
			)
		}
		if first == nil {
			first = built
			continue
		}
		for name := range first {
			if !bytes.Equal(first[name], built[name]) {
				test.Errorf("%s differs with %d tokens from the build with no jobserver", name, tokens)
			}
		}
		if len(built) != len(first) {
			test.Errorf(
				"the build with %d tokens made %d files, the one with no jobserver %d",
				tokens,
				len(built),
				len(first),
			)
		}
	}
}

// An archive's lean build names runtimeproducts as its caller in the trace's journal, so Settle keys it by this
// package's code and buildcache's (leanRecipeOf), never by the binary that settled it. Mutant: the caller read a frame
// too near, buildcache's own.
// Not parallel: it sets ADAMIC_BUILD_CACHE and ADAMIC_BUILD_TRACE, which are process-wide.
func TestAnArchivesBuildIsJournaledAsRuntimeproducts(test *testing.T) {
	trace := test.TempDir()
	test.Setenv("ADAMIC_BUILD_CACHE", "off")
	test.Setenv("ADAMIC_BUILD_TRACE", trace)
	if _, leanGetError := buildcache.LeanGet(buildcache.Inputs{
		Name: "runtimeproducts journal probe",
	}, func(directory string) error {
		return os.WriteFile(filepath.Join(directory, "probe"), []byte("probe\n"), 0o644)
	}); leanGetError != nil {
		test.Fatal(leanGetError)
	}
	content, readError := os.ReadFile(filepath.Join(trace, "journal.jsonl"))
	if readError != nil {
		test.Fatal(readError)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		var entry struct {
			Event, Name, LeanCaller string
			Lean                    bool
		}
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Event == "built" {
			if !entry.Lean || entry.LeanCaller != modulePath+"/internal/native/runtimeproducts" {
				test.Fatalf(
					"the built entry is lean %v, its caller %q; want runtimeproducts' lean build",
					entry.Lean,
					entry.LeanCaller,
				)
			}
			return
		}
	}
	test.Fatalf("no built entry in the journal: %s", content)
}
