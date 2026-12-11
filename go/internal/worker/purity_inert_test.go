package worker

import (
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// madeUpExpression is an operation the IR doesn't have, standing for one added later that CheckPure
// has no case for. It embeds ir.Node for the unexported marker every expression has, which a type outside
// go/compiler/ir can't declare.
type madeUpExpression struct {
	ir.Node
	Value ir.Expression
}

func (madeUpExpression) Type() ir.Type { return ir.Number }

// An expression CheckPure has no case for is refused unless it is ir.Inert, so an operation added
// later, which could call code or reach the host, fails closed (Compiler's and Adamic's ruling on
// #qk8rztp S2c-2b). Mutant: purity.go's default arm made `if false && ...`, and the made-up
// operation passes as pure.
func TestCheckPureRefusesAnOperationNoReviewNames(test *testing.T) {
	test.Parallel()
	program := &ir.Program{Functions: []ir.Function{
		{Name: "compute", Body: []ir.Statement{ir.Return{Value: madeUpExpression{Value: ir.NumberConstant{Value: 1}}}}},
	}}
	if checkPureError := CheckPure(
		program,
		0,
		nil,
	); checkPureError == nil ||
		!strings.Contains(checkPureError.Error(), "impure: an operation no purity review names") {
		test.Fatalf("want the made-up operation refused, got %v", checkPureError)
	}
	inert := &ir.Program{Functions: []ir.Function{{Name: "compute", Body: []ir.Statement{
		ir.Return{Value: ir.Binary{Left: ir.NumberConstant{Value: 1}, Right: ir.NumberConstant{Value: 2}}},
	}}}}
	if checkPureError := CheckPure(inert, 0, nil); checkPureError != nil {
		test.Fatalf("want an inert operation pure, got %v", checkPureError)
	}
}

// A generator's step runs its body, which is inspected through the step's own Functions, since the
// call that made the frame may be outside what CheckPure walks. Mutant: the GeneratorNext arm's
// inspect dropped, and the body's console write passes.
func TestCheckPureInspectsAGeneratorStepsBody(test *testing.T) {
	test.Parallel()
	program := &ir.Program{Functions: []ir.Function{
		{Name: "compute", Body: []ir.Statement{ir.Return{
			Value: ir.GeneratorNext{Generator: ir.Read{Local: 0, Of: ir.Object}, Functions: []int{1}, Of: ir.Number},
		}}},
		{Name: "numbers", Body: []ir.Statement{ir.WriteLine{Stream: ir.Stdout, Value: ir.StringConstant{Index: 0}}}},
	}, Locals: []ir.Local{{Name: "iterator", Type: ir.Object, Function: 0}}}
	if checkPureError := CheckPure(
		program,
		0,
		nil,
	); checkPureError == nil || !strings.Contains(checkPureError.Error(), "calls console") {
		test.Fatalf("want the stepped body's console write refused, got %v", checkPureError)
	}
}

// A view's dispatch steps frames any of several generator functions made (#qk8rztp S3c-2), so every
// listed body is inspected, and an impure one listed after a pure one makes the step impure. Mutant
// (go/tests/oracle/testdata/generators_several/mutants.md, M3): the arm inspecting only
// node.Functions[0], and the second body's console write passes.
func TestCheckPureInspectsEveryBodyAGeneratorStepMayRun(test *testing.T) {
	test.Parallel()
	program := &ir.Program{Functions: []ir.Function{
		{Name: "compute", Body: []ir.Statement{ir.Return{
			Value: ir.GeneratorNext{Generator: ir.Read{Local: 0, Of: ir.Object}, Functions: []int{1, 2}, Of: ir.Number},
		}}},
		{Name: "numbers", Body: []ir.Statement{ir.Evaluate{Value: ir.NumberConstant{Value: 1}}}},
		{Name: "noisy", Body: []ir.Statement{ir.WriteLine{Stream: ir.Stdout, Value: ir.StringConstant{Index: 0}}}},
	}, Locals: []ir.Local{{Name: "iterator", Type: ir.Object, Function: 0}}}
	if checkPureError := CheckPure(
		program,
		0,
		nil,
	); checkPureError == nil || !strings.Contains(checkPureError.Error(), "calls console") {
		test.Fatalf("want the second stepped body's console write refused, got %v", checkPureError)
	}
}

// A spread runs the getters lowering recorded for it (ir.ObjectLiteral's SpreadGetters), so each must
// be pure (Memory's and Compiler's ruling on #qk8rztp S2c-2b). Mutant: the ObjectLiteral arm's
// inspect made `if err := error(nil); getter < 0 && err != nil {`, and the getter's console write
// passes.
func TestCheckPureInspectsASpreadsGetters(test *testing.T) {
	test.Parallel()
	program := &ir.Program{Functions: []ir.Function{
		{Name: "compute", Body: []ir.Statement{
			ir.Evaluate{Value: ir.ObjectLiteral{Spread: ir.Read{Local: 0, Of: ir.Object}, SpreadGetters: []int{1}}},
		}},
		{Name: "get value", Body: []ir.Statement{ir.WriteLine{Stream: ir.Stdout, Value: ir.StringConstant{Index: 0}}}},
	}, Locals: []ir.Local{{Name: "extra", Type: ir.Object, Function: 0}}}
	if checkPureError := CheckPure(
		program,
		0,
		nil,
	); checkPureError == nil || !strings.Contains(checkPureError.Error(), "calls console") {
		test.Fatalf("want the spread's getter's console write refused, got %v", checkPureError)
	}
}
