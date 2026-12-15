package gate

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/submodules"
)

// modulesDirectory is the directory of a git directory that holds its submodules' repositories, each under its
// .gitmodules name, and a nested one under its parent's own modules directory, as git keeps them and Loom's runner
// lays them beside an integrate's merge (loom-node's job_wrapper/checkout, history_modules.go).
const modulesDirectory = "modules"

// LaySubmodules gives the checkout each submodule its commit pins, at its pin, from the first place that holds it, so
// a step builds the commit with the submodules it names:
//   - root's own, when that is a repository of its own whose `HEAD` is the pin, linked, as a house box's checkout
//     holds it;
//   - the files laid at root with no repository of their own, linked, when root's `HEAD` records them at the pin, as
//     Loom's integrate road lays the candidate's tree, its submodules as plain files, and as the work tree steward
//     makes of it does;
//   - the history's repository for it, <the change's git directory>/modules/<name>, when its objects hold the pin,
//     checked out in the checkout itself from those objects, which are only read: the road keeps there each pin the
//     candidate's tree names, so a change that moves a pin finds it. A submodule checked out so has its own submodules
//     laid the same way, each from root's place for it and from its repository's own modules directory, as cohere's
//     TypeScript is kept.
//
// Nothing is ever written through a link, and Remove takes each away by its name. A pin no place holds is NotNow,
// naming every place looked in, since a box that lays the commit's submodules can judge what the step runs; a
// submodule list or a history that can't be read is a refusal.
func (worktree *Worktree) LaySubmodules(change Change, root string) error {
	common, commonError := change.CommonDirectory()
	if commonError != nil {
		return steward.Refuse(fmt.Sprintf("the history %s, whose modules hold the submodules' pins, can't be read: %v",
			change.Repository, commonError))
	}
	head, headError := renames.CommandGit(worktree.Directory, toolchain.GitEnvironment())(nil, "rev-parse",
		"--verify", "HEAD^{commit}")
	if headError != nil {
		return steward.Refuse(fmt.Sprintf("the checkout %s names no commit: %v", worktree.Directory, headError))
	}
	rootGit := renames.CommandGit(root, toolchain.GitEnvironment())
	// root's files are laid at the commit its `HEAD` names, so a submodule's are at that commit's gitlink.
	return worktree.laySubmodulesOf(laidRepository{
		directory: worktree.Directory,
		pinnedBy:  strings.TrimSpace(string(head)),
		own:       root,
		laidAt: func(submodule string) (string, error) {
			pin, readError := rootGit(nil, "rev-parse", "--verify", "HEAD:"+submodule)
			return strings.TrimSpace(string(pin)), readError
		},
		modules: filepath.Join(common, modulesDirectory),
	})
}

// laidRepository is one repository of the checkout whose submodules LaySubmodules lays: the checkout's own, or a
// submodule it checked out from the history.
type laidRepository struct {
	// directory is where the repository is checked out, in the checkout.
	directory string
	// path is directory's slash-separated path from the checkout's top, "" for the top itself.
	path string
	// pinnedBy names the commit the repository is checked out at, as a refusal says it.
	pinnedBy string
	// own is root's place for the repository: a repository of its own, the files laid with none, or nothing.
	own string
	// laidAt reads the pin the files laid at own's submodule, by its slash-separated path in own, are at.
	laidAt func(submodule string) (string, error)
	// modules is the git directory that holds the repository's submodules' own repositories, each under its name.
	modules string
}

// laySubmodulesOf lays each submodule the repository pins, in path order, from the first place that holds its pin
// (LaySubmodules).
func (worktree *Worktree) laySubmodulesOf(laid laidRepository) error {
	gitlinks, gitlinksError := GitlinksAt(renames.CommandGit(laid.directory, toolchain.GitEnvironment()), "HEAD")
	if gitlinksError != nil {
		return steward.Refuse(fmt.Sprintf("the submodules %s pins can't be read: %v", laid.pinnedBy, gitlinksError))
	}
	if len(gitlinks) == 0 {
		return nil
	}
	names, namesError := submoduleNames(laid.directory)
	if namesError != nil {
		return steward.Refuse(fmt.Sprintf("the submodules %s declares can't be read: %v", laid.pinnedBy, namesError))
	}
	for _, submodule := range slices.Sorted(maps.Keys(gitlinks)) {
		pin := gitlinks[submodule]
		target := filepath.Join(laid.directory, filepath.FromSlash(submodule))
		place := filepath.Join(laid.own, filepath.FromSlash(submodule))
		laidPin, looked, linked := "", []string{}, false
		if _, statError := os.Lstat(filepath.Join(place, ".git")); statError == nil {
			// Without its own .git, git run in the directory would answer for the repository around it.
			at, headError := renames.CommandGit(place, toolchain.GitEnvironment())(nil, "rev-parse", "--verify",
				"HEAD^{commit}")
			switch {
			case headError != nil:
				looked = append(looked, place+" (a repository of its own whose HEAD can't be read: "+
					firstLine(headError)+")")
			case strings.TrimSpace(string(at)) == pin:
				linked = true
			default:
				looked = append(looked, place+" (a repository of its own at "+strings.TrimSpace(string(at))+")")
			}
		} else if entries, readError := os.ReadDir(place); readError == nil && len(entries) > 0 {
			at, laidError := laid.laidAt(submodule)
			switch {
			case laidError != nil:
				looked = append(looked, place+" (files laid with no repository, at a pin that can't be read: "+
					firstLine(laidError)+")")
			case at == pin:
				linked = true
			default:
				laidPin = at
				looked = append(looked, place+" (files laid with no repository, at "+at+")")
			}
		} else {
			looked = append(looked, place+" (nothing laid)")
		}
		if linked {
			if linkError := worktree.link(target, place); linkError != nil {
				return steward.Refuse(fmt.Sprintf("%s can't be linked to %s: %v", target, place, linkError))
			}
			continue
		}
		name := names[submodule]
		if name == "" {
			// A submodule .gitmodules doesn't declare is kept under its path, the name git gives one by default.
			name = submodule
		}
		store := filepath.Join(laid.modules, filepath.FromSlash(name))
		checkedOut, storeLooked := checkoutFromStore(store, pin, target)
		if !checkedOut {
			full := path.Join(laid.path, submodule)
			return steward.NotNow(fmt.Sprintf("%s pins %s at %s, and no place this box holds lays it there (looked "+
				"in %s), so a checkout of it has no %s to build with; a box that lays its submodules at their pins "+
				"can judge it", laid.pinnedBy, full, pin, strings.Join(append(looked, storeLooked), ", "), full))
		}
		checkout := renames.CommandGit(target, toolchain.GitEnvironment())
		nestedError := worktree.laySubmodulesOf(laidRepository{
			directory: target,
			path:      path.Join(laid.path, submodule),
			pinnedBy:  path.Join(laid.path, submodule) + " at " + pin,
			own:       place,
			// The files laid inside root's place are at the gitlinks of the pin those are at, read from the
			// submodule just checked out, when its objects hold that pin too.
			laidAt: func(nested string) (string, error) {
				if laidPin == "" {
					return "", errors.New("the files around it are at a pin that can't be read")
				}
				at, readError := checkout(nil, "rev-parse", "--verify", laidPin+":"+nested)
				return strings.TrimSpace(string(at)), readError
			},
			modules: filepath.Join(store, modulesDirectory),
		})
		if nestedError != nil {
			return nestedError
		}
	}
	return nil
}

// checkoutFromStore makes target, a submodule's place in the checkout, a repository of its own checked out at pin,
// detached, whose objects are borrowed from the git directory store's (borrowObjects), and says whether it did. When
// it didn't, target is left as git leaves a submodule it didn't lay, an empty directory, and the answer says how store
// was looked in, for a refusal to name: absent, lacking the pin, or holding it and failing to check it out.
func checkoutFromStore(store string, pin string, target string) (bool, string) {
	if _, statError := os.Stat(store); statError != nil {
		return false, store + " (absent)"
	}
	failed := func(looked string) (bool, string) {
		// Ignored: target is the checkout's own place for the submodule, which the checkout's removal takes with it,
		// and the step ends on the refusal that names how store was looked in.
		os.RemoveAll(target)
		os.Mkdir(target, 0o755)
		return false, store + " (" + looked + ")"
	}
	if removeError := os.Remove(target); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
		return failed("couldn't be laid: " + removeError.Error())
	}
	if makeError := os.Mkdir(target, 0o755); makeError != nil {
		return failed("couldn't be laid: " + makeError.Error())
	}
	if borrowError := borrowObjects(store, target); borrowError != nil {
		return failed("couldn't be read: " + firstLine(borrowError))
	}
	git := renames.CommandGit(target, toolchain.GitEnvironment())
	if _, holdsError := git(nil, "cat-file", "-e", pin+"^{commit}"); holdsError != nil {
		return failed("lacks it")
	}
	if _, checkoutError := git(nil, "checkout", "--quiet", "--detach", pin); checkoutError != nil {
		return failed("holds it, but didn't check it out: " + firstLine(checkoutError))
	}
	return true, ""
}

// submoduleNames is each submodule the .gitmodules checked out at directory declares, its path to its name, empty
// when there is none.
func submoduleNames(directory string) (map[string]string, error) {
	content, readError := os.ReadFile(filepath.Join(directory, submodules.FileName))
	if errors.Is(readError, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if readError != nil {
		return nil, readError
	}
	declared, parseError := submodules.Parse(content)
	if parseError != nil {
		return nil, parseError
	}
	names := map[string]string{}
	for _, submodule := range declared {
		names[submodule.Path] = submodule.Name
	}
	return names, nil
}

// firstLine is an error's first line, trimmed, as a place looked in says why.
func firstLine(failure error) string {
	first, _, _ := strings.Cut(strings.TrimSpace(failure.Error()), "\n")
	return strings.TrimSpace(first)
}
