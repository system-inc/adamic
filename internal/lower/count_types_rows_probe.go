package lower

// A probe, never for main (#wavembw, wall 10 head 2's shrunk rows): while countTypeRowsProbeWhole is set,
// countTypeTargets hands it the rows the whole matrix gives, before the reach cut, so a test can name what the cut
// dropped.

import (
	"maps"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// countTypeRowsProbeWhole, set only by the rows probe test, is handed each run's whole rows.
var countTypeRowsProbeWhole atomic.Pointer[func(map[int][]int)]

// countTypeRowsProbe hands the probe the whole rows, when it's set, and leaves no row behind.
func (l *lowering) countTypeRowsProbe(types map[int]*checker.Type) {
	whole := countTypeRowsProbeWhole.Load()
	if whole == nil {
		return
	}
	if err := l.countTypeRows(types, nil); err == nil {
		(*whole)(maps.Clone(l.result.FunctionTypeTargets))
	}
	l.result.FunctionTypeTargets = nil
}
