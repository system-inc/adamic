// Command cover answers whether a product recipe declares every file it reads. It builds the recipe's own products,
// with each read of the test's process held to what the build that made it declares, and prints the recipe's row for
// recipes.json, or the files it leaves out and the line that reads each. It runs through cover.sh beside recipes.json,
// which lays what the products need, in a Loom job:
//
//	bash go/command/steward/product_recipes/cover.sh
//
// With no arguments it takes every recipe recipes.json has no row for under its digest, one that is new or edited. A
// recipe is named by its package's directory and its function: `cover.sh go/tests/oracle recordUnionSlotsProduct`.
// First it runs its controls (recipe_reads' Controls), and unless each comes out undeclared it answers for no recipe.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/product_recipes"
	"github.com/system-inc/adamic/go/command/steward/product_recipes/recipe_reads"
)

func main() {
	log.SetFlags(0)
	covered, coverError := cover(os.Args[1:], func(line string) {
		if _, printError := fmt.Println(line); printError != nil {
			log.Fatal("cover: ", printError)
		}
	})
	if coverError != nil {
		log.Print("cover: no answer: ", coverError)
		os.Exit(2)
	}
	if !covered {
		os.Exit(1)
	}
}

// cover answers for the recipes named names, or for each without its row, and says whether every one is covered.
func cover(names []string, say func(line string)) (covered bool, failed error) {
	root, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		return false, workingDirectoryError
	}
	wanted, wantedError := wantedRecipes(root, names, say)
	if wantedError != nil {
		return false, wantedError
	}
	if len(wanted) == 0 {
		say("every recipe has its row in " + product_recipes.RecipesPath)
		return true, nil
	}
	found, usageError := recipe_reads.UsageOf(root)
	if usageError != nil {
		return false, usageError
	}
	waits, waitsError := recipe_reads.ReadWaits(root)
	if waitsError != nil {
		return false, waitsError
	}
	// Left for the job's end, which clears it: a product can hold a folder with no write bit.
	folder, temporaryDirectoryError := os.MkdirTemp("", "cover-")
	if temporaryDirectoryError != nil {
		return false, temporaryDirectoryError
	}
	takeAway, plantError := plant(root)
	if plantError != nil {
		return false, plantError
	}
	defer func() { failed = errors.Join(failed, takeAway()) }()
	controlPatched := slices.Concat(recipe_reads.KitPatches, recipe_reads.ControlPatches)
	controlRun, controlRunError := newRun(root, filepath.Join(folder, "controls"), controlPatched)
	if controlRunError != nil {
		return false, controlRunError
	}
	if controlsError := runControls(controlRun, waits, say); controlsError != nil {
		return false, controlsError
	}
	testsOf := map[string][]string{}
	var tests []string
	for _, recipe := range wanted {
		name := recipe.Package + "." + recipe.Function
		testsOf[name] = found.ProductTests(name)
		tests = append(tests, testsOf[name]...)
	}
	slices.Sort(tests)
	runs, runError := newRun(root, filepath.Join(folder, "recipes"), recipe_reads.KitPatches)
	if runError != nil {
		return false, runError
	}
	ran, ranError := runs.tests(slices.Compact(tests), waits)
	if ranError != nil {
		return false, ranError
	}
	covered = true
	for _, recipe := range wanted {
		leading := testsOf[recipe.Package+"."+recipe.Function]
		answered, answerError := recipe_reads.AnswerFor(recipe, found, leading, ran,
			recipe_reads.JobName(os.Environ()))
		if answerError != nil {
			return false, answerError
		}
		covered = covered && answered.Covered
		say(strings.Join(answered.Lines, "\n"))
	}
	say(recipe_reads.Unheard)
	return covered, nil
}

// wantedRecipes are the tree's recipes that names names, a directory and a function at a time, or each whose digest has
// no row. A row with no recipe is said, for its row to go.
func wantedRecipes(
	root string,
	names []string,
	say func(line string),
) ([]product_recipes.Recipe, error) {
	recipes, recipesError := product_recipes.Recipes(root)
	if recipesError != nil {
		return nil, recipesError
	}
	if len(names)%2 != 0 {
		return nil, fmt.Errorf("want each recipe as its package's directory and its function, not %q", names)
	}
	var wanted []product_recipes.Recipe
	for pair := range slices.Chunk(names, 2) {
		at := slices.IndexFunc(recipes, func(recipe product_recipes.Recipe) bool {
			return recipe.Package == strings.Trim(strings.TrimPrefix(pair[0], "./"), "/") && recipe.Function == pair[1]
		})
		if at < 0 {
			return nil, fmt.Errorf("the tree has no recipe %s in %s", pair[1], pair[0])
		}
		wanted = append(wanted, recipes[at])
	}
	if len(names) > 0 {
		return wanted, nil
	}
	contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(product_recipes.RecipesPath)))
	if readError != nil {
		return nil, readError
	}
	var rows []product_recipes.CoveredRecipe
	if decodeError := json.Unmarshal(contents, &rows); decodeError != nil {
		return nil, decodeError
	}
	held := map[product_recipes.Recipe]bool{}
	for _, row := range rows {
		held[row.Recipe] = true
	}
	for _, recipe := range recipes {
		if !held[recipe] {
			wanted = append(wanted, recipe)
		}
		delete(held, recipe)
	}
	for _, row := range rows {
		if held[row.Recipe] {
			say(fmt.Sprintf("%s %s: its row's digest %.12s is no recipe's now, so that row goes", row.Package,
				row.Function, row.Digest))
		}
	}
	return wanted, nil
}

// newRun lays patches' overlay in folder, for tests over the tree at root.
func newRun(root string, folder string, patches []recipe_reads.Patch) (*run, error) {
	goroot, gorootError := recipe_reads.GoRoot()
	if gorootError != nil {
		return nil, gorootError
	}
	listing, listingError := exec.Command("git", "-C", root, "ls-files", "-z", "--recurse-submodules").Output()
	if listingError != nil {
		return nil, fmt.Errorf("git ls-files: %w", listingError)
	}
	tracked := map[string]bool{recipe_reads.ControlProgram: true}
	for _, file := range strings.Split(strings.TrimSuffix(string(listing), "\x00"), "\x00") {
		tracked[file] = true
	}
	laid := filepath.Join(folder, "overlay")
	overlay, overlayError := recipe_reads.LayOverlay(goroot, root, laid, patches)
	if overlayError != nil {
		return nil, overlayError
	}
	return &run{root: root, overlay: overlay, folder: folder, tracked: tracked, programs: map[string]program{}}, nil
}
