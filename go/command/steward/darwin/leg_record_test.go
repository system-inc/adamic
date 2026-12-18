package darwin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// declaredTools are standinTools as parseTools reads them.
var declaredTools = map[string]string{
	"xcode": "Xcode 27.2 (27B52)",
	"sdk":   "macOS 27.2 (26B118)",
	"go":    "go1.27.1 darwin/arm64",
	"node":  "v24.19.0",
}

// shapedDigest is the darwinPaths the record shape tests match records by.
var shapedDigest = strings.Repeat("f", 64)

// decodedRecord is record as readRecord holds one, its numbers kept as written.
func decodedRecord(test *testing.T, record map[string]json.RawMessage) map[string]json.RawMessage {
	test.Helper()
	directory := test.TempDir()
	writeRecord(test, directory, record)
	tip, _ := textOf(record["tip"])
	decoded, readable := readRecord(filepath.Join(directory, tip+".json"))
	if !readable {
		test.Fatalf("the record %v can't be read back", record)
	}
	return decoded
}

// A record is green only when every field is in shape, as run.py's darwinLegRefusal reads it, so a malformed record
// can never pass; each reason says what is out of shape. Its tools must be the declared ones exactly, a key more, a key
// less or a value apart, and that reason alone says the tools differ. A record whose exit or counts.failed is a whole
// number other than 0 says its tests failed; any other reason says nothing failed. Mutants: an extra key in tools
// passed; true read as a whole number.
func TestADarwinRecordIsGreenOnlyWhenEveryFieldIsInShape(test *testing.T) {
	test.Parallel()
	tip := tipOf("a")
	for _, example := range []struct {
		name        string
		edit        func(record map[string]json.RawMessage)
		says        string
		toolsDiffer bool
		failed      bool
	}{
		{
			name: "green",
			edit: func(map[string]json.RawMessage) {
				// The record stays as greenRecord made it.
			},
		},
		{
			name: "a short tip",
			edit: func(record map[string]json.RawMessage) { record["tip"] = json.RawMessage(`"abc"`) },
			says: "tip isn't 40",
		},
		{
			name: "both claim and job",
			edit: func(record map[string]json.RawMessage) { record["claim"] = json.RawMessage(`"C-1"`) },
			says: "names claim and job, not exactly one",
		},
		{
			name: "neither claim nor job",
			edit: func(record map[string]json.RawMessage) { delete(record, "job") },
			says: "names neither, not exactly one",
		},
		{
			name: "a blank job",
			edit: func(record map[string]json.RawMessage) { record["job"] = json.RawMessage(`" "`) },
			says: "job isn't a non-empty",
		},
		{
			name: "a short log",
			edit: func(record map[string]json.RawMessage) { record["log"] = json.RawMessage(`{"sha256": "ab"}`) },
			says: "log.sha256 isn't 64",
		},
		{
			name:   "an exit of 1",
			edit:   func(record map[string]json.RawMessage) { record["exit"] = json.RawMessage(`1`) },
			says:   "exit is 1, not 0",
			failed: true,
		},
		{
			name: "an exit of true",
			edit: func(record map[string]json.RawMessage) { record["exit"] = json.RawMessage(`true`) },
			says: "exit is true",
		},
		{
			name: "an exit of 0.0",
			edit: func(record map[string]json.RawMessage) { record["exit"] = json.RawMessage(`0.0`) },
			says: "exit is 0.0",
		},
		{
			name: "a failed test",
			edit: func(record map[string]json.RawMessage) {
				record["counts"] = json.RawMessage(`{"passed": 12, "failed": 2}`)
			},
			says:   "counts.failed is 2, not 0",
			failed: true,
		},
		{
			name: "no passed test",
			edit: func(record map[string]json.RawMessage) {
				record["counts"] = json.RawMessage(`{"passed": 0, "failed": 0}`)
			},
			says: "counts.passed is 0, not above 0",
		},
		{
			name: "a short darwinPaths",
			edit: func(record map[string]json.RawMessage) { record["darwinPaths"] = json.RawMessage(`"ff"`) },
			says: "darwinPaths isn't 64",
		},
		{
			name: "another Xcode",
			edit: func(record map[string]json.RawMessage) {
				record["tools"] = retooled(test, "xcode", "Xcode 28.0 (28A10)")
			},
			says: `tools.xcode is "Xcode 28.0 (28A10)", the change's ` + ToolsPath +
				` declares "Xcode 27.2 (27B52)"`,
			toolsDiffer: true,
		},
		{
			name:        "no node",
			edit:        func(record map[string]json.RawMessage) { record["tools"] = retooled(test, "node", "") },
			says:        "tools.node is missing",
			toolsDiffer: true,
		},
		{
			name: "a tool more",
			edit: func(record map[string]json.RawMessage) {
				record["tools"] = retooled(test, "simulator", "17")
			},
			says:        `tools.simulator is "17", which the change's ` + ToolsPath + ` doesn't declare`,
			toolsDiffer: true,
		},
		{
			name: "an aCheck of a string",
			edit: func(record map[string]json.RawMessage) {
				record["aCheck"] = json.RawMessage(`{"examples/apple/window.a": "checked"}`)
			},
			says: "aCheck examples/apple/window.a isn't an object",
		},
		{
			name: "a whole aCheck",
			edit: func(record map[string]json.RawMessage) {
				record["aCheck"] = json.RawMessage(`{"examples/apple/window.a": {"exit": 0, "errors": ""}}`)
			},
		},
	} {
		record := greenRecord(tip, shapedDigest)
		example.edit(record)
		decoded := decodedRecord(test, record)
		refusal, toolsDiffer := recordRefusal(tip+".json", decoded, declaredTools)
		if !strings.Contains(refusal, example.says) || (example.says == "") != (refusal == "") ||
			toolsDiffer != example.toolsDiffer {
			test.Errorf("%s: the refusal is %q with tools differing %t, want %q and %t", example.name, refusal,
				toolsDiffer, example.says, example.toolsDiffer)
		}
		if failed := recordFailed(decoded); failed != example.failed {
			test.Errorf("%s: recordFailed = %t, want %t", example.name, failed, example.failed)
		}
	}
	if refusal, _ := recordRefusal(tipOf("b")+".json", decodedRecord(test, greenRecord(tip, shapedDigest)),
		declaredTools); !strings.Contains(refusal, "isn't its file name") {
		test.Errorf("a record in another tip's file gave %q, want it named", refusal)
	}
}

// The records are read at the candidate's digest alone: a record at another digest is no record, a file that isn't a
// record, or isn't JSON, or holds more than one value, holds no digest, and a tools.json laid beside the records is
// never one. The first green record in file name order is the one passed on. Mutant: the digest unmatched, and the
// green record at another digest is passed on.
func TestTheDarwinRecordsAreReadAtTheDigestAlone(test *testing.T) {
	test.Parallel()
	directory := test.TempDir()
	writeRecord(test, directory, greenRecord(tipOf("e"), strings.Repeat("e", 64)))
	for name, content := range map[string]string{
		"0000000000000000000000000000000000000000.json": "{\"darwinPaths\": \"" + shapedDigest + "\"",
		"1111111111111111111111111111111111111111.json": "{\"darwinPaths\": \"" + shapedDigest + "\"} {}",
		toolsName:   "{\"darwinPaths\": \"" + shapedDigest + "\"}",
		"notes.txt": "a note",
	} {
		if writeError := os.WriteFile(filepath.Join(directory, name), []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	verdict, readError := readVerdict(directory, shapedDigest, declaredTools)
	if readError != nil || verdict.green != "" || verdict.why != "" || verdict.failed != "" ||
		verdict.toolsDiffer != "" {
		test.Fatalf("with no record at the digest, the verdict is %+v, %v, want nothing", verdict, readError)
	}
	writeRecord(test, directory, greenRecord(tipOf("d"), shapedDigest))
	writeRecord(test, directory, greenRecord(tipOf("c"), shapedDigest))
	verdict, readError = readVerdict(directory, shapedDigest, declaredTools)
	if readError != nil || verdict.green != tipOf("c")+".json" {
		test.Errorf("the verdict passes on %q, %v, want the first green record, %s.json", verdict.green, readError,
			tipOf("c"))
	}
}

// The change's ToolsPath declares exactly the four tools, each a string that says something, or it doesn't parse.
func TestTheDarwinToolsDeclarationIsExactlyTheFourTools(test *testing.T) {
	test.Parallel()
	if tools, parseError := parseTools([]byte(standinTools)); parseError != nil || len(tools) != 4 ||
		tools["xcode"] != declaredTools["xcode"] {
		test.Errorf("parseTools(standinTools) = %v, %v, want the four tools", tools, parseError)
	}
	for _, content := range []string{
		"[]",
		"null",
		`{"xcode": "x", "sdk": "s", "go": "g"}`,
		`{"xcode": "x", "sdk": "s", "go": "g", "node": "n", "simulator": "s"}`,
		`{"xcode": "x", "sdk": "s", "go": "g", "node": " "}`,
		`{"xcode": "x", "sdk": "s", "go": "g", "node": 24}`,
	} {
		if tools, parseError := parseTools([]byte(content)); parseError == nil {
			test.Errorf("parseTools(%s) = %v, want it not to parse", content, tools)
		}
	}
}
