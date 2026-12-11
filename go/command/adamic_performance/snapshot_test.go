package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fullSnapshot is a snapshot with every field set, hello's cold build and an execute half among them, and both halves'
// programs in the file's order, which isn't sorted: a map would write Parser first, and primes_parallel before trees.
func fullSnapshot() snapshot {
	coldBuild := int64(3064)
	value := noteSnapshot(earlierCommit,
		namedProgram{Name: "hello", Program: program{
			Path:      generatedPath,
			Lines:     1,
			CLines:    28,
			WarmBuild: spread{Median: 253, Minimum: 249, Maximum: 260},
			FrontEnd:  spread{Median: 27, Minimum: 26, Maximum: 29},
			Clang:     clangTimes{Compile: 29, Link: 113},
			Phases:    phaseTimes{Load: 180, Lower: 9, Emit: 4},
			ColdBuild: &coldBuild,
		}},
		namedProgram{Name: "Parser", Program: program{
			Path:      "go/tests/typescript/namespaces/shapes/Parser.a",
			Lines:     512,
			CLines:    3946,
			WarmBuild: spread{Median: 304, Minimum: 298, Maximum: 311},
			FrontEnd:  spread{Median: 64, Minimum: 63, Maximum: 66},
			Clang:     clangTimes{Compile: 61, Link: 117},
			Phases:    phaseTimes{Load: 190, Lower: 30, Emit: 12},
		}},
		namedProgram{Name: "tokenizer", Program: program{
			Path:      "go/performance/tokenizer.ts",
			Lines:     120,
			CLines:    2210,
			WarmBuild: spread{Median: 421, Minimum: 410, Maximum: 430},
			FrontEnd:  spread{Median: 38, Minimum: 37, Maximum: 40},
			Clang:     clangTimes{Compile: 80, Link: 115},
			Phases:    phaseTimes{Load: 240, Lower: 25, Emit: 10},
		}},
	)
	value.MeasuredAt = "2026-11-21T02:10:00Z"
	value.Machine.LoadBefore = [3]float64{0.4, 0.6, 0.9}
	value.Machine.LoadAfter = [3]float64{1.1, 0.7, 0.9}
	value.Machine.HeldQuiet = true
	value.Note = "first snapshot"
	value.Execute = execute{Rounds: 3, Programs: executions{
		{Name: "trees", Execution: execution{
			Judge: "user",
			Native: runtimeNumbers{
				Wall:    spread{Median: 1608, Minimum: 1590, Maximum: 1650},
				User:    spread{Median: 1301, Minimum: 1290, Maximum: 1320},
				PeakKiB: 201114,
			},
			Node: runtimeNumbers{
				Wall:    spread{Median: 1504, Minimum: 1490, Maximum: 1530},
				User:    spread{Median: 2032, Minimum: 2001, Maximum: 2050},
				PeakKiB: 350310,
			},
			Ratio: 0.64,
		}},
		{Name: "primes_parallel", Execution: execution{
			Judge: "wall",
			Native: runtimeNumbers{
				Wall:    spread{Median: 98, Minimum: 95, Maximum: 104},
				User:    spread{Median: 690, Minimum: 671, Maximum: 702},
				PeakKiB: 4210,
			},
			Node: runtimeNumbers{
				Wall:    spread{Median: 1210, Minimum: 1190, Maximum: 1240},
				User:    spread{Median: 1218, Minimum: 1200, Maximum: 1251},
				PeakKiB: 91020,
			},
			Ratio: 0.08,
		}},
	}}
	return value
}

// objectKeys is the keys of the JSON object data holds, in the order it holds them.
func objectKeys(test *testing.T, data []byte) []string {
	test.Helper()
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, tokenError := decoder.Token(); tokenError != nil || token != json.Delim('{') {
		test.Fatalf("not an object: %v %v", token, tokenError)
	}
	var keys []string
	for decoder.More() {
		token, tokenError := decoder.Token()
		if tokenError != nil {
			test.Fatal(tokenError)
		}
		key, isKey := token.(string)
		if !isKey {
			test.Fatalf("a key that isn't a string: %v", token)
		}
		keys = append(keys, key)
		var skipped json.RawMessage
		if decodeError := decoder.Decode(&skipped); decodeError != nil {
			test.Fatal(decodeError)
		}
	}
	return keys
}

// member is the value of key in the JSON object data holds.
func member(test *testing.T, data []byte, key string) []byte {
	test.Helper()
	var members map[string]json.RawMessage
	if decodeError := json.Unmarshal(data, &members); decodeError != nil {
		test.Fatal(decodeError)
	}
	value, found := members[key]
	if !found {
		test.Fatalf("no %q in %s", key, data)
	}
	return value
}

// fileKeyOrder is the file's keys in the schema's order, each object's by the keys that reach it from the top. It's at
// package scope because it names clang as a key: go/internal/compiler_census reads function bodies for a C compiler's
// name, and this one runs nothing.
var fileKeyOrder = []struct {
	where []string
	want  []string
}{
	{want: []string{
		"schema",
		"commit",
		"measuredCommit",
		"measuredAt",
		"machine",
		"tools",
		"note",
		"compile",
		"execute",
	}},
	{where: []string{"machine"}, want: []string{"name", "cpu", "cores", "loadBefore", "loadAfter", "heldQuiet"}},
	{where: []string{"tools"}, want: []string{"adamic", "clang", "node"}},
	{where: []string{"compile"}, want: []string{"rounds", "programs"}},
	{where: []string{"compile", "programs"}, want: []string{"hello", "Parser", "tokenizer"}},
	{
		where: []string{"compile", "programs", "hello"},
		want:  []string{"path", "lines", "cLines", "warmBuild", "frontEnd", "clang", "phases", "coldBuild"},
	},
	{
		where: []string{"compile", "programs", "Parser"},
		want:  []string{"path", "lines", "cLines", "warmBuild", "frontEnd", "clang", "phases"},
	},
	{where: []string{"compile", "programs", "hello", "warmBuild"}, want: []string{"median", "minimum", "maximum"}},
	{where: []string{"compile", "programs", "hello", "clang"}, want: []string{"compile", "link"}},
	{where: []string{"compile", "programs", "hello", "phases"}, want: []string{"load", "lower", "emit"}},
	{where: []string{"execute"}, want: []string{"rounds", "programs"}},
	{where: []string{"execute", "programs"}, want: []string{"trees", "primes_parallel"}},
	{where: []string{"execute", "programs", "trees"}, want: []string{"judge", "native", "node", "ratio"}},
	{where: []string{"execute", "programs", "trees", "native"}, want: []string{"wall", "user", "peakKiB"}},
	{where: []string{"execute", "programs", "trees", "node", "user"}, want: []string{"median", "minimum", "maximum"}},
}

// The file's keys come out in the schema's order at every level, both halves' programs in theirs, and reading the file
// back and writing it again gives the same bytes, header and all, the execute half's numbers and ratios among them.
// Mutant: map-keyed output (a map[string]any for the snapshot, or a map for programs or executions), whose keys come
// out sorted, so commit precedes schema, Parser precedes hello and primes_parallel precedes trees.
func TestPerformanceFileKeepsItsKeyOrderAndRoundTrips(test *testing.T) {
	test.Parallel()
	written, encodeSnapshotError := encodeSnapshot(fullSnapshot())
	if encodeSnapshotError != nil {
		test.Fatal(encodeSnapshotError)
	}
	if !bytes.HasPrefix(written, []byte(header)) || !bytes.HasSuffix(written, []byte("}\n")) {
		test.Fatalf("the file doesn't open with the header and end with a newline:\n%s", written)
	}
	body := stripLineComments(written)
	for _, check := range fileKeyOrder {
		object := body
		for _, key := range check.where {
			object = member(test, object, key)
		}
		if got := objectKeys(test, object); !slices.Equal(got, check.want) {
			test.Errorf(
				"%s's keys are %v, want %v",
				strings.Join(append([]string{"the file"}, check.where...), "."),
				got,
				check.want,
			)
		}
	}
	if !strings.Contains(string(written), `"path": "<generated>"`) {
		test.Errorf("hello's path isn't written as <generated>:\n%s", written)
	}

	read, decodeSnapshotError := decodeSnapshot(written)
	if decodeSnapshotError != nil {
		test.Fatal(decodeSnapshotError)
	}
	again, encodeSnapshotError := encodeSnapshot(read)
	if encodeSnapshotError != nil {
		test.Fatal(encodeSnapshotError)
	}
	if !bytes.Equal(again, written) {
		test.Fatalf("written again, the file differs:\n%s\nfirst:\n%s", again, written)
	}

	// An unmeasured snapshot writes its reason after measuredAt, and only then.
	unmeasured := fullSnapshot()
	unmeasured.Unmeasured = "the line skipped it"
	written, encodeSnapshotError = encodeSnapshot(unmeasured)
	if encodeSnapshotError != nil {
		test.Fatal(encodeSnapshotError)
	}
	want := []string{
		"schema",
		"commit",
		"measuredCommit",
		"measuredAt",
		"unmeasured",
		"machine",
		"tools",
		"note",
		"compile",
		"execute",
	}
	if got := objectKeys(test, stripLineComments(written)); !slices.Equal(got, want) {
		test.Errorf("an unmeasured file's keys are %v, want %v", got, want)
	}
}

// The reader strips each // comment outside a string, the header's and one at a line's end, and keeps a // inside a
// string value, an escaped quote before it included. It refuses a field it doesn't know, since writing such a file back
// would lose it. Mutant: comments stripped by a pattern blind to strings, which cuts the note at its //.
func TestPerformanceJsoncReaderStripsCommentsButNotStrings(test *testing.T) {
	test.Parallel()
	written, encodeSnapshotError := encodeSnapshot(fullSnapshot())
	if encodeSnapshotError != nil {
		test.Fatal(encodeSnapshotError)
	}
	note := `see https://example.com/a//b and "quoted // too"`
	commented := strings.Replace(
		string(written),
		`"note": "first snapshot",`,
		`"note": `+jsonString(test, note)+`, // a comment at the line's end`,
		1,
	)
	commented = strings.Replace(commented, `"note"`, "// a comment on its own line\n\t\"note\"", 1)
	read, decodeSnapshotError := decodeSnapshot([]byte(commented))
	if decodeSnapshotError != nil {
		test.Fatalf("%v in:\n%s", decodeSnapshotError, commented)
	}
	if read.Note != note {
		test.Errorf("note %q, want %q", read.Note, note)
	}
	if got, want := string(
		stripLineComments([]byte(`{"a": "x\"//y"} // gone`+"\n")),
	), `{"a": "x\"//y"} `+"\n"; got != want {
		test.Errorf("stripped %q, want %q", got, want)
	}
	unknown := strings.Replace(string(written), `"schema": 2,`, `"schema": 2, "extra": true,`, 1)
	if _, decodeSnapshotError := decodeSnapshot([]byte(unknown)); decodeSnapshotError == nil {
		test.Error("a field the snapshot doesn't have was read without an error")
	}
}

// A snapshot from before the execute half was measured holds execute as {}: it reads as an execute half with no
// rounds and no programs, and writes back as the same {}, so -unmeasured over it keeps it as it was. A program named
// twice in the execute half, or a field no execution has, is refused as the compile half's are. Mutants: execute's
// fields without omitempty, and {} writes back as {"rounds": 0, "programs": {}}; executions read without the duplicate
// check, and the second trees replaces the first.
func TestPerformanceAnEmptyExecuteStillDecodes(test *testing.T) {
	test.Parallel()
	value := fullSnapshot()
	value.Execute = execute{}
	written, encodeSnapshotError := encodeSnapshot(value)
	if encodeSnapshotError != nil {
		test.Fatal(encodeSnapshotError)
	}
	if !strings.HasSuffix(string(written), "\t\"execute\": {}\n}\n") {
		test.Fatalf("an empty execute half isn't written as {}:\n%s", written)
	}
	read, decodeSnapshotError := decodeSnapshot(written)
	if decodeSnapshotError != nil {
		test.Fatal(decodeSnapshotError)
	}
	if read.Execute.Rounds != 0 || len(read.Execute.Programs) != 0 {
		test.Errorf("{} read as %+v", read.Execute)
	}
	again, encodeSnapshotError := encodeSnapshot(read)
	if encodeSnapshotError != nil {
		test.Fatal(encodeSnapshotError)
	}
	if !bytes.Equal(again, written) {
		test.Fatalf("written again, the file differs:\n%s\nfirst:\n%s", again, written)
	}

	full, encodeSnapshotError := encodeSnapshot(fullSnapshot())
	if encodeSnapshotError != nil {
		test.Fatal(encodeSnapshotError)
	}
	for name, broken := range map[string]string{
		"a program named twice": strings.Replace(string(full), `"primes_parallel": {`, `"trees": {`, 1),
		"an unknown field":      strings.Replace(string(full), `"ratio": 0.64`, `"ratio": 0.64, "extra": true`, 1),
	} {
		if broken == string(full) {
			test.Fatalf("%s: the replacement found nothing to replace", name)
		}
		if _, decodeSnapshotError := decodeSnapshot([]byte(broken)); decodeSnapshotError == nil {
			test.Errorf("an execute half with %s was read without an error", name)
		}
	}
}

// jsonString is value as a JSON string literal.
func jsonString(test *testing.T, value string) string {
	test.Helper()
	encoded, encodeCompactError := encodeCompact(value)
	if encodeCompactError != nil {
		test.Fatal(encodeCompactError)
	}
	return string(encoded)
}

// Unmeasured, the command keeps every number, the machine, the tools, measuredAt, measuredCommit and the execute half
// from -previous, takes the new commit, and writes the reason and whose numbers they are. Mutant: the numbers dropped
// (the compile half written empty), and the compile half differs.
func TestUnmeasuredSnapshotKeepsThePreviousNumbers(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	previousPath, out := filepath.Join(directory, "previous.jsonc"), filepath.Join(directory, "out.jsonc")
	previous := fullSnapshot()
	previous.Commit = "9c0ffee000000000000000000000000000000000"
	data, encodeSnapshotError := encodeSnapshot(previous)
	if encodeSnapshotError != nil {
		test.Fatal(encodeSnapshotError)
	}
	if writeError := os.WriteFile(previousPath, data, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if status := run(
		[]string{"-out", out, "-previous", previousPath, "-commit", laterCommit, "-unmeasured", "the line held it"},
		io.Discard,
	); status != 0 {
		test.Fatalf("exit %d", status)
	}
	written, readError := os.ReadFile(out)
	if readError != nil {
		test.Fatal(readError)
	}
	read, decodeSnapshotError := decodeSnapshot(written)
	if decodeSnapshotError != nil {
		test.Fatal(decodeSnapshotError)
	}
	if read.Commit != laterCommit || read.MeasuredCommit != earlierCommit || read.Unmeasured != "the line held it" {
		test.Errorf("commit %s, measuredCommit %s, unmeasured %q", read.Commit, read.MeasuredCommit, read.Unmeasured)
	}
	if want := "unmeasured at 2fa0c4d: the line held it; numbers are 1ed745b's"; read.Note != want {
		test.Errorf("note %q, want %q", read.Note, want)
	}
	kept := func(value snapshot) []byte {
		value.Commit, value.Unmeasured, value.Note = "", "", ""
		encoded, encodeSnapshotError := encodeSnapshot(value)
		if encodeSnapshotError != nil {
			test.Fatal(encodeSnapshotError)
		}
		return encoded
	}
	if !bytes.Equal(kept(read), kept(previous)) {
		test.Errorf("unmeasured, the numbers changed:\n%s\nwant:\n%s", kept(read), kept(previous))
	}
	// Without -previous there are no numbers to keep, and nothing is written.
	missing := filepath.Join(directory, "missing.jsonc")
	if status := run(
		[]string{"-out", missing, "-commit", laterCommit, "-unmeasured", "the line held it"},
		io.Discard,
	); status == 0 {
		test.Error("-unmeasured without -previous exited 0")
	}
	if _, statError := os.Stat(missing); statError == nil {
		test.Error("-unmeasured without -previous wrote a file")
	}
}

// The snapshot is replaced whole: written beside its path and renamed over it, so a write that fails partway leaves
// the old file and no temporary one. A rename that fails (its path is a directory) keeps the directory as it was and
// leaves nothing beside it. That a full disk mid-write leaves the old file is held by reading: the old file is touched
// only by the rename. Mutant: the temporary file left behind, never removed.
func TestPerformanceFileIsReplacedWholeOrNotAtAll(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	path := filepath.Join(directory, "Performance.jsonc")
	for _, contents := range []string{"first\n", "second\n"} {
		if replaceFileError := replaceFile(path, []byte(contents)); replaceFileError != nil {
			test.Fatal(replaceFileError)
		}
		if read, readError := os.ReadFile(path); readError != nil || string(read) != contents {
			test.Fatalf("read %q, %v, want %q", read, readError, contents)
		}
	}
	blocked := filepath.Join(directory, "blocked")
	if createDirectoryError := os.Mkdir(filepath.Join(blocked), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if writeError := os.WriteFile(filepath.Join(blocked, "kept"), nil, 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	if replaceFileError := replaceFile(blocked, []byte("third\n")); replaceFileError == nil {
		test.Fatal("renamed over a directory that holds a file")
	}
	entries, readDirectoryError := os.ReadDir(directory)
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if strings.Join(names, " ") != "Performance.jsonc blocked" {
		test.Fatalf("the directory holds %q, want the file and the directory alone", names)
	}
}
