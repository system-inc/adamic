// Package records lists the files a change adds or changes that a push to Adamic's public repository could read as
// data, and says of each whether it is a real record, so the question reaches Kirk before the push and not at ahra's
// push hook, which refuses a data shape or a file over a megabyte at a path the public repository doesn't track.
//
// It reads git's objects alone, never a checkout: the commits the candidate brings that the base doesn't hold,
// intermediate ones included, since a file added and removed again still travels, as the hook reads them; the base's
// tree; and each version's size. Each listed file gets one class, tried in this order:
//
//   - MovedAlreadyPublic: every version the change carries is already in the base's tree, at another path. It sends
//     nothing the public repository doesn't hold, and the hook passes it.
//   - Generated: a generator writes it from the tree (policy.go's generatedFiles), so it is derived code whatever its
//     size or shape.
//   - Record: the hook's data shapes, or one of Adamic's declared record shapes (policy.go).
//   - Large: over LargestCodeFile and none of the above.
//
// A file is listed when its name has a data or record shape or its largest version is over LargestCodeFile, whether
// or not the base tracks its path, so a change that rewrites a record in place is named too. Each entry says whether
// the hook would refuse it, and why, as the hook judges it: the hook passes a path the public repository already
// tracks, and a file whose every version the public default branch already holds at any path.
package records

import (
	"bytes"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/safe_directory"
	"github.com/system-inc/adamic/go/compiler/toolchain"
)

// Class is what a listed file is, and so whether a public push of it sends a record.
type Class string

const (
	// MovedAlreadyPublic is a file whose every version is already in the base's tree at another path.
	MovedAlreadyPublic Class = "MovedAlreadyPublic"
	// Generated is a file a generator writes from the tree.
	Generated Class = "Generated"
	// Record is a dated record or data, by the hook's data shapes or Adamic's declared record shapes.
	Record Class = "Record"
	// Large is a file over LargestCodeFile that is none of the others.
	Large Class = "Large"
)

// Classes are every class, in the order a listing names them.
var Classes = []Class{MovedAlreadyPublic, Generated, Record, Large}

// Entry is one listed file.
type Entry struct {
	// Path is the file's path in the candidate's commits, from the repository's root.
	Path string
	// Class is what the file is.
	Class Class
	// Reason says why it is in its class: the base path that already holds its bytes, its generator, its shape, or
	// its size.
	Reason string
	// Bytes is the size of its largest version among the commits the candidate brings, as the hook measures it.
	Bytes int64
	// BaseTracks is whether the base's tree holds this path, in which case the hook passes it as the repository's own.
	BaseTracks bool
	// HookRefusal is why ahra's push hook would refuse it, as the hook says it ("a .csv file", "under exports/", "a
	// dump", "1.2 MB"), or empty when the hook passes it: a data shape or over LargestCodeFile, at a path the base
	// doesn't track, with a version the base's tree doesn't hold.
	HookRefusal string
}

// Listing is every listed file of the commits a candidate brings to a base, sorted by path.
type Listing struct {
	// Base and Candidate are the commits' full names.
	Base      string
	Candidate string
	Entries   []Entry
}

// List reads the repository at directory, a checkout or a bare repository, and lists the files the commits reachable
// from candidate and not from base add or change. base and candidate are any revisions git resolves to a commit. A
// history that can't be read whole, such as a version whose blob the repository lacks, is an error, never a shorter
// listing.
func List(directory, base, candidate string) (Listing, error) {
	listing := Listing{}
	var resolveError error
	if listing.Base, resolveError = commitName(directory, base); resolveError != nil {
		return Listing{}, resolveError
	}
	if listing.Candidate, resolveError = commitName(directory, candidate); resolveError != nil {
		return Listing{}, resolveError
	}
	versions, versionsError := changedVersions(directory, listing.Base, listing.Candidate)
	if versionsError != nil {
		return Listing{}, versionsError
	}
	baseTree, treeError := readTree(directory, listing.Base)
	if treeError != nil {
		return Listing{}, treeError
	}
	sizes, sizesError := blobSizes(directory, versions)
	if sizesError != nil {
		return Listing{}, sizesError
	}
	for filePath, blobs := range versions {
		entry := Entry{Path: filePath, BaseTracks: baseTree.paths[filePath]}
		for _, blob := range blobs {
			entry.Bytes = max(entry.Bytes, sizes[blob])
		}
		shape := dataShape(filePath)
		record := declaredRecord(filePath)
		if shape == "" && record == "" && entry.Bytes <= LargestCodeFile {
			continue
		}
		entry.Class, entry.Reason = classify(entry, blobs, baseTree, shape, record)
		entry.HookRefusal = hookRefusal(entry, shape)
		listing.Entries = append(listing.Entries, entry)
	}
	slices.SortFunc(listing.Entries, func(left, right Entry) int { return strings.Compare(left.Path, right.Path) })
	return listing, nil
}

// classify is entry's class and the reason for it. blobs are the versions the candidate's commits carry at its path,
// newest first; shape and record are its data shape and declared record shape, either empty when it has none.
func classify(entry Entry, blobs []string, baseTree tree, shape, record string) (Class, string) {
	if publicPath, moved := alreadyPublic(entry.Path, blobs, baseTree); moved {
		return MovedAlreadyPublic, "its bytes are already public at " + publicPath
	}
	if generator, generated := generatedFiles[entry.Path]; generated {
		return Generated, generator
	}
	if shape != "" {
		return Record, shape
	}
	if record != "" {
		return Record, record
	}
	return Large, "over 1 MB, and not a generated file or a record shape"
}

// hookRefusal is why ahra's push hook would refuse entry, already classified, whose data shape is shape, or empty when
// it passes it. The hook passes a path the base tracks, and a file whose every version the base's tree holds at any
// path, which is MovedAlreadyPublic: those bytes are public already. Otherwise it refuses a data shape, then a file
// over LargestCodeFile, saying the first that holds, as its refusal does.
func hookRefusal(entry Entry, shape string) string {
	switch {
	case entry.BaseTracks || entry.Class == MovedAlreadyPublic:
		return ""
	case shape != "":
		return shape
	case entry.Bytes > LargestCodeFile:
		return megabytes(entry.Bytes)
	}
	return ""
}

// alreadyPublic is a path in the base's tree that holds the newest of blobs, preferring one other than filePath, and
// whether every one of blobs is in the base's tree, so that sending them sends nothing the base doesn't hold.
func alreadyPublic(filePath string, blobs []string, baseTree tree) (string, bool) {
	for _, blob := range blobs {
		if len(baseTree.blobPaths[blob]) == 0 {
			return "", false
		}
	}
	holders := baseTree.blobPaths[blobs[0]]
	for _, holder := range holders {
		if holder != filePath {
			return holder, true
		}
	}
	return holders[0], true
}

// Counts is how many entries each class holds, and how many of those the hook would refuse.
func (listing Listing) Counts() (map[Class]int, map[Class]int) {
	counts := map[Class]int{}
	refused := map[Class]int{}
	for _, entry := range listing.Entries {
		counts[entry.Class]++
		if entry.HookRefusal != "" {
			refused[entry.Class]++
		}
	}
	return counts, refused
}

// Write writes the listing to writer: a line naming the base and candidate, a line for each class with its count and
// how many the hook would refuse, then each entry of the named classes, under its class, with its reason, size and
// what the hook does with it.
func (listing Listing) Write(writer io.Writer, named []Class) error {
	counts, refused := listing.Counts()
	refusedTotal := 0
	for _, count := range refused {
		refusedTotal += count
	}
	var text bytes.Buffer
	fmt.Fprintf(&text, "records %s..%s: %d listed, %d the push hook would refuse\n", listing.Base, listing.Candidate,
		len(listing.Entries), refusedTotal)
	for _, class := range Classes {
		fmt.Fprintf(&text, "  %-18s %d, %d the hook would refuse\n", class, counts[class], refused[class])
	}
	for _, class := range Classes {
		if !slices.Contains(named, class) || counts[class] == 0 {
			continue
		}
		fmt.Fprintf(&text, "%s:\n", class)
		for _, entry := range listing.Entries {
			if entry.Class == class {
				fmt.Fprintf(
					&text,
					"  %s: %s; %s; %s\n",
					entry.Path,
					entry.Reason,
					megabytes(entry.Bytes),
					hookNote(entry),
				)
			}
		}
	}
	_, writeError := writer.Write(text.Bytes())
	return writeError
}

// hookNote says what ahra's push hook does with entry, and why.
func hookNote(entry Entry) string {
	switch {
	case entry.HookRefusal != "":
		return "the push hook refuses it (" + entry.HookRefusal + ")"
	case entry.BaseTracks:
		return "the push hook passes it, since the base tracks this path"
	case entry.Class == MovedAlreadyPublic:
		return "the push hook passes it, since the base already holds its every version"
	default:
		return "the push hook passes it, since it has no data shape and is under 1 MB"
	}
}

// megabytes is size in mebibytes to one place, as the hook says it.
func megabytes(size int64) string {
	return strconv.FormatFloat(float64(size)/(1024*1024), 'f', 1, 64) + " MB"
}

// tree is the paths of a commit's tree and, for each blob, the paths that hold it, sorted.
type tree struct {
	paths     map[string]bool
	blobPaths map[string][]string
}

// commitName is the full name of the commit revision resolves to, or an error naming revision.
func commitName(directory, revision string) (string, error) {
	output, gitError := git(directory, "", "rev-parse", "--verify", "--quiet", "--end-of-options", revision+"^{commit}")
	if gitError != nil {
		return "", fmt.Errorf("records: %q is not a commit this repository holds: %w", revision, gitError)
	}
	return strings.TrimSpace(output), nil
}

// changedVersions is every path the commits reachable from candidate and not from base add or change, each with the
// blobs those commits give it, newest first. It reads as the hook does: each commit's own change with no renames
// found, merges against each parent, and submodules left out, since a gitlink pins a commit and sends no file.
func changedVersions(directory, base, candidate string) (map[string][]string, error) {
	output, gitError := git(directory, "", "log", "-m", "-z", "--format=", "--raw", "--no-abbrev", "--no-renames",
		"--diff-filter=AMCT", candidate, "--not", base, "--")
	if gitError != nil {
		return nil, gitError
	}
	versions := map[string][]string{}
	tokens := strings.Split(output, "\x00")
	for index := 0; index < len(tokens); index++ {
		// A raw line: ":<old mode> <new mode> <old blob> <new blob> <status>", then its path; a copy or rename then
		// names its new path after its old one.
		fields := strings.Fields(strings.TrimLeft(tokens[index], "\n"))
		if len(fields) < 5 || !strings.HasPrefix(fields[0], ":") {
			continue
		}
		pathIndex := index + 1
		if strings.HasPrefix(fields[4], "C") || strings.HasPrefix(fields[4], "R") {
			pathIndex = index + 2
		}
		if pathIndex >= len(tokens) {
			return nil, fmt.Errorf("records: git log's raw line %q names no path", tokens[index])
		}
		index = pathIndex
		if fields[1] == "160000" {
			continue
		}
		filePath := tokens[pathIndex]
		if !slices.Contains(versions[filePath], fields[3]) {
			versions[filePath] = append(versions[filePath], fields[3])
		}
	}
	return versions, nil
}

// readTree reads the whole tree of commit.
func readTree(directory, commit string) (tree, error) {
	output, gitError := git(directory, "", "ls-tree", "-r", "-z", "--full-tree", commit)
	if gitError != nil {
		return tree{}, gitError
	}
	read := tree{paths: map[string]bool{}, blobPaths: map[string][]string{}}
	for _, line := range strings.Split(output, "\x00") {
		if line == "" {
			continue
		}
		// "<mode> <type> <object>\t<path>"
		header, filePath, found := strings.Cut(line, "\t")
		fields := strings.Fields(header)
		if !found || len(fields) != 3 {
			return tree{}, fmt.Errorf("records: git ls-tree printed %q, not a tree entry", line)
		}
		if fields[1] != "blob" {
			continue
		}
		read.paths[filePath] = true
		read.blobPaths[fields[2]] = append(read.blobPaths[fields[2]], filePath)
	}
	for _, holders := range read.blobPaths {
		slices.Sort(holders)
	}
	return read, nil
}

// blobSizes is the size of every blob versions names, read in one batch.
func blobSizes(directory string, versions map[string][]string) (map[string]int64, error) {
	var names []string
	for _, blobs := range versions {
		names = append(names, blobs...)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	sizes := map[string]int64{}
	if len(names) == 0 {
		return sizes, nil
	}
	output, gitError := git(directory, strings.Join(names, "\n")+"\n", "cat-file",
		"--batch-check=%(objectname) %(objectsize)")
	if gitError != nil {
		return nil, gitError
	}
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		name, sizeText, _ := strings.Cut(line, " ")
		size, parseError := strconv.ParseInt(sizeText, 10, 64)
		if parseError != nil {
			return nil, fmt.Errorf("records: git cat-file printed %q, not a blob's size; the history isn't whole", line)
		}
		sizes[name] = size
	}
	for _, name := range names {
		if _, found := sizes[name]; !found {
			return nil, fmt.Errorf("records: git cat-file gave no size for blob %s", name)
		}
	}
	return sizes, nil
}

// git runs git in directory with Adamic's git environment, which reads no configuration but the repository's own,
// feeding it input, and is its standard output, or an error carrying its standard error. Each run names directory a
// safe one (safe_directory.Arguments), since the repository may be another account's, as Loom's history for an
// integrate job is, which steward's preflight lists.
func git(directory, input string, arguments ...string) (string, error) {
	command := toolchain.GitCommandIn(directory, slices.Concat(safe_directory.Arguments(directory), arguments)...)
	command.Stdin = strings.NewReader(input)
	var standardError bytes.Buffer
	command.Stderr = &standardError
	output, runError := command.Output()
	if runError != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(arguments, " "), runError,
			strings.TrimSpace(standardError.String()))
	}
	return string(output), nil
}
