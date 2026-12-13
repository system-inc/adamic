package plan

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
)

// changeSizePath is the gate's bound on one change's size: the most files it may touch and the most lines it may add
// and delete, each when the file names it, as Loom's Queue held a submitted change to its admission rule's files and
// lines.
const changeSizePath = "go/command/steward/policy/change-size.json"

// largeStatement opens the line of a commit message by which a change says why it is one change for all its size.
const largeStatement = "large:"

// sizeMessage is what the size check's Failure says.
const sizeMessage = "the change is larger than the base's " + changeSizePath + " takes: split it, or say why it " +
	"is one change on a line `" + largeStatement + " <why>` of one of its commit messages"

// changeSizeFields are the fields a change-size.json may hold.
var changeSizeFields = []string{"version", "files", "lines"}

// sizeBound is the most files and the most lines changed one change may hold, 0 for a bound the file doesn't name.
type sizeBound struct {
	files int64
	lines int64
}

// checkSize holds the change to the base's size bound, the Queue door's TooLarge as Loom ruled it: the files the
// change touches and the lines it adds and deletes, git's numstat over base...candidate with renames off and summed,
// a binary file counting toward the files and its lines as none, so a rename is two files, as the door counted it and
// as its bound was set. A count past its bound is a red, one for each, unless a commit of the change's own, one
// base..candidate holds that isn't a merge, holds a line that opens with `large:` and says why, when each is a note
// naming that why instead.
//
// On GitHub's merge queue the statement is the author's, in a commit of the pull request: nothing hands the steward
// the pull request's description, since Loom's integrate job sets only COHERE_PERFORMANCE_BASELINE in a job's
// environment, and a merge's message, GitHub's "Merge pull request" and the pull request's title, is never read, so a
// title that opens with `large:` states nothing.
//
// The bound is read at the base, so a change that raises it for itself is still held to the base's. A base that holds
// no change-size.json bounds nothing, and one whose file isn't a file or doesn't parse is the check not running, since
// the gate then has no bound to judge by and no change can fix the bound it is judged by.
func checkSize(judged judged) (outcome, error) {
	baseTree, baseTreeError := treeAt(judged.git, judged.base)
	if baseTreeError != nil {
		return outcome{}, baseTreeError
	}
	bound, held, boundError := sizeBoundIn(judged.git, baseTree)
	if boundError != nil {
		return outcome{}, boundError
	}
	found := outcome{message: sizeMessage}
	if !held || bound.files == 0 && bound.lines == 0 {
		return found, nil
	}
	files, lines, sizeError := diffSize(judged.git, judged.base, judged.candidate)
	if sizeError != nil {
		return outcome{}, sizeError
	}
	var over []report.Finding
	if bound.files > 0 && files > bound.files {
		over = append(over, report.Finding{
			Rule: "TooLarge",
			Message: fmt.Sprintf(
				"the change touches %d files, past the %d the base's %s takes",
				files,
				bound.files,
				changeSizePath,
			),
		})
	}
	if bound.lines > 0 && lines > bound.lines {
		over = append(over, report.Finding{
			Rule: "TooLarge",
			Message: fmt.Sprintf(
				"the change adds and deletes %d lines, past the %d the base's %s takes",
				lines,
				bound.lines,
				changeSizePath,
			),
		})
	}
	if len(over) == 0 {
		return found, nil
	}
	why, stated, statedError := largeStatementOf(judged.git, judged.base, judged.candidate)
	if statedError != nil {
		return outcome{}, statedError
	}
	if !stated {
		found.reds = over
		return found, nil
	}
	for _, finding := range over {
		finding.Rule = "LargeStated"
		finding.Message += fmt.Sprintf("; a commit of the change says it is one change: %q", why)
		found.notes = append(found.notes, finding)
	}
	return found, nil
}

// diffSize is the files the change from the merge base of base and candidate to candidate touches, and the lines it
// adds and deletes, git's numstat with renames off, summed. A binary file, whose counts numstat gives as -, counts
// toward the files and its lines as none.
func diffSize(git renames.Git, base string, candidate string) (files int64, lines int64, sizeError error) {
	output, diffError := git(nil, "diff", "--no-renames", "--numstat", "-z", base+"..."+candidate, "--")
	if diffError != nil {
		return 0, 0, diffError
	}
	for record := range strings.SplitSeq(string(output), "\x00") {
		if record == "" {
			continue
		}
		// `<added>\t<deleted>\t<path>`, renames being off, so the path follows on the same record.
		fields := strings.SplitN(record, "\t", 3)
		if len(fields) != 3 {
			return 0, 0, fmt.Errorf("git diff --numstat printed %q, not two counts and a path", record)
		}
		files++
		for _, count := range fields[:2] {
			if count == "-" {
				continue
			}
			counted, countError := strconv.ParseInt(count, 10, 64)
			if countError != nil || counted < 0 {
				return 0, 0, fmt.Errorf("git diff --numstat printed %q, not two counts and a path", record)
			}
			lines += counted
		}
	}
	return files, lines, nil
}

// largeStatementOf is the why of the newest line that opens with largeStatement and says one, among the messages of
// the commits candidate holds that base doesn't, merges aside, and whether one says it.
func largeStatementOf(git renames.Git, base string, candidate string) (string, bool, error) {
	output, logError := git(nil, "log", "--no-merges", "--format=%B%x00", base+".."+candidate, "--")
	if logError != nil {
		return "", false, logError
	}
	for message := range strings.SplitSeq(string(output), "\x00") {
		for line := range strings.Lines(message) {
			why, isStatement := strings.CutPrefix(strings.TrimSpace(line), largeStatement)
			if isStatement && strings.TrimSpace(why) != "" {
				return strings.TrimSpace(why), true, nil
			}
		}
	}
	return "", false, nil
}

// sizeBoundIn is the bound the change-size.json a tree's entries hold names, and whether they hold one. A file that
// isn't a file, or doesn't parse, is an error, since the gate then has no bound to judge by.
func sizeBoundIn(git renames.Git, entries []treeEntry) (sizeBound, bool, error) {
	index := policyEntry(entries, changeSizePath)
	if index < 0 {
		return sizeBound{}, false, nil
	}
	if !slices.Contains(regularFileModes, entries[index].mode) {
		return sizeBound{}, false, fmt.Errorf(
			"the base records %s with the mode %s, not as a file, so the gate has no size bound to judge by; fix it "+
				"at the base",
			changeSizePath,
			entries[index].mode,
		)
	}
	contents, readError := gate.ReadBlobs(git, []string{entries[index].object})
	if readError != nil {
		return sizeBound{}, false, readError
	}
	content, isRead := contents[entries[index].object]
	if !isRead {
		return sizeBound{}, false, errors.New("git cat-file gave no contents for the base's " + changeSizePath)
	}
	bound, parseError := parseSizeBound(content)
	if parseError != nil {
		return sizeBound{}, false, fmt.Errorf(
			"the base's %s doesn't parse, so the gate has no size bound to judge by: %w; fix it at the base, since "+
				"a change can't fix the bound it is judged by",
			changeSizePath,
			parseError,
		)
	}
	return bound, true, nil
}

// parseSizeBound is the bound a change-size.json names: an object of version 1 that may name files, lines or both,
// each a positive whole number, as Loom's admission rule took each bound. An object naming neither bounds nothing.
// Any other field, or anything else, is an error, never no bound, since every change would then pass.
func parseSizeBound(content []byte) (sizeBound, error) {
	decoder := json.NewDecoder(bytes.NewReader(content))
	// table is each field of the object, nil when the content is JSON's null.
	var table map[string]json.RawMessage
	if decodeError := decoder.Decode(&table); decodeError != nil {
		var typeError *json.UnmarshalTypeError
		if errors.As(decodeError, &typeError) {
			return sizeBound{}, errors.New("it isn't a JSON object")
		}
		return sizeBound{}, fmt.Errorf("it isn't JSON: %w", decodeError)
	}
	if table == nil {
		return sizeBound{}, errors.New("it isn't a JSON object")
	}
	if _, trailingError := decoder.Token(); !errors.Is(trailingError, io.EOF) {
		return sizeBound{}, errors.New("it holds more than one JSON value")
	}
	for _, field := range slices.Sorted(maps.Keys(table)) {
		if !slices.Contains(changeSizeFields, field) {
			return sizeBound{}, fmt.Errorf(
				"it names %q, which isn't one of %s",
				field,
				strings.Join(changeSizeFields, ", "),
			)
		}
	}
	// A field's raw value is its bytes as written, so 1.0 is no version 1.
	if string(table["version"]) != "1" {
		return sizeBound{}, errors.New("its version isn't 1")
	}
	var bound sizeBound
	for _, each := range []struct {
		field string
		value *int64
	}{{"files", &bound.files}, {"lines", &bound.lines}} {
		raw, named := table[each.field]
		if !named {
			continue
		}
		whole, wholeError := strconv.ParseInt(string(raw), 10, 64)
		if wholeError != nil || whole <= 0 {
			return sizeBound{}, fmt.Errorf("its %s isn't a positive whole number", each.field)
		}
		*each.value = whole
	}
	return bound, nil
}
