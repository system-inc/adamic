package latent

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Independent units do not execute module initializers. These exemptions describe
// existing census semantics, not permission for newly added passes to be skipped.
var latentPrepassExemptions = map[string]string{
	"collectViewedElements":   "Templates retain the call and record its error. Production and census both walk view targets with a throwaway key; census element reads remain conservative without selective key discovery or production retry.",
	"enumInitialization":      "Validates enum declarations before production registration. Census registration prepares enum objects lazily and reports validation at actual uses; refusing every unrelated independent unit would invent a first stop.",
	"namespaceInitialization": "Checks readiness along the module execution schedule, including calls from initializers. Independent census units do not execute that schedule. Actual namespace and enum accesses retain production runtime readiness checks.",
}

var latentPrepassTemplates = []string{
	"go/progress/census/latent/lower.go.txt",
	"go/progress/census/latent/speculative.go.txt",
	"go/progress/census/latent/units.go.txt",
	"go/progress/census/predicates/tools/lower.go.txt",
}

func latentPrepassRead(test *testing.T, path string) string {
	test.Helper()
	data, readError := os.ReadFile(path)
	if readError != nil {
		test.Fatal(readError)
	}
	return string(data)
}

// Lower delegates on current main. Follow its local call graph and require one
// reachable moduleOrder-to-refuse window, rather than silently matching any
// unrelated function or pinning the wrapper's current name.
func latentProductionPrepasses(source string) ([]string, error) {
	file, parseFileError := parser.ParseFile(token.NewFileSet(), "go/compiler/lower/lower.go", source, 0)
	if parseFileError != nil {
		return nil, parseFileError
	}
	functions := map[string]*ast.FuncDecl{}
	for _, decl := range file.Decls {
		if function, ok := decl.(*ast.FuncDecl); ok && function.Recv == nil {
			functions[function.Name.Name] = function
		}
	}
	seen := map[string]bool{}
	var windows [][]string
	var visit func(string)
	visit = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		function := functions[name]
		if function == nil || function.Body == nil {
			return
		}
		active, done := false, false
		var passes []string
		for _, statement := range function.Body.List {
			ast.Inspect(statement, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				if id, ok := call.Fun.(*ast.Ident); ok {
					visit(id.Name)
				}
				method, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				receiver, ok := method.X.(*ast.Ident)
				if !ok || receiver.Name != "lowering" {
					return true
				}
				switch method.Sel.Name {
				case "moduleOrder":
					active = true
				case "refuse":
					if active {
						done = true
					}
				default:
					if active && !done {
						passes = append(passes, method.Sel.Name)
					}
				}
				return true
			})
		}
		if active && done {
			windows = append(windows, passes)
		}
	}
	visit("Lower")
	if len(windows) != 1 || len(windows[0]) == 0 {
		return nil, fmt.Errorf(
			"Lower: expected one reachable moduleOrder-to-refuse prepass window, found %d",
			len(windows),
		)
	}
	return windows[0], nil
}

func latentPrepassGaps(production string, templates map[string]string) []string {
	passes, latentProductionPrepassesError := latentProductionPrepasses(production)
	if latentProductionPrepassesError != nil {
		return []string{latentProductionPrepassesError.Error()}
	}
	known := map[string]bool{}
	for _, method := range passes {
		known[method] = true
	}
	var gaps []string
	for method, reason := range latentPrepassExemptions {
		if !known[method] || strings.TrimSpace(reason) == "" {
			gaps = append(gaps, "stale or unexplained prepass exemption: "+method)
		}
	}
	for path, source := range templates {
		file, parseFileError := parser.ParseFile(token.NewFileSet(), path, source, 0)
		if parseFileError != nil {
			gaps = append(gaps, parseFileError.Error())
			continue
		}
		var calls []string
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			method, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !known[method.Sel.Name] {
				return true
			}
			receiver, ok := method.X.(*ast.Ident)
			if !ok || (receiver.Name != "l" && receiver.Name != "base") {
				return true
			}
			calls = append(calls, method.Sel.Name)
			return true
		})
		cursor := 0
		for _, method := range passes {
			if latentPrepassExemptions[method] != "" && (cursor >= len(calls) || calls[cursor] != method) {
				continue
			}
			if cursor >= len(calls) || calls[cursor] != method {
				gaps = append(
					gaps,
					fmt.Sprintf("%s: production prepass %s missing or out of order (calls %v)", path, method, calls),
				)
				continue
			}
			cursor++
		}
		if cursor < len(calls) {
			gaps = append(gaps, fmt.Sprintf("%s: extra or out of order prepass calls %v", path, calls[cursor:]))
		}
	}
	return gaps
}

func TestLatentCensusPrepassesTrackProductionSygfnmc(test *testing.T) {
	test.Parallel()
	root := "../../../.."
	templates := map[string]string{}
	for _, path := range latentPrepassTemplates {
		// Reads: go/progress/census/predicates/tools/lower.go.txt
		templates[path] = latentPrepassRead(test, filepath.Join(root, path))
	}
	for _, gap := range latentPrepassGaps(
		latentPrepassRead(test, filepath.Join(root, "go/compiler/lower/lower.go")),
		templates,
	) {
		test.Error(gap)
	}
}

// Discover error results from production declarations, rather than maintaining
// another list of signatures that can drift when a prepass gains an error.
func latentErrorPrepasses(root string, production string) (map[string]bool, error) {
	passes, latentProductionPrepassesError := latentProductionPrepasses(production)
	if latentProductionPrepassesError != nil {
		return nil, latentProductionPrepassesError
	}
	known := map[string]bool{}
	for _, pass := range passes {
		known[pass] = true
	}
	paths, globError := filepath.Glob(filepath.Join(root, "go/compiler/lower/*.go"))
	if globError != nil {
		return nil, globError
	}
	results := map[string]bool{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, parseFileError := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if parseFileError != nil {
			return nil, parseFileError
		}
		for _, decl := range file.Decls {
			function, ok := decl.(*ast.FuncDecl)
			if !ok || function.Recv == nil || !known[function.Name.Name] || function.Type.Results == nil {
				continue
			}
			receiver := function.Recv.List[0].Type
			if pointer, ok := receiver.(*ast.StarExpr); ok {
				receiver = pointer.X
			}
			id, ok := receiver.(*ast.Ident)
			if !ok || id.Name != "lowering" {
				continue
			}
			for _, result := range function.Type.Results.List {
				if id, ok := result.Type.(*ast.Ident); ok && id.Name == "error" {
					results[function.Name.Name] = true
				}
			}
		}
	}
	return results, nil
}

func latentDiscardedPrepassErrors(methods map[string]bool, templates map[string]string) []string {
	var gaps []string
	for path, source := range templates {
		positions := token.NewFileSet()
		file, parseFileError := parser.ParseFile(positions, path, source, 0)
		if parseFileError != nil {
			gaps = append(gaps, parseFileError.Error())
			continue
		}
		ast.Inspect(file, func(node ast.Node) bool {
			statement, ok := node.(*ast.ExprStmt)
			if !ok {
				return true
			}
			call, ok := statement.X.(*ast.CallExpr)
			if !ok {
				return true
			}
			method, ok := call.Fun.(*ast.SelectorExpr)
			if ok && methods[method.Sel.Name] {
				gaps = append(gaps, fmt.Sprintf(
					"%s: production prepass %s error discarded at %s",
					path,
					method.Sel.Name,
					positions.Position(call.Pos()),
				))
			}
			return true
		})
	}
	return gaps
}

func TestLatentPrepassErrorsAreRecorded(test *testing.T) {
	test.Parallel()
	// Reads: go/progress/census/predicates/tools/*.go.txt
	// Reads paths: go/progress/census/predicates/tools/*
	// Reads: go/compiler/lower/*.go
	root := "../../../.."
	methods, latentErrorPrepassesError := latentErrorPrepasses(
		root,
		latentPrepassRead(test, filepath.Join(root, "go/compiler/lower/lower.go")),
	)
	if latentErrorPrepassesError != nil {
		test.Fatal(latentErrorPrepassesError)
	}
	templates := map[string]string{}
	for _, pattern := range []string{
		"go/progress/census/latent/*.go.txt",
		"go/progress/census/predicates/tools/*.go.txt",
	} {
		paths, globError := filepath.Glob(filepath.Join(root, pattern))
		if globError != nil {
			test.Fatal(globError)
		}
		if len(paths) == 0 {
			test.Fatalf("no overlay templates for %s", pattern)
		}
		for _, path := range paths {
			templates[path] = latentPrepassRead(test, path)
		}
	}
	for _, gap := range latentDiscardedPrepassErrors(methods, templates) {
		test.Error(gap)
	}
}
