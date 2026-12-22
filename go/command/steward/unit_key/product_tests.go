package unit_key

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// productTestPrefix opens a product test's name, the prefix the settle lists a package's product tests by
// (go/setup/sandboxed-job.sh's sandboxed_products).
const productTestPrefix = "TestProduct_"

// refuseMissingPolicy refuses a tree that holds a product test and has no compiler map or no product order of its own,
// naming each file that is missing, or empty, or holds no packages or waits object: read as declaring nothing, either
// would leave out of every key the packages whose products its units read, and a pass would be reused past a change to
// them. A tree with no product test has nothing to settle, and may have neither.
//
// Only the candidate's files are asked. A base whose file is missing or declares nothing holds nothing the candidate
// could hide, and refusing it would block the very change that repairs it: the candidate's own file says what its units
// wait on. A base that has the file doesn't stand in for a candidate that lost it, since a wait the candidate's product
// tests gained would be in neither.
func refuseMissingPolicy(tree *Tree, policy Policy) error {
	compilers, compilersError := mappedCompilers(
		"the candidate's "+compiler_census.MapPath,
		policy.CandidateCompilerMap,
	)
	if compilersError != nil {
		return compilersError
	}
	waits, waitsError := settleWaits("the candidate's "+ProductOrderPath, policy.CandidateProductOrder)
	if waitsError != nil {
		return waitsError
	}
	missing := []string{}
	if compilers == nil {
		missing = append(missing, compiler_census.MapPath+" is missing or holds no packages object")
	}
	if waits == nil {
		missing = append(missing, ProductOrderPath+" is missing or holds no waits object")
	}
	if len(missing) == 0 {
		return nil
	}
	productTest, censusError := firstProductTest(tree)
	if censusError != nil {
		return fmt.Errorf(
			"the tree's %s, and whether it holds a product test can't be told: %w",
			strings.Join(missing, ", and its "),
			censusError,
		)
	}
	if productTest == "" {
		return nil
	}
	return fmt.Errorf(
		"the tree's %s: it holds the product test %s, so what its units' settles build can't be told",
		strings.Join(missing, ", and its "),
		productTest,
	)
}

// firstProductTest is the first product test the tree's index holds, `<file> <name>`, or "" when it holds none: a
// function named TestProduct_ and more in a _test.go file go could compile on some platform, whatever its build
// constraints say, so the answer is the same on every machine. A file that names the prefix and doesn't parse is an
// error, never read as holding none.
func firstProductTest(tree *Tree) (string, error) {
	for _, file := range tree.Paths() {
		if !strings.HasSuffix(file, "_test.go") || goPassesOver(file) {
			continue
		}
		content, found, readError := tree.File(file)
		if readError != nil {
			return "", readError
		}
		if !found {
			return "", fmt.Errorf("%s is in the index and not in the tree", file)
		}
		if !bytes.Contains(content, []byte(productTestPrefix)) {
			continue
		}
		parsed, parseError := parser.ParseFile(token.NewFileSet(), file, content, parser.SkipObjectResolution)
		if parseError != nil {
			return "", parseError
		}
		for _, declaration := range parsed.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if isFunction && function.Recv == nil && strings.HasPrefix(function.Name.Name, productTestPrefix) {
				return file + " " + function.Name.Name, nil
			}
		}
	}
	return "", nil
}

// goPassesOver says ./... never reads the Go file at relative: it sits below a testdata directory, or it or a directory
// above it opens with a dot or an underscore.
func goPassesOver(relative string) bool {
	for _, element := range strings.Split(relative, "/") {
		if element == "testdata" || strings.HasPrefix(element, ".") || strings.HasPrefix(element, "_") {
			return true
		}
	}
	return false
}
