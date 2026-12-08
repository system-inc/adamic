package a_check

import "strings"

// program is one .a program the step checks: its path, slash-separated from the root, and what its first line
// promises adamic c does with it, "" when it promises nothing and so must check clean.
type program struct {
	path    string
	promise string
}

// promiseOf is what a program's content promises on its first line: the words after `// a-check:`, trimmed, as
// run.py reads them, and "" when the first line doesn't start that way.
func promiseOf(content []byte) string {
	first, _, _ := strings.Cut(string(content), "\n")
	promise, promised := strings.CutPrefix(strings.TrimSpace(first), promisePrefix)
	if !promised {
		return ""
	}
	return strings.TrimSpace(promise)
}
