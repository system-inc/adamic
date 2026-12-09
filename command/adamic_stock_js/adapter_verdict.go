package main

import (
	"fmt"
	"strings"
)

// adapterVerdict is what the tool found of one adapter: its name, how many of the files it changes it compared, the
// files it changes that emit no JavaScript of tsc's (outside src, or declarations alone), and each compared file whose
// JavaScript differs from before the adapter, with where.
type adapterVerdict struct {
	name      string
	compared  int
	unread    []string
	different []string
}

// record is the verdict as --json prints it, its lists empty rather than null.
func (verdict adapterVerdict) record() verdictRecord {
	return verdictRecord{
		Name:      verdict.name,
		Compared:  verdict.compared,
		Unread:    append([]string{}, verdict.unread...),
		Different: append([]string{}, verdict.different...),
	}
}

// identical says the adapter leaves tsc's emitted JavaScript as it found it.
func (verdict adapterVerdict) identical() bool {
	return len(verdict.different) == 0
}

// line is the verdict as the tool prints it: `IDENTICAL <name> compared <n> unread <m>`, or `DIFFERENT <name> ...`
// followed by each differing file on a line of its own.
func (verdict adapterVerdict) line() string {
	word := "IDENTICAL"
	if !verdict.identical() {
		word = "DIFFERENT"
	}
	text := fmt.Sprintf("%s %s compared %d unread %d", word, verdict.name, verdict.compared, len(verdict.unread))
	for _, different := range verdict.different {
		text += "\n  " + different
	}
	return strings.TrimRight(text, "\n")
}
