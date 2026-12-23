package lower

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/parser"
	"github.com/microsoft/TypeScript/tsc/shim/tspath"
)

const wildcardUtility = `export function getRegexFromPattern(pattern: string, useCaseSensitiveFileNames: boolean): RegExp {
    return new RegExp(pattern, useCaseSensitiveFileNames ? "" : "i");
}`

func wildcardSites(name, text string) []bool {
	options := ast.SourceFileParseOptions{FileName: tspath.RootedFilePathFromAbsolute(name)}
	file := parser.ParseSourceFile(options, text, core.ScriptKindTS)
	var found []bool
	var visit func(*ast.Node) bool
	visit = func(node *ast.Node) bool {
		if node.Kind == ast.KindNewExpression {
			found = append(found, wildcardRegExpSite(node))
		}
		node.ForEachChild(visit)
		return false
	}
	visit(file.AsNode())
	return found
}

func TestWildcardRegExpOwner(test *testing.T) {
	test.Parallel()
	for _, row := range []struct {
		file, source string
		want         bool
	}{
		{"utilities.ts", wildcardUtility, true},
		{"elsewhere.ts", wildcardUtility, false},
		{"utilities.ts", "namespace Other { " + wildcardUtility + " }", false},
		{"utilities.ts", wildcardUtility + "\nnew RegExp(x, f);", true},
		{"utilities.ts", "function getRegexFromPattern() { return () => new RegExp(x, f); }", false},
		{"utilities.ts", "function getRegexFromPattern() { return new RegExp(x, f); }", false},
		{"utilities.ts", "function counterfeit() { return new RegExp(x, f); }", false},
	} {
		got := wildcardSites("/fixture/src/compiler/"+row.file, row.source)
		if len(got) == 0 || got[0] != row.want || len(got) > 1 && got[1] {
			test.Errorf("%s %q: got %v, want first=%t and all others held", row.file, row.source, got, row.want)
		}
	}
}

func TestWildcardRegExpAdaptedPins(test *testing.T) {
	test.Parallel()
	root := os.Getenv("ADAMIC_WILDCARD_ADAPTED")
	if root == "" {
		test.Skip("set ADAMIC_WILDCARD_ADAPTED to the pinned adapted tsc tree")
	}
	for _, pin := range wildcardRegExpProducers {
		file, pathError := filepath.Abs(filepath.Join(root, "src/compiler", pin.file))
		if pathError != nil {
			test.Fatal(pathError)
		}
		text, readError := os.ReadFile(file)
		if readError != nil {
			test.Fatal(readError)
		}
		hits := 0
		for _, admitted := range wildcardSites(file, string(text)) {
			if admitted {
				hits++
			}
		}
		if hits != 1 {
			test.Errorf("%s: %d pinned constructors, want 1", pin.file, hits)
		}
	}
}

func TestWildcardRegExpFlags(test *testing.T) {
	test.Parallel()
	probe := &lowering{}
	for expression, want := range map[string]bool{
		`""`: true, `"i"`: true, `flag ? "" : "i"`: true,
		`"g"`: false, `"u"`: false, `"y"`: false, `flag ? "" : "y"`: false,
	} {
		file := parser.ParseSourceFile(ast.SourceFileParseOptions{}, expression+";", core.ScriptKindTS)
		node := file.Statements.Nodes[0].Expression()
		if got := probe.wildcardRegExpFlags(node); got != want {
			test.Errorf("%s: got %t, want %t", expression, got, want)
		}
	}
}
