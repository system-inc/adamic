package product_recipes

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

// A CoveredRecipe is a row of recipes.json: a recipe, and Run, the job that built its products and held every read to
// what they declare, or Unrun, why none did. Note is anything a reader of Run should know, and its last part, opened by
// ReadBefore, says why the files its test read before the build don't matter.
type CoveredRecipe struct {
	Recipe
	Run   string `json:"run,omitempty"`
	Unrun string `json:"unrun,omitempty"`
	Note  string `json:"note,omitempty"`
}

// ReadBefore opens the part of a Note that explains what a recipe's test read before it asked for the build: the files
// or folders it was read from, a colon, and why they don't matter, or the flag that holds them.
const ReadBefore = "Read before the build: "

// ReasonWanted stands in a pasted row where that reason goes, which only a person can give.
const ReasonWanted = "<why these don't matter, or which flag holds them>"

var jobPattern = regexp.MustCompile(`^J-[0-9a-z]{7}$`)

// Refusal is why row can't stand, "" when it can: it names a job that covered it or says why none did, and not both,
// and its note has no reason left to give and gives none for a whole folder at the tree's top.
func (row CoveredRecipe) Refusal() string {
	named, reasoned := jobPattern.MatchString(row.Run), strings.TrimSpace(row.Unrun) != ""
	switch {
	case row.Run != "" && !named:
		return fmt.Sprintf("its run is %q, want the id Loom printed when the job was asked for, J- and seven more",
			row.Run)
	case named == reasoned:
		return "want the job that covered it in run, or in unrun why none did, and not both"
	case strings.Contains(row.Note, ReasonWanted):
		return "its note still wants the reason in place of " + ReasonWanted
	}
	if _, said, isSaid := strings.Cut(row.Note, ReadBefore); isSaid {
		named, _, _ := strings.Cut(said, ": ")
		for _, place := range strings.Split(named, ", ") {
			if top := strings.TrimSuffix(place, "/"); !strings.Contains(top, "/") && path.Ext(top) == "" {
				return fmt.Sprintf("its note explains all of %q, a folder at the tree's top, so nothing read later "+
					"would be asked about: name the folders below it", top)
			}
		}
	}
	return ""
}
