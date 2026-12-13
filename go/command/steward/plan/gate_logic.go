package plan

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/go/command/steward/gate"
)

// pythonTestPattern is a Python test's name, as push-main named them.
var pythonTestPattern = regexp.MustCompile(`(_test\.py$|-test\.py$|(^|/)test_[^/]*\.py$)`)

// testOnlyPattern is a file that is a test, or a test's own, whose naming a Python test makes no gate logic:
// push-main's testOnlyPattern, the same list by Kirk's ruling of Oct 8, with the TypeScript fixtures where the layout
// move placed them.
var testOnlyPattern = regexp.MustCompile(
	`(_test\.go$|_test\.py$|-test\.py$|(^|/)test_[^/]*\.py$|/testdata/|^review/|(^|/)shards\.json$|` +
		`^go/tests/typescript/fixtures/|^README\.md$)`,
)

// codeExtensions are the files that can run a Python test, so one that names it is gate logic wherever it lives,
// under evidence/ too, where scripts are kept beside the records. A file with no extension counts as code, to be
// safe: a script with a shebang usually has none.
var codeExtensions = []string{".py", ".sh", ".go", ".ts", ".js", ".mjs", ".cjs"}

// gateLogicMessage is what the gate logic check's Failure says.
const gateLogicMessage = "the change edits Python tests that files other than tests read, so it changes what a gate " +
	"runs: excuse each with a reviewed entry naming one of the change's commits in the base's " + gatedTestsPath +
	", landed first, since the list is read at the base"

// checkGateLogic keeps a test from quietly becoming gate logic, the Queue door's GateLogic: each Python test among
// the paths the change touches (pythonTestPattern) that a file at the candidate reads is a red naming those files. A
// file reads it where a mention of it resolves to the test's own path (resolvesTo) and is read, never only printed or
// a comment (printedOrComment), so a basename that means another file of that name, or a recipe a report prints, is
// none. A test (testOnlyPattern), a .md, a .txt and a record of a past run (isRecord) never read one.
//
// Two exemptions drop a pair, as the door dropped them. A pair that is only a move (move_hold.go) is none,
// read from the base and the candidate and never declared by the change. A pair a reviewed entry of the base's
// gated-tests.json names exactly (isGated) is none, the entry binding a commit of the change and every blob, so it
// can't spread. The list is read at the base, so a change that excuses itself is still red; a base that holds no list
// excuses nothing, and one whose list isn't a file or doesn't parse is the check not running.
func checkGateLogic(judged judged) (outcome, error) {
	found := outcome{message: gateLogicMessage}
	var tests []string
	for _, each := range changedPaths(judged.changes) {
		if pythonTestPattern.MatchString(each) {
			tests = append(tests, each)
		}
	}
	if len(tests) == 0 {
		return found, nil
	}
	baseTree, baseTreeError := treeAt(judged.git, judged.base)
	if baseTreeError != nil {
		return outcome{}, baseTreeError
	}
	gated, gatedError := gatedTestsIn(judged.git, baseTree)
	if gatedError != nil {
		return outcome{}, gatedError
	}
	candidateTree, candidateTreeError := treeAt(judged.git, judged.candidate)
	if candidateTreeError != nil {
		return outcome{}, candidateTreeError
	}
	reading := gateReading{
		judged:         judged,
		baseBlobs:      blobsOf(baseTree),
		candidateBlobs: blobsOf(candidateTree),
	}
	for _, test := range tests {
		users, usersError := reading.usersOf(test)
		if usersError != nil {
			return outcome{}, usersError
		}
		if len(users) > 0 {
			if users, usersError = reading.withoutPureMoves(test, users); usersError != nil {
				return outcome{}, usersError
			}
		}
		if len(users) == 0 {
			continue
		}
		if len(gated) > 0 {
			brought, broughtError := reading.broughtCommits()
			if broughtError != nil {
				return outcome{}, broughtError
			}
			if isGated(gated, brought, reading.candidateBlobs, test, users) {
				continue
			}
		}
		found.reds = append(found.reds, report.Finding{
			File: new(test),
			Rule: "GateLogic",
			Message: "is read by " + strings.Join(users, ", ") + ", " +
				counted(len(users), "file that isn't a test", "files that aren't tests") + ", so it is gate logic",
		})
	}
	return found, nil
}

// blobsOf is each file of a tree's entries, a symbolic link's among them, by its path, with its blob.
func blobsOf(entries []treeEntry) map[string]string {
	blobs := make(map[string]string, len(entries))
	for _, entry := range entries {
		if entry.isBlob() {
			blobs[entry.path] = entry.object
		}
	}
	return blobs
}

// isGateReader says a file that names a Python test can make it gate logic: no test, no .md, no .txt, no record, and
// not the reviewed list, whose entries name the tests they excuse and run none of them.
func isGateReader(user string) bool {
	return !slices.Contains(gate.BasePolicyPaths(gatedTestsPath), user) &&
		!testOnlyPattern.MatchString(user) &&
		!strings.HasSuffix(user, ".md") &&
		!strings.HasSuffix(user, ".txt") &&
		!isRecord(user)
}

// isRecord says a file is a record of a past run, which nothing reads to decide what a gate runs: any .log, and any
// file under an evidence/ folder that isn't code. A .json, a .sh or a settings file outside evidence/ is never a
// record.
func isRecord(each string) bool {
	if strings.HasSuffix(each, ".log") {
		return true
	}
	if !strings.HasPrefix(each, "evidence/") && !strings.Contains(each, "/evidence/") {
		return false
	}
	extension := path.Ext(each)
	return extension != "" && !slices.Contains(codeExtensions, extension)
}

// pathsOf is each path blobs holds, as a set.
func pathsOf(blobs map[string]string) map[string]bool {
	paths := make(map[string]bool, len(blobs))
	for each := range blobs {
		paths[each] = true
	}
	return paths
}
