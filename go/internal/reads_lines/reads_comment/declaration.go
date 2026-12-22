// Package reads_comment is the grammar of a // Reads comment, which declares, beside the code that reads it, a file a
// package's tests read outside their Go closure. go/internal/reads_lines makes each one a reads line of
// go/command/steward/policy/executors.txt, and go/internal/adamic_lint/repo_walk takes each as declaring a walk.
//
// A comment is one of four forms, each naming one glob or path that holds no space as Go's unicode.IsSpace reads one:
//
//	// Reads: <glob>             the tests read what the matching files hold
//	// Reads paths: <glob>       the tests read which matching paths exist, never what they hold
//	// Reads imports: <glob>     the tests load the matching programs: what they hold, and each file they import
//	// Reads generated: <list>   the tests read what the generated list at <list> names
//
// run.py's readsComments reads the first form by the same rule: the prefix, one space, one glob and nothing else. It
// matches none of the others: two write their mode in their line, and an imports comment writes lines of the first
// form.
package reads_comment

import (
	"strings"
	"unicode"
)

// Mode is what a package's tests read of the paths a comment names.
type Mode string

const (
	// Contents reads what the files hold, so an edit to one moves the package's key.
	Contents Mode = "Contents"
	// Paths reads which paths exist, so only an added or deleted path moves the key.
	Paths Mode = "Paths"
	// Imports reads what the matching programs hold and what each file their imports lead to holds, so a program's new
	// import is declared by the program.
	Imports Mode = "Imports"
	// Generated reads what a generated list names, so the list bounds what is read.
	Generated Mode = "Generated"
)

// Declaration is one comment's mode and the glob or path it names.
type Declaration struct {
	Mode Mode
	Glob string
}

// prefixes are each form's text up to its glob, one space included.
var prefixes = []struct {
	prefix string
	mode   Mode
}{
	{prefix: "// Reads: ", mode: Contents},
	{prefix: "// Reads paths: ", mode: Paths},
	{prefix: "// Reads imports: ", mode: Imports},
	{prefix: "// Reads generated: ", mode: Generated},
}

// Parse reads a comment's text as go/ast and go/scanner give it, the slashes included and the newline left out. It
// is a declaration when it is one form's prefix followed by a glob that is neither empty nor holds a space, and
// anything else declares nothing: a /* */ comment, a comment with words before the prefix, or a glob followed by more.
func Parse(text string) (Declaration, bool) {
	for _, form := range prefixes {
		glob, found := strings.CutPrefix(text, form.prefix)
		if !found {
			continue
		}
		if glob == "" || strings.ContainsFunc(glob, unicode.IsSpace) {
			return Declaration{}, false
		}
		return Declaration{Mode: form.mode, Glob: glob}, true
	}
	return Declaration{}, false
}

// Comment is the comment that declares declaration, the text Parse reads back as it, or "" for a mode that is none of
// the four, which no comment declares.
func (declaration Declaration) Comment() string {
	for _, form := range prefixes {
		if form.mode == declaration.Mode {
			return form.prefix + declaration.Glob
		}
	}
	return ""
}
