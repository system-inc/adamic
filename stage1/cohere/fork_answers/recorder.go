package fork_answers

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

// group is a group's name, which names its file.
var group = regexp.MustCompile(`^[a-z0-9_]+$`)

// recordedCase is one case a Recorder holds: its group, its question and the fork's answer.
type recordedCase struct {
	group    string
	question Question
	answer   Answer
}

// Recorder collects the answers a record mode gets from the fork and writes them as a recording. Tests running in
// parallel may record into one Recorder.
type Recorder struct {
	directory string
	mutex     sync.Mutex
	cases     map[string]recordedCase
}

// NewRecorder starts a recording into directory, of answers from the fork's bundles in the directory bundles, which
// must be the ones BundlesDigest names. directory must be new or empty, so no file of an older recording survives
// beside the new one's.
func NewRecorder(directory string, bundles string) (*Recorder, error) {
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
	return newRecorder(directory), nil
}

// newRecorder is a Recorder into directory, its bundles already held to BundlesDigest.
func newRecorder(directory string) *Recorder {
	return &Recorder{directory: directory, cases: map[string]recordedCase{}}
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

// Record keeps the fork's answer to the case name, which asked question, in the file of groupName. A case recorded
// twice must be the same case with the same answer.
func (recorder *Recorder) Record(groupName string, name string, question Question, answer Answer) error {
	if !group.MatchString(groupName) {
		return fmt.Errorf("%s: %q is no group's name, which is lower-case letters, digits and _", name, groupName)
	}
	if name == "" {
		return errors.New("an answer names no case")
	}
	if validateError := answer.validate(); validateError != nil {
		return fmt.Errorf("the fork's answer for %s %w", name, validateError)
	}
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	if earlier, recorded := recorder.cases[name]; recorded {
		if earlier.group != groupName || earlier.question != question || !earlier.answer.same(answer) {
			return fmt.Errorf("%s is recorded twice, as %s and as %s", name, earlier.answer, answer)
		}
		return nil
	}
	recorder.cases[name] = recordedCase{group: groupName, question: question, answer: answer}
	return nil
}

// Write writes the recording: a file for each group, <group>.json, its answers in case order, a line each. A group
// whose file would reach FileLimit is refused, never split: cut it to the cases that earn their place.
func (recorder *Recorder) Write() error {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	if len(recorder.cases) == 0 {
		return fmt.Errorf("%s: nothing was recorded", recorder.directory)
	}
	lines := map[string][]string{}
	names := make([]string, 0, len(recorder.cases))
	for name := range recorder.cases {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		held := recorder.cases[name]
		line, encodeError := encoded(entry{
			Case:   name,
			Key:    held.question.Key(),
			Output: held.answer.Output,
			Error:  held.answer.Error,
		})
		if encodeError != nil {
			return encodeError
		}
		lines[held.group] = append(lines[held.group], line)
	}
	if makeError := os.MkdirAll(recorder.directory, 0o755); makeError != nil {
		return makeError
	}
	groups := make([]string, 0, len(lines))
	for groupName := range lines {
		groups = append(groups, groupName)
	}
	slices.Sort(groups)
	for _, groupName := range groups {
		var contents strings.Builder
		fmt.Fprintf(
			&contents,
			"{\n \"digest\": %q,\n \"answers\": [\n  %s\n ]\n}\n",
			BundlesDigest,
			strings.Join(lines[groupName], ",\n  "),
		)
		if contents.Len() >= FileLimit {
			return fmt.Errorf(
				"%s's file would be %d bytes, and a recording's file stays under %d: cut the group to the cases "+
					"that earn their place",
				groupName,
				contents.Len(),
				FileLimit,
			)
		}
		path := filepath.Join(recorder.directory, groupName+".json")
		if writeError := os.WriteFile(path, []byte(contents.String()), 0o644); writeError != nil {
			return writeError
		}
	}
	return nil
}

// encoded is line as one line of a recording's file, with <, > and & left as they are, so the file reads in review as
// the fork printed it.
func encoded(line entry) (string, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if encodeError := encoder.Encode(line); encodeError != nil {
		return "", encodeError
	}
	return strings.TrimSuffix(buffer.String(), "\n"), nil
}
