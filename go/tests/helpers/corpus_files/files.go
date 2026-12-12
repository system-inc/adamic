// Package corpus_files selects test inputs from Git, never from a directory walk. A source with no .git, as a Loom
// runner unpacks it, answers the same questions from the manifest build-tree writes into it (go/tests/helpers/tracked).
package corpus_files

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/tests/helpers/tracked"
)

const CohereCommit = "bb55df2802d5b740bc405c86dd2f09717871a2b7"
const TypeScriptCommit = "050880ce59e30b356b686bd3144efe24f875ebc8"
const TypeScriptGoCommit = "4c947079567871c49398ee901979f411e59f1ab6"
const PrettierCommit = "cb4b33fba24a8428d00e54be85fc886288a374ea"

// Repository returns sorted absolute paths tracked at `HEAD` under each named root.
// Patterns are case-insensitive basename globs, such as *.md or *_test.go.
// Matching tracked files must be clean in the index and worktree separately.
func Repository(test testing.TB, checkout string, roots, patterns []string) []string {
	test.Helper()
	return checked(test, checkout, "", roots, patterns, nil)
}

// RepositoryExcept is Repository, leaving every directory below a root whose name skip holds unentered, as
// tracked.PathsUnder does: nothing under one is selected, checked or, under Workshop's trace, listed, so a file added
// or deleted there moves no read set of the build that selects (#hp8gq3e).
func RepositoryExcept(test testing.TB, checkout string, roots, patterns, skip []string) []string {
	test.Helper()
	return checked(test, checkout, "", roots, patterns, skip)
}

// Upstream requires the exact commit and an empty porcelain status, including
// untracked and ignored files, under every root. Sparse membership does not
// reduce ls-files: every selected tracked file must also exist on disk.
func Upstream(test testing.TB, checkout, pin string, roots, patterns []string) []string {
	test.Helper()
	if len(pin) != 40 || strings.Trim(pin, "0123456789abcdef") != "" {
		test.Fatalf("upstream corpus %s: invalid commit pin %q", checkout, pin)
	}
	return checked(test, checkout, pin, roots, patterns, nil)
}

func checked(test testing.TB, checkout, pin string, roots, patterns, skip []string) []string {
	test.Helper()
	files, actual, counts, selectFilesError := selectFiles(checkout, pin, roots, patterns, skip)
	if selectFilesError != nil {
		test.Fatalf("corpus-files: %v", selectFilesError)
	}
	kind := "repository"
	if pin != "" {
		kind = "upstream"
	}
	source := ""
	if !tracked.Git(checkout) {
		source = " (no .git: the tree's " + tracked.ManifestDirectory + " manifest)"
	}
	for index, root := range roots {
		test.Logf("corpus-files: %s %s root %s pin %s count %d%s", kind, checkout, root, actual, counts[index], source)
	}
	return files
}

// git runs its checks as key-time work (build_cache.Keying): a commit and a clean status gate the corpus, never change
// a product's bytes, and a read of .git is never a build's (#1p6sent). The listing is tracked.PathsUnder's.
func git(checkout string, arguments ...string) ([]byte, error) {
	command := toolchain.GitCommand(append([]string{"-C", checkout}, arguments...)...)
	var output []byte
	var runError error
	build_cache.Keying(func() { output, runError = command.CombinedOutput() })
	if runError != nil {
		return nil, fmt.Errorf("git %s in %s: %w: %s", strings.Join(arguments, " "), checkout, runError, output)
	}
	return output, nil
}

func names(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
}

func matches(name string, patterns []string) bool {
	for _, pattern := range patterns {
		matched, matchError := path.Match(strings.ToLower(pattern), strings.ToLower(path.Base(name)))
		if matchError != nil {
			// Invariant: selectFiles refuses a malformed pattern before any match, and lowering a pattern's case
			// leaves its syntax as it was.
			panic(matchError)
		}
		if matched {
			return true
		}
	}
	return false
}

func selectFiles(checkout, pin string, roots, patterns, skip []string) ([]string, string, []int, error) {
	if len(roots) == 0 || len(patterns) == 0 {
		return nil, "", nil, fmt.Errorf("%s: named roots and patterns are required", checkout)
	}
	for _, pattern := range patterns {
		if _, matchError := path.Match(pattern, ""); matchError != nil || strings.Contains(pattern, "/") {
			return nil, "", nil, fmt.Errorf("%s: invalid basename pattern %q", checkout, pattern)
		}
	}
	absoluteCheckout, absolutePathError := filepath.Abs(checkout)
	if absolutePathError != nil {
		return nil, "", nil, absolutePathError
	}
	for _, root := range roots {
		if root == "" ||
			filepath.IsAbs(root) ||
			filepath.Clean(root) != root ||
			root == ".." ||
			strings.HasPrefix(root, "../") {
			return nil, "", nil, fmt.Errorf("%s: invalid named root %q", absoluteCheckout, root)
		}
	}
	if !tracked.Git(absoluteCheckout) {
		return selectManifest(absoluteCheckout, pin, roots, patterns, skip)
	}
	head, gitError := git(absoluteCheckout, "rev-parse", "HEAD")
	if gitError != nil {
		return nil, "", nil, gitError
	}
	actual := strings.TrimSpace(string(head))
	if pin != "" && actual != pin {
		return nil, actual, nil, fmt.Errorf("%s: HEAD %s differs from pin %s", absoluteCheckout, actual, pin)
	}
	counts := make([]int, len(roots))
	selected := map[string]bool{}
	for index, root := range roots {
		if _, statError := os.Stat(filepath.Join(absoluteCheckout, root)); statError != nil {
			return nil, actual, nil, fmt.Errorf("%s: missing named root %s: %w", absoluteCheckout, root, statError)
		}
		spec := ":(top,literal)" + filepath.ToSlash(root)
		if root == "." {
			spec = ":(top)**"
		}
		if pin != "" {
			status, gitError := git(
				absoluteCheckout,
				"status",
				"--porcelain=v1",
				"--ignored",
				"--untracked-files=all",
				"-z",
				"--",
				spec,
			)
			if gitError != nil {
				return nil, actual, nil, gitError
			}
			if len(status) != 0 {
				return nil, actual, nil, fmt.Errorf(
					"%s root %s: dirty, untracked or ignored upstream paths: %q",
					absoluteCheckout,
					root,
					names(status),
				)
			}
		}
		// A staged edit restored only in the worktree must not hide the index.
		for _, side := range []struct {
			name      string
			arguments []string
		}{
			{"index", []string{"diff", "--cached", "--name-only", "--no-renames", "-z", "HEAD", "--", spec}},
			{"worktree", []string{"diff", "--name-only", "--no-renames", "-z", "--", spec}},
		} {
			data, gitError := git(absoluteCheckout, side.arguments...)
			if gitError != nil {
				return nil, actual, nil, gitError
			}
			var dirty []string
			for _, name := range names(data) {
				if matches(name, patterns) && !tracked.Skipped(root, name, skip) {
					dirty = append(dirty, name)
				}
			}
			if len(dirty) != 0 {
				return nil, actual, nil, fmt.Errorf(
					"%s root %s: dirty %s paths against HEAD: %q",
					absoluteCheckout,
					root,
					side.name,
					dirty,
				)
			}
		}
		// git ls-files, or under Workshop's trace a walk the build's read set keys (tracked.PathsUnder).
		listed, pathsUnderError := tracked.PathsUnder(absoluteCheckout, root, skip...)
		if pathsUnderError != nil {
			return nil, actual, nil, pathsUnderError
		}
		var missing []string
		for _, name := range listed {
			if !matches(name, patterns) {
				continue
			}
			absolute := filepath.Join(absoluteCheckout, filepath.FromSlash(name))
			info, statError := os.Stat(absolute)
			if statError != nil || info.IsDir() {
				missing = append(missing, name)
				continue
			}
			selected[absolute] = true
			counts[index]++
		}
		if len(missing) != 0 {
			return nil, actual, nil, fmt.Errorf(
				"%s root %s: missing tracked corpus files (including sparse-checkout omissions): %q",
				absoluteCheckout,
				root,
				missing,
			)
		}
		if counts[index] == 0 {
			return nil, actual, nil, fmt.Errorf(
				"%s root %s: no tracked files match %q",
				absoluteCheckout,
				root,
				patterns,
			)
		}
	}
	var files []string
	for name := range selected {
		files = append(files, name)
	}
	sort.Strings(files)
	return files, actual, counts, nil
}

// selectManifest is selectFiles for a source with no .git: the commit and the tracked entries come from the tree's
// manifest, and the checks git makes against `HEAD` are made against it, file by file. There is no index, so the
// manifest is `HEAD` and index at once. Upstream's status becomes: every file under a root is a recorded entry
// (anything else is untracked, ignored or not), and every entry under it is on disk as recorded. Repository's worktree
// check becomes: every matching entry is on disk as recorded, and no matching file that the .gitignore files leave in
// is missing from the record, which would make the selection smaller than git's.
func selectManifest(checkout, pin string, roots, patterns, skip []string) ([]string, string, []int, error) {
	actual, headError := tracked.Head(checkout)
	if headError != nil {
		return nil, "", nil, headError
	}
	if pin != "" && actual != pin {
		return nil, actual, nil, fmt.Errorf("%s: HEAD %s differs from pin %s", checkout, actual, pin)
	}
	entries, filesError := tracked.Files(checkout)
	if filesError != nil {
		return nil, actual, nil, filesError
	}
	counts := make([]int, len(roots))
	selected := map[string]bool{}
	for index, root := range roots {
		if _, statError := os.Stat(filepath.Join(checkout, root)); statError != nil {
			return nil, actual, nil, fmt.Errorf("%s: missing named root %s: %w", checkout, root, statError)
		}
		var under []tracked.Entry
		for _, entry := range tracked.Under(entries, filepath.ToSlash(root)) {
			if !tracked.Skipped(root, entry.Path, skip) {
				under = append(under, entry)
			}
		}
		var matching []tracked.Entry
		for _, entry := range under {
			if matches(entry.Path, patterns) {
				matching = append(matching, entry)
			}
		}
		if pin != "" {
			found, unrecordedError := unrecorded(checkout, root, under)
			if unrecordedError != nil {
				return nil, actual, nil, unrecordedError
			}
			var dirty []string
			for _, name := range found {
				if !tracked.Skipped(root, name, skip) {
					dirty = append(dirty, name)
				}
			}
			missing, changed, changedError := tracked.Changed(checkout, under)
			if changedError != nil {
				return nil, actual, nil, changedError
			}
			dirty = append(dirty, changed...)
			for _, name := range missing {
				// A missing corpus file is named below as one; any other is a deletion, which status reports.
				if !matches(name, patterns) {
					dirty = append(dirty, name)
				}
			}
			if len(dirty) != 0 {
				sort.Strings(dirty)
				return nil, actual, nil, fmt.Errorf(
					"%s root %s: dirty, untracked or ignored upstream paths: %q",
					checkout,
					root,
					dirty,
				)
			}
		} else {
			_, changed, changedError := tracked.Changed(checkout, matching)
			if changedError != nil {
				return nil, actual, nil, changedError
			}
			if len(changed) != 0 {
				return nil, actual, nil, fmt.Errorf(
					"%s root %s: dirty worktree paths against HEAD: %q",
					checkout,
					root,
					changed,
				)
			}
			// git would select a file its commit tracks; one the manifest leaves out means the manifest is stale.
			// Reads: .gitignore
			extra, unrecordedError := tracked.Unrecorded(checkout, root)
			if unrecordedError != nil {
				return nil, actual, nil, unrecordedError
			}
			var unlisted []string
			for _, name := range extra {
				if matches(name, patterns) && !tracked.Skipped(root, name, skip) {
					unlisted = append(unlisted, name)
				}
			}
			if len(unlisted) != 0 {
				return nil, actual, nil, fmt.Errorf(
					"%s root %s: corpus files the tree's manifest doesn't record and no .gitignore ignores (a stale manifest, or a leftover): %q",
					checkout,
					root,
					unlisted,
				)
			}
		}
		var missing []string
		for _, entry := range matching {
			absolute := filepath.Join(checkout, filepath.FromSlash(entry.Path))
			info, statError := os.Stat(absolute)
			if statError != nil || info.IsDir() {
				missing = append(missing, entry.Path)
				continue
			}
			selected[absolute] = true
			counts[index]++
		}
		if len(missing) != 0 {
			return nil, actual, nil, fmt.Errorf(
				"%s root %s: missing tracked corpus files (including sparse-checkout omissions): %q",
				checkout,
				root,
				missing,
			)
		}
		if counts[index] == 0 {
			return nil, actual, nil, fmt.Errorf("%s root %s: no tracked files match %q", checkout, root, patterns)
		}
	}
	var files []string
	for name := range selected {
		files = append(files, name)
	}
	sort.Strings(files)
	return files, actual, counts, nil
}

// unrecorded is every file or link under root that no entry records, as git status --ignored --untracked-files=all
// lists untracked and ignored paths alike. A submodule's directory is its own repository's, as it is to status, and
// the manifest at the tree's root is the source's record, as .git is a checkout's.
func unrecorded(checkout, root string, under []tracked.Entry) ([]string, error) {
	recorded, submodules := map[string]bool{}, map[string]bool{}
	for _, entry := range under {
		if entry.Submodule() {
			submodules[entry.Path] = true
		} else {
			recorded[entry.Path] = true
		}
	}
	var found []string
	walkError := filepath.WalkDir(filepath.Join(
		checkout,
		root,
	), func(name string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(checkout, name)
		if relativePathError != nil {
			return relativePathError
		}
		relative = filepath.ToSlash(relative)
		if entry.IsDir() {
			if submodules[relative] || relative == tracked.ManifestDirectory {
				return filepath.SkipDir
			}
			return nil
		}
		if !recorded[relative] {
			found = append(found, relative)
		}
		return nil
	})
	return found, walkError
}
