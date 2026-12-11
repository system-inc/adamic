package plan

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// embedDirective is the text every //go:embed line holds, which git grep looks for to find the files that may embed.
const embedDirective = "go:embed"

// unembeddableNames are the directory names cmd/go never embeds a file under, whatever a pattern says: version
// control's own (isBadEmbedName).
var unembeddableNames = []string{".bzr", ".git", ".hg", ".svn"}

// embeddedIn is each file of a commit's tree, entries, that a package of packages embeds, by the embedding package's
// directory, as go list names them in a package's EmbedFiles, TestEmbedFiles and XTestEmbedFiles on any of
// compiler_census.Platforms, so coverage owns a file by the package that embeds it as run.py's packageOwner does.
// Every package's embedded files lie at or below its directory, where the nearest package above them is found
// anyway, but the root's: no path but the root's own files is owned by the root, so without this a file the root
// package embeds from a directory below it is owned by nobody.
//
// git grep finds the Go files that hold a directive's text, and only their directories are read, each as
// build.Context reads it for each platform, so a directive in a file no platform builds, in a string, or in a file that
// doesn't import embed embeds nothing. A file two packages embed is the nearer one's.
func embeddedIn(
	git renames.Git,
	commit string,
	entries []treeEntry,
	packages map[string]bool,
) (map[string]string, error) {
	embedded := map[string]string{}
	holding, grepError := embedHoldingDirectories(git, commit)
	if grepError != nil {
		return nil, grepError
	}
	embedding := slices.DeleteFunc(holding, func(directory string) bool { return !packages[directory] })
	if len(embedding) == 0 {
		return embedded, nil
	}
	source := sourceTree{
		files:       map[string][]byte{},
		children:    map[string][]fs.FileInfo{},
		directories: map[string]bool{".": true},
		modules:     map[string]bool{},
	}
	var goFiles []treeEntry
	var files []string
	for _, entry := range entries {
		// A file, and not a symbolic link, which cmd/go never embeds, or a submodule.
		if entry.mode != "100644" && entry.mode != "100755" {
			continue
		}
		files = append(files, entry.path)
		if path.Base(entry.path) == "go.mod" {
			source.modules[path.Dir(entry.path)] = true
		}
		if strings.HasSuffix(entry.path, ".go") && slices.Contains(embedding, path.Dir(entry.path)) {
			goFiles = append(goFiles, entry)
		}
	}
	objects := make([]string, 0, len(goFiles))
	for _, entry := range goFiles {
		objects = append(objects, entry.object)
	}
	contents, readError := gate.ReadBlobs(git, objects)
	if readError != nil {
		return nil, readError
	}
	for _, entry := range goFiles {
		content, read := contents[entry.object]
		if !read {
			return nil, errors.New("git cat-file gave no contents for " + entry.path)
		}
		source.add(entry.path, content)
	}
	for _, directory := range embedding {
		patterns := embedPatterns(source, directory)
		for _, file := range files {
			if directory != "." && !strings.HasPrefix(file, directory+"/") {
				continue
			}
			if !slices.ContainsFunc(patterns, func(pattern string) bool {
				return embeds(pattern, directory, file, source.modules)
			}) {
				continue
			}
			if embedder, already := embedded[file]; !already || len(embedder) < len(directory) {
				embedded[file] = directory
			}
		}
	}
	return embedded, nil
}

// embedHoldingDirectories is each directory, sorted and once, of a Go file at commit that holds an embed directive's
// text, as git grep finds it.
func embedHoldingDirectories(git renames.Git, commit string) ([]string, error) {
	output, grepError := git(nil, "grep", "-z", "-l", "-I", "-F", "--no-color", "-e", embedDirective, commit, "--",
		"*.go")
	if grepError != nil {
		var gitError *renames.GitError
		// git grep exits 1, saying nothing, when no file holds the text.
		if errors.As(grepError, &gitError) && gitError.ExitCode == 1 && gitError.StandardError == "" {
			return nil, nil
		}
		return nil, fmt.Errorf("searching %s for %s directives: %w", commit, embedDirective, grepError)
	}
	var directories []string
	for name := range strings.SplitSeq(string(output), "\x00") {
		if name == "" {
			continue
		}
		file, found := strings.CutPrefix(name, commit+":")
		if !found {
			return nil, fmt.Errorf("git grep printed %q, not a file of %s", name, commit)
		}
		directories = append(directories, path.Dir(file))
	}
	slices.Sort(directories)
	return slices.Compact(directories), nil
}

// embedPatterns is every //go:embed pattern of the package at directory, its tests' among them, on any of
// compiler_census.Platforms, sorted and each once.
func embedPatterns(source sourceTree, directory string) []string {
	var patterns []string
	for _, platform := range compiler_census.Platforms {
		context := source.context(platform)
		// Ignored: a directory no file of the platform builds has no patterns, and a package go list lists with an
		// error, files naming two packages say, still holds the patterns of every file build.Context read.
		imported, _ := context.ImportDir(path.Join("/", directory), 0)
		patterns = append(patterns, imported.EmbedPatterns...)
		patterns = append(patterns, imported.TestEmbedPatterns...)
		patterns = append(patterns, imported.XTestEmbedPatterns...)
	}
	slices.Sort(patterns)
	return slices.Compact(patterns)
}

// embeds says the package at directory embeds file through pattern, as cmd/go's resolveEmbed reads one: an `all:`
// prefix aside, the pattern matches the file's path below the directory element by element, its * stopping at /, or a
// directory above the file, whose files it embeds but those under a name starting with . or _, which only `all:`
// embeds. Nothing in a nested module, one with its own go.mod below the package, or under a version control directory
// is embedded.
func embeds(pattern string, directory string, file string, modules map[string]bool) bool {
	relative := file
	if directory != "." {
		relative = strings.TrimPrefix(file, directory+"/")
	}
	glob, all := strings.CutPrefix(pattern, "all:")
	elements := strings.Split(relative, "/")
	patternLength := strings.Count(glob, "/") + 1
	if len(elements) < patternLength {
		return false
	}
	matched, matchError := path.Match(glob, strings.Join(elements[:patternLength], "/"))
	if matchError != nil || !matched {
		return false
	}
	for index, element := range elements[:len(elements)-1] {
		if modules[path.Join(directory, strings.Join(elements[:index+1], "/"))] ||
			slices.Contains(unembeddableNames, element) {
			return false
		}
	}
	return all || !slices.ContainsFunc(elements[patternLength:], func(element string) bool {
		return strings.HasPrefix(element, ".") || strings.HasPrefix(element, "_")
	})
}
