// Command maprange is a scratch probe, never for main: it lists every `||` or `&&` whose right side makes a call,
// inside a range over a map, in the packages named. Such a call runs or not by Go's map order, so a run's executed
// functions can differ between two clean runs (#y16edtx).
package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"sort"

	"golang.org/x/tools/go/packages"
)

func main() {
	configuration := &packages.Config{Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo, Tests: true}
	loaded, err := packages.Load(configuration, os.Args[1:]...)
	if err != nil {
		fmt.Println("FAIL load:", err)
		os.Exit(1)
	}
	seen := map[string]bool{}
	var hits []string
	for _, pkg := range loaded {
		for _, loadError := range pkg.Errors {
			fmt.Println("LOADERROR", loadError)
		}
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(node ast.Node) bool {
				ranged, ok := node.(*ast.RangeStmt)
				if !ok {
					return true
				}
				rangedType := pkg.TypesInfo.TypeOf(ranged.X)
				if rangedType == nil {
					return true
				}
				if _, isMap := rangedType.Underlying().(*types.Map); !isMap {
					return true
				}
				ast.Inspect(ranged.Body, func(inner ast.Node) bool {
					if _, isFunction := inner.(*ast.FuncLit); isFunction {
						return false
					}
					binary, ok := inner.(*ast.BinaryExpr)
					if !ok || (binary.Op != token.LOR && binary.Op != token.LAND) {
						return true
					}
					if !makesCall(pkg.TypesInfo, binary.Y) {
						return true
					}
					position := pkg.Fset.Position(binary.Pos())
					line := fmt.Sprintf("HIT %s:%d:%d %s in a range over %s (range at line %d)", position.Filename, position.Line, position.Column, binary.Op, rangedType, pkg.Fset.Position(ranged.Pos()).Line)
					if !seen[line] {
						seen[line] = true
						hits = append(hits, line)
					}
					return true
				})
				return true
			})
		}
	}
	sort.Strings(hits)
	for _, hit := range hits {
		fmt.Println(hit)
	}
	fmt.Printf("HITS %d\n", len(hits))
}

// makesCall says whether an expression calls a function or method, a conversion or builtin aside.
func makesCall(information *types.Info, expression ast.Expr) bool {
	found := false
	ast.Inspect(expression, func(node ast.Node) bool {
		if found {
			return false
		}
		if _, isFunction := node.(*ast.FuncLit); isFunction {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if typeAndValue, known := information.Types[call.Fun]; known && (typeAndValue.IsType() || typeAndValue.IsBuiltin()) {
			return true
		}
		found = true
		return false
	})
	return found
}
