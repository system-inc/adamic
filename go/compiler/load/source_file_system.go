package load

import (
	_ "embed"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs"
)

// The prelude is served from inside the binary, at a path no disk has, so a program checks the same
// wherever adamic runs. It is three files, each a real one beside this: prelude.d.ts, what every program
// has, and the console its program has, prelude_console.d.ts's standalone one or, for a program given
// Node's declarations, prelude_node.d.ts's Node one, with NodeJS.Process's recordreplay. Load roots
// prelude.d.ts and one of the two others, never both, since the two consoles collide. Every file the
// directory serves is the prelude to IsPrelude (prelude_files_test.go holds the three).
const (
	preludeDirectory   = "/adamic-prelude"
	preludePath        = preludeDirectory + "/adamic.d.ts"
	preludeConsolePath = preludeDirectory + "/console.d.ts"
	preludeNodePath    = preludeDirectory + "/node.d.ts"
)

//go:embed prelude.d.ts
var prelude string

//go:embed prelude_console.d.ts
var preludeConsole string

//go:embed prelude_node.d.ts
var preludeNode string

// preludeSource is the text the prelude directory serves at path, and whether it serves one there. It reads the
// variables each time, so a test that replaces one is served what it wrote.
func preludeSource(path tspath.RootedFilePath) (string, bool) {
	switch path {
	case preludePath:
		return prelude, true
	case preludeConsolePath:
		return preludeConsole, true
	case preludeNodePath:
		return preludeNode, true
	}
	return "", false
}

// sourceFileSystem is the disk as the checker sees an Adamic program.
//
// TypeScript knows nothing of `.a`, so every X.a is shown to it as X.a.ts. That is the whole trick:
// the resolver already turns `./geometry` into geometry.ts by trying extensions, and in the same way
// it turns `./geometry.a` into geometry.a.ts, so imports between .a files need no change to
// TypeScript at all. displayName turns the name back on the way out.
//
// A real X.a.ts always wins over the alias, and Load refuses a program where both exist, so no file
// is ever shadowed silently.
type sourceFileSystem struct {
	vfs.FS
	overlay map[tspath.RootedFilePath]string
	// display names a file for whoever reads the program (LoadDisplayed); nil names it by its path.
	display func(string) string
	// adamicFiles is adamicFile's answer for each path it was asked, an adamicAnswer, kept for the load's life.
	adamicFiles sync.Map
}

// adamicAnswer is one path's adamicFile answer: the .a file behind it, and whether there is one.
type adamicAnswer struct {
	path  tspath.RootedFilePath
	found bool
}

// adamicFile is the .a file behind a path the checker asked for, when there is one and no real .ts
// file of that name. Its two stats are asked once a path in a load and kept (adamicFiles): Program.Where
// names a file through displayName, never through the checker's cached file system, and lowering asks
// Where for every unit and finding, so one go/compiler/lower test binary stat'd one fixture's pair 238,336
// times (#npd568j). A load's sources don't change while it is read, as cachedvfs already assumes of the
// same disk, and a new load is a new sourceFileSystem, so a file written between two loads is seen by the second.
func (sourceFileSystem *sourceFileSystem) adamicFile(path tspath.RootedFilePath) (tspath.RootedFilePath, bool) {
	if !strings.HasSuffix(path.AsString(), ".a.ts") {
		return "", false
	}
	if kept, ok := sourceFileSystem.adamicFiles.Load(path); ok {
		answer, isAnswer := kept.(adamicAnswer)
		if !isAnswer {
			// Invariant: adamicFiles holds only what this method stores in it, an adamicAnswer for every path.
			panic(fmt.Sprintf("adamicFiles holds a %T", kept))
		}
		return answer.path, answer.found
	}
	answer := adamicAnswer{}
	if !sourceFileSystem.FS.FileExists(path) {
		answer.path = path.RemoveExtension(".ts").AppendSuffix("")
		answer.found = sourceFileSystem.FS.FileExists(answer.path)
	}
	sourceFileSystem.adamicFiles.Store(path, answer)
	return answer.path, answer.found
}

// displayName is the name a person wrote, for a file name the checker uses, as display shows it.
func (sourceFileSystem *sourceFileSystem) displayName(path tspath.RootedFilePath) string {
	name := path.AsString()
	if adamicPath, isAdamic := sourceFileSystem.adamicFile(path); isAdamic {
		name = adamicPath.AsString()
	}
	if sourceFileSystem.display != nil {
		return sourceFileSystem.display(name)
	}
	return name
}

func (sourceFileSystem *sourceFileSystem) FileExists(path tspath.RootedFilePath) bool {
	if _, isPrelude := preludeSource(path); isPrelude {
		return true
	}
	if _, isAdamic := sourceFileSystem.adamicFile(path); isAdamic {
		return true
	}
	if _, exists := sourceFileSystem.overlay[path]; exists {
		return true
	}
	return sourceFileSystem.FS.FileExists(path)
}

func (sourceFileSystem *sourceFileSystem) ReadFile(path tspath.RootedFilePath) (string, bool) {
	if source, isPrelude := preludeSource(path); isPrelude {
		return source, true
	}
	if source, exists := sourceFileSystem.overlay[path]; exists {
		return source, true
	}
	if adamicPath, isAdamic := sourceFileSystem.adamicFile(path); isAdamic {
		if source, exists := sourceFileSystem.overlay[adamicPath]; exists {
			return source, true
		}
		return sourceFileSystem.FS.ReadFile(adamicPath)
	}
	return sourceFileSystem.FS.ReadFile(path)
}

func (sourceFileSystem *sourceFileSystem) DirectoryExists(path tspath.RootedDirectoryPath) bool {
	return path == preludeDirectory || sourceFileSystem.FS.DirectoryExists(path)
}

func (sourceFileSystem *sourceFileSystem) Stat(path tspath.RootedPath) vfs.FileInfo {
	if adamicPath, isAdamic := sourceFileSystem.adamicFile(tspath.RootedFilePathFromPath(path)); isAdamic {
		return sourceFileSystem.FS.Stat(adamicPath.AsPath())
	}
	return sourceFileSystem.FS.Stat(path)
}

func (sourceFileSystem *sourceFileSystem) Realpath(path tspath.RootedPath) tspath.RootedPath {
	if _, isPrelude := preludeSource(tspath.RootedFilePathFromPath(path)); isPrelude {
		return path
	}
	if adamicPath, isAdamic := sourceFileSystem.adamicFile(tspath.RootedFilePathFromPath(path)); isAdamic {
		return tspath.RootedFilePathFromPath(sourceFileSystem.FS.Realpath(adamicPath.AsPath())).AppendSuffix(
			".ts",
		).AsPath()
	}
	return sourceFileSystem.FS.Realpath(path)
}

// The checker never writes. These refuse rather than pass through, so a write can't land on disk by
// accident through a file system that exists to read.

func (sourceFileSystem *sourceFileSystem) WriteFile(path tspath.RootedFilePath, data string) error {
	return errorReadOnly
}

func (sourceFileSystem *sourceFileSystem) AppendFile(path tspath.RootedFilePath, data string) error {
	return errorReadOnly
}

func (sourceFileSystem *sourceFileSystem) Remove(path tspath.RootedPath) error {
	return errorReadOnly
}

func (sourceFileSystem *sourceFileSystem) Chtimes(path tspath.RootedPath, aTime time.Time, mTime time.Time) error {
	return errorReadOnly
}
