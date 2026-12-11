package reads_lines

import (
	"strings"

	"github.com/system-inc/adamic/go/internal/reads_lines/reads_comment"
)

// Line is one reads line: the package whose tests read, and what its comment declares.
type Line struct {
	Package     string
	Declaration reads_comment.Declaration
}

// modeWords are the words a reads line ends with for each form, as run.py's executorMap reads them; a line reading
// contents ends with its glob.
var modeWords = map[reads_comment.Mode]string{
	reads_comment.Contents:  "",
	reads_comment.Paths:     "paths",
	reads_comment.Generated: "generated",
}

// String is the line as executors.txt holds it.
func (line Line) String() string {
	fields := []string{"reads", line.Package, line.Declaration.Glob}
	if word := modeWords[line.Declaration.Mode]; word != "" {
		fields = append(fields, word)
	}
	return strings.Join(fields, " ")
}
