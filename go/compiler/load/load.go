// Package load turns Adamic source files into a checked program: every file parsed, bound and
// type-checked by typescript-go in this process, under the one set of options Adamic 0.1 allows.
//
// A program either loads clean or Load returns an error naming every diagnostic. There is no
// half-loaded state, because a compiler that lowers a program the checker rejected is lowering a
// guess.
package load

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/bundled"
	"github.com/microsoft/TypeScript/tsc/shim/compiler"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/locale"
	"github.com/microsoft/TypeScript/tsc/shim/tsoptions"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/cachedvfs"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs"
	"github.com/system-inc/adamic/go/internal/build_log"
)

var errorReadOnly = errors.New("load: the source file system is read-only")

// compilerOptions is the one configuration every Adamic 0.1 program is checked under, set here
// rather than read from a tsconfig.json, which could leave any of them out (documentation/0.1.md).
func compilerOptions() *core.CompilerOptions {
	return &core.CompilerOptions{
		Strict:                     core.TSTrue,
		NoUncheckedIndexedAccess:   core.TSTrue,
		ExactOptionalPropertyTypes: core.TSTrue,
		ErasableSyntaxOnly:         core.TSFalse,
		VerbatimModuleSyntax:       core.TSTrue,
		AllowImportingTsExtensions: core.TSTrue,
		NoEmit:                     core.TSTrue,
		Module:                     core.ModuleKindESNext,
		// Every Adamic file is a module, imports or not, as the oracle runs it. Without this, a file with
		// no import is a script to the checker, and its top-level names collide with the prelude's.
		ModuleDetection:  core.ModuleDetectionKindForce,
		ModuleResolution: core.ModuleResolutionKindBundler,
		Target:           core.ScriptTargetES2024,
		Lib:              []string{"lib.es2024.d.ts"},
		Types:            []string{},
	}
}

// Load checks the program made of the given files and whatever they import.
//
// Each path is an Adamic source: a .ts file or a .a file.
func Load(paths []string) (*Program, error) {
	return load(paths, nil, nil)
}

// LoadDisplayed checks paths as Load does, naming each file by display(its name) wherever the program names it: in
// positions, diagnostics and declarations. A product that keeps a lowered program passes build_cache.Relative, so the
// program names its own build directory as <build cache>/<name key> and the tree as <repository>, never the machine or
// the directory that built it (#tqrqx60: landable-13b's estree products named a random build directory, so no two
// builds of one program were the same bytes). display must keep two names apart when it takes them in apart.
func LoadDisplayed(paths []string, display func(string) string) (*Program, error) {
	return load(paths, nil, display)
}

// LoadOverlay checks paths while replacing the named files with source held by the caller. The
// overlay is read-only and never written to disk; names are absolute or relative to the current
// directory. This is for tools which test semantics-preserving source adaptations.
func LoadOverlay(paths []string, overlay map[string]string) (*Program, error) {
	return load(paths, overlay, nil)
}

func load(paths []string, overlay map[string]string, display func(string) string) (*Program, error) {
	// The load phase's line on $ADAMIC_BUILD_LOG, once a program, whichever of Load's forms called.
	defer build_log.Phase("load", time.Now())
	built, firstProgramError := firstProgram(paths, overlay, display)
	if firstProgramError != nil {
		return nil, firstProgramError
	}

	if UsesNodeModules(built.program) {
		index, nodeTypesIndexError := nodeTypesIndex()
		if nodeTypesIndexError != nil {
			return nil, nodeTypesIndexError
		}
		// Node's console and NodeJS.Process's recordreplay in the standalone console's place (source_file_system.go).
		built.roots[len(paths)] = preludeNodePath
		built.roots = append(built.roots, index)
		built.fileSystem = cachedvfs.From(
			&regexpLibraryFileSystem{FS: &nodeLibraryFileSystem{FS: bundled.WrapFS(built.fs)}},
		)
		options := compilerOptions()
		options.TypeRoots = []tspath.RootedDirectoryPath{tspath.RootedDirectoryPathFromNormalized(nodeTypesRoot)}
		configuration := tsoptions.NewParsedCommandLine(
			options,
			built.roots,
			nil,
			built.currentDirectory,
			built.fileSystem.CaseSensitivity(),
		)
		host := compiler.NewCachedFSCompilerHost(built.fileSystem, bundled.LibPath(), nil, nil, nil)
		var newProgramError error
		built.program, newProgramError = compiler.NewProgram(
			context.Background(),
			compiler.ProgramOptions{Config: configuration, Host: host, SingleThreaded: core.TSTrue},
		)
		if newProgramError != nil {
			return nil, fmt.Errorf("load: the compiler built no Node program: %w", newProgramError)
		}
	}

	loaded := &Program{compiler: built.program, fs: built.fs}
	if diagnostics := loaded.diagnostics(context.Background()); len(diagnostics) > 0 {
		return nil, &CheckError{Diagnostics: diagnostics}
	}

	// Every root must be in the program. One that is not would be a file silently left unchecked.
	byPath := make(map[tspath.PathKey]*ast.SourceFile)
	for _, sourceFile := range built.program.GetSourceFiles() {
		byPath[sourceFile.PathKey()] = sourceFile
	}
	for _, root := range built.roots[:len(paths)] {
		sourceFile, isLoaded := byPath[built.fileSystem.CaseSensitivity().PathKey(root.AsPath())]
		if !isLoaded {
			return nil, fmt.Errorf("load: %s was named but the compiler did not load it", built.fs.displayName(root))
		}
		loaded.files = append(loaded.files, sourceFile)
	}
	return loaded, nil
}

// programBuild is a program load built, with what it built it from: its source view, roots, directory and file system.
type programBuild struct {
	fs               *sourceFileSystem
	roots            []tspath.RootedFilePath
	currentDirectory tspath.RootedDirectoryPath
	fileSystem       vfs.FS
	program          *compiler.Program
}

// firstProgram is the program of the given files, whatever they import, the prelude with its standalone console, and
// Apple's binding files they need, parsed and resolved but not checked. Its roots are the files in the order given,
// then the console, then the prelude, then Apple's.
func firstProgram(paths []string, overlay map[string]string, display func(string) string) (*programBuild, error) {
	if len(paths) == 0 {
		return nil, errors.New("load: no files given")
	}
	workingDirectory, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		return nil, fmt.Errorf("load: resolving the current directory: %w", workingDirectoryError)
	}
	currentDirectory := tspath.RootedDirectoryPathFromAbsolute(workingDirectory)

	normalizedOverlay := make(map[tspath.RootedFilePath]string, len(overlay))
	for name, source := range overlay {
		normalizedOverlay[currentDirectory.ResolveFile(name)] = source
	}
	fs := &sourceFileSystem{FS: osvfs.FS(), overlay: normalizedOverlay, display: display}
	roots := make([]tspath.RootedFilePath, 0, len(paths)+2)
	for _, path := range paths {
		root, rootFileNameError := rootFileName(fs, currentDirectory, path)
		if rootFileNameError != nil {
			return nil, rootFileNameError
		}
		roots = append(roots, root)
	}
	// The console first, then the rest of the prelude: the order their declarations had when they were one file, the
	// console its first statement. A Node program puts Node's console in the console's place.
	roots = append(roots, preludeConsolePath, preludePath)
	// Apple's binding files, for the apple/ modules the program imports (apple.go).
	apple, appleRootsError := appleRoots(fs, roots[:len(paths)], normalizedOverlay)
	if appleRootsError != nil {
		return nil, appleRootsError
	}
	roots = append(roots, apple...)

	// bundled.WrapFS lays the embedded lib.*.d.ts files over the source view, and cachedvfs memoizes
	// the stats module resolution repeats.
	fileSystem := cachedvfs.From(
		&appleFileSystem{FS: &regexpLibraryFileSystem{FS: &nodeLibraryFileSystem{FS: bundled.WrapFS(fs)}}},
	)
	configuration := tsoptions.NewParsedCommandLine(
		compilerOptions(),
		roots,
		nil,
		currentDirectory,
		fileSystem.CaseSensitivity(),
	)
	host := compiler.NewCachedFSCompilerHost(fileSystem, bundled.LibPath(), nil, nil, nil)
	// The compiler fails a build only when its context is cancelled, which the background context never is.
	program, newProgramError := compiler.NewProgram(context.Background(), compiler.ProgramOptions{
		Config:         configuration,
		Host:           host,
		SingleThreaded: core.TSTrue,
	})
	if newProgramError != nil {
		return nil, fmt.Errorf("load: the compiler built no program: %w", newProgramError)
	}
	return &programBuild{
		fs:               fs,
		roots:            roots,
		currentDirectory: currentDirectory,
		fileSystem:       fileSystem,
		program:          program,
	}, nil
}

// Unchecked is the program Load builds from paths before it asks UsesNodeModules whether Node's declarations join it:
// the files, whatever they import, the prelude with its standalone console and Apple's binding files, parsed and
// resolved but never checked, so a file the checker would refuse still has one. It is the generator's road to the
// Node project's files (go/compiler/load/projects/node/tsconfig.json), so that list and Load answer from one predicate.
func Unchecked(paths []string) (*compiler.Program, error) {
	first, firstProgramError := firstProgram(paths, nil, nil)
	if firstProgramError != nil {
		return nil, firstProgramError
	}
	return first.program, nil
}

// IsPrelude reports whether a declaration comes from Adamic's prelude rather than from the program,
// so a local named console is never mistaken for the real one. The prelude is every file its directory
// serves (source_file_system.go): prelude.d.ts and the console its program has, standalone or Node's.
func IsPrelude(sourceFile *ast.SourceFile) bool {
	return sourceFile != nil && strings.HasPrefix(sourceFile.FileName().AsString(), preludeDirectory+"/")
}

// libraryPrefix is bundled.LibPath() as a string, read once. The library's root is fixed for the process (a
// constant scheme path when the library is embedded, the bundled package's own directory otherwise), and rooting
// it again on every IsLibrary was 3.4% of tsc's whole entry census, 48 s of 1,413 (#715zjph).
var libraryPrefix = sync.OnceValue(func() string { return bundled.LibPath().AsString() })

// IsLibrary reports whether a declaration comes from TypeScript's bundled library (lib.es2024.d.ts and
// the files it includes), which is where Math, Array and String are declared.
func IsLibrary(sourceFile *ast.SourceFile) bool {
	return sourceFile != nil && strings.HasPrefix(sourceFile.FileName().AsString(), libraryPrefix())
}

// rootFileName is the name the checker knows a source file by, refusing anything that isn't Adamic.
func rootFileName(
	fs *sourceFileSystem,
	currentDirectory tspath.RootedDirectoryPath,
	path string,
) (tspath.RootedFilePath, error) {
	fileName := currentDirectory.ResolveFile(path)
	switch filepath.Ext(fileName.AsString()) {
	case ".ts":
		if !fs.FS.FileExists(fileName) {
			return "", fmt.Errorf("load: no file at %s", path)
		}
		return fileName, nil
	case ".a":
		if !fs.FS.FileExists(fileName) {
			return "", fmt.Errorf("load: no file at %s", path)
		}
		if fs.FS.FileExists(fileName.AppendSuffix(".ts")) {
			return "", fmt.Errorf(
				"load: %s and %s.ts both exist, and an import of %s could mean either; rename one",
				path,
				path,
				filepath.Base(path),
			)
		}
		return fileName.AppendSuffix(".ts"), nil
	}
	return "", fmt.Errorf("load: %s is not an Adamic source; want a .ts or .a file", path)
}

// english is the compiler's own message text. A diagnostic stores a message key and its arguments,
// not text (MessageText is empty for most of them), and the zero locale is upstream's default.
var english locale.Locale

func writeChain(builder *strings.Builder, chain []*ast.Diagnostic, depth int) {
	for _, link := range chain {
		fmt.Fprintf(builder, "\n%s%s", strings.Repeat("  ", depth), link.Localize(english))
		writeChain(builder, link.MessageChain(), depth+1)
	}
}
