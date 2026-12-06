package renames

import (
	"regexp"
	"slices"
	"strings"
)

// RecordShape is one path shape of Adamic's dated records: files that say what happened at one time, such as a run's
// log or a review's evidence. A record rightly keeps naming the paths of its day after a later change moves them, so
// a record's text is never a hit.
type RecordShape struct {
	// Name is the shape as a reviewer reads it, a glob.
	Name    string
	Matches func(path string) bool
}

// runStamp is a run's directory under runs/, named for the moment it started
// (stage3/meter/runs/20261007T053859Z.fVzNrN/).
var runStamp = regexp.MustCompile(`(^|/)runs/[0-9]{8}T[0-9]{6}Z[^/]*/`)

// RecordShapes is policy, not something derived: Adamic defines no dated record of its own (.gitattributes names only
// input fixtures, and Cohere.jsonc's review/** is a formatting rule), so the list is declared here, in one place,
// where a reviewer sees it, until #m5e8zcz moves the records out of the tree. Because a candidate could loosen it for
// itself, once verify runs on Land the list is to be read from the base, never the candidate.
var RecordShapes = []RecordShape{
	{Name: "**/*.log", Matches: func(path string) bool { return strings.HasSuffix(path, ".log") }},
	{Name: "**/evidence/**", Matches: underFolderNamed("evidence")},
	{Name: "**/runs/<stamp>/**", Matches: runStamp.MatchString},
	{Name: "review/**", Matches: func(path string) bool { return strings.HasPrefix(path, "review/") }},
}

// underFolderNamed answers whether a path lies under a folder with this name, at any depth.
func underFolderNamed(name string) func(path string) bool {
	return func(path string) bool {
		segments := strings.Split(path, "/")
		return slices.Contains(segments[:len(segments)-1], name)
	}
}

// isRecord says whether the file at path, relative to the tree's root, is a dated record by RecordShapes.
func isRecord(path string) bool {
	return slices.ContainsFunc(RecordShapes, func(shape RecordShape) bool { return shape.Matches(path) })
}
