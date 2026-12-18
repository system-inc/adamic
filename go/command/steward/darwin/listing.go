package darwin

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// darwinOnlyName is a Go file's name go builds for darwin alone: _darwin.go, _darwin_arm64.go, and their _test.go.
var darwinOnlyName = regexp.MustCompile(`_darwin(_arm64)?(_test)?\.go$`)

// darwinConstraint is a `//go:build` line that names darwin either way, as git grep -E reads it: a file the darwin
// build reads and a linux one doesn't, or the other way round. A word that only holds darwin, such as notdarwin, is
// no darwin.
const darwinConstraint = `^//go:build (.*[^A-Za-z0-9_])?darwin([^A-Za-z0-9_].*)?$`

// sourcePathspec is every Go file of the tree outside cohere and the upstream corpus, as run.py's toolsSourcePathspec
// names them: neither is the tree's own code, and cohere is a submodule no pattern of the tree's reaches.
var sourcePathspec = []string{"*.go", ":!cohere", ":!adamic/language/upstream"}

// sourceExcluded are the directories sourcePathspec leaves out, slash-separated from the root.
var sourceExcluded = []string{"cohere", "adamic/language/upstream"}

// inSource is whether a path from the root is one sourcePathspec names: a Go file outside sourceExcluded.
func inSource(name string) bool {
	if !strings.HasSuffix(name, ".go") {
		return false
	}
	for _, excluded := range sourceExcluded {
		if name == excluded || strings.HasPrefix(name, excluded+"/") {
			return false
		}
	}
	return true
}

// legCompilers is every directory the compiler map at root (compiler_census.MapPath) names for legDirectory and the
// packages below it, sorted: the compiler the leg's tests build and run at run time (go/internal/apple/generate's tests
// build the compiler's command, then run it), which no import of the leg names. The map is read from the checkout,
// the one Plan holds to what the census derives. A map that can't be read, isn't version 1, or names something that
// is no directory of the tree is an error, never a leg without its compilers.
func legCompilers(root string) ([]string, error) {
	content, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(compiler_census.MapPath)))
	if readError != nil {
		return nil, fmt.Errorf("the compiler map %s can't be read: %w", compiler_census.MapPath, readError)
	}
	var compilerMap compiler_census.CompilerMap
	if decodeError := json.Unmarshal(content, &compilerMap); decodeError != nil {
		return nil, fmt.Errorf("the compiler map %s doesn't parse: %w", compiler_census.MapPath, decodeError)
	}
	if compilerMap.Version != 1 || compilerMap.Packages == nil {
		return nil, fmt.Errorf("the compiler map %s isn't version 1 with packages", compiler_census.MapPath)
	}
	compilers := map[string]bool{}
	for directory, dependencies := range compilerMap.Packages {
		if directory != legDirectory && !strings.HasPrefix(directory, legDirectory+"/") {
			continue
		}
		for _, dependency := range dependencies {
			if dependency == "" || path.IsAbs(dependency) || path.Clean(dependency) != dependency ||
				dependency == ".." || strings.HasPrefix(dependency, "../") {
				return nil, fmt.Errorf(
					"the compiler map %s gives %s the dependency %q, which is no directory of the tree",
					compiler_census.MapPath,
					directory,
					dependency,
				)
			}
			compilers[dependency] = true
		}
	}
	return slices.Sorted(maps.Keys(compilers)), nil
}

// legPatterns is the leg's packages as go patterns: legPattern, then each of its compilers' directories (legCompilers),
// as run.py's darwinClosureCommand names them.
func legPatterns(root string) ([]string, error) {
	compilers, compilersError := legCompilers(root)
	if compilersError != nil {
		return nil, compilersError
	}
	patterns := []string{legPattern}
	for _, directory := range compilers {
		patterns = append(patterns, "./"+directory)
	}
	return patterns, nil
}

// darwinOnlyFiles is every Go file commit tracks in the repository git answers for, outside cohere, the upstream corpus
// and every testdata directory, whose name (darwinOnlyName) or build line (darwinConstraint) makes the darwin build
// read it differently from a linux one, sorted: what no linux build compiles for darwin. Both are read from the
// commit's own objects, since the tree go vet reads is that commit's copy, which holds no `.git` to ask.
func darwinOnlyFiles(git renames.Git, commit string) ([]string, error) {
	// ls-tree reads no pathspec magic, so its listing is held to sourcePathspec here (inSource).
	listed, listError := git(nil, "ls-tree", "-r", "-z", "--name-only", "--full-tree", commit)
	if listError != nil {
		return nil, listError
	}
	files := map[string]bool{}
	for name := range strings.SplitSeq(string(listed), "\x00") {
		if inSource(name) && darwinOnlyName.MatchString(name) {
			files[name] = true
		}
	}
	found, grepError := git(nil, append([]string{"grep", "-l", "-z", "-E", "-e", darwinConstraint, commit, "--"},
		sourcePathspec...)...)
	// git grep exits 1, saying nothing, when no file matches.
	var gitError *renames.GitError
	if grepError != nil && (!errors.As(grepError, &gitError) || gitError.ExitCode != 1) {
		return nil, grepError
	}
	// git grep names each file it finds in a commit as `<commit>:<path>`.
	for name := range strings.SplitSeq(string(found), "\x00") {
		if name != "" {
			files[strings.TrimPrefix(name, commit+":")] = true
		}
	}
	darwinOnly := []string{}
	for name := range files {
		if !strings.Contains("/"+name, "/testdata/") {
			darwinOnly = append(darwinOnly, name)
		}
	}
	slices.Sort(darwinOnly)
	return darwinOnly, nil
}

// vetPatterns is the packages the darwin vet compiles, as go patterns, as run.py's darwinVetPatterns names them: the
// leg's (legPatterns), then the directory of every darwin-only file outside them (darwinOnlyFiles), sorted. A
// darwin-only file inside legDirectory is the leg's already. root is the tree of commit, which git's repository holds.
func vetPatterns(root string, git renames.Git, commit string) ([]string, error) {
	patterns, legError := legPatterns(root)
	if legError != nil {
		return nil, legError
	}
	files, filesError := darwinOnlyFiles(git, commit)
	if filesError != nil {
		return nil, fmt.Errorf("the darwin-only files can't be listed: %w", filesError)
	}
	extra := map[string]bool{}
	for _, file := range files {
		directory := path.Dir(file)
		if directory == legDirectory || strings.HasPrefix(directory, legDirectory+"/") {
			continue
		}
		pattern := "./" + directory
		if directory == "." {
			pattern = "."
		}
		if !slices.Contains(patterns, pattern) {
			extra[pattern] = true
		}
	}
	return append(patterns, slices.Sorted(maps.Keys(extra))...), nil
}
