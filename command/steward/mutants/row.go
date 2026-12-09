package mutants

import "fmt"

// row is one mutant a declaration holds: a row of a table headed `| Mutant |`, its ordinal counted from 1 across the
// file's tables, at its line of the file, with its Patch, Red and Run cells, each with one pair of backticks around
// it taken off. unread names the columns whose cell isn't in machine form, empty for a row the step can run.
type row struct {
	file    string
	ordinal int
	line    uint64
	patch   string
	test    string
	run     string
	unread  []string
}

// name is the mutant's name, `<file>:<ordinal>`, as a red says it.
func (each row) name() string {
	return fmt.Sprintf("%s:%d", each.file, each.ordinal)
}
