package plan

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/command/steward/gate"
	"github.com/system-inc/adamic/command/steward/renames"
)

// unitNeedsPath is the gate's table of what a unit needs from the machine it is placed on, each package's memory floor
// among them, which Loom's placer reads too.
const unitNeedsPath = "cloud/fast-gate/unit-needs.json"

// testGuardImport is the package whose MemoryLimit reads the unit's cgroup limit, the share a test sizes itself from.
const testGuardImport = "github.com/system-inc/adamic/testing/test_guard"

// testGuardDirectory is test_guard's own directory: its MemoryLimit and the tests of it are the reading, not a reader
// of it.
const testGuardDirectory = "testing/test_guard/"

// memoryLimitName is the function a reader calls.
const memoryLimitName = "MemoryLimit"

// floorsMessage is what the floors check's Failure says.
const floorsMessage = "a test that sizes itself from its unit's memory limit needs a floor in the base's " +
	unitNeedsPath + ", and no change may lower a reader's floor: declare each reader's package's memoryMegabytes " +
	"there, landed first, since the floors are read at the base"

// checkFloors holds the readers of the unit's memory limit to the base's unit-needs.json, run.py's memory floor
// census: a test that sizes itself from test_guard.MemoryLimit refuses to start under what it needs, so the planner's
// fit to a measured peak must never place its unit under a floor declared for its package. Every tracked .go file of
// the candidate outside testing/test_guard that reads the limit is a reader, of the package its directory is:
//
//   - a reader whose package the base's table gives no memoryMegabytes is a red on its first read, when the change
//     added or changed its file, and a note otherwise, since a reader already on the base is the base's to answer and
//     never a later change's;
//   - when the change touches unit-needs.json, a reader's package whose floor the candidate's table lowers below the
//     base's, or drops, is a red on the table, read or not by a file the change touched;
//   - a candidate's table that isn't a file or doesn't parse is a red, the change's own to mend, and one the change
//     deletes drops every floor.
//
// The floors are read at the base, as every policy the gate holds a change to, so a change that adds a reader and its
// floor together is still red: the floor lands first, and the reader after it. A base that holds no table declares no
// floor, and one whose table isn't a file or doesn't parse is the check not running, since the
// gate then has no floors to judge by and no change can fix the table it is judged by.
//
// Each file that names MemoryLimit is read from git and parsed as Go, where run.py matched a regular expression: a
// read is a reference to MemoryLimit through the name the file imports test_guard under, its own name or an alias,
// called or taken as a value, or a call to it bare under a dot import. Words in a comment or a string, or another
// package's MemoryLimit, are no read. A read through a function value handed in from another file, or a cgroup read
// by hand, goes unseen, as it did in run.py.
func checkFloors(judged judged) (outcome, error) {
	baseTree, baseTreeError := treeAt(judged.git, judged.base)
	if baseTreeError != nil {
		return outcome{}, baseTreeError
	}
	floors, _, baseFault, baseReadError := floorsIn(judged.git, baseTree)
	if baseReadError != nil {
		return outcome{}, baseReadError
	}
	if baseFault != nil {
		return outcome{}, fmt.Errorf(
			"the base's %s %w, so the gate has no floors to judge by; fix it at the base, since a change can't fix "+
				"the table it is judged by",
			unitNeedsPath,
			baseFault,
		)
	}
	candidateTree, candidateTreeError := treeAt(judged.git, judged.candidate)
	if candidateTreeError != nil {
		return outcome{}, candidateTreeError
	}
	readers, readersError := memoryReadersAt(judged.git, judged.candidate, candidateTree)
	if readersError != nil {
		return outcome{}, readersError
	}
	touched := map[string]bool{}
	touchesTable := false
	for _, changed := range judged.changes {
		touched[changed.CandidatePath] = true
		touchesTable = touchesTable || changed.BasePath == unitNeedsPath || changed.CandidatePath == unitNeedsPath
	}
	undeclared := "which the base's " + unitNeedsPath + " gives no memoryMegabytes"
	if floors == nil {
		undeclared = "which nothing gives a floor, since the base holds no " + unitNeedsPath
	}
	found := outcome{message: floorsMessage}
	packages := map[string]bool{}
	for _, file := range slices.Sorted(maps.Keys(readers)) {
		directory := path.Dir(file)
		packages[directory] = true
		if _, floored := floors[directory]; floored {
			continue
		}
		finding := report.Finding{
			File: new(file),
			Line: new(readers[file]),
			Rule: "MemoryFloorUndeclared",
			Message: fmt.Sprintf(
				"reads its unit's memory limit through test_guard.%s, and its package is %s, %s",
				memoryLimitName,
				directory,
				undeclared,
			),
		}
		if touched[file] {
			found.reds = append(found.reds, finding)
			continue
		}
		finding.Rule = "MemoryFloorUndeclaredOnBase"
		finding.Message += "; the change doesn't touch it, so it is the base's to answer"
		found.notes = append(found.notes, finding)
	}
	if !touchesTable {
		return found, nil
	}
	// A candidate that deletes the table holds no floors, so it drops every one of them.
	proposed, proposedText, candidateFault, candidateReadError := floorsIn(judged.git, candidateTree)
	if candidateReadError != nil {
		return outcome{}, candidateReadError
	}
	if candidateFault != nil {
		found.reds = append(found.reds, report.Finding{
			File: new(unitNeedsPath),
			Rule: "UnitNeedsBroken",
			Message: "the change leaves it so it " + candidateFault.Error() + ", and every reader's floor is read " +
				"from it: mend it in this change",
		})
		return found, nil
	}
	for _, directory := range slices.Sorted(maps.Keys(packages)) {
		baseFloor, floored := floors[directory]
		candidateFloor, kept := proposed[directory]
		if !floored || kept && candidateFloor >= baseFloor {
			continue
		}
		finding := report.Finding{File: new(unitNeedsPath)}
		if !kept {
			finding.Rule = "MemoryFloorRemoved"
			finding.Message = fmt.Sprintf(
				"drops the memoryMegabytes of %s, %d at the base, whose tests read their unit's memory limit; keep "+
					"its floor, or take out its reads",
				directory,
				baseFloor,
			)
			found.reds = append(found.reds, finding)
			continue
		}
		finding.Rule = "MemoryFloorLowered"
		finding.Message = fmt.Sprintf(
			"lowers the memoryMegabytes of %s to %d, %d at the base, whose tests read their unit's memory limit; "+
				"keep its floor at least where the base holds it",
			directory,
			candidateFloor,
			baseFloor,
		)
		if quoted, quoteError := json.Marshal(directory); quoteError == nil {
			if line, isFound := lineOf(proposedText, string(quoted), 1); isFound {
				finding.Line = new(line)
			}
		}
		found.reds = append(found.reds, finding)
	}
	return found, nil
}

// memoryReadersAt is each .go file of commit outside testGuardDirectory that reads the unit's memory limit, with the
// line of its first read, entries being commit's tree. git grep finds the files that name MemoryLimit at all, and
// only those are read and parsed.
func memoryReadersAt(git renames.Git, commit string, entries []treeEntry) (map[string]uint64, error) {
	output, grepError := git(nil, "grep", "-l", "-z", "-F", "-e", memoryLimitName, commit, "--", "*.go")
	// git grep exits 1, saying nothing, when no file matches.
	var gitError *renames.GitError
	if grepError != nil &&
		(!errors.As(grepError, &gitError) || gitError.ExitCode != 1 || gitError.StandardError != "") {
		return nil, grepError
	}
	named := map[string]bool{}
	for each := range strings.SplitSeq(string(output), "\x00") {
		// git grep names a file of a commit as `<commit>:<path>`.
		file, isFile := strings.CutPrefix(each, commit+":")
		if isFile && strings.HasSuffix(file, ".go") && !strings.HasPrefix(file, testGuardDirectory) {
			named[file] = true
		}
	}
	var read []treeEntry
	var objects []string
	for _, entry := range entries {
		if named[entry.path] && slices.Contains(regularFileModes, entry.mode) {
			read = append(read, entry)
			objects = append(objects, entry.object)
		}
	}
	contents, readError := gate.ReadBlobs(git, objects)
	if readError != nil {
		return nil, readError
	}
	readers := map[string]uint64{}
	for _, entry := range read {
		source, isRead := contents[entry.object]
		if !isRead {
			return nil, errors.New("git cat-file gave no contents for " + entry.path)
		}
		if line, reads := firstMemoryRead(entry.path, source); reads {
			readers[entry.path] = line
		}
	}
	return readers, nil
}

// firstMemoryRead is the line of the first read of test_guard's MemoryLimit in the Go source of file, and false when
// it holds none. A file that doesn't parse is read as far as the parser got, and gofmt names its fault.
func firstMemoryRead(file string, source []byte) (uint64, bool) {
	positions := token.NewFileSet()
	// Ignored: a file that doesn't parse is read as far as the parser got, and gofmt names its fault.
	parsed, _ := parser.ParseFile(positions, file, source, parser.SkipObjectResolution)
	if parsed == nil {
		return 0, false
	}
	// qualifiers are the names this file imports test_guard under; dotted says it imports it with a dot, so
	// MemoryLimit is called by its bare name.
	qualifiers := map[string]bool{}
	dotted := false
	for _, imported := range parsed.Imports {
		importPath, unquoteError := strconv.Unquote(imported.Path.Value)
		if unquoteError != nil || importPath != testGuardImport {
			continue
		}
		switch {
		case imported.Name == nil:
			qualifiers[path.Base(testGuardImport)] = true
		case imported.Name.Name == ".":
			dotted = true
		case imported.Name.Name != "_":
			qualifiers[imported.Name.Name] = true
		}
	}
	if len(qualifiers) == 0 && !dotted {
		return 0, false
	}
	var first token.Pos
	ast.Inspect(parsed, func(node ast.Node) bool {
		if first.IsValid() {
			return false
		}
		switch read := node.(type) {
		case *ast.SelectorExpr:
			if qualifier, isName := read.X.(*ast.Ident); isName && qualifiers[qualifier.Name] &&
				read.Sel.Name == memoryLimitName {
				first = read.Pos()
			}
		case *ast.CallExpr:
			if called, isName := read.Fun.(*ast.Ident); isName && dotted && called.Name == memoryLimitName {
				first = read.Pos()
			}
		}
		return !first.IsValid()
	})
	if !first.IsValid() {
		return 0, false
	}
	return uint64(positions.Position(first).Line), true
}

// floorsIn is each package's memory floor in the unit-needs.json a tree's entries hold, with the table's text, and nil
// floors when they hold none. fault says what is wrong with a table that isn't a file or doesn't parse, for the caller
// to say whose it is to mend; readError is git failing to read it, which judges nothing.
func floorsIn(
	git renames.Git,
	entries []treeEntry,
) (floors map[string]int64, text string, fault error, readError error) {
	index := slices.IndexFunc(entries, func(entry treeEntry) bool { return entry.path == unitNeedsPath })
	if index < 0 {
		return nil, "", nil, nil
	}
	if !slices.Contains(regularFileModes, entries[index].mode) {
		return nil, "", fmt.Errorf("has the mode %s, not a file's", entries[index].mode), nil
	}
	contents, blobsError := gate.ReadBlobs(git, []string{entries[index].object})
	if blobsError != nil {
		return nil, "", nil, blobsError
	}
	content, isRead := contents[entries[index].object]
	if !isRead {
		return nil, "", nil, errors.New("git cat-file gave no contents for " + unitNeedsPath)
	}
	parsed, parseError := parseFloors(content)
	if parseError != nil {
		return nil, "", fmt.Errorf("doesn't parse: %w", parseError), nil
	}
	return parsed, string(content), nil, nil
}

// parseFloors is each package's memoryMegabytes in a unit-needs.json, as run.py's unitFloors reads it: an object of
// version 1 whose units are a list of objects. A unit that names no package or no memoryMegabytes names a test unit's
// need, no package's floor, and is passed over; one that names both needs a package that is a string, not empty, and
// a floor that is a positive whole number. A later unit's floor for a package stands over an earlier one's. Anything
// else is an error, never no floors, since every reader would then pass.
func parseFloors(content []byte) (map[string]int64, error) {
	decoder := json.NewDecoder(bytes.NewReader(content))
	// table is each field of the object, nil when the content is JSON's null.
	var table map[string]json.RawMessage
	if decodeError := decoder.Decode(&table); decodeError != nil {
		var typeError *json.UnmarshalTypeError
		if errors.As(decodeError, &typeError) {
			return nil, errors.New("it isn't a JSON object")
		}
		return nil, fmt.Errorf("it isn't JSON: %w", decodeError)
	}
	if table == nil {
		return nil, errors.New("it isn't a JSON object")
	}
	if _, trailingError := decoder.Token(); !errors.Is(trailingError, io.EOF) {
		return nil, errors.New("it holds more than one JSON value")
	}
	// A field's raw value is its bytes as written, so 1.0 is no version 1, as Loom's placer, which reads the version
	// as a whole number, refuses it too.
	if string(table["version"]) != "1" {
		return nil, errors.New("its version isn't 1")
	}
	var units []json.RawMessage
	if unitsError := json.Unmarshal(table["units"], &units); unitsError != nil || units == nil {
		return nil, errors.New("its units aren't a list")
	}
	floors := map[string]int64{}
	for index, each := range units {
		var unit map[string]json.RawMessage
		if unitError := json.Unmarshal(each, &unit); unitError != nil || unit == nil {
			return nil, fmt.Errorf("its unit %d isn't an object", index+1)
		}
		named, namesPackage := unit["package"]
		floor, namesFloor := unit["memoryMegabytes"]
		if !namesPackage || !namesFloor {
			continue
		}
		// A package of null reads as "", and a floor written as anything but a bare integer, 7168.0 or 7e3 among
		// them, doesn't read as one.
		var directory string
		packageError := json.Unmarshal(named, &directory)
		whole, wholeError := strconv.ParseInt(string(floor), 10, 64)
		if packageError != nil || directory == "" || wholeError != nil || whole <= 0 {
			return nil, fmt.Errorf(
				"its unit %d, for the package %s, needs a package and a positive whole memoryMegabytes",
				index+1,
				named,
			)
		}
		floors[directory] = whole
	}
	return floors, nil
}
