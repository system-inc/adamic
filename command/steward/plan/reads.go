package plan

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/internal/reads_lines"
	"github.com/system-inc/adamic/testing/tracked"
)

// readsLinesWrite is the command that writes the reads lines from the // Reads comments.
const readsLinesWrite = "go run ./internal/reads_lines/cmd/reads_lines -write"

// checkReads holds the candidate's tree to its // Reads comments: the committed executors.txt's reads lines against
// the lines reads_lines writes from the comments, each line only one side holds a red; and each comment whose glob
// matches no tracked path, a red on the comment's line, since its files moved or were deleted and the comment keys
// nothing, unless an allow line of the base's executors.txt exempts its package's glob. A comment's glob matches as
// the gate's readers match it, * and ? spanning directories, and a glob with no wildcard matches the tracked file it
// names or any tracked file under the directory it names.
func checkReads(judged judged) (outcome, error) {
	found := outcome{
		message: "the // Reads comments and " + reads_lines.ExecutorsPath +
			" disagree, or a comment's glob matches no tracked path",
	}
	generated, generateError := reads_lines.Generate(judged.root)
	if generateError != nil {
		return outcome{}, generateError
	}
	committed, readError := os.ReadFile(filepath.Join(judged.root, filepath.FromSlash(reads_lines.ExecutorsPath)))
	if readError != nil && !errors.Is(readError, os.ErrNotExist) {
		return outcome{}, readError
	}
	if !bytes.Equal(committed, generated) {
		found.reds = append(found.reds, readsDrift(committed, generated)...)
	}
	baseTree, baseTreeError := treeAt(judged.git, judged.base)
	if baseTreeError != nil {
		return outcome{}, baseTreeError
	}
	baseExecutors, baseExecutorsError := executorsIn(judged.git, baseTree)
	if baseExecutorsError != nil {
		return outcome{}, baseExecutorsError
	}
	dead, deadError := deadComments(judged.root, readsAllowsIn(baseExecutors))
	if deadError != nil {
		return outcome{}, deadError
	}
	found.reds = append(found.reds, dead...)
	return found, nil
}

// readsAllow is what one allow line of an executors.txt exempts: the dead comment of one package naming one glob.
type readsAllow struct {
	directory string
	glob      string
}

// readsAllowLine is an allow line of executors.txt, "# allow: <package> <glob>: <why>", and readsAllowFields its words
// after "allow:", trimmed, as run.py's readsAllowLine and readsAllowFields read them: a package and a glob, neither
// with a space in it, then a colon and the why, never empty.
var (
	readsAllowLine   = regexp.MustCompile(`^\s*#\s*allow:(.*)`)
	readsAllowFields = regexp.MustCompile(`^(\S+)\s+(\S+):\s+\S`)
)

// writtenAllow is one allow line of an executors.txt as written: its number counting from 1, what it exempts, and
// whether it is well formed, with its package, its glob and its why. One that isn't exempts nothing.
type writtenAllow struct {
	number uint64
	allow  readsAllow
	formed bool
}

// writtenAllowsIn is every allow line of an executors.txt's content, in its order.
func writtenAllowsIn(content []byte) []writtenAllow {
	var written []writtenAllow
	number := uint64(0)
	for line := range strings.Lines(string(content)) {
		number++
		words := readsAllowLine.FindStringSubmatch(line)
		if words == nil {
			continue
		}
		allow := writtenAllow{number: number}
		if fields := readsAllowFields.FindStringSubmatch(strings.TrimSpace(words[1])); fields != nil {
			allow.allow = readsAllow{directory: fields[1], glob: fields[2]}
			allow.formed = true
		}
		written = append(written, allow)
	}
	return written
}

// readsAllowsIn is each well-formed allow line of an executors.txt's content. One without its why exempts nothing.
func readsAllowsIn(content []byte) map[readsAllow]bool {
	allows := map[readsAllow]bool{}
	for _, written := range writtenAllowsIn(content) {
		if written.formed {
			allows[written.allow] = true
		}
	}
	return allows
}

// readsDrift is a red for each reads line only one of committed and generated holds: a committed one on its line of
// executors.txt, a generated one naming the comment that makes it. Files that hold the same lines in another order
// are one red.
func readsDrift(committed []byte, generated []byte) []report.Finding {
	generatedLines := readsLinesOf(generated)
	committedLines := readsLinesOf(committed)
	var reds []report.Finding
	for _, line := range committedLines {
		if slices.ContainsFunc(generatedLines, func(each numberedLine) bool { return each.text == line.text }) {
			continue
		}
		reds = append(reds, report.Finding{
			File:    new(reads_lines.ExecutorsPath),
			Line:    new(line.number),
			Rule:    "ReadsLineUndeclared",
			Message: fmt.Sprintf("holds `%s`, which no // Reads comment declares; run %s", line.text, readsLinesWrite),
		})
	}
	for _, line := range generatedLines {
		if slices.ContainsFunc(committedLines, func(each numberedLine) bool { return each.text == line.text }) {
			continue
		}
		reds = append(reds, report.Finding{
			File:    new(reads_lines.ExecutorsPath),
			Rule:    "ReadsLineMissing",
			Message: fmt.Sprintf("lacks `%s`, which a // Reads comment declares; run %s", line.text, readsLinesWrite),
		})
	}
	if len(reds) == 0 {
		reds = append(reds, report.Finding{
			File: new(reads_lines.ExecutorsPath),
			Rule: "ReadsLinesOrder",
			Message: "holds the lines the // Reads comments make, in another order or spacing than reads_lines " +
				"writes; run " + readsLinesWrite,
		})
	}
	return reds
}

// numberedLine is one line of a file, its text without its newline and its number counting from 1.
type numberedLine struct {
	text   string
	number uint64
}

// readsLinesOf is each reads line of an executors.txt (reads_lines.IsReadsLine), with its number.
func readsLinesOf(content []byte) []numberedLine {
	var lines []numberedLine
	number := uint64(0)
	for line := range strings.Lines(string(content)) {
		number++
		if reads_lines.IsReadsLine(line) {
			lines = append(lines, numberedLine{text: strings.TrimRight(line, "\r\n"), number: number})
		}
	}
	return lines
}

// deadComments is a red for each // Reads comment reads_lines makes a line of (reads_lines.Comments) whose glob
// matches no tracked path at root, a gitlink's own path among them, and that allows doesn't exempt.
func deadComments(root string, allows map[readsAllow]bool) ([]report.Finding, error) {
	entries, filesError := tracked.Files(root)
	if filesError != nil {
		return nil, filesError
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		files = append(files, entry.Path)
	}
	slices.Sort(files)
	comments, commentsError := reads_lines.Comments(root)
	if commentsError != nil {
		return nil, commentsError
	}
	var reds []report.Finding
	for _, comment := range comments {
		if globMatchesTracked(files, comment.Declaration.Glob) ||
			allows[readsAllow{directory: comment.Package, glob: comment.Declaration.Glob}] {
			continue
		}
		reds = append(reds, report.Finding{
			File: new(comment.File),
			Line: new(comment.Line),
			Rule: "ReadsDead",
			Message: fmt.Sprintf(
				"`%s` matches no tracked path: point it at where the file lives now, or delete it",
				comment.Declaration.Comment(),
			),
		})
	}
	return reds, nil
}

// globMatchesTracked says glob matches one of files, sorted tracked paths, as the gate's readers match a reads glob
// (run.py's readsTargets, the planner's MatchTracked): with a wildcard, by fnmatch, where * and ? span directories,
// trying only the paths that start with the glob's literal head; without one, the path itself or any path under it.
func globMatchesTracked(files []string, glob string) bool {
	head, wildcard := glob, false
	if end := strings.IndexAny(glob, "*?["); end >= 0 {
		head, wildcard = glob[:end], true
	}
	if !wildcard {
		under := strings.TrimSuffix(glob, "/") + "/"
		_, isTracked := slices.BinarySearch(files, glob)
		start, _ := slices.BinarySearch(files, under)
		return isTracked || start < len(files) && strings.HasPrefix(files[start], under)
	}
	start, _ := slices.BinarySearch(files, head)
	for _, file := range files[start:] {
		if !strings.HasPrefix(file, head) {
			return false
		}
		if fnmatch(glob, file) {
			return true
		}
	}
	return false
}

// fnmatch is Python's fnmatch.fnmatchcase as the gate matches its globs: * and ? match any character, / included. It
// matches as the merge line's planner does (planner/reads.go), through path.Match with / swapped for a byte no
// repository path holds, since path.Match stops * at /.
func fnmatch(pattern string, name string) bool {
	if !strings.ContainsAny(pattern, "*?[") {
		return pattern == name
	}
	const slash = "\x01"
	matched, matchError := path.Match(strings.ReplaceAll(pattern, "/", slash), strings.ReplaceAll(name, "/", slash))
	return matchError == nil && matched
}
