package darwin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// toolsName is ToolsPath's file name, which a records directory laid whole from run.py's darwin-legs may also hold,
// and which is never a record.
const toolsName = "tools.json"

// ToolsPath is the tree's declaration of the pool Mac's tools, beside the records run.py read and never one of them: a
// leg's verdict depends on the Mac's Xcode build, SDK, go and Node as much as on the tree, and the gate can't read the
// Mac's row in Loom, so the tree declares them (Adamic Loom's ruling). It is policy, read as the change records it,
// and a change that re-tools the Mac it is matched by is held by the review of its guarded paths on Loom's integrate
// road.
const ToolsPath = "go/command/steward/policy/darwin-legs/" + toolsName

// toolsKeys are the tools a record names and ToolsPath declares, exactly these.
var toolsKeys = []string{"xcode", "sdk", "go", "node"}

// lowercaseHex40 and lowercaseHex64 are a full commit name and a sha256, each in lowercase hex.
var (
	lowercaseHex40 = regexp.MustCompile(`^[0-9a-f]{40}$`)
	lowercaseHex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// wholeNumber is a JSON number written as a whole number, as Python's json reads one into an int: digits with no
// fraction or exponent.
var wholeNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

// parseTools reads ToolsPath as run.py's darwinTools reads darwin-legs/tools.json: a JSON object of exactly toolsKeys,
// each a string that isn't blank. Anything else doesn't parse.
func parseTools(content []byte) (map[string]string, error) {
	declared, isObject := objectOf(content)
	if !isObject {
		return nil, errors.New("it isn't a JSON object")
	}
	if names := slices.Sorted(maps.Keys(declared)); !slices.Equal(names, slices.Sorted(slices.Values(toolsKeys))) {
		return nil, fmt.Errorf("it names %s, not exactly %s", strings.Join(names, ", "), strings.Join(toolsKeys, ", "))
	}
	tools := map[string]string{}
	for _, key := range toolsKeys {
		value, isText := textOf(declared[key])
		if !isText || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("its %s isn't a string that says something", key)
		}
		tools[key] = value
	}
	return tools, nil
}

// readVerdict is what the records in directory say of a candidate whose darwinPaths is digest, as run.py's
// darwinLegVerdict reads darwin-legs: the first green record at digest in file name order; and without one, the first
// reason a record at digest isn't green, and of those, the first that says its tests failed and the first that says it
// was run with other tools than declared. A record at another digest is never read, so it is no record, and a file that
// can't be read or isn't JSON holds no digest to match. A directory that can't be listed is an error.
func readVerdict(directory string, digest string, declared map[string]string) (legVerdict, error) {
	listed, listError := os.ReadDir(directory)
	if listError != nil {
		return legVerdict{}, listError
	}
	verdict := legVerdict{digest: digest}
	for _, entry := range listed {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") || name == toolsName {
			continue
		}
		record, readable := readRecord(filepath.Join(directory, name))
		if !readable {
			continue
		}
		if paths, isText := textOf(record["darwinPaths"]); !isText || paths != digest {
			continue
		}
		refusal, toolsDiffer := recordRefusal(name, record, declared)
		if refusal == "" {
			verdict.green, verdict.record = name, record
			return verdict, nil
		}
		reason := name + " isn't green: " + refusal
		if verdict.why == "" {
			verdict.why = reason
		}
		if verdict.failed == "" && recordFailed(record) {
			verdict.failed = reason
		}
		if verdict.toolsDiffer == "" && toolsDiffer {
			verdict.toolsDiffer = reason
		}
	}
	return verdict, nil
}

// readRecord is the JSON object the file at recordPath holds, each field as written, and whether it holds one.
func readRecord(recordPath string) (map[string]json.RawMessage, bool) {
	content, readError := os.ReadFile(recordPath)
	if readError != nil {
		return nil, false
	}
	return objectOf(content)
}

// recordRefusal is why the record read from the file name isn't green, "" when it is, as run.py's darwinLegRefusal
// reads it: any field out of shape is a reason, so a malformed record can never pass. toolsDiffer says the reason is
// that its tools aren't exactly declared, since a leg run on another Xcode, SDK, go or Node vouches for that Mac, not
// the one the base declares.
func recordRefusal(
	name string,
	record map[string]json.RawMessage,
	declared map[string]string,
) (refusal string, toolsDiffer bool) {
	tip, isText := textOf(record["tip"])
	if !isText || !lowercaseHex40.MatchString(tip) {
		return "tip isn't 40 lowercase hex", false
	}
	if name != tip+".json" {
		return "tip " + tip + " isn't its file name", false
	}
	var named []string
	for _, key := range []string{"claim", "job"} {
		if _, has := record[key]; has {
			named = append(named, key)
		}
	}
	if len(named) != 1 {
		listed := strings.Join(named, " and ")
		if listed == "" {
			listed = "neither"
		}
		return "names " + listed + ", not exactly one of claim and job", false
	}
	if value, isText := textOf(record[named[0]]); !isText || strings.TrimSpace(value) == "" {
		return named[0] + " isn't a non-empty string", false
	}
	logged, isObject := objectOf(record["log"])
	if sum, isText := textOf(logged["sha256"]); !isObject || !isText || !lowercaseHex64.MatchString(sum) {
		return "log.sha256 isn't 64 lowercase hex", false
	}
	if exit, isWhole := wholeOf(record["exit"]); !isWhole || exit != "0" {
		return "exit is " + said(record["exit"]) + ", not 0", false
	}
	counts, isObject := objectOf(record["counts"])
	if !isObject {
		return "counts isn't an object", false
	}
	if failed, isWhole := wholeOf(counts["failed"]); !isWhole || failed != "0" {
		return "counts.failed is " + said(counts["failed"]) + ", not 0", false
	}
	if passed, isWhole := wholeOf(counts["passed"]); !isWhole || passed == "0" || strings.HasPrefix(passed, "-") {
		return "counts.passed is " + said(counts["passed"]) + ", not above 0", false
	}
	if paths, isText := textOf(record["darwinPaths"]); !isText || !lowercaseHex64.MatchString(paths) {
		return "darwinPaths isn't 64 lowercase hex", false
	}
	tools, isObject := objectOf(record["tools"])
	if !isObject {
		return "tools isn't an object", false
	}
	extra := []string{}
	for key := range tools {
		if !slices.Contains(toolsKeys, key) {
			extra = append(extra, key)
		}
	}
	slices.Sort(extra)
	for _, key := range append(slices.Clone(toolsKeys), extra...) {
		want, isDeclared := declared[key]
		value, has := tools[key]
		text, isText := textOf(value)
		switch {
		case !isDeclared:
			return "tools." + key + " is " + said(value) + ", which the change's " + ToolsPath + " doesn't declare",
				true
		case !has:
			return "tools." + key + " is missing, the change's " + ToolsPath + " declares " + quoted(want), true
		case !isText || text != want:
			return "tools." + key + " is " + said(value) + ", the change's " + ToolsPath + " declares " + quoted(want),
				true
		}
	}
	// aCheck is what adamic c said on the Mac for each darwin .a, which ACheck judges by its own rules. A leg of a
	// change with no darwin .a may leave it out; one present is read whole or the record isn't green.
	if checked, has := record["aCheck"]; has {
		programs, isObject := objectOf(checked)
		if !isObject {
			return "aCheck isn't an object", false
		}
		for _, program := range slices.Sorted(maps.Keys(programs)) {
			recorded, isObject := objectOf(programs[program])
			_, isWhole := wholeOf(recorded["exit"])
			_, isText := textOf(recorded["errors"])
			if !isObject || !isWhole || !isText {
				return "aCheck " + program + " isn't an object of a whole number exit and a string errors", false
			}
		}
	}
	return "", false
}

// recordFailed says a record says its tests failed on the pool Mac, as run.py's darwinLegFailed reads it: its exit or
// its counts.failed is a whole number that isn't 0. That's the change's code failing, read from a record at the
// candidate's own darwinPaths (#ycqnr4b, Adamic Loom's ruling), so the change's red. Every other reason a record isn't
// green says the evidence is missing, never failed.
func recordFailed(record map[string]json.RawMessage) bool {
	if exit, isWhole := wholeOf(record["exit"]); isWhole && exit != "0" {
		return true
	}
	counts, isObject := objectOf(record["counts"])
	if !isObject {
		return false
	}
	failed, isWhole := wholeOf(counts["failed"])
	return isWhole && failed != "0"
}

// objectOf is value read as a JSON object, its fields as written, and whether it is one: null and every other kind of
// value are none, and so is an object with anything but space after it, as Python's json reads one value alone.
func objectOf(value []byte) (map[string]json.RawMessage, bool) {
	decoder := json.NewDecoder(bytes.NewReader(value))
	var object map[string]json.RawMessage
	if decoder.Decode(&object) != nil || object == nil {
		return nil, false
	}
	if _, extraError := decoder.Token(); !errors.Is(extraError, io.EOF) {
		return nil, false
	}
	return object, true
}

// textOf is value read as a JSON string, and whether it is one: null is none.
func textOf(value json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(value)
	var text string
	if !bytes.HasPrefix(trimmed, []byte(`"`)) || json.Unmarshal(trimmed, &text) != nil {
		return "", false
	}
	return text, true
}

// wholeOf is value as written when it is a whole number, -0 written as 0, and whether it is one: true is none, though
// Python's json reads it as one.
func wholeOf(value json.RawMessage) (string, bool) {
	written := string(bytes.TrimSpace(value))
	if !wholeNumber.MatchString(written) {
		return "", false
	}
	if written == "-0" {
		return "0", true
	}
	return written, true
}

// said is a JSON value as a record writes it, for a reason to name: "missing" for none.
func said(value json.RawMessage) string {
	if value == nil {
		return "missing"
	}
	var compacted bytes.Buffer
	if json.Compact(&compacted, value) != nil {
		return string(value)
	}
	return compacted.String()
}

// quoted is text as a JSON string, as said names a record's string.
func quoted(text string) string {
	encoded, encodeError := json.Marshal(text)
	if encodeError != nil {
		return text
	}
	return string(encoded)
}
