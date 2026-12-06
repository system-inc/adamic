package records

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// This file is the listing's policy, kept in one place: which files read as data to a public repository, which are
// Adamic's dated records, and which are generated. Each list is a judgment, not a fact the tree computes, so a change
// to one is a change to what the listing lets pass and is read as one.

// The hook's shapes. LargestCodeFile, dataSuffixes, dataDirectories, codeSuffixes and dumpName are copied from ahra's
// push hook, .claude/hooks/deny-public-data-push.py in the ahra repository (LARGEST_CODE_FILE, DATA_SUFFIXES,
// DATA_DIRECTORIES, CODE_SUFFIXES and DUMP_NAME), which refuses a push to a public repository that sends a file of
// these shapes at a path the repository doesn't track, unless the public default branch already holds its every
// version. The hook lives outside this repository, so no test here can read it and hold the two equal: this file is
// the one place Adamic spells them, and a change to the hook's lists is copied here by hand.

// LargestCodeFile is the most bytes the hook reads as code: a file over it reads as data, whatever its name.
const LargestCodeFile = 1024 * 1024

// dataSuffixes are the shapes data, exports, dumps and logs take on disk, as the end of a file's name.
var dataSuffixes = []string{".jsonl", ".ndjson", ".db", ".db-wal", ".db-shm", ".sqlite", ".sqlite3", ".csv", ".tsv",
	".parquet", ".zst", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".tar", ".zip", ".log", ".dump", ".bak"}

// dataDirectories are the directory names whose files, source code aside, all read as data.
var dataDirectories = map[string]bool{"data": true, "exports": true, "logs": true, "dump": true, "dumps": true,
	"scratch": true, "scratchpad": true}

// codeSuffixes are source code's shapes, which a data directory's name alone never makes data: Adamic's
// internal/native/wasm/exports/oracle.mjs is code, its folder named for a wasm module's exports.
var codeSuffixes = []string{".go", ".ts", ".tsx", ".mts", ".cts", ".js", ".mjs", ".cjs", ".jsx", ".a", ".c", ".h",
	".cc", ".cpp", ".hpp", ".swift", ".rs", ".py", ".sh"}

// dumpName is a file named as a dump (dump.sql, db-dump.json, heap_dumps.txt), and not a word holding one (hexdump.go).
var dumpName = regexp.MustCompile(`(?:^|[-_.])dumps?(?:[-_.]|$)`)

// RecordShape is one path shape of Adamic's dated records: files that say what happened at one time, such as a run's
// log, a review's evidence or a report. A record rightly keeps naming the paths of its day after a later change moves
// them, so the renames listing never counts its text as a finding, and this listing names a push of one as a record.
type RecordShape struct {
	// Name is the shape as a reviewer reads it, a glob.
	Name string
	// Description says what the shape holds, as a listed file's reason.
	Description string
	Matches     func(filePath string) bool
}

// runStamp is a run's directory under runs/, named for the moment it started
// (stage3/meter/runs/20261007T053859Z.fVzNrN/).
var runStamp = regexp.MustCompile(`(^|/)runs/[0-9]{8}T[0-9]{6}Z[^/]*/`)

// RecordShapes are Adamic's dated records, the one list both the records listing and the renames listing read. They are
// the shapes zero's folder waves and the records sweep (#m5e8zcz) treat as records: runs' logs and output, evidence a
// change was proved by, reviewers' probes, notes, reports and validation runs. They hold until #m5e8zcz moves records
// out of the tree. The list is policy a candidate could loosen for itself, so once a listing runs on a Land it belongs
// read from the base.
var RecordShapes = []RecordShape{
	{
		Name:        "**/*.log",
		Description: "a run's log, a .log file",
		Matches:     func(filePath string) bool { return strings.HasSuffix(filePath, ".log") },
	},
	{
		Name:        "**/logs/*.jsonl",
		Description: "a run's go test -json output, under logs/",
		Matches: func(filePath string) bool {
			return strings.HasSuffix(filePath, ".jsonl") && path.Base(path.Dir(filePath)) == "logs"
		},
	},
	{
		Name:        "**/evidence/**",
		Description: "evidence, under an evidence/ directory",
		Matches:     underFolder(func(name string) bool { return name == "evidence" }),
	},
	{
		Name:        "**/*_evidence/**",
		Description: "evidence, under a <name>_evidence/ directory",
		Matches:     underFolder(func(name string) bool { return strings.HasSuffix(name, "_evidence") }),
	},
	{
		Name:        "**/runs/<stamp>/**",
		Description: "a dated run, under runs/<stamp>/",
		Matches:     runStamp.MatchString,
	},
	{
		Name:        "review/**",
		Description: "a reviewer's probe or its run, under review/",
		Matches:     func(filePath string) bool { return strings.HasPrefix(filePath, "review/") },
	},
	{
		Name:        "**/notes/**",
		Description: "a dated note, under a notes/ directory",
		Matches:     underFolder(func(name string) bool { return name == "notes" }),
	},
	{
		Name:        "**/*{REPORT,VALIDATION}*",
		Description: "a report, a file named for a REPORT or a VALIDATION",
		Matches: func(filePath string) bool {
			name := path.Base(filePath)
			return strings.Contains(name, "REPORT") || strings.Contains(name, "VALIDATION")
		},
	},
	{
		Name:        "**/validation{,-*}/**",
		Description: "a validation run, under a validation/ or validation-<name>/ directory",
		Matches: underFolder(func(name string) bool {
			return name == "validation" || strings.HasPrefix(name, "validation-")
		}),
	},
	{
		Name:        "**/auditcorpus/**",
		Description: "an audit's captured corpus, under auditcorpus/",
		Matches:     underFolder(func(name string) bool { return name == "auditcorpus" }),
	},
}

// underFolder answers whether a path lies under a folder whose name named accepts, at any depth.
func underFolder(named func(name string) bool) func(filePath string) bool {
	return func(filePath string) bool {
		segments := strings.Split(filePath, "/")
		return slices.ContainsFunc(segments[:len(segments)-1], named)
	}
}

// RecordShapeOf is the first of RecordShapes that filePath, relative to the root with forward slashes, has, and
// whether it has one.
func RecordShapeOf(filePath string) (RecordShape, bool) {
	for _, shape := range RecordShapes {
		if shape.Matches(filePath) {
			return shape, true
		}
	}
	return RecordShape{}, false
}

// regexpTablesGenerator and lintInventoryGenerator say what writes each generated file.
const (
	regexpTablesGenerator  = "written by internal/regexp/testdata/generate-runtime-properties.py"
	lintInventoryGenerator = "written by stage1/cohere/lint/inventory, cohere's lint rules inventoried"
)

// generatedFiles are the files a generator writes from the tree, each with the generator that writes it: derived code,
// whatever its size or shape. It is declared here for now; once Adamic's steward holds its generators, the listing
// reads this from their Owns instead, so the two can't drift.
var generatedFiles = map[string]string{
	"internal/native_runtime/c/regexp_compile_tables.h": regexpTablesGenerator,
	"stage1/cohere/lint/inventory/inventory.json":       lintInventoryGenerator,
	"stage1/cohere/lint/inventory/inventory.md":         lintInventoryGenerator,
	"stage1/cohere/lint/inventory/test-cases.jsonl":     lintInventoryGenerator,
}

// dataShape is why the hook reads filePath as data rather than code, or empty when it reads it as code. It reads the
// name alone, as the hook's data_reason does; size is the caller's.
func dataShape(filePath string) string {
	lowered := strings.ToLower(filePath)
	for _, suffix := range dataSuffixes {
		if strings.HasSuffix(lowered, suffix) {
			return "a " + suffix + " file"
		}
	}
	isCode := slices.ContainsFunc(codeSuffixes, func(suffix string) bool { return strings.HasSuffix(lowered, suffix) })
	directories := strings.Split(lowered, "/")
	for _, directory := range directories[:len(directories)-1] {
		if !isCode && dataDirectories[directory] {
			return "under " + directory + "/"
		}
	}
	if dumpName.MatchString(path.Base(lowered)) {
		return "a dump"
	}
	return ""
}

// declaredRecord is which of Adamic's record shapes filePath has, or empty when it has none.
func declaredRecord(filePath string) string {
	shape, found := RecordShapeOf(filePath)
	if !found {
		return ""
	}
	return shape.Description
}
