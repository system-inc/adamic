package reads_lines

import (
	"strings"

	"github.com/system-inc/adamic/go/internal/reads_lines/reads_comment"
)

// Line is one reads line: the package whose tests read, what its comment declares, and whether every comment that
// declares it is Guard, which writes its guard-only line (GuardOnlyString) beside it.
type Line struct {
	Package     string
	Declaration reads_comment.Declaration
	GuardOnly   bool
}

// GuardOnlyWord is the first word of a guard-only line, which marks the reads line of the same package, glob and mode
// as declared by guard tests alone.
const GuardOnlyWord = "guard-only"

// modeWords are the words a reads line ends with for each form, as run.py's executorMap reads them; a line reading
// contents ends with its glob.
var modeWords = map[reads_comment.Mode]string{
	reads_comment.Contents:  "",
	reads_comment.Paths:     "paths",
	reads_comment.Generated: "generated",
}

// String is the line as executors.txt holds it.
func (line Line) String() string {
	return line.spelled("reads")
}

// GuardOnlyString is the line's guard-only line as executors.txt holds it: the reads line with GuardOnlyWord first.
func (line Line) GuardOnlyString() string {
	return line.spelled(GuardOnlyWord)
}

// spelled is the line's words after first: its package, its glob and its mode's word, when it has one.
func (line Line) spelled(first string) string {
	fields := []string{first, line.Package, line.Declaration.Glob}
	if word := modeWords[line.Declaration.Mode]; word != "" {
		fields = append(fields, word)
	}
	return strings.Join(fields, " ")
}
