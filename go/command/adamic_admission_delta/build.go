package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/internal/submodules"
)

// The adapter calls the revision's own compile function, stopping after lowering.
// Keeping it in go/command/adamic preserves that revision's loading and diagnostics.
const loweringAdapter = `package main
import "os"
func init() {
 if len(os.Args) == 3 && os.Args[1] == "admission-lower" {
  _, code := compile(os.Args[2])
  os.Exit(code)
 }
}
`

func compilerInputs(sha string) build_cache.Inputs {
	adapter := sha256.Sum256([]byte(loweringAdapter))
	return build_cache.Inputs{
		Name: "admission-compiler",
		Flags: []string{
			sha,
			fmt.Sprintf("adapter=%x", adapter),
			"-trimpath",
			"-buildvcs=false",
			"GOFLAGS=" + compilerGoFlags(),
			"CGO_ENABLED=" + os.Getenv("CGO_ENABLED"),
			"GOEXPERIMENT=" + os.Getenv("GOEXPERIMENT"),
		},
		Toolchain: []string{runtime.Version(), runtime.GOOS, runtime.GOARCH},
	}
}

// These options are explicit build arguments; their environment copies and the toolchain's
// selection policy do not change the bytes. The selected Go release is already keyed.
func compilerGoFlags() string {
	var flags []string
	for _, flag := range strings.Fields(os.Getenv("GOFLAGS")) {
		if flag == "-trimpath" || strings.HasPrefix(flag, "-buildvcs=") {
			continue
		}
		flags = append(flags, flag)
	}
	return strings.Join(flags, " ")
}

func cachedCompiler(root, scratch, sha, name string) (string, error) {
	directory, getError := build_cache.Get(compilerInputs(sha), func(product string) error {
		return buildCompiler(root, scratch, sha, name, product)
	})
	if getError != nil {
		return "", getError
	}
	return filepath.Join(directory, "adamic"), nil
}

func buildCompiler(root, scratch, sha, name, product string) error {
	tree, cleanup, layRevisionError := layRevision(root, scratch, sha, name)
	if layRevisionError != nil {
		return layRevisionError
	}
	defer cleanup()
	if writeError := os.WriteFile(
		filepath.Join(tree, filepath.FromSlash(revisionPath(tree, "go/command/adamic")), "admission_adapter.go"),
		[]byte(loweringAdapter),
		0o600,
	); writeError != nil {
		return writeError
	}
	built := execute(
		tree,
		5*time.Minute,
		"go",
		"build",
		"-trimpath",
		"-buildvcs=false",
		"-o",
		filepath.Join(product, "adamic"),
		"./"+revisionPath(tree, "go/command/adamic"),
	)
	if built.Exit != 0 || built.Error != "" {
		return fmt.Errorf("build %s: %s %s", sha, built.Error, built.Stderr)
	}
	return nil
}

// jsonTypesInputs keys sha's go/tests/oracle/node/json_types.go built, as compilerInputs keys its compiler.
func jsonTypesInputs(sha string) build_cache.Inputs {
	return build_cache.Inputs{
		Name: "admission-json-types",
		Flags: []string{
			sha,
			"-trimpath",
			"-buildvcs=false",
			"GOFLAGS=" + compilerGoFlags(),
			"CGO_ENABLED=" + os.Getenv("CGO_ENABLED"),
			"GOEXPERIMENT=" + os.Getenv("GOEXPERIMENT"),
		},
		Toolchain: []string{runtime.Version(), runtime.GOOS, runtime.GOARCH},
	}
}

// cachedJsonTypes is sha's go/tests/oracle/node/json_types.go built in a revision laid as the compiler's is, its pinned
// cohere beside it, so go.work's modules are all there: the tool the oracle's own tests build ahead (go/tests/oracle's
// jsonTypes) and hand node.mjs as ADAMIC_JSON_TYPES.
func cachedJsonTypes(root, scratch, sha string) (string, error) {
	directory, getError := build_cache.Get(jsonTypesInputs(sha), func(product string) error {
		tree, cleanup, layRevisionError := layRevision(root, scratch, sha, "json-types-build")
		if layRevisionError != nil {
			return layRevisionError
		}
		defer cleanup()
		built := execute(
			tree,
			5*time.Minute,
			"go",
			"build",
			"-trimpath",
			"-buildvcs=false",
			"-o",
			filepath.Join(product, "json-types"),
			"./"+revisionPath(tree, "go/tests/oracle/node/json_types.go"),
		)
		if built.Exit != 0 || built.Error != "" {
			return fmt.Errorf("build %s's JSON types tool: %s %s", sha, built.Error, built.Stderr)
		}
		return nil
	})
	if getError != nil {
		return "", getError
	}
	return filepath.Join(directory, "json-types"), nil
}

// historyModules is --modules made whole, "" when none is named: the directory a history keeps its submodules'
// repositories in, <its git directory>/modules, each under its .gitmodules name and a nested one under its parent's
// own modules/, as Loom's runner lays them beside an integrate's merge (loom-node's job_wrapper/checkout,
// history_modules.go). run sets it once, before any revision is laid.
var historyModules string

// layRevision checks sha out as name in scratch, with its pinned cohere and that cohere's TypeScript, and hands back
// the tree and what removes it, each pin looked for in the history's repositories --modules names and the box's
// mirrors among the places layRevisionFrom reads.
func layRevision(root, scratch, sha, name string) (string, func(), error) {
	return layRevisionFrom(root, scratch, sha, name, historyModules, submoduleMirrors())
}

// layRevisionFrom is layRevision with the history's modules directory ("" for none) and the mirrors' directories given,
// so a test needs no flag and no environment. Each submodule comes from the first place that holds its pin
// (checkoutPinnedFrom): the invoking repository's own submodule checkout, which reuses its objects without cloning the
// checker's history; the files a runner laid there with no repository of their own, when they are at the pin; the
// history's repository for it, <modules>/<name>, where Loom's integrate road keeps each pin the candidate's tree names,
// so a change that moves a pin finds it there; or the box's mirrors, which is where a Loom door job's are (#t7b148j,
// J-b54e1fs). Its path is the one the revision's own .gitmodules gives it, so a revision from before cohere moved
// under libraries/ lays it where that revision kept it.
func layRevisionFrom(root, scratch, sha, name, modules string, mirrors []string) (string, func(), error) {
	tree := filepath.Join(scratch, name)
	if _, gitError := git(root, "worktree", "add", "--detach", tree, sha); gitError != nil {
		return "", nil, gitError
	}
	var undo []func()
	cleanup := func() {
		for index := len(undo) - 1; index >= 0; index-- {
			undo[index]()
		}
		// Ignored: cleanup has no caller to hand a failure to, and a worktree still registered once the run's scratch
		// directory holding it is removed is one git prunes; each run lays into a fresh scratch directory, so none
		// collides.
		git(root, "worktree", "remove", "--force", tree)
	}
	coherePath, gitError := submodules.Path(tree, "cohere")
	var cohereSha string
	if gitError == nil {
		cohereSha, gitError = git(root, "rev-parse", sha+":"+coherePath)
	}
	if gitError == nil {
		cohereRoot := filepath.Join(root, "libraries", "cohere")
		cohereTree := filepath.Join(tree, filepath.FromSlash(coherePath))
		// The checkout's files are laid at the commit its `HEAD` names, so its cohere's are at that commit's gitlink.
		cohereLaid := laidPin(cohereRoot, func() (string, error) {
			return git(root, "rev-parse", "HEAD:libraries/cohere")
		})
		cohereModules := ""
		if modules != "" {
			cohereModules = filepath.Join(modules, "cohere")
		}
		cohere, checkoutPinnedError := checkoutPinnedFrom("cohere", cohereSha, cohereTree, pinPlaces{
			own:     cohereRoot,
			laid:    cohereLaid,
			modules: cohereModules,
			mirrors: mirrors,
		})
		if checkoutPinnedError != nil {
			cleanup()
			return "", nil, checkoutPinnedError
		}
		undo = append(undo, cohere.undo)
		// A cohere linked to the files laid at its pin holds its TypeScript laid at that pin's own gitlink, and
		// nothing is laid through the link into the checkout.
		if cohere.linked {
			return tree, cleanup, nil
		}
		// The TypeScript submodule's path is the one the revision's cohere declares, so a revision from before cohere
		// moved it (TypeScript) and ones after (libraries/typescript, then libraries/typescript_go) each lay their own.
		typeScriptPath, pathError := submodules.Path(tree, "TypeScript")
		if pathError != nil {
			cleanup()
			return "", nil, pathError
		}
		typeScriptInCohere := strings.TrimPrefix(typeScriptPath, coherePath+"/")
		typescriptSha, gitError := git(cohereTree, "rev-parse", "HEAD:"+typeScriptInCohere)
		if gitError != nil {
			cleanup()
			return "", nil, gitError
		}
		typeScriptRoot := filepath.Join(cohereRoot, filepath.FromSlash(typeScriptInCohere))
		// The TypeScript laid inside the checkout's cohere is at the gitlink of the pin that cohere is laid at, read
		// from the cohere just checked out, when its objects hold that pin too.
		typeScriptLaid := ""
		if cohereLaid != "" {
			typeScriptLaid = laidPin(typeScriptRoot, func() (string, error) {
				return git(cohereTree, "rev-parse", cohereLaid+":"+typeScriptInCohere)
			})
		}
		typeScriptModules := ""
		if cohereModules != "" {
			typeScriptModules = filepath.Join(cohereModules, "modules", "TypeScript")
		}
		typeScript, checkoutPinnedError := checkoutPinnedFrom(
			"TypeScript",
			typescriptSha,
			filepath.Join(tree, filepath.FromSlash(typeScriptPath)),
			pinPlaces{own: typeScriptRoot, laid: typeScriptLaid, modules: typeScriptModules, mirrors: mirrors},
		)
		if checkoutPinnedError != nil {
			cleanup()
			return "", nil, checkoutPinnedError
		}
		undo = append(undo, typeScript.undo)
	}
	return tree, cleanup, nil
}

// submoduleMirrors are the directories that hold the box's mirrors, each as <name>.git: ADAMIC_ADMISSION_MIRRORS's
// colon-separated list when it's set, else the two the lay kit lays from (contract/proof/lay.sh): the mirrors loom's
// proof kits clone from, and Loom's feed, where a job's commit is pushed.
func submoduleMirrors() []string {
	if listed, set := os.LookupEnv("ADAMIC_ADMISSION_MIRRORS"); set {
		return filepath.SplitList(listed)
	}
	home, homeDirectoryError := os.UserHomeDir()
	if homeDirectoryError != nil {
		return nil
	}
	return []string{filepath.Join(home, "scratch", "system_loom", "modules"), filepath.Join(home, "loom-mirrors")}
}

// pinPlaces are where checkoutPinnedFrom looks for a submodule's pin.
type pinPlaces struct {
	// own is the invoking checkout's directory for the submodule: a repository of its own on a house box, or the files
	// a runner laid with no repository, as Loom's are.
	own string
	// laid is the pin own's laid files are at (laidPin), "" when own holds no laid files or their pin can't be read.
	laid string
	// modules is the history's git directory for the submodule, "" when no history was named.
	modules string
	// mirrors are the directories that hold the box's mirrors, each as <name>.git (submoduleMirrors).
	mirrors []string
}

// pinned is a submodule laid at its pin: what removes it, and whether it is a link to the checkout's own laid files,
// which hold its own submodules already.
type pinned struct {
	undo   func()
	linked bool
}

// laidPin is the pin the files laid at own are at, as read says it, or "" when own holds no laid files: it is a
// repository of its own, which checkoutPinnedFrom reads as one, or an empty directory, as a submodule never laid is, or
// nothing; or read can't say.
func laidPin(own string, read func() (string, error)) string {
	if _, statError := os.Lstat(filepath.Join(own, ".git")); statError == nil {
		return ""
	}
	if entries, readError := os.ReadDir(own); readError != nil || len(entries) == 0 {
		return ""
	}
	pin, readPinError := read()
	if readPinError != nil {
		return ""
	}
	return pin
}

// checkoutPinnedFrom lays name at sha as target, from the first of places that holds it:
//   - own, when that's a repository of its own holding sha, as a worktree of it;
//   - own's laid files, when they are at sha, target made a link to them, as the steps that build a worktree link the
//     checkout's submodules (gate.SubmoduleLinks), and nothing is ever written through it;
//   - the history's repository for it, modules, when its objects hold sha (checkoutFromObjects);
//   - the first of the mirrors' <name>.git that holds it and checks it out, a clone that shares the mirror's objects,
//     so the mirror itself is only read.
//
// It hands back what undoes it. A pin no place lays is the box's gap, never the change's, so the run is void, and the
// pin is named with every place looked in, never left to git's "invalid reference".
func checkoutPinnedFrom(name, sha, target string, places pinPlaces) (pinned, error) {
	var looked []string
	if _, statError := os.Stat(filepath.Join(places.own, ".git")); statError == nil {
		if _, gitError := git(places.own, "cat-file", "-e", sha+"^{commit}"); gitError == nil {
			if _, gitError := git(places.own, "worktree", "add", "--detach", target, sha); gitError != nil {
				return pinned{}, gitError
			}
			return pinned{undo: func() {
				// Ignored: an undo has no caller to hand a failure to, and a worktree still registered once the run's
				// scratch directory holding target is removed is one git prunes; each run lays into a fresh scratch
				// directory, so none collides.
				git(places.own, "worktree", "remove", "--force", target)
			}}, nil
		}
		looked = append(looked, places.own+" (lacks it)")
	} else if places.laid == sha {
		// The worktree holds the submodule as the empty directory git leaves for a gitlink.
		if removeError := os.Remove(target); removeError != nil && !errors.Is(removeError, fs.ErrNotExist) {
			return pinned{}, removeError
		}
		if linkError := os.Symlink(places.own, target); linkError != nil {
			return pinned{}, linkError
		}
		return pinned{linked: true, undo: func() {
			// Ignored: an undo has no caller to hand a failure to, and a link left in the run's scratch directory is
			// removed with it. The link alone is removed, by its name, so nothing is removed through it.
			os.Remove(target)
		}}, nil
	} else if places.laid != "" {
		looked = append(looked, places.own+" (not a repository of its own, its files laid at "+places.laid+")")
	} else {
		looked = append(looked, places.own+" (not a repository of its own)")
	}
	if places.modules != "" {
		if _, statError := os.Stat(places.modules); statError != nil {
			looked = append(looked, places.modules+" (absent)")
		} else {
			holds, checkoutError := checkoutFromObjects(places.modules, sha, target)
			switch {
			case holds && checkoutError == nil:
				return pinned{undo: func() {
					// Ignored: an undo has no caller to hand a failure to, and target sits in the run's scratch
					// directory, which the run removes as it ends and no later run reads.
					os.RemoveAll(target)
				}}, nil
			case holds:
				looked = append(looked, places.modules+" (holds it, but didn't check it out: "+
					strings.TrimSpace(strings.SplitN(checkoutError.Error(), "\n", 2)[0])+")")
			case checkoutError != nil:
				looked = append(looked, places.modules+" (couldn't be read: "+
					strings.TrimSpace(strings.SplitN(checkoutError.Error(), "\n", 2)[0])+")")
			default:
				looked = append(looked, places.modules+" (lacks it)")
			}
		}
	}
	for _, directory := range places.mirrors {
		mirror := filepath.Join(directory, name+".git")
		if _, statError := os.Stat(mirror); statError != nil {
			looked = append(looked, mirror+" (absent)")
			continue
		}
		if _, gitError := git(mirror, "cat-file", "-e", sha+"^{commit}"); gitError != nil {
			looked = append(looked, mirror+" (lacks it)")
			continue
		}
		if removeError := os.RemoveAll(target); removeError != nil {
			return pinned{}, removeError
		}
		// A mirror can hold the pin's commit and still not check it out: Home's shallow
		// ~/scratch/system_loom/modules/TypeScript.git clones empty (J-dmtb95y, "reference is not a tree"),
		// where ~/loom-mirrors/TypeScript.git holds it whole (J-v0705h4). So a mirror that fails is one
		// more place looked, with why, and the next is tried.
		_, gitError := git(filepath.Dir(target), "clone", "--quiet", "--shared", "--no-checkout", mirror, target)
		if gitError == nil {
			_, gitError = git(target, "checkout", "--quiet", "--detach", sha)
		}
		if gitError != nil {
			// Ignored: the next mirror's clone removes target again first and stops on that failure, and with no
			// mirror left the search ends on the error below, so a partial clone left here is never read.
			os.RemoveAll(target)
			looked = append(looked, mirror+
				" (holds it, but didn't check it out: "+
				strings.TrimSpace(strings.SplitN(gitError.Error(), "\n", 2)[0])+
				")")
			continue
		}
		return pinned{undo: func() {
			// Ignored: an undo has no caller to hand a failure to, and target sits in the run's scratch directory,
			// which the run removes as it ends and no later run reads.
			os.RemoveAll(target)
		}}, nil
	}
	return pinned{}, fmt.Errorf(
		"%w: %s at %s is in no repository this box holds (looked in %s), the box's gap and never the change's; lay "+
			"it from a mirror, or set ADAMIC_ADMISSION_MIRRORS",
		errorVoid,
		name,
		sha,
		strings.Join(looked, ", "),
	)
}

// checkoutFromObjects makes target a repository of its own checked out at sha, detached, whose objects are borrowed
// from the git directory store's through git's alternates, with store's shallow list, as gate.AddWorktree makes a
// step's worktree of the history: store is only read, and git reads an alternate whoever owns it, so the history
// Loom's runner lays root's needs no safe.directory. A store whose objects, or their own alternates, lack sha's commit
// answers false and no error; one that holds it and still doesn't check it out answers true and why, and a target that
// can't be made false and why. target is removed again on any of them.
func checkoutFromObjects(store, sha, target string) (bool, error) {
	if removeError := os.RemoveAll(target); removeError != nil {
		return false, removeError
	}
	failed := func(holds bool, failure error) (bool, error) {
		// Ignored: target sits in the run's scratch directory, which the run removes as it ends, and the next place
		// looked in removes it again before it writes there.
		os.RemoveAll(target)
		return holds, failure
	}
	if makeError := os.Mkdir(target, 0o755); makeError != nil {
		return failed(false, makeError)
	}
	if _, initError := git(target, "init", "--quiet", "--template="); initError != nil {
		return failed(false, initError)
	}
	objectsInfoDirectory := filepath.Join(target, ".git", "objects", "info")
	if writeError := errors.Join(
		os.MkdirAll(objectsInfoDirectory, 0o755),
		os.WriteFile(
			filepath.Join(objectsInfoDirectory, "alternates"),
			[]byte(filepath.Join(store, "objects")+"\n"),
			0o644,
		),
	); writeError != nil {
		return failed(false, writeError)
	}
	switch shallow, readError := os.ReadFile(filepath.Join(store, "shallow")); {
	case readError == nil:
		if writeError := os.WriteFile(filepath.Join(target, ".git", "shallow"), shallow, 0o644); writeError != nil {
			return failed(false, writeError)
		}
	case !errors.Is(readError, fs.ErrNotExist):
		return failed(false, readError)
	}
	if _, gitError := git(target, "cat-file", "-e", sha+"^{commit}"); gitError != nil {
		return failed(false, nil)
	}
	if _, gitError := git(target, "checkout", "--quiet", "--detach", sha); gitError != nil {
		return failed(true, gitError)
	}
	return true, nil
}
