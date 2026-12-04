package fork_answers

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// observed is a testing.TB that keeps what a recording reports, so a test can hold the reports to what they should
// be. Anything else goes to the test that made it.
type observed struct {
	testing.TB
	reports []string
}

func (test *observed) Helper() {
	// Nothing to mark: a report is kept in reports, never printed with the file and line of a caller.
}

func (test *observed) Errorf(format string, arguments ...any) {
	test.reports = append(test.reports, fmt.Sprintf(format, arguments...))
}

// longText is text of size bytes or a little more, with what JSON escapes and what it leaves alone: quotes,
// backslashes, controls, a NUL, characters of every UTF-8 length, a line separator, and <, > and &.
func longText(size int) string {
	var builder strings.Builder
	for builder.Len() < size {
		builder.WriteString("query { a(b: \"q\\\" é 😀 漢\") }\n\t\r\x00\u2028<&>")
	}
	return builder.String()
}

// recordedCaseOf is one case for a test recording: its group, its name, its question and its answer.
type recordedCaseOf struct {
	group    string
	name     string
	question Question
	answer   Answer
}

// testCases are a recording's worth of each kind of answer across two groups: short and empty outputs, refusals,
// and a long output kept whole.
func testCases() []recordedCaseOf {
	return []recordedCaseOf{
		{"short", "narrow/case-000000", Question{Options: "narrow", Input: "query{a}"}, Printed("query {\n  a\n}\n")},
		{
			"short",
			"defaults/case-000000",
			Question{Options: "defaults", Input: "query{a}"},
			Printed("query {\n    a\n}\n"),
		},
		{"short", "defaults/case-000001", Question{Options: "defaults", Input: ""}, Printed("")},
		{
			"short",
			"defaults/case-000002",
			Question{Options: "defaults", Input: "query{"},
			Refusal("Syntax Error: (1:7)"),
		},
		{"long", "defaults/case-000003", Question{Options: "defaults", Input: "long"}, Printed(longText(200 * 1024))},
		{"long", "tabs/case-000003", Question{Options: "tabs", Input: "long"}, Refusal(longText(1024))},
	}
}

// asked is the union of testCases' names and questions, as a union test enumerates it.
func asked() map[string]Question {
	union := map[string]Question{}
	for _, item := range testCases() {
		union[item.name] = item.question
	}
	return union
}

// written records every case in testCases into a new directory and returns it.
func written(test *testing.T) string {
	test.Helper()
	directory := filepath.Join(test.TempDir(), "recording")
	recorder := newRecorder(directory)
	for _, item := range testCases() {
		if recordError := recorder.Record(item.group, item.name, item.question, item.answer); recordError != nil {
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

// Every answer reads back whole, by its case, from a readable file per group, and the same answers write the same
// bytes.
func TestARecordingReadsBackEveryAnswer(test *testing.T) {
	test.Parallel()
	directory := written(test)
	for _, name := range []string{"long.json", "short.json"} {
		data, readError := os.ReadFile(filepath.Join(directory, name))
		if readError != nil {
			test.Fatal(readError)
		}
		if !strings.Contains(string(data), `"case":"defaults/case-00000`) {
			test.Errorf("%s names no case:\n%.300s", name, data)
		}
	}
	reader := &observed{TB: test}
	recording := Open(reader, directory)
	for _, item := range testCases() {
		got, recorded := recording.Answer(item.name, item.question)
		if !recorded || !got.same(item.answer) {
			test.Errorf("%s read back as %s", item.name, got)
		}
	}
	recording.RequireExactly(asked())
	if len(reader.reports) != 0 {
		test.Errorf("a recording asked for every answer reported %q", reader.reports)
	}
	again := written(test)
	for _, name := range []string{"long.json", "short.json"} {
		first, firstError := os.ReadFile(filepath.Join(directory, name))
		second, secondError := os.ReadFile(filepath.Join(again, name))
		if firstError != nil || secondError != nil || string(first) != string(second) {
			test.Errorf("%s differs between two recordings of the same answers", name)
		}
	}
}

// A recording that does not add up is refused, rather than read as fewer or other answers: a stray file, a compressed
// file, a file over the limit, another stamp, a case answered twice, an answer that is neither kind or both, an entry
// naming no case or no key, a field no file declares, and a directory with no file.
func TestARecordingThatDoesNotAddUpIsRefused(test *testing.T) {
	test.Parallel()
	original := written(test)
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
		edited := strings.Replace(string(data), from, to, 1)
		if writeError := os.WriteFile(path, []byte(edited), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	add := func(directory string, name string, contents string) {
		test.Helper()
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(contents), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	// firstLine is short.json's first answer, a line of its own.
	firstLine := func(directory string) string {
		test.Helper()
		data, readError := os.ReadFile(filepath.Join(directory, "short.json"))
		if readError != nil {
			test.Fatal(readError)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, `  {"case":`) {
				return strings.TrimSuffix(line, ",")
			}
		}
		test.Fatal("short.json holds no answer")
		return ""
	}
	key := strings.Repeat("e", 16)
	for _, refused := range []struct {
		name   string
		change func(directory string)
		words  string
	}{
		{"a stray file", func(directory string) { add(directory, "notes.txt", "") }, "holds only <group>.json"},
		{"a compressed file", func(directory string) { add(directory, "more.json.gz", "") }, "compressed"},
		{"a file over the limit", func(directory string) {
			edit(directory, "short.json", "\n ]\n}", "\n ]"+strings.Repeat(" ", FileLimit)+"\n}")
		}, "stays under"},
		{"another stamp", func(directory string) {
			edit(directory, "short.json", BundlesDigest, strings.Repeat("0", 64))
		}, "pinned to"},
		{"a case answered twice in one file", func(directory string) {
			line := firstLine(directory)
			edit(directory, "short.json", line, line+",\n"+line)
		}, "answers too"},
		{"a case answered in two files", func(directory string) {
			other := fmt.Sprintf("{\"digest\": %q, \"answers\": [%s]}", BundlesDigest, firstLine(directory))
			add(directory, "other.json", other)
		}, "answers too"},
		{"an answer that is neither kind", func(directory string) {
			line := firstLine(directory)
			edit(directory, "short.json", line, line+`,
  {"case": "defaults/case-000009", "key": "`+key+`"}`)
		}, "neither an output nor an error"},
		{"an answer of two kinds", func(directory string) {
			line := firstLine(directory)
			edit(directory, "short.json", line, line+`,
  {"case": "defaults/case-000009", "key": "`+key+`", "output": "x", "error": "y"}`)
		}, "both an output and an error"},
		{"an entry naming no case", func(directory string) {
			line := firstLine(directory)
			edit(directory, "short.json", line, line+`,
  {"key": "`+key+`", "output": "x"}`)
		}, "names no case"},
		{"an entry with no key", func(directory string) {
			line := firstLine(directory)
			edit(directory, "short.json", line, line+`,
  {"case": "defaults/case-000009", "output": "x"}`)
		}, "which is no key"},
		{"a field no file declares", func(directory string) {
			edit(directory, "short.json", `"answers": [`, `"about": "", "answers": [`)
		}, "unknown field"},
	} {
		directory := copied(test, original)
		refused.change(directory)
		if _, readError := read(directory); readError == nil || !strings.Contains(readError.Error(), refused.words) {
			test.Errorf("%s: read as %v, and it is refused saying %q", refused.name, readError, refused.words)
		}
	}
	if _, readError := read(test.TempDir()); readError == nil {
		test.Error("an empty directory read as a recording")
	}
	// The control: the original reads.
	if _, readError := read(original); readError != nil {
		test.Fatal(readError)
	}
}

// A case the recording never answered, or answered for another input, fails the test naming the case; Open alone
// never judges what nothing asked, so a shard reads clean.
func TestAnUnansweredOrChangedCaseFails(test *testing.T) {
	test.Parallel()
	directory := written(test)
	shard := &observed{TB: test}
	recording := Open(shard, directory)
	question := Question{Options: "defaults", Input: "query{a}"}
	if _, answered := recording.Answer("defaults/case-000000", question); !answered {
		test.Fatal("a recorded case was not answered")
	}
	if len(shard.reports) != 0 {
		test.Errorf("a shard asking one case reported %q", shard.reports)
	}
	if _, answered := recording.Answer("defaults/case-000099", Question{Options: "defaults", Input: "new"}); answered {
		test.Error("a case never recorded was answered")
	}
	changed := Question{Options: "defaults", Input: "query{b}"}
	if _, answered := recording.Answer("defaults/case-000000", changed); answered {
		test.Error("a case whose input changed was answered")
	}
	if len(shard.reports) != 2 || !strings.Contains(shard.reports[0], "defaults/case-000099") ||
		!strings.Contains(shard.reports[1], "defaults/case-000000") {
		test.Errorf("an unrecorded case and a changed one reported %q", shard.reports)
	}
}

// The union check holds the whole recording to the whole set of cases: it names a case with no answer, an answer
// recorded for another question, and an answer no case asks, and passes the exact set.
func TestTheUnionHoldsTheWholeRecordingToTheWholeSet(test *testing.T) {
	test.Parallel()
	directory := written(test)
	exact := &observed{TB: test}
	Open(exact, directory).RequireExactly(asked())
	if len(exact.reports) != 0 {
		test.Fatalf("the exact union reported %q", exact.reports)
	}
	union := asked()
	delete(union, "tabs/case-000003")
	union["defaults/case-000099"] = Question{Options: "defaults", Input: "new"}
	union["defaults/case-000000"] = Question{Options: "defaults", Input: "query{b}"}
	held := &observed{TB: test}
	Open(held, directory).RequireExactly(union)
	joined := strings.Join(held.reports, "\n")
	for _, named := range []string{"no answer for defaults/case-000099", "answers defaults/case-000000 for key",
		"answers tabs/case-000003, which no case"} {
		if !strings.Contains(joined, named) {
			test.Errorf("the union's reports lack %q:\n%s", named, joined)
		}
	}
	if len(held.reports) != 3 {
		test.Errorf("the union reported %d failures, want 3:\n%s", len(held.reports), joined)
	}
}

// Matches compares byte for byte, and a mismatch shows the line that moved, the fork's beside ours, and both whole.
func TestAMismatchShowsBothSides(test *testing.T) {
	test.Parallel()
	fork := Printed("query {\n    a\n    b\n}\n")
	if !fork.Matches("query {\n    a\n    b\n}\n") || fork.Matches("query {\n    a\n    B\n}\n") {
		test.Error("Matches doesn't compare byte for byte")
	}
	if Refusal("x").Matches("x") {
		test.Error("a refusal matched text")
	}
	account := fork.Against("query {\n    a\n    B\n}\n")
	for _, part := range []string{
		"line 3",
		`"    b"`,
		`"    B"`,
		`"query {\n    a\n    b\n}\n"`,
		`"query {\n    a\n    B\n}\n"`,
	} {
		if !strings.Contains(account, part) {
			test.Errorf("the account lacks %s: %s", part, account)
		}
	}
}

// The recorder keeps only what it can write back byte for byte, one answer a case, in groups it can name, a file under
// the limit each, and records only into a new directory, from the fork's own bundles.
func TestTheRecorderRefusesWhatItCannotKeep(test *testing.T) {
	test.Parallel()
	recorder := newRecorder(filepath.Join(test.TempDir(), "recording"))
	question := Question{Options: "defaults", Input: "query{a}"}
	if recordError := recorder.Record("short", "case", question, Printed("query {\n    a\n}\n")); recordError != nil {
		test.Fatal(recordError)
	}
	if recordError := recorder.Record("short", "case", question, Printed("query {\n    a\n}\n")); recordError != nil {
		test.Errorf("the same answer twice was refused: %v", recordError)
	}
	for _, refused := range []struct {
		name   string
		group  string
		answer Answer
		words  string
	}{
		{"another answer to the same case", "short", Printed("query { a }\n"), "recorded twice"},
		{"text that isn't UTF-8", "short", Printed("\xff"), "UTF-8"},
		{"a refusal with no message", "short", Refusal(""), "no message"},
		{"no answer", "short", Answer{}, "neither"},
		{"a group with a slash", "a/b", Printed("x"), "no group's name"},
	} {
		if recordError := recorder.Record(refused.group, "case", question, refused.answer); recordError == nil ||
			!strings.Contains(recordError.Error(), refused.words) {
			test.Errorf("%s: recorded as %v", refused.name, recordError)
		}
	}
	tooLong := newRecorder(filepath.Join(test.TempDir(), "recording"))
	if recordError := tooLong.Record("big", "case", question, Printed(longText(FileLimit))); recordError != nil {
		test.Fatal(recordError)
	}
	if writeError := tooLong.Write(); writeError == nil || !strings.Contains(writeError.Error(), "cut the group") {
		test.Errorf("a group past the limit was written: %v", writeError)
	}
	held := filepath.Join(test.TempDir(), "held")
	if makeError := os.MkdirAll(held, 0o755); makeError != nil {
		test.Fatal(makeError)
	}
	if writeError := os.WriteFile(filepath.Join(held, "short.json"), nil, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if _, recorderError := NewRecorder(held, test.TempDir()); recorderError == nil ||
		!strings.Contains(recorderError.Error(), "new directory") {
		test.Errorf("a directory holding a file was recorded into: %v", recorderError)
	}
	bundles := test.TempDir()
	if _, recorderError := NewRecorder(filepath.Join(test.TempDir(), "new"), bundles); recorderError == nil ||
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
	if _, recorderError := NewRecorder(filepath.Join(test.TempDir(), "new"), bundles); recorderError == nil ||
		!strings.Contains(recorderError.Error(), "pinned to") {
		test.Errorf("bundles other than the fork's were recorded from: %v", recorderError)
	}
}
