package forkanswers

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// partName is a part's file name in a recording, its number in the one group.
var partName = regexp.MustCompile(`^part_([1-9][0-9]*)\.json$`)

// keyPattern is the shape of a Key.
var keyPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Recording is one recorded set of the fork's answers. Its answers are only read, so tests running in parallel share
// it freely; what each asks for is kept under the mutex, so the recording can say at the end what nothing asked for.
type Recording struct {
	test      testing.TB
	directory string
	answers   map[string]Answer
	mutex     sync.Mutex
	asked     map[string]bool
}

// Open reads the recording in directory, failing the test when it can't. When the test ends clean, every answer the
// recording holds must have been asked for.
func Open(test testing.TB, directory string) *Recording {
	test.Helper()
	answers, readError := read(directory)
	if readError != nil {
		test.Fatal(readError)
	}
	recording := &Recording{test: test, directory: directory, answers: answers, asked: map[string]bool{}}
	test.Cleanup(recording.requireEveryAnswerAsked)
	return recording
}

// Answer is the recorded answer to question, which the test names name in a failure. A question the recording never
// answered fails the test and is reported as not recorded: its input is new or changed since the recording, and the
// fork that answered is gone.
func (recording *Recording) Answer(name string, question Question) (Answer, bool) {
	key := question.Key()
	answer, recorded := recording.answers[key]
	if !recorded {
		recording.test.Errorf(
			"%s holds no answer for %s (key %s), so it is new or changed since the fork answered, and the fork's "+
				"bundles are gone from cohere",
			recording.directory,
			name,
			key,
		)
		return Answer{}, false
	}
	recording.mutex.Lock()
	recording.asked[key] = true
	recording.mutex.Unlock()
	return answer, true
}

// requireEveryAnswerAsked fails the test for each answer the recording holds that nothing asked for: the input it was
// recorded for is gone or changed, so the answer compares against nothing. Only a whole clean run judges it. A test
// that failed or skipped may have stopped before asking, and a run filtered to some subtests (a pattern for test.run
// or test.skip naming one, with a slash) leaves the others' answers unasked.
func (recording *Recording) requireEveryAnswerAsked() {
	if recording.test.Failed() || recording.test.Skipped() || filteredToSubtests() {
		return
	}
	recording.mutex.Lock()
	defer recording.mutex.Unlock()
	var unasked []string
	for key := range recording.answers {
		if !recording.asked[key] {
			unasked = append(unasked, key)
		}
	}
	slices.Sort(unasked)
	for _, key := range unasked {
		recording.test.Errorf(
			"%s holds an answer for key %s that nothing here asked for, so its input is gone or changed: record again",
			recording.directory,
			key,
		)
	}
}

// filteredToSubtests says the run names subtests in test.run or test.skip, so a test runs only some of its subtests and
// the rest leave their answers unasked.
func filteredToSubtests() bool {
	for _, name := range []string{"test.run", "test.skip"} {
		if pattern := flag.Lookup(name); pattern != nil && strings.Contains(pattern.Value.String(), "/") {
			return true
		}
	}
	return false
}

// read is the answers of the recording in directory: part_1.json up to the count on disk, each under PartLimit,
// stamped with BundlesDigest and saying it is its own number of that count. Anything else there is refused, so a part
// deleted, a part added without renumbering the rest, a compressed file or a stray one fails rather than reading as
// fewer answers.
func read(directory string) (map[string]Answer, error) {
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		return nil, fmt.Errorf("%s holds no recorded answers of the fork (%w)", directory, readDirectoryError)
	}
	// A file whose name starts with a dot is the disk's, never a part: macOS's Finder leaves a .DS_Store in any
	// directory it shows, and git ignores it, so it would fail the test on one machine and nowhere else.
	entries = slices.DeleteFunc(entries, func(entry os.DirEntry) bool { return strings.HasPrefix(entry.Name(), ".") })
	if len(entries) == 0 {
		return nil, fmt.Errorf("%s holds no parts", directory)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".gz") {
			return nil, fmt.Errorf(
				"%s is compressed, and compressed fixtures never land on a public repository: keep it as plain JSON, "+
					"in part_<n>.json files under 50 KB",
				filepath.Join(directory, entry.Name()),
			)
		}
		match := partName.FindStringSubmatch(entry.Name())
		if match == nil || !entry.Type().IsRegular() {
			return nil, fmt.Errorf("%s holds %s, and a recording holds only part_<n>.json files", directory, entry.Name())
		}
		// Ignored: the pattern admits only digits, so the number always parses.
		number, _ := strconv.Atoi(match[1])
		if number > len(entries) {
			return nil, fmt.Errorf(
				"%s holds %d files and %s among them, so a part before it is missing",
				directory,
				len(entries),
				entry.Name(),
			)
		}
	}
	answers := map[string]Answer{}
	var pending *entry
	for number := 1; number <= len(entries); number++ {
		path := filepath.Join(directory, fmt.Sprintf("part_%d.json", number))
		contents, decodeError := decode(path)
		if decodeError != nil {
			return nil, decodeError
		}
		if contents.Part != number || contents.Parts != len(entries) {
			return nil, fmt.Errorf(
				"%s says it is part %d of %d, and it is part %d of the %d on disk",
				path,
				contents.Part,
				contents.Parts,
				number,
				len(entries),
			)
		}
		for _, piece := range contents.Answers {
			if !keyPattern.MatchString(piece.Key) {
				return nil, fmt.Errorf("%s holds an answer under %q, which is no key", path, piece.Key)
			}
			if validateError := piece.answer().validate(); validateError != nil {
				return nil, fmt.Errorf("%s: the answer for key %s %w", path, piece.Key, validateError)
			}
			if piece.Fingerprint != nil && piece.Continues {
				return nil, fmt.Errorf("%s: the fingerprint for key %s continues, and a fingerprint is whole", path, piece.Key)
			}
			if pending == nil {
				if _, repeated := answers[piece.Key]; repeated {
					return nil, fmt.Errorf("%s answers key %s, which an earlier answer gives too", path, piece.Key)
				}
				started := piece
				pending = &started
			} else {
				if piece.Key != pending.Key || piece.answer().kind() != pending.answer().kind() {
					return nil, fmt.Errorf(
						"%s: the answer for key %s continues, and the next entry is key %s's",
						path,
						pending.Key,
						piece.Key,
					)
				}
				pending = joined(pending, piece)
			}
			if piece.Continues {
				continue
			}
			answers[pending.Key] = pending.answer()
			pending = nil
		}
	}
	if pending != nil {
		return nil, fmt.Errorf("%s: the answer for key %s continues past the last part", directory, pending.Key)
	}
	return answers, nil
}

// joined is the answer begun in pending with piece's text after its own.
func joined(pending *entry, piece entry) *entry {
	if pending.Error != nil {
		text := *pending.Error + *piece.Error
		return &entry{Key: pending.Key, Error: &text}
	}
	text := *pending.Output + *piece.Output
	return &entry{Key: pending.Key, Output: &text}
}

// decode is the part at path, refused when it is at or over PartLimit, holds a field it does not declare or anything
// after its one value, or is stamped with any digest but BundlesDigest.
func decode(path string) (part, error) {
	var contents part
	data, readError := os.ReadFile(path)
	if readError != nil {
		return contents, readError
	}
	if len(data) >= PartLimit {
		return contents, fmt.Errorf("%s is %d bytes, and a part stays under %d", path, len(data), PartLimit)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&contents); decodeError != nil {
		return contents, fmt.Errorf("%s is no part of a recording: %w", path, decodeError)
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
