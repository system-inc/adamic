package forkanswers

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
)

// bundleFiles are the bundles BundlesDigest covers, in the order cohere's prettier.BundleFiles named them.
var bundleFiles = []string{
	"standalone.js",
	"plugins/estree.js",
	"plugins/typescript.js",
	"plugins/babel.js",
	"plugins/postcss.js",
	"plugins/markdown.js",
	"plugins/graphql.js",
	"plugins/yaml.js",
}

// partBudget is what a part's answers may take, in bytes, leaving PartLimit room for the part's own lines.
const partBudget = PartLimit - 2*1024

// Recorder collects the answers a record mode gets from the fork and writes them as a recording. Tests running in
// parallel may record into one Recorder.
type Recorder struct {
	directory string
	policy    Policy
	mutex     sync.Mutex
	answers   map[string]Answer
	questions map[string]Question
}

// Policy says whether the output the fork printed for question is kept as its Fingerprint rather than whole. A call
// site keeps a fingerprint only of an output its test compares for equality alone, and whole text wherever the text
// itself decides how a difference is read. A refusal always keeps its words.
type Policy func(question Question, output string) bool

// OutputsOver is the Policy that keeps each output longer than size bytes as its fingerprint.
func OutputsOver(size int) Policy {
	return func(_ Question, output string) bool { return len(output) > size }
}

// NewRecorder starts a recording into directory, of answers from the fork's bundles in the directory bundles, which
// must be the ones BundlesDigest names, keeping as fingerprints the outputs policy names (none, when it is nil).
// directory must be new or empty, so no part of an older recording survives beside the new one's.
func NewRecorder(directory string, bundles string, policy Policy) (*Recorder, error) {
	entries, readDirectoryError := os.ReadDir(directory)
	switch {
	case readDirectoryError == nil && len(entries) != 0:
		return nil, fmt.Errorf(
			"%s already holds %s, and a recording is written into a new directory",
			directory,
			entries[0].Name(),
		)
	case readDirectoryError != nil && !errors.Is(readDirectoryError, os.ErrNotExist):
		return nil, readDirectoryError
	}
	digest, digestError := DigestBundles(bundles)
	if digestError != nil {
		return nil, digestError
	}
	if digest != BundlesDigest {
		return nil, fmt.Errorf(
			"the bundles in %s digest to %s, and every recording is pinned to %s: lay the bundles of cohere "+
				"5360753e's Prettier fork",
			bundles,
			digest,
			BundlesDigest,
		)
	}
	return newRecorder(directory, policy), nil
}

// newRecorder is a Recorder into directory under policy, its bundles already held to BundlesDigest.
func newRecorder(directory string, policy Policy) *Recorder {
	return &Recorder{directory: directory, policy: policy, answers: map[string]Answer{}, questions: map[string]Question{}}
}

// DigestBundles is the digest of the fork's bundles in directory, as cohere's prettier.DigestBundles took it: each
// bundle's name and length, then its bytes, in bundleFiles' order.
func DigestBundles(directory string) (string, error) {
	hash := sha256.New()
	for _, name := range bundleFiles {
		contents, readError := os.ReadFile(filepath.Join(directory, filepath.FromSlash(name)))
		if readError != nil {
			return "", fmt.Errorf("the fork's bundle %s: %w", name, readError)
		}
		fmt.Fprintf(hash, "%s\x00%d\x00", name, len(contents))
		hash.Write(contents)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// Record keeps the fork's answer to question, an output as its fingerprint where the recorder's policy says so. A
// question asked twice must get the same answer, and two questions whose keys meet are refused, since one recorded
// answer would stand for both.
func (recorder *Recorder) Record(question Question, answer Answer) error {
	if validateError := answer.validate(); validateError != nil {
		return fmt.Errorf("the fork's answer to %q %w", question.Input, validateError)
	}
	if answer.Output != nil && recorder.policy != nil && recorder.policy(question, *answer.Output) {
		answer = Fingerprinted(*answer.Output)
	}
	key := question.Key()
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	if earlier, recorded := recorder.questions[key]; recorded {
		if earlier != question {
			return fmt.Errorf("%q and %q share the key %s", earlier.Input, question.Input, key)
		}
		if earlierAnswer := recorder.answers[key]; earlierAnswer.kind() != answer.kind() ||
			earlierAnswer.text() != answer.text() {
			return fmt.Errorf("the fork answered %q twice, as %s and as %s", question.Input, earlierAnswer, answer)
		}
		return nil
	}
	recorder.questions[key] = question
	recorder.answers[key] = answer
	return nil
}

// Write writes the recording: its answers in key order, a line each, in parts under PartLimit, an answer too long for
// what is left of a part continued in the next.
func (recorder *Recorder) Write() error {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	if len(recorder.answers) == 0 {
		return fmt.Errorf("%s: nothing was recorded", recorder.directory)
	}
	keys := make([]string, 0, len(recorder.answers))
	for key := range recorder.answers {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var parts [][]string
	var lines []string
	used := 0
	for _, key := range keys {
		answer := recorder.answers[key]
		text := answer.text()
		for {
			line, rest, fitted, lineError := fitting(key, answer.kind(), text, partBudget-used)
			if lineError != nil {
				return lineError
			}
			if !fitted {
				if len(lines) == 0 {
					return fmt.Errorf("the answer for key %s can't begin in an empty part", key)
				}
				parts = append(parts, lines)
				lines, used = nil, 0
				continue
			}
			lines = append(lines, line)
			used += len(line) + len("  ,\n")
			if rest == "" {
				break
			}
			text = rest
		}
	}
	parts = append(parts, lines)
	if makeError := os.MkdirAll(recorder.directory, 0o755); makeError != nil {
		return makeError
	}
	for index, partLines := range parts {
		var contents strings.Builder
		fmt.Fprintf(
			&contents,
			"{\n \"digest\": %q,\n \"part\": %d,\n \"parts\": %d,\n \"answers\": [\n  %s\n ]\n}\n",
			BundlesDigest,
			index+1,
			len(parts),
			strings.Join(partLines, ",\n  "),
		)
		if contents.Len() >= PartLimit {
			return fmt.Errorf(
				"part %d came to %d bytes, over the %d a part stays under",
				index+1,
				contents.Len(),
				PartLimit,
			)
		}
		path := filepath.Join(recorder.directory, fmt.Sprintf("part_%d.json", index+1))
		if writeError := os.WriteFile(path, []byte(contents.String()), 0o644); writeError != nil {
			return writeError
		}
	}
	return nil
}

// fitting is the line that writes the longest beginning of text, the answer of kind for key, in room bytes or fewer,
// and the text left after it, which the next line continues. fitted is false when not even its first character fits,
// and when a fingerprint, which is never split, doesn't fit whole.
func fitting(key string, kind string, text string, room int) (line string, rest string, fitted bool, lineError error) {
	encoded := func(piece string, continues bool) (string, error) {
		written := entry{Key: key, Continues: continues}
		switch kind {
		case "error":
			written.Error = &piece
		case "fingerprint":
			written.Fingerprint = &piece
		default:
			written.Output = &piece
		}
		var buffer bytes.Buffer
		encoder := json.NewEncoder(&buffer)
		// Left as they are, so a part reads in review as the fork printed it.
		encoder.SetEscapeHTML(false)
		if encodeError := encoder.Encode(written); encodeError != nil {
			return "", encodeError
		}
		return strings.TrimSuffix(buffer.String(), "\n"), nil
	}
	// A line is never shorter than its text, so a text longer than room needs no try at fitting whole.
	if len(text) <= room {
		whole, encodeError := encoded(text, false)
		if encodeError != nil || len(whole) <= room {
			return whole, "", encodeError == nil, encodeError
		}
	}
	if kind == "fingerprint" {
		return "", text, false, nil
	}
	// The ends of the characters, where a piece may end, as far as room reaches; a piece ending mid-character would
	// not be UTF-8.
	var ends []int
	for offset := range text {
		if offset > room {
			break
		}
		if offset > 0 {
			ends = append(ends, offset)
		}
	}
	// The pieces' lines grow with their length, so the longest that fits is found by halving.
	var searchError error
	count := sort.Search(len(ends), func(index int) bool {
		piece, pieceError := encoded(text[:ends[index]], true)
		if pieceError != nil {
			searchError = pieceError
		}
		return len(piece) > room
	})
	if searchError != nil {
		return "", "", false, searchError
	}
	if count == 0 {
		return "", text, false, nil
	}
	line, encodeError := encoded(text[:ends[count-1]], true)
	return line, text[ends[count-1]:], encodeError == nil, encodeError
}
