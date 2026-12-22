// Command cover answers whether a product recipe declares every file it reads. It builds the recipe's own products,
// with each read of the test's process held to what the build that made it declares, and prints the recipe's row for
// recipes.json, or the files it leaves out and the line that reads each. It runs through cover.sh beside recipes.json,
// which lays what the products need, in a Loom job:
//
//	bash go/command/steward/product_recipes/cover.sh
//
// With no arguments it takes every recipe recipes.json has no row for under its digest, one that is new or edited. A
// recipe is named by its package's directory and its function: `cover.sh go/tests/oracle recordUnionSlotsProduct`.
// `cover.sh --every` takes the whole list, and a recipe nothing builds is settled there by a row that says why. First
// it runs its controls (recipe_reads' Controls), and unless each comes out undeclared it answers for no recipe.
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

// everyRecipe is the argument that takes the whole list, not only what is new or edited.
const everyRecipe = "--every"

func main() {
	log.SetFlags(0)
	lines, settled, coverError := cover(os.Args[1:])
	if coverError != nil {
		lines, settled = []string{"No answer: " + coverError.Error()}, false
	}
	lines = append(lines, recipe_reads.Verdict(settled, coverError != nil))
	if _, printError := fmt.Println(strings.Join(lines, "\n")); printError != nil {
		log.Fatal("cover: ", printError)
	}
	if !settled {
		os.Exit(1)
	}
}

// cover answers for the recipes named names, for the whole list, or for each without its row, and says whether nothing
// is left to do for any. Whatever can leave it with no answer comes before the first test runs.
func cover(names []string) (lines []string, settled bool, failed error) {
	root, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		return nil, false, workingDirectoryError
	}
	rows, rowsError := readRows(root)
	if rowsError != nil {
		return nil, false, rowsError
	}
	wanted, stale, wantedError := wantedRecipes(root, names, rows)
	if wantedError != nil {
		return nil, false, wantedError
	}
	if len(wanted) == 0 {
		done := "Nothing to cover: every recipe has its row in " + product_recipes.RecipesPath + "."
		return append([]string{done}, stale...), len(stale) == 0, nil
	}
	found, usageError := recipe_reads.UsageOf(root)
	if usageError != nil {
		return nil, false, usageError
	}
	waits, waitsError := recipe_reads.ReadWaits(root)
	if waitsError != nil {
		return nil, false, waitsError
	}
	testsOf := map[string][]string{}
	var tests []string
	for _, recipe := range wanted {
		name := recipe.Package + "." + recipe.Function
		testsOf[name] = found.ProductTests(name)
		tests = append(tests, testsOf[name]...)
	}
	slices.Sort(tests)
	// Left for the job's end, which clears it: a product can hold a folder with no write bit.
	folder, temporaryDirectoryError := os.MkdirTemp("", "cover-")
	if temporaryDirectoryError != nil {
		return nil, false, temporaryDirectoryError
	}
	controlPatched := slices.Concat(recipe_reads.KitPatches, recipe_reads.ControlPatches)
	controlFolder := filepath.Join(folder, "controls")
	controlRun, controlRunError := newRun(root, controlFolder, controlPatched, recipe_reads.ControlFiles, found)
	if controlRunError != nil {
		return nil, false, controlRunError
	}
	runs, runError := newRun(root, filepath.Join(folder, "recipes"), recipe_reads.KitPatches, nil, found)
	if runError != nil {
		return nil, false, runError
	}
	// Read before the controls' program is planted, which is no file of the tree.
	reruns, rerunsError := rerunsIn(root)
	if rerunsError != nil {
		return nil, false, fmt.Errorf("the packages a merge tests again: %w", rerunsError)
	}
	takeAway, plantError := plant(root)
	if plantError != nil {
		return nil, false, plantError
	}
	defer func() { failed = errors.Join(failed, takeAway()) }()
	if controlsError := runControls(controlRun, waits); controlsError != nil {
		return nil, false, controlsError
	}
	ran, ranError := runs.tests(slices.Compact(tests), waits)
	if ranError != nil {
		return nil, false, ranError
	}
	ran.Reruns = reruns
	var answers []recipe_reads.Answer
	for _, recipe := range wanted {
		leading := testsOf[recipe.Package+"."+recipe.Function]
		// Each row's place is found with the rows before it pasted, as they are when it's pasted in its turn.
		answered, answerError := recipe_reads.AnswerFor(recipe, rows, found, leading, ran,
			recipe_reads.JobName(os.Environ()))
		if answerError != nil {
			return nil, false, answerError
		}
		answers = append(answers, answered)
		rows = answered.Rows
	}
	lines, settled = recipe_reads.Report(answers)
	return slices.Concat(lines, stale), settled && len(stale) == 0, nil
}

// readRows are recipes.json's rows under root.
func readRows(root string) ([]product_recipes.CoveredRecipe, error) {
	contents, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(product_recipes.RecipesPath)))
	if readError != nil {
		return nil, readError
	}
	var rows []product_recipes.CoveredRecipe
	return rows, json.Unmarshal(contents, &rows)
}

// wantedRecipes are the tree's recipes that names names, a directory and a function at a time, every one, or, for no
// names, each whose digest has no row, with a line for each row whose recipe is gone.
func wantedRecipes(
	root string,
	names []string,
	rows []product_recipes.CoveredRecipe,
) ([]product_recipes.Recipe, []string, error) {
	recipes, recipesError := product_recipes.Recipes(root)
	if recipesError != nil {
		return nil, nil, recipesError
	}
	if slices.Equal(names, []string{everyRecipe}) {
		return recipes, nil, nil
	}
	if len(names)%2 != 0 {
		return nil, nil, fmt.Errorf("want %s, or each recipe as its package's directory and its function, not %q",
			everyRecipe, names)
	}
	var wanted []product_recipes.Recipe
	for pair := range slices.Chunk(names, 2) {
		at := slices.IndexFunc(recipes, func(recipe product_recipes.Recipe) bool {
			return recipe.Package == strings.Trim(strings.TrimPrefix(pair[0], "./"), "/") && recipe.Function == pair[1]
		})
		if at < 0 {
			return nil, nil, fmt.Errorf("the tree has no recipe %s in %s", pair[1], pair[0])
		}
		wanted = append(wanted, recipes[at])
	}
	if len(names) > 0 {
		return wanted, nil, nil
	}
	held := map[product_recipes.Recipe]bool{}
	for _, row := range rows {
		held[row.Recipe] = true
	}
	there := map[string]bool{}
	for _, recipe := range recipes {
		there[recipe.Package+" "+recipe.Function] = true
		if !held[recipe] {
			wanted = append(wanted, recipe)
		}
	}
	var stale []string
	for _, row := range rows {
		if called := row.Package + " " + row.Function; !there[called] {
			stale = append(stale, "Take out the row of "+called+": the tree has no such recipe now.")
		}
	}
	return wanted, stale, nil
}

// newRun lays patches' overlay in folder, with the files added, for tests over the tree at root.
func newRun(
	root string,
	folder string,
	patches []recipe_reads.Patch,
	added map[string]string,
	found recipe_reads.Usage,
) (*run, error) {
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
	overlay, overlayError := recipe_reads.LayOverlay(goroot, root, laid, patches, added)
	if overlayError != nil {
		return nil, overlayError
	}
	return &run{
		root:     root,
		overlay:  overlay,
		folder:   folder,
		tracked:  tracked,
		found:    found,
		programs: map[string]program{},
	}, nil
}
