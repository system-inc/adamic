package oracle

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

func TestNodeFileSystemStatsOptionalCallNullishMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/node_fs_stats_optional_call.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	how := inputRun{directory: filepath.Dir(path)}
	truth := onNodeWith(test, how, path)
	if truth.exitCode != 0 || len(truth.stderr) != 0 {
		test.Fatalf("Node failed: %+v", truth)
	}
	changed := 0
	mutateStringExpressions(reflect.ValueOf(program).Elem(), func(value ir.Expression) ir.Expression {
		effects, ok := value.(ir.Effects)
		if !ok || len(effects.Body) != 1 {
			return value
		}
		declare, ok := effects.Body[0].(ir.Declare)
		if !ok || program.Locals[declare.Local].Name != "optional_intrinsic_receiver" {
			return value
		}
		conditional, ok := effects.Result.(ir.Conditional)
		if !ok {
			return value
		}
		effects.Result = conditional.WhenTrue
		changed++
		return effects
	})
	if changed != 18 {
		test.Fatalf("want eighteen removed nullish guards, got %d", changed)
	}
	shared := sharedDirectory(test)
	bad, _ := inputNatively(test, how, program, shared)
	if disagreement(truth, bad) == "" {
		test.Fatal("native accepted missing-receiver mutant")
	}
	bad = inputBackend(test, how, program, shared)
	if disagreement(truth, bad) == "" {
		test.Fatal("JavaScript accepted missing-receiver mutant")
	}
	test.Log("removed nullish guards: undefined isFile row, stdout line 15, differs from Node on native and JavaScript")
}

func TestLibraryOptionalIntrinsicNullGuardMutant(test *testing.T) {
	test.Parallel()
	path, absolutePathError := filepath.Abs(
		filepath.Join(repository, "go/tests/oracle/testdata/library_optional_intrinsic_null.a"),
	)
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	program, loweredError := lowered(test, path)
	if loweredError != nil {
		test.Fatal(loweredError)
	}
	how := inputRun{directory: filepath.Dir(path)}
	truth := onNodeWith(test, how, path)
	if truth.exitCode != 0 || len(truth.stderr) != 0 {
		test.Fatalf("Node failed: %+v", truth)
	}
	changed := 0
	mutateStringExpressions(reflect.ValueOf(program).Elem(), func(value ir.Expression) ir.Expression {
		effects, ok := value.(ir.Effects)
		if !ok || len(effects.Body) != 1 {
			return value
		}
		declare, ok := effects.Body[0].(ir.Declare)
		if !ok || program.Locals[declare.Local].Name != "optional_intrinsic_receiver" {
			return value
		}
		conditional, ok := effects.Result.(ir.Conditional)
		if !ok {
			return value
		}
		guard, ok := conditional.Condition.(ir.Unary)
		if !ok || guard.Operator != ir.Not {
			return value
		}
		nullish, ok := guard.Operand.(ir.Binary)
		if !ok || nullish.Operator != ir.Or {
			return value
		}
		undefined, ok := nullish.Left.(ir.IsUndefined)
		if !ok {
			return value
		}
		if _, ok := nullish.Right.(ir.IsNull); !ok {
			return value
		}
		guard.Operand = undefined
		conditional.Condition = guard
		effects.Result = conditional
		changed++
		return effects
	})
	if changed != 1 {
		test.Fatalf("want one undefined-only guard, got %d", changed)
	}
	bad := inputBackend(test, how, program, sharedDirectory(test))
	if disagreement(truth, bad) == "" {
		test.Fatal("JavaScript accepted undefined-only null receiver mutant")
	}
	test.Log(
		"undefined-only guard: null pop row, stdout line 2, differs from Node on JavaScript; native already represents this null as missing",
	)
}
