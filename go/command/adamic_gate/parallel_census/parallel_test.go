package parallel_census

import (
	"bufio"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

var updateSerialBaseline = flag.Bool("update-serial-baseline", false, "rewrite the repository's serial-test baseline")

// enforceParallelRule was off for an hour on Oct 9: hundreds of serial shard tests landed through integration's
// test-only lane, which ran no checks then, after the baseline, and turned main red. Since cloud/merge-tree 81cde1e6
// the lane runs this test on the merged tree (lane-checks.py), so a violator is refused at its own landing.
const enforceParallelRule = true

func TestEveryTestIsParallelOrSaysWhy(test *testing.T) {
	test.Parallel()
	// Reads: go/compiler/native/normalize_test.go
	// Reads: go/compiler/native/string_index_test.go
	// Reads: go/tests/oracle/input_test.go
	// Reads: go/tests/oracle/oracle_test.go
	// Reads: *_test.go
	root := parallelCheckRoot(test)
	failures := make(map[string]bool)
	tests := 0
	parallelCheckEachTestError := parallelCheckEachTest(root, func(
		rel string,
		function *ast.FuncDecl,
		parameter string,
		positions *token.FileSet,
		lines []string,
	) {
		tests++
		if parallelCheckFirstStatement(function, parameter) || parallelCheckReason(function, positions, lines) {
			return
		}
		failures[rel+"\t"+function.Name.Name] = true
	})
	if parallelCheckEachTestError != nil {
		test.Fatal(parallelCheckEachTestError)
	}
	keys := make([]string, 0, len(failures))
	for key := range failures {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	test.Logf("checked %d top-level tests; %d fail the parallel rule", tests, len(keys))
	baselinePath := filepath.Join(
		root,
		"go",
		"command",
		"adamic_gate",
		"parallel_census",
		"testdata",
		"serial-baseline.txt",
	)
	if *updateSerialBaseline {
		if createDirectoryError := os.MkdirAll(filepath.Dir(baselinePath), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		content := strings.Join(keys, "\n")
		if len(keys) > 0 {
			content += "\n"
		}
		if writeError := os.WriteFile(baselinePath, []byte(content), 0o644); writeError != nil {
			test.Fatal(writeError)
		}
		test.Logf("wrote %d serial baseline entries", len(keys))
		return
	}
	baseline, openError := os.Open(baselinePath)
	if openError != nil {
		test.Fatalf("read serial baseline: %v (regenerate with -update-serial-baseline)", openError)
	}
	defer func() {
		if closeError := baseline.Close(); closeError != nil {
			test.Errorf("close serial baseline: %v", closeError)
		}
	}()
	allowed := make(map[string]bool)
	scanner := bufio.NewScanner(baseline)
	for scanner.Scan() {
		key := scanner.Text()
		parts := strings.Split(key, "\t")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" || allowed[key] {
			test.Fatalf("invalid or duplicate serial baseline entry: %q", key)
		}
		allowed[key] = true
		if !failures[key] {
			test.Logf("stale serial baseline entry (now passes or no longer exists): %s", key)
		}
	}
	if scanError := scanner.Err(); scanError != nil {
		test.Fatal(scanError)
	}
	test.Logf("serial baseline contains %d entries", len(allowed))
	for _, key := range keys {
		if !allowed[key] {
			report := test.Errorf
			if !enforceParallelRule {
				report = test.Logf
			}
			report(
				"%s: call the test parameter's Parallel() as the first statement, or add // Not parallel: <shared state it touches> directly above the test with a non-empty reason",
				key,
			)
		}
	}
}

func parallelCheckRoot(test *testing.T) string {
	test.Helper()
	dir, workingDirectoryError := os.Getwd()
	if workingDirectoryError != nil {
		test.Fatal(workingDirectoryError)
	}
	for {
		data, readError := os.ReadFile(filepath.Join(dir, "go.mod"))
		if readError == nil && strings.Contains(string(data), "module github.com/system-inc/adamic\n") {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			test.Fatal("cannot find Adamic repository root from test working directory")
		}
		dir = parent
	}
}

// parallelCheckEachTest visits each top-level test of every _test.go parallelCheckEachFile walks, with the file's
// slash-separated path from root and the name of the test's *testing.T parameter.
func parallelCheckEachTest(
	root string,
	visit func(rel string, function *ast.FuncDecl, parameter string, positions *token.FileSet, lines []string),
) error {
	return parallelCheckEachFile(root, func(rel string, file *ast.File, positions *token.FileSet, lines []string) {
		testingNames := make(map[string]bool)
		for _, imp := range file.Imports {
			if imp.Path.Value == `"testing"` {
				name := "testing"
				if imp.Name != nil {
					name = imp.Name.Name
				}
				testingNames[name] = true
			}
		}
		for _, decl := range file.Decls {
			function, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if parameter, ok := parallelCheckTestParameter(function, testingNames); ok {
				visit(rel, function, parameter, positions, lines)
			}
		}
	})
}

// parallelCheckEachFile walks every _test.go under root, skipping .git, vendor, testdata and the cohere submodule, and
// visits each, parsed, with its slash-separated path from root.
func parallelCheckEachFile(
	root string,
	visit func(rel string, file *ast.File, positions *token.FileSet, lines []string),
) error {
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() {
			if entry.Name() == ".git" ||
				entry.Name() == "vendor" ||
				entry.Name() == "testdata" ||
				path == filepath.Join(root, "libraries", "cohere") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		source, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		positions := token.NewFileSet()
		file, parseFileError := parser.ParseFile(positions, path, source, parser.ParseComments)
		if parseFileError != nil {
			return parseFileError
		}
		lines := strings.Split(string(source), "\n")
		rel, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		visit(filepath.ToSlash(rel), file, positions, lines)
		return nil
	})
}

func parallelCheckTestParameter(function *ast.FuncDecl, testingNames map[string]bool) (string, bool) {
	name := function.Name.Name
	if !strings.HasPrefix(name, "Test") {
		return "", false
	}
	if suffix := strings.TrimPrefix(name, "Test"); suffix != "" {
		character, _ := utf8.DecodeRuneInString(suffix)
		if unicode.IsLower(character) {
			return "", false
		}
	}
	if function.Recv != nil ||
		function.Body == nil ||
		function.Type.TypeParams != nil ||
		function.Type.Results != nil ||
		function.Type.Params.NumFields() != 1 ||
		len(function.Type.Params.List) != 1 {
		return "", false
	}
	parameter := function.Type.Params.List[0]
	if len(parameter.Names) != 1 {
		return "", false
	}
	pointer, ok := parameter.Type.(*ast.StarExpr)
	if !ok {
		return "", false
	}
	if selectorExpression, ok := pointer.X.(*ast.SelectorExpr); ok {
		ident, ok := selectorExpression.X.(*ast.Ident)
		if ok && testingNames[ident.Name] && selectorExpression.Sel.Name == "T" {
			return parameter.Names[0].Name, true
		}
	}
	if ident, ok := pointer.X.(*ast.Ident); ok && testingNames["."] && ident.Name == "T" {
		return parameter.Names[0].Name, true
	}
	return "", false
}

func parallelCheckFirstStatement(function *ast.FuncDecl, parameter string) bool {
	if len(function.Body.List) == 0 {
		return false
	}
	statement, ok := function.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := statement.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Parallel" {
		return false
	}
	receiver, ok := selector.X.(*ast.Ident)
	return ok && receiver.Name == parameter
}

func parallelCheckReason(function *ast.FuncDecl, positions *token.FileSet, lines []string) bool {
	hasReason := func(line string) bool {
		_, reason, found := strings.Cut(line, "Not parallel:")
		// Strip block-comment delimiters before checking for a non-empty reason.
		reason = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(reason), "*/"))
		return found && reason != ""
	}
	if function.Doc != nil {
		for _, comment := range function.Doc.List {
			for _, line := range strings.Split(comment.Text, "\n") {
				if hasReason(line) {
					return true
				}
			}
		}
	}
	line := positions.Position(function.Pos()).Line
	if line > 1 {
		above := strings.TrimSpace(lines[line-2])
		return strings.HasPrefix(above, "//") && hasReason(above)
	}
	return false
}
