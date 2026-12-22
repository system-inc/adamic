package recipe_reads

import (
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
	// Rows are recipes.json's once what this answer says is pasted, which the next answer's place is found among.
	Rows []product_recipes.CoveredRecipe
}

// unrunAdvice says when a row names no run.
const unrunAdvice = "  If nothing can build it here, since it only finds what another test builds or only a lane no " +
	"gate runs builds it,\n  its row says so in `unrun`, in place of `run`: a sentence that names what does build it."

// readsAdvice is what a `// Reads:` comment beside a newly named file brings, said where someone is about to name one:
// the comment settles nothing here, and one written without its line is the next red.
const readsAdvice = "  Naming a file needs no `// Reads:` comment for this. If you write one, run\n" +
	"      go run ./go/internal/reads_lines/cmd/reads_lines -write\n" +
	"  from the tree's root and commit what it changes too, or that check is the next red."

// shownMissing is how many of a recipe's undeclared files an answer names, and shownBuilt how many of its products.
// Each says how many there are.
const (
	shownMissing = 20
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

// Ran is what a run's product tests came to: what they built, why each that failed did, and why each that skipped did,
// with the reruns the floor lays to the tree's functions (RerunsOf).
type Ran struct {
	Reruns  map[string]Rerun
	Builds  []*Build
	Failed  map[string]error
	Skipped map[string]string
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
	var notes []string
	// unheard is what the row says for good of what this run couldn't hear.
	var unheard []string
	for _, test := range tests {
		if failure := ran.Failed[test]; failure != nil {
			return Answer{Rows: rows, Lines: []string{
				"No answer for " + called(recipe) + ": a product test that builds it failed, so what it reads isn't " +
					"known.",
				"  " + strings.ReplaceAll(failure.Error(), "\n", "\n  "),
			}}, nil
		}
		if where := found.Elsewhere(test); where != "" {
			unheard = append(unheard, "Not heard: "+test+", only built on "+where+".")
		} else if why, isSkipped := ran.Skipped[test]; isSkipped {
			unheard = append(unheard, "Not heard: "+test+", which skipped: "+why)
		}
	}
	name := recipe.Package + "." + recipe.Function
	for _, each := range unheard {
		notes = append(notes, "  "+each)
	}
	if rerun, isRerun := ran.Reruns[name]; isRerun {
		notes = append(notes, rerun.note())
	}
	through, by := buildsThrough(name, found, ran.Builds)
	if len(through) == 0 {
		return unbuilt(recipe, rows, tests, notes), nil
	}
	said := heardIn(through, ran.Builds)
	notes = append(notes, said.notes()...)
	if len(said.unheld) > 0 {
		lines := []string{
			fmt.Sprintf("Not covered: %s is built from %s it doesn't hold.", called(recipe),
				counted(len(said.unheld), "other product")),
			"When one of them is built anew, this one would stay as it was. Make its Inputs through",
			"build_cache.HoldingProducts, given the other's Inputs, push, and run this again:",
		}
		lines = append(lines, readsListed(said.unheld)...)
		if len(said.missing) > 0 {
			lines = append(lines, fmt.Sprintf("It also reads %s it doesn't declare, which go in its Files:",
				counted(len(said.missing), "file")))
			lines = append(lines, readsListed(said.missing)...)
		}
		return Answer{Rows: rows, Lines: slices.Concat(lines, notes)}, nil
	}
	if len(said.missing) > 0 {
		lines := []string{
			fmt.Sprintf("Not covered: %s reads %s it doesn't declare.", called(recipe),
				counted(len(said.missing), "file")),
			"An edit to one of them would leave its old product in use. Add each to the recipe's Files, or a folder",
			"that holds it, push, and run this again:",
		}
		lines = append(lines, readsListed(said.missing)...)
		return Answer{Rows: rows, Lines: slices.Concat(lines, []string{readsAdvice}, notes)}, nil
	}
	if !slices.Contains(by, name) {
		notes = append(notes, "  Answered by what "+strings.Join(by, " and ")+" built, since this function had "+
			"returned by then.\n  If it only finds what another test builds, its row says so in `unrun`.")
	}
	covered := product_recipes.CoveredRecipe{Recipe: recipe, Run: job}
	if len(said.products) == 1 && said.products[0] == controlProduct {
		unheard = append(unheard, plantedNote)
	}
	explanation := explanationOf(recipe, rows)
	unsaid := unexplained(said.before, explanation)
	switch {
	case len(unsaid) > 0:
		unheard = append(unheard, product_recipes.ReadBefore+
			strings.Join(placesOf(slices.Collect(maps.Keys(said.before))), ", ")+": "+product_recipes.ReasonWanted)
	case len(said.before) > 0:
		unheard = append(unheard, explanation)
		notes = append(notes, "  Its row explains what its test read before the build, so check it still holds. "+
			explanation)
	}
	covered.Note = strings.Join(unheard, " ")
	pasted, pastingError := pastingOf(covered, rows)
	if pastingError != nil {
		return Answer{}, pastingError
	}
	if len(unsaid) > 0 {
		lines := []string{
			fmt.Sprintf("Not settled: %s declares every file its build was heard to read, but its test read %s "+
				"before it\nasked for the build, and its row doesn't say why that does no harm.", called(recipe),
				counted(len(unsaid), "file")),
			"If the build is made from them, add them to its Files, or hold what was read in a flag, push, and run " +
				"this again.\nIf it isn't, say so in its row, in place of " + product_recipes.ReasonWanted + ":",
		}
		lines = append(lines, said.beforeListed(unsaid)...)
		if explanation != "" {
			lines = append(lines, "  Its row says of others: "+explanation)
		}
		return Answer{Rows: withRow(rows, covered), Lines: slices.Concat(lines, []string{
			"In " + product_recipes.RecipesPath + ":", pasted.where, pasted.text,
		}, notes)}, nil
	}
	return Answer{Settled: true, Rows: withRow(rows, covered), Lines: slices.Concat([]string{
		"Covered: " + called(recipe) + " declares every file it was heard to read.",
		"In " + product_recipes.RecipesPath + ":",
		pasted.where,
		pasted.text,
		"  It built " + listed(said.products, shownBuilt) + ".",
	}, notes)}, nil
}

// unbuilt is the answer of a recipe no build was asked for through: settled when its row under its digest says why, and
// not covered otherwise.
func unbuilt(
	recipe product_recipes.Recipe,
	rows []product_recipes.CoveredRecipe,
	tests []string,
	notes []string,
) Answer {
	for _, row := range rows {
		if row.Recipe == recipe && strings.TrimSpace(row.Unrun) != "" {
			return Answer{Settled: true, Rows: rows, Lines: slices.Concat([]string{
				"Settled by its row: " + called(recipe) + ", which nothing built here. " + row.Unrun,
			}, notes)}
		}
	}
	why := "  No product test leads to it."
	if len(tests) > 0 {
		why = fmt.Sprintf("  %s can lead to it, such as %s, and no build was asked for through it.",
			counted(len(tests), "product test"), tests[0])
	}
	return Answer{Rows: rows, Lines: slices.Concat([]string{
		"Not covered: nothing built " + called(recipe) + " here, so what it reads isn't known.",
		why,
	}, notes, []string{unrunAdvice})}
}

// readsListed are the lines of reads, each with the products that made it, shownMissing at most.
func readsListed(reads map[string][]string) []string {
	var lines []string
	for _, read := range slices.Sorted(maps.Keys(reads))[:min(shownMissing, len(reads))] {
		lines = append(lines, fmt.Sprintf("    %s, for %s", read, listed(reads[read], 1)))
	}
	if left := len(reads) - shownMissing; left > 0 {
		lines = append(lines, fmt.Sprintf("    and %d more, not listed", left))
	}
	return lines
}

// counted is count of what one calls, with an s for any count but one.
func counted(count int, one string) string {
	if count == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", count, one)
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

// checked is how a run came to be believed and what no run of this kit hears, said after every answer.
const checked = "How this was checked: first, the run took three files out of two recipes, and had a product read " +
	"another it doesn't hold,\nand saw all four named, so it would have named one here. It can't see what clang, " +
	"Node or go read once a build starts\nthem, a product handed to a build that its test asked for first, nor the " +
	"recipe's own Go code."

var jobPattern = regexp.MustCompile(`\b[Jj]-([0-9a-z]{7})\b`)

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

// Verdict is a run's last line, which cover.sh and CoverCommand each hold it to: only a settled one passes.
func Verdict(settled bool, unanswered bool) string {
	switch {
	case unanswered:
		return "Verdict: no answer, for the reason above, so nothing is covered."
	case settled:
		return product_recipes.SettledVerdict + ", with nothing left to do but paste what is above."
	}
	return "Verdict: not settled. What is still needed is above."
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
	return fmt.Sprintf("Not done: %d of %d recipes left to settle, first below.", len(answers)-settled, len(answers))
}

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
