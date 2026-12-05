package lower

import (
	"path/filepath"
	"slices"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
)

// narrowingSlot keeps slot as the ViewOrigins slot of key's view, which view just registered.
func (lowering *lowering) narrowingSlot(key narrowedCheckedViewKey, slot int) {
	lowering.narrowingOrigins.made()
	lowering.narrowingOrigins.slots[key] = slot
}

// narrowingSite records read, the node narrowedCheckedViews was given, as a read of key's view. A property's name,
// which the swing gives, is read as its access, the node that lowers (enumTagUnproven's reference): site is the node
// recorded. A read that lowered before it named this view gave the view no value, so it counts as lowered again only
// once it lowers again.
func (lowering *lowering) narrowingSite(read *ast.Node, key narrowedCheckedViewKey) {
	site := read
	if parent := read.Parent; parent != nil &&
		parent.Kind == ast.KindPropertyAccessExpression &&
		parent.AsPropertyAccessExpression().Name() == read {
		site = parent
	}
	lowering.narrowingOrigins.made()
	if slices.Contains(lowering.narrowingOrigins.keys[site], key) {
		return
	}
	lowering.narrowingOrigins.keys[site] = append(lowering.narrowingOrigins.keys[site], key)
	lowering.narrowingOrigins.sites[key] = append(lowering.narrowingOrigins.sites[key], site)
	delete(lowering.narrowingOrigins.lowered, site)
}

// narrowingOrigin adds value, what read lowered to, as an origin of each view read was recorded for that has a
// slot, and marks read lowered. A read lowered more than once, a generic's body in each instance, adds a value
// each time.
func (lowering *lowering) narrowingOrigin(read *ast.Node, value ir.Expression) {
	if narrowingReadsLeftUnlowered != nil && lowering.entry != nil && narrowingReadsLeftUnlowered(lowering.entry) {
		return
	}
	for _, key := range lowering.narrowingOrigins.keys[read] {
		if slot, kept := lowering.narrowingOrigins.slots[key]; kept {
			lowering.result.ViewNarrowings = append(
				lowering.result.ViewNarrowings,
				ir.ViewNarrowing{Origin: slot, Value: value},
			)
		}
	}
	lowering.narrowingOrigins.lowered[read] = true
}

// openViewWindow is a window starting here.
func (lowering *lowering) openViewWindow() viewWindow {
	return viewWindow{
		origins:    len(lowering.result.ViewOrigins),
		narrowings: len(lowering.result.ViewNarrowings),
		getters:    len(lowering.contractGetters),
	}
}

// closeViewWindow takes back every view origin, narrowing value and contract getter the window added, and every
// narrowing view whose slot it held. A slot index outlives its nil once ViewOrigins is cut, and the next view
// appended there, often another nil, would be read as that view's resolved slot, its nil dropped and its reach
// read empty (Adamic's must on #ga8cxre). So such a view keeps no slot, no sites and no done mark: a later read
// over its pair registers it afresh, with a nil of its own.
func (lowering *lowering) closeViewWindow(window viewWindow) {
	lowering.result.ViewOrigins = lowering.result.ViewOrigins[:window.origins]
	lowering.result.ViewNarrowings = lowering.result.ViewNarrowings[:window.narrowings]
	lowering.contractGetters = lowering.contractGetters[:window.getters]
	for key, slot := range lowering.narrowingOrigins.slots {
		if slot < window.origins {
			continue
		}
		for _, read := range lowering.narrowingOrigins.sites[key] {
			lowering.narrowingOrigins.keys[read] = slices.DeleteFunc(
				lowering.narrowingOrigins.keys[read],
				func(other narrowedCheckedViewKey) bool { return other == key },
			)
			if len(lowering.narrowingOrigins.keys[read]) == 0 {
				delete(lowering.narrowingOrigins.keys, read)
			}
		}
		delete(lowering.narrowingOrigins.slots, key)
		delete(lowering.narrowingOrigins.sites, key)
		delete(lowering.narrowedCheckedViewsDone, key)
	}
}

// viewOrigins is where program's views' values enter them, for the passes that ask what a view reaches: ViewOrigins
// without the nil of each resolved narrowing view, and the values its reads lowered to (ViewNarrowings), less every
// slot in [skipStart, skipEnd) and the values given for it, as a cast leaves out the views it makes itself.
func (lowering *lowering) viewOrigins(program *ir.Program, skipStart, skipEnd int) []ir.Expression {
	resolved := lowering.narrowingOrigins.resolved()
	lowering.noteNarrowingViewOrigins(program, resolved)
	skipped := func(slot int) bool { return slot >= skipStart && slot < skipEnd }
	var origins []ir.Expression
	for slot, origin := range program.ViewOrigins {
		if !skipped(slot) && (origin != nil || !resolved[slot]) {
			origins = append(origins, origin)
		}
	}
	for _, narrowing := range program.ViewNarrowings {
		if !skipped(narrowing.Origin) && resolved[narrowing.Origin] {
			origins = append(origins, narrowing.Value)
		}
	}
	return origins
}

// noteNarrowingViewOrigins records program's narrowing views in narrowingViewOriginsJudged, where a test set it.
func (lowering *lowering) noteNarrowingViewOrigins(program *ir.Program, resolved map[int]bool) {
	if narrowingViewOriginsJudged == nil || lowering.entry == nil {
		return
	}
	var judgment narrowingViewOriginsJudgment
	for read := range lowering.narrowingOrigins.keys {
		judgment.reads++
		if !lowering.narrowingOrigins.lowered[read] {
			judgment.unlowered++
		}
	}
	valued := map[int]bool{}
	for _, narrowing := range program.ViewNarrowings {
		valued[narrowing.Origin] = true
	}
	for _, slot := range lowering.narrowingOrigins.slots {
		judgment.views++
		switch {
		case !resolved[slot]:
			judgment.unresolved++
		case !valued[slot]:
			judgment.valueless++
		}
	}
	narrowingViewOriginsJudged.mutex.Lock()
	defer narrowingViewOriginsJudged.mutex.Unlock()
	if narrowingViewOriginsJudged.judged == nil {
		narrowingViewOriginsJudged.judged = map[string]narrowingViewOriginsJudgment{}
	}
	narrowingViewOriginsJudged.judged[filepath.Dir(lowering.program.FileName(lowering.entry))] = judgment
}
