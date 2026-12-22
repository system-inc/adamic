package recipe_reads

import (
	"fmt"
	"maps"
	"slices"
)

// shownBefore is how many of the files read before a build an answer names, beside how many there are.
const shownBefore = 5

// A heard is what a recipe's builds were heard to read, together: its products, each undeclared read with the products
// that made it, and the reads apart and before a build.
type heard struct {
	products []string
	unheld   map[string][]string
	missing  map[string][]string
	apart    map[string]map[string]bool
	before   map[string]string
}

// heardIn gathers what builds read, the products they read found among every, all the run built.
func heardIn(builds []*Build, every []*Build) heard {
	said := heard{
		unheld:  map[string][]string{},
		missing: map[string][]string{},
		apart:   map[string]map[string]bool{},
		before:  map[string]string{},
	}
	byKey := map[string]*Build{}
	for _, built := range every {
		byKey[built.Key] = built
	}
	for _, built := range builds {
		for key, at := range built.products {
			read := fmt.Sprintf("the product kept under %.12s, which this run didn't build\n        asked for at %s",
				key, at)
			if other := byKey[key]; other != nil {
				lacks := built.lacks(other)
				if lacks == "" {
					continue
				}
				read = fmt.Sprintf("%q\n        asked for at %s\n        which declares %s, that this one doesn't",
					other.Name, at, lacks)
			}
			said.unheld[read] = append(said.unheld[read], built.Name)
		}
		said.products = append(said.products, built.Name)
		for file, at := range built.undeclared {
			read := file + "\n        read at " + at
			said.missing[read] = append(said.missing[read], built.Name)
		}
		for file, why := range built.apart {
			if said.apart[why] == nil {
				said.apart[why] = map[string]bool{}
			}
			said.apart[why][file] = true
		}
		maps.Copy(said.before, built.before)
	}
	slices.Sort(said.products)
	said.products = slices.Compact(said.products)
	return said
}

// notes are what an answer says beside its verdict of the reads apart.
func (said heard) notes() []string {
	var notes []string
	for _, why := range slices.Sorted(maps.Keys(said.apart)) {
		notes = append(notes, fmt.Sprintf("  Harmless: it also read %s %s.",
			counted(len(said.apart[why]), "other file"), why))
	}
	return notes
}

// beforeListed are the lines of files, some of those read before a build, each with what read it, shownBefore at most.
func (said heard) beforeListed(files []string) []string {
	var lines []string
	for _, file := range files[:min(shownBefore, len(files))] {
		lines = append(lines, "    "+file+"\n        read at "+said.before[file])
	}
	if left := len(files) - shownBefore; left > 0 {
		lines = append(lines, fmt.Sprintf("    and %d more, under the places its note names", left))
	}
	return lines
}
