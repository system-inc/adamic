package build_cache

import (
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// trackedFiles is what git tracks in one repository: each tracked path (a file, a symbolic link, or a submodule's
// gitlink), relative to it, and every directory holding one. all is set when git couldn't say, and then everything
// counts, as in a tree with no git at all.
type trackedFiles struct {
	paths, directories map[string]bool
	all                bool
	// objects are git's ids of the files the index (or an unpacked source's manifest) holds, by path, with their modes;
	// dirty are those whose working copy differs from the index, so a read set values a clean file by its id without
	// reading it. taken is when git listed the index, or when the manifest's listing was written.
	objects map[string]gitObject
	dirty   map[string]bool
	taken   time.Time
	// checkout is the repository's directory when git listed it, "" for a manifest's listing, which has no working copy
	// to compare. Its dirty files are asked of git path by path as a key values them (askDirty), never of the whole
	// tree at once: a repository-wide diff-files stats every tracked file, and a test that values ten files would read,
	// to a trace of it, as having looked up every file the tree tracks (Keys' condition 1 on #0g4eykb). asked are the
	// paths git has answered for, under mutex, which guards dirty too.
	checkout string
	mutex    sync.Mutex
	asked    map[string]bool
}

// diffFilesBatch is how many paths one diff-files is asked of, so a key valuing thousands of files asks git a few
// times, never once a file, and never past the system's bound on a command's arguments.
const diffFilesBatch = 1000

// dirtyOf says whether relative, a file the index holds, differs from it: git is asked of it alone when no batch has
// asked of it (askDirty), so an answer never goes unasked.
func (files *trackedFiles) dirtyOf(relative string) bool {
	files.mutex.Lock()
	defer files.mutex.Unlock()
	files.askLocked([]string{relative})
	return files.dirty[relative]
}

// indexEntry reads one line of `git ls-files -s -v -z`, <tag> <mode> <id> <stage>\t<path>: the path, "" for a line that
// names none, what the index holds for it, and whether git compares the file with that. A tag other than H
// (assume-unchanged in lower case, S for skip-worktree) is a file git stops comparing with its index, and a stage above
// 0 is one side of a merge, so either's id may not be the file's and it is hashed.
func indexEntry(line string) (name string, object gitObject, compared bool) {
	fields, name, _ := strings.Cut(line, "\t")
	parts := strings.Fields(fields)
	if len(parts) != 4 {
		return "", gitObject{}, false
	}
	return name, gitObject{mode: parts[1], id: parts[2]}, parts[0] == "H" && parts[3] == "0"
}

// askGit runs one of git's commands over batch, paths of files' checkout, each a literal pathspec, so a name holding a
// space or a glob character names itself alone. Git reads .git, which no product's read set may hold, so asking is
// keying, and it runs with toolchain's git environment, so nothing of the home (a ~/.gitconfig's filter, fsmonitor or
// autocrlf) shapes the answer.
func (files *trackedFiles) askGit(command, batch []string) (lines []string, gitError error) {
	arguments := append([]string{"--literal-pathspecs", "-C", files.checkout}, command...)
	arguments = append(arguments, "--")
	arguments = append(arguments, batch...)
	var answer []byte
	keying(func() {
		answer, gitError = toolchain.GitCommand(arguments...).Output()
	})
	return strings.Split(string(answer), "\x00"), gitError
}

// askLocked asks git which of relatives, files the index holds, differ from it, those git hasn't answered for yet
// (askGit). diff-files asks no submodule whether it is dirty (--ignore-submodules): without it git runs status in every
// submodule, and that recurses, so a checkout's root, cohere and cohere's TypeScript submodule each swept that
// submodule's index (#npd568j); a gitlink is never asked, being no file, and a file inside a submodule is the nearest
// repository's own to answer.
//
// diff-files compares with the index as it is now, and objects hold it as it was listed, so a file edited before the
// listing and staged since is clean to git while its listed id is what it held before the edit. So the batch's entries
// are listed again, and a file whose entry isn't the one listed first is dirty. That listing comes after diff-files: a
// file staged between the two was dirty to diff-files, where the other order would miss it. It stats no file.
//
// A question git can't answer marks its paths dirty, so they're hashed, as a file git never answered for is, and a
// value never rests on an answer git didn't give. The caller holds files' mutex.
func (files *trackedFiles) askLocked(relatives []string) {
	if files.checkout == "" {
		return
	}
	pending := []string{}
	for _, relative := range relatives {
		if !files.asked[relative] {
			files.asked[relative] = true
			pending = append(pending, relative)
		}
	}
	for start := 0; start < len(pending); start += diffFilesBatch {
		batch := pending[start:min(start+diffFilesBatch, len(pending))]
		dirty, diffError := files.askGit([]string{"diff-files", "--ignore-submodules", "--name-only", "-z"}, batch)
		listed, listError := files.askGit([]string{"ls-files", "-s", "-v", "-z"}, batch)
		if diffError != nil || listError != nil {
			for _, relative := range batch {
				files.dirty[relative] = true
			}
			continue
		}
		for _, name := range dirty {
			if name != "" {
				files.dirty[name] = true
			}
		}
		held := map[string]gitObject{}
		for _, line := range listed {
			if name, object, compared := indexEntry(line); compared {
				held[name] = object
			}
		}
		for _, relative := range batch {
			if object, found := held[relative]; !found || object != files.objects[relative] {
				files.dirty[relative] = true
			}
		}
	}
}

// askDirty asks, in as few of git's runs as it can, whether each of names, files under root, differs from the index of
// the nearest repository above it, before a key values them: a key valuing many files asks git of those files alone.
// A name no repository's index holds as a file has nothing to ask.
func askDirty(root string, names []string) {
	byRepository := map[*trackedFiles][]string{}
	for _, name := range names {
		for at := filepath.Dir(name); inside(root, at) || at == root; at = filepath.Dir(at) {
			files := repositoryAt(at)
			if files == nil {
				if at == root {
					break
				}
				continue
			}
			relative, relativePathError := filepath.Rel(at, name)
			if relativePathError != nil || files.all {
				break
			}
			relative = filepath.ToSlash(relative)
			if object, held := files.objects[relative]; held && strings.HasPrefix(object.mode, "100") {
				byRepository[files] = append(byRepository[files], relative)
			}
			break
		}
	}
	for files, relatives := range byRepository {
		files.mutex.Lock()
		files.askLocked(relatives)
		files.mutex.Unlock()
	}
}
