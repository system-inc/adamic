package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/product_recipes"
)

// An answer is what a run says of one recipe: covered, or why it isn't, and what to do then.
type answer struct {
	covered bool
	lines   []string
}

// unrunAdvice says when a row names no run.
const unrunAdvice = "If it builds nothing, or only a lane no gate runs builds it, its row says so in `unrun`, a " +
	"sentence that names what does build it, in place of `run`."

// shownBefore is how many of the files read before a build an answer names.
const shownBefore = 5

// buildsThrough are the builds asked for through name, a recipe as `<directory>.<function>`. A recipe that only makes
// what another declares has returned by then, so when no build was asked through it, they are those asked through the
// nearest functions that name it, a product test only where it asked for the build itself, since a test can ask for
// another recipe's product too.
func buildsThrough(name string, found usage, builds []*build) []*build {
	for _, ring := range found.rings(name) {
		var through []*build
		for _, built := range builds {
			if slices.ContainsFunc(ring, func(each string) bool {
				askers := built.Askers
				if isProductTest(each) {
					askers = askers[:min(1, len(askers))]
				}
				return slices.ContainsFunc(askers, func(asker string) bool { return inFunction(asker, each) })
			}) {
				through = append(through, built)
			}
		}
		if len(through) > 0 {
			return through
		}
	}
	return nil
}

// answerFor is recipe's answer from builds, those of tests, each product test that leads to it. job is the run's.
func answerFor(
	recipe product_recipes.Recipe,
	found usage,
	tests []string,
	builds []*build,
	job string,
) (answer, error) {
	titled := func(format string, given ...any) []string {
		return []string{recipe.Package + " " + recipe.Function + ": " + fmt.Sprintf(format, given...)}
	}
	if len(tests) == 0 {
		lines := titled("no product test leads to it, so this run built nothing of it")
		return answer{lines: append(lines, unrunAdvice)}, nil
	}
	through := buildsThrough(recipe.Package+"."+recipe.Function, found, builds)
	if len(through) == 0 {
		lines := titled("not built: %d product tests lead to it, %s among them, and none asked for a build through it",
			len(tests), tests[0])
		return answer{lines: append(lines, unrunAdvice)}, nil
	}
	var missing, notes []string
	products, apart, before := map[string]bool{}, map[string]map[string]bool{}, map[string]bool{}
	for _, built := range through {
		products[built.Name] = true
		for _, file := range slices.Sorted(maps.Keys(built.undeclared)) {
			missing = append(missing, fmt.Sprintf("  %s, read at %s, by the product %q", file, built.undeclared[file],
				built.Name))
		}
		for file, why := range built.apart {
			if apart[why] == nil {
				apart[why] = map[string]bool{}
			}
			apart[why][file] = true
		}
		maps.Copy(before, built.before)
	}
	for _, why := range slices.Sorted(maps.Keys(apart)) {
		notes = append(notes, fmt.Sprintf("  beside it: %d files read for %s, not for a product", len(apart[why]), why))
	}
	if len(before) > 0 {
		files := slices.Sorted(maps.Keys(before))
		shown := strings.Join(files[:min(shownBefore, len(files))], ", ")
		notes = append(notes, fmt.Sprintf("  look at: %d files its test read before it asked for a build, which matter "+
			"if the build is made from them: %s", len(files), shown))
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		missing = slices.Compact(missing)
		lines := titled("not covered: %d reads of files it doesn't declare. Add each to its Files, or a folder "+
			"that holds it, and run this again:", len(missing))
		return answer{lines: slices.Concat(lines, missing, notes)}, nil
	}
	row, encodeError := json.MarshalIndent(product_recipes.CoveredRecipe{Recipe: recipe, Run: job}, "    ", "    ")
	if encodeError != nil {
		return answer{}, encodeError
	}
	lines := titled("covered: %d products built, and every file they were heard to read is declared. Its row in %s:",
		len(products), product_recipes.RecipesPath)
	return answer{covered: true, lines: slices.Concat(lines, []string{"    " + string(row)}, notes)}, nil
}

// unheard is what no run of this kit hears, said with every answer.
const unheard = "Not heard by this run: what clang, Node or go read as processes of their own, and a recipe's own " +
	"Go code, which is compiled in."
