package load

import (
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs"
)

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
