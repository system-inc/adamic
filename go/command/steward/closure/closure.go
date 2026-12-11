// Package closure lists everything a machine must hold to build and test Adamic, derived fresh from the tree: the Go
// toolchain go.mod names, every module of the workspace's build list with its go.sum hash, every submodule gitlink with
// its pinned commit (nested ones included), every npm lockfile with its resolved packages, and the corpus pins the
// tests read upstream files at. Nothing in the listing is written by hand: go answers for the modules, git for the
// gitlinks and the tracked lockfiles, and Go's own parser for the corpus pins.
//
// A box that lacks one of these fails mid-run, inside a test (a module the image's cache lacks, a cohere commit no
// mirror holds, an npm package an offline install can't find). The listing is what lets a runner lay the closure, or
// name what it can't lay, before the job's work starts.
package closure

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// A Listing is the tree's closure, one value that encodes to JSON.
type Listing struct {
	Go         GoClosure   `json:"go"`
	Gitlinks   []Gitlink   `json:"gitlinks"`
	Lockfiles  []Lockfile  `json:"lockfiles"`
	CorpusPins []CorpusPin `json:"corpusPins"`
}

// A HashedFile is a file of the tree, slash separated and relative to its root, with the sha256 of its bytes.
type HashedFile struct {
	Path   string `json:"path"`
	Sha256 string `json:"sha256"`
}

// Runner runs the program name (go or git) with arguments in directory and returns what it printed on standard
// output. It is handed in, so a test stands in for both and never runs either.
type Runner func(directory string, name string, arguments ...string) ([]byte, error)

// RunCommand is the real Runner: git through toolchain.GitCommandIn and anything else through toolchain.CommandIn, so
// each answers from the tree alone and never from the machine's git or go configuration, as every other adamic
// package that runs them does.
func RunCommand(directory string, name string, arguments ...string) ([]byte, error) {
	var command *exec.Cmd
	if name == "git" {
		command = toolchain.GitCommandIn(directory, arguments...)
	} else {
		command = toolchain.CommandIn(directory, name, arguments...)
	}
	var standardError bytes.Buffer
	command.Stderr = &standardError
	output, runError := command.Output()
	if runError != nil {
		return nil, fmt.Errorf("%s %s in %s: %w: %s", name, strings.Join(arguments, " "), directory, runError,
			strings.TrimSpace(standardError.String()))
	}
	return output, nil
}

// Read is the listing for the tree at root, asking run for what go and git answer.
func Read(root string, run Runner) (Listing, error) {
	top, topError := resolvedRoot(root)
	if topError != nil {
		return Listing{}, topError
	}
	goClosure, goError := readGo(top, run)
	if goError != nil {
		return Listing{}, fmt.Errorf("the Go closure: %w", goError)
	}
	rootEntries, entriesError := indexEntries(top, run)
	if entriesError != nil {
		return Listing{}, fmt.Errorf("the tree's tracked files: %w", entriesError)
	}
	gitlinks, gitlinksError := readGitlinks(top, top, rootEntries, run)
	if gitlinksError != nil {
		return Listing{}, fmt.Errorf("the gitlinks: %w", gitlinksError)
	}
	lockfiles, lockfilesError := readLockfiles(top, rootEntries)
	if lockfilesError != nil {
		return Listing{}, fmt.Errorf("the npm lockfiles: %w", lockfilesError)
	}
	corpusPins, corpusPinsError := readCorpusPins(top)
	if corpusPinsError != nil {
		return Listing{}, fmt.Errorf("the corpus pins: %w", corpusPinsError)
	}
	return Listing{Go: goClosure, Gitlinks: gitlinks, Lockfiles: lockfiles, CorpusPins: corpusPins}, nil
}

// Print writes the listing for the tree at root to output as indented JSON, go and git run for real. It is what the
// steward's closure command calls.
func Print(root string, output io.Writer) error {
	listing, readError := Read(root, RunCommand)
	if readError != nil {
		return readError
	}
	encoded, encodeError := json.MarshalIndent(listing, "", "  ")
	if encodeError != nil {
		return encodeError
	}
	_, writeError := fmt.Fprintln(output, string(encoded))
	return writeError
}

// resolvedRoot is root as an absolute path with every symbolic link on the way followed, the spelling go prints a
// module's directory in, so a directory go names is read relative to it.
func resolvedRoot(root string) (string, error) {
	absolute, absoluteError := filepath.Abs(root)
	if absoluteError != nil {
		return "", absoluteError
	}
	resolved, resolveError := filepath.EvalSymlinks(absolute)
	if resolveError != nil {
		return "", resolveError
	}
	return resolved, nil
}

// insideRoot is directory, which go or the tree names, relative to top and slash separated, or an error when it lies
// outside the tree: the listing names what the tree holds by the tree's own paths, never by one machine's.
func insideRoot(top string, directory string) (string, error) {
	resolved, resolveError := filepath.EvalSymlinks(directory)
	if resolveError != nil {
		return "", resolveError
	}
	relative, relativeError := filepath.Rel(top, resolved)
	if relativeError != nil {
		return "", relativeError
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s is outside the tree %s", directory, top)
	}
	return filepath.ToSlash(relative), nil
}

// hashedFile reads the file at path, relative to top and slash separated, and hashes its bytes.
func hashedFile(top string, path string) (HashedFile, []byte, error) {
	contents, readError := os.ReadFile(filepath.Join(top, filepath.FromSlash(path)))
	if readError != nil {
		return HashedFile{}, nil, readError
	}
	sum := sha256.Sum256(contents)
	return HashedFile{Path: path, Sha256: hex.EncodeToString(sum[:])}, contents, nil
}

// joinedPath joins a directory relative to the root, "." or "" for the root itself, and a slash-separated path.
func joinedPath(directory string, path string) string {
	if directory == "" || directory == "." {
		return path
	}
	return directory + "/" + path
}
