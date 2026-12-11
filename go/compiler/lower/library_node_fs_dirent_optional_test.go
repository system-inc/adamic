package lower

import (
	"context"
	"errors"
	"testing"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/go/compiler/build_cache"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
)

const direntOptionalReceiverSource = "import {readdirSync, type Dirent} from 'node:fs';\nfunction inspect(dirent: Dirent | undefined) { console.log(`${dirent?.isFile()}`); }\ninspect(undefined);\ninspect(readdirSync('.', {withFileTypes: true})[0]);\n"
const direntOptionalReceiverCatch = "unguarded nodeFsDirectoryCall must refuse node:fs.Dirent.isFile through an optional call"

func TestNodeFsDirentOptionalReceiverRequiresGuard(test *testing.T) {
	test.Parallel()
	program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", direntOptionalReceiverSource)})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	func() {
		checked, release := program.Checker(context.Background(), file)
		defer release()
		lowering := &lowering{
			program: program,
			checker: checked,
			result: &ir.Program{
				Locals: []ir.Local{{Name: "dirent", Type: ir.Object, Global: true, Function: -1}},
			},
			this:          -1,
			functionIndex: -1,
		}
		calls := 0
		var visit ast.Visitor
		visit = func(node *ast.Node) bool {
			if node.Kind == ast.KindCallExpression {
				callee := ast.SkipParentheses(node.AsCallExpression().Expression)
				if callee.Kind == ast.KindPropertyAccessExpression &&
					callee.AsPropertyAccessExpression().QuestionDotToken != nil {
					calls++
					lowering.locals = map[*ast.Symbol]int{
						lowering.symbol(callee.AsPropertyAccessExpression().Expression): 0,
					}
					value, handled, nodeFileSystemDirectoryCallError := lowering.nodeFsDirectoryCall(node)
					var refused *NotYet
					if !handled ||
						!errors.As(nodeFileSystemDirectoryCallError, &refused) ||
						refused.What != "node:fs.Dirent.isFile through an optional call" {
						test.Fatalf(
							"%s: handled=%t value=%T err=%v",
							direntOptionalReceiverCatch,
							handled,
							value,
							nodeFileSystemDirectoryCallError,
						)
					}
				}
			}
			return node.ForEachChild(visit)
		}
		file.AsNode().ForEachChild(visit)
		if calls != 1 {
			test.Fatalf("want one optional Dirent call, got %d", calls)
		}
	}()
	if _, lowerError := Lower(context.Background(), program); lowerError != nil {
		test.Fatalf("guarded full Lower: %v", lowerError)
	}
}

func TestNodeFileSystemDirentOptionalReceiverFullLower(test *testing.T) {
	test.Parallel()
	if _, lowerSourceAsError := lowerSourceAs(test, direntOptionalReceiverSource, ".ts"); lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
}

func TestNodeFileSystemDirentOptionalFunctionsAndContinuationsStop(test *testing.T) {
	test.Parallel()
	for _, expression := range []string{
		"function inspect(value: Dirent | undefined) { return value?.isFile?.(); }",
		"function inspect(value: {entry: Dirent} | undefined) { return value?.entry.isFile(); }",
	} {
		_, lowerSourceAsError := lowerSourceAs(test, "import {type Dirent} from 'node:fs';\n"+expression, ".ts")
		var refused *NotYet
		if !errors.As(lowerSourceAsError, &refused) || refused.What != "a call through ?. (an optional call)" {
			test.Fatalf("optional function or continuation must retain refusal, got %v", lowerSourceAsError)
		}
	}
}

func direntOptionalReceiverMarkMutant(test *testing.T) string {
	test.Helper()
	mutations := []build_cache.Mutation{{
		File:   "go/compiler/lower/lowering_library_node_fs_directory.go",
		Before: "(!receiverOptional || lowering.optionalReceiverCall != node)",
		After:  "!receiverOptional",
	}}
	return build_cache.GoTestMutated(test, "", "dirent-optional-mark-lower.test", "./go/compiler/lower", nil, mutations)
}

func TestProduct_DirentOptionalReceiverMarkMutant(test *testing.T) {
	test.Parallel()
	direntOptionalReceiverMarkMutant(test)
}

func TestNodeFileSystemDirentOptionalReceiverMarkMutantIsCaught(test *testing.T) {
	test.Parallel()
	lower := direntOptionalReceiverMarkMutant(test)
	checkEntryReceiverMarkMutant(
		test,
		lower,
		"TestNodeFsDirentOptionalReceiverRequiresGuard",
		direntOptionalReceiverCatch,
	)
}
