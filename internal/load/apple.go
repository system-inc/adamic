package load

import (
	"context"
	"embed"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/system-inc/adamic/internal/apple/generate"
	"github.com/system-inc/adamic/internal/platform"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs"
)

// Apple's frameworks reach Adamic through binding files: declarations of what an apple/ module
// exports, each tagged with the Objective-C it calls (docs/apple.md). They're served like the
// prelude, at a path no disk has, and a program loads only the ones it imports.
//
// Foundation's, AppKit's and CoreGraphics' are generated from this Mac's SDK the first time a
// program imports one (internal/apple/generate), into a cache keyed by the SDK's build and the
// generator's version, and held to the SDK's headers by compiling their check file before any
// program sees them. The few written by hand are embedded: whole modules where nothing is
// generated (SwiftUI's, over the Swift shim; Core Foundation's run loop), and additions to a
// generated module, merged into it (Data's utf8Text, two messages to another class).
const appleDirectory = "/adamic-apple"

//go:embed apple
var appleBindings embed.FS

// generatedFrameworks are the frameworks generated from the SDK, by their import path's segment.
var generatedFrameworks = map[string]string{
	"appkit":       "AppKit",
	"coregraphics": "CoreGraphics",
	"foundation":   "Foundation",
}

// AppleBindingsVariable names a directory of generated binding files to read instead of the
// cache, for a test's generated fixtures or a machine with no SDK.
const AppleBindingsVariable = "ADAMIC_APPLE_BINDINGS"

var generatedBindings struct {
	once            sync.Once
	directory       string
	generationError error
}

// appleBindingsDirectory is where the generated binding files are: AppleBindingsVariable's
// directory when it's set, or this Mac's cache, generated the first time it's needed.
func appleBindingsDirectory() (string, error) {
	if directory := os.Getenv("ADAMIC_APPLE_BINDINGS"); directory != "" {
		return directory, nil
	}
	generatedBindings.once.Do(func() {
		generatedBindings.directory, generatedBindings.generationError = cachedAppleBindings()
	})
	return generatedBindings.directory, generatedBindings.generationError
}

var appleLeaves struct {
	once      sync.Once
	classes   map[string]bool
	loadError error
}

// AppleLeaves are the Objective-C classes the cycle finder doesn't walk through, read from the leaf
// table generated beside the bindings (internal/apple/generate, leaves.go): so the table always
// answers for the SDK the program is compiled against.
func AppleLeaves() (map[string]bool, error) {
	appleLeaves.once.Do(func() {
		directory, appleBindingsDirectoryError := appleBindingsDirectory()
		if appleBindingsDirectoryError != nil {
			appleLeaves.loadError = appleBindingsDirectoryError
			return
		}
		text, readError := os.ReadFile(filepath.Join(directory, generate.LeavesFile))
		if readError != nil {
			appleLeaves.loadError = fmt.Errorf("the leaf table beside Apple's bindings: %w", readError)
			return
		}
		appleLeaves.classes = map[string]bool{}
		for _, line := range strings.Split(string(text), "\n") {
			if class, isLeaf := strings.CutPrefix(line, "leaf "); isLeaf {
				appleLeaves.classes[strings.TrimSpace(class)] = true
			}
		}
	})
	return appleLeaves.classes, appleLeaves.loadError
}

var appleHolds struct {
	once      sync.Once
	classes   map[string][]string
	loadError error
}

// AppleHolds is what each Apple class that isn't a leaf may hold, by the derivation the leaf table
// comes from, read from beside the bindings: each entry "class NSRecord", "protocol NSWindowDelegate",
// "object" or "block" (internal/apple/generate, leaves.go).
func AppleHolds() (map[string][]string, error) {
	appleHolds.once.Do(func() {
		directory, appleBindingsDirectoryError := appleBindingsDirectory()
		if appleBindingsDirectoryError != nil {
			appleHolds.loadError = appleBindingsDirectoryError
			return
		}
		text, readError := os.ReadFile(filepath.Join(directory, generate.HoldsFile))
		if readError != nil {
			appleHolds.loadError = fmt.Errorf("what Apple's classes hold, beside the bindings: %w", readError)
			return
		}
		appleHolds.classes = map[string][]string{}
		class := ""
		for _, line := range strings.Split(string(text), "\n") {
			switch {
			case line == "" || strings.HasPrefix(line, "#"):
			case strings.HasPrefix(line, "\t"):
				appleHolds.classes[class] = append(appleHolds.classes[class], strings.TrimSpace(line))
			default:
				class = strings.TrimSpace(line)
				appleHolds.classes[class] = []string{}
			}
		}
	})
	return appleHolds.classes, appleHolds.loadError
}

// cachedAppleBindings generates the SDK's bindings once per SDK build and generator version.
// A directory is complete only once renamed into place, so a run cut short leaves nothing a later
// run would trust.
func cachedAppleBindings() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", &platform.Missing{Platform: "darwin", Requirement: fmt.Sprintf(
			"Apple's frameworks are generated from Xcode's SDK, which only a Mac has; set %s to a directory of generated bindings",
			AppleBindingsVariable,
		)}
	}
	build, sdkBuildError := generate.SdkBuild("macosx")
	if sdkBuildError != nil {
		return "", sdkBuildError
	}
	caches, userCacheDirectoryError := os.UserCacheDir()
	if userCacheDirectoryError != nil {
		return "", userCacheDirectoryError
	}
	directory := filepath.Join(caches, "adamic", "apple", "macosx-"+build+"-"+generate.Version())
	if _, statError := os.Stat(directory); statError == nil {
		return directory, nil
	}
	if createDirectoryError := os.MkdirAll(filepath.Dir(directory), 0o755); createDirectoryError != nil {
		return "", createDirectoryError
	}
	partial, temporaryDirectoryError := os.MkdirTemp(filepath.Dir(directory), filepath.Base(directory)+".partial-")
	if temporaryDirectoryError != nil {
		return "", temporaryDirectoryError
	}
	// Ignored: once renamed into place the partial directory is gone and this has nothing to remove, and before
	// then it is only a ".partial-" directory no run trusts, so a failed removal changes nothing a compile reads.
	defer os.RemoveAll(partial)
	frameworks := []string{}
	for _, name := range generatedFrameworks {
		frameworks = append(frameworks, name)
	}
	sort.Strings(frameworks)
	output, fromSdkError := generate.FromSdk(context.Background(), "macosx", "macos", frameworks)
	if fromSdkError != nil {
		return "", fmt.Errorf("generating Apple's bindings: %w", fromSdkError)
	}
	if writeError := output.Write(partial); writeError != nil {
		return "", writeError
	}
	if checkSdkError := generate.CheckSdk(context.Background(), "macosx", partial); checkSdkError != nil {
		return "", checkSdkError
	}
	if renameError := os.Rename(partial, directory); renameError != nil {
		// Another compile finished first; its directory is the same bytes.
		if _, statError := os.Stat(directory); statError == nil {
			return directory, nil
		}
		return "", renameError
	}
	return directory, nil
}

// appleBinding is the binding files for an apple/ module (apple/appkit/window), by the path each
// is served at: the generated one, and an embedded addition beside it, or the embedded module
// where its framework isn't generated.
func appleBinding(module string) (map[string]string, error) {
	files := map[string]string{}
	relative := strings.TrimPrefix(module, "apple/")
	framework, _, _ := strings.Cut(relative, "/")
	_, generated := generatedFrameworks[framework]
	if embedded, readFileError := appleBindings.ReadFile(module + ".d.ts"); readFileError == nil {
		if !generated {
			files[appleDirectory+"/"+relative+".d.ts"] = string(embedded)
			return files, nil
		}
		files[appleDirectory+"/"+relative+".addition.d.ts"] = string(embedded)
	}
	if !generated && os.Getenv("ADAMIC_APPLE_BINDINGS") == "" {
		return files, nil
	}
	directory, appleBindingsDirectoryError := appleBindingsDirectory()
	if appleBindingsDirectoryError != nil {
		return files, appleBindingsDirectoryError
	}
	if binding, readError := os.ReadFile(
		filepath.Join(directory, filepath.FromSlash(relative)+".d.ts"),
	); readError == nil {
		files[appleDirectory+"/"+relative+".d.ts"] = string(binding)
	}
	return files, nil
}

// appleImport is an import of an apple/ module, as written in a source or a binding file. A match
// inside a comment or a string only loads a binding file the program didn't need, which costs a
// parse and changes nothing the checker proves.
var appleImport = regexp.MustCompile(`(?:from|import)\s*['"](apple/[a-z0-9/-]+)['"]`)

// relativeImport is an import of one of the program's own modules.
var relativeImport = regexp.MustCompile(`(?:from|import)\s*['"](\.{1,2}/[^'"]+)['"]`)

// Some apple/ modules are written in Adamic rather than declared: State, which re-renders a view
// when it's set, or a decoder over what Apple hands back. They're embedded as apple/<path>.a and
// found by the resolver where it looks for any package, under node_modules: appleFileSystem answers for
// node_modules/apple/<path>.ts in every directory, and gives each one real path, so a module two
// directories import is one module.
const appleImplementations = "/node_modules/apple/"

// appleRoots is every binding file the program reaches, as a root for the checker: the apple/
// modules its sources import, followed through its own imports and the binding files' imports of
// each other. It adds each one to overlay, which is how the source file system serves it. A module
// with no binding file is left out, and the checker says it can't find it; bindings that can't be
// generated are an error.
//
// Mutates: overlay each binding file the walk reaches is added at its root, where the source file system this walk
// reads through serves it, to the walk's own later reads and then to the checker.
func appleRoots(
	source *sourceFileSystem,
	roots []tspath.RootedFilePath,
	overlay map[tspath.RootedFilePath]string,
) ([]tspath.RootedFilePath, error) {
	added := []tspath.RootedFilePath{}
	seen := map[string]bool{}
	var failure error
	var visit func(fileName string, text string)
	visit = func(fileName string, text string) {
		for _, match := range appleImport.FindAllStringSubmatch(text, -1) {
			// apple/appkit/window is served at /adamic-apple/appkit/window.d.ts.
			if seen[match[1]] {
				continue
			}
			seen[match[1]] = true
			files, appleBindingError := appleBinding(match[1])
			if appleBindingError != nil && failure == nil {
				failure = appleBindingError
			}
			for _, bindingPath := range sortedPaths(files) {
				root := tspath.RootedFilePathFromAbsolute(bindingPath)
				overlay[root] = files[bindingPath]
				added = append(added, root)
				visit(bindingPath, files[bindingPath])
			}
			// An apple/ module written in Adamic is found by the resolver, but the binding files it
			// imports (apple/swiftui/views imports apple/swiftui/native) are roots like any others.
			if implementation, readFileError := appleBindings.ReadFile(match[1] + ".a"); readFileError == nil {
				visit(appleImplementations+strings.TrimPrefix(match[1], "apple/")+".ts", string(implementation))
			}
		}
		if strings.HasPrefix(fileName, appleDirectory+"/") {
			return
		}
		for _, match := range relativeImport.FindAllStringSubmatch(text, -1) {
			imported := tspath.CombinePaths(path.Dir(fileName), match[1])
			if seen[imported] {
				continue
			}
			seen[imported] = true
			if text, exists := source.ReadFile(tspath.RootedFilePathFromAbsolute(imported)); exists {
				visit(imported, text)
			}
		}
	}
	for _, root := range roots {
		seen[root.AsString()] = true
		// The checker knows a .a file as .a.ts; its text is the .a's.
		if text, exists := source.ReadFile(root); exists {
			visit(root.AsString(), text)
		}
	}
	return added, failure
}

func sortedPaths(files map[string]string) []string {
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

type appleFileSystem struct{ vfs.FS }

// implementation is the embedded Adamic source behind a path the resolver tries, when there is one.
func (appleFileSystem *appleFileSystem) implementation(path string) (string, bool) {
	at := strings.LastIndex(path, appleImplementations)
	if at < 0 || !strings.HasSuffix(path, ".ts") {
		return "", false
	}
	module := strings.TrimSuffix(path[at+len(appleImplementations):], ".ts")
	source, readFileError := appleBindings.ReadFile("apple/" + module + ".a")
	return string(source), readFileError == nil
}

func (appleFileSystem *appleFileSystem) FileExists(path tspath.RootedFilePath) bool {
	if _, found := appleFileSystem.implementation(path.AsString()); found {
		return true
	}
	return appleFileSystem.FS.FileExists(path)
}

func (appleFileSystem *appleFileSystem) ReadFile(path tspath.RootedFilePath) (string, bool) {
	if source, found := appleFileSystem.implementation(path.AsString()); found {
		return source, true
	}
	return appleFileSystem.FS.ReadFile(path)
}

func (appleFileSystem *appleFileSystem) DirectoryExists(path tspath.RootedDirectoryPath) bool {
	if at := strings.LastIndex(path.AsString()+"/", appleImplementations); at >= 0 {
		return true
	}
	if strings.HasSuffix(path.AsString(), "/node_modules") {
		return true
	}
	return appleFileSystem.FS.DirectoryExists(path)
}

func (appleFileSystem *appleFileSystem) Realpath(path tspath.RootedPath) tspath.RootedPath {
	if _, found := appleFileSystem.implementation(path.AsString()); found {
		return tspath.RootedPathFromAbsolute(path.AsString()[strings.LastIndex(path.AsString(), appleImplementations):])
	}
	return appleFileSystem.FS.Realpath(path)
}

// IsApple reports whether a declaration comes from one of Apple's binding files, so its calls are
// foreign: an Objective-C message or a C function, never an Adamic body.
func IsApple(sourceFile *ast.SourceFile) bool {
	return sourceFile != nil && strings.HasPrefix(sourceFile.FileName().AsString(), appleDirectory+"/")
}
