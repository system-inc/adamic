package fork_answers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// groupName is a recording's file name, its group's name and .json.
var groupName = regexp.MustCompile(`^[a-z0-9_]+\.json$`)

// keyPattern is the shape of a Key.
var keyPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

// recorded is one case's entry as a recording holds it: the key of what it asked, its answer, and the file it is in.
type recorded struct {
	key    string
	answer Answer
	file   string
}

// Recording is one recorded set of the fork's answers, by case. It is only read, so tests running in parallel share
// it freely.
type Recording struct {
	test      testing.TB
	directory string
	answers   map[string]recorded
}

// Open reads the recording in directory, every <group>.json in it, failing the test when it can't. It only reads: a
// test asking part of a recording, one shard of many, reads this way, and the family's union test holds the whole
// recording to the whole set of questions (RequireExactly).
func Open(test testing.TB, directory string) *Recording {
	test.Helper()
	answers, readError := read(directory)
	if readError != nil {
		test.Fatal(readError)
	}
	return &Recording{test: test, directory: directory, answers: answers}
}

// Answer is the recorded answer to the case the test names name, which asked question. A case the recording never
// answered, or answered for another question, fails the test and is reported as not recorded: its input is new or
// changed since the recording, and the fork that answered is gone.
func (recording *Recording) Answer(name string, question Question) (Answer, bool) {
	recording.test.Helper()
	held, answered := recording.answers[name]
	if !answered {
		recording.test.Errorf(
			"%s holds no answer for %s, so it is new since the fork answered, and the fork's bundles are gone from "+
				"cohere",
			recording.directory,
			name,
		)
		return Answer{}, false
	}
	if key := question.Key(); held.key != key {
		recording.test.Errorf(
			"%s answers %s for key %s, and the case asks key %s: its input or options changed since the fork answered",
			held.file,
			name,
			held.key,
			key,
		)
		return Answer{}, false
	}
	return held.answer, true
}

// RequireExactly holds the whole recording to the whole set of cases that read it, asked, each case's name and its
// question, as the family's union test enumerates them from the same enumeration its shards use. It fails the test
// for each case with no answer, each answer recorded for another question, and each answer no case asks, naming each:
// a case dropped or changed leaves no answer behind that compares against nothing.
func (recording *Recording) RequireExactly(asked map[string]Question) {
	recording.test.Helper()
	names := make([]string, 0, len(asked))
	for name := range asked {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		held, answered := recording.answers[name]
		switch {
		case !answered:
			recording.test.Errorf("%s holds no answer for %s, which the union asks", recording.directory, name)
		case held.key != asked[name].Key():
			recording.test.Errorf(
				"%s answers %s for key %s, and the union asks it key %s",
				held.file,
				name,
				held.key,
				asked[name].Key(),
			)
		}
	}
	var unasked []string
	for name := range recording.answers {
		if _, isAsked := asked[name]; !isAsked {
			unasked = append(unasked, name)
		}
	}
	slices.Sort(unasked)
	for _, name := range unasked {
		recording.test.Errorf(
			"%s answers %s, which no case of the union asks, so its case is gone: record again",
			recording.answers[name].file,
			name,
		)
	}
}

// read is the answers of the recording in directory, by case: every <group>.json there, each under FileLimit and
// stamped with BundlesDigest. Anything else there is refused, a compressed file or a stray one, and so is a case two
// entries answer.
func read(directory string) (map[string]recorded, error) {
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		return nil, fmt.Errorf("%s holds no recorded answers of the fork (%w)", directory, readDirectoryError)
	}
	// A file whose name starts with a dot is the disk's, never a group: macOS's Finder leaves a .DS_Store in any
	// directory it shows, and git ignores it, so it would fail the test on one machine and nowhere else.
	entries = slices.DeleteFunc(entries, func(entry os.DirEntry) bool { return strings.HasPrefix(entry.Name(), ".") })
	if len(entries) == 0 {
		return nil, fmt.Errorf("%s holds no recorded answers of the fork", directory)
	}
	answers := map[string]recorded{}
	for _, entry := range entries {
		path := filepath.Join(directory, entry.Name())
		if strings.HasSuffix(entry.Name(), ".gz") {
			return nil, fmt.Errorf(
				"%s is compressed, and compressed fixtures never land on a public repository: keep it as plain JSON",
				path,
			)
		}
		if !groupName.MatchString(entry.Name()) || !entry.Type().IsRegular() {
			return nil, fmt.Errorf(
				"%s holds %s, and a recording holds only <group>.json files",
				directory,
				entry.Name(),
			)
		}
		contents, decodeError := decode(path)
		if decodeError != nil {
			return nil, decodeError
		}
		for _, line := range contents.Answers {
			switch {
			case line.Case == "":
				return nil, fmt.Errorf("%s holds an answer that names no case", path)
			case !keyPattern.MatchString(line.Key):
				return nil, fmt.Errorf("%s answers %s under %q, which is no key", path, line.Case, line.Key)
			}
			if validateError := line.answer().validate(); validateError != nil {
				return nil, fmt.Errorf("%s: the answer for %s %w", path, line.Case, validateError)
			}
			if earlier, repeated := answers[line.Case]; repeated {
				return nil, fmt.Errorf("%s answers %s, which %s answers too", path, line.Case, earlier.file)
			}
			answers[line.Case] = recorded{key: line.Key, answer: line.answer(), file: path}
		}
	}
	return answers, nil
}

// decode is the file at path, refused when it is at or over FileLimit, holds a field it does not declare or anything
// after its one value, or is stamped with any digest but BundlesDigest.
func decode(path string) (file, error) {
	var contents file
	data, readError := os.ReadFile(path)
	if readError != nil {
		return contents, readError
	}
	if len(data) >= FileLimit {
		return contents, fmt.Errorf("%s is %d bytes, and a recording's file stays under %d", path, len(data), FileLimit)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&contents); decodeError != nil {
		return contents, fmt.Errorf("%s is no recording of the fork's answers: %w", path, decodeError)
	}
	var trailing json.RawMessage
	switch trailingError := decoder.Decode(&trailing); {
	case trailingError == nil:
		return contents, fmt.Errorf("%s holds more than one JSON value", path)
	case !errors.Is(trailingError, io.EOF):
		return contents, fmt.Errorf("%s: %w", path, trailingError)
	}
	if contents.Digest != BundlesDigest {
		return contents, fmt.Errorf(
			"%s was recorded from Prettier bundles %s, and every recording is pinned to %s",
			path,
			contents.Digest,
			BundlesDigest,
		)
	}
	return contents, nil
}
