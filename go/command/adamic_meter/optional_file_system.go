package main

import (
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs"
)

type optionalFileSystem struct {
	vfs.FS
	source map[string]string
}

func (fileSystem *optionalFileSystem) ReadFile(path tspath.RootedFilePath) (string, bool) {
	if source, ok := fileSystem.source[path.AsString()]; ok {
		return source, true
	}
	return fileSystem.FS.ReadFile(path)
}

func (fileSystem *optionalFileSystem) FileExists(path tspath.RootedFilePath) bool {
	_, ok := fileSystem.source[path.AsString()]
	return ok || fileSystem.FS.FileExists(path)
}
