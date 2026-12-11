package main

import (
	"crypto/sha256"
	"fmt"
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

// layRevision checks sha out as name in scratch, with its pinned cohere and that cohere's TypeScript, and hands back
// the tree and what removes it.
func layRevision(root, scratch, sha, name string) (string, func(), error) {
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
	// The revision's pinned cohere and its TypeScript, each from the first repository that holds the pin: the
	// invoking repository's own submodule checkout, which reuses its objects without cloning the checker's history,
	// or else the box's mirrors, which is where a Loom door job's are, since its lay kit lays the submodules as plain
	// files with no repository of their own (#t7b148j, J-b54e1fs). Its path is the one the revision's own .gitmodules
	// gives it, so a revision from before cohere moved under libraries/ lays it where that revision kept it.
	coherePath, gitError := submodules.Path(tree, "cohere")
	var cohereSha string
	if gitError == nil {
		cohereSha, gitError = git(root, "rev-parse", sha+":"+coherePath)
	}
	if gitError == nil {
		cohereRoot := filepath.Join(root, "libraries", "cohere")
		cohereTree := filepath.Join(tree, filepath.FromSlash(coherePath))
		undoCohere, checkoutPinnedError := checkoutPinned("cohere", cohereSha, cohereRoot, cohereTree)
		if checkoutPinnedError != nil {
			cleanup()
			return "", nil, checkoutPinnedError
		}
		undo = append(undo, undoCohere)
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
		undoTypeScript, checkoutPinnedError := checkoutPinned(
			"TypeScript",
			typescriptSha,
			filepath.Join(cohereRoot, filepath.FromSlash(typeScriptInCohere)),
			filepath.Join(tree, filepath.FromSlash(typeScriptPath)),
		)
		if checkoutPinnedError != nil {
			cleanup()
			return "", nil, checkoutPinnedError
		}
		undo = append(undo, undoTypeScript)
	}
	return tree, cleanup, nil
}

// submoduleMirrors are the directories that hold the box's mirrors, each as <name>.git: ADAMIC_ADMISSION_MIRRORS's
// colon-separated list when it's set, else the two the lay kit lays from (contract/proof/lay.sh): the mirrors loom's
// proof kits clone from, and Zach's feed, where a job's commit is pushed.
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

// checkoutPinned checks name out at sha into target, from own when that's a repository of its own holding sha (a
// worktree of it, as before), else from the first of submoduleMirrors' <name>.git that holds it and checks it out (a
// clone that shares the mirror's objects, so the mirror itself is only read). It hands back what undoes it. A pin no
// repository checks out is named with every place looked in, never left to git's "invalid reference".
func checkoutPinned(name, sha, own, target string) (func(), error) {
	return checkoutPinnedFrom(name, sha, own, target, submoduleMirrors())
}

// checkoutPinnedFrom is checkoutPinned with the mirrors' directories given, so a test needs no environment.
func checkoutPinnedFrom(name, sha, own, target string, mirrors []string) (func(), error) {
	var looked []string
	if _, statError := os.Stat(filepath.Join(own, ".git")); statError == nil {
		if _, gitError := git(own, "cat-file", "-e", sha+"^{commit}"); gitError == nil {
			if _, gitError := git(own, "worktree", "add", "--detach", target, sha); gitError != nil {
				return nil, gitError
			}
			return func() {
				// Ignored: an undo has no caller to hand a failure to, and a worktree still registered once the run's
				// scratch directory holding target is removed is one git prunes; each run lays into a fresh scratch
				// directory, so none collides.
				git(own, "worktree", "remove", "--force", target)
			}, nil
		}
		looked = append(looked, own+" (lacks it)")
	} else {
		looked = append(looked, own+" (not a repository of its own)")
	}
	for _, directory := range mirrors {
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
			return nil, removeError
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
		return func() {
			// Ignored: an undo has no caller to hand a failure to, and target sits in the run's scratch directory,
			// which the run removes as it ends and no later run reads.
			os.RemoveAll(target)
		}, nil
	}
	return nil, fmt.Errorf(
		"admission delta: %s at %s is in no repository this box holds (looked in %s); lay it from a mirror, or set ADAMIC_ADMISSION_MIRRORS",
		name,
		sha,
		strings.Join(looked, ", "),
	)
}
