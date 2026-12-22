// Package product_recipes lists the tree's product recipes: every function that asks build_cache for a product or
// handles what one declares, each by a digest of what it says. A landing finds a product by what its recipe declares,
// so a recipe that reads a file it doesn't declare leaves a stale product standing. recipes.json names, by digest, the
// run that held each recipe's reads to its declaration, and a recipe that is new or edited is red until a run covers
// it. Such a run hears the files the test's own process reads, not those a compiler or Node it starts reads.
//
// A digest holds a recipe's own words and its lists, and not the other functions it calls. So a helper edited to read a
// file it didn't moves no digest and asks for no run: whoever edits one checks by hand that each recipe calling it
// declares the file.
//
// A key says nothing of another product the build reads. So a recipe that builds from one declares at least what that
// one declares, or holds what it takes from it in a flag.
package product_recipes

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// RecipesPath is the list of the tree's recipes, each with the run that covered it, from the root.
const RecipesPath = "go/command/steward/product_recipes/recipes.json"

const coverScript = "go/command/steward/product_recipes/cover.sh"

// CoverCommand is how anyone who adds or edits a recipe has it covered, whole, from a checkout that has ahra: a Loom
// job at the pushed commit, over the recipes with no row under their digest and no others' products.
const CoverCommand = "ahra loom job 'source /opt/adamic-block/environment.sh && source go/setup/sandboxed-job.sh && " +
	"sandboxed_repositories && bash " + coverScript + "' --kind proof --task <task> --title 'Its recipe declares " +
	"what it reads' --at adamic@<the pushed commit, 40 digits>"

const (
	buildCacheDirectory = "go/compiler/build_cache"
	buildCacheImport    = "github.com/system-inc/adamic/" + buildCacheDirectory
)

// recipeNames are build_cache's names that make a function a recipe: the functions that ask for a product of inputs
// their caller declares, and the two types those inputs are. Its Go builds (GoBuild, GoTest and the like) aren't here:
// their callers declare nothing by hand, since go list says what they read.
var recipeNames = []string{
	"BuiltAhead", "BuiltElsewhere", "Get", "LeanGet", "LeanProduct", "LeanProductOf", "Product", "Handed", "Inputs",
}

// A Recipe is one function's part in a product, by its package's directory from the root and its name, "Type.Method"
// for a method. Digest is of its words and those of its package's lists it names (packageRecipes), so neither a comment
// nor its layout moves it, and nor does an edit elsewhere in its file.
type Recipe struct {
	Package  string `json:"package"`
	Function string `json:"function"`
	Digest   string `json:"digest"`
}

// A CoveredRecipe is a row of recipes.json: a recipe, and Run, the job that built its products and held every read to
// what they declare, or Unrun, why none did. Note is anything a reader of Run should know.
type CoveredRecipe struct {
	Recipe
	Run   string `json:"run,omitempty"`
	Unrun string `json:"unrun,omitempty"`
	Note  string `json:"note,omitempty"`
}

var jobPattern = regexp.MustCompile(`^J-[0-9a-z]{7}$`)

// Refusal is why row can't stand, "" when it can: it names a job that covered it or says why none did, and not both.
func (row CoveredRecipe) Refusal() string {
	named, reasoned := jobPattern.MatchString(row.Run), strings.TrimSpace(row.Unrun) != ""
	switch {
	case row.Run != "" && !named:
		return fmt.Sprintf("its run is %q, want the id Loom printed when the job was asked for, J- and seven more",
			row.Run)
	case named == reasoned:
		return "want the job that covered it in run, or in unrun why none did, and not both"
	}
	return ""
}

// Recipes are the recipes of the tree at root, in order by package and function. build_cache's own are its machinery
// and its tests', and testdata's are fixtures: neither is here.
func Recipes(root string) ([]Recipe, error) {
	directories := map[string]map[string][]byte{}
	walkError := filepath.WalkDir(filepath.Join(root, "go"), func(
		path string,
		entry fs.DirEntry,
		pathError error,
	) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() {
			if entry.Name() == "testdata" || path == filepath.Join(root, filepath.FromSlash(buildCacheDirectory)) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		source, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		directory := filepath.Dir(path)
		if directories[directory] == nil {
			directories[directory] = map[string][]byte{}
		}
		directories[directory][entry.Name()] = source
		return nil
	})
	if walkError != nil {
		return nil, walkError
	}
	var recipes []Recipe
	for _, directory := range slices.Sorted(maps.Keys(directories)) {
		relative, relativePathError := filepath.Rel(root, directory)
		if relativePathError != nil {
			return nil, relativePathError
		}
		digests, recipesError := packageRecipes(directories[directory])
		if recipesError != nil {
			return nil, fmt.Errorf("%s: %w", relative, recipesError)
		}
		for _, function := range slices.Sorted(maps.Keys(digests)) {
			recipes = append(recipes, Recipe{filepath.ToSlash(relative), function, digests[function]})
		}
	}
	return recipes, nil
}

// A declaration is one name a package declares: its words, the names it uses, whether it uses one of recipeNames, and
// whether it is a list a recipe can declare files by, a variable, a constant or a function that returns strings.
type declaration struct {
	words  string
	uses   map[string]bool
	recipe bool
	list   bool
}

// packageRecipes are the digests of the recipes in one directory's files, by function. A recipe's digest holds its own
// words and those of every list of its package it names, and of the lists those name, since a product's files are often
// a list kept beside the recipe. A list that is a recipe itself has a digest of its own. A list from another package
// isn't held.
func packageRecipes(files map[string][]byte) (map[string]string, error) {
	asks := false
	for _, source := range files {
		asks = asks || bytes.Contains(source, []byte(`"`+buildCacheImport+`"`))
	}
	if !asks {
		return nil, nil
	}
	// A directory holds a package and its external test package, each with names of its own.
	packages := map[string][]sourceFile{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		file, parseError := parser.ParseFile(token.NewFileSet(), name, files[name], parser.SkipObjectResolution)
		if parseError != nil {
			return nil, parseError
		}
		packages[file.Name.Name] = append(packages[file.Name.Name], sourceFile{file, files[name]})
	}
	digests := map[string]string{}
	for _, sources := range packages {
		declared := declarations(sources)
		for name, held := range declared {
			if !held.recipe {
				continue
			}
			if digests[name] != "" {
				return nil, fmt.Errorf("%s is a recipe of the package and one of its external tests: rename one", name)
			}
			digests[name] = digest(declared, name)
		}
	}
	return digests, nil
}

// A sourceFile is one Go file, parsed, and its bytes.
type sourceFile struct {
	parsed *ast.File
	source []byte
}

// declarations are the functions, variables and constants one package's files declare, by name. A name declared again,
// in a file under another build constraint, adds to the first.
func declarations(files []sourceFile) map[string]*declaration {
	declared := map[string]*declaration{}
	for _, file := range files {
		buildCache := buildCacheName(file.parsed)
		add := func(name string, node ast.Node, list bool) {
			held := declared[name]
			if held == nil {
				held = &declaration{uses: map[string]bool{}}
				declared[name] = held
			}
			held.list = held.list || list
			start := int(node.Pos() - file.parsed.FileStart)
			held.words += words(file.source[start : start+int(node.End()-node.Pos())])
			ast.Inspect(node, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.SelectorExpr:
					from, named := node.X.(*ast.Ident)
					if named && from.Name == buildCache && slices.Contains(recipeNames, node.Sel.Name) {
						held.recipe = true
					}
				case *ast.Ident:
					held.uses[node.Name] = true
				}
				return true
			})
		}
		for _, each := range file.parsed.Decls {
			switch each := each.(type) {
			case *ast.FuncDecl:
				add(functionName(each), each, returnsStrings(each))
			case *ast.GenDecl:
				for _, spec := range each.Specs {
					if values, isValues := spec.(*ast.ValueSpec); isValues {
						for _, name := range values.Names {
							add(name.Name, values, true)
						}
					}
				}
			}
		}
	}
	return declared
}

// buildCacheName is the name file's code calls build_cache by, or "" when it doesn't import it.
func buildCacheName(file *ast.File) string {
	for _, imported := range file.Imports {
		if path, unquoteError := strconv.Unquote(imported.Path.Value); unquoteError != nil || path != buildCacheImport {
			continue
		}
		if imported.Name != nil {
			return imported.Name.Name
		}
		return "build_cache"
	}
	return ""
}

// functionName is a function's name, "Type.Method" for a method.
func functionName(function *ast.FuncDecl) string {
	if function.Recv != nil {
		receiver := function.Recv.List[0].Type
		if pointer, isPointer := receiver.(*ast.StarExpr); isPointer {
			receiver = pointer.X
		}
		if named, isNamed := receiver.(*ast.Ident); isNamed {
			return named.Name + "." + function.Name.Name
		}
	}
	return function.Name.Name
}

// returnsStrings is whether one of a function's results is a []string.
func returnsStrings(function *ast.FuncDecl) bool {
	if function.Type.Results == nil {
		return false
	}
	return slices.ContainsFunc(function.Type.Results.List, func(result *ast.Field) bool {
		list, isList := result.Type.(*ast.ArrayType)
		if !isList {
			return false
		}
		element, isNamed := list.Elt.(*ast.Ident)
		return isNamed && element.Name == "string"
	})
}

// words are a declaration's source as its words, one a line, leaving out its comments and its layout.
func words(source []byte) string {
	var written strings.Builder
	var reader scanner.Scanner
	fileSet := token.NewFileSet()
	reader.Init(fileSet.AddFile("", fileSet.Base(), len(source)), source, nil, 0)
	for {
		_, kind, literal := reader.Scan()
		if kind == token.EOF {
			return written.String()
		}
		if kind == token.SEMICOLON {
			// A line's end and a written semicolon are one word.
			literal = ""
		}
		fmt.Fprintf(&written, "%s %q\n", kind, literal)
	}
}

// digest is the sha256 of name's words and those of each list it leads to, in order by name.
func digest(declared map[string]*declaration, name string) string {
	held := map[string]bool{name: true}
	for waiting := []string{name}; len(waiting) > 0; waiting = waiting[1:] {
		for used := range declared[waiting[0]].uses {
			list := declared[used]
			if list != nil && list.list && !list.recipe && !held[used] {
				held[used] = true
				waiting = append(waiting, used)
			}
		}
	}
	sum := sha256.New()
	for _, each := range slices.Sorted(maps.Keys(held)) {
		fmt.Fprintf(sum, "%s\n%s\n", each, declared[each].words)
	}
	return hex.EncodeToString(sum.Sum(nil))
}
