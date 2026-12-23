package build_cache

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// trackedFiles is what git tracks in one repository, of the paths git was asked for: each tracked path (a file, a
// symbolic link, or a submodule's gitlink), relative to it, and every directory holding one. Git is asked by path as a
// key needs one (listLocked), never for every file: a test that uses ten files would otherwise have asked about them
// all, and any edit of the tree would change git's answer (#q5jy8aw). all is set when git couldn't say, and then
// everything counts, as in a tree with no git at all. mutex guards every map here, since each grows as git answers.
type trackedFiles struct {
	paths, directories map[string]bool
	all                bool
	// listed are the paths git was asked for, each a file or a folder with all beneath it: a name at or below one that
	// git didn't list is untracked, and a name below none was never asked. "." is the whole repository, which a
	// manifest's listing holds from the start. submodulesListed says the repository's submodules were asked by name.
	listed           map[string]bool
	submodulesListed bool
	// objects are git's ids of the files the index (or an unpacked source's manifest) holds, by path, with their modes;
	// dirty are those whose working copy differs from the index, so a read set values a clean file by its id without
	// reading it. taken is when the repository was first met, before git listed any of its index, or when the
	// manifest's listing was written.
	objects map[string]gitObject
	dirty   map[string]bool
	taken   time.Time
	// checkout is the repository's directory when git listed it, "" for a manifest's listing, which has no working copy
	// to compare. Its dirty files are asked of git path by path as a key values them (askDirty), never of the whole
	// tree at once: a repository-wide diff-files stats every tracked file, and a test that values ten files would read,
	// to a trace of it, as having looked up every file the tree tracks (Keys' condition 1 on #0g4eykb). asked are the
	// paths git has answered that for.
	checkout string
	mutex    sync.Mutex
	asked    map[string]bool
}

// diffFilesBatch is how many paths one of git's runs is asked of, so a key valuing thousands of files asks git a few
// times, never once a file, and never past the system's bound on a command's arguments.
const diffFilesBatch = 1000

// newTrackedFiles is a repository git has said nothing of yet, met at taken; checkout is its directory, "" for one a
// manifest lists.
func newTrackedFiles(checkout string, taken time.Time) *trackedFiles {
	return &trackedFiles{
		paths:       map[string]bool{},
		directories: map[string]bool{},
		listed:      map[string]bool{},
		objects:     map[string]gitObject{},
		dirty:       map[string]bool{},
		taken:       taken,
		checkout:    checkout,
		asked:       map[string]bool{},
	}
}

// repositoryOf is the nearest repository above name at or under root, and name's path from it, or nil when there is
// none, as in an unpacked source with no manifest.
func repositoryOf(root, name string) (*trackedFiles, string) {
	for at := filepath.Dir(name); inside(root, at) || at == root; at = filepath.Dir(at) {
		if files := repositoryAt(at); files != nil {
			relative, relativePathError := filepath.Rel(at, name)
			if relativePathError != nil {
				return nil, ""
			}
			return files, filepath.ToSlash(relative)
		}
		if at == root {
			break
		}
	}
	return nil, ""
}

// holdLocked holds name as tracked, and each folder above it as one that holds a tracked path.
func (files *trackedFiles) holdLocked(name string) {
	files.paths[name] = true
	for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
		files.directories[parent] = true
	}
}

// coveredLocked says git was asked for relative, or for a folder above it, so what it tracks there is known.
func (files *trackedFiles) coveredLocked(relative string) bool {
	for at := relative; ; at = path.Dir(at) {
		if files.listed[at] {
			return true
		}
		if at == "." {
			return false
		}
	}
}

// entryAboveLocked says a tracked entry sits above relative: a submodule's gitlink, or a symbolic link the name was
// reached through. Git lists nothing below either, so everything there counts as the entry's. Inside a submodule whose
// files are there without its git directory (product_identity -elsewhere links cohere's in), the repository above knows
// the submodule only so.
func (files *trackedFiles) entryAboveLocked(relative string) bool {
	for parent := path.Dir(relative); parent != "."; parent = path.Dir(parent) {
		if files.paths[parent] {
			return true
		}
	}
	return false
}

// wholeRoots are the trees whose repositories git is asked for whole (askWhole).
var wholeRoots sync.Map

// askWhole has git asked for each repository at or under root whole from now on. Settling a trace asks for that: a
// trace, or the closure of the binary that ran it, names thousands of the tree's paths one by one.
func askWhole(root string) {
	wholeRoots.Store(root, true)
}

// askedWhole says the repository at checkout is one git is asked for whole.
func askedWhole(checkout string) bool {
	whole := false
	wholeRoots.Range(func(key, _ any) bool {
		root, isString := key.(string)
		whole = isString && (checkout == root || inside(root, checkout))
		return !whole
	})
	return whole
}

// listLocked asks git what it tracks at and below each of relatives it wasn't asked for yet, many in one run
// (askGit): a literal path, a file or a folder. A name git tracks nothing at answers nothing, which holds as an answer;
// a run that fails answers nothing too, and is told apart by its error, after which everything counts (all). A name
// below a tracked entry is never asked, since git can't say more of it. The caller holds files' mutex.
func (files *trackedFiles) listLocked(relatives []string) {
	if files.checkout == "" || files.all {
		return
	}
	wanted := relatives
	if len(relatives) > 0 && askedWhole(files.checkout) {
		wanted = []string{"."}
	}
	pending := []string{}
	named := map[string]bool{}
	for _, relative := range wanted {
		if !named[relative] && !files.coveredLocked(relative) && !files.entryAboveLocked(relative) {
			named[relative] = true
			pending = append(pending, relative)
		}
	}
	for start := 0; start < len(pending); start += diffFilesBatch {
		batch := pending[start:min(start+diffFilesBatch, len(pending))]
		lines, gitError := files.askGit([]string{"ls-files", "-s", "-v", "-z"}, batch)
		if gitError != nil {
			files.all = true
			return
		}
		for _, line := range lines {
			name, object, compared := indexEntry(line)
			if name == "" {
				continue
			}
			files.objects[name] = object
			if !compared {
				files.dirty[name] = true
			}
			files.holdLocked(name)
		}
		for _, relative := range batch {
			files.listed[relative] = true
		}
	}
}

// listSubmodulesLocked asks git for the repository's submodules by the paths .gitmodules gives them, so a name inside
// one is known for the submodule's by its gitlink alone, and no folder above it is listed to find that out. A path it
// misses costs a walk up (tracksLocked) and changes no answer.
func (files *trackedFiles) listSubmodulesLocked() {
	if files.submodulesListed || files.checkout == "" {
		return
	}
	files.submodulesListed = true
	var modules []byte
	// Ignored: a repository with no .gitmodules, or one that can't be read, names no submodule here.
	keying(func() { modules, _ = os.ReadFile(filepath.Join(files.checkout, ".gitmodules")) })
	submodules := []string{}
	for _, line := range strings.Split(string(modules), "\n") {
		setting, value, _ := strings.Cut(line, "=")
		if strings.TrimSpace(setting) == "path" && filepath.IsLocal(strings.TrimSpace(value)) {
			submodules = append(submodules, path.Clean(strings.TrimSpace(value)))
		}
	}
	files.listLocked(submodules)
}

// tracksLocked says whether the tree carries relative: git tracks it, or for a directory a path beneath it, or it sits
// below a tracked entry (entryAboveLocked). Git answers nothing of a name below an entry, as of one nobody tracks, so
// for a name it lists nothing at, each folder above is looked at, nearest first, until git tracks something there: the
// folder itself, an entry the name is below, or a path beneath the folder, which is then no entry. A folder git wasn't
// asked for is asked for then, after the submodules by name. The caller holds files' mutex.
func (files *trackedFiles) tracksLocked(relative string, directory bool) bool {
	files.listLocked([]string{relative})
	switch {
	case files.all || files.paths[relative] || files.entryAboveLocked(relative):
		return true
	case files.directories[relative]:
		return directory
	}
	for parent := path.Dir(relative); parent != "."; parent = path.Dir(parent) {
		if !files.directories[parent] && !files.coveredLocked(parent) {
			files.listSubmodulesLocked()
			files.listLocked([]string{parent})
		}
		switch {
		case files.all || files.paths[parent] || files.entryAboveLocked(parent):
			return true
		case files.directories[parent]:
			return false
		}
	}
	return false
}

// objectOf is what the index holds for relative, whether it holds it, and how long the repository's ids are, by any
// entry git listed.
func (files *trackedFiles) objectOf(relative string) (object gitObject, held bool, length int) {
	files.mutex.Lock()
	defer files.mutex.Unlock()
	files.listLocked([]string{relative})
	object, held = files.objects[relative]
	if held && !files.all {
		return object, true, len(object.id)
	}
	// Git has listed nothing yet, and an untracked file's value still needs the ids' length: any entry says it.
	if len(files.objects) == 0 {
		files.listSubmodulesLocked()
	}
	if len(files.objects) == 0 {
		files.listLocked([]string{"."})
	}
	for _, any := range files.objects {
		return gitObject{}, false, len(any.id)
	}
	return gitObject{}, false, 40
}

// askInside asks git for everything a repository tracks when directory is one, for a walk about to go through all of
// it: the repository above answers for none of its files.
func askInside(directory string) {
	if files := repositoryAt(directory); files != nil {
		files.mutex.Lock()
		defer files.mutex.Unlock()
		files.listLocked([]string{"."})
	}
}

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
	files.listLocked(relatives)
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

// askListed asks git at once what the nearest repository above each of names, files and folders under root, tracks
// there, for a caller about to ask Tracked of each.
func askListed(root string, names []string) {
	for files, relatives := range byRepository(root, names) {
		files.mutex.Lock()
		files.listLocked(relatives)
		files.mutex.Unlock()
	}
}

// byRepository are names, by the nearest repository above each, as its paths; one with none above it is left out.
func byRepository(root string, names []string) map[*trackedFiles][]string {
	found := map[*trackedFiles][]string{}
	for _, name := range names {
		if files, relative := repositoryOf(root, name); files != nil {
			found[files] = append(found[files], relative)
		}
	}
	return found
}

// askDirty asks, in as few of git's runs as it can, for each of names, files and folders under root, what the nearest
// repository above it tracks there, and whether each file differs from that repository's index, before a key values
// them: a key valuing many files asks git of those files alone. A name no repository's index holds as a file has no
// difference to ask.
func askDirty(root string, names []string) {
	for files, relatives := range byRepository(root, names) {
		files.mutex.Lock()
		files.listLocked(relatives)
		held := slices.DeleteFunc(relatives, func(relative string) bool {
			object, isHeld := files.objects[relative]
			return !isHeld || !strings.HasPrefix(object.mode, "100")
		})
		if !files.all {
			files.askLocked(held)
		}
		files.mutex.Unlock()
	}
}
