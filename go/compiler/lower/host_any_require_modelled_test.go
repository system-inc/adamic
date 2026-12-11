package lower

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/core"
	"github.com/microsoft/TypeScript/tsc/shim/parser"
)

// The row models call forms, never the declaration's whole any. Pin both its
// documented boundary and the production predicate without registering require.
func TestHostAnyModelledRequireForms(test *testing.T) {
	test.Parallel()
	const literal = "One literal source-map-support argument (string or no-substitution template), after parentheses, assertions and non-nulls"
	const computed = "One module path computed at run time, with no spread"
	forms := map[string]bool{}
	rows := 0
	for _, row := range hostAnyModelledRows(test) {
		if row["Declaration"] != "`require(id): any`" || row["Where"] != "module.d.ts:707" {
			continue
		}
		rows++
		hostAnyRequireEvidence(test, row["Fixtures and divergences"])
		if row["Modelled type"] != "`never`" {
			test.Fatalf("require's Modelled type must be never, got %q", row["Modelled type"])
		}
		for _, form := range strings.Split(row["Forms"], "<br>") {
			forms[strings.TrimSpace(form)] = true
		}
	}
	if rows != 1 || len(forms) != 2 || !forms[literal] || !forms[computed] {
		test.Fatalf(
			"host_any_audit.md must name exactly the two Modelled require forms at module.d.ts:707; got %d rows, "+
				"forms %v",
			rows,
			forms,
		)
	}
	if hostAnyModelled(test)["module.d.ts:707"] {
		test.Fatal("form-scoped require must not enter the declaration-wide allow-list")
	}
	for _, probe := range []struct {
		source string
		form   string
	}{
		{`require("source-map-support")`, literal},
		{`require("source-map-support" as string)`, literal},
		{"require(`source-map-support`)", literal},
		{`require(path)`, computed},
		{`require(a + b)`, computed},
		{`require("fs")`, ""},
		{`require("typescript")`, ""},
		{"require(`fs`)", ""},
		{`require(...args)`, ""},
		{`require()`, ""},
		{`require("a", "b")`, ""},
	} {
		test.Run(probe.source, func(test *testing.T) {
			test.Parallel()
			// Parse without a checker: deliberately invalid arities and spreads
			// still have to be rejected by the form predicate itself.
			file := parser.ParseSourceFile(ast.SourceFileParseOptions{}, probe.source+";", core.ScriptKindTS)
			if len(file.Diagnostics()) != 0 {
				test.Fatalf("invalid probe syntax: %v", file.Diagnostics())
			}
			var calls []*ast.Node
			var visit ast.Visitor
			visit = func(node *ast.Node) bool {
				if node.Kind == ast.KindCallExpression {
					calls = append(calls, node)
				}
				node.ForEachChild(visit)
				return false
			}
			file.AsNode().ForEachChild(visit)
			if len(calls) != 1 ||
				calls[0].Expression().Kind != ast.KindIdentifier ||
				calls[0].Expression().Text() != "require" {
				test.Fatalf("probe must contain one require call, got %d calls", len(calls))
			}
			if got, want := nodeCommonJsRequireThrows(calls[0]), forms[probe.form]; got != want {
				test.Errorf("nodeCommonJSRequireThrows(%s) = %t; Modelled Forms require %t", probe.source, got, want)
			}
		})
	}
}

// Evidence paths belong to the repository, not this package's working directory.
func hostAnyRequireEvidence(test *testing.T, cell string) {
	test.Helper()
	root, absolutePathError := filepath.Abs("../../..")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	paths := regexp.MustCompile(`(?:[A-Za-z0-9_.-]+/)+[A-Za-z0-9_.-]+\.(?:ts|a)\b`).FindAllString(cell, -1)
	if len(paths) == 0 {
		test.Fatal("require's Modelled row names no fixture paths")
	}
	for _, path := range paths {
		if info, statError := os.Stat(filepath.Join(root, filepath.FromSlash(path))); statError != nil || info.IsDir() {
			test.Fatalf("require's Modelled fixture %s does not name a repository file: %v", path, statError)
		}
	}
	for path, names := range map[string][]string{
		"go/tests/oracle/backend_divergences_test.go": {`"installed-layout"`, `"no-javascript-plugins"`},
		"go/tests/oracle/installed_layout_test.go":    {"func TestInstalledLayoutIsNodes("},
	} {
		data, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if readError != nil {
			test.Fatal(readError)
		}
		for _, name := range names {
			if !strings.Contains(cell, strings.Trim(name, `"`)) && name != "func TestInstalledLayoutIsNodes(" {
				test.Fatalf("require's Modelled row does not name %s", name)
			}
			if !strings.Contains(string(data), name) {
				test.Fatalf("require's Modelled evidence %s is absent from %s", name, path)
			}
		}
	}
}
