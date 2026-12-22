// Package reads_glob matches a glob of go/command/steward/policy/executors.txt to a path, the one way its readers and
// the writer of its reads lines (go/internal/reads_lines) match one.
//
// Adamic Loom's planner, in the adamic-loom module, holds the twin of this reading: planner/reads.go's fnmatch matches
// a glob as Match does. A change to how either reads here changes there in the same step.
package reads_glob

import (
	"path"
	"strings"
)

// slash stands for / while a glob is matched: a byte no repository path holds, so path.Match's * and ? run past it.
const slash = "\x01"

// Match says name fits pattern as Python's fnmatch.fnmatchcase reads it, which is how run.py and Loom's planner match
// an executors.txt glob: * matches any run of characters and ? any one, / among them, so * spans directories; [seq]
// matches one character the class holds, ranges such as [a-z] among it; and a pattern holding none of *, ? or [ matches
// only the name it spells. It matches through path.Match with each / of both written as slash, since path.Match stops *
// and ? at /. A pattern path.Match can't read matches nothing, and executors.Parse refuses a policy holding one. Python
// and path.Match still read some globs apart (a class opening [! or [^, a backslash, a [ opening no class), which
// Plan's reads rules name wherever a // Reads comment holds one.
func Match(pattern string, name string) bool {
	if !strings.ContainsAny(pattern, "*?[") {
		return pattern == name
	}
	matched, matchError := path.Match(slashless(pattern), slashless(name))
	return matchError == nil && matched
}

// Matchable is nil for a pattern Match can read, and the reason it can't otherwise.
func Matchable(pattern string) error {
	_, matchError := path.Match(slashless(pattern), "")
	return matchError
}

// slashless is text with each / written as slash.
func slashless(text string) string {
	return strings.ReplaceAll(text, "/", slash)
}
