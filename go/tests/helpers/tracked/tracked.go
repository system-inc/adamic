// Package tracked answers what git answers about a repository, its commit and its tracked files, for a source that
// has no .git. Loom's runners run prebuilt tests in a source unpacked from chunks of the tree's tracked files, and
// a chunk carries no .git (#cyasrr4). build-tree writes git's own answers for the tree and each submodule into that
// source, under ManifestDirectory at the tree's root, and this package reads them there. A directory that holds
// .git is asked through git, exactly as before: the manifest is read only where git can't answer. The steward's
// read-only copy of a change, which holds neither, is given the steward's own listing of its paths (Listed).
//
// The manifest is one directory per repository, at the repository's path under ManifestDirectory (the tree's own at
// its top, cohere's at libraries/cohere, cohere's TypeScript at libraries/cohere/libraries/typescript_go), holding
// three files, each a git command's output byte for byte, run in that repository:
//
//	HEAD    git rev-parse HEAD
//	commit  git cat-file commit HEAD
//	files   git ls-tree -r -z --full-tree HEAD
//
// The three are bound to each other as git binds them: commit hashes to `HEAD`, and its tree line is the tree that
// files rebuilds, so a listing from any other commit is refused. files is that commit's own listing, so its object
// ids are what each tracked file must hash to, and a submodule appears in its parent's files as a gitlink (mode
// 160000) naming the commit its own `HEAD` must equal. Write writes it.
package tracked

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// ManifestDirectory is where a source with no .git carries what git would answer about it, at the tree's root.
const ManifestDirectory = ".tracked"

const headFile = "HEAD"
const commitFile = "commit"
const filesFile = "files"

// Git reports whether git answers for directory: it holds .git, a repository's directory or a submodule's file. The
// look runs as key-time work (build_cache.Keying): whether a directory is a repository is the tree's structure, which
// PathsUnder's Tracked filter and a run's tree state already hold, and never a byte a build makes, so a traced build
// asking it reads no .git (#1p6sent: the second dry run refused css_numbers' and css_strings' Go answers for one Lstat
// of <dir>/.git per directory the walk entered).
func Git(directory string) bool {
	var lstatError error
	build_cache.Keying(func() { _, lstatError = os.Lstat(filepath.Join(directory, ".git")) })
	return lstatError == nil
}

// Head is the commit directory's repository is at: git rev-parse `HEAD` where git answers, else the manifest's `HEAD`,
// which must equal the gitlink its parent repository's manifest records for it.
func Head(directory string) (string, error) {
	if Git(directory) {
		output, gitError := git(directory, "rev-parse", "HEAD")
		if gitError != nil {
			return "", gitError
		}
		return strings.TrimSpace(string(output)), nil
	}
	found, manifestOfError := manifestOf(directory)
	if manifestOfError != nil {
		return "", manifestOfError
	}
	if found.listed {
		return "", fmt.Errorf("%s is listed by its paths alone (Listed), and no commit is bound to them", directory)
	}
	return found.head, nil
}

// Files is directory's repository's tracked entries in git's order: git ls-files --stage where git answers, else the
// manifest's. A submodule is one gitlink entry; its own files are its repository's.
func Files(directory string) ([]Entry, error) {
	if Git(directory) {
		output, gitError := git(directory, "ls-files", "--stage", "-z")
		if gitError != nil {
			return nil, gitError
		}
		return parseStage(directory, output)
	}
	found, manifestOfError := manifestOf(directory)
	if manifestOfError != nil {
		return nil, manifestOfError
	}
	return found.entries, nil
}

// Recursive is every tracked file of directory's repository and of each submodule inside it, repository-relative, in
// the order git ls-files --recurse-submodules prints them: a submodule's files where its gitlink sorts. Where git
// answers it runs that command; in a manifest a gitlink with no manifest of its own is refused, not skipped.
func Recursive(directory string) ([]string, error) {
	if Git(directory) {
		output, gitError := git(directory, "ls-files", "--recurse-submodules", "-z")
		if gitError != nil {
			return nil, gitError
		}
		return names(output), nil
	}
	found, manifestOfError := manifestOf(directory)
	if manifestOfError != nil {
		return nil, manifestOfError
	}
	var paths []string
	var expand func(prefix string, entries []Entry, directory string) error
	expand = func(prefix string, entries []Entry, directory string) error {
		for _, entry := range entries {
			if !entry.Submodule() {
				paths = append(paths, prefix+entry.Path)
				continue
			}
			submodule := filepath.Join(directory, filepath.FromSlash(entry.Path))
			inner, manifestOfError := manifestOf(submodule)
			if manifestOfError != nil {
				return manifestOfError
			}
			if expandError := expand(prefix+entry.Path+"/", inner.entries, submodule); expandError != nil {
				return expandError
			}
		}
		// A file on disk the record leaves out would be left out of the listing: a stale manifest, refused by name.
		extra, unrecordedError := unrecorded(directory, ".", entries)
		if unrecordedError != nil {
			return unrecordedError
		}
		if len(extra) != 0 {
			return fmt.Errorf(
				"%s: files the tree's manifest doesn't record and no .gitignore ignores (a stale manifest, or a leftover): %q",
				directory,
				extra,
			)
		}
		return nil
	}
	if expandError := expand("", found.entries, found.directory); expandError != nil {
		return nil, expandError
	}
	return paths, nil
}

// Unrecorded is every file at or under root (repository-relative) in directory's repository that the manifest
// doesn't record and the repository's own ignore rules (its .gitignore files, as git reads them) don't ignore: what
// git status lists as untracked. In a source with no .git it is how a stale manifest shows, a file the commit tracks
// but the record left out. Where git answers it is nil: untracked files are git's to judge, as they always were.
func Unrecorded(directory, root string) ([]string, error) {
	// Reads: .gitignore
	if Git(directory) {
		return nil, nil
	}
	found, manifestOfError := manifestOf(directory)
	if manifestOfError != nil {
		return nil, manifestOfError
	}
	return unrecorded(found.directory, root, found.entries)
}

// unrecorded walks root in the repository at directory the way git status does: into every directory the record
// holds a file under, past a submodule's (its own repository's), and, for anything else, asking git's ignore rules
// before it goes further, so an ignored node_modules is one question rather than thousands of files. A directory
// holding .git is another repository, listed as itself. The manifest at the tree's root is the source's record.
func unrecorded(directory, root string, entries []Entry) ([]string, error) {
	// cleanRoot is root as the record spells a path: slashed and clean.
	cleanRoot := path.Clean(filepath.ToSlash(root))
	recorded, directories, submodules := map[string]bool{}, map[string]bool{".": true}, map[string]bool{}
	for _, entry := range entries {
		if entry.Submodule() {
			submodules[entry.Path] = true
		} else {
			recorded[entry.Path] = true
		}
		for parent := path.Dir(entry.Path); parent != "."; parent = path.Dir(parent) {
			directories[parent] = true
		}
	}
	_, manifestStatError := os.Stat(filepath.Join(directory, ManifestDirectory))
	holdsManifest := manifestStatError == nil
	var found []string
	var candidates []string
	var visit func(relative string, known bool) error
	// visit lists a directory's children: a known directory's unknown children become candidates for the ignore
	// rules, and a candidate directory that isn't ignored has all its children asked in turn.
	visit = func(relative string, known bool) error {
		children, readDirectoryError := os.ReadDir(filepath.Join(directory, filepath.FromSlash(relative)))
		if readDirectoryError != nil {
			return readDirectoryError
		}
		for _, child := range children {
			name := path.Join(relative, child.Name())
			switch {
			case child.IsDir() && (submodules[name] || name == ManifestDirectory && holdsManifest):
			case child.IsDir() && known && directories[name]:
				if visitError := visit(name, true); visitError != nil {
					return visitError
				}
			case !child.IsDir() && known && recorded[name]:
			default:
				candidates = append(candidates, name)
			}
		}
		return nil
	}
	info, lstatError := os.Lstat(filepath.Join(directory, filepath.FromSlash(cleanRoot)))
	if lstatError != nil {
		return nil, lstatError
	}
	switch {
	case !info.IsDir() && !recorded[cleanRoot]:
		candidates = append(candidates, cleanRoot)
	case info.IsDir() && directories[cleanRoot] && !submodules[cleanRoot]:
		if visitError := visit(cleanRoot, true); visitError != nil {
			return nil, visitError
		}
	case info.IsDir() && !submodules[cleanRoot]:
		candidates = append(candidates, cleanRoot)
	}
	for len(candidates) != 0 {
		ignored, ignoredPathsError := ignoredPaths(directory, candidates)
		if ignoredPathsError != nil {
			return nil, ignoredPathsError
		}
		asked := candidates
		candidates = nil
		for _, name := range asked {
			if ignored[name] {
				continue
			}
			info, statError := os.Lstat(filepath.Join(directory, filepath.FromSlash(name)))
			if statError != nil {
				return nil, statError
			}
			if !info.IsDir() {
				found = append(found, name)
				continue
			}
			if _, statError := os.Lstat(filepath.Join(directory, filepath.FromSlash(name), ".git")); statError == nil {
				found = append(found, name+"/")
				continue
			}
			if visitError := visit(name, false); visitError != nil {
				return nil, visitError
			}
		}
	}
	sort.Strings(found)
	return found, nil
}

// ignoredPaths asks git which of asked (relative to directory) the repository's own ignore rules ignore: its
// .gitignore files and nothing of the machine's (no global or system configuration, no core.excludesFile, an empty
// info/exclude). The directory has no .git, so git runs against an empty scratch repository with directory as its
// work tree, and --no-index reads only the rules.
func ignoredPaths(directory string, asked []string) (map[string]bool, error) {
	scratch, temporaryDirectoryError := os.MkdirTemp("", "tracked-ignore-")
	if temporaryDirectoryError != nil {
		return nil, temporaryDirectoryError
	}
	// Ignored: the scratch repository only holds git's empty excludes while it reads the rules, so one left behind is
	// a directory under the system's temporary directory, and no answer changes.
	defer os.RemoveAll(scratch)
	initialize := toolchain.GitCommand("init", "-q", "--bare", scratch)
	if output, combinedOutputError := initialize.CombinedOutput(); combinedOutputError != nil {
		return nil, fmt.Errorf("git init for the ignore rules: %w: %s", combinedOutputError, output)
	}
	if writeError := os.WriteFile(filepath.Join(scratch, "info", "exclude"), nil, 0o644); writeError != nil {
		return nil, writeError
	}
	var input bytes.Buffer
	// Each name is a path, never a pathspec: an untracked file named ":(glob)x" or ":!y" is just a file. "./" keeps
	// its first character from reading as magic; GIT_LITERAL_PATHSPECS can't, since check-ignore refuses every magic,
	// literal among them (git 2.54).
	for _, name := range asked {
		input.WriteString("./" + name)
		input.WriteByte(0)
	}
	command := toolchain.GitCommand(
		"--git-dir="+scratch,
		"--work-tree="+directory,
		"-c",
		"core.bare=false",
		"-c",
		"core.excludesFile="+os.DevNull,
		"check-ignore",
		"--no-index",
		"-z",
		"--stdin",
	)
	command.Dir = directory
	command.Stdin = &input
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, outputError := command.Output()
	// check-ignore exits 1 when it ignores nothing.
	if exit := (*exec.ExitError)(nil); errors.As(outputError, &exit) && exit.ExitCode() == 1 && stderr.Len() == 0 {
		outputError = nil
	}
	if outputError != nil {
		return nil, fmt.Errorf(
			"git check-ignore in %s: %w: %s",
			directory,
			outputError,
			strings.TrimSpace(stderr.String()),
		)
	}
	ignored := map[string]bool{}
	for _, name := range names(output) {
		ignored[strings.TrimPrefix(name, "./")] = true
	}
	return ignored, nil
}

// PathsUnder is every tracked file at or under root (repository-relative) in directory's repository, sorted and
// repository-relative, never a submodule's gitlink. Under Workshop's trace (build_cache.Tracing) a checkout is walked
// from root, keeping what build_cache.Tracked says the tree carries and leaving a nested repository and an untracked
// directory unentered, so the trace records one listing per directory walked and the build's read set keys the
// listing itself; git ls-files there would be a read of .git, which no key can name (#1p6sent). Elsewhere it is git's
// answer, or the manifest's.
//
// A directory below root named in skip is never entered, and nothing under it is listed: the walk leaves it unlisted,
// so a file added or deleted there moves no read set (lint's compiler corpus skips each rule's evidence/, #hp8gq3e),
// and git's answer drops the same paths.
func PathsUnder(directory, root string, skip ...string) ([]string, error) {
	absolute, absolutePathError := filepath.Abs(directory)
	if absolutePathError != nil {
		return nil, absolutePathError
	}
	var paths []string
	if !build_cache.Tracing() || !Git(absolute) {
		entries, filesError := Files(absolute)
		if filesError != nil {
			return nil, filesError
		}
		for _, entry := range Under(entries, root) {
			if !entry.Submodule() && !Skipped(root, entry.Path, skip) {
				paths = append(paths, entry.Path)
			}
		}
		return paths, nil
	}
	start := filepath.Join(absolute, filepath.FromSlash(root))
	walkError := filepath.WalkDir(start, func(name string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() {
			// A nested repository is its own (git lists only its gitlink), root included; the repository's root never
			// is.
			if name != absolute && (Git(name) || !build_cache.Tracked(absolute, name, true)) {
				return filepath.SkipDir
			}
			if name != start && slices.Contains(skip, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if build_cache.Tracked(absolute, name, false) {
			relative, relativePathError := filepath.Rel(absolute, name)
			if relativePathError != nil {
				return relativePathError
			}
			paths = append(paths, filepath.ToSlash(relative))
		}
		return nil
	})
	sort.Strings(paths)
	return paths, walkError
}

// Skipped is whether name, a repository-relative path at or under root, sits in a directory below root whose name skip
// holds, as PathsUnder's walk leaves such a directory unentered.
func Skipped(root, name string, skip []string) bool {
	if len(skip) == 0 {
		return false
	}
	cleanRoot := path.Clean(filepath.ToSlash(root))
	cleanName := path.Clean(filepath.ToSlash(name))
	below := cleanName
	if cleanRoot != "." {
		below = strings.TrimPrefix(cleanName, cleanRoot+"/")
	}
	for parent := path.Dir(below); parent != "."; parent = path.Dir(parent) {
		if slices.Contains(skip, path.Base(parent)) {
			return true
		}
	}
	return false
}

// Under is the entries at or under root, a repository-relative path; "." is every entry.
func Under(entries []Entry, root string) []Entry {
	cleanRoot := path.Clean(filepath.ToSlash(root))
	var under []Entry
	for _, entry := range entries {
		if cleanRoot == "." || entry.Path == cleanRoot || strings.HasPrefix(entry.Path, cleanRoot+"/") {
			under = append(under, entry)
		}
	}
	return under
}

// Changed reads each file entry (gitlinks are skipped) in directory and names those missing, and those that aren't
// what the record holds: another kind (a file for a link, a directory for a file), another executable bit, or content
// that doesn't hash to the entry's object. It is what git diff against `HEAD` answers, for a source with no .git. An
// entry with no object id, a listed tree's (Listed), is refused, since nothing says what it should hash to.
func Changed(directory string, entries []Entry) (missing, changed []string, changedError error) {
	type verdict struct {
		missing, changed bool
		differsError     error
	}
	verdicts := make([]verdict, len(entries))
	work := make(chan int)
	var group sync.WaitGroup
	for range max(1, runtime.GOMAXPROCS(0)) {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range work {
				missing, changed, differsError := differs(directory, entries[index])
				verdicts[index] = verdict{missing, changed, differsError}
			}
		}()
	}
	for index, entry := range entries {
		if !entry.Submodule() {
			work <- index
		}
	}
	close(work)
	group.Wait()
	for index, verdict := range verdicts {
		switch {
		case verdict.differsError != nil:
			return nil, nil, verdict.differsError
		case verdict.missing:
			missing = append(missing, entries[index].Path)
		case verdict.changed:
			changed = append(changed, entries[index].Path)
		}
	}
	return missing, changed, nil
}

func differs(directory string, entry Entry) (missing, changed bool, differsError error) {
	if entry.Object == "" {
		return false, false, fmt.Errorf(
			"%s's entry %s carries no object id (a tree listed by its paths alone, Listed), so whether it changed "+
				"can't be answered",
			directory,
			entry.Path,
		)
	}
	name := filepath.Join(directory, filepath.FromSlash(entry.Path))
	info, statError := os.Lstat(name)
	if errors.Is(statError, os.ErrNotExist) {
		return true, false, nil
	}
	if statError != nil {
		return false, false, statError
	}
	var content io.Reader
	switch {
	case entry.Mode == "120000" && info.Mode()&os.ModeSymlink != 0:
		target, readLinkError := os.Readlink(name)
		if readLinkError != nil {
			return false, false, readLinkError
		}
		content = strings.NewReader(target)
	case (entry.Mode == "100644" || entry.Mode == "100755") && info.Mode().IsRegular():
		// git's rule: a file is executable when its owner may execute it.
		if (info.Mode().Perm()&0o100 != 0) != (entry.Mode == "100755") {
			return false, true, nil
		}
		file, openError := os.Open(name)
		if openError != nil {
			return false, false, openError
		}
		// Ignored: the file is only read, and its object is hashed before it closes, so a failed close changes no
		// verdict.
		defer file.Close()
		content = file
	default:
		return false, true, nil
	}
	object, blobObjectError := blobObject(content, len(entry.Object))
	if blobObjectError != nil {
		return false, false, fmt.Errorf("hashing %s: %w", name, blobObjectError)
	}
	return false, object != entry.Object, nil
}

// blobObject is git's object id for content as a blob: sha1 for a 40-digit id, sha256 for a 64-digit one.
func blobObject(content io.Reader, digits int) (string, error) {
	data, readError := io.ReadAll(content)
	if readError != nil {
		return "", readError
	}
	return object("blob", data, digits)
}

// Write puts git's answers for checkout, and for each submodule under it that git has checked out, into tree's
// manifest: `HEAD` and files as the package names them, one repository at a time. It is what build-tree writes into the
// source it chunks, and tests use it to make a source with no .git.
func Write(checkout, tree string) error {
	var write func(directory, relative string) error
	write = func(directory, relative string) error {
		head, gitError := git(directory, "rev-parse", "HEAD")
		if gitError != nil {
			return gitError
		}
		commit, gitError := git(directory, "cat-file", "commit", "HEAD")
		if gitError != nil {
			return gitError
		}
		listing, gitError := git(directory, "ls-tree", "-r", "-z", "--full-tree", "HEAD")
		if gitError != nil {
			return gitError
		}
		destination := filepath.Join(tree, ManifestDirectory, filepath.FromSlash(relative))
		if createDirectoryError := os.MkdirAll(destination, 0o755); createDirectoryError != nil {
			return createDirectoryError
		}
		if writeError := os.WriteFile(filepath.Join(destination, headFile), head, 0o644); writeError != nil {
			return writeError
		}
		if writeError := os.WriteFile(filepath.Join(destination, commitFile), commit, 0o644); writeError != nil {
			return writeError
		}
		if writeError := os.WriteFile(filepath.Join(destination, filesFile), listing, 0o644); writeError != nil {
			return writeError
		}
		entries, parseTreeError := parseTree(directory, listing)
		if parseTreeError != nil {
			return parseTreeError
		}
		for _, entry := range entries {
			submodule := filepath.Join(directory, filepath.FromSlash(entry.Path))
			if entry.Submodule() && Git(submodule) {
				if writeError := write(submodule, path.Join(relative, entry.Path)); writeError != nil {
					return writeError
				}
			}
		}
		return nil
	}
	return write(checkout, "")
}

// A manifest is one repository's record: the directory it describes, its commit and its entries. A listed one holds
// paths alone (Listed): no commit, and entries with no object id.
type manifest struct {
	directory string
	head      string
	entries   []Entry
	listed    bool
}

// manifests holds each directory's manifest once read or listed (Listed), for the life of the process: a source's
// files are fixed while its tests run. A failed read is not kept, so a manifest written later is read then.
var manifests sync.Map

// Listed gives directory, a tree with no .git and no manifest, the entries a listing of its paths names, each file and
// link's path in git ls-files --recurse-submodules order, as the steward's read-only copy of a change is listed
// (steward.Context.ChangeFiles, go/command/steward/gate's JudgedRoot). Every path under one of gitlinks, the submodule
// paths the tree's own .gitmodules names, folds into one gitlink entry where git lists it, so a submodule answers as
// one entry and its own files stay its repository's, as Files answers a checkout. Files, PathsUnder and Unrecorded
// then answer directory from the listing, for the life of the process, and nothing is written in directory.
//
// A listing holds paths alone, so what it can't answer is refused by name rather than guessed: an entry carries no
// mode and no object id (only a gitlink's mode, 160000), so Changed refuses its entries; Head refuses, since no commit
// is bound to the paths; and a directory under directory, a submodule's above all, is refused, since the listing is
// directory's repository's alone. A gitlink a path of the listing names as a file, one inside another, or one that
// isn't a clean path inside the tree is refused, and so is directory listed again with other entries, since a tree's
// files are fixed while it is judged.
func Listed(directory string, paths []string, gitlinks []string) error {
	absolute, absolutePathError := filepath.Abs(directory)
	if absolutePathError != nil {
		return absolutePathError
	}
	for _, gitlink := range gitlinks {
		if gitlink == "" || gitlink == "." || path.Clean(gitlink) != gitlink || path.IsAbs(gitlink) ||
			gitlink == ".." || strings.HasPrefix(gitlink, "../") {
			return fmt.Errorf("%s: the submodule path %q isn't a clean path inside the tree", absolute, gitlink)
		}
		for _, other := range gitlinks {
			if strings.HasPrefix(gitlink, other+"/") {
				return fmt.Errorf("%s: the submodule %s lies inside the submodule %s", absolute, gitlink, other)
			}
		}
		if slices.Contains(paths, gitlink) {
			return fmt.Errorf("%s: the listing names %s as a file, and it is a submodule", absolute, gitlink)
		}
	}
	found := &manifest{directory: absolute, listed: true}
	folded := map[string]bool{}
	for _, name := range paths {
		gitlink, inside := "", false
		for _, each := range gitlinks {
			if strings.HasPrefix(name, each+"/") {
				gitlink, inside = each, true
				break
			}
		}
		switch {
		case !inside:
			found.entries = append(found.entries, Entry{Path: name})
		case !folded[gitlink]:
			folded[gitlink] = true
			found.entries = append(found.entries, Entry{Mode: "160000", Path: gitlink})
		}
	}
	loaded, _ := manifests.LoadOrStore(absolute, found)
	held, isManifest := loaded.(*manifest)
	if !isManifest {
		// Invariant: manifestOf and Listed are the writers of manifests, and they store only a *manifest.
		panic(fmt.Sprintf("tracked: manifests holds a %T for %s", loaded, absolute))
	}
	if !held.listed || !slices.Equal(held.entries, found.entries) {
		return fmt.Errorf("%s holds a record of other entries already, and can't be listed again", absolute)
	}
	return nil
}

// listedAbove is the refusal for directory when a tree above it is Listed: the listing is that tree's repository's
// alone, so a directory inside it, a submodule's or another, has no record of its own. It is nil when no tree above
// directory is listed.
func listedAbove(directory string) error {
	for above := filepath.Dir(directory); ; above = filepath.Dir(above) {
		if loaded, ok := manifests.Load(above); ok {
			if held, isManifest := loaded.(*manifest); isManifest && held.listed {
				relative, relativePathError := filepath.Rel(above, directory)
				if relativePathError != nil {
					return relativePathError
				}
				relative = filepath.ToSlash(relative)
				for _, entry := range held.entries {
					if entry.Submodule() && (relative == entry.Path || strings.HasPrefix(relative, entry.Path+"/")) {
						return fmt.Errorf(
							"%s lies in the submodule %s of a tree listed by its paths, which hold no record of a "+
								"submodule's own repository",
							directory,
							entry.Path,
						)
					}
				}
				return fmt.Errorf(
					"%s lies inside a tree listed by its paths, which hold a record of that tree's repository alone",
					directory,
				)
			}
		}
		if filepath.Dir(above) == above {
			return nil
		}
	}
}

// manifestOf finds the tree root at or above directory that holds ManifestDirectory and reads directory's record
// there, refusing one whose commit disagrees with the gitlink its parent repository records for it. A directory with
// neither .git nor a record is refused by name: its commit and its tracked files are unknown.
func manifestOf(directory string) (*manifest, error) {
	absolute, absolutePathError := filepath.Abs(directory)
	if absolutePathError != nil {
		return nil, absolutePathError
	}
	if loaded, ok := manifests.Load(absolute); ok {
		cached, isManifest := loaded.(*manifest)
		if !isManifest {
			// Invariant: manifestOf and Listed are the writers of manifests, and they store only a *manifest.
			panic(fmt.Sprintf("tracked: manifests holds a %T for %s", loaded, absolute))
		}
		return cached, nil
	}
	if aboveError := listedAbove(absolute); aboveError != nil {
		return nil, aboveError
	}
	found, readManifestError := readManifest(absolute)
	if readManifestError != nil {
		return nil, readManifestError
	}
	manifests.Store(absolute, found)
	return found, nil
}

// asKeying is build_cache.Keying, the way readManifest reads the manifest: a test watches it.
var asKeying = build_cache.Keying

// readManifest reads directory's record and checks it against its parent's. The manifest stands where .git would, so
// reading it is key-time work (build_cache.Keying), as git's own answers are: under Workshop's trace a product test in
// an unpacked source never records .tracked in its read set, which refuses it as untracked (#asrz3cy). A parent's
// record is read by its own manifestOf, keyed on its own, so no keying runs inside another.
func readManifest(directory string) (*manifest, error) {
	var root string
	var relative string
	var found *manifest
	var readRecordError error
	asKeying(func() { root, relative, found, readRecordError = readRecord(directory) })
	if readRecordError != nil {
		return nil, readRecordError
	}
	if relative == "" {
		return found, nil
	}
	// A submodule's record must be the commit its parent pins: the nearest repository above it that has a record.
	for parent := path.Dir(relative); ; parent = path.Dir(parent) {
		parentDirectory := filepath.Join(root, filepath.FromSlash(parent))
		recorded := false
		asKeying(func() {
			_, statError := os.Stat(filepath.Join(root, ManifestDirectory, filepath.FromSlash(parent), headFile))
			recorded = statError == nil
		})
		if recorded {
			above, manifestOfError := manifestOf(parentDirectory)
			if manifestOfError != nil {
				return nil, manifestOfError
			}
			inside := strings.TrimPrefix(relative, parent+"/")
			if parent == "." {
				inside = relative
			}
			for _, entry := range above.entries {
				if entry.Path == inside && entry.Submodule() {
					if entry.Object != found.head {
						return nil, fmt.Errorf(
							"%s: the manifest's commit %s isn't %s, the gitlink %s records",
							directory,
							found.head,
							entry.Object,
							parentDirectory,
						)
					}
					return found, nil
				}
			}
			return nil, fmt.Errorf(
				"%s: the manifest records it, but %s's records no gitlink at %s",
				directory,
				parentDirectory,
				inside,
			)
		}
		if parent == "." {
			return nil, fmt.Errorf("%s: the manifest records it, but no repository above it", directory)
		}
	}
}

// readRecord finds the tree root at or above directory that holds ManifestDirectory and reads and binds directory's
// record there, returning the root and directory's path under it ("" for the root's own record).
func readRecord(directory string) (string, string, *manifest, error) {
	root := directory
	for {
		if info, statError := os.Stat(filepath.Join(root, ManifestDirectory)); statError == nil && info.IsDir() {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			return "", "", nil, fmt.Errorf(
				"%s has no .git, and no %s manifest at or above it records its commit and tracked files (build-tree writes one into the source it chunks)",
				directory,
				ManifestDirectory,
			)
		}
		root = parent
	}
	relative, relativePathError := filepath.Rel(root, directory)
	if relativePathError != nil {
		return "", "", nil, relativePathError
	}
	relative = filepath.ToSlash(relative)
	if relative == "." {
		relative = ""
	}
	record := filepath.Join(root, ManifestDirectory, filepath.FromSlash(relative))
	head, readError := os.ReadFile(filepath.Join(record, headFile))
	if readError != nil {
		return "", "", nil, fmt.Errorf(
			"%s has no .git, and the tree's manifest has no commit for it: %w",
			directory,
			readError,
		)
	}
	listing, readError := os.ReadFile(filepath.Join(record, filesFile))
	if readError != nil {
		return "", "", nil, fmt.Errorf(
			"%s has no .git, and the tree's manifest has no tracked files for it: %w",
			directory,
			readError,
		)
	}
	found := &manifest{directory: directory, head: strings.TrimSpace(string(head))}
	if !objectId(found.head) {
		return "", "", nil, fmt.Errorf(
			"%s: the manifest's commit %q isn't an object id",
			filepath.Join(record, headFile),
			found.head,
		)
	}
	var parseTreeError error
	if found.entries, parseTreeError = parseTree(filepath.Join(record, filesFile), listing); parseTreeError != nil {
		return "", "", nil, parseTreeError
	}
	commit, readError := os.ReadFile(filepath.Join(record, commitFile))
	if readError != nil {
		return "", "", nil, fmt.Errorf(
			"%s has no .git, and the tree's manifest has no commit object for it, so nothing binds its files to its commit: %w",
			directory,
			readError,
		)
	}
	if boundError := bound(record, found, commit); boundError != nil {
		return "", "", nil, boundError
	}
	return root, relative, found, nil
}

// parseTree reads git ls-tree -r -z's entries: "<mode> <type> <object>\t<path>", each ended by NUL.
func parseTree(source string, listing []byte) ([]Entry, error) {
	var entries []Entry
	for _, line := range names(listing) {
		header, name, ok := strings.Cut(line, "\t")
		fields := strings.Fields(header)
		if !ok ||
			name == "" ||
			len(fields) != 3 ||
			!knownMode(fields[0]) ||
			!objectId(fields[2]) ||
			(fields[1] == "commit") != (fields[0] == "160000") ||
			(fields[1] != "blob" && fields[1] != "commit") {
			return nil, fmt.Errorf("%s: %q isn't a git ls-tree -r entry", source, line)
		}
		entries = append(entries, Entry{Mode: fields[0], Object: fields[2], Path: name})
	}
	return entries, nil
}

// parseStage reads git ls-files --stage -z's entries: "<mode> <object> <stage>\t<path>", each ended by NUL.
func parseStage(source string, listing []byte) ([]Entry, error) {
	var entries []Entry
	for _, line := range names(listing) {
		header, name, ok := strings.Cut(line, "\t")
		fields := strings.Fields(header)
		if !ok || name == "" || len(fields) != 3 || !knownMode(fields[0]) || !objectId(fields[1]) {
			return nil, fmt.Errorf("%s: %q isn't a git ls-files --stage entry", source, line)
		}
		entries = append(entries, Entry{Mode: fields[0], Object: fields[1], Path: name})
	}
	return entries, nil
}

func knownMode(mode string) bool {
	return mode == "100644" || mode == "100755" || mode == "120000" || mode == "160000"
}

func objectId(text string) bool {
	return (len(text) == 40 || len(text) == 64) && strings.Trim(text, "0123456789abcdef") == ""
}

func names(data []byte) []string {
	listed := bytes.TrimSuffix(data, []byte{0})
	if len(listed) == 0 {
		return nil
	}
	return strings.Split(string(listed), "\x00")
}

// git runs as key-time work (build_cache.Keying): a read of .git is never a read of the build that asked, since no
// product's key can name one (#1p6sent). A build's own listing walks the tree instead (PathsUnder). It runs with
// toolchain's git environment: git's global and system configuration, and the excludes and attributes files that
// default under the home, out of reach, so its answer depends on the repository alone (#1p6sent: a product build read
// ~/.gitconfig through it, which no key can name).
func git(directory string, arguments ...string) ([]byte, error) {
	command := toolchain.GitCommand(append([]string{"-C", directory}, arguments...)...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	var output []byte
	var outputError error
	build_cache.Keying(func() { output, outputError = command.Output() })
	if outputError != nil {
		return nil, fmt.Errorf(
			"git %s in %s: %w: %s",
			strings.Join(arguments, " "),
			directory,
			outputError,
			strings.TrimSpace(stderr.String()),
		)
	}
	return output, nil
}

// bound refuses a record whose three files aren't one commit's: the commit object must hash to `HEAD`, and the tree it
// names must be the tree its files listing rebuilds.
func bound(record string, found *manifest, commit []byte) error {
	id, objectError := object("commit", commit, len(found.head))
	if objectError != nil {
		return fmt.Errorf("%s: hashing the commit object: %w", filepath.Join(record, commitFile), objectError)
	}
	if id != found.head {
		return fmt.Errorf(
			"%s: the commit object hashes to %s, not the manifest's commit %s",
			filepath.Join(record, commitFile),
			id,
			found.head,
		)
	}
	line, _, _ := bytes.Cut(commit, []byte("\n"))
	named, ok := strings.CutPrefix(string(line), "tree ")
	if !ok || !objectId(named) {
		return fmt.Errorf("%s: the commit object names no tree: %q", filepath.Join(record, commitFile), line)
	}
	rebuilt, treeObjectError := treeObject(found.entries, len(found.head))
	if treeObjectError != nil {
		return fmt.Errorf("%s: %w", filepath.Join(record, filesFile), treeObjectError)
	}
	if rebuilt != named {
		return fmt.Errorf(
			"%s: the listing rebuilds tree %s, and commit %s names tree %s: the files aren't that commit's",
			filepath.Join(record, filesFile),
			rebuilt,
			found.head,
			named,
		)
	}
	return nil
}

// treeObject is the id of the root tree git would write for entries: each directory a tree object of its children,
// "<mode> <name>\0<raw id>", in git's order (a directory's name compares as if it ended in "/"), subtrees as 40000.
func treeObject(entries []Entry, digits int) (string, error) {
	type child struct {
		mode, name, id string
		tree           bool
	}
	children := map[string][]child{}
	directories := map[string]bool{".": true}
	for _, entry := range entries {
		children[path.Dir(entry.Path)] = append(
			children[path.Dir(entry.Path)],
			child{mode: entry.Mode, name: path.Base(entry.Path), id: entry.Object},
		)
		for parent := path.Dir(entry.Path); parent != "." && !directories[parent]; parent = path.Dir(parent) {
			directories[parent] = true
			children[path.Dir(
				parent,
			)] = append(children[path.Dir(parent)], child{mode: "40000", name: path.Base(parent), tree: true})
		}
	}
	var build func(directory string) (string, error)
	build = func(directory string) (string, error) {
		list := children[directory]
		sortKey := func(item child) string {
			if item.tree {
				return item.name + "/"
			}
			return item.name
		}
		sort.Slice(list, func(left, right int) bool { return sortKey(list[left]) < sortKey(list[right]) })
		var content bytes.Buffer
		for index, item := range list {
			if index > 0 && list[index-1].name == item.name {
				return "", fmt.Errorf("%q is listed twice", path.Join(directory, item.name))
			}
			if item.tree {
				id, buildError := build(path.Join(directory, item.name))
				if buildError != nil {
					return "", buildError
				}
				item.id = id
			}
			raw, decodeStringError := hex.DecodeString(item.id)
			if decodeStringError != nil || len(item.id) != digits {
				return "", fmt.Errorf("%q has object %q", path.Join(directory, item.name), item.id)
			}
			fmt.Fprintf(&content, "%s %s\x00", item.mode, item.name)
			content.Write(raw)
		}
		return object("tree", content.Bytes(), digits)
	}
	return build(".")
}

// object is git's id for data as an object of kind: sha1 for a 40-digit repository, sha256 for a 64-digit one.
func object(kind string, data []byte, digits int) (string, error) {
	var sum hash.Hash
	switch digits {
	case 40:
		sum = sha1.New()
	case 64:
		sum = sha256.New()
	default:
		return "", fmt.Errorf("an object id of %d digits", digits)
	}
	fmt.Fprintf(sum, "%s %d\x00", kind, len(data))
	sum.Write(data)
	return hex.EncodeToString(sum.Sum(nil)), nil
}
