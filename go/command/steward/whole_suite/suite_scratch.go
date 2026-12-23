package whole_suite

import "io"

// suiteScratch is the scratch the two steps share, directly in root, with the watch on its filesystem's room from
// Products' start, nil when the room can't be read.
type suiteScratch struct {
	root string
	path string
	use  *scratchUse
}

// remove says on output, as stepName, what the run took of the scratch's filesystem, then removes the scratch.
func (scratch suiteScratch) remove(output io.Writer, stepName string) {
	if scratch.use != nil {
		scratch.use.say(output, stepName)
	}
	removeScratch(output, stepName, scratch.root, scratchPrefix, scratch.path)
}
