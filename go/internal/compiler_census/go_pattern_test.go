package compiler_census

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The reasons several functions of go/command/steward share.
const (
	judgedTree   = "a check of steward's, over the tree a change is judged in; its tests hand it a tree they make"
	patternWords = "words a person reads or a test compares, never handed to go"
	readSource   = "Go source a test of the walker or the floor parses and never runs"
)

// goPatterns is each function that writes a string holding a word that ends in a slash and three dots, go's pattern for
// a folder and every package below it, or each file whose package level does: how many such strings it holds, and why
// each may.
var goPatterns = map[string]struct {
	strings int
	reason  string
}{
	"go/command/adamic_gate/main.go:makePlan": {
		2,
		"the gate's plan command lists every package and test of the checkout a person runs it in; no test calls it",
	},
	"go/command/adamic_gate/main.go:shard": {
		1,
		"the gate's own shard command vets every package of the checkout a person runs it in; no test calls it",
	},
	"go/command/steward/darwin/darwin.go:": {
		1,
		judgedTree,
	},
	"go/command/steward/darwin/record_test.go:greenRecord": {
		1,
		patternWords,
	},
	"go/command/steward/gate/gate_fixture/tool_runs.go:EachRunner": {
		1,
		patternWords,
	},
	"go/command/steward/go_checks/build.go:": {
		1,
		patternWords,
	},
	"go/command/steward/go_checks/go_checks.go:": {
		1,
		judgedTree,
	},
	"go/command/steward/go_checks/go_checks_test.go:TestBuildFailsACompileErrorAtItsLine": {
		1,
		patternWords,
	},
	"go/command/steward/go_checks/vet.go:": {
		1,
		patternWords,
	},
	"go/command/steward/renames/renames_test.go:TestAFolderHitNamesAPathTheBaseHeld": {
		1,
		patternWords,
	},
	"go/command/steward/renames/renames_test.go:TestMovesAreDerivedFromExactBlobs": {
		1,
		patternWords,
	},
	"go/command/steward/unit_key/build_floor/floor_sites_test.go:TestAScriptNamedByAComputedPathIsFoundByItsTail": {
		2,
		patternWords,
	},
	"go/command/steward/unit_key/build_floor/floor_sites_test.go:TestAScriptThatRunsGoKeysWideAndOneThatDoesntIsRead": {
		2,
		patternWords,
	},
	"go/command/steward/unit_key/build_floor/floor_test.go:TestAGoPatternKeysWideAsAPattern": {
		3,
		readSource,
	},
	"go/command/steward/unit_key/build_floor/go_command_test.go:TestAGoInvocationIsWhatRunsGoInAScript": {
		1,
		patternWords,
	},
	"go/command/steward/unit_key/build_sites/walk_test.go:": {
		2,
		readSource,
	},
	"go/command/steward/unit_key/build_sites/walk_test.go:TestBuildSiteEverySinkReadsItsRoles": {
		1,
		readSource,
	},
	"go/command/steward/unit_key/listing.go:listing.closureOf": {
		2,
		patternWords,
	},
	"go/command/steward/unit_key/listing.go:readListing": {
		1,
		judgedTree,
	},
	"go/command/steward/unit_key/listing_test.go:": {
		1,
		patternWords,
	},
	"go/command/steward/unit_key/listing_test.go:TestReadListingRefusesWhatGoCannotAnswer": {
		1,
		patternWords,
	},
	"go/command/steward/whole_suite/box.go:": {
		1,
		judgedTree,
	},
	"go/command/steward/whole_suite/box.go:listModules": {
		1,
		patternWords,
	},
	"go/command/steward/whole_suite/box_test.go:TestBoxStepFailsACandidateGoListCantLoad": {
		1,
		patternWords,
	},
	"go/command/steward/whole_suite/verdicts_test.go:TestReusingSuiteScriptTakesTheReusedPackagesOutOfTheRun": {
		1,
		patternWords,
	},
	"go/command/steward/whole_suite/verdicts_test.go:TestTheStageScanRefusesARootPathAReadAndAReadingBuiltin": {
		2,
		patternWords,
	},
	"go/command/steward/whole_suite/whole_suite.go:": {
		1,
		judgedTree,
	},
	"go/command/steward/whole_suite/whole_suite.go:suiteScriptWith": {
		1,
		judgedTree,
	},
	"go/internal/compiler_census/dependencies.go:packageDirectories": {
		1,
		"the compiler map covers every package, and this package's key holds every path's name (// Reads paths: *)",
	},
	"go/internal/skip_census/census_test.go:TestSkipCensusClassesASubtestSkipByARuleRow": {
		3,
		"the skip census's own rows and a skip's words, compared as text and never handed to go",
	},
	"go/internal/skip_census/reasons.go:directoryUnder": {
		1,
		"the ending of a skip census row's pattern, compared as text and never handed to go",
	},
}

// Handed a pattern that ends in a slash and three dots, go reads every folder below, so a package added under one
// changes what a test does. A unit's key doesn't move for that: it holds the files beside each package it reaches, and
// a package below owns its own (unit_key's SetMatcher). Each go command a unit's tests run is taken to name its
// packages, so a package added below one changes nothing go was asked for, and this holds every package to it. It
// reads the strings themselves, wherever they're handed on, so a pattern that reaches go through a helper, a variable
// or a list is found where it's written. A new one gets a place on goPatterns with why it may, or names its packages.
// A listed function whose count no longer matches is red too, so the list says what is. A pattern written in pieces
// that end in no slash and dots, or in a script, isn't found here: the build floor reads a script a test runs, and
// keys the unit wide for one that runs go. Mutant: a helper that lists every package below a folder, in a file of its
// own.
func TestEveryPatternThatWalksFoldersIsListed(test *testing.T) {
	test.Parallel()
	// Reads: *.go
	root, absolutePathError := filepath.Abs(filepath.Join("..", "..", ".."))
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	found := map[string][]string{}
	read := 0
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		relative = filepath.ToSlash(relative)
		if entry.IsDir() {
			if relative == "libraries/cohere" || entry.Name() == "testdata" || entry.Name() == "node_modules" ||
				relative != "." && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		files := token.NewFileSet()
		parsed, parseFileError := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if parseFileError != nil {
			return parseFileError
		}
		read++
		for _, declaration := range parsed.Decls {
			site := relative + ":"
			if function, isFunction := declaration.(*ast.FuncDecl); isFunction {
				site += functionName(function)
			}
			ast.Inspect(declaration, func(node ast.Node) bool {
				if literal, isLiteral := node.(*ast.BasicLit); isLiteral && holdsFolderPattern(literal) {
					position := files.Position(literal.Pos())
					found[site] = append(found[site], relative+":"+strconv.Itoa(position.Line))
				}
				return true
			})
		}
		return nil
	})
	if walkError != nil {
		test.Fatal(walkError)
	}
	for site, positions := range found {
		if listed := goPatterns[site]; len(positions) != listed.strings {
			test.Errorf(
				"%s holds %d strings that end in go's pattern for every package below, at %s, and goPatterns "+
					"lists %d: name the packages, or list it with why a unit's key may leave out one added below",
				site,
				len(positions),
				strings.Join(positions, ", "),
				listed.strings,
			)
		}
	}
	for site, listed := range goPatterns {
		if len(found[site]) == 0 {
			test.Errorf("goPatterns lists %s, which holds no such string now: take it off", site)
		}
		if strings.TrimSpace(listed.reason) == "" {
			test.Errorf("goPatterns lists %s with no reason", site)
		}
	}
	test.Logf("%d Go files read, %d functions with a pattern", read, len(found))
}

// holdsFolderPattern says a string literal holds a word that ends in a slash and three dots: an argument that is one,
// or one in a command line a shell is handed, whatever quote or separator follows it.
func holdsFolderPattern(literal *ast.BasicLit) bool {
	if literal.Kind != token.STRING {
		return false
	}
	value, unquoteError := strconv.Unquote(literal.Value)
	if unquoteError != nil {
		return false
	}
	for _, word := range strings.Fields(value) {
		folder, isPattern := strings.CutSuffix(strings.TrimRight(word, "'\"`;,)"), "...")
		if isPattern && strings.HasSuffix(folder, "/") {
			return true
		}
	}
	return false
}
