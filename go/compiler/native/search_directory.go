package native

import (
	"path/filepath"
	"strings"
)

// A searchDirectory is one directory of clang's `<name>` search path: a framework directory (macOS's, marked
// "(framework directory)") resolves `<Foo/Bar.h>` to Foo.framework/Headers/Bar.h or Foo.framework/PrivateHeaders/Bar.h
// under it, and any other directory to Foo/Bar.h.
type searchDirectory struct {
	path      string
	framework bool
}

// candidates are the places clang looks for name in directory.
func (directory searchDirectory) candidates(name string) []string {
	if !directory.framework {
		return []string{filepath.Join(directory.path, name)}
	}
	framework, rest, nested := strings.Cut(name, "/")
	if !nested {
		return nil
	}
	return []string{
		filepath.Join(directory.path, framework+".framework", "Headers", rest),
		filepath.Join(directory.path, framework+".framework", "PrivateHeaders", rest),
	}
}
