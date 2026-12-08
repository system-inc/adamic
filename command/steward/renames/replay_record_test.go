package renames

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/txtar"
)

// replayRecording is the cut of zero's history TestReplayOfWaveOne reads when no repository is named.
const replayRecording = "testdata/wave_one.txtar"

// The recording's archive names each file by the trees it stands in: base/ or candidate/ for a file in one tree, or
// one whose content differs between them, and both/ for a file the same in both. message is wave 1's commit message,
// and removed/<file> the lines the text pass took out of a kept file, one a line.
const (
	recordedBase      = "base/"
	recordedCandidate = "candidate/"
	recordedBoth      = "both/"
	recordedRemoved   = "removed/"
	recordedMessage   = "message"
)

// standingMarker is the empty file the cut puts in a folder that stands in both of zero's trees but holds no file the
// cut keeps in one of them, so the folder stands in the cut's trees as well: List asks whether a moved file's old
// folder is gone from the candidate, and whether a new one was in the base.
const standingMarker = ".recording-keeps-this-folder"

// recordingComment heads the archive.
const recordingComment = `Zero's folder wave 1 (e51f1e4dce), cut for TestReplayOfWaveOne. TestRecordReplayOfWaveOne
(replay_record_test.go) writes it from zero's history and says what it holds and why; it is never edited by hand.
`

// recording is a cut of zero's history: wave 1's commit message, the files of wave 1's base and candidate the cut
// keeps, each whole, and the lines the text pass removed from each kept file it changed, under the candidate's path.
type recording struct {
	message   string
	base      map[string]string
	candidate map[string]string
	removals  map[string][]string
}

// readRecording reads the recording from testdata.
func readRecording(test *testing.T) recording {
	test.Helper()
	archive, readError := txtar.ParseFile(replayRecording)
	if readError != nil {
		test.Fatal(readError)
	}
	recorded := recording{base: map[string]string{}, candidate: map[string]string{}, removals: map[string][]string{}}
	for _, file := range archive.Files {
		text := string(file.Data)
		switch {
		case file.Name == recordedMessage:
			recorded.message = text
		case strings.HasPrefix(file.Name, recordedRemoved):
			recorded.removals[strings.TrimPrefix(file.Name, recordedRemoved)] = strings.Split(
				strings.TrimSuffix(text, "\n"),
				"\n",
			)
		case strings.HasPrefix(file.Name, recordedBoth):
			recorded.base[strings.TrimPrefix(file.Name, recordedBoth)] = text
			recorded.candidate[strings.TrimPrefix(file.Name, recordedBoth)] = text
		case strings.HasPrefix(file.Name, recordedBase):
			recorded.base[strings.TrimPrefix(file.Name, recordedBase)] = text
		case strings.HasPrefix(file.Name, recordedCandidate):
			recorded.candidate[strings.TrimPrefix(file.Name, recordedCandidate)] = text
		default:
			test.Fatalf("%s holds %s, which no reader of the recording reads", replayRecording, file.Name)
		}
	}
	return recorded
}

// archive answers the recording as a txtar archive, its files sorted by name.
func (recorded recording) archive() []byte {
	archive := txtar.Archive{Comment: []byte(recordingComment)}
	archive.Files = append(archive.Files, txtar.File{Name: recordedMessage, Data: []byte(recorded.message + "\n")})
	for _, file := range slices.Sorted(maps.Keys(recorded.removals)) {
		archive.Files = append(archive.Files, txtar.File{
			Name: recordedRemoved + file,
			Data: []byte(strings.Join(recorded.removals[file], "\n") + "\n"),
		})
	}
	var files []txtar.File
	for file, text := range recorded.base {
		if candidateText, inCandidate := recorded.candidate[file]; inCandidate && candidateText == text {
			files = append(files, txtar.File{Name: recordedBoth + file, Data: []byte(text)})
		} else {
			files = append(files, txtar.File{Name: recordedBase + file, Data: []byte(text)})
		}
	}
	for file, text := range recorded.candidate {
		if baseText, inBase := recorded.base[file]; !inBase || baseText != text {
			files = append(files, txtar.File{Name: recordedCandidate + file, Data: []byte(text)})
		}
	}
	slices.SortFunc(
		files,
		func(first txtar.File, second txtar.File) int { return strings.Compare(first.Name, second.Name) },
	)
	archive.Files = append(archive.Files, files...)
	return txtar.Format(&archive)
}

// recordable says whether a text keeps its bytes through a txtar archive: empty or ended by a newline, and with no
// line that reads as a file marker.
func recordable(text string) bool {
	if text != "" && !strings.HasSuffix(text, "\n") {
		return false
	}
	return !slices.ContainsFunc(strings.Split(text, "\n"), func(line string) bool {
		return strings.HasPrefix(line, "-- ") && strings.HasSuffix(strings.TrimSuffix(line, "\r"), " --")
	})
}

// movedUnit is files wave 1 moved that the cut keeps or leaves out together: a pair List made, or a file it left
// unpaired.
type movedUnit struct {
	deleted []string
	added   []string
	// holdsReader says a reader the cut keeps is among its files, so the cut keeps it whole.
	holdsReader bool
	bytes       int
}

// listingDifference says how a cut's listing differs from zero's own, the hits in files the cut leaves out apart, and
// is empty when it doesn't.
func listingDifference(live Listing, cut Listing, candidate map[string]string) string {
	kept := func(hits []Hit) []Hit {
		return slices.DeleteFunc(slices.Clone(hits), func(hit Hit) bool {
			_, inCandidate := candidate[hit.File]
			return !inCandidate
		})
	}
	switch {
	case !slices.Equal(live.Moves, cut.Moves):
		return fmt.Sprintf("moves %v, zero's %v", cut.Moves, live.Moves)
	case !slices.Equal(live.Packages, cut.Packages):
		return fmt.Sprintf("package renames %v, zero's %v", cut.Packages, live.Packages)
	case !slices.Equal(kept(live.Hits), cut.Hits):
		return fmt.Sprintf("hits %v, zero's %v", cut.Hits, kept(live.Hits))
	case !slices.Equal(kept(live.RecordHits), cut.RecordHits):
		return fmt.Sprintf("record hits %v, zero's %v", cut.RecordHits, kept(live.RecordHits))
	}
	return ""
}

// fileKind is a file's kind as the cut covers them: a _test.go file apart from other Go, else its extension, else its
// name.
func fileKind(file string) string {
	if strings.HasSuffix(file, "_test.go") {
		return "_test.go"
	}
	if extension := path.Ext(file); extension != "" {
		return extension
	}
	return path.Base(file)
}

// TestRecordReplayOfWaveOne writes testdata/wave_one.txtar, the recording TestReplayOfWaveOne reads, from a repository
// that holds zero's history, named by STEWARD_RENAMES_REPLAY_REPOSITORY, and skips without one. A sealed Loom job's
// tree carries a git whose history holds zero's, so the recording is written there:
//
//	STEWARD_RENAMES_REPLAY_REPOSITORY="$PWD" go test -run '^TestRecordReplayOfWaveOne$' -v ./command/steward/renames/
//
// The recording is the least of zero's history that the replay's checks still fail on, each file whole:
//
//   - Wave 1's commit message, whose lines declare the 25 moves the derived ones are held to.
//   - The readers: of every file the text pass changed, for each class of hit List names on a line the text pass
//     fixed, the smallest file that shows it, and the lines the text pass removed from it. A class is a hit's kind in
//     a kind of file (a Folder hit in a .sh file, a TestAnchor hit in a _test.go file), and the pairing rule that
//     found the move a Folder or Path hit names.
//   - The moved files: starting from every file wave 1 moved, each pair List made, largest first, is left out when
//     List still derives the same moves by the same rules and the same package renames, and names the same hits in
//     the readers, without it. A pair that holds a reader stays.
//   - The go.mod nearest each kept file, which List reads a moved folder's import path by, and a standingMarker in
//     each folder that stands in both of zero's trees but would not stand in both of the cut's.
//
// It holds the cut to zero's history before it writes it, and the written archive again after: List over the cut
// answers zero's moves, pairings and package renames, and zero's hits in every file the cut keeps. What the cut
// leaves out: the hits in every other file, and so the other text pass files' checks, the files the replay logs as
// beyond the rules and as added beyond the text pass, and the anchor fix's files, which the replay only logs.
func TestRecordReplayOfWaveOne(test *testing.T) {
	test.Parallel()
	repositoryDirectory := os.Getenv(replayRepositoryVariable)
	if repositoryDirectory == "" {
		test.Skipf(
			"%s names no repository that holds zero's history, so the recording isn't written",
			replayRepositoryVariable,
		)
	}
	live := liveReplay(test, repositoryDirectory)
	baseTree, baseError := readTree(live.git, live.base)
	if baseError != nil {
		test.Fatal(baseError)
	}
	candidateTree, candidateError := readTree(live.git, live.candidate)
	if candidateError != nil {
		test.Fatal(candidateError)
	}
	listing, listError := List(live.git, live.base, live.candidate)
	if listError != nil {
		test.Fatal(listError)
	}
	contents := map[string]string{}
	content := func(read tree, file string) string {
		key := read.commit + ":" + file
		if text, found := contents[key]; found {
			return text
		}
		blob, readError := readBlob(live.git, read.commit, file)
		if readError != nil {
			test.Fatal(readError)
		}
		contents[key] = string(blob)
		return contents[key]
	}

	// The readers.
	movePairing := map[string]Pairing{}
	for _, move := range listing.Moves {
		movePairing[move.Old] = move.Pairing
	}
	hitsByFile := map[string][]Hit{}
	for _, hit := range listing.Hits {
		hitsByFile[hit.File] = append(hitsByFile[hit.File], hit)
	}
	classesByFile := map[string][]string{}
	for file, removed := range live.removals {
		if !candidateTree.paths[file] || !recordable(content(candidateTree, file)) ||
			slices.ContainsFunc(removed, func(line string) bool { return !recordable(line + "\n") }) {
			continue
		}
		lines := strings.Split(content(candidateTree, file), "\n")
		for _, hit := range hitsByFile[file] {
			if hit.Line > len(lines) || !slices.Contains(removed, lines[hit.Line-1]) {
				continue
			}
			classesByFile[file] = append(classesByFile[file], string(hit.Kind)+" hit in a "+fileKind(file)+" file")
			if pairing, moved := movePairing[hit.Old]; moved {
				classesByFile[file] = append(classesByFile[file], "hit under a move found by "+string(pairing))
			}
		}
	}
	readerOrder := slices.SortedFunc(maps.Keys(classesByFile), func(first string, second string) int {
		return cmp.Or(
			cmp.Compare(len(content(candidateTree, first)), len(content(candidateTree, second))),
			strings.Compare(first, second),
		)
	})
	shownBy := map[string]string{}
	var readers []string
	for _, file := range readerOrder {
		for _, class := range classesByFile[file] {
			if _, shown := shownBy[class]; !shown {
				shownBy[class] = file
				if !slices.Contains(readers, file) {
					readers = append(readers, file)
				}
			}
		}
	}
	for _, class := range slices.Sorted(maps.Keys(shownBy)) {
		test.Logf("class %s: %s", class, shownBy[class])
	}

	// The moved files, a unit for each pair List made and each file it left unpaired.
	pairs, pairsError := renamedFiles(live.git, baseTree, candidateTree)
	if pairsError != nil {
		test.Fatal(pairsError)
	}
	var units []movedUnit
	paired := map[string]bool{}
	for _, pair := range pairs {
		units = append(units, movedUnit{deleted: []string{pair.oldPath}, added: []string{pair.newPath}})
		paired[pair.oldPath], paired[pair.newPath] = true, true
	}
	for _, file := range slices.Sorted(maps.Keys(baseTree.paths)) {
		if !candidateTree.paths[file] && !paired[file] {
			units = append(units, movedUnit{deleted: []string{file}})
		}
	}
	for _, file := range slices.Sorted(maps.Keys(candidateTree.paths)) {
		if !baseTree.paths[file] && !paired[file] {
			units = append(units, movedUnit{added: []string{file}})
		}
	}
	for index := range units {
		for _, file := range units[index].deleted {
			units[index].bytes += len(content(baseTree, file))
		}
		for _, file := range units[index].added {
			units[index].bytes += len(content(candidateTree, file))
			units[index].holdsReader = units[index].holdsReader || slices.Contains(readers, file)
		}
	}
	kept := make([]bool, len(units))
	for index := range kept {
		kept[index] = true
	}
	cut := func() (map[string]string, map[string]string) {
		base, candidate := map[string]string{}, map[string]string{}
		for index, unit := range units {
			if !kept[index] {
				continue
			}
			for _, file := range unit.deleted {
				base[file] = content(baseTree, file)
			}
			for _, file := range unit.added {
				candidate[file] = content(candidateTree, file)
			}
		}
		for _, file := range readers {
			candidate[file] = content(candidateTree, file)
			if baseTree.paths[file] {
				base[file] = content(baseTree, file)
			}
		}
		for _, side := range []struct {
			files map[string]string
			read  tree
		}{{base, baseTree}, {candidate, candidateTree}} {
			for _, file := range slices.Collect(maps.Keys(side.files)) {
				for folder := parentFolder(file); ; folder = parentFolder(folder) {
					if module := path.Join(folder, "go.mod"); side.read.paths[module] {
						side.files[module] = content(side.read, module)
						break
					}
					if folder == "" {
						break
					}
				}
			}
		}
		for _, marker := range standingMarkers(base, candidate, baseTree, candidateTree) {
			base[marker], candidate[marker] = "", ""
		}
		return base, candidate
	}
	trials := trialRepository{built: newRepository(test), indexDirectory: test.TempDir(), blobs: map[string]string{}}
	wholeBase, wholeCandidate := cut()
	if difference := listingDifference(
		listing,
		trials.list(test, wholeBase, wholeCandidate),
		wholeCandidate,
	); difference != "" {
		test.Fatalf(
			"every moved file and the readers, cut from zero's trees, list otherwise than zero's trees do: %s",
			difference,
		)
	}
	order := make([]int, len(units))
	for index := range order {
		order[index] = index
	}
	slices.SortStableFunc(order, func(first int, second int) int { return units[second].bytes - units[first].bytes })
	for _, index := range order {
		if units[index].holdsReader {
			continue
		}
		kept[index] = false
		if base, candidate := cut(); listingDifference(listing, trials.list(test, base, candidate), candidate) != "" {
			kept[index] = true
		}
	}

	// The recording, written and read back.
	base, candidate := cut()
	for _, files := range []map[string]string{base, candidate} {
		for file, text := range files {
			if !recordable(text) {
				test.Fatalf("the cut keeps %s, which a txtar archive can't hold byte for byte", file)
			}
		}
	}
	removals := map[string][]string{}
	for _, file := range readers {
		removals[file] = live.removals[file]
	}
	recorded := recording{message: live.message, base: base, candidate: candidate, removals: removals}
	if folderError := os.MkdirAll(filepath.Dir(replayRecording), 0o755); folderError != nil {
		test.Fatal(folderError)
	}
	if writeError := os.WriteFile(replayRecording, recorded.archive(), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	reread := readRecording(test)
	built := newRepository(test)
	rereadListing, rereadError := List(
		built.git(),
		built.commit(test, reread.base),
		built.commit(test, reread.candidate),
	)
	if rereadError != nil {
		test.Fatal(rereadError)
	}
	if difference := listingDifference(listing, rereadListing, reread.candidate); difference != "" {
		test.Fatalf("%s, read back, lists otherwise than zero's trees do: %s", replayRecording, difference)
	}
	keptUnits := 0
	for _, each := range kept {
		if each {
			keptUnits++
		}
	}
	information, statError := os.Stat(replayRecording)
	if statError != nil {
		test.Fatal(statError)
	}
	test.Logf(
		"wrote %s: %d bytes, %d of %d moved units, %d readers, %d base files, %d candidate files",
		replayRecording,
		information.Size(),
		keptUnits,
		len(units),
		len(readers),
		len(reread.base),
		len(reread.candidate),
	)
}

// standingMarkers answers a standingMarker's path in each folder of the cut's files that stands in both of zero's trees
// but not in both of the cut's, deepest first, so a marker in a child stands its parents too.
func standingMarkers(base map[string]string, candidate map[string]string, baseTree tree, candidateTree tree) []string {
	folders := func(files map[string]string) map[string]bool {
		standing := map[string]bool{}
		for file := range files {
			for folder := parentFolder(file); folder != ""; folder = parentFolder(folder) {
				standing[folder] = true
			}
		}
		return standing
	}
	baseFolders, candidateFolders := folders(base), folders(candidate)
	eitherFolders := maps.Clone(baseFolders)
	maps.Copy(eitherFolders, candidateFolders)
	deepestFirst := slices.SortedFunc(maps.Keys(eitherFolders), func(first string, second string) int {
		return cmp.Or(
			cmp.Compare(strings.Count(second, "/"), strings.Count(first, "/")),
			strings.Compare(first, second),
		)
	})
	var markers []string
	for _, folder := range deepestFirst {
		if !baseTree.folders[folder] || !candidateTree.folders[folder] ||
			baseFolders[folder] && candidateFolders[folder] {
			continue
		}
		markers = append(markers, folder+"/"+standingMarker)
		for each := folder; each != ""; each = parentFolder(each) {
			baseFolders[each], candidateFolders[each] = true, true
		}
	}
	return markers
}
