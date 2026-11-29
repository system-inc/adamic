package lower

import (
	"os"
	"testing"

	"github.com/system-inc/adamic/internal/ir"
)

// A throwaway probe for #vjvcnnj's write half, removed in the next commit: written_after's literal lowers as a
// SpreadWith one, and its .a twin, which no fixture holds, is refused by head 2's rule.
func TestProbeSpreadWrittenAfter(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("../oracle/testdata/spread_prototype/written_after.ts")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("ts", func(t *testing.T) {
		t.Parallel()
		program, err := lowerSourceAs(t, string(source), ".ts")
		if err != nil {
			t.Fatal(err)
		}
		spreads, routed := 0, 0
		check := func(node any) bool {
			if literal, ok := node.(ir.ObjectLiteral); ok && literal.Spread != nil {
				spreads++
				names := []string{}
				for _, field := range literal.Fields {
					names = append(names, field.Name)
				}
				t.Logf("probe: spread literal %q SpreadWith=%v NoReuse=%v SpreadSite=%d Empty=%d fields=%v", literal.SpreadReadiness, literal.SpreadWith, literal.NoReuse, literal.SpreadSite, len(literal.Empty), names)
				if literal.SpreadWith {
					routed++
				}
			}
			return true
		}
		walk(program.Main, check)
		for _, function := range program.Functions {
			walk(function.Body, check)
		}
		if spreads != 1 || routed != 1 {
			t.Fatalf("want one spread literal, SpreadWith; got %d spreads, %d SpreadWith", spreads, routed)
		}
	})
	t.Run("a", func(t *testing.T) {
		t.Parallel()
		_, err := lowerSourceAs(t, string(source), ".a")
		t.Logf("probe: .a twin: %v", err)
	})
}
