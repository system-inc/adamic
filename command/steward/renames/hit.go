package renames

import "fmt"

// Hit is one line of the candidate's text that still names an old spelling.
type Hit struct {
	// File is the path in the candidate tree, relative to its root.
	File string
	// Line counts from 1.
	Line int
	Old  string
	New  string
	Kind Kind
}

func (hit Hit) String() string {
	return fmt.Sprintf("%s:%d: names %s, now %s (%s)", hit.File, hit.Line, hit.Old, hit.New, hit.Kind)
}
