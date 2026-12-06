// Package renames lists every tracked text that still names a path a change moved, all in one listing.
//
// A change that moves folders or files leaves readers behind that no compiler sees: scripts, JSON maps, prose, and the
// string literals mutant tests plant their edits by. Wave 1 of zero's folder renames (e51f1e4dce) moved 24 Go packages
// by codemod, and its readers took a hand pass of 248 files (7ed7a7e9c9), with more found later, one red at a time.
// This reads the moves from the change itself, never from a declared map, so a move made by hand is found the same
// way as one a codemod made, and it names every line that still spells an old path in one run.
//
// A move is derived from the base and candidate trees as git holds them: a file that left one path and arrived at
// another, paired by three rules in order of trust (renamedFiles). A folder move is what a pair's paths differ by once
// their common end is taken off, kept only when the old folder is gone from the candidate and every pair agrees on
// where it went. A moved Go package's old name is the package clause in its old folder in the base, and its new name
// the clause in its new folder in the candidate.
package renames

import (
	"errors"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/system-inc/adamic/command/steward/records"
)

// Kind says which spelling of a move a hit names.
type Kind string

const (
	// KindPath is the old path of a file that moved on its own, not with its folder.
	KindPath Kind = "Path"
	// KindFolder is a moved folder's old path, naming the folder or anything under it.
	KindFolder Kind = "Folder"
	// KindImportPath is a moved folder's old Go import path: its module's path and its old folder.
	KindImportPath Kind = "ImportPath"
	// KindTestAnchor is a renamed Go package's old name and a dot inside a string literal of a _test.go file, the
	// shape a mutant test's anchor takes when it plants an edit by matching source text (first_link_refusals_test.go).
	KindTestAnchor Kind = "TestAnchor"
)

// Move is one path the change moved: a file that moved on its own, or a folder whose files all moved together.
type Move struct {
	Old string
	New string
	// Folder says Old names a folder, so a text naming anything under it names the move.
	Folder bool
	// Pairing is the most trusted rule among the pairs that show the move.
	Pairing Pairing
}

// Pairing says which rule paired a file that left one path with the file that arrived at another.
type Pairing string

const (
	// PairingExact is the same blob at both paths.
	PairingExact Pairing = "Exact"
	// PairingFolder is a folder that vanished, every file name it held reappearing together in exactly one new folder.
	PairingFolder Pairing = "Folder"
	// PairingSimilar is git's own rename detection, by similar content.
	PairingSimilar Pairing = "Similar"
)

// pairingTrust orders the pairings, most trusted first.
var pairingTrust = []Pairing{PairingExact, PairingFolder, PairingSimilar}

// PackageRename is a moved Go package whose package clause changed with its folder.
type PackageRename struct {
	// Folder is the package's folder in the base.
	Folder string
	Old    string
	New    string
}

// Listing is everything one base and candidate say about the candidate's moves.
type Listing struct {
	// Moves are sorted by their old path.
	Moves    []Move
	Packages []PackageRename
	// Hits are every line of the candidate's text, records aside, that names an old spelling, sorted by file, line,
	// old and new.
	Hits []Hit
	// RecordHits are the hits in dated records (records.RecordShapes), which are not findings: a record keeps naming
	// the paths of its day.
	RecordHits []Hit
}

// spelling is one text that names a move, and what it names now.
type spelling struct {
	oldText string
	newText string
	kind    Kind
}

// renamed is one file that left the base at oldPath and arrived in the candidate at newPath.
type renamed struct {
	oldPath string
	newPath string
	pairing Pairing
}

// tree is one commit's tracked paths, and the files each folder holds directly.
type tree struct {
	commit  string
	paths   map[string]bool
	folders map[string]bool
	files   map[string][]string
}

// List derives the moves between base and candidate, revisions as git reads them, and lists every hit in the
// candidate's text files.
func List(git Git, base string, candidate string) (Listing, error) {
	baseTree, baseError := readTree(git, base)
	if baseError != nil {
		return Listing{}, baseError
	}
	candidateTree, candidateError := readTree(git, candidate)
	if candidateError != nil {
		return Listing{}, candidateError
	}
	pairs, renamedError := renamedFiles(git, baseTree, candidateTree)
	if renamedError != nil {
		return Listing{}, renamedError
	}
	moves := derivedMoves(pairs, candidateTree)
	packages, packagesError := renamedPackages(git, moves, baseTree, candidateTree)
	if packagesError != nil {
		return Listing{}, packagesError
	}
	importPaths, importPathsError := importPathSpellings(git, moves, baseTree, candidateTree)
	if importPathsError != nil {
		return Listing{}, importPathsError
	}
	spellings := slices.Concat(moveSpellings(moves), importPaths)
	spellings = append(spellings, anchorSpellings(packages)...)
	hits, recordHits, hitsError := hitsIn(git, candidateTree.commit, spellings)
	if hitsError != nil {
		return Listing{}, hitsError
	}
	return Listing{Moves: moves, Packages: packages, Hits: hits, RecordHits: recordHits}, nil
}

// readTree resolves revision to its commit and lists the paths its tree tracks.
func readTree(git Git, revision string) (tree, error) {
	if strings.HasPrefix(revision, "-") {
		return tree{}, fmt.Errorf("%q is no revision: it would read as an option", revision)
	}
	resolved, resolveError := git(nil, "rev-parse", "--verify", revision+"^{commit}")
	if resolveError != nil {
		return tree{}, fmt.Errorf("resolving %s: %w", revision, resolveError)
	}
	commit := strings.TrimSpace(string(resolved))
	names, listError := git(nil, "ls-tree", "-r", "-z", "--name-only", commit)
	if listError != nil {
		return tree{}, fmt.Errorf("listing %s: %w", revision, listError)
	}
	read := tree{commit: commit, paths: map[string]bool{}, folders: map[string]bool{}, files: map[string][]string{}}
	for _, each := range strings.Split(string(names), "\x00") {
		if each == "" {
			continue
		}
		read.paths[each] = true
		folder := parentFolder(each)
		read.files[folder] = append(read.files[folder], each)
		for ; folder != "" && !read.folders[folder]; folder = parentFolder(folder) {
			read.folders[folder] = true
		}
	}
	return read, nil
}

// parentFolder is the folder that holds a path, "" for the tree's root.
func parentFolder(each string) string {
	folder := path.Dir(each)
	if folder == "." {
		return ""
	}
	return folder
}

// renamedFiles answers every file that left the base at one path and arrived in the candidate at another, paired by
// these rules in turn, each over the files the rules before it left unpaired:
//
//  1. Exact: the same blob left one path and arrived at another. When one blob left or arrived at several paths
//     (identical fixtures, say), a deleted and an added path pair only when each is the other's one closest path, the
//     one sharing the most trailing segments with it; a tie pairs nothing.
//  2. Folder: a folder that vanished, every file name it held reappearing together in exactly one folder new to the
//     candidate, which no other vanished folder claims; each name pairs with its namesake. Ties pair nothing.
//  3. Similar: git's own rename detection, then the folder rule once more over what is left, so a folder whose one
//     file shared its name with a file git paired elsewhere still moves.
//
// This is wider than the exact rule Adamic Loom holds an allow line to, on purpose. An allow line grants a permission,
// so a wrong pair would loosen a check; this listing only adds findings, so a wrong pair can only name a line that
// needn't change, while exact pairing alone saw 7 of wave 1's 25 folder moves: a codemod that renames a package edits
// every Go file it moves. Keep the wider pairing here.
func renamedFiles(git Git, baseTree tree, candidateTree tree) ([]renamed, error) {
	output, diffError := git(
		nil,
		"diff-tree",
		"-r",
		"-z",
		"--no-renames",
		"--raw",
		"--no-abbrev",
		baseTree.commit,
		candidateTree.commit,
	)
	if diffError != nil {
		return nil, fmt.Errorf("reading the moves from %s to %s: %w", baseTree.commit, candidateTree.commit, diffError)
	}
	trimmed := strings.TrimSuffix(string(output), "\x00")
	if trimmed == "" {
		return nil, nil
	}
	fields := strings.Split(trimmed, "\x00")
	if len(fields)%2 != 0 {
		return nil, fmt.Errorf(
			"git diff-tree from %s to %s answered a record it cut short at %q",
			baseTree.commit,
			candidateTree.commit,
			fields[len(fields)-1],
		)
	}
	deletedByBlob := map[string][]string{}
	addedByBlob := map[string][]string{}
	unpaired := pairsLeft{deleted: map[string]bool{}, added: map[string]bool{}}
	for index := 0; index < len(fields); index += 2 {
		// A raw record: `:<old mode> <new mode> <old blob> <new blob> <status>`, then its path.
		record := strings.Fields(strings.TrimPrefix(fields[index], ":"))
		if len(record) != 5 {
			return nil, fmt.Errorf(
				"git diff-tree from %s to %s answered a record it doesn't read: %q",
				baseTree.commit,
				candidateTree.commit,
				fields[index],
			)
		}
		file := fields[index+1]
		switch {
		case record[4] == "D" && record[0] != "160000":
			deletedByBlob[record[2]] = append(deletedByBlob[record[2]], file)
			unpaired.deleted[file] = true
		case record[4] == "A" && record[1] != "160000":
			addedByBlob[record[3]] = append(addedByBlob[record[3]], file)
			unpaired.added[file] = true
		}
	}
	var pairs []renamed
	for blob, deleted := range deletedByBlob {
		pairs = append(pairs, unpaired.take(closestPairs(deleted, addedByBlob[blob]))...)
	}
	pairs = append(pairs, unpaired.take(folderPairs(unpaired, baseTree, candidateTree))...)
	similar, similarError := similarPairs(git, baseTree.commit, candidateTree.commit)
	if similarError != nil {
		return nil, similarError
	}
	pairs = append(pairs, unpaired.take(similar)...)
	pairs = append(pairs, unpaired.take(folderPairs(unpaired, baseTree, candidateTree))...)
	return pairs, nil
}

// folderPairs pairs the unpaired files of each vanished folder with their namesakes in the one new folder that holds
// every one of their names among its unpaired files, when no other vanished folder claims that new folder.
func folderPairs(unpaired pairsLeft, baseTree tree, candidateTree tree) []renamed {
	oldNames := map[string][]string{}
	for file := range unpaired.deleted {
		if folder := parentFolder(file); folder != "" && !candidateTree.folders[folder] {
			oldNames[folder] = append(oldNames[folder], path.Base(file))
		}
	}
	// Each file name to the new folders whose unpaired files hold it.
	newFolders := map[string]map[string]bool{}
	for file := range unpaired.added {
		if folder := parentFolder(file); folder != "" && !baseTree.folders[folder] {
			if newFolders[path.Base(file)] == nil {
				newFolders[path.Base(file)] = map[string]bool{}
			}
			newFolders[path.Base(file)][folder] = true
		}
	}
	claims := map[string][]string{}
	for oldFolder, names := range oldNames {
		var holding []string
		for folder := range newFolders[names[0]] {
			if !slices.ContainsFunc(names, func(name string) bool { return !newFolders[name][folder] }) {
				holding = append(holding, folder)
			}
		}
		if len(holding) == 1 {
			claims[holding[0]] = append(claims[holding[0]], oldFolder)
		}
	}
	var pairs []renamed
	for newFolder, oldFolders := range claims {
		if len(oldFolders) != 1 {
			continue
		}
		for _, name := range oldNames[oldFolders[0]] {
			pairs = append(
				pairs,
				renamed{oldPath: oldFolders[0] + "/" + name, newPath: newFolder + "/" + name, pairing: PairingFolder},
			)
		}
	}
	slices.SortFunc(
		pairs,
		func(first renamed, second renamed) int { return strings.Compare(first.oldPath, second.oldPath) },
	)
	return pairs
}

// similarPairs answers the renames git's own detection makes, by similar content.
func similarPairs(git Git, baseCommit string, candidateCommit string) ([]renamed, error) {
	output, diffError := git(
		nil,
		"diff-tree",
		"-r",
		"-z",
		"--find-renames",
		"-l0",
		"--name-status",
		baseCommit,
		candidateCommit,
	)
	if diffError != nil {
		return nil, fmt.Errorf("reading git's renames from %s to %s: %w", baseCommit, candidateCommit, diffError)
	}
	fields := strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00")
	var pairs []renamed
	for index := 0; index < len(fields) && fields[index] != ""; {
		if strings.HasPrefix(fields[index], "R") || strings.HasPrefix(fields[index], "C") {
			if index+2 >= len(fields) {
				return nil, fmt.Errorf(
					"git diff-tree from %s to %s answered a rename it cut short",
					baseCommit,
					candidateCommit,
				)
			}
			if strings.HasPrefix(fields[index], "R") {
				pairs = append(
					pairs,
					renamed{oldPath: fields[index+1], newPath: fields[index+2], pairing: PairingSimilar},
				)
			}
			index += 3
			continue
		}
		index += 2
	}
	return pairs, nil
}

// commonEnd counts the trailing path segments two paths share.
func commonEnd(first string, second string) int {
	firstSegments := strings.Split(first, "/")
	secondSegments := strings.Split(second, "/")
	count := 0
	for count < len(firstSegments) && count < len(secondSegments) &&
		firstSegments[len(firstSegments)-1-count] == secondSegments[len(secondSegments)-1-count] {
		count++
	}
	return count
}

// closest answers the one path among candidates that shares the most trailing segments with file, false on a tie or
// when there are none.
func closest(file string, candidates []string) (string, bool) {
	best, bestCount, tied := "", -1, false
	for _, candidate := range candidates {
		switch count := commonEnd(file, candidate); {
		case count > bestCount:
			best, bestCount, tied = candidate, count, false
		case count == bestCount:
			tied = true
		}
	}
	return best, bestCount >= 0 && !tied
}

// closestPairs pairs the paths one blob left with the paths it arrived at, each pair the other's one closest path.
func closestPairs(deleted []string, added []string) []renamed {
	var pairs []renamed
	for _, oldPath := range deleted {
		newPath, found := closest(oldPath, added)
		if !found {
			continue
		}
		if back, backFound := closest(newPath, deleted); backFound && back == oldPath {
			pairs = append(pairs, renamed{oldPath: oldPath, newPath: newPath, pairing: PairingExact})
		}
	}
	return pairs
}

// withoutCommonEnd takes off the trailing path segments two paths share, and answers what is left of each.
func withoutCommonEnd(oldPath string, newPath string) (string, string) {
	oldSegments := strings.Split(oldPath, "/")
	newSegments := strings.Split(newPath, "/")
	for len(oldSegments) > 0 && len(newSegments) > 0 &&
		oldSegments[len(oldSegments)-1] == newSegments[len(newSegments)-1] {
		oldSegments = oldSegments[:len(oldSegments)-1]
		newSegments = newSegments[:len(newSegments)-1]
	}
	return strings.Join(oldSegments, "/"), strings.Join(newSegments, "/")
}

// moreTrusted answers the more trusted of two pairings.
func moreTrusted(first Pairing, second Pairing) Pairing {
	if slices.Index(pairingTrust, second) < slices.Index(pairingTrust, first) {
		return second
	}
	return first
}

// derivedMoves answers the folder moves the pairs agree on, and each pair its folder's move doesn't already say,
// each with the most trusted pairing that shows it.
func derivedMoves(pairs []renamed, candidateTree tree) []Move {
	folderTargets := map[string]map[string]Pairing{}
	for _, pair := range pairs {
		if path.Base(pair.oldPath) != path.Base(pair.newPath) {
			continue
		}
		oldFolder, newFolder := withoutCommonEnd(pair.oldPath, pair.newPath)
		if oldFolder == "" || newFolder == "" || candidateTree.folders[oldFolder] {
			continue
		}
		if folderTargets[oldFolder] == nil {
			folderTargets[oldFolder] = map[string]Pairing{}
		}
		if shown, found := folderTargets[oldFolder][newFolder]; found {
			folderTargets[oldFolder][newFolder] = moreTrusted(shown, pair.pairing)
		} else {
			folderTargets[oldFolder][newFolder] = pair.pairing
		}
	}
	folderMoves := map[string]string{}
	var moves []Move
	for oldFolder, targets := range folderTargets {
		if len(targets) != 1 {
			continue
		}
		for newFolder, pairing := range targets {
			folderMoves[oldFolder] = newFolder
			moves = append(moves, Move{Old: oldFolder, New: newFolder, Folder: true, Pairing: pairing})
		}
	}
	for _, pair := range pairs {
		if movedWithFolder(pair, folderMoves) != pair.newPath {
			moves = append(moves, Move{Old: pair.oldPath, New: pair.newPath, Pairing: pair.pairing})
		}
	}
	slices.SortFunc(moves, func(first Move, second Move) int {
		return strings.Compare(first.Old+"\x00"+first.New, second.Old+"\x00"+second.New)
	})
	return slices.Compact(moves)
}

// movedWithFolder answers where the deepest folder move that holds pair.oldPath would put it, "" when none holds it.
func movedWithFolder(pair renamed, folderMoves map[string]string) string {
	for folder := parentFolder(pair.oldPath); folder != ""; folder = parentFolder(folder) {
		if newFolder, moved := folderMoves[folder]; moved {
			return newFolder + strings.TrimPrefix(pair.oldPath, folder)
		}
	}
	return ""
}

// moveSpellings are the old paths of the moves themselves.
func moveSpellings(moves []Move) []spelling {
	spellings := make([]spelling, 0, len(moves))
	for _, move := range moves {
		kind := KindPath
		if move.Folder {
			kind = KindFolder
		}
		spellings = append(spellings, spelling{oldText: move.Old, newText: move.New, kind: kind})
	}
	return spellings
}

// readBlob reads the file at a path in a commit's tree.
func readBlob(git Git, commit string, file string) ([]byte, error) {
	content, readError := git(nil, "cat-file", "blob", commit+":"+file)
	if readError != nil {
		return nil, fmt.Errorf("reading %s at %s: %w", file, commit, readError)
	}
	return content, nil
}

// moduleOf answers the Go module that holds folder in a tree: its path, and the folder its go.mod sits in. found is
// false when no go.mod at or above the folder names a module.
func moduleOf(
	git Git,
	read tree,
	folder string,
) (modulePath string, moduleFolder string, found bool, moduleError error) {
	for directory := folder; ; directory = parentFolder(directory) {
		file := path.Join(directory, "go.mod")
		if read.paths[file] {
			content, readError := readBlob(git, read.commit, file)
			if readError != nil {
				return "", "", false, readError
			}
			for _, line := range strings.Split(string(content), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 2 && fields[0] == "module" {
					name := fields[1]
					if unquoted, unquoteError := strconv.Unquote(name); unquoteError == nil {
						name = unquoted
					}
					return name, directory, true, nil
				}
			}
			return "", "", false, nil
		}
		if directory == "" {
			return "", "", false, nil
		}
	}
}

// importPath is a folder's Go import path in the module at moduleFolder.
func importPath(modulePath string, moduleFolder string, folder string) string {
	if moduleFolder == "" {
		return modulePath + "/" + folder
	}
	return modulePath + strings.TrimPrefix(folder, moduleFolder)
}

// importPathSpellings are the old import paths of the moved folders that sit inside a Go module, in the base and in
// the candidate alike.
func importPathSpellings(git Git, moves []Move, baseTree tree, candidateTree tree) ([]spelling, error) {
	var spellings []spelling
	for _, move := range moves {
		if !move.Folder {
			continue
		}
		oldModule, oldModuleFolder, oldFound, oldError := moduleOf(git, baseTree, move.Old)
		if oldError != nil {
			return nil, oldError
		}
		newModule, newModuleFolder, newFound, newError := moduleOf(git, candidateTree, move.New)
		if newError != nil {
			return nil, newError
		}
		if !oldFound || !newFound || oldModuleFolder == move.Old || newModuleFolder == move.New {
			continue
		}
		spellings = append(spellings, spelling{
			oldText: importPath(oldModule, oldModuleFolder, move.Old),
			newText: importPath(newModule, newModuleFolder, move.New),
			kind:    KindImportPath,
		})
	}
	return spellings, nil
}

// packageName answers the package clause of the Go files a folder holds directly, its _test suffix taken off, read
// from a file that isn't a test when the folder has one. found is false when no Go file there has a clause.
func packageName(git Git, read tree, folder string) (name string, found bool, nameError error) {
	var sources []string
	for _, file := range read.files[folder] {
		if strings.HasSuffix(file, ".go") {
			sources = append(sources, file)
		}
	}
	slices.SortStableFunc(sources, func(first string, second string) int {
		firstTest, secondTest := strings.HasSuffix(first, "_test.go"), strings.HasSuffix(second, "_test.go")
		switch {
		case firstTest == secondTest:
			return strings.Compare(first, second)
		case secondTest:
			return -1
		default:
			return 1
		}
	})
	for _, file := range sources {
		content, readError := readBlob(git, read.commit, file)
		if readError != nil {
			return "", false, readError
		}
		parsed, parseError := parser.ParseFile(token.NewFileSet(), file, content, parser.PackageClauseOnly)
		if parseError != nil || parsed.Name == nil {
			continue
		}
		return strings.TrimSuffix(parsed.Name.Name, "_test"), true, nil
	}
	return "", false, nil
}

// renamedPackages answers each moved folder whose Go package clause changed with it.
func renamedPackages(git Git, moves []Move, baseTree tree, candidateTree tree) ([]PackageRename, error) {
	var packages []PackageRename
	for _, move := range moves {
		if !move.Folder {
			continue
		}
		oldName, oldFound, oldError := packageName(git, baseTree, move.Old)
		if oldError != nil {
			return nil, oldError
		}
		newName, newFound, newError := packageName(git, candidateTree, move.New)
		if newError != nil {
			return nil, newError
		}
		if oldFound && newFound && oldName != newName && oldName != "main" {
			packages = append(packages, PackageRename{Folder: move.Old, Old: oldName, New: newName})
		}
	}
	return packages, nil
}

// anchorSpellings are each renamed package's old name and a dot, as a test's anchor spells a qualified name.
func anchorSpellings(packages []PackageRename) []spelling {
	spellings := make([]spelling, 0, len(packages))
	for _, renamedPackage := range packages {
		spellings = append(
			spellings,
			spelling{oldText: renamedPackage.Old + ".", newText: renamedPackage.New + ".", kind: KindTestAnchor},
		)
	}
	return spellings
}

// grepLine is one line git grep matched: its number and its text.
type grepLine struct {
	number int
	text   string
}

// hitsIn lists every hit in the candidate's text files, those in dated records apart. git grep finds the lines that
// hold any old spelling at all; each line is then read for spellings that stand as whole path segments, and each
// _test.go file that holds an anchor's text is read whole for its string literals.
func hitsIn(git Git, candidateCommit string, spellings []spelling) (hits []Hit, recordHits []Hit, hitsError error) {
	patterns := map[string]bool{}
	for _, each := range spellings {
		patterns[each.oldText] = true
	}
	if len(patterns) == 0 {
		return nil, nil, nil
	}
	sortedPatterns := make([]string, 0, len(patterns))
	for pattern := range patterns {
		sortedPatterns = append(sortedPatterns, pattern)
	}
	slices.Sort(sortedPatterns)
	output, grepError := git([]byte(strings.Join(sortedPatterns, "\n")+"\n"),
		"grep", "-z", "-n", "-I", "-F", "--no-color", "-f", "-", candidateCommit, "--")
	if grepError != nil {
		var gitError *GitError
		if errors.As(grepError, &gitError) && gitError.ExitCode == 1 && gitError.StandardError == "" {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("searching %s for old spellings: %w", candidateCommit, grepError)
	}
	lines, parseError := grepLines(string(output), candidateCommit+":")
	if parseError != nil {
		return nil, nil, parseError
	}
	var anchors []spelling
	for _, each := range spellings {
		if each.kind == KindTestAnchor {
			anchors = append(anchors, each)
		}
	}
	files := make([]string, 0, len(lines))
	for file := range lines {
		files = append(files, file)
	}
	slices.Sort(files)
	for _, file := range files {
		var fileHits []Hit
		holdsAnchor := false
		for _, line := range lines[file] {
			fileHits = append(fileHits, lineHits(file, line, spellings)...)
			holdsAnchor = holdsAnchor ||
				slices.ContainsFunc(
					anchors,
					func(anchor spelling) bool { return strings.Contains(line.text, anchor.oldText) },
				)
		}
		if holdsAnchor && strings.HasSuffix(file, "_test.go") {
			source, readError := readBlob(git, candidateCommit, file)
			if readError != nil {
				return nil, nil, readError
			}
			fileHits = append(fileHits, anchorHits(file, source, anchors)...)
		}
		if _, isRecord := records.RecordShapeOf(file); isRecord {
			recordHits = append(recordHits, fileHits...)
		} else {
			hits = append(hits, fileHits...)
		}
	}
	return sortedHits(hits), sortedHits(recordHits), nil
}

// grepLines reads git grep -z -n's output, a record a line, `<commit>:<path>\0<line>\0<text>\n`, into each file's
// lines. The text is read to its newline, so a NUL in it beyond where git looks for binary content is kept as text.
func grepLines(output string, prefix string) (map[string][]grepLine, error) {
	lines := map[string][]grepLine{}
	unread := output
	for unread != "" {
		file, rest, fileFound := strings.Cut(unread, "\x00")
		number, rest, numberFound := strings.Cut(rest, "\x00")
		text, rest, _ := strings.Cut(rest, "\n")
		if !fileFound || !numberFound || !strings.HasPrefix(file, prefix) {
			return nil, fmt.Errorf("git grep answered a line it cut short: %q", file)
		}
		lineNumber, numberError := strconv.Atoi(number)
		if numberError != nil {
			return nil, fmt.Errorf("git grep answered line %q of %s: %w", number, file, numberError)
		}
		file = strings.TrimPrefix(file, prefix)
		lines[file] = append(lines[file], grepLine{number: lineNumber, text: text})
		unread = rest
	}
	return lines, nil
}

// isNameByte says whether a byte continues a path segment's name, so a spelling that a name byte touches is part
// of a longer name. Bytes past ASCII never do: a curly apostrophe after a path ("childguard’s") ends it.
func isNameByte(character byte) bool {
	return character == '_' || character == '-' || (character >= '0' && character <= '9') ||
		(character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
}

// wholeSegments says whether oldText, found in text from start to end, stands as whole path segments: nothing of a name
// before or after it. A slash before it is a longer path's own, such as $root/internal/x, which names it when oldText
// has two segments or more; a single segment after a slash is another folder's child of the same name
// (stage3/lane is not a top-level lane).
func wholeSegments(text string, start int, end int, oldText string) bool {
	if start > 0 {
		previous := text[start-1]
		if isNameByte(previous) || previous == '.' || (previous == '/' && !strings.Contains(oldText, "/")) {
			return false
		}
	}
	return end == len(text) || !isNameByte(text[end])
}

// insideNew says whether the text from start to end lies inside a spelling of newText, when the new path holds the old
// one (a folder moved into a child of itself).
func insideNew(text string, start int, end int, newText string) bool {
	for offset := 0; offset < len(text); {
		found := strings.Index(text[offset:], newText)
		if found < 0 {
			return false
		}
		index := offset + found
		if index <= start && end <= index+len(newText) {
			return true
		}
		offset = index + 1
	}
	return false
}

// atCommit says whether the path at start in text is read at a commit, as git show spells it: a commit's hex name of 7
// to 40 digits, standing alone, and a colon right before it (git show 4d86c305:internal/native/runtime/input.c). That
// names where the path was at that commit, which no later move changes, so it is right as written.
func atCommit(text string, start int) bool {
	if start == 0 || text[start-1] != ':' {
		return false
	}
	digits := 0
	for index := start - 2; index >= 0 && isHexDigit(text[index]); index-- {
		digits++
	}
	before := start - 2 - digits
	return digits >= 7 && digits <= 40 && (before < 0 || !isNameByte(text[before]))
}

// isHexDigit is a lowercase hexadecimal digit, as git spells a commit's name.
func isHexDigit(character byte) bool {
	return (character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')
}

// lineHits answers the hits on one line: each old path that stands there as whole path segments, the longest one
// where several overlap, so a line naming a moved file inside a moved folder is one hit, not two.
func lineHits(file string, line grepLine, spellings []spelling) []Hit {
	type occurrence struct {
		start    int
		end      int
		spelling spelling
	}
	var found []occurrence
	for _, each := range spellings {
		if each.kind == KindTestAnchor {
			continue
		}
		for offset := 0; offset < len(line.text); {
			index := strings.Index(line.text[offset:], each.oldText)
			if index < 0 {
				break
			}
			start := offset + index
			end := start + len(each.oldText)
			if wholeSegments(line.text, start, end, each.oldText) && !insideNew(line.text, start, end, each.newText) &&
				!atCommit(line.text, start) {
				found = append(found, occurrence{start: start, end: end, spelling: each})
			}
			offset = start + 1
		}
	}
	slices.SortFunc(found, func(first occurrence, second occurrence) int {
		if first.start != second.start {
			return first.start - second.start
		}
		return second.end - first.end
	})
	var hits []Hit
	coveredUntil := 0
	for _, each := range found {
		if each.start < coveredUntil {
			continue
		}
		coveredUntil = each.end
		hits = append(
			hits,
			Hit{
				File: file,
				Line: line.number,
				Old:  each.spelling.oldText,
				New:  each.spelling.newText,
				Kind: each.spelling.kind,
			},
		)
	}
	return hits
}

// anchorHits answers the anchors in a _test.go file's string literals: a renamed package's old name and a dot,
// followed by a name, with no name, slash or dot before it. A raw literal's hit is on the line it falls on.
func anchorHits(file string, source []byte, anchors []spelling) []Hit {
	fileSet := token.NewFileSet()
	tokenFile := fileSet.AddFile(file, fileSet.Base(), len(source))
	var literalScanner scanner.Scanner
	// A file that doesn't scan cleanly is still read for every literal the scanner finds.
	literalScanner.Init(tokenFile, source, nil, 0)
	var hits []Hit
	for {
		position, kind, literal := literalScanner.Scan()
		if kind == token.EOF {
			return hits
		}
		if kind != token.STRING {
			continue
		}
		value, raw, valueFound := literalValue(literal)
		if !valueFound {
			continue
		}
		line := tokenFile.Line(position)
		for _, anchor := range anchors {
			for offset := 0; offset < len(value); {
				index := strings.Index(value[offset:], anchor.oldText)
				if index < 0 {
					break
				}
				start := offset + index
				if anchorStands(value, start, start+len(anchor.oldText)) {
					hitLine := line
					if raw {
						hitLine += strings.Count(value[:start], "\n")
					}
					hits = append(
						hits,
						Hit{File: file, Line: hitLine, Old: anchor.oldText, New: anchor.newText, Kind: KindTestAnchor},
					)
				}
				offset = start + 1
			}
		}
	}
}

// literalValue answers a Go string literal's value, and whether it is raw, so its lines are the source's lines.
func literalValue(literal string) (value string, raw bool, found bool) {
	if strings.HasPrefix(literal, "`") {
		if len(literal) < 2 || !strings.HasSuffix(literal, "`") {
			return "", false, false
		}
		return strings.ReplaceAll(literal[1:len(literal)-1], "\r", ""), true, true
	}
	unquoted, unquoteError := strconv.Unquote(literal)
	if unquoteError != nil {
		return "", false, false
	}
	return unquoted, false, true
}

// anchorStands says whether an anchor found in a literal's value from start to end qualifies a name: nothing of a
// name, path or selector before it, and a name after its dot, so a sentence ending in the package's name isn't one.
func anchorStands(value string, start int, end int) bool {
	if start > 0 {
		previous, _ := utf8.DecodeLastRuneInString(value[:start])
		if previous == '_' || previous == '/' || previous == '.' || unicode.IsLetter(previous) ||
			unicode.IsDigit(previous) {
			return false
		}
	}
	next, _ := utf8.DecodeRuneInString(value[end:])
	return next == '_' || unicode.IsLetter(next)
}

// sortedHits sorts hits by file, line, old, new and kind, and keeps one of each.
func sortedHits(hits []Hit) []Hit {
	slices.SortFunc(hits, func(first Hit, second Hit) int {
		if first.File != second.File {
			return strings.Compare(first.File, second.File)
		}
		if first.Line != second.Line {
			return first.Line - second.Line
		}
		if first.Old != second.Old {
			return strings.Compare(first.Old, second.Old)
		}
		if first.New != second.New {
			return strings.Compare(first.New, second.New)
		}
		return strings.Compare(string(first.Kind), string(second.Kind))
	})
	return slices.Compact(hits)
}
