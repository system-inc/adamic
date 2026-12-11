// Package executors reads the gate's executor policy, go/command/steward/policy/executors.txt
// (reads_lines.ExecutorsPath), for every steward step that reads it: how a glob of it matches a path (Match), its
// executor rules in file order, its a-check exemptions and its modes (Parse), and the rule a path falls to
// (Policy.FirstExecutor). One reader, so no two steps key or judge a path by different readings of one line. The
// nearest-package walk a path's owner is found by is reads_lines.NearestPackage.
//
// Adamic Loom's planner, in the adamic-loom module, holds the twin of this reading: planner/reads.go's fnmatch matches
// a glob as Match does, and planner/ownfiles.go walks to a file's nearest package as reads_lines.NearestPackage does. A
// change to how either reads here changes there in the same step.
package executors

import (
	"path"
	"strings"
)

// slash stands for / while a glob is matched: a byte no repository path holds, so path.Match's * and ? run past it.
const slash = "\x01"

// Match says name fits pattern as Python's fnmatch.fnmatchcase reads it, which is how run.py and Loom's planner match
// an executors.txt glob: * matches any run of characters and ? any one, / among them, so * spans directories; [seq]
// matches one character the class holds, ranges such as [a-z] among it; and a pattern holding none of *, ? or [ matches
// only the name it spells. It matches through path.Match with each / of both written as slash, since path.Match stops
// * and ? at /. A pattern path.Match can't read matches nothing, and Parse refuses a policy holding one. Python and
// path.Match still read some globs apart (a class opening [! or [^, a backslash, a [ opening no class), which Plan's
// reads rules name wherever a // Reads comment holds one.
func Match(pattern string, name string) bool {
	if !strings.ContainsAny(pattern, "*?[") {
		return pattern == name
	}
	matched, matchError := path.Match(slashless(pattern), slashless(name))
	return matchError == nil && matched
}

// matchable is nil for a pattern path.Match can read, and the reason it can't otherwise.
func matchable(pattern string) error {
	_, matchError := path.Match(slashless(pattern), "")
	return matchError
}

// slashless is text with each / written as slash.
func slashless(text string) string {
	return strings.ReplaceAll(text, "/", slash)
}
