package forkanswers

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// observed is a testing.TB that keeps what a recording reports and the cleanups it registers, so a test can hold the
// reports to what they should be. Anything else goes to the test that made it.
type observed struct {
	testing.TB
	reports  []string
	cleanups []func()
}

func (test *observed) Helper() {}

func (test *observed) Errorf(format string, arguments ...any) {
	test.reports = append(test.reports, fmt.Sprintf(format, arguments...))
}

func (test *observed) Cleanup(cleanup func()) { test.cleanups = append(test.cleanups, cleanup) }

func (test *observed) Failed() bool { return len(test.reports) != 0 }

func (test *observed) Skipped() bool { return false }

// finish runs the cleanups the recording registered, as the end of a test would.
func (test *observed) finish() {
	for _, cleanup := range test.cleanups {
		cleanup()
	}
}

// longText is text past several parts, with what JSON escapes and what it leaves alone: quotes, backslashes, controls,
// a NUL, characters of every UTF-8 length, a line separator, and <, > and &.
func longText(size int) string {
	var builder strings.Builder
	for builder.Len() < size {
		builder.WriteString("query { a(b: \"q\\\" é 😀 漢\") }\n\t\r\x00 <&>")
	}
	return builder.String()
}

// questionsAndAnswers are a recording's worth of each kind of answer: short and empty outputs, a refusal, and an
// output and a refusal each too long for one part.
func questionsAndAnswers() map[Question]Answer {
	return map[Question]Answer{
		{Options: "narrow", Input: "query{a}"}:   Printed("query {\n  a\n}\n"),
		{Options: "defaults", Input: "query{a}"}: Printed("query {\n    a\n}\n"),
		{Options: "defaults", Input: ""}:         Printed(""),
		{Options: "defaults", Input: "query{"}:   Refusal("Syntax Error: Expected Name, found <EOF>. (1:7)"),
		{Options: "defaults", Input: "long"}:     Printed(longText(3 * PartLimit)),
		{Options: "tabs", Input: "long"}:         Refusal(longText(PartLimit + 1)),
		{Options: "tight", Input: "long"}:        Fingerprinted(longText(PartLimit)),
	}
}

// written records every answer in questionsAndAnswers into a new directory and returns it.
func written(test *testing.T) string {
	test.Helper()
	directory := filepath.Join(test.TempDir(), "recording")
	recorder := newRecorder(directory, nil)
	for question, answer := range questionsAndAnswers() {
		if recordError := recorder.Record(question, answer); recordError != nil {
			test.Fatal(recordError)
		}
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	return directory
}

// copied is a copy of the recording in directory, to change without touching the original.
func copied(test *testing.T, directory string) string {
	test.Helper()
	duplicate := filepath.Join(test.TempDir(), "recording")
	if makeError := os.MkdirAll(duplicate, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	for _, entry := range entries {
		data, readError := os.ReadFile(filepath.Join(directory, entry.Name()))
		if readError != nil {
			test.Fatal(readError)
		}
		if writeError := os.WriteFile(filepath.Join(duplicate, entry.Name()), data, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	return duplicate
}

// partCount is how many parts the recording in directory has.
func partCount(test *testing.T, directory string) int {
	test.Helper()
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	return len(entries)
}

// Every answer reads back byte for byte, long ones across parts, each part under the limit, and the same answers
// write the same bytes.
func TestARecordingReadsBackEveryAnswer(test *testing.T) {
	test.Parallel()
	directory := written(test)
	parts := partCount(test, directory)
	if parts < 4 {
		test.Fatalf("%d parts, and the long answers take more than three", parts)
	}
	continued := false
	for number := 1; number <= parts; number++ {
		data, readError := os.ReadFile(filepath.Join(directory, fmt.Sprintf("part_%d.json", number)))
		if readError != nil {
			test.Fatal(readError)
		}
		if len(data) >= PartLimit {
			test.Errorf("part_%d.json is %d bytes", number, len(data))
		}
		continued = continued || strings.Contains(string(data), `"continues":true`)
	}
	if !continued {
		test.Error("no answer continues into another part")
	}
	reader := &observed{TB: test}
	recording := Open(reader, directory)
	for question, want := range questionsAndAnswers() {
		got, recorded := recording.Answer(question.Input, question)
		if !recorded || got.kind() != want.kind() || got.text() != want.text() {
			test.Errorf("%q under %s read back as %s", question.Input, question.Options, got)
		}
	}
	reader.finish()
	if len(reader.reports) != 0 {
		test.Errorf("a recording asked for every answer reported %q", reader.reports)
	}
	again := written(test)
	for number := 1; number <= parts; number++ {
		name := fmt.Sprintf("part_%d.json", number)
		first, firstError := os.ReadFile(filepath.Join(directory, name))
		second, secondError := os.ReadFile(filepath.Join(again, name))
		if firstError != nil || secondError != nil || string(first) != string(second) {
			test.Errorf("%s differs between two recordings of the same answers", name)
		}
	}
}

// A recording that does not add up is refused, rather than read as fewer or other answers: a part missing at either
// end or between, a stray file, a compressed file, a part numbered wrong, another stamp, a part over the limit, an
// answer twice, an answer cut off at the end, an answer that is neither kind, and a field no part declares.
func TestARecordingThatDoesNotAddUpIsRefused(test *testing.T) {
	test.Parallel()
	original := written(test)
	parts := partCount(test, original)
	last := fmt.Sprintf("part_%d.json", parts)
	edit := func(directory string, name string, from string, to string) {
		test.Helper()
		path := filepath.Join(directory, name)
		data, readError := os.ReadFile(path)
		if readError != nil {
			test.Fatal(readError)
		}
		if !strings.Contains(string(data), from) {
			test.Fatalf("%s holds no %q", name, from)
		}
		if writeError := os.WriteFile(path, []byte(strings.Replace(string(data), from, to, 1)), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	remove := func(directory string, name string) {
		test.Helper()
		if removeError := os.Remove(filepath.Join(directory, name)); removeError != nil {
			test.Fatal(removeError)
		}
	}
	add := func(directory string, name string, contents string) {
		test.Helper()
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(contents), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	// wholeAnswer is the shortest line in the recording that holds a whole answer, and the part it is in, so a copy
	// of it keeps its part under the limit.
	wholeAnswer := func(directory string) (string, string) {
		test.Helper()
		shortestName, shortest := "", ""
		for number := 1; number <= parts; number++ {
			name := fmt.Sprintf("part_%d.json", number)
			data, readError := os.ReadFile(filepath.Join(directory, name))
			if readError != nil {
				test.Fatal(readError)
			}
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSuffix(line, ",")
				if strings.HasPrefix(line, `  {"key":`) && !strings.Contains(line, `"continues":true`) &&
					(shortest == "" || len(line) < len(shortest)) {
					shortestName, shortest = name, line
				}
			}
		}
		if shortest == "" {
			test.Fatal("the recording holds no whole answer")
		}
		return shortestName, shortest
	}
	for _, refused := range []struct {
		name   string
		change func(directory string)
		words  string
	}{
		{"the last part missing", func(directory string) { remove(directory, last) }, "on disk"},
		{"the first part missing", func(directory string) { remove(directory, "part_1.json") }, "is missing"},
		{"a middle part missing", func(directory string) { remove(directory, "part_2.json") }, "is missing"},
		{"a stray file", func(directory string) { add(directory, "notes.txt", "") }, "holds only part_<n>.json"},
		{"a compressed part", func(directory string) { add(directory, "part_9.json.gz", "") }, "compressed"},
		{"a part that says another number", func(directory string) {
			edit(directory, "part_2.json", `"part": 2,`, `"part": 3,`)
		}, "says it is part 3"},
		{"another stamp", func(directory string) {
			edit(directory, "part_1.json", BundlesDigest, strings.Repeat("0", 64))
		}, "pinned to"},
		{"a part over the limit", func(directory string) {
			edit(directory, "part_1.json", "\n ]\n}", "\n ]"+strings.Repeat(" ", PartLimit)+"\n}")
		}, "stays under"},
		{"an answer twice", func(directory string) {
			name, line := wholeAnswer(directory)
			edit(directory, name, line, line+",\n"+line)
		}, "gives too"},
		{"an answer cut off at the end", func(directory string) {
			for number := 1; number <= parts; number++ {
				edit(directory, fmt.Sprintf("part_%d.json", number), fmt.Sprintf(`"parts": %d,`, parts),
					fmt.Sprintf(`"parts": %d,`, parts+1))
			}
			add(directory, fmt.Sprintf("part_%d.json", parts+1), fmt.Sprintf(
				"{\"digest\": %q, \"part\": %d, \"parts\": %d, \"answers\": [{\"key\": \"%s\", \"output\": \"x\", "+
					"\"continues\": true}]}",
				BundlesDigest, parts+1, parts+1, strings.Repeat("f", 16),
			))
		}, "continues past the last part"},
		{"an answer that is neither kind", func(directory string) {
			name, line := wholeAnswer(directory)
			edit(directory, name, line, line+",\n  {\"key\": \""+strings.Repeat("e", 16)+"\"}")
		}, "none of an output, an error and a fingerprint"},
		{"an answer of two kinds", func(directory string) {
			name, line := wholeAnswer(directory)
			edit(directory, name, line, line+",\n  {\"key\": \""+strings.Repeat("e", 16)+"\", \"output\": \"x\", "+
				"\"fingerprint\": \""+Fingerprint("x")+"\"}")
		}, "more than one of an output, an error and a fingerprint"},
		{"a fingerprint of another shape", func(directory string) {
			name, line := wholeAnswer(directory)
			edit(directory, name, line, line+",\n  {\"key\": \""+strings.Repeat("e", 16)+"\", \"fingerprint\": \"x:1\"}")
		}, "no SHA-256"},
		{"a fingerprint that continues", func(directory string) {
			name, line := wholeAnswer(directory)
			edit(directory, name, line, line+",\n  {\"key\": \""+strings.Repeat("e", 16)+"\", \"fingerprint\": \""+
				Fingerprint("x")+"\", \"continues\": true}")
		}, "a fingerprint is whole"},
		{"a field no part declares", func(directory string) {
			edit(directory, "part_1.json", `"part": 1,`, `"part": 1, "about": "",`)
		}, "unknown field"},
	} {
		directory := copied(test, original)
		refused.change(directory)
		if _, readError := read(directory); readError == nil || !strings.Contains(readError.Error(), refused.words) {
			test.Errorf("%s: read as %v, and it is refused saying %q", refused.name, readError, refused.words)
		}
	}
	// The control: the original reads.
	if _, readError := read(original); readError != nil {
		test.Fatal(readError)
	}
}

// A question the recording never answered fails the test, naming the input, and an answer nothing asked for fails it
// at the end, naming the key; a test that failed already is not judged for what it didn't ask.
func TestAQuestionOrAnAnswerLeftOverFails(test *testing.T) {
	test.Parallel()
	directory := written(test)
	unanswered := &observed{TB: test}
	recording := Open(unanswered, directory)
	if _, recorded := recording.Answer("the new input", Question{Options: "defaults", Input: "query{new}"}); recorded {
		test.Fatal("an input never recorded was answered")
	}
	unanswered.finish()
	if len(unanswered.reports) != 1 || !strings.Contains(unanswered.reports[0], "the new input") {
		test.Errorf("an unrecorded input reported %q", unanswered.reports)
	}
	leftOver := &observed{TB: test}
	recording = Open(leftOver, directory)
	var skipped Question
	for question := range questionsAndAnswers() {
		if skipped == (Question{}) {
			skipped = question
			continue
		}
		recording.Answer(question.Input, question)
	}
	leftOver.finish()
	if len(leftOver.reports) != 1 || !strings.Contains(leftOver.reports[0], skipped.Key()) {
		test.Errorf("an answer nothing asked for, key %s, reported %q", skipped.Key(), leftOver.reports)
	}
}

// The recorder keeps only what it can write back byte for byte, one answer a question, and records only into a new
// directory, from the fork's own bundles.
func TestTheRecorderRefusesWhatItCannotKeep(test *testing.T) {
	test.Parallel()
	recorder := newRecorder(filepath.Join(test.TempDir(), "recording"), nil)
	question := Question{Options: "defaults", Input: "query{a}"}
	if recordError := recorder.Record(question, Printed("query {\n    a\n}\n")); recordError != nil {
		test.Fatal(recordError)
	}
	if recordError := recorder.Record(question, Printed("query {\n    a\n}\n")); recordError != nil {
		test.Errorf("the same answer twice was refused: %v", recordError)
	}
	for _, refused := range []struct {
		name   string
		answer Answer
		words  string
	}{
		{"another answer to the same question", Printed("query { a }\n"), "answered"},
		{"text that isn't UTF-8", Printed("\xff"), "UTF-8"},
		{"a refusal with no message", Refusal(""), "no message"},
		{"no answer", Answer{}, "none of"},
	} {
		if recordError := recorder.Record(question, refused.answer); recordError == nil ||
			!strings.Contains(recordError.Error(), refused.words) {
			test.Errorf("%s: recorded as %v", refused.name, recordError)
		}
	}
	held := filepath.Join(test.TempDir(), "held")
	if makeError := os.MkdirAll(held, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(filepath.Join(held, "part_1.json"), nil, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if _, recorderError := NewRecorder(held, test.TempDir(), nil); recorderError == nil ||
		!strings.Contains(recorderError.Error(), "new directory") {
		test.Errorf("a directory holding a part was recorded into: %v", recorderError)
	}
	bundles := test.TempDir()
	if _, recorderError := NewRecorder(filepath.Join(test.TempDir(), "new"), bundles, nil); recorderError == nil ||
		!strings.Contains(recorderError.Error(), "standalone.js") {
		test.Errorf("a directory with no bundles was recorded from: %v", recorderError)
	}
	for _, name := range bundleFiles {
		path := filepath.Join(bundles, filepath.FromSlash(name))
		if makeError := os.MkdirAll(filepath.Dir(path), 0o755); makeError != nil {
			test.Fatal(makeError)
		}
		if writeError := os.WriteFile(path, []byte(name), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	if _, recorderError := NewRecorder(filepath.Join(test.TempDir(), "new"), bundles, nil); recorderError == nil ||
		!strings.Contains(recorderError.Error(), "pinned to") {
		test.Errorf("bundles other than the fork's were recorded from: %v", recorderError)
	}
}

// A fingerprint matches only the text it was taken from: a one-byte change to the text, or a length other than the
// text's, reads as a mismatch, as an output's does byte for byte, and a refusal matches no text.
func TestAFingerprintMatchesOnlyItsText(test *testing.T) {
	test.Parallel()
	text := longText(PartLimit)
	changed := strings.Replace(text, "query", "qwery", 1)
	sum, _, _ := strings.Cut(Fingerprint(text), ":")
	wrongLength := fmt.Sprintf("%s:%d", sum, len(text)+1)
	for _, check := range []struct {
		name   string
		answer Answer
		text   string
		want   bool
	}{
		{"a fingerprint against its text", Fingerprinted(text), text, true},
		{"a fingerprint against its text with one byte changed", Fingerprinted(text), changed, false},
		{"a fingerprint with the text's hash and another length", Answer{Fingerprint: &wrongLength}, text, false},
		{"an output against its text", Printed(text), text, true},
		{"an output against its text with one byte changed", Printed(text), changed, false},
		{"a refusal against its own words", Refusal(text), text, false},
	} {
		if got := check.answer.Matches(check.text); got != check.want {
			test.Errorf("%s: Matches is %v", check.name, got)
		}
	}
	if validateError := (Answer{Output: &text, Fingerprint: &wrongLength}).validate(); validateError == nil {
		test.Error("an answer holding an output and a fingerprint is valid")
	}
}

// The recorder keeps as fingerprints the outputs its policy names and no others, and a refusal keeps its words
// whatever the policy says.
func TestTheRecorderKeepsWhatItsPolicyNames(test *testing.T) {
	test.Parallel()
	directory := filepath.Join(test.TempDir(), "recording")
	recorder := newRecorder(directory, OutputsOver(100))
	short := Question{Options: "defaults", Input: "short"}
	long := Question{Options: "defaults", Input: "long"}
	refused := Question{Options: "defaults", Input: "refused"}
	longOutput := longText(PartLimit)
	for question, answer := range map[Question]Answer{
		short:   Printed("query {\n    a\n}\n"),
		long:    Printed(longOutput),
		refused: Refusal(longText(200)),
	} {
		if recordError := recorder.Record(question, answer); recordError != nil {
			test.Fatal(recordError)
		}
	}
	if writeError := recorder.Write(); writeError != nil {
		test.Fatal(writeError)
	}
	recording := Open(test, directory)
	if answer, _ := recording.Answer("short", short); answer.Output == nil || !answer.Matches("query {\n    a\n}\n") {
		test.Errorf("a short output read back as %s", answer)
	}
	answer, _ := recording.Answer("long", long)
	if answer.Fingerprint == nil || !answer.Matches(longOutput) ||
		answer.Matches(strings.Replace(longOutput, "query", "qwery", 1)) {
		test.Errorf("a long output read back as %s", answer)
	}
	if answer, _ := recording.Answer("refused", refused); !answer.IsRefusal() || *answer.Error != longText(200) {
		test.Errorf("a long refusal read back as %s", answer)
	}
	if partCount(test, directory) != 1 {
		test.Errorf("a fingerprinted recording took %d parts", partCount(test, directory))
	}
}
