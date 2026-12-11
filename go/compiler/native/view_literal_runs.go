package native

import (
	"cmp"
	"math"
	"slices"

	"github.com/system-inc/adamic/go/compiler/ir"
)

// maximumSafeInteger is Number.MAX_SAFE_INTEGER. Within it every integer is a double and so is the one
// after it, so two literals a step of one apart are consecutive integers, with no integer between them
// the run test would let through.
const maximumSafeInteger = 9007199254740991

// viewLiteral is one of a checked view's allowed literals, its value beside the constant it was.
type viewLiteral struct {
	value    float64
	constant ir.Expression
}

// viewLiteralRuns is allowed sorted, without repeats, as its maximal runs of consecutive integers,
// or nil where no run of three or more forms or a literal isn't a safe integer's NumberConstant, so
// the literals are tested one at a time, in their order.
func viewLiteralRuns(of ir.Type, allowed []ir.Expression) [][]viewLiteral {
	if of != ir.Number {
		return nil
	}
	sorted := make([]viewLiteral, 0, len(allowed))
	for _, constant := range allowed {
		number, isNumber := constant.(ir.NumberConstant)
		// NaN fails the trunc comparison and an infinity the bound, so neither is a safe integer.
		if !isNumber || number.Value != math.Trunc(number.Value) || math.Abs(number.Value) > maximumSafeInteger {
			return nil
		}
		sorted = append(sorted, viewLiteral{value: number.Value, constant: constant})
	}
	// cmp.Compare holds -0 and 0 equal, as the run and equality tests do, so one of them is a repeat.
	slices.SortStableFunc(sorted, func(left, right viewLiteral) int { return cmp.Compare(left.value, right.value) })
	runs := [][]viewLiteral{}
	formed := false
	for _, literal := range sorted {
		if len(runs) != 0 {
			run := runs[len(runs)-1]
			last := run[len(run)-1].value
			if literal.value == last {
				continue
			}
			if literal.value == last+1 {
				runs[len(runs)-1] = append(run, literal)
				formed = formed || len(run)+1 >= 3
				continue
			}
		}
		runs = append(runs, []viewLiteral{literal})
	}
	if !formed {
		return nil
	}
	return runs
}
