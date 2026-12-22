package load

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/tspath"
	"github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs"
)

// The prelude is exactly three files, each a real one beside this, each served at its path in the prelude
// directory, and IsPrelude, which answers by that directory, says yes to the two a program holds and to nothing
// of its own. A fourth prelude file nobody names here fails it, whether it's put beside these or served.
func TestThePreludeIsThreeFiles(test *testing.T) {
	test.Parallel()
	named := map[string]tspath.RootedFilePath{
		"prelude.d.ts":         preludePath,
		"prelude_console.d.ts": preludeConsolePath,
		"prelude_node.d.ts":    preludeNodePath,
	}

	// On disk: every prelude file beside load's source is one of the three.
	// This lists the whole folder, so a file added or removed there moves the key.
	// Reads paths: go/compiler/load/*
	onDisk, globError := filepath.Glob("prelude*.d.ts")
	if globError != nil {
		test.Fatal(globError)
	}
	want := make([]string, 0, len(named))
	for file := range named {
		want = append(want, file)
	}
	slices.Sort(want)
	slices.Sort(onDisk)
	if !slices.Equal(onDisk, want) {
		test.Fatalf("the prelude files beside load are %q, want exactly %q", onDisk, want)
	}

	// Served: each file's bytes at its path, and nothing at a path in the directory nobody names.
	view := &sourceFileSystem{FS: osvfs.FS()}
	for file, path := range named {
		data, readError := os.ReadFile(file)
		if readError != nil {
			test.Fatal(readError)
		}
		source, served := view.ReadFile(path)
		if !served || source != string(data) || !view.FileExists(path) {
			test.Errorf("%s isn't served as %s, byte for byte", path, file)
		}
	}
	unnamed := tspath.RootedFilePath(preludeDirectory + "/other.d.ts")
	if _, served := view.ReadFile(unnamed); served || view.FileExists(unnamed) {
		test.Errorf("the prelude directory serves %s, which nobody names", unnamed)
	}

	// In a program: the prelude and the standalone console, or the prelude and Node's, and never a program's own
	// file, even one in a directory of the prelude directory's name.
	directory := filepath.Join(test.TempDir(), "adamic-prelude")
	if createDirectoryError := os.Mkdir(directory, 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	for _, row := range []struct {
		source string
		want   []string
	}{
		{"console.log('standalone');\n", []string{string(preludePath), string(preludeConsolePath)}},
		{"import 'node:process';\nconsole.log('node');\n", []string{string(preludePath), string(preludeNodePath)}},
	} {
		entry := filepath.Join(directory, "main.a")
		if writeError := os.WriteFile(entry, []byte(row.source), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		program, loadError := Load([]string{entry})
		if loadError != nil {
			test.Fatal(loadError)
		}
		held := []string{}
		for _, file := range program.compiler.GetSourceFiles() {
			if IsPrelude(file) {
				held = append(held, file.FileName().AsString())
			}
		}
		slices.Sort(held)
		if !slices.Equal(held, row.want) {
			test.Errorf("%q holds the prelude files %q, want %q", row.source, held, row.want)
		}
		for _, own := range program.Files() {
			if IsPrelude(own) {
				test.Errorf("IsPrelude says yes to the program's own %s", own.FileName())
			}
		}
	}
}
