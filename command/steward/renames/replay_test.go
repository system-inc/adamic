package renames

import (
	"bufio"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// replayRepositoryVariable names a git repository that holds zero's history, which TestReplayOfWaveOne reads.
const replayRepositoryVariable = "STEWARD_RENAMES_REPLAY_REPOSITORY"

// The commits the replay reads: wave 1 of zero's folder renames, made by cohere's folder_names codemod; the hand
// pass that respelled wave 1's text readers; and the commit that fixed six mutant anchors after the receiver pass.
const (
	waveOneCommit   = "e51f1e4dceb723e3c0e888ced637ad30736bbec6"
	textPassCommit  = "7ed7a7e9c964d6b1f0d64aadcaeecd28d69b86d2"
	anchorFixCommit = "fff7755bd9a879113be05b52cb4ac2ea549967e5"
)

// declaredMove is a line of wave 1's commit message, `<old> -> <new> (package <name>)`: the codemod's own map, which
// the replay holds the derived moves to and reads the text pass by, and which List never reads.
var declaredMove = regexp.MustCompile(`^(\S+) -> (\S+) \(package (\S+)\)$`)

// removedLine is a line the text pass took out of a file, the file as the wave 1 candidate names it.
type removedLine struct {
	file string
	text string
}

// textPassRemovals reads the text pass's patch into the lines it removed, each under the path its file has in the
// text pass's parent.
func textPassRemovals(test *testing.T, git Git) []removedLine {
	test.Helper()
	patch := runGit(test, git, nil, "diff-tree", "-r", "-p", "-U0", "--no-color", "--no-ext-diff", "--find-renames",
		textPassCommit+"^", textPassCommit)
	var removals []removedLine
	file := ""
	inHeader := false
	scanner := bufio.NewScanner(strings.NewReader(patch))
	scanner.Buffer(make([]byte, 1<<20), 1<<26)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "diff --git "):
			inHeader = true
			file = ""
		case inHeader && strings.HasPrefix(line, "--- "):
			name := strings.TrimPrefix(line, "--- ")
			if unquoted, unquoteError := strconv.Unquote(name); unquoteError == nil {
				name = unquoted
			}
			file = strings.TrimPrefix(name, "a/")
		case strings.HasPrefix(line, "@@"):
			inHeader = false
		case !inHeader && file != "" && strings.HasPrefix(line, "-"):
			removals = append(removals, removedLine{file: file, text: strings.TrimPrefix(line, "-")})
		}
	}
	if scanError := scanner.Err(); scanError != nil {
		test.Fatal(scanError)
	}
	return removals
}

// pathsBefore maps each path the text pass's parent has back to the path wave 1's candidate had for it, through the
// moves made between them (wave 2 among them). This is the replay's measure, not List's rule, so it takes git's
// similarity renames too: wave 2's codemod edited every Go file it moved.
func pathsBefore(test *testing.T, git Git) map[string]string {
	test.Helper()
	fields := strings.Split(runGit(test, git, nil, "diff-tree", "-r", "-z", "--find-renames", "-l0", "--name-status",
		waveOneCommit, textPassCommit+"^"), "\x00")
	before := map[string]string{}
	for index := 0; index+1 < len(fields); {
		if strings.HasPrefix(fields[index], "R") && index+2 < len(fields) {
			before[fields[index+2]] = fields[index+1]
			index += 3
			continue
		}
		index += 2
	}
	return before
}

// namesOldFolder answers the first declared old folder a text names, followed by nothing of a longer name, "" when it
// names none. It reads plain substrings, apart from List's own rules, so the replay is no echo of them.
func namesOldFolder(text string, oldFolders []string) string {
	for _, folder := range oldFolders {
		for offset := 0; offset < len(text); {
			index := strings.Index(text[offset:], folder)
			if index < 0 {
				break
			}
			end := offset + index + len(folder)
			if end == len(text) || !isNameByte(text[end]) {
				return folder
			}
			offset = offset + index + 1
		}
	}
	return ""
}

// anchorShape matches a package qualifier, a name, a dot and a name, inside a line that holds a quote.
var anchorShape = regexp.MustCompile(`(^|[^A-Za-z0-9_./])([a-z][a-z0-9_]*)\.[A-Za-z_]`)

// TestReplayOfWaveOne replays wave 1 of zero's folder renames, base e51f1e4dce^ and candidate e51f1e4dce. It measures
// the listing against the text pass (7ed7a7e9c9): every file it changed to replace an old folder's path, and every
// line it fixed where a _test.go file's string literal qualified a name by a renamed package. It logs what the listing
// names, what it misses, and what it adds beyond the text pass, and which pairing rule found each move. Every
// declared move must be derived and every one of those files and lines named; a miss fails the test. It reads zero's
// history, so it runs only when
// STEWARD_RENAMES_REPLAY_REPOSITORY names a repository that holds it:
//
//	STEWARD_RENAMES_REPLAY_REPOSITORY=<repository> go test -run '^TestReplayOfWaveOne$' -v ./command/steward/renames/
func TestReplayOfWaveOne(test *testing.T) {
	test.Parallel()
	repositoryDirectory := os.Getenv(replayRepositoryVariable)
	if repositoryDirectory == "" {
		test.Skipf(
			"%s names no repository that holds zero's history, so wave 1 isn't replayed",
			replayRepositoryVariable,
		)
	}
	git := CommandGit(repositoryDirectory, isolatedEnvironment(test))
	for _, commit := range []string{waveOneCommit + "^", waveOneCommit, textPassCommit, anchorFixCommit} {
		runGit(test, git, nil, "cat-file", "-e", commit+"^{commit}")
	}

	listing, listError := List(git, waveOneCommit+"^", waveOneCommit)
	if listError != nil {
		test.Fatal(listError)
	}
	test.Logf("listing: %d moves, %d renamed packages, %d hits in %d files, %d hits in records", len(listing.Moves),
		len(listing.Packages), len(listing.Hits), len(filesOf(listing.Hits)), len(listing.RecordHits))

	// The derived moves, held to the map the codemod was given.
	declared := map[string]string{}
	declaredPackages := map[string]string{}
	for _, line := range strings.Split(runGit(test, git, nil, "log", "-1", "--format=%B", waveOneCommit), "\n") {
		if match := declaredMove.FindStringSubmatch(line); match != nil {
			declared[match[1]] = match[2]
			declaredPackages[match[1]] = match[3]
		}
	}
	derived := map[string]string{}
	for _, move := range listing.Moves {
		test.Logf("move %s -> %s (folder %v, found by %s)", move.Old, move.New, move.Folder, move.Pairing)
		if move.Folder {
			derived[move.Old] = move.New
		}
	}
	for _, renamedPackage := range listing.Packages {
		test.Logf("package %s: %s -> %s", renamedPackage.Folder, renamedPackage.Old, renamedPackage.New)
	}
	oldFolders := slices.Sorted(maps.Keys(declared))
	// Longest first, so a line naming a moved child is read as the child.
	slices.SortStableFunc(oldFolders, func(first string, second string) int { return len(second) - len(first) })
	underived := 0
	for _, folder := range oldFolders {
		switch derived[folder] {
		case declared[folder]:
		case "":
			underived++
			test.Errorf("declared move not derived: %s -> %s", folder, declared[folder])
		default:
			test.Errorf("declared move %s -> %s, derived %s", folder, declared[folder], derived[folder])
		}
	}
	for folder, newFolder := range derived {
		if _, isDeclared := declared[folder]; !isDeclared {
			test.Errorf("derived folder move beyond the declared map: %s -> %s", folder, newFolder)
		}
	}
	byPairing := map[Pairing]int{}
	for _, move := range listing.Moves {
		if move.Folder {
			byPairing[move.Pairing]++
		}
	}
	test.Logf(
		"moves: %d declared, %d derived (%d by exact blobs, %d by the folder rule, %d by git's similarity), %d not",
		len(declared),
		len(derived),
		byPairing[PairingExact],
		byPairing[PairingFolder],
		byPairing[PairingSimilar],
		underived,
	)

	// The text pass's files, as wave 1's candidate names them.
	candidateTree, treeError := readTree(git, waveOneCommit)
	if treeError != nil {
		test.Fatal(treeError)
	}
	before := pathsBefore(test, git)
	removalsByFile := map[string][]string{}
	for _, removal := range textPassRemovals(test, git) {
		file := removal.file
		if earlier, moved := before[file]; moved {
			file = earlier
		}
		removalsByFile[file] = append(removalsByFile[file], removal.text)
	}
	hitsByFile := map[string][]Hit{}
	for _, hit := range listing.Hits {
		hitsByFile[hit.File] = append(hitsByFile[hit.File], hit)
	}
	recordFiles := filesOf(listing.RecordHits)

	// Each declared package's old name, its old folder's last segment, to the folder.
	oldNames := map[string]string{}
	for folder, name := range declaredPackages {
		if name != "main" {
			oldNames[folder[strings.LastIndex(folder, "/")+1:]] = folder
		}
	}
	var expected []string
	var named []string
	var missed []string
	var missedUnderived []string
	var beyondRules []string
	var absent []string
	var anchorLines int
	var anchorsNamed int
	var anchorsUnderived int
	for _, file := range slices.Sorted(maps.Keys(removalsByFile)) {
		if !candidateTree.paths[file] {
			absent = append(absent, file)
			continue
		}
		pathLine, pathDerived := "", false
		for _, text := range removalsByFile[file] {
			if folder := namesOldFolder(text, oldFolders); folder != "" {
				if pathLine == "" || !pathDerived && derived[folder] != "" {
					pathLine, pathDerived = text, derived[folder] != ""
				}
			}
		}
		if pathLine == "" {
			beyondRules = append(beyondRules, file+": "+strings.TrimSpace(removalsByFile[file][0]))
		} else {
			expected = append(expected, file)
			if len(hitsByFile[file]) > 0 {
				named = append(named, file)
			} else {
				record := ""
				if slices.Contains(recordFiles, file) {
					record = " (a record by RecordShapes)"
				}
				if pathDerived {
					missed = append(missed, file+record+": "+strings.TrimSpace(pathLine))
				} else {
					missedUnderived = append(missedUnderived, file+record+": "+strings.TrimSpace(pathLine))
				}
			}
		}
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		candidateLines := strings.Split(runGit(test, git, nil, "cat-file", "blob", waveOneCommit+":"+file), "\n")
		for _, text := range removalsByFile[file] {
			if !strings.ContainsAny(text, "\"`") || namesOldFolder(text, oldFolders) != "" {
				continue
			}
			isAnchor, anchorDerived := false, false
			for _, match := range anchorShape.FindAllStringSubmatch(text, -1) {
				if folder, renamedName := oldNames[match[2]]; renamedName {
					isAnchor = true
					anchorDerived = anchorDerived || derived[folder] != ""
				}
			}
			if !isAnchor {
				continue
			}
			anchorLines++
			lineNumber := slices.Index(candidateLines, text) + 1
			if lineNumber == 0 {
				test.Logf(
					"anchor line not in the candidate as the text pass found it: %s: %s",
					file,
					strings.TrimSpace(text),
				)
				continue
			}
			switch {
			case slices.ContainsFunc(hitsByFile[file], func(hit Hit) bool { return hit.Line == lineNumber }):
				anchorsNamed++
				test.Logf("anchor named: %s:%d: %s", file, lineNumber, strings.TrimSpace(text))
			case anchorDerived:
				test.Errorf("anchor missed: %s:%d: %s", file, lineNumber, strings.TrimSpace(text))
			default:
				anchorsUnderived++
				test.Errorf("anchor missed, its package's move not derived: %s:%d: %s", file, lineNumber,
					strings.TrimSpace(text))
			}
		}
	}
	added := []string{}
	for _, file := range slices.Sorted(maps.Keys(hitsByFile)) {
		if _, changed := removalsByFile[file]; !changed {
			added = append(added, hitsByFile[file][0].String())
		}
	}

	test.Logf(
		"text pass: %d files changed, %d replaced an old folder's path, %d named, %d missed under a derived "+
			"move, %d missed under a move not derived; %d respelled names only, beyond the rules; "+
			"%d not in the candidate",
		len(removalsByFile),
		len(expected),
		len(named),
		len(missed),
		len(missedUnderived),
		len(beyondRules),
		len(absent),
	)
	test.Logf(
		"anchors: %d lines the text pass fixed in _test.go literals, %d named, %d missed under a move not derived",
		anchorLines,
		anchorsNamed,
		anchorsUnderived,
	)
	for _, each := range missed {
		test.Errorf("missed: %s", each)
	}
	for _, each := range missedUnderived {
		test.Errorf("missed, its move not derived: %s", each)
	}
	for _, each := range beyondRules {
		test.Logf("beyond the rules: %s", each)
	}
	for _, each := range absent {
		test.Logf("not in the candidate: %s", each)
	}
	test.Logf("added beyond the text pass: %d files", len(added))
	for _, each := range added {
		test.Logf("added: %s", each)
	}

	// The anchor fix's files, and whether wave 1 could have named them.
	fixPrecedesBase := runGitExit(git, "merge-base", "--is-ancestor", anchorFixCommit, waveOneCommit+"^")
	test.Logf("anchor fix %s is an ancestor of the base: %v", anchorFixCommit[:10], fixPrecedesBase)
	fixFiles := runGit(test, git, nil, "diff-tree", "-r", "--name-only", "--no-commit-id", anchorFixCommit)
	for _, file := range strings.Split(fixFiles, "\n") {
		test.Logf("anchor fix file %s: %d hits in the listing", file, len(hitsByFile[file]))
	}
}

// runGitExit answers whether git exited 0.
func runGitExit(git Git, arguments ...string) bool {
	_, gitError := git(nil, arguments...)
	return gitError == nil
}

// filesOf answers the files hits fall in, sorted, each once.
func filesOf(hits []Hit) []string {
	var files []string
	for _, hit := range hits {
		files = append(files, hit.File)
	}
	slices.Sort(files)
	return slices.Compact(files)
}
