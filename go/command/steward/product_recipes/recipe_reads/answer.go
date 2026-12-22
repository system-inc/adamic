package recipe_reads

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/product_recipes"
)

// An Answer is what a run says of one recipe, in the words of someone who edited one and knows nothing of the kit: its
// first line is the verdict, then the row or the files, then the rest.
type Answer struct {
	// Settled says nothing is left to do: the recipe is covered, or its row says why no run builds it.
	Settled bool
	Lines   []string
}

// unrunAdvice says when a row names no run.
const unrunAdvice = "  If nothing can build it here, since it only finds what another test builds or only a lane no " +
	"gate runs builds it,\n  its row says so in `unrun`, in place of `run`: a sentence that names what does build it."

// shownMissing is how many of a recipe's undeclared files an answer names, shownBefore how many of those read before a
// build, and shownBuilt how many of its products. Each says how many there are.
const (
	shownMissing = 20
	shownBefore  = 5
	shownBuilt   = 6
)

// buildsThrough are the builds asked for through name, a recipe as `<directory>.<function>`. A recipe that only makes
// what another declares has returned by then, so when no build was asked through it, they are those asked through the
// nearest functions that name it, which are answered with them, a product test only where it asked for the build
// itself, since a test can ask for another recipe's product too.
func buildsThrough(name string, found Usage, builds []*Build) ([]*Build, []string) {
	for _, ring := range found.rings(name) {
		var through []*Build
		by := map[string]bool{}
		for _, built := range builds {
			if slices.ContainsFunc(ring, func(each string) bool {
				askers := built.Askers
				if isProductTest(each) {
					askers = askers[:min(1, len(askers))]
				}
				asked := slices.ContainsFunc(askers, func(asker string) bool { return inFunction(asker, each) })
				if asked {
					by[each] = true
				}
				return asked
			}) {
				through = append(through, built)
			}
		}
		if len(through) > 0 {
			return through, slices.Sorted(maps.Keys(by))
		}
	}
	return nil, nil
}

// Ran is what a run's product tests came to: what they built, and why each that failed did.
type Ran struct {
	Builds []*Build
	Failed map[string]error
}

// plantedNote is the note of a row whose recipe built the controls' program alone.
const plantedNote = "Built over a program the run plants, since the corpus's list holds every one of the tree's."

// AnswerFor is recipe's answer from ran, by tests, each product test that leads to it, those this machine doesn't build
// among them. rows are recipes.json's, and job is the run's. A recipe has no answer when one of its tests failed, since
// what that test would have built wasn't heard.
func AnswerFor(
	recipe product_recipes.Recipe,
	rows []product_recipes.CoveredRecipe,
	found Usage,
	tests []string,
	ran Ran,
	job string,
) (Answer, error) {
	called := recipe.Package + " " + recipe.Function
	var notes []string
	for _, test := range tests {
		if failure := ran.Failed[test]; failure != nil {
			return Answer{Lines: []string{
				"No answer for " + called + ": a product test that builds it failed, so what it reads isn't known.",
				"  " + strings.ReplaceAll(failure.Error(), "\n", "\n  "),
			}}, nil
		}
		if where := found.Elsewhere(test); where != "" {
			notes = append(notes, "  Not heard here: "+test+", only built on "+where+".")
		}
	}
	name := recipe.Package + "." + recipe.Function
	through, by := buildsThrough(name, found, ran.Builds)
	if len(through) == 0 {
		return unbuilt(called, recipe, rows, tests, notes), nil
	}
	if !slices.Contains(by, name) {
		notes = append(notes, "  Answered by what "+strings.Join(by, " and ")+" built, since this function had "+
			"returned by then.\n  If it only finds what another test builds, its row says so in `unrun`.")
	}
	said := heardIn(through)
	notes = append(notes, said.notes()...)
	if len(said.missing) > 0 {
		lines := []string{
			fmt.Sprintf("Not covered: %s reads %d files it doesn't declare.", called, len(said.missing)),
			"An edit to one of them would leave its old product in use. Add each to the recipe's Files, or a folder",
			"that holds it, push, and run this again:",
		}
		reads := slices.Sorted(maps.Keys(said.missing))
		for _, read := range reads[:min(shownMissing, len(reads))] {
			lines = append(lines, fmt.Sprintf("    %s, for %s", read, listed(said.missing[read], 1)))
		}
		if left := len(reads) - shownMissing; left > 0 {
			lines = append(lines, fmt.Sprintf("    and %d more, not listed", left))
		}
		return Answer{Lines: slices.Concat(lines, notes)}, nil
	}
	covered := product_recipes.CoveredRecipe{Recipe: recipe, Run: job}
	if len(said.products) == 1 && said.products[0] == controlProduct {
		covered.Note = plantedNote
	}
	row, encodeError := json.MarshalIndent(covered, "    ", "    ")
	if encodeError != nil {
		return Answer{}, encodeError
	}
	return Answer{Settled: true, Lines: slices.Concat([]string{
		"Covered: " + called + " declares every file it was heard to read.",
		"Paste this " + placeOf(recipe, rows) + " in " + product_recipes.RecipesPath + ":",
		"    " + string(row),
		"  It built " + listed(said.products, shownBuilt) + ".",
	}, notes)}, nil
}

// unbuilt is the answer of a recipe no build was asked for through: settled when its row under its digest says why, and
// not covered otherwise.
func unbuilt(
	called string,
	recipe product_recipes.Recipe,
	rows []product_recipes.CoveredRecipe,
	tests []string,
	notes []string,
) Answer {
	for _, row := range rows {
		if row.Recipe == recipe && strings.TrimSpace(row.Unrun) != "" {
			return Answer{Settled: true, Lines: slices.Concat([]string{
				"Settled by its row: " + called + ", which nothing built here. " + row.Unrun,
			}, notes)}
		}
	}
	why := "  No product test leads to it."
	if len(tests) > 0 {
		why = fmt.Sprintf("  %d product tests lead to it, such as %s, and none asked for a build through it.",
			len(tests), tests[0])
	}
	return Answer{Lines: slices.Concat([]string{
		"Not covered: nothing built " + called + " here, so what it reads isn't known.",
		why,
	}, notes, []string{unrunAdvice})}
}

// placeOf is where recipe's row goes among rows, which are in order by package and function.
func placeOf(recipe product_recipes.Recipe, rows []product_recipes.CoveredRecipe) string {
	place := "first"
	for _, row := range rows {
		if row.Package == recipe.Package && row.Function == recipe.Function {
			return "over its row"
		}
		if row.Package < recipe.Package || row.Package == recipe.Package && row.Function < recipe.Function {
			place = "after the row of " + row.Package + " " + row.Function
		}
	}
	return place
}

// A heard is what a recipe's builds were heard to read, together: its products, each undeclared read with the products
// that made it, and the reads apart and before a build.
type heard struct {
	products []string
	missing  map[string][]string
	apart    map[string]map[string]bool
	before   map[string]string
}

// heardIn gathers what builds read.
func heardIn(builds []*Build) heard {
	said := heard{missing: map[string][]string{}, apart: map[string]map[string]bool{}, before: map[string]string{}}
	for _, built := range builds {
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

// notes are what an answer says beside its verdict of the reads apart and of those before a build.
func (said heard) notes() []string {
	var notes []string
	for _, why := range slices.Sorted(maps.Keys(said.apart)) {
		notes = append(notes, fmt.Sprintf("  Harmless: %d other files were read %s.", len(said.apart[why]), why))
	}
	if len(said.before) > 0 {
		files := slices.Sorted(maps.Keys(said.before))
		shown := ""
		for _, file := range files[:min(shownBefore, len(files))] {
			shown += fmt.Sprintf("\n    %s\n        read at %s", file, said.before[file])
		}
		notes = append(notes, fmt.Sprintf("  Worth a look: its test read %d files before it asked for the build. If "+
			"the build is made from them,\n  they belong in its Files, or in a flag that holds what was read:%s",
			len(files), shown))
	}
	return notes
}

// listed is how many of names there are and the first shown of them.
func listed(names []string, shown int) string {
	sorted := slices.Compact(slices.Sorted(slices.Values(names)))
	quoted := ""
	for index, name := range sorted[:min(shown, len(sorted))] {
		if index > 0 {
			quoted += ", "
		}
		quoted += fmt.Sprintf("%q", name)
	}
	if len(sorted) == 1 {
		return "the product " + quoted
	}
	if len(sorted) > shown {
		return fmt.Sprintf("%d products, such as %s", len(sorted), quoted)
	}
	return fmt.Sprintf("%d products, %s", len(sorted), quoted)
}

// Report is what a run says of answers, the verdict in its first line: the answers that still need something first, a
// blank line between them, and then how they were checked. It says whether every one is settled.
func Report(answers []Answer) ([]string, bool) {
	var open [][]string
	var closed [][]string
	for _, answered := range answers {
		if answered.Settled {
			closed = append(closed, answered.Lines)
		} else {
			open = append(open, answered.Lines)
		}
	}
	var lines []string
	if first := summary(answers); first != "" {
		lines = append(lines, first, "")
	}
	for _, each := range slices.Concat(open, closed) {
		lines = append(append(lines, each...), "")
	}
	return append(lines, checked), len(open) == 0
}

// summary is the first line of a run that answers for more than one recipe, "" for one, whose own answer begins it.
func summary(answers []Answer) string {
	settled := 0
	for _, answered := range answers {
		if answered.Settled {
			settled++
		}
	}
	switch {
	case len(answers) == 1:
		return ""
	case settled == len(answers):
		return fmt.Sprintf("Nothing left to cover: all %d recipes are settled.", len(answers))
	}
	return fmt.Sprintf("Not done: %d of %d recipes still need something, first below.", len(answers)-settled,
		len(answers))
}

// checked is how a run came to be believed and what no run of this kit hears, said after every answer.
const checked = "How this was checked: first, the run took three files out of two recipes and saw all three named as " +
	"missing, so it\nwould have named one here. It can't see what clang, Node or go read once a build starts them, " +
	"nor the recipe's own Go code."

var jobPattern = regexp.MustCompile(`\b[Jj]-([0-9a-z]{7})\b`)

// unnamedJob stands where a row's job goes when the run can't tell its own, and no row stands with it (Refusal).
const unnamedJob = "<the id Loom printed for this job, J- and seven more>"

// JobName is the Loom job environment is a process of, by the one job its values name, such as the user Loom makes for
// it, or unnamedJob.
func JobName(environment []string) string {
	named := map[string]bool{}
	for _, each := range environment {
		for _, found := range jobPattern.FindAllStringSubmatch(each, -1) {
			named["J-"+found[1]] = true
		}
	}
	for job := range named {
		if len(named) == 1 {
			return job
		}
	}
	return unnamedJob
}
