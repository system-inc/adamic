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

// An Answer is what a run says of one recipe: covered, or why it isn't, and what to do then.
type Answer struct {
	Covered bool
	Lines   []string
}

// unrunAdvice says when a row names no run.
const unrunAdvice = "If it builds nothing, or only a lane no gate runs builds it, its row says so in `unrun`, a " +
	"sentence that names what does build it, in place of `run`."

// shownMissing is how many of a recipe's undeclared files an answer names, and shownBefore how many of those read
// before a build. Each says how many there are.
const (
	shownMissing = 20
	shownBefore  = 5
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

// Ran is what a run's product tests came to: what they built, why each that failed did, and those this machine's build
// of their package doesn't hold, which another platform's does.
type Ran struct {
	Builds []*Build
	Failed map[string]error
	Absent map[string]bool
}

// AnswerFor is recipe's answer from ran, by tests, each product test that leads to it. job is the run's. A recipe has
// no answer when one of its tests failed, since what that test would have built wasn't heard.
func AnswerFor(
	recipe product_recipes.Recipe,
	found Usage,
	tests []string,
	ran Ran,
	job string,
) (Answer, error) {
	titled := func(format string, given ...any) []string {
		return []string{recipe.Package + " " + recipe.Function + ": " + fmt.Sprintf(format, given...)}
	}
	if len(tests) == 0 {
		lines := titled("no product test leads to it, so this run built nothing of it")
		return Answer{Lines: append(lines, unrunAdvice)}, nil
	}
	var notes []string
	for _, test := range tests {
		if failure := ran.Failed[test]; failure != nil {
			return Answer{Lines: append(titled("no answer, since a product test that leads to it failed:"),
				failure.Error())}, nil
		}
		if ran.Absent[test] {
			notes = append(notes, "  not run: "+test+", which this platform doesn't build")
		}
	}
	name := recipe.Package + "." + recipe.Function
	through, by := buildsThrough(name, found, ran.Builds)
	if len(through) == 0 {
		lines := titled("not built: %d product tests lead to it, %s among them, and none asked for a build through it",
			len(tests), tests[0])
		return Answer{Lines: slices.Concat(lines, notes, []string{unrunAdvice})}, nil
	}
	if !slices.Contains(by, name) {
		notes = append(notes, "  by way of "+strings.Join(by, ", ")+", since no build was asked for while it ran. If "+
			"it only finds what another test builds, its row says so in `unrun`")
	}
	missing := map[string][]string{}
	products := map[string]bool{}
	apart := map[string]map[string]bool{}
	before := map[string]string{}
	for _, built := range through {
		products[built.Name] = true
		for file, at := range built.undeclared {
			read := fmt.Sprintf("  %s, read at %s", file, at)
			missing[read] = append(missing[read], built.Name)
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
		shown := ""
		for _, file := range files[:min(shownBefore, len(files))] {
			shown += fmt.Sprintf("\n    %s, read at %s", file, before[file])
		}
		notes = append(notes, fmt.Sprintf("  look at: %d files its test read before it asked for a build, which "+
			"matter if the build is made from them:%s", len(files), shown))
	}
	if len(missing) > 0 {
		lines := titled("not covered: it reads %d files it doesn't declare. Add each file to its Files, or a folder "+
			"that holds it, and run this again:", len(missing))
		reads := slices.Sorted(maps.Keys(missing))
		for _, read := range reads[:min(shownMissing, len(reads))] {
			lines = append(lines, fmt.Sprintf("%s, by %d products, %q among them", read, len(missing[read]),
				slices.Min(missing[read])))
		}
		if left := len(reads) - shownMissing; left > 0 {
			lines = append(lines, fmt.Sprintf("  and %d more, not listed", left))
		}
		return Answer{Lines: slices.Concat(lines, notes)}, nil
	}
	row, encodeError := json.MarshalIndent(product_recipes.CoveredRecipe{Recipe: recipe, Run: job}, "    ", "    ")
	if encodeError != nil {
		return Answer{}, encodeError
	}
	lines := titled("covered: %d products built, and every file they were heard to read is declared. Its row in %s:",
		len(products), product_recipes.RecipesPath)
	return Answer{Covered: true, Lines: slices.Concat(lines, []string{"    " + string(row)}, notes)}, nil
}

// Unheard is what no run of this kit hears, said with every answer.
const Unheard = "Not heard by this run: what clang, Node or go read as processes of their own, and a recipe's own " +
	"Go code, which is compiled in."

var jobPattern = regexp.MustCompile(`\b[Jj]-([0-9a-z]{7})\b`)

// JobName is the Loom job environment is a process of, by the one job its values name, such as the user Loom makes for
// it, or words to put it in place of.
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
	return "<this run's job>"
}
