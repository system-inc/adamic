package fresh

import (
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
)

func TestViewElementPreservesFreshness(test *testing.T) {
	test.Parallel()
	analysis := &analysis{
		proof: &freshness{program: &ir.Program{Locals: []ir.Local{{Type: ir.Array}}}},
		state: newState(),
	}
	analysis.state.locals[0] = value{strong: objects{newest(0): true}}
	analysis.state.store(newest(0), elementKey, value{strong: objects{newest(1): true}})
	got := analysis.value(
		ir.ViewElement{Array: ir.Read{Local: 0, Of: ir.Array}, Index: ir.NumberConstant{}, Contract: 1, Of: ir.Object},
	)
	if len(got.strong) != 1 ||
		!got.strong[newest(1)] ||
		analysis.state.clobbered ||
		analysis.writeCount != 0 ||
		len(analysis.state.escaped) != 0 {
		test.Fatalf("a check lost the value's freshness or invented a write: %#v", got)
	}
}
