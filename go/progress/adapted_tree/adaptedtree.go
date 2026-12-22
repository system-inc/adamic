// Package adapted_tree is the lane's adapted tree product (go/progress/lane): the pinned TypeScript checkout
// with stage3's adaptations applied, and built. Its build reads none of lane's code, so it lives here, beside the
// adaptations, a LeanProductOf build of what it's handed (build), keyed by its own window, its declared Inputs and the
// recipe of the binary that settles it, this package's own (TestProduct_Stage3AdaptedTree), never lane's: settled from
// lane's test binary, every edit to a lane file rebuilt it, 220 s on every lane change's tree. The checkout is found
// from wherever a caller's tests run (repositoryRoot), and the build takes it from what it's handed (repositoryOf), so
// neither depends on how deep the caller's directory sits.
package adapted_tree

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// modulePath is the module adamic's go.mod declares, by which repositoryRoot knows the checkout's root.
const modulePath = "github.com/system-inc/adamic"

// pinFlag begins the flag naming the pinned commit, which keys the product and which the build checks out (pinOf).
const pinFlag = "typescript "

// Product is the directory holding the adapted tree, at tree/ inside it.
//
// The adapted tree is the pinned TypeScript checkout with stage3's adaptations applied: 92,000 files, 970 MB, and
// about 158 s of every phase:stage3 run, which built it from nothing each time (#4gp2ytz). It moves only when the pin
// or an adaptation does, so it is a product of its own, built ahead and fetched. Its build never reads the gate input's
// files: build_cache.PinnedGit asks the input's git for the pinned commit's objects as a pack, as key-time work, and
// the key names the commit in a flag, so the key moves with the pin and the read set holds the commit, the adaptation
// scripts, adamic/language/api's packages and the tools, never 81,500 walked files. The pack is indexed into a
// repository of the product's own, which checks the pin out detached, so the tree's `HEAD` is the pinned commit itself,
// as go/progress/lane/check.py's API check reads it, and adamic/language/apply.py --adapt-checkout adapts it in place.
//
// The tree is then built: hereby local and hereby tests make TypeScript's own adapted compiler and its test harness
// into built/ (60 MB, about 27 s on Golem), with adamic/language/typescript's install, the pinned lockfile's
// devDependencies, linked in as node_modules. Neither is Go or reads adamic's compiler, so both move only when the tree
// does, and one product holds both (#4gp2ytz, Tests' ruling). hereby runs from the install's real path, so node
// resolves every module there and the trace values them as the install; the link goes before the product settles.
//
// build is handed, by machine path, what it reads outside the tree's files: the TypeScript source checkout
// (ADAMIC_TYPESCRIPT_SOURCE, read only through build_cache.PinnedGit), adamic/language/typescript's install (hereby
// runs from it, linked into the tree, then removed) and adamic/language/api's install (apply.py's pinned_packages reads
// its .package-lock.json and every byte, against node_modules.sha256).
func Product(test testing.TB) string {
	test.Helper()
	repository := repositoryRoot(test)
	source := os.Getenv("ADAMIC_TYPESCRIPT_SOURCE")
	if source == "" {
		test.Fatal(
			"ADAMIC_TYPESCRIPT_SOURCE names no checkout of the pinned TypeScript, the gate input the adapted tree is made from",
		)
	}
	pin := typescriptPin(test, repository)
	inputs := build_cache.Inputs{
		Name: "stage3-adapted-tree",
		Files: []string{
			"adamic/language/source.json",
			"adamic/language/apply.py",
			"adamic/language/caches.py",
			"adamic/language/adapt",
			"adamic/language/api/package.json",
			"adamic/language/api/package-lock.json",
			"adamic/language/api/node_modules.sha256",
			"adamic/language/typescript/package.json",
			"adamic/language/typescript/package-lock.json",
		},
		Flags: []string{pinFlag + pin},
		Toolchain: []string{
			build_cache.Tool("git", "--version"),
			build_cache.Tool("node", "--version"),
			build_cache.Tool("python3", "--version"),
		},
	}
	paths := []string{
		source,
		filepath.Join(repository, "adamic/language/typescript/node_modules"),
		filepath.Join(repository, "adamic/language/api/node_modules"),
	}
	return build_cache.LeanProductOf(test, build_cache.Handed{Inputs: inputs, Paths: paths}, build)
}

// build makes the adapted tree in directory from what it's handed: the TypeScript source checkout,
// adamic/language/typescript's install and adamic/language/api's install, in that order (Product). It's a top-level
// function of what it's handed alone (build_cache.LeanProductOf): no test, no package state
// (TestTheAdaptedTreeBuildReachesOnlyItsDeclaredFile). It checks out the commit handed.Inputs' flag names, so the tree
// is always the one its key names, and finds the repository from adamic/language/api's install, the third path it's
// handed (repositoryOf), where apply.py and the adaptations are read as files of the tree.
func build(handed build_cache.Handed, directory string) error {
	if len(handed.Paths) != 3 {
		return fmt.Errorf(
			"adapted_tree: handed %q, want the TypeScript source, adamic/language/typescript's install and adamic/language/api's",
			handed.Paths,
		)
	}
	source, install := handed.Paths[0], handed.Paths[1]
	repository, repositoryOfError := repositoryOf(handed.Paths[2])
	if repositoryOfError != nil {
		return repositoryOfError
	}
	pin, pinOfError := pinOf(handed.Inputs)
	if pinOfError != nil {
		return pinOfError
	}
	objects, pinnedGitError := build_cache.PinnedGit(
		source,
		handed.Inputs,
		pin,
		nil,
		"rev-list",
		"--objects",
		"--no-object-names",
		pin,
	)
	if pinnedGitError != nil {
		return pinnedGitError
	}
	// One thread, so the pack's bytes are a function of its objects: pack-objects' threaded delta search lays the same
	// objects out differently from build to build, which an audit rebuild reads as Nondeterministic (Node's ruling on
	// #qwfw9pv). Its objects are the pin's alone, since the source is the gate input's depth-one checkout.
	pack, pinnedGitError := build_cache.PinnedGit(
		source,
		handed.Inputs,
		pin,
		objects,
		"-c",
		"pack.threads=1",
		"pack-objects",
		"--stdout",
	)
	if pinnedGitError != nil {
		return pinnedGitError
	}
	tree := filepath.Join(directory, "tree")
	// No template directory, so nothing of git's install enters the product, and no reflogs, which hold the time.
	git := func(stdin []byte, arguments ...string) error {
		command := toolchain.GitCommandIn(tree, append([]string{"-c", "core.logAllRefUpdates=false"}, arguments...)...)
		command.Stdin = bytes.NewReader(stdin)
		return described(command)
	}
	// The build's home is an empty directory of its own, removed before the product settles (isolated says why).
	home := filepath.Join(directory, "home")
	for _, made := range []string{tree, home} {
		if createDirectoryError := os.MkdirAll(made, 0o755); createDirectoryError != nil {
			return createDirectoryError
		}
	}
	if gitError := git(nil, "init", "--quiet", "--template=", "."); gitError != nil {
		return gitError
	}
	if gitError := git(pack, "index-pack", "--stdin"); gitError != nil {
		return gitError
	}
	// The pack holds the commit and no parent, as a depth-one clone does.
	if writeError := os.WriteFile(filepath.Join(tree, ".git/shallow"), []byte(pin+"\n"), 0o644); writeError != nil {
		return writeError
	}
	if gitError := git(nil, "checkout", "--quiet", "--detach", pin); gitError != nil {
		return gitError
	}
	// -E and -S keep python off the box's `PYTHON*` settings and site directories, whose listing would enter the read
	// set; not -I, which would also drop the script's directory, where apply.py finds caches.py.
	adapt := isolated(
		home,
		toolchain.CommandIn(
			repository,
			"python3",
			"-E",
			"-S",
			"-B",
			"adamic/language/apply.py",
			"--adapt-checkout",
			tree,
		),
	)
	// apply.py runs git itself (add, write-tree, update-ref), which would read the home's ~/.gitconfig: Workshop
	// has one and Golem none, so tree 276cc52a refused the product. GitEnvironment's GIT_ settings keep every git
	// configuration but the repository's out of reach, as toolchain's own git runs.
	for _, setting := range toolchain.GitEnvironment() {
		if strings.HasPrefix(setting, "GIT_") {
			adapt.Env = append(adapt.Env, setting)
		}
	}
	if describedError := described(adapt); describedError != nil {
		return describedError
	}
	// The index records each file's inode and times, which differ on every build; nothing reads it after adaptation.
	if removeError := os.Remove(filepath.Join(tree, ".git/index")); removeError != nil {
		return removeError
	}
	if _, statError := os.Stat(install); statError != nil {
		return fmt.Errorf(
			"adamic/language/typescript's install, the adapted tree's devDependencies, isn't in the checkout: %w",
			statError,
		)
	}
	link := filepath.Join(tree, "node_modules")
	if symlinkError := os.Symlink(install, link); symlinkError != nil {
		return symlinkError
	}
	for _, task := range []string{"local", "tests"} {
		if describedError := described(
			isolated(home, toolchain.CommandIn(tree, "node", filepath.Join(install, "hereby/bin/hereby.js"), task)),
		); describedError != nil {
			return describedError
		}
	}
	if removeError := os.Remove(link); removeError != nil {
		return removeError
	}
	// The typecheck's tsconfig.tsbuildinfo files record each library's path relative to the build, up through the
	// checkout to the install's real path, so two checkouts would build two products under one key (Golem, Oct 16:
	// 13 files). They serve only an incremental rebuild, and nothing runs from them.
	walkError := filepath.WalkDir(filepath.Join(
		tree,
		"built",
	), func(path string, entry os.DirEntry, pathError error) error {
		if pathError != nil || entry.IsDir() || filepath.Ext(path) != ".tsbuildinfo" {
			return pathError
		}
		return os.Remove(path)
	})
	if walkError != nil {
		return walkError
	}
	if keepEmptyDirectoriesError := keepEmptyDirectories(
		filepath.Join(tree, ".git"),
	); keepEmptyDirectoriesError != nil {
		return keepEmptyDirectoriesError
	}
	return os.RemoveAll(home)
}

// keepEmptyDirectories writes an empty .keep into each directory under root that holds nothing (#rhj78rk, Node's
// ruling). The house's lay keeps no empty directory, and git finds a repository only with refs/ beside objects/ and
// `HEAD`: a laid copy of this tree's .git, whose refs/heads and refs/tags are empty since the pin is checked out
// detached, would read "not a git repository" to go/progress/lane/check.py's API check. git's loose-ref walk
// skips every name beginning with a dot, as no ref name may begin with one, so a .keep is read as no ref and the tree
// reads as before.
func keepEmptyDirectories(root string) error {
	empty := []string{}
	walkError := filepath.WalkDir(root, func(path string, entry os.DirEntry, pathError error) error {
		if pathError != nil || !entry.IsDir() {
			return pathError
		}
		entries, readDirectoryError := os.ReadDir(path)
		if readDirectoryError == nil && len(entries) == 0 {
			empty = append(empty, path)
		}
		return readDirectoryError
	})
	if walkError != nil {
		return walkError
	}
	for _, directory := range empty {
		if writeError := os.WriteFile(filepath.Join(directory, ".keep"), nil, 0o644); writeError != nil {
			return writeError
		}
	}
	return nil
}

// repositoryRoot is the checkout the product is made from: the nearest directory at or above the working directory
// whose go.mod declares adamic's module, the rule build_cache finds the root it keys from by. The lane's tests and this
// package's run from different depths, and both find the same checkout.
func repositoryRoot(test testing.TB) string {
	test.Helper()
	directory, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		test.Fatal(workingDirectoryError)
	}
	for {
		// Reads: go.mod
		content, readError := os.ReadFile(filepath.Join(directory, "go.mod"))
		if readError == nil && strings.HasPrefix(string(content), "module "+modulePath+"\n") {
			return directory
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			test.Fatalf("adapted_tree: no go.mod declaring %s at or above the working directory", modulePath)
			return ""
		}
		directory = parent
	}
}

// repositoryOf is the checkout holding apiInstall, adamic/language/api's install as Product hands it (an absolute
// <checkout>/adamic/language/api/node_modules). build takes the checkout from what it's handed, never from its
// working directory, so it makes the same tree whichever directory its caller's tests run in.
func repositoryOf(apiInstall string) (string, error) {
	repository, ok := strings.CutSuffix(
		filepath.Clean(apiInstall),
		string(filepath.Separator)+filepath.Join("adamic/language", "api", "node_modules"),
	)
	if !ok || !filepath.IsAbs(repository) {
		return "", fmt.Errorf(
			"adapted_tree: handed %q as adamic/language/api's install, want <checkout>/adamic/language/api/node_modules",
			apiInstall,
		)
	}
	return repository, nil
}

// pinOf is the commit inputs' pin flag names, the one the key holds.
func pinOf(inputs build_cache.Inputs) (string, error) {
	for _, flag := range inputs.Flags {
		if pin, ok := strings.CutPrefix(flag, pinFlag); ok {
			return pin, nil
		}
	}
	return "", fmt.Errorf("adapted_tree: %s's flags %q name no TypeScript commit", inputs.Name, inputs.Flags)
}

// isolated keeps the adapted tree's build off the box: its home is home, an empty directory inside the product's own
// build, and node's compile cache is off. hereby's cli.js and TypeScript's tsc.js call module.enableCompileCache(),
// which writes under the temporary directory, and Workshop's is shared (/tmp/adamic-gate), so tree 77eff2ce refused the
// product for /tmp/adamic-gate/node-compile-cache. With no `HOME` at all, node's os.homedir() asks the user database,
// and /etc/passwd differs between boxes (chg_cjg1c5e4, red on Cloud), so the home is set, never dropped: reads inside
// the product's own directory are its build's, never its inputs.
//
// Mutates: command is the caller's to run, so isolated sets its environment and hands the same command back.
func isolated(home string, command *exec.Cmd) *exec.Cmd {
	command.Env = slices.DeleteFunc(command.Env, func(setting string) bool {
		return strings.HasPrefix(setting, "HOME=") || strings.HasPrefix(setting, "XDG_CONFIG_HOME=")
	})
	command.Env = append(command.Env, "HOME="+home, "XDG_CONFIG_HOME="+home, "NODE_DISABLE_COMPILE_CACHE=1")
	return command
}

// typescriptPin is the commit adamic/language/source.json pins.
func typescriptPin(test testing.TB, repository string) string {
	test.Helper()
	data, readError := os.ReadFile(filepath.Join(repository, "adamic/language/source.json"))
	if readError != nil {
		test.Fatal(readError)
	}
	var source struct {
		Commit string `json:"commit"`
	}
	if decodeError := json.Unmarshal(data, &source); decodeError != nil {
		test.Fatal(decodeError)
	}
	return source.Commit
}

// described runs command, and on failure says what it ran and what it printed.
func described(command *exec.Cmd) error {
	if command.Err != nil {
		return command.Err
	}
	if output, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		return fmt.Errorf("%s: %w\n%s", command.String(), combinedOutputError, output)
	}
	return nil
}
