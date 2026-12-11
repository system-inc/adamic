// Package repo_walk is adamic_lint's rule against walking files outside the package without declaring them.
//
// Loom keys each test unit by its package's Go closure, its own testdata/, and the reads lines its planner keeps in
// go/command/steward/policy/executors.txt. A test that walks a directory outside its package, with no reads line, isn't
// rerun when what it walks changes, so a breaking change lands on a stale green and the red surfaces later on someone
// else's change. All four such reds in eight days were walks: on Oct 19 go/command/adamic's runtime_owners_test.go
// walked another package's _test.go files, and go/internal/dry's TestCohereMirrors walked the whole repository.
//
// A walk is filepath.WalkDir, filepath.Walk, fs.WalkDir, os.ReadDir, filepath.Glob, os.DirFS or parser.ParseDir. Its
// root leaves the package when it is a constant path that cleans to one starting with "..", what filepath.Join, Abs,
// Clean or Dir make of one, or the directory found by walking up from os.Getwd through filepath.Dir to the one that
// holds go.mod. The root is followed within the package through variables, parameters and results, since the real
// cases go through helpers: TestCohereMirrors hands "../.." to checkMirrors, which hands it to goFiles, which walks it.
// While the path is known it is read against the package's own directory, so "../../tests/oracle/testdata" walked
// from go/tests/oracle stays in the package; joined with something the rule can't read, the path is judged by what
// is known of it so far. A root the rule can't trace, such as t.TempDir() or a product directory from
// go/compiler/build_cache, isn't flagged: the rule never guesses. A root that leaves the package only to open one fixed
// file is no walk, so it isn't flagged.
//
// The finding sits on the source, where the reach outward happens, since the walk itself may be in a helper many
// callers share: on the "../.." argument, or on the call to the function that walks up to the repository root. A
// `// Reads: <glob>` comment on that line or just above it declares the walk, one comment per glob, as do
// `// Reads paths: <glob>` for a walk that reads names alone and `// Reads generated: <list>` for one bounded by a
// generated list (go/internal/reads_lines/reads_comment). go/internal/reads_lines writes each comment's reads line into
// go/command/steward/policy/executors.txt, and the rule doesn't hold the glob against the tree; the reads guard does.
package repo_walk

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"

	"golang.org/x/tools/go/analysis"

	"github.com/system-inc/adamic/go/internal/reads_lines/reads_comment"
)

// Message says what goes wrong and how to declare it, so the author can act on the finding without looking anything up.
const Message = "walking files outside this package that its key doesn't name: a change to them won't rerun this " +
	"test; declare it with // Reads: <glob>, and write its reads line with go run ./go/internal/reads_lines/cmd/reads_lines -write"

var Analyzer = &analysis.Analyzer{
	Name: "repowalk",
	Doc:  "flags a directory walk rooted outside the package's own directory with no // Reads: <glob> declaring it",
	Run:  run,
}

// deepestPath is how many elements a known path may grow to before the rest of it counts as unknown.
const deepestPath = 32

// walkSinks holds each walk by package path and function name, with the index of the argument it walks. fs.WalkDir
// walks its file system, whose root os.DirFS carries; its own root argument is a path inside that file system.
var walkSinks = map[string]map[string]int{
	"path/filepath": {"WalkDir": 0, "Walk": 0, "Glob": 0},
	"io/fs":         {"WalkDir": 0},
	"os":            {"ReadDir": 0, "DirFS": 0},
	"go/parser":     {"ParseDir": 1},
}

// pathCarriers are the path/filepath functions whose first result names the same place as their first argument, so a
// root that leaves the package still leaves it after them. filepath.Dir moves the place up, and is read apart.
var pathCarriers = map[string]bool{
	"Abs": true, "Clean": true, "EvalSymlinks": true, "FromSlash": true, "ToSlash": true,
}

// origin is where a followed path comes from. A source that leaves the package has the position its // Reads:
// comment answers; a parameter is resolved to the arguments at each call. A root found by walking up to go.mod is
// moved, at each call of the function that walks up (walksUpIn), to that call, since the call is where a reader
// sees the reach outward.
//
// path is what is known of the path: for a source, the path as the program builds it, relative to the package's
// directory, and for a parameter, what is joined onto it. opaque says something the rule can't read was joined on,
// so path is only the part before it.
type origin struct {
	position  token.Pos
	parameter *types.Var
	walksUpIn *types.Func
	path      string
	opaque    bool
}

// assigned is one value given to a variable: an expression, or one result of a call that returns several.
type assigned struct {
	expression ast.Expr
	result     int
}

// function is what the rule knows of one function declared in the package.
type function struct {
	object      *types.Func
	declaration *ast.FuncDecl
	signature   *types.Signature
	// returns are the function's own return statements, a function literal's left out, and calls are every call in
	// its body, a function literal's included, since a closure walking what its function holds is the same walk.
	returns []*ast.ReturnStmt
	calls   []*ast.CallExpr
	// results are the origins of each result, and walked the origins that reach a walk, each with the walk's position.
	results []origins
	walked  map[origin]token.Pos
}

func run(pass *analysis.Pass) (any, error) {
	if len(pass.Files) == 0 {
		return nil, nil
	}
	walker := &walker{
		pass:        pass,
		directory:   filepath.Dir(pass.Fset.File(pass.Files[0].Pos()).Name()),
		functions:   map[*types.Func]*function{},
		assignments: map[*types.Var][]assigned{},
		variables:   map[*types.Var]origins{},
		owners:      map[*types.Var]*function{},
		unreadable:  map[*types.Var]bool{},
		constants:   map[*types.Var][]string{},
	}
	walker.collect()
	// Every set only grows, and every origin is a position in the package or one of its parameters, with a path
	// joined from the package's own constants, so this ends.
	for walker.settle() {
	}
	walker.report()
	return nil, nil
}

// isPackageFunction says callee is a function, not a method, of the package at packagePath.
func isPackageFunction(callee *types.Func, packagePath string) bool {
	if callee.Pkg() == nil || callee.Pkg().Path() != packagePath {
		return false
	}
	signature, ok := callee.Type().(*types.Signature)
	return ok && signature.Recv() == nil
}

// readsLines are the lines a // Reads comment declares, in any of its three forms: its own, for a comment at the end
// of a line, and the line just after its comment group, so a walk reading several globs carries a comment for each
// above the source. An empty glob names nothing for the planner to check, and a comment holds one glob, written as in
// the reads line, so anything else declares nothing (reads_comment.Parse).
func readsLines(fileSet *token.FileSet, file *ast.File) map[int]bool {
	lines := map[int]bool{}
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if _, declares := reads_comment.Parse(comment.Text); !declares {
				continue
			}
			lines[fileSet.Position(comment.Pos()).Line] = true
			lines[fileSet.Position(group.End()).Line+1] = true
		}
	}
	return lines
}
