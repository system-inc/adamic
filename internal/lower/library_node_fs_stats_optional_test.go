package lower

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/build_cache"
	"github.com/system-inc/adamic/internal/child_guard"
	"github.com/system-inc/adamic/internal/ir"
	"github.com/system-inc/adamic/internal/load"
)

const statsOptionalReceiverSource = "import {statSync} from 'node:fs';\nconst stat = statSync('missing', {throwIfNoEntry: false});\nconsole.log(`${stat?.isFile()}`);\n"
const statsOptionalReceiverCatch = "unguarded nodeFsFile must refuse node:fs.StatsBase.isFile through an optional call"

func TestNodeFsStatsOptionalReceiverRequiresGuard(test *testing.T) {
	test.Parallel()
	program, loadError := load.Load([]string{writeAgreementSource(test, "main.ts", statsOptionalReceiverSource)})
	if loadError != nil {
		test.Fatal(loadError)
	}
	file := program.Files()[0]
	func() {
		checked, release := program.Checker(context.Background(), file)
		defer release()
		lowering := &lowering{
			program:       program,
			checker:       checked,
			result:        &ir.Program{Locals: []ir.Local{{Name: "stat", Type: ir.Object, Global: true, Function: -1}}},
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
					value, handled, nodeFileSystemFileError := lowering.nodeFsFile(node)
					var refused *NotYet
					if !handled ||
						!errors.As(nodeFileSystemFileError, &refused) ||
						refused.What != "node:fs.StatsBase.isFile through an optional call" {
						test.Fatalf(
							"%s: handled=%t value=%T err=%v",
							statsOptionalReceiverCatch,
							handled,
							value,
							nodeFileSystemFileError,
						)
					}
				}
			}
			return node.ForEachChild(visit)
		}
		file.AsNode().ForEachChild(visit)
		if calls != 1 {
			test.Fatalf("want one optional Stats call, got %d", calls)
		}
	}()
	if _, lowerError := Lower(context.Background(), program); lowerError != nil {
		test.Fatalf("guarded full Lower: %v", lowerError)
	}
}

func TestNodeFileSystemStatsOptionalReceiverFullLower(test *testing.T) {
	test.Parallel()
	if _, lowerSourceAsError := lowerSourceAs(test, statsOptionalReceiverSource, ".ts"); lowerSourceAsError != nil {
		test.Fatal(lowerSourceAsError)
	}
}

func statsOptionalReceiverMarkMutant(test *testing.T) string {
	test.Helper()
	mutations := []build_cache.Mutation{{
		File:   "internal/lower/lowering_library_node_fs_file.go",
		Before: "(!receiverOptional || lowering.optionalReceiverCall != node)",
		After:  "!receiverOptional",
	}}
	return build_cache.GoTestMutated(test, "", "stats-optional-mark-lower.test", "./internal/lower", nil, mutations)
}

func TestProduct_StatsOptionalReceiverMarkMutant(test *testing.T) {
	test.Parallel()
	statsOptionalReceiverMarkMutant(test)
}

func TestNodeFileSystemStatsOptionalReceiverMarkMutantIsCaught(test *testing.T) {
	test.Parallel()
	lower := statsOptionalReceiverMarkMutant(test)
	checkEntryReceiverMarkMutant(
		test,
		lower,
		"TestNodeFsStatsOptionalReceiverRequiresGuard",
		statsOptionalReceiverCatch,
	)
}

func checkEntryReceiverMarkMutant(test *testing.T, lower, direct, catch string) {
	test.Helper()
	timeoutContext, cancel := context.WithTimeout(test.Context(), 5*time.Minute)
	defer cancel()
	stdout, stderr, captureError := child_guard.Capture(
		timeoutContext,
		exec.CommandContext(timeoutContext, lower, "-test.run", "^"+direct+"$", "-test.count=1", "-test.v"),
	)
	var exited *exec.ExitError
	if !errors.As(captureError, &exited) || exited.ExitCode() != 1 || !strings.Contains(string(stdout), catch) {
		test.Fatalf("mark mutant must fail direct guard test: err=%v stdout=%s stderr=%s", captureError, stdout, stderr)
	}
	test.Logf("mark mutant caught: %s", stdout)
}
