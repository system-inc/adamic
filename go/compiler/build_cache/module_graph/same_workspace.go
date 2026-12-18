package module_graph

import "reflect"

// SameWorkspace says whether the go.work files at left and right say the same, as go reads each (SaidWorkspace): every
// directive, its go, toolchain and godebug lines, the modules it uses and its replacements, a use's directory and a
// directory replacement's compared as the directories they resolve to. One go can't read, or that says something
// WorkspaceSaid doesn't hold, says nothing the same. A runner's copy of the tree's go.work, naming the same modules by
// their absolute paths, is the same workspace, so a key can value the tree's graph when go builds in the copy.
func SameWorkspace(edit func(path string) ([]byte, error), left, right string) bool {
	leftSaid, leftError := SaidWorkspace(edit, left)
	rightSaid, rightError := SaidWorkspace(edit, right)
	return leftError == nil && rightError == nil && reflect.DeepEqual(leftSaid, rightSaid)
}
