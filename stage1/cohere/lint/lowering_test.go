package lint

import (
	"context"
	"path/filepath"
	"sync"

	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
)

// lowerPort lowers a program whose entry is a port's main.ts, the unmodified package or a scratch copy of it that
// copyPort made: a mutant of a rule, or the port with its imports respelled as absolute paths. A copy of a listed `.a`
// has new bytes and the grandfather list matches a file by its bytes, so the program is told that the files under its
// entry's directory are copies of the files of this package (load.Program.CopiedFrom, #w3h2sx6), and the lowering
// lends each one that is a copy of a listed file the exemption its original has. The package itself names itself as
// the original, which changes nothing for it.
func lowerPort(ctx context.Context, program *load.Program) (*ir.Program, error) {
	program.CopiedFrom(filepath.Dir(program.FileName(program.Files()[0])), packageDirectory)
	copiedFiles.Range(func(copied, original any) bool {
		program.CopiedFrom(copied.(string), original.(string))
		return true
	})
	return lower.Lower(ctx, program)
}

// copiedFiles are the files a test wrote that are copies of a file of this package at another path, each copy's path
// to its original's: a fixture the package keeps under testdata, written into a port's rules where a rule goes.
var copiedFiles sync.Map

// noteCopiedFile says that the file at copied is a copy of the file at original, so lowerPort lends it the exemption
// its original has (load.Program.CopiedFrom). A test calls it where it writes the copy.
func noteCopiedFile(copied, original string) {
	copiedFiles.Store(copied, original)
}
