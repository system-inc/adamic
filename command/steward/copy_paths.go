package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/cohere/modules/jsonc"
	"github.com/system-inc/steward-go/source/gomodule"
	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/internal/compiler_census"
)

// Loom's integrate job builds steward from the runner's tree and runs its verify, which judges the merge it reads from
// the job's history and never the runner's tree (#rn5cz2q, as cohere's integrate does). So the runner need copy only
// what steward's build reads: the facts file's copyPaths (loom source/IntegrateFacts.ts), which the runner copies and
// nothing else, a directory whole and a path inside a submodule from that submodule's own tree (loom-node
// job_wrapper/checkout/copy.go). The copy's seconds go with the files it leaves out.
//
// The list is generated, never written by hand: the module files go reads (the root's, each workspace module's and
// each module a replace serves from a directory of the tree, most of them inside libraries/cohere), and the directory
// of every package of steward's import closure inside the tree, on every platform its units run on, with cgo off and
// on. A file added to a package already listed needs no new line; a package newly imported from outside them does.
//
// Loom reads the facts file at the base an integration judges against, so a change never widens its own copy. So a
// test holds the file to cover the generated list, never to equal it: a change that makes steward import a package
// outside the list can't build steward on its own integration, since its runner copies the base's list. The road is
// two changes: the first adds the path to the file, which still covers the list and lands, and the second adds the
// import on a base whose list copies it. A path the file holds that nothing generates now is said by the command and by
// the test's log, to be trimmed on purpose once no open change needs it.

// copyPathsCommand prints the paths an integrate job's runner copies for steward's build, as a JSON list.
const copyPathsCommand = "copy-paths"

// integrateFactsPath is the facts file Loom reads an integrate job's facts from, copyPaths among them.
const integrateFactsPath = ".loom/workflows/Integrate.jsonc"

// copyPathsBuilt is the package an integrate command builds before it runs verify.
const copyPathsBuilt = "./command/steward"

// copyPathsRootFiles are the module and workspace files at the tree's top that go reads for steward's build, each
// listed where the tree holds it, go.mod always.
var copyPathsRootFiles = []string{"go.mod", "go.sum", "go.work", "go.work.sum"}

// copyPathsCgo are the settings of `CGO_ENABLED` each platform is listed under, since whether a runner's build uses cgo
// is the runner's own.
var copyPathsCgo = []string{"0", "1"}

// The runner's grammar for a copyPaths path (loom-node job_wrapper/checkout/copy.go, mirrored in loom
// source/IntegrateCopyPaths.ts): relative, one to copyPathPartsMost parts of letters, digits, `.`, `_` and `-`, never
// `.` or `..`, each at most copyPathPartBytesMost bytes, the path at most copyPathBytesMost, at most copyPathsMost
// paths, none twice. The list is held to it here, so a path the runner would refuse is refused where it is generated.
const (
	copyPathsMost         = 512
	copyPathPartsMost     = 12
	copyPathPartBytesMost = 64
	copyPathBytesMost     = 128
)

// copyPathPart is one part of a copyPaths path.
var copyPathPart = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// errorCopyPathOutside is a directory outside the tree.
var errorCopyPathOutside = errors.New("outside the tree")

// runCopyPaths is the copy-paths command: the list for the checkout (generatedCopyPaths), go run through the
// environment's tools with its variables, written as a JSON list (writeCopyPaths). Where the checkout's facts file
// names copyPaths, it then says on standard error what that list leaves out of the generated one, to add in a change of
// its own, and what it holds that nothing generates now, to trim. Nothing is written until the list and the facts file
// are both read, so a refusal leaves standard output empty.
func runCopyPaths(arguments []string, environment steward.Environment) error {
	if len(arguments) > 0 {
		return fmt.Errorf("%s takes no arguments, and was given %s", copyPathsCommand, strings.Join(arguments, " "))
	}
	root := environment.WorkingDirectory
	factsPaths, factsFound, factsError := factsCopyPaths(root)
	if factsError != nil {
		return factsError
	}
	paths, pathsError := generatedCopyPaths(root, environment.Tools, environment.Variables)
	if pathsError != nil {
		return pathsError
	}
	if writeError := writeCopyPaths(environment.StandardOutput, paths); writeError != nil {
		return writeError
	}
	var said strings.Builder
	switch {
	case !factsFound:
		fmt.Fprintf(&said, "steward %s: the tree holds no %s, so no runner copies by this list\n", copyPathsCommand,
			integrateFactsPath)
	case len(factsPaths) == 0:
		fmt.Fprintf(&said, "steward %s: %s names no copyPaths, so a runner copies the whole tree\n", copyPathsCommand,
			integrateFactsPath)
	default:
		if uncovered := copyPathsUncovered(factsPaths, paths); len(uncovered) > 0 {
			fmt.Fprintf(&said, "steward %s: %s leaves out %s, which steward's build reads: add it in a change of "+
				"its own, ahead of the change that needs it\n", copyPathsCommand, integrateFactsPath,
				strings.Join(uncovered, ", "))
		}
		if unneeded := copyPathsUnneeded(factsPaths, paths); len(unneeded) > 0 {
			fmt.Fprintf(&said, "steward %s: %s holds %s, which nothing generates now: trim it once no open change "+
				"needs it\n", copyPathsCommand, integrateFactsPath, strings.Join(unneeded, ", "))
		}
	}
	// Ignored: the list is written whole already, and these lines only say how the facts file stands beside it.
	_, _ = io.WriteString(environment.StandardError, said.String())
	return nil
}

// writeCopyPaths writes paths as a JSON list, a path a line, indented as the facts file holds it, and a newline.
func writeCopyPaths(output io.Writer, paths []string) error {
	encoded, encodeError := json.MarshalIndent(paths, "", "    ")
	if encodeError != nil {
		return encodeError
	}
	_, writeError := output.Write(append(encoded, '\n'))
	return writeError
}

// generatedCopyPaths is the list for the tree at root: each of copyPathsRootFiles the tree holds; the go.mod of each
// module go reads beside the root's (copyPathModules), with the go.sum beside it where the tree holds one; and the
// directory of every package of steward's import closure inside root, listed by go through tools with variables, on
// each of compiler_census.Platforms with each of copyPathsCgo. A package outside root, the standard library's or a
// module's in the cache, is the installed modules' and not the runner's to copy. The list is sorted, without a path
// inside another, and held to the runner's grammar.
func generatedCopyPaths(root string, tools steward.ToolRunner, variables map[string]string) ([]string, error) {
	// Never resolved, since go names every directory below the top in the form its working directory is given.
	top, absoluteError := filepath.Abs(root)
	if absoluteError != nil {
		return nil, absoluteError
	}
	paths := []string{}
	for _, name := range copyPathsRootFiles {
		held, heldError := regularFileHeld(filepath.Join(top, name))
		if heldError != nil {
			return nil, heldError
		}
		if held {
			paths = append(paths, name)
		} else if name == "go.mod" {
			return nil, errors.New("the tree's top holds no go.mod as a regular file, and steward's build reads it")
		}
	}
	modules, modulesError := copyPathModules(top)
	if modulesError != nil {
		return nil, modulesError
	}
	for _, module := range modules {
		for _, name := range []string{"go.mod", "go.sum"} {
			file := pathJoined(module, name)
			held, heldError := regularFileHeld(filepath.Join(top, filepath.FromSlash(file)))
			if heldError != nil {
				return nil, heldError
			}
			if held {
				paths = append(paths, file)
			} else if name == "go.mod" {
				return nil, fmt.Errorf("the module go reads at %s holds no go.mod as a regular file", module)
			}
		}
	}
	for _, platform := range compiler_census.Platforms {
		for _, cgo := range copyPathsCgo {
			listed, listError := goListed(tools, top, variables, []string{
				"GOOS=" + platform.OperatingSystem,
				"GOARCH=" + platform.Architecture,
				"CGO_ENABLED=" + cgo,
			}, "list", "-deps", "-f", "{{if not .Standard}}{{.Dir}}{{end}}", copyPathsBuilt)
			if listError != nil {
				return nil, fmt.Errorf("listing steward's packages for %s/%s with cgo %s: %w",
					platform.OperatingSystem, platform.Architecture, cgo, listError)
			}
			for directory := range strings.Lines(listed) {
				directory = strings.TrimSpace(directory)
				if directory == "" {
					continue
				}
				inside, insideError := copyPathInside(top, directory)
				if errors.Is(insideError, errorCopyPathOutside) {
					continue
				}
				if insideError != nil {
					return nil, fmt.Errorf("steward's package in %s: %w", directory, insideError)
				}
				paths = append(paths, inside)
			}
		}
	}
	paths = copyPathsCollapsed(paths)
	if refusal := copyPathsRefusal(paths); refusal != nil {
		return nil, refusal
	}
	return paths, nil
}

// copyPathModules are the directories, relative to top with forward slashes, of every module beside the root's whose
// go.mod go reads for steward's build: each module the workspace's go.work uses, and each module a replace serves from
// a directory, in the go.work or in the go.mod of any module the workspace uses, which go reads when the module is in
// the build's graph. Every directory replace is listed, whether or not steward's build needs its module, so a module
// newly required never builds without its go.mod. A module outside the tree is refused, since no runner can copy it.
func copyPathModules(top string) ([]string, error) {
	workspace := []string{"."}
	var replaces []string
	work, workError := os.ReadFile(filepath.Join(top, "go.work"))
	switch {
	case errors.Is(workError, fs.ErrNotExist):
	case workError != nil:
		return nil, workError
	default:
		parsed, parseError := gomodule.ParseWork("go.work", work)
		if parseError != nil {
			return nil, parseError
		}
		uses, usesError := parsed.Uses()
		if usesError != nil {
			return nil, usesError
		}
		workspace = []string{}
		for _, use := range uses {
			workspace = append(workspace, use.Directory)
		}
		directories, replacesError := replacedDirectories(parsed, ".")
		if replacesError != nil {
			return nil, replacesError
		}
		replaces = append(replaces, directories...)
	}
	modules := []string{}
	for _, module := range workspace {
		modules = append(modules, module)
		name := pathJoined(filepath.ToSlash(module), "go.mod")
		directory := module
		if !filepath.IsAbs(directory) {
			directory = filepath.Join(top, filepath.FromSlash(module))
		}
		content, readError := os.ReadFile(filepath.Join(directory, "go.mod"))
		if readError != nil {
			return nil, fmt.Errorf("the workspace's module %s: %w", module, readError)
		}
		parsed, parseError := gomodule.ParseMod(name, content)
		if parseError != nil {
			return nil, parseError
		}
		directories, replacesError := replacedDirectories(parsed, module)
		if replacesError != nil {
			return nil, replacesError
		}
		replaces = append(replaces, directories...)
	}
	inside := []string{}
	for _, module := range append(modules, replaces...) {
		absolute := module
		if !filepath.IsAbs(absolute) {
			absolute = filepath.Join(top, filepath.FromSlash(module))
		}
		relative, insideError := copyPathInside(top, absolute)
		if insideError != nil {
			return nil, fmt.Errorf("the module go reads at %s: %w, so no runner can copy it", module, insideError)
		}
		// The root's own module files are copyPathsRootFiles.
		if relative != "" {
			inside = append(inside, relative)
		}
	}
	return slices.Compact(slices.Sorted(slices.Values(inside))), nil
}

// replacedDirectories are the directories file's directory replaces name, each relative to directory, the file's own
// relative to the tree's top, unless it is rooted.
func replacedDirectories(file gomodule.File, directory string) ([]string, error) {
	replaces, replacesError := file.Replaces()
	if replacesError != nil {
		return nil, replacesError
	}
	directories := []string{}
	for _, replace := range replaces {
		if !replace.IsDirectory() {
			continue
		}
		if filepath.IsAbs(replace.NewPath) {
			directories = append(directories, replace.NewPath)
			continue
		}
		directories = append(
			directories,
			filepath.Join(filepath.FromSlash(directory), filepath.FromSlash(replace.NewPath)),
		)
	}
	return directories, nil
}

// regularFileHeld says whether path is a regular file, never following a link, and errs only when it can't tell.
func regularFileHeld(path string) (bool, error) {
	information, statError := os.Lstat(path)
	if errors.Is(statError, fs.ErrNotExist) {
		return false, nil
	}
	if statError != nil {
		return false, statError
	}
	return information.Mode().IsRegular(), nil
}

// goListed runs go with arguments in directory through tools (runProgram), with variables and then setting laid over
// them (each `NAME=value`, the last of a name winning), and answers what it printed, or an error in go's words when it
// exited with another code than 0.
func goListed(
	tools steward.ToolRunner,
	directory string,
	variables map[string]string,
	setting []string,
	arguments ...string,
) (string, error) {
	merged := maps.Clone(variables)
	if merged == nil {
		merged = map[string]string{}
	}
	// go names the directories below the one it runs in by `PWD` when it names that directory, so each is in the
	// form directory is given in, and copyPathInside reads them as text.
	for _, entry := range append(setting, "PWD="+directory) {
		name, value, _ := strings.Cut(entry, "=")
		merged[name] = value
	}
	ordered := []string{}
	for _, name := range slices.Sorted(maps.Keys(merged)) {
		ordered = append(ordered, name+"="+merged[name])
	}
	output, said, code, runError := runProgram(context.Background(), tools, "go", directory, ordered, "", arguments...)
	if runError != nil {
		return "", runError
	}
	if code != 0 {
		return "", fmt.Errorf("go %s exited %d: %s", strings.Join(arguments, " "), code, strings.TrimSpace(said))
	}
	return output, nil
}

// copyPathInside is directory relative to top, slash separated, empty for the top itself, or errorCopyPathOutside.
// directory is compared to top as text first, since go names every directory below the top in the top's own form
// (goListed). Only one that misses, as a folder of the module cache does, is compared again with both resolved, in
// case it is named through a link whose target is below the top.
func copyPathInside(top string, directory string) (string, error) {
	relative, relativeError := filepath.Rel(top, directory)
	if copyPathOutside(relative, relativeError) {
		resolvedTop, topError := filepath.EvalSymlinks(top)
		resolvedDirectory, directoryError := filepath.EvalSymlinks(directory)
		if topError != nil || directoryError != nil {
			return "", errorCopyPathOutside
		}
		relative, relativeError = filepath.Rel(resolvedTop, resolvedDirectory)
	}
	if copyPathOutside(relative, relativeError) {
		return "", errorCopyPathOutside
	}
	if relative == "." {
		return "", nil
	}
	return filepath.ToSlash(relative), nil
}

// copyPathOutside is whether relative, filepath.Rel's answer with its error, leaves the top.
func copyPathOutside(relative string, relativeError error) bool {
	return relativeError != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// pathJoined joins a directory relative to the top with forward slashes, "" or "." for the top itself, and a name.
func pathJoined(directory string, name string) string {
	if directory == "" || directory == "." {
		return name
	}
	return directory + "/" + name
}

// copyPathsCollapsed is paths sorted, without repeats, and without any path inside another path of the list, since the
// runner copies a named directory whole. The top itself, "", copies everything, so it is kept for copyPathsRefusal to
// refuse.
func copyPathsCollapsed(paths []string) []string {
	sorted := slices.Compact(slices.Sorted(slices.Values(paths)))
	collapsed := make([]string, 0, len(sorted))
	for _, path := range sorted {
		covered := slices.ContainsFunc(sorted, func(other string) bool {
			return other != path && other != "" && strings.HasPrefix(path, other+"/")
		})
		if !covered {
			collapsed = append(collapsed, path)
		}
	}
	return collapsed
}

// copyPathsRefusal says why paths isn't a list the runner takes, or is nil.
func copyPathsRefusal(paths []string) error {
	if len(paths) == 0 || len(paths) > copyPathsMost {
		return fmt.Errorf("the list holds %d paths, and the runner takes one to %d", len(paths), copyPathsMost)
	}
	seen := map[string]bool{}
	for _, path := range paths {
		if path == "" {
			return errors.New("the list names the tree's top, which copies it whole: a package or module of " +
				"steward's build is at the top")
		}
		if seen[path] {
			return fmt.Errorf("the list names %s twice", path)
		}
		seen[path] = true
		parts := strings.Split(path, "/")
		if len(path) > copyPathBytesMost || len(parts) > copyPathPartsMost {
			return fmt.Errorf("%s is past the runner's %d bytes or %d parts", path, copyPathBytesMost,
				copyPathPartsMost)
		}
		for _, part := range parts {
			if part == "." || part == ".." || len(part) > copyPathPartBytesMost || !copyPathPart.MatchString(part) {
				return fmt.Errorf("%s has the part %q, and the runner takes parts of letters, digits, `.`, `_` and "+
					"`-`, never `.` or `..`, at most %d bytes", path, part, copyPathPartBytesMost)
			}
		}
	}
	return nil
}

// factsCopyPaths is the copyPaths of the facts file in the tree at root, read as Loom reads the file: JSON with
// comments and trailing commas (jsonc), one object, no key twice, its version the number 1, and copyPaths, where it is
// named, a list of paths. found is false for a tree with no facts file, and the list is nil where the file names none.
func factsCopyPaths(root string) (paths []string, found bool, factsError error) {
	contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(integrateFactsPath)))
	if errors.Is(readError, fs.ErrNotExist) {
		return nil, false, nil
	}
	if readError != nil {
		return nil, false, readError
	}
	standard, standardizeError := jsonc.Standardize(contents)
	if standardizeError != nil {
		return nil, true, fmt.Errorf("%s doesn't read: %w", integrateFactsPath, standardizeError)
	}
	members, membersError := jsonc.ObjectMembers(standard, integrateFactsPath)
	if membersError != nil {
		return nil, true, fmt.Errorf("%s doesn't read: %w", integrateFactsPath, membersError)
	}
	if version := strings.TrimSpace(string(members["version"])); version != "1" {
		return nil, true, fmt.Errorf("%s's version is the number 1, and it says %q", integrateFactsPath, version)
	}
	listed, named := members["copyPaths"]
	if !named {
		return nil, true, nil
	}
	if decodeError := json.Unmarshal(listed, &paths); decodeError != nil {
		return nil, true, fmt.Errorf("%s's copyPaths is a list of paths: %w", integrateFactsPath, decodeError)
	}
	// JSON's null decodes into a nil list with no error, and Loom refuses it as no list.
	if paths == nil {
		return nil, true, fmt.Errorf("%s's copyPaths is a list of paths, and it says null", integrateFactsPath)
	}
	return paths, true, nil
}

// copyPathCovers is whether copied, a path the runner copies whole, copies needed: the same path, or a directory
// holding it.
func copyPathCovers(copied string, needed string) bool {
	return copied == needed || strings.HasPrefix(needed, copied+"/")
}

// copyPathsUncovered is every path of needed that no path of copied copies: what a runner copying copied would leave
// out of steward's build.
func copyPathsUncovered(copied []string, needed []string) []string {
	var uncovered []string
	for _, path := range needed {
		if !slices.ContainsFunc(copied, func(copiedPath string) bool { return copyPathCovers(copiedPath, path) }) {
			uncovered = append(uncovered, path)
		}
	}
	return uncovered
}

// copyPathsUnneeded is every path of copied that copies no path of needed: what a runner copies that steward's build no
// longer reads, nor anything inside it.
func copyPathsUnneeded(copied []string, needed []string) []string {
	var unneeded []string
	for _, path := range copied {
		if !slices.ContainsFunc(needed, func(neededPath string) bool { return copyPathCovers(path, neededPath) }) {
			unneeded = append(unneeded, path)
		}
	}
	return unneeded
}
