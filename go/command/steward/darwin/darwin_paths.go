package darwin

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/gate/executors"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/internal/reads_lines"
)

// closureVariables are the build a darwin leg's go test makes on the pool Mac, as run.py's darwinClosureEnvironment:
// darwin on arm64 with cgo on, so go list names the packages that build reads and not this machine's, since a file's
// build constraints pick it by `GOOS`, `GOARCH` and cgo; and `-mod=readonly`, so the listing reads the module state as
// committed and writes nothing. go list compiles nothing, so cgo on needs no darwin C toolchain here.
var closureVariables = []string{"GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=1", "GOFLAGS=-mod=readonly"}

// moduleFiles are the root's module files, which pick the version of every module outside the tree the leg builds
// against, so a module outside the tree is keyed by them and never by its directory.
var moduleFiles = []string{"go.mod", "go.sum", "go.work", "go.work.sum"}

// objectName is a full object name of the sha1 repositories the gate reads.
var objectName = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ReadPathsDigest is the candidate's darwinPaths, pathsDigest at the change's candidate in the checkout at root, by
// the candidate's executors.txt: what a hand writing a darwin leg's record names, and what the Darwin step matches a
// record by. The checkout must be at the candidate (checkedOutAt), since go list reads its files. A candidate holding
// no executors.txt, or one that doesn't parse, is an error, as is anything pathsDigest refuses.
func ReadPathsDigest(change gate.Change, root string, list GoList) (string, error) {
	policy, policyError := readPolicy(change)
	if policyError != nil {
		return "", policyError
	}
	git := gate.Change{Repository: root}.Git()
	sha, shaError := checkedOutAt(git, root, change.Candidate)
	if shaError != nil {
		return "", shaError
	}
	return pathsDigest(root, git, sha, policy, list)
}

// ReadAPaths are the .a files a darwin leg's record must carry adamic c's result for at the change's candidate (its
// aCheck), as run.py's darwinAPaths lists them: every blob of the candidate's tree ending .a whose first rule in the
// candidate's executors.txt is darwin and that no a-check-exempt line of it names, sorted. That's every darwin .a
// ACheck could be handed, a package's own among them, so the Mac runs a superset, never less. It reads git alone.
func ReadAPaths(change gate.Change) ([]string, error) {
	policy, policyError := readPolicy(change)
	if policyError != nil {
		return nil, policyError
	}
	entries, entriesError := commitEntries(change.Git(), change.Candidate)
	if entriesError != nil {
		return nil, entriesError
	}
	paths := []string{}
	for _, entry := range entries {
		if entry.kind == "blob" && strings.HasSuffix(entry.path, ".a") &&
			policy.FirstExecutor(entry.path) == darwinExecutor && policy.ExemptedBy(entry.path) == "" {
			paths = append(paths, entry.path)
		}
	}
	slices.Sort(paths)
	return paths, nil
}

// readPolicy is the candidate's executor rules and a-check-exempt lines, read as the gate reads its policy
// (gate.ReadPolicy). A candidate that holds no executors.txt has no darwin rule to digest by, which is an error here,
// never an empty rule set.
func readPolicy(change gate.Change) (executors.Policy, error) {
	policy, found, policyError := gate.ReadPolicy(change, reads_lines.ExecutorsPath, executors.Parse)
	if policyError != nil {
		return executors.Policy{}, policyError
	}
	if !found {
		return executors.Policy{}, fmt.Errorf("the candidate %s holds no %s, so no rule names a darwin path",
			change.Candidate, reads_lines.ExecutorsPath)
	}
	return policy, nil
}

// pathsDigest is what a darwin leg vouches for at commit, as run.py's darwinPathsDigest computes it, so a record
// written by either is matched by the other: one sha256 over the sorted lines naming each input of the leg's
// `go test ./go/internal/apple/...` and its git object at commit, so an equal digest means equal inputs (Adamic Loom's
// ruling).
//
//   - "dir <path> <object>" for each directory inside root that go list -deps -test names for the Mac's build
//     (closureVariables) of the leg and of the compilers the compiler map names for it (legPatterns, since the leg's
//     tests build the compiler's command at run time), by its tree object, or a gitlink's commit object for a
//     directory at or inside a submodule. A tree object takes its subdirectories too, conservatively: a main that
//     moved a package's testdata, or a package below one the closure names, moves the digest though go may read
//     neither.
//   - "file <path> <blob>" for each of moduleFiles commit holds.
//   - "<mode> <object> <path>" for each entry of commit whose first rule in policy is darwin.
//
// The gate can't see a change's own tip, since a candidate is rebased onto main with one parent, so a record is matched
// by this content: a main that moved outside the leg's inputs keeps the digest, and one that moved inside them changes
// it. go list reads the files on disk, so root must hold sha's tree, sha a full commit name git's repository holds, or
// the digest would be another commit's: the caller shows it does. Anything that keeps it from naming the inputs is an
// error, never a digest: a compiler map that can't be read, a go list that fails or names nothing inside root, or a
// directory the commit doesn't hold.
func pathsDigest(root string, git renames.Git, sha string, policy executors.Policy, list GoList) (string, error) {
	patterns, patternsError := legPatterns(root)
	if patternsError != nil {
		return "", patternsError
	}
	arguments := append([]string{"list", "-deps", "-test", "-f", "{{.Dir}}"}, patterns...)
	words := strings.Join(closureVariables, " ") + " go " + strings.Join(arguments, " ")
	listed, exitCode, goSaid, runError := list(arguments, toolVariables(closureVariables))
	if runError != nil {
		return "", fmt.Errorf("%s didn't run in %s: %w", words, root, runError)
	}
	if exitCode != 0 {
		return "", fmt.Errorf("%s failed in %s, exit %d: %s", words, root, exitCode, firstLines(goSaid))
	}
	directories, directoriesError := directoriesInside(root, listed)
	if directoriesError != nil {
		return "", directoriesError
	}
	if len(directories) == 0 {
		// The leg's own packages are in the tree, so a listing without one is no listing of the leg.
		return "", fmt.Errorf("%s named no directory inside %s: %s", words, root, firstLines(goSaid))
	}
	entries, entriesError := commitEntries(git, sha)
	if entriesError != nil {
		return "", entriesError
	}
	lines := map[string]bool{}
	gitlinks := map[string]string{}
	blobs := map[string]string{}
	for _, entry := range entries {
		switch entry.kind {
		case "commit":
			gitlinks[entry.path] = entry.object
		case "blob":
			blobs[entry.path] = entry.object
		}
	}
	links := slices.Sorted(maps.Keys(gitlinks))
	var trees []string
	for _, directory := range directories {
		// The commit's tree holds nothing below a gitlink, so a directory at or inside a submodule is its commit.
		if link, inside := gitlinkHolding(links, directory); inside {
			lines["dir "+link+" "+gitlinks[link]+"\n"] = true
			continue
		}
		trees = append(trees, directory)
	}
	objects, objectsError := treeObjects(git, sha, trees)
	if objectsError != nil {
		return "", objectsError
	}
	for index, directory := range trees {
		lines["dir "+directory+" "+objects[index]+"\n"] = true
	}
	for _, name := range moduleFiles {
		if blob, held := blobs[name]; held {
			lines["file "+name+" "+blob+"\n"] = true
		}
	}
	for _, entry := range entries {
		if policy.FirstExecutor(entry.path) == darwinExecutor {
			lines[entry.mode+" "+entry.object+" "+entry.path+"\n"] = true
		}
	}
	digest := sha256.Sum256([]byte(strings.Join(slices.Sorted(maps.Keys(lines)), "")))
	return hex.EncodeToString(digest[:]), nil
}

// checkedOutAt is commit's full name, once the checkout at root is shown to hold it: its `HEAD` is that commit.
func checkedOutAt(git renames.Git, root string, commit string) (string, error) {
	if strings.HasPrefix(commit, "-") {
		return "", fmt.Errorf("%q is no revision: it would read as an option", commit)
	}
	head, headError := git(nil, "rev-parse", "--verify", "HEAD^{commit}")
	if headError != nil {
		return "", fmt.Errorf("the checkout %s's HEAD can't be read: %w", root, headError)
	}
	named, namedError := git(nil, "rev-parse", "--verify", commit+"^{commit}")
	if namedError != nil {
		return "", fmt.Errorf("%s isn't a commit %s can name: %w", commit, root, namedError)
	}
	sha := strings.TrimSpace(string(named))
	if checkedOut := strings.TrimSpace(string(head)); checkedOut != sha {
		return "", fmt.Errorf("%s is checked out at %s, not at %s, and go list reads the checkout's files, so its "+
			"darwinPaths would be another commit's", root, checkedOut, sha)
	}
	return sha, nil
}

// directoriesInside are the directories of listed, go list's lines, that lie inside root once links are followed, each
// relative to root with forward slashes, sorted and each once. The standard library and the modules outside the tree
// drop out: the module files pin those.
func directoriesInside(root string, listed string) ([]string, error) {
	realRoot, rootError := filepath.EvalSymlinks(root)
	if rootError != nil {
		return nil, fmt.Errorf("the checkout %s can't be resolved: %w", root, rootError)
	}
	found := map[string]bool{}
	for line := range strings.Lines(listed) {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" {
			continue
		}
		real, realError := realPath(line)
		if realError != nil {
			return nil, fmt.Errorf("go list named %s, which can't be resolved: %w", line, realError)
		}
		relative, relativeError := filepath.Rel(realRoot, real)
		if relativeError != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			continue
		}
		found[filepath.ToSlash(relative)] = true
	}
	return slices.Sorted(maps.Keys(found)), nil
}

// realPath is name with every link followed, as Python's os.path.realpath answers it: the part of it that exists
// resolved, and the rest kept as it is written, so a directory go list names that isn't there still reads as where it
// would be.
func realPath(name string) (string, error) {
	resolved, resolveError := filepath.EvalSymlinks(name)
	if !errors.Is(resolveError, os.ErrNotExist) {
		return resolved, resolveError
	}
	parent := filepath.Dir(name)
	if parent == name {
		return filepath.Clean(name), nil
	}
	resolvedParent, parentError := realPath(parent)
	if parentError != nil {
		return "", parentError
	}
	return filepath.Join(resolvedParent, filepath.Base(name)), nil
}

// gitlinkHolding is the gitlink among links, sorted, that directory is at or inside, and whether there is one.
func gitlinkHolding(links []string, directory string) (string, bool) {
	for _, link := range links {
		if directory == link || strings.HasPrefix(directory, link+"/") {
			return link, true
		}
	}
	return "", false
}

// treeObjects are the tree objects of directories at sha, in their order, read through one git rev-parse: "." is the
// commit's root tree. A directory sha doesn't hold is an error: go list named an untracked one, so the checkout isn't
// the commit alone.
func treeObjects(git renames.Git, sha string, directories []string) ([]string, error) {
	if len(directories) == 0 {
		return nil, nil
	}
	arguments := []string{"rev-parse"}
	for _, directory := range directories {
		if directory == "." {
			directory = ""
		}
		arguments = append(arguments, sha+":"+directory)
	}
	output, parseError := git(nil, arguments...)
	if parseError != nil {
		return nil, fmt.Errorf("go list names a directory %s's tree doesn't hold, so the checkout isn't the commit "+
			"alone: %w", sha, parseError)
	}
	objects := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
	if len(objects) != len(directories) || slices.ContainsFunc(objects, func(object string) bool {
		return !objectName.MatchString(object)
	}) {
		return nil, fmt.Errorf("git rev-parse of %d directories at %s answered %q", len(directories), sha,
			firstLines(string(output)))
	}
	return objects, nil
}

// commitEntries is every entry of commit's whole tree, its blobs and its gitlinks, as git ls-tree -r prints them.
func commitEntries(git renames.Git, commit string) ([]treeEntry, error) {
	if strings.HasPrefix(commit, "-") {
		return nil, fmt.Errorf("%q is no revision: it would read as an option", commit)
	}
	output, listError := git(nil, "ls-tree", "-r", "-z", "--full-tree", commit)
	if listError != nil {
		return nil, fmt.Errorf("the tree of %s can't be listed: %w", commit, listError)
	}
	var entries []treeEntry
	for entry := range strings.SplitSeq(string(output), "\x00") {
		if entry == "" {
			continue
		}
		// `<mode> <type> <object>\t<path>`.
		described, entryPath, cut := strings.Cut(entry, "\t")
		fields := strings.Split(described, " ")
		if !cut || len(fields) != 3 {
			return nil, fmt.Errorf("git ls-tree printed %q, not a tree entry", entry)
		}
		entries = append(entries, treeEntry{mode: fields[0], kind: fields[1], object: fields[2], path: entryPath})
	}
	return entries, nil
}
