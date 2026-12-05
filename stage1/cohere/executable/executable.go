// Package executable publishes executable copies without leaking writable descriptors into sibling forks.
// Keeping this helper and its fork-isolation proof separate lets Loom select a small declared compiler consumer.
package executable

import (
	"os"
	"path/filepath"
	"syscall"
)

// Write excludes forks until the writable descriptor is closed; rename alone preserves its inode.
// A sibling fork can inherit the descriptor and make exec fail with `ETXTBSY` (golang/go#22315).
// This follows main's 80640d7a executable writer.
func Write(path string, data []byte) error {
	var temporary string
	defer func() {
		if temporary != "" {
			// Ignored: after the rename the temporary is gone and there is nothing to remove, and after a failure
			// a dot-named scratch file left beside path costs disk and is never executed.
			os.Remove(temporary)
		}
	}()
	publishError := func() error {
		syscall.ForkLock.Lock()
		defer syscall.ForkLock.Unlock()
		file, temporaryFileError := os.CreateTemp(filepath.Dir(path), ".executable-*")
		if temporaryFileError != nil {
			return temporaryFileError
		}
		temporary = file.Name()
		if _, writeError := file.Write(data); writeError != nil {
			// Ignored: the failed write is returned, which is the outcome, and the deferred removal discards the file.
			file.Close()
			return writeError
		}
		if chmodError := file.Chmod(0o755); chmodError != nil {
			// Ignored: the failed chmod is returned, which is the outcome, and the deferred removal discards the file.
			file.Close()
			return chmodError
		}
		return file.Close()
	}()
	if publishError != nil {
		return publishError
	}
	return os.Rename(temporary, path)
}
