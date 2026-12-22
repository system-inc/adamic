package product_recipes

import (
	_ "embed"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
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
	for _, recipe := range held {
		if !slices.Contains(recipes, recipe) {
			test.Errorf("recipes.json only: %s %s %s", recipe.Package, recipe.Function, recipe.Digest)
		}
	}
	for _, recipe := range recipes {
		if !slices.Contains(held, recipe) {
			test.Errorf("the tree only: %s %s %s", recipe.Package, recipe.Function, recipe.Digest)
		}
	}
	test.Errorf(
		"recipes.json isn't the tree's recipes, in order by package and function. A recipe that is new or edited is "+
			"built with each read held to what it declares. This runs it, in minutes, and prints its row to paste "+
			"here, or the files it reads and doesn't declare:\n%s\nA row says `unrun` and why in place of `run` only "+
			"where no run can build the recipe's product: it builds none, or only a lane no gate runs does",
		CoverCommand,
	)
}

// A row stands on a job's id or a reason, and never on a word left to be filled in, so a pasted row nobody finished
// stays red. Mutant: a run that isn't a job's id passed over.
func TestARowNamesAJobOrSaysWhyNot(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		row    CoveredRecipe
		stands bool
	}{
		{CoveredRecipe{Run: "J-1234567"}, true},
		{CoveredRecipe{Run: "J-1234567", Note: "Built over a planted program."}, true},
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

// The red message's command, run whole over a tree of stand-ins, passes only when the real script's last line is a
// verdict that says settled: a command that says nothing, one that fails, a stage before it that does, and an empty
// script are each red, and every one the script itself ends says no answer last. Mutants: the command names a script
// that isn't there; the script passes whatever the command said; a stage that fails says no verdict; the command passes
// by how the script ends.
func TestTheRedMessagesCommandPassesByItsVerdictAlone(test *testing.T) {
	test.Parallel()
	// Reads: go/command/steward/product_recipes/cover.sh
	script, readError := os.ReadFile("cover.sh")
	if readError != nil {
		test.Fatal(readError)
	}
	inner, _, _ := strings.Cut(strings.TrimPrefix(CoverCommand, "ahra loom job '"), "' --kind")
	const settled, noAnswer = "Verdict: settled, as said.", "Verdict: no answer. "
	for _, row := range []struct {
		name   string
		script string
		stage  string
		said   string
		exit   string
		passes bool
		last   string
	}{
		{"settled", string(script), "true", "Covered: it\n" + settled, "0", true, settled},
		{"not settled", string(script), "true", "Verdict: not settled.", "1", false, "Verdict: not settled."},
		{"not settled, and exits 0", string(script), "true", "Verdict: not settled.", "0", false,
			"Verdict: not settled."},
		{"says nothing, and exits 0", string(script), "true", "", "0", false, noAnswer},
		{"says no verdict", string(script), "true", "Covered: it", "0", false, noAnswer},
		{"crashes", string(script), "true", "panic", "2", false, noAnswer},
		{"a stage fails", string(script), "false", settled, "0", false, noAnswer},
		{"doesn't build", string(script), "true", settled, "unbuilt", false, noAnswer},
		{"an empty script", "", "true", settled, "0", false, ""},
	} {
		// Not parallel with each other: one's fork can hold another's stand-in open for writing as it is run.
		test.Run(row.name, func(test *testing.T) {
			root := test.TempDir()
			// The job's own copy of what was said is laid in TMPDIR, so the stand-ins are kept apart from it.
			for path, text := range map[string]string{
				coverScript: row.script,
				"go/setup/sandboxed-job.sh": "sandboxed_repositories() { true; }\n" +
					"sandboxed_typescript_source() { true; }\nsandboxed_npm() { true; }\n" +
					"sandboxed_gate_inputs() { " + row.stage + "; }\n",
				"environment.sh": "",
				"said":           row.said + "\n",
				// go build -o <where> <the command> lays the stand-in command where it's told.
				"tools/go": "#!/bin/sh\n[ " + row.exit + " != unbuilt ] && cp \"$STAND_INS/command\" \"$3\"\n",
				"command":  "#!/bin/sh\ncat \"$STAND_INS/said\"\nexit " + row.exit + "\n",
			} {
				at := filepath.Join(root, filepath.FromSlash(path))
				if makeError := os.MkdirAll(filepath.Dir(at), 0o755); makeError != nil {
					test.Fatal(makeError)
				}
				if writeError := os.WriteFile(at, []byte(text), 0o755); writeError != nil {
					test.Fatal(writeError)
				}
			}
			command := exec.Command("bash", "-c", strings.Replace(inner, "/opt/adamic-block/", "./", 1))
			command.Dir = root
			command.Env = []string{
				"PATH=" + filepath.Join(root, "tools") + ":/usr/bin:/bin",
				"TMPDIR=" + test.TempDir(),
				"STAND_INS=" + root,
			}
			output, runError := command.CombinedOutput()
			lines := strings.Split(strings.TrimSpace(string(output)), "\n")
			if passed := runError == nil; passed != row.passes || !strings.HasPrefix(lines[len(lines)-1], row.last) {
				test.Errorf("it passes %t (%v), saying last %q, want %t and %q\n%s", passed, runError,
					lines[len(lines)-1], row.passes, row.last, output)
			}
		})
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
