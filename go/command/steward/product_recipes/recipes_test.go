package product_recipes

import (
	_ "embed"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

//go:embed recipes.json
var recipesFile []byte

// recipes.json holds exactly the tree's recipes, each under the digest a run covered it at, so a recipe can't be added
// or edited with nobody holding its reads to what it declares.
func TestEveryProductRecipeNamesTheRunThatCoveredIt(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	// Reads paths: go/*
	recipes, recipesError := Recipes(filepath.Join("..", "..", "..", ".."))
	if recipesError != nil {
		test.Fatal(recipesError)
	}
	var covered []CoveredRecipe
	if decodeError := json.Unmarshal(recipesFile, &covered); decodeError != nil {
		test.Fatal(decodeError)
	}
	var held []Recipe
	for _, row := range covered {
		held = append(held, row.Recipe)
		if refusal := row.Refusal(); refusal != "" {
			test.Errorf("%s %s: %s", row.Package, row.Function, refusal)
		}
	}
	if slices.Equal(recipes, held) {
		test.Logf("%d recipes, each named with its run", len(recipes))
		return
	}
	test.Error(uncoveredMessage(recipes, held))
}

// uncoveredMessage says what to do of a list that isn't the tree's recipes, to someone who edited one and knows nothing
// of the list: each recipe that moved it, that it may be no mistake, and the command that settles it.
func uncoveredMessage(recipes []Recipe, held []Recipe) string {
	digests := func(from []Recipe) map[string]string {
		named := map[string]string{}
		for _, recipe := range from {
			named[recipe.Package+" "+recipe.Function] = recipe.Digest
		}
		return named
	}
	there, listed := digests(recipes), digests(held)
	var moved []string
	for _, recipe := range recipes {
		called := recipe.Package + " " + recipe.Function
		switch listed[called] {
		case recipe.Digest:
		case "":
			moved = append(moved, "new: "+called)
		default:
			moved = append(moved, "edited: "+called)
		}
	}
	for _, recipe := range held {
		if called := recipe.Package + " " + recipe.Function; there[called] == "" {
			moved = append(moved, "gone, so its row comes out: "+called)
		}
	}
	if len(moved) == 0 {
		moved = []string{"no recipe moved: the rows are out of order, which is by package and then by function"}
	}
	return "a product recipe changed, and " + RecipesPath + " doesn't have it as it is now:\n  " +
		strings.Join(moved, "\n  ") +
		"\nYou may have done nothing wrong: any edit to a recipe turns this red, a harmless one too, until a run has " +
		"checked that it declares every file it reads. Push, and run this. It takes minutes, and prints what to " +
		"paste, or the files to declare:\n\n" + CoverCommand + "\n\nWhere no run can build a recipe's product, since " +
		"it builds none or only a lane no gate runs does, its row says so in `unrun` in place of `run`."
}

// The red message names each recipe that moved and how, and says first that an edit may be harmless. Mutant: a harmless
// edit left unsaid.
func TestTheRedMessageSaysWhatMovedAndThatItMayBeHarmless(test *testing.T) {
	test.Parallel()
	said := uncoveredMessage(
		[]Recipe{{"a", "kept", "1"}, {"a", "moved", "2"}, {"b", "added", "3"}},
		[]Recipe{{"a", "kept", "1"}, {"a", "moved", "1"}, {"c", "left", "4"}},
	)
	for _, want := range []string{"edited: a moved\n", "new: b added\n", "gone, so its row comes out: c left\n",
		"any edit to a recipe turns this red, a harmless one too", CoverCommand} {
		if !strings.Contains(said, want) {
			test.Errorf("the message doesn't say %q:\n%s", want, said)
		}
	}
	if strings.Contains(said, "a kept") {
		test.Errorf("the message names a recipe that didn't move:\n%s", said)
	}
}

// A row stands on a job's id or a reason, and never on a word left to be filled in, so a pasted row nobody finished
// stays red. Mutants: a run that isn't a job's id passed over; a note that still wants its reason passed over;
// a note for a folder at the tree's top passed over.
func TestARowNamesAJobOrSaysWhyNot(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		row    CoveredRecipe
		stands bool
	}{
		{CoveredRecipe{Run: "J-1234567"}, true},
		{CoveredRecipe{Run: "J-1234567", Note: "Built over a planted program."}, true},
		{CoveredRecipe{Run: "J-1234567", Note: ReadBefore + "go/a: a flag holds it."}, true},
		{CoveredRecipe{Run: "J-1234567", Note: ReadBefore + "go/a: " + ReasonWanted}, false},
		{CoveredRecipe{Run: "J-1234567", Note: ReadBefore + "go.mod, go/a: a flag holds them."}, true},
		{CoveredRecipe{Run: "J-1234567", Note: ReadBefore + "go.mod, go: a flag holds them."}, false},
		{CoveredRecipe{Run: "J-1234567", Note: ReadBefore + "go/: a flag holds them."}, false},
		{CoveredRecipe{Unrun: "It builds nothing."}, true},
		{CoveredRecipe{Run: "<the id Loom printed for this job, J- and seven more>"}, false},
		{CoveredRecipe{Run: "J-1234567", Unrun: "It builds nothing."}, false},
		{CoveredRecipe{Run: "the job", Unrun: "It builds nothing."}, false},
		{CoveredRecipe{Unrun: " "}, false},
		{CoveredRecipe{}, false},
	} {
		if refusal := row.row.Refusal(); (refusal == "") != row.stands {
			test.Errorf("%+v: refused with %q, want it to stand %t", row.row, refusal, row.stands)
		}
	}
}

// The red message's command passes by its last line alone: only one that opens with SettledVerdict, so an empty script,
// a stage that fails and a command that says nothing are each red whatever they exit with. The script never says that
// verdict itself, hands on what the command said, and says no answer whenever it ends without one, from its first stage
// on. Mutants: the command names a script that isn't there; the command passes by how the script ends; a stage that
// fails says no verdict; a command that says nothing ends as it exited.
func TestTheRedMessagesCommandPassesByItsVerdictAlone(test *testing.T) {
	test.Parallel()
	decides := "&& bash " + coverScript + " | tee \"$TMPDIR/said\"; tail -n 1 \"$TMPDIR/said\" | grep -q \"^" +
		SettledVerdict + "\"' --kind proof "
	if !strings.Contains(CoverCommand, decides) {
		test.Errorf("the command is %q, want it to pass by the script's last line: %q", CoverCommand, decides)
	}
	// Reads: go/command/steward/product_recipes/cover.sh
	contents, readError := os.ReadFile(strings.TrimPrefix(coverScript, "go/command/steward/product_recipes/"))
	if readError != nil {
		test.Fatal(readError)
	}
	script := string(contents)
	trapped, sourced := strings.Index(script, "\ntrap finish EXIT\n"), strings.Index(script, "\nsource ")
	if trapped < 0 || sourced < trapped {
		test.Errorf("the script lays its last word at %d and its first stage at %d, want the last word first", trapped,
			sourced)
	}
	const ending = `
"$answers" "$@" | tee "$said"
ended=${PIPESTATUS[0]}
verdict="$(tail -n 1 "$said")"
case "$verdict" in
	"` + SettledVerdict + `"*) exit "$ended" ;;
	"Verdict: "*) [ "$ended" != 0 ] || ended=2; exit "$ended" ;;
esac
verdict=
exit 2
`
	if !strings.HasSuffix(script, ending) || strings.Count(script, SettledVerdict) != 1 {
		test.Errorf("the script says %q %d times and ends\n%s\nwant it to hand on the command's own and end\n%s",
			SettledVerdict, strings.Count(script, SettledVerdict), script[max(0, len(script)-len(ending)):], ending)
	}
}

// recipeFixture is a package of one recipe, with a list it declares files by, one that list names, and a function that
// has no part in it.
const recipeFixture = `package fixture

import "github.com/system-inc/adamic/go/compiler/build_cache"

var shared = []string{"shared.a"}

func files(name string) []string { return append(shared, name) }

func product(name string) string {
	// It asks for one product.
	return build_cache.Product(nil, build_cache.Inputs{Name: name, Files: files(name)}, nil)
}

func beside() int { return 1 }
`

// A recipe's digest moves with its own words and with each list it declares files by, however far, and with nothing
// else of its file; a second recipe is another row. Mutants: a list's own names not followed, and the shared list's
// edit keeps the digest; comments kept in the words, and the comment's edit moves it; Product taken out of recipeNames
// with Inputs, and the package has no recipe.
func TestARecipesDigestMovesWithWhatItDeclaresAlone(test *testing.T) {
	test.Parallel()
	read := func(source string) map[string]string {
		test.Helper()
		digests, recipesError := packageRecipes(map[string][]byte{"fixture.go": []byte(source)})
		if recipesError != nil {
			test.Fatal(recipesError)
		}
		return digests
	}
	before := read(recipeFixture)
	if len(before) != 1 || before["product"] == "" {
		test.Fatalf("the fixture's recipes are %v, want product alone", before)
	}
	for _, edit := range []struct {
		name, old, new string
		moves          bool
	}{
		{"the recipe", `Name: name`, `Name: name + "2"`, true},
		{"its list", `append(shared, name)`, `append(shared, name, "more.a")`, true},
		{"the list its list names", `"shared.a"`, `"shared.a", "other.a"`, true},
		{"a comment", `It asks for one product.`, `It asks for a product.`, false},
		{"the layout", `Inputs{Name: name, `, "Inputs{\n\t\tName: name, ", false},
		{"a function beside it", `return 1`, `return 2`, false},
	} {
		after := read(strings.Replace(recipeFixture, edit.old, edit.new, 1))
		if moved := after["product"] != before["product"]; len(after) != 1 || moved != edit.moves {
			test.Errorf("an edit to %s: recipes %v, moved %t, want %t", edit.name, after, moved, edit.moves)
		}
	}
	const second = "\nfunc second() (string, error) { return build_cache.Get(given, nil) }\n"
	if after := read(recipeFixture + second); after["second"] == "" || after["product"] != before["product"] {
		test.Errorf("with a second recipe the recipes are %v, want it beside %v", after, before)
	}
}

// Every function build_cache exports that takes a product's inputs either makes its caller a recipe or is one of those
// that build nothing, so a new way to ask for a product can't pass unseen. Mutant: LeanGet taken out of recipeNames.
func TestEveryWayToAskForAProductMakesARecipe(test *testing.T) {
	test.Parallel()
	// They key a product or read git for one already asked for.
	buildNothing := []string{"Key", "NameKey", "PinnedFiles", "PinnedGit"}
	directory := filepath.Join("..", "..", "..", "..", filepath.FromSlash(buildCacheDirectory))
	paths, globError := filepath.Glob(filepath.Join(directory, "*.go"))
	if globError != nil {
		test.Fatal(globError)
	}
	taking := 0
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, parseError := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if parseError != nil {
			test.Fatal(parseError)
		}
		for _, each := range file.Decls {
			function, isFunction := each.(*ast.FuncDecl)
			if !isFunction || function.Recv != nil || !function.Name.IsExported() {
				continue
			}
			for _, parameter := range function.Type.Params.List {
				given, isNamed := parameter.Type.(*ast.Ident)
				if !isNamed || given.Name != "Inputs" && given.Name != "Handed" {
					continue
				}
				taking++
				name := function.Name.Name
				if slices.Contains(recipeNames, name) == slices.Contains(buildNothing, name) {
					test.Errorf("%s takes %s: name it in recipeNames, or here if it builds nothing", name, given.Name)
				}
			}
		}
	}
	if taking == 0 {
		test.Error("build_cache exports no function that takes a product's inputs, so this reads the wrong folder")
	}
}
