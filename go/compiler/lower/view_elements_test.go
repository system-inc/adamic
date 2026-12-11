package lower

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// A failed element check is a panic, exit 70 on both backends, which no catch takes. So a checked
// read is checking, and still no throw: it moves no function onto the throwing paths.
func TestViewElementFailureSummary(test *testing.T) {
	test.Parallel()
	lowering := &lowering{result: &ir.Program{}}
	read := ir.ViewElement{Array: ir.Undefined{Of: ir.Array}, Index: ir.NumberConstant{}, Contract: 1, Of: ir.Object}
	if viewReadOf(lowering.result, read) != viewReadChecks {
		test.Fatal("element read is not classified as checking")
	}
	if lowering.throwsOut([]ir.Statement{ir.Evaluate{Value: read}}) {
		test.Fatal("an element check's panic is summarized as a throw a catch could take")
	}
}

func TestViewElementImplicitFailureSummary(test *testing.T) {
	test.Parallel()
	lowering := &lowering{result: &ir.Program{}}
	check := &ir.ViewElementCheck{Contract: 1}
	for _, node := range []any{
		ir.ForOf{ElementCheck: check},
		ir.ArrayMap{ElementCheck: check},
		ir.ArrayVisit{ElementCheck: check},
		ir.ArrayReduce{ElementCheck: check},
	} {
		var statement ir.Statement
		if value, ok := node.(ir.Statement); ok {
			statement = value
		} else if expression, isExpression := node.(ir.Expression); isExpression {
			statement = ir.Evaluate{Value: expression}
		} else {
			test.Fatalf("%T is neither a statement nor an expression", node)
		}
		if lowering.throwsOut([]ir.Statement{statement}) {
			test.Errorf("%T's element check is summarized as a throw a catch could take", node)
		}
	}
}
