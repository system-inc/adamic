package records

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/system-inc/adamic/compiler/toolchain"
)

// Each test builds its own repository under its temporary directory, with git's environment from toolchain, which
// reads no configuration but the repository's own, and an identity and clock of the test's, so nothing of the
// machine's git reaches it.

// fixture is a repository a test writes commits into.
type fixture struct {
	test      *testing.T
	directory string
}

// newFixture makes an empty repository under the test's temporary directory.
func newFixture(test *testing.T) fixture {
	test.Helper()
	repository := fixture{test: test, directory: test.TempDir()}
	repository.git("init", "--quiet")
	return repository
}

// git runs git in the fixture's repository, failing the test when it fails, and is its standard output, trimmed.
func (repository fixture) git(arguments ...string) string {
	repository.test.Helper()
	command := toolchain.GitCommandIn(repository.directory, arguments...)
	command.Env = append(command.Env, "TZ=UTC", "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid",
		"GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z")
	output, runError := command.CombinedOutput()
	if runError != nil {
		repository.test.Fatalf("git %s: %v\n%s", strings.Join(arguments, " "), runError, output)
	}
	return strings.TrimSpace(string(output))
}

// commit writes files, removes removed, commits every change, and is the commit's full name.
func (repository fixture) commit(files map[string]string, removed ...string) string {
	repository.test.Helper()
	for filePath, content := range files {
		absolute := filepath.Join(repository.directory, filepath.FromSlash(filePath))
		if makeError := os.MkdirAll(filepath.Dir(absolute), 0o755); makeError != nil {
			repository.test.Fatal(makeError)
		}
		if writeError := os.WriteFile(absolute, []byte(content), 0o644); writeError != nil {
			repository.test.Fatal(writeError)
		}
	}
	for _, filePath := range removed {
		removeError := os.Remove(filepath.Join(repository.directory, filepath.FromSlash(filePath)))
		if removeError != nil {
			repository.test.Fatal(removeError)
		}
	}
	repository.git("add", "--all")
	repository.git("commit", "--quiet", "--allow-empty", "--message", "change")
	return repository.git("rev-parse", "HEAD")
}

// list is the listing of base..candidate in the fixture, failing the test on an error.
func (repository fixture) list(base, candidate string) Listing {
	repository.test.Helper()
	listing, listError := List(repository.directory, base, candidate)
	if listError != nil {
		repository.test.Fatal(listError)
	}
	return listing
}

// entry is the listing's entry for filePath, failing the test when it has none.
func entry(test *testing.T, listing Listing, filePath string) Entry {
	test.Helper()
	for _, listed := range listing.Entries {
		if listed.Path == filePath {
			return listed
		}
	}
	test.Fatalf("%s isn't listed; the listing holds %+v", filePath, listing.Entries)
	return Entry{}
}

// overLargest is content one byte over LargestCodeFile.
var overLargest = strings.Repeat("x", LargestCodeFile+1)

// A file the base already holds, moved, sends bytes the public repository already has, so the hook passes it; the same
// move with changed bytes, or a move then a change, sends new bytes, and the hook refuses it. The rows are the hook's
// own, moved-public, moved-changed and moved-then-changed in deny-public-data-push.test.py.
func TestRecordListingPassesOnlyBytesTheBaseAlreadyHolds(test *testing.T) {
	test.Parallel()
	repository := newFixture(test)
	base := repository.commit(map[string]string{"src/main.go": "package main\n", "testdata/fixture.csv": "a,b\n1,2\n"})
	movedPublic := repository.commit(map[string]string{"archive/fixture.csv": "a,b\n1,2\n"}, "testdata/fixture.csv")
	movedThenChanged := repository.commit(map[string]string{"archive/fixture.csv": "a,b\n7,8\n"})
	repository.git("checkout", "--quiet", "--detach", base)
	movedChanged := repository.commit(map[string]string{"archive/fixture.csv": "a,b\n5,6\n"}, "testdata/fixture.csv")
	for _, row := range []struct {
		name        string
		candidate   string
		class       Class
		hookRefusal string
	}{
		{name: "moved-public", candidate: movedPublic, class: MovedAlreadyPublic, hookRefusal: ""},
		{name: "moved-changed", candidate: movedChanged, class: Record, hookRefusal: "a .csv file"},
		{name: "moved-then-changed", candidate: movedThenChanged, class: Record, hookRefusal: "a .csv file"},
	} {
		listing := repository.list(base, row.candidate)
		moved := entry(test, listing, "archive/fixture.csv")
		if moved.Class != row.class || moved.HookRefusal != row.hookRefusal {
			test.Errorf("%s: archive/fixture.csv is %s (%s), the hook refusing it for %q; want %s, refused for %q",
				row.name, moved.Class, moved.Reason, moved.HookRefusal, row.class, row.hookRefusal)
		}
		if len(listing.Entries) != 1 {
			test.Errorf("%s: listed %+v, want only archive/fixture.csv: a removal sends nothing", row.name,
				listing.Entries)
		}
	}
	if moved := entry(test, repository.list(base, movedPublic), "archive/fixture.csv"); !strings.Contains(
		moved.Reason,
		"testdata/fixture.csv",
	) {
		test.Errorf("moved-public's reason is %q, want it to name testdata/fixture.csv", moved.Reason)
	}
}

// Source code under a folder named for data is code, as the hook reads it: a wasm module's exports, as Adamic's
// oracle.mjs is, isn't listed, while anything else under that folder still is. The row is the hook's wasm-exports.
func TestRecordListingReadsSourceUnderADataFolderAsCode(test *testing.T) {
	test.Parallel()
	repository := newFixture(test)
	base := repository.commit(map[string]string{"src/main.go": "package main\n"})
	candidate := repository.commit(map[string]string{
		"compiler/native/wasm/exports/oracle.mjs": "import assert from 'node:assert/strict';\n",
		"exports/README.md":                       "export\n",
	})
	listing := repository.list(base, candidate)
	if readme := entry(test, listing, "exports/README.md"); readme.HookRefusal != "under exports/" {
		test.Errorf("exports/README.md is refused for %q, want \"under exports/\"", readme.HookRefusal)
	}
	if len(listing.Entries) != 1 {
		test.Errorf("listed %+v, want only exports/README.md: oracle.mjs is source code", listing.Entries)
	}
}

func TestRecordListingGivesEachShapeItsClass(test *testing.T) {
	test.Parallel()
	repository := newFixture(test)
	base := repository.commit(map[string]string{
		"stage/data/sites.json":  "{\"sites\": 1}\n",
		"source/main.go":         "package main\n",
		"assets/old-picture.bin": "small\n",
	})
	// Every file here holds bytes no file of the base holds, so none of them reads as moved.
	candidate := repository.commit(map[string]string{
		"notes/new.log":                                        "a new run\n",
		"review/probe/case.ts":                                 "export {}\n",
		"stage/data/sites.json":                                "{\"sites\": 2}\n",
		"assets/big-picture.bin":                               overLargest,
		"compiler/native_runtime/c/regexp_compile_tables.h":    overLargest + "\n",
		"source/main.go":                                       "package main\n\nfunc main() {}\n",
		"stage/meter/runs/20261008T171021Z.iBLy18/report.json": "{\"run\": 1}\n",
	})
	listing := repository.list(base, candidate)
	want := map[string]struct {
		class       Class
		hookRefusal string
	}{
		"notes/new.log":                                        {Record, "a .log file"},
		"review/probe/case.ts":                                 {Record, ""},
		"stage/data/sites.json":                                {Record, ""},
		"assets/big-picture.bin":                               {Large, "1.0 MB"},
		"compiler/native_runtime/c/regexp_compile_tables.h":    {Generated, "1.0 MB"},
		"stage/meter/runs/20261008T171021Z.iBLy18/report.json": {Record, ""},
	}
	for filePath, expected := range want {
		listed := entry(test, listing, filePath)
		if listed.Class != expected.class || listed.HookRefusal != expected.hookRefusal {
			test.Errorf("%s is %s, the hook refusing it for %q (%s); want %s, refused for %q", filePath,
				listed.Class, listed.HookRefusal, listed.Reason, expected.class, expected.hookRefusal)
		}
	}
	if len(listing.Entries) != len(want) {
		test.Errorf("listed %d files, want %d: source/main.go is small code and isn't listed", len(listing.Entries),
			len(want))
	}
	if tracked := entry(test, listing, "stage/data/sites.json"); !tracked.BaseTracks {
		test.Error("stage/data/sites.json is in the base's tree, and its entry should say the base tracks it")
	}
}

func TestRecordListingReadsEveryIntermediateVersion(test *testing.T) {
	test.Parallel()
	repository := newFixture(test)
	base := repository.commit(map[string]string{"docs/run.log": "a run, already public\n"})
	repository.commit(map[string]string{
		"documentation/run.log": "a version the base never held\n",
		"exports/sent.json":     "{}\n",
	})
	candidate := repository.commit(map[string]string{"documentation/run.log": "a run, already public\n"},
		"exports/sent.json")
	listing := repository.list(base, candidate)
	if rewritten := entry(test, listing, "documentation/run.log"); rewritten.Class != Record {
		test.Errorf("documentation/run.log carried a version the base doesn't hold, so it is %s (%s), want Record",
			rewritten.Class, rewritten.Reason)
	}
	if sent := entry(test, listing, "exports/sent.json"); sent.Class != Record || sent.HookRefusal == "" {
		test.Errorf("exports/sent.json was added and removed again, and still travels: %s, the hook refusing it for %q",
			sent.Class, sent.HookRefusal)
	}
}

func TestRecordListingRefusesARevisionTheRepositoryLacks(test *testing.T) {
	test.Parallel()
	repository := newFixture(test)
	candidate := repository.commit(map[string]string{"notes/new.log": "a run\n"})
	_, listError := List(repository.directory, "0123456789abcdef0123456789abcdef01234567", candidate)
	if listError == nil || !strings.Contains(listError.Error(), "0123456789abcdef0123456789abcdef01234567") {
		test.Fatalf("a base the repository lacks gave %v, want an error naming it", listError)
	}
}

func TestRecordShapesReadPathsAsThePushHookDoes(test *testing.T) {
	test.Parallel()
	for filePath, want := range map[string]string{
		"logs.go":                     "",
		"internal/hexdump.go":         "",
		"tools/db-dump.json":          "a dump",
		"heap_dumps.txt":              "a dump",
		"stage3/census/Data/top.json": "under data/",
		"cases/a.JSONL":               "a .jsonl file",
		"census.jsonl.gz":             "a .gz file",
		"scratch":                     "",
		"work/scratchpad/note.md":     "under scratchpad/",
		"compiler/native/wasm/exports/oracle.mjs": "",
		"exports/README.md":                       "under exports/",
		"data/dump.go":                            "a dump",
	} {
		if got := dataShape(filePath); got != want {
			test.Errorf("dataShape(%q) = %q, want %q", filePath, got, want)
		}
	}
}

// Each record shape is held to a path it holds, and to a path beside it that it doesn't.
func TestRecordShapesReadPathsAsRecords(test *testing.T) {
	test.Parallel()
	for filePath, want := range map[string]string{
		"stage3/runs/build.log":                                         "**/*.log",
		"verify/catalog/logs/00-whole-control.jsonl":                    "**/logs/*.jsonl",
		"workers/compute/corpus/cases.jsonl":                            "",
		"stage3/evidence/proof.txt":                                     "**/evidence/**",
		"compiler/native/clang_units_evidence/run-mutants.sh":           "**/*_evidence/**",
		"compiler/native/evidenced.go":                                  "",
		"measure/typescript/meter/runs/20261007T053859Z.fVzNrN/out.txt": "**/runs/<stamp>/**",
		"measure/typescript/meter/runs/summary.md":                      "",
		"review/compiler/notes.md":                                      "review/**",
		"internal/oracle/testdata/review/case.md":                       "",
		"notes/borrow-chains/README.md":                                 "**/notes/**",
		"documentation/notes.md":                                        "",
		"stage3/area-stack/REPORT.md":                                   "**/*{REPORT,VALIDATION}*",
		"stage1/cohere/typescript_printer/VALIDATION.md":                "**/*{REPORT,VALIDATION}*",
		"documentation/report.md":                                       "",
		"stage1/cohere/estree/validation/summary.md":                    "**/validation{,-*}/**",
		"stage1/cohere/type_aware/validation-volume/a.json":             "**/validation{,-*}/**",
		"compiler/load/validation.go":                                   "",
		"oracles/testdata/auditcorpus/gaps/case.md.txt":                 "**/auditcorpus/**",
		"oracles/testdata/corpus/gaps/case.md.txt":                      "",
	} {
		shape, found := RecordShapeOf(filePath)
		if found != (want != "") || shape.Name != want {
			test.Errorf("RecordShapeOf(%q) = %q, %v, want %q", filePath, shape.Name, found, want)
		}
		if found && declaredRecord(filePath) != shape.Description {
			test.Errorf("declaredRecord(%q) = %q, want %q", filePath, declaredRecord(filePath), shape.Description)
		}
	}
}

func TestRecordListingWritesCountsAndTheNamedClasses(test *testing.T) {
	test.Parallel()
	listing := Listing{Base: "base", Candidate: "candidate", Entries: []Entry{
		{
			Path:   "documentation/run.log",
			Class:  MovedAlreadyPublic,
			Reason: "its bytes are already public at docs/run.log",
			Bytes:  10,
		},
		{Path: "notes/new.log", Class: Record, Reason: "a .log file", Bytes: 10, HookRefusal: "a .log file"},
		{Path: "stage/data/sites.json", Class: Record, Reason: "under data/", Bytes: 10, BaseTracks: true},
	}}
	var written bytes.Buffer
	if writeError := listing.Write(&written, []Class{Generated, Record, Large}); writeError != nil {
		test.Fatal(writeError)
	}
	for _, line := range []string{
		"records base..candidate: 3 listed, 1 the push hook would refuse\n",
		"  MovedAlreadyPublic 1, 0 the hook would refuse\n",
		"  Record             2, 1 the hook would refuse\n",
		"Record:\n  notes/new.log: a .log file; 0.0 MB; the push hook refuses it (a .log file)\n",
		"  stage/data/sites.json: under data/; 0.0 MB; the push hook passes it, since the base tracks this path\n",
	} {
		if !strings.Contains(written.String(), line) {
			test.Errorf("the listing doesn't hold %q:\n%s", line, written.String())
		}
	}
	if strings.Contains(written.String(), "documentation/run.log") {
		test.Errorf("MovedAlreadyPublic wasn't named, yet its path was written:\n%s", written.String())
	}
}
