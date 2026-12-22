package unit_key

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/internal/reads_lines"
	"github.com/system-inc/adamic/go/internal/reads_lines/reads_glob"
)

// moduleFiles are the files at a tree's root that every closure holds by name, so no root package owns them.
var moduleFiles = map[string]bool{"go.mod": true, "go.sum": true, "go.work": true, "go.work.sum": true}

// A readsKind is what a reads line's path is: a glob read for its content, a list, a glob of paths read by name alone,
// or a generated.json whose entries bound the reads.
type readsKind int

const (
	readsGlob readsKind = iota
	readsListed
	readsPaths
	readsGenerated
)

// A readsLine is one reads line of an executors.txt: the package directory it names, its path, what the path is, and
// whether it is the guard-only line of that reads line (reads_lines.GuardOnlyWord) rather than the reads line itself.
type readsLine struct {
	directory string
	path      string
	kind      readsKind
	guardOnly bool
}

// A readsMark is the path and kind of a reads line a guard-only line marks.
type readsMark struct {
	path string
	kind readsKind
}

// A readsEntry is one package directory's reads lines in one executors.txt, in the file's order, the reads lines its
// guard-only lines mark, or the error of its first line the grammar refuses, which ends its reads.
type readsEntry struct {
	patterns     []string
	lists        []string
	names        []string
	generated    []string
	guardOnly    map[readsMark]bool
	grammarError error
}

// readsLineOf is one line of an executors.txt by the reads grammar, false for a line that is neither a reads line nor
// a guard-only line: `reads <package> <glob>`, `reads <package> <list> listed`, `reads <package> <glob> paths` and
// `reads <package> <list> generated`, and the same four with reads_lines.GuardOnlyWord for reads. A fourth word that is
// none of these, or a fifth, is the line's error. Its reads lines are the reading of Loom's planner/reads.go and
// run.py's cover(), so a line this reader doesn't know is never keyed as content; the planner skips a guard-only line,
// as it skips every line whose first word isn't reads.
func readsLineOf(source string, text string) (readsLine, bool, error) {
	fields := strings.Fields(text)
	if len(fields) < 3 || fields[0] != "reads" && fields[0] != reads_lines.GuardOnlyWord {
		return readsLine{}, false, nil
	}
	line := readsLine{directory: fields[1], path: fields[2], guardOnly: fields[0] == reads_lines.GuardOnlyWord}
	switch {
	case len(fields) == 3:
		line.kind = readsGlob
	case len(fields) == 4 && fields[3] == "listed":
		line.kind = readsListed
	case len(fields) == 4 && fields[3] == "paths":
		line.kind = readsPaths
	case len(fields) == 4 && fields[3] == "generated":
		line.kind = readsGenerated
	default:
		return line, true, fmt.Errorf(
			"%s: a %s line for %s that isn't `%s <package> <glob>` with listed, paths or generated after it: %q",
			source,
			fields[0],
			fields[1],
			fields[0],
			text,
		)
	}
	return line, true, nil
}

// readsEntries are every package directory's reads lines of one executors.txt's content. A line the grammar refuses is
// its directory's error and ends that directory's reads; another directory's lines read on.
func readsEntries(source string, content []byte) (map[string]readsEntry, error) {
	byDirectory := map[string]readsEntry{}
	scanner := bufio.NewScanner(bytes.NewReader(content))
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line, isReads, lineError := readsLineOf(source, scanner.Text())
		if !isReads {
			continue
		}
		entry := byDirectory[line.directory]
		if entry.grammarError != nil {
			continue
		}
		switch {
		case lineError != nil:
			entry = readsEntry{grammarError: lineError}
		case line.guardOnly:
			if entry.guardOnly == nil {
				entry.guardOnly = map[readsMark]bool{}
			}
			entry.guardOnly[readsMark{path: line.path, kind: line.kind}] = true
		case line.kind == readsListed:
			entry.lists = append(entry.lists, line.path)
		case line.kind == readsPaths:
			entry.names = append(entry.names, line.path)
		case line.kind == readsGenerated:
			entry.generated = append(entry.generated, line.path)
		default:
			entry.patterns = append(entry.patterns, line.path)
		}
		byDirectory[line.directory] = entry
	}
	if scanError := scanner.Err(); scanError != nil {
		return nil, scanError
	}
	return byDirectory, nil
}

// within is the range of sorted files that start with prefix.
func within(files []string, prefix string) []string {
	start, _ := slices.BinarySearch(files, prefix)
	end := start
	for end < len(files) && strings.HasPrefix(files[end], prefix) {
		end++
	}
	return files[start:end]
}

// matchTracked is the sorted tracked paths files that an executors.txt glob matches: a * spans directories, as the
// gate's readers match it (reads_glob.Match). Only a path that starts with what the glob says literally can match it, so
// only that range of files is tried.
func matchTracked(files []string, glob string) []string {
	literal := glob
	if end := strings.IndexAny(glob, "*?[\\"); end >= 0 {
		literal = glob[:end]
	}
	matched := []string{}
	for _, file := range within(files, literal) {
		if reads_glob.Match(glob, file) {
			matched = append(matched, file)
		}
	}
	return matched
}

// ownedFiles are the tree's tracked files by the package directory each is nearest, each file's name in its package
// left out when the listing holds it, since a listed file is the closure's and never counted twice. A package's own
// files are what its tests read beside it by relative path (its testdata, a fixture, a script), and executors.txt says
// a path in a Go package, below it with no nearer package, is that package's to test. The packages are the main
// module's as go list ./... lists them, so a directory holding only ignored Go files, or none, is no package and its
// files are the nearest package's above it. The root package owns only the files directly in it, and none of the module
// files, which every closure names. A gitlinked submodule's files aren't the tree's tracked paths, so none is anyone's:
// its commit keys it.
func (keyer *Keyer) ownedFiles() (map[string][]string, error) {
	keyer.mutex.Lock()
	held := keyer.owned
	keyer.mutex.Unlock()
	if held != nil {
		return held, nil
	}
	packages := map[string]map[string]bool{}
	for _, listed := range keyer.listing.ordered {
		inModule := listed.ImportPath == keyer.listing.module ||
			strings.HasPrefix(listed.ImportPath, keyer.listing.module+"/")
		if listed.Directory == "" || !inModule || listed.ForTest != "" || strings.ContainsAny(listed.ImportPath, " ") ||
			strings.HasSuffix(listed.ImportPath, ".test") {
			continue
		}
		relative, inside, relativeError := keyer.tree.Relative(listed.Directory + string(filepath.Separator) + "x")
		if relativeError != nil {
			return nil, fmt.Errorf("package %s's directory: %w", listed.ImportPath, relativeError)
		}
		if !inside {
			continue
		}
		names := map[string]bool{}
		for _, group := range [][]string{
			listed.GoFiles,
			listed.CgoFiles,
			listed.CFiles,
			listed.CxxFiles,
			listed.HFiles,
			listed.SFiles,
			listed.SysoFiles,
			listed.EmbedFiles,
			listed.TestGoFiles,
			listed.XTestGoFiles,
			listed.TestEmbedFiles,
			listed.XTestEmbedFiles,
		} {
			for _, name := range group {
				names[filepath.ToSlash(name)] = true
			}
		}
		packages[path.Dir(relative)] = names
	}
	isPackage := func(directory string) (bool, error) {
		_, listed := packages[directory]
		return listed, nil
	}
	owned := map[string][]string{}
	for _, file := range keyer.tree.Paths() {
		directory, found, nearestError := reads_lines.NearestPackage(path.Dir(file), isPackage)
		if nearestError != nil {
			return nil, nearestError
		}
		if !found {
			continue
		}
		name := file
		if directory != "." {
			name = strings.TrimPrefix(file, directory+"/")
		}
		if packages[directory][name] || directory == "." && moduleFiles[name] {
			continue
		}
		owned[directory] = append(owned[directory], file)
	}
	keyer.mutex.Lock()
	keyer.owned = owned
	keyer.mutex.Unlock()
	return owned, nil
}

// closureDirectoryFiles are the files that sit beside the packages of a closure, each package's own files as
// ownedFiles gives them: its testdata, a fixture, a script, whatever its code reads at run time by a path it builds.
// go list names a dependency's compiled and embedded files and none of these, so a unit that imports a package holds
// them only here. A package outside the tree, or the standard library, has no files in the tree and adds none. The
// result is each file once, in no order. The module graph's own files among them (graphFiles) are left out when
// withoutModuleFiles, which a key holding its modules by their entries says: the entries hold what those files say of
// the modules the build reaches, and one a nested module's package sits beside would otherwise key its module whole. A
// go.mod or go.sum that is no part of the graph, a fixture's at any depth, stays in the key.
func (keyer *Keyer) closureDirectoryFiles(held *packageClosure, withoutModuleFiles bool) ([]string, error) {
	owned, ownedError := keyer.ownedFiles()
	if ownedError != nil {
		return nil, ownedError
	}
	graph := keyer.graphFiles()
	seen := map[string]bool{}
	files := []string{}
	for _, listed := range held.packages {
		if !listed.contributes() {
			continue
		}
		relative, inside, relativeError := keyer.tree.Relative(listed.Directory + string(filepath.Separator) + "x")
		if relativeError != nil {
			return nil, fmt.Errorf("package %s's directory: %w", listed.ImportPath, relativeError)
		}
		directory := path.Dir(relative)
		if !inside || seen[directory] {
			continue
		}
		seen[directory] = true
		for _, file := range owned[directory] {
			if !withoutModuleFiles || !moduleFiles[path.Base(file)] || !graph[file] {
				files = append(files, file)
			}
		}
	}
	return files, nil
}

// InventoriedCompilers are the compiler packages task #0g4eykb's inventory read: for each, its non-test code's run-time
// path opens, and no open of a tracked path one of its guard-only lines names. A consumer of one of these leaves its
// guard-only lines out of its key (declaredReads); a consumer of any other compiler keeps every one of that compiler's
// reads lines. A change to the list changes keys, as a change to how they are made does.
var InventoriedCompilers = []string{
	"go/command/adamic",
	"go/compiler/ir",
	"go/compiler/javascript",
	"go/compiler/load",
	"go/compiler/lower",
	"go/compiler/native",
	"go/compiler/native_runtime",
	"go/internal/flow",
}

// ConsumersKeepingEveryLine are the packages that keep every reads line of each compiler they use, the guard-only ones
// with them, since they can't declare for themselves what they read through those lines alone.
// go/internal/apple/generate is one: its lines come from comments in its own test files, a change under
// go/internal/apple lands only with a Mac's record, and a pull request can't bring one yet (#4vs808e). A package on the
// list reruns more than it has to and never less, and it comes off once its own lines are in.
var ConsumersKeepingEveryLine = []string{
	"go/internal/apple/generate",
}

// declaredReads are the tracked paths a package's tests read outside their closure, and the tracked paths they read by
// name alone. The reads are the package's own files, every path a reads line of an executors.txt names for it (a glob's
// matches, a list's own path and each path the list names, a generated list's bound), the base's lines first and then
// the candidate's: a candidate's lines only add, so a change can declare its own reads and never hide one. The names
// are the matches of a `paths` line that aren't also read, held by name alone: a test that reads which paths exist and
// never what they hold, so only an added, deleted or renamed path, or one that turns into another kind of file, moves
// it. A submodule a `paths` line matches is a read, held at its commit: the names beneath it are its commit's to say.
// joined says the reads are a consumer's of directory as its compiler, which leaves out each line the compiler's guard
// tests alone declare (unjoined); the package's own unit reads every line.
func (keyer *Keyer) declaredReads(directory string, joined bool) ([]string, []string, error) {
	reads, names, _, declaredError := keyer.declaredPart(directory, joined)
	return reads, names, declaredError
}

// declaredPart is declaredReads with what it holds as sets (SetMatcher): the globs of the reads lines it keeps, content
// and paths alike, and the directories its generated lists hold every file under.
func (keyer *Keyer) declaredPart(directory string, joined bool) ([]string, []string, SetMatcher, error) {
	files := keyer.tree.Paths()
	patterns, lists, nameGlobs, generatedLists := []string{}, []string{}, []string{}, []string{}
	kept := func(paths []string, kind readsKind) []string {
		var held []string
		for _, each := range paths {
			if !joined || !keyer.unjoined(directory, readsMark{path: each, kind: kind}) {
				held = append(held, each)
			}
		}
		return held
	}
	for _, source := range keyer.executors {
		entry := source.entries[directory]
		if entry.grammarError != nil {
			return nil, nil, SetMatcher{}, entry.grammarError
		}
		patterns = append(patterns, kept(entry.patterns, readsGlob)...)
		lists = append(lists, kept(entry.lists, readsListed)...)
		nameGlobs = append(nameGlobs, kept(entry.names, readsPaths)...)
		generatedLists = append(generatedLists, kept(entry.generated, readsGenerated)...)
	}
	read := map[string]bool{}
	owned, ownedError := keyer.ownedFiles()
	if ownedError != nil {
		return nil, nil, SetMatcher{}, ownedError
	}
	for _, file := range owned[directory] {
		read[file] = true
	}
	sets := SetMatcher{}
	// A generated line's list bounds the reads: the list, each path it names and every file under each under, or the
	// whole tree when the list can't be read as the reader knows it.
	for _, list := range generatedLists {
		bounded, unders, whole := keyer.generatedPart(list, files)
		if whole {
			patterns = append(patterns, "*")
			continue
		}
		for _, file := range bounded {
			read[file] = true
		}
		sets.Unders = appendNew(sets.Unders, unders)
	}
	for _, pattern := range patterns {
		for _, file := range matchTracked(files, pattern) {
			read[file] = true
		}
	}
	// A listed line's list and every path it names, each exactly as written.
	for _, list := range lists {
		listed, listedError := keyer.listedPaths(list)
		if listedError != nil {
			return nil, nil, SetMatcher{}, listedError
		}
		for _, file := range append([]string{list}, listed...) {
			if _, tracked := slices.BinarySearch(files, file); tracked {
				read[file] = true
			}
		}
	}
	named := map[string]bool{}
	for _, glob := range nameGlobs {
		for _, file := range matchTracked(files, glob) {
			if _, isGitlink := keyer.tree.Gitlinks()[file]; isGitlink {
				read[file] = true
			} else if !read[file] {
				named[file] = true
			}
		}
	}
	reads := make([]string, 0, len(read))
	for file := range read {
		reads = append(reads, file)
	}
	slices.Sort(reads)
	names := make([]string, 0, len(named))
	for file := range named {
		names = append(names, file)
	}
	slices.Sort(names)
	sets.Globs = appendNew(appendNew(nil, patterns), nameGlobs)
	return reads, names, sets, nil
}

// unjoined says a compiler's reads line of mark leaves its consumers' keys: the compiler is one InventoriedCompilers
// names, and every executors.txt the keyer reads, the base's and the candidate's, holds the line's guard-only line. A
// mark the candidate adds alone, or a base's mark the candidate drops, keeps the line joined, so a change can't take a
// read out of its own key by a mark.
func (keyer *Keyer) unjoined(directory string, mark readsMark) bool {
	if !keyer.inventoried[directory] || len(keyer.executors) == 0 {
		return false
	}
	for _, source := range keyer.executors {
		if !source.entries[directory].guardOnly[mark] {
			return false
		}
	}
	return true
}

// generatedList is a generated.json as the gate's generated test decodes it, strictly, so a field this reader doesn't
// know reads the whole tree, never a narrower bound.
type generatedList struct {
	MaximumFiles int `json:"maxFiles"`
	Files        []struct {
		Path         string   `json:"path"`
		Under        string   `json:"under"`
		Suffix       string   `json:"suffix"`
		Command      []string `json:"command"`
		MaximumBytes int64    `json:"maxBytes"`
	} `json:"files"`
}

// generatedReads are the tracked paths a test that walks a generated.json's entries reads, read from the tree's copy of
// the list. They are the list itself; each path it names, when tracked, so an absent path enters the key the moment it
// appears; and every tracked file under each under, by content, whatever its suffix, so an add, a delete and an under
// emptied of its suffix files each move the key. This over-keys what the test depends on (names, types and sizes), and
// never under-keys it. whole is true when the list can't be read as the reader knows it: missing or untracked, not
// strict JSON of generatedList's shape, an entry naming both a path and an under or neither, a path that isn't clean
// inside the tree, or an under that isn't a clean directory ending in a slash. Then the caller keys the whole tree,
// never narrower on a doubt.
func (keyer *Keyer) generatedReads(list string, files []string) (reads []string, whole bool) {
	reads, _, whole = keyer.generatedPart(list, files)
	return reads, whole
}

// generatedPart is generatedReads with the unders the list names, each a directory ending in a slash that it holds
// every file under (SetMatcher.Unders).
func (keyer *Keyer) generatedPart(list string, files []string) (reads []string, unders []string, whole bool) {
	if _, tracked := slices.BinarySearch(files, list); !tracked {
		return nil, nil, true
	}
	content, readError := os.ReadFile(filepath.Join(keyer.tree.Root(), filepath.FromSlash(list)))
	if readError != nil {
		return nil, nil, true
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	var declared generatedList
	if decoder.Decode(&declared) != nil || decoder.More() {
		return nil, nil, true
	}
	clean := func(name string) bool {
		return name != "" &&
			path.Clean(name) == name &&
			!path.IsAbs(name) &&
			name != ".." &&
			!strings.HasPrefix(name, "../")
	}
	read := map[string]bool{list: true}
	for _, entry := range declared.Files {
		switch {
		case (entry.Path == "") == (entry.Under == ""):
			return nil, nil, true
		case entry.Path != "":
			if !clean(entry.Path) {
				return nil, nil, true
			}
			if _, tracked := slices.BinarySearch(files, entry.Path); tracked {
				read[entry.Path] = true
			}
		default:
			if !strings.HasSuffix(entry.Under, "/") ||
				entry.Under == "./" ||
				!clean(strings.TrimSuffix(entry.Under, "/")) {
				return nil, nil, true
			}
			for _, file := range within(files, entry.Under) {
				read[file] = true
			}
			unders = append(unders, entry.Under)
		}
	}
	reads = make([]string, 0, len(read))
	for file := range read {
		reads = append(reads, file)
	}
	slices.Sort(reads)
	return reads, unders, false
}

// listedPaths are the paths a reads list names in the tree, one a line, a # line a comment. A list the tree doesn't
// hold names none, so a change that deletes it moves the key by the list alone.
func (keyer *Keyer) listedPaths(list string) ([]string, error) {
	content, readError := os.ReadFile(filepath.Join(keyer.tree.Root(), filepath.FromSlash(list)))
	if os.IsNotExist(readError) {
		return nil, nil
	}
	if readError != nil {
		return nil, readError
	}
	paths := []string{}
	for _, line := range strings.Split(string(content), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			paths = append(paths, line)
		}
	}
	return paths, nil
}

// nameValue is a named path's value in a unit's reads: the path is held by its name and git's mode for it, not its
// content. A listing and a stat both say what a path is, so a file that turns into a link moves the key.
func (keyer *Keyer) nameValue(name string) (string, error) {
	entry, tracked := keyer.tree.entries[name]
	if !tracked {
		return "", fmt.Errorf("%s is held by name and the tree doesn't track it", name)
	}
	return "name " + entry.mode, nil
}

// readSet is the paths a package directory's key reads: the files it reads by content, sorted, and the paths it holds
// by name alone, sorted. They are its declared reads, each declared compiler's closure files (compilerFiles) and the
// files beside each package of its own closure (closureFiles), each file once; and what its declared reads hold as
// sets (declaredPart).
func (keyer *Keyer) readSet(
	directory string,
	compilerFiles []string,
	closureFiles []string,
) ([]string, []string, SetMatcher, error) {
	declared, names, sets, declaredError := keyer.declaredPart(directory, false)
	if declaredError != nil {
		return nil, nil, SetMatcher{}, declaredError
	}
	read := map[string]bool{}
	for _, file := range declared {
		read[file] = true
	}
	for _, file := range compilerFiles {
		read[file] = true
	}
	for _, file := range closureFiles {
		read[file] = true
	}
	return slices.Sorted(maps.Keys(read)), names, sets, nil
}

// readSetWithCompilers is readSet with what each declared compiler adds to a unit's reads beyond the source files of
// its closure: the compiler's own declared reads, each reads line but those its guard tests alone declare (unjoined),
// which no run of the compiler makes, and which a package of ConsumersKeepingEveryLine keeps all the same, and the
// files beside each package of its closure (closureDirectoryFiles). The compiler's own files stay among its reads, its
// guard tests' fixtures with them. A unit that builds or runs a compiler reads what the compiler reads, so a change to
// a compiler's joined reads line, its testdata or a fixture beside a package it links moves the units that declare it.
// withoutModuleFiles is closureDirectoryFiles', said once for the unit's closure and each compiler's. A name a compiler
// holds by name alone that the unit reads by content stays content. Its sets are the unit's declared reads' and those
// of each compiler's joined lines.
func (keyer *Keyer) readSetWithCompilers(
	directory string,
	compilerFiles []string,
	closureFiles []string,
	compilerClosures map[string]*packageClosure,
	withoutModuleFiles bool,
) ([]string, []string, SetMatcher, error) {
	reads := slices.Clone(compilerFiles)
	var compilerNames []string
	compilerSets := SetMatcher{}
	for _, compiler := range slices.Sorted(maps.Keys(compilerClosures)) {
		compilerDirectory, directoryError := keyer.directoryOf(compiler)
		if directoryError != nil {
			return nil, nil, SetMatcher{}, fmt.Errorf("its compiler %s: %w", compiler, directoryError)
		}
		declared, names, declaredSets, declaredError := keyer.declaredPart(compilerDirectory,
			!keyer.keepsEveryLine[directory])
		if declaredError != nil {
			return nil, nil, SetMatcher{}, fmt.Errorf("its compiler %s: %w", compiler, declaredError)
		}
		beside, besideError := keyer.closureDirectoryFiles(compilerClosures[compiler], withoutModuleFiles)
		if besideError != nil {
			return nil, nil, SetMatcher{}, fmt.Errorf("its compiler %s: %w", compiler, besideError)
		}
		reads = append(reads, declared...)
		reads = append(reads, beside...)
		compilerNames = append(compilerNames, names...)
		compilerSets.Add(declaredSets)
	}
	files, names, sets, readSetError := keyer.readSet(directory, reads, closureFiles)
	if readSetError != nil {
		return nil, nil, SetMatcher{}, readSetError
	}
	sets.Add(compilerSets)
	held := map[string]bool{}
	for _, file := range files {
		held[file] = true
	}
	for _, name := range names {
		held[name] = true
	}
	for _, name := range compilerNames {
		if !held[name] {
			held[name] = true
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return files, names, sets, nil
}

// readsPart is the reads part of a unit's key from its read set: its hash (readsHash), the matcher of the files it
// holds by content, and the paths it holds by name alone, sorted.
func (keyer *Keyer) readsPart(files []string, names []string) (string, PathMatcher, []string, error) {
	hash, hashError := keyer.readsHash(files, names)
	if hashError != nil {
		return "", PathMatcher{}, nil, hashError
	}
	return hash, partMatcher("reads", files), slices.Sorted(slices.Values(names)), nil
}

// readsOf is the hash of a package directory's reads (readSet), as readsHash makes it.
func (keyer *Keyer) readsOf(directory string, compilerFiles []string, closureFiles []string) (string, error) {
	files, names, _, readSetError := keyer.readSet(directory, compilerFiles, closureFiles)
	if readSetError != nil {
		return "", readSetError
	}
	return keyer.readsHash(files, names)
}

// readsHash is the hash of a read set's files and names, each file read by its value or, for a submodule, by its pinned
// commit, and each name by its name and mode (nameValue), all in path order.
func (keyer *Keyer) readsHash(files []string, names []string) (string, error) {
	pairs := make([][2]string, 0, len(files)+len(names))
	for _, file := range files {
		if commit, isGitlink := keyer.tree.Gitlinks()[file]; isGitlink {
			pairs = append(pairs, [2]string{file, "gitlink " + commit})
			continue
		}
		value, valueError := keyer.tree.PathValue(file)
		if valueError != nil {
			return "", fmt.Errorf("read %s: %w", file, valueError)
		}
		pairs = append(pairs, [2]string{file, value})
	}
	for _, name := range names {
		value, valueError := keyer.nameValue(name)
		if valueError != nil {
			return "", valueError
		}
		pairs = append(pairs, [2]string{name, value})
	}
	slices.SortStableFunc(
		pairs,
		func(first [2]string, second [2]string) int { return strings.Compare(first[0], second[0]) },
	)
	return pairsHash(pairs)
}
