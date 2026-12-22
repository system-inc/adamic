package build_cache

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
)

// A DirectoryFile is a file under a directory, by its path from it with forward slashes, and the sha256 of what it
// holds.
type DirectoryFile struct {
	Path string
	Sum  [sha256.Size]byte
}

// DirectoryFiles are the files under directory, in order by each folder's names, for a key to hold a directory of the
// machine by what a build reads in it. A link is read through, directory itself and each folder and file in it, as
// opening one by its path does, so an edit behind it is seen. One that leads nowhere holds nothing a build can read and
// is left out, and one that leads back to a folder it's in is an error, since its files have no end.
func DirectoryFiles(directory string) ([]DirectoryFile, error) {
	return directoryFiles(directory, "", nil)
}

// directoryFiles are DirectoryFiles of directory, named from below, inside the folders above, each as it resolves.
func directoryFiles(directory string, below string, above []string) ([]DirectoryFile, error) {
	resolvedDirectory, resolveSymlinksError := filepath.EvalSymlinks(directory)
	if resolveSymlinksError != nil {
		return nil, resolveSymlinksError
	}
	if slices.Contains(above, resolvedDirectory) {
		return nil, fmt.Errorf("%s leads back to %s, which it's in", directory, resolvedDirectory)
	}
	entries, readDirectoryError := os.ReadDir(resolvedDirectory)
	if readDirectoryError != nil {
		return nil, readDirectoryError
	}
	within := append(slices.Clone(above), resolvedDirectory)
	var files []DirectoryFile
	for _, entry := range entries {
		at, name := filepath.Join(directory, entry.Name()), path.Join(below, entry.Name())
		information, statError := os.Stat(at)
		switch {
		case errors.Is(statError, fs.ErrNotExist) && entry.Type()&fs.ModeSymlink != 0:
		case statError != nil:
			return nil, statError
		case information.IsDir():
			inside, insideError := directoryFiles(at, name, within)
			if insideError != nil {
				return nil, insideError
			}
			files = append(files, inside...)
		case information.Mode().IsRegular():
			contents, readError := os.ReadFile(at)
			if readError != nil {
				return nil, readError
			}
			files = append(files, DirectoryFile{name, sha256.Sum256(contents)})
		}
	}
	return files, nil
}
