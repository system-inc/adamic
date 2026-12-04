package lower

import (
	"path/filepath"
	"slices"
	"sync"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
)

// narrowingViewOrigins is where each narrowing view's value enters it (Adamic's ruling on #ga8cxre). A view
// narrowedCheckedViews registers is given no value, so its ViewOrigins slot holds nil, whose reach is Unknown,
// and one such view anywhere would make every aggregate a readonly array view could reach demanded, a plain
// local array pushed and sliced among them. Its value enters at each read the floor or the swing sent through
// it, so each such read's lowered value is its origin, as a cast's value is a cast's. keys is each read's
// views, slots each view's ViewOrigins slot, sites each view's reads, and lowered each read that has lowered
// (narrowingOrigin). A view whose every read has lowered is resolved: its nil gives way to the values those
// reads lowered to (viewOrigins). A view with a read that never lowered keeps its nil, Unknown, failing closed.
type narrowingViewOrigins struct {
	keys    map[*ast.Node][]narrowedCheckedViewKey
	slots   map[narrowedCheckedViewKey]int
	sites   map[narrowedCheckedViewKey][]*ast.Node
	lowered map[*ast.Node]bool
}

// made gives origins its maps, once.
func (origins *narrowingViewOrigins) made() {
	if origins.keys != nil {
		return
	}
	origins.keys = map[*ast.Node][]narrowedCheckedViewKey{}
	origins.slots = map[narrowedCheckedViewKey]int{}
	origins.sites = map[narrowedCheckedViewKey][]*ast.Node{}
	origins.lowered = map[*ast.Node]bool{}
}

// narrowingSlot keeps slot as the ViewOrigins slot of key's view, which view just registered.
func (l *lowering) narrowingSlot(key narrowedCheckedViewKey, slot int) {
	l.narrowingOrigins.made()
	l.narrowingOrigins.slots[key] = slot
}

// narrowingSite records read, the node narrowedCheckedViews was given, as a read of key's view. A property's name,
// which the swing gives, is read as its access, the node that lowers (enumTagUnproven's reference). A read that
// lowered before it named this view gave the view no value, so it counts as lowered again only once it lowers again.
func (l *lowering) narrowingSite(read *ast.Node, key narrowedCheckedViewKey) {
	if parent := read.Parent; parent != nil && parent.Kind == ast.KindPropertyAccessExpression && parent.AsPropertyAccessExpression().Name() == read {
		read = parent
	}
	l.narrowingOrigins.made()
	if slices.Contains(l.narrowingOrigins.keys[read], key) {
		return
	}
	l.narrowingOrigins.keys[read] = append(l.narrowingOrigins.keys[read], key)
	l.narrowingOrigins.sites[key] = append(l.narrowingOrigins.sites[key], read)
	delete(l.narrowingOrigins.lowered, read)
}

// narrowingOrigin adds value, what read lowered to, as an origin of each view read was recorded for that has a
// slot, and marks read lowered. A read lowered more than once, a generic's body in each instance, adds a value
// each time.
func (l *lowering) narrowingOrigin(read *ast.Node, value ir.Expression) {
	if narrowingReadsLeftUnlowered != nil && l.entry != nil && narrowingReadsLeftUnlowered(l.entry) {
		return
	}
	for _, key := range l.narrowingOrigins.keys[read] {
		if slot, kept := l.narrowingOrigins.slots[key]; kept {
			l.result.ViewNarrowings = append(l.result.ViewNarrowings, ir.ViewNarrowing{Origin: slot, Value: value})
		}
	}
	l.narrowingOrigins.lowered[read] = true
}

// viewWindow is where a proof's views begin (castRoad): the lengths of ViewOrigins, ViewNarrowings and
// contractGetters before it. A proof's view is no view, so closeViewWindow takes back everything past them.
type viewWindow struct {
	origins, narrowings, getters int
}

// openViewWindow is a window starting here.
func (l *lowering) openViewWindow() viewWindow {
	return viewWindow{origins: len(l.result.ViewOrigins), narrowings: len(l.result.ViewNarrowings), getters: len(l.contractGetters)}
}

// closeViewWindow takes back every view origin, narrowing value and contract getter the window added, and every
// narrowing view whose slot it held. A slot index outlives its nil once ViewOrigins is cut, and the next view
// appended there, often another nil, would be read as that view's resolved slot, its nil dropped and its reach
// read empty (Adamic's must on #ga8cxre). So such a view keeps no slot, no sites and no done mark: a later read
// over its pair registers it afresh, with a nil of its own.
func (l *lowering) closeViewWindow(window viewWindow) {
	l.result.ViewOrigins = l.result.ViewOrigins[:window.origins]
	l.result.ViewNarrowings = l.result.ViewNarrowings[:window.narrowings]
	l.contractGetters = l.contractGetters[:window.getters]
	for key, slot := range l.narrowingOrigins.slots {
		if slot < window.origins {
			continue
		}
		for _, read := range l.narrowingOrigins.sites[key] {
			l.narrowingOrigins.keys[read] = slices.DeleteFunc(l.narrowingOrigins.keys[read], func(other narrowedCheckedViewKey) bool { return other == key })
			if len(l.narrowingOrigins.keys[read]) == 0 {
				delete(l.narrowingOrigins.keys, read)
			}
		}
		delete(l.narrowingOrigins.slots, key)
		delete(l.narrowingOrigins.sites, key)
		delete(l.narrowedCheckedViewsDone, key)
	}
}

// allResolved is whether every narrowing view's every read has lowered, so each such view's value is in
// ViewNarrowings, where confinement reads the locals a view holds (Language's must on #ga8cxre). A view with reads and
// no slot, which narrowedCheckedViews leaves when the origin it registered isn't its own nil, is unresolved too: its
// reads give no value, since narrowingOrigin gives values only through a slot (Language's second must).
func (origins *narrowingViewOrigins) allResolved() bool {
	for _, resolved := range origins.resolved() {
		if !resolved {
			return false
		}
	}
	for key := range origins.sites {
		if _, kept := origins.slots[key]; !kept {
			return false
		}
	}
	return true
}

// resolved is each narrowing view's slot whose every read has lowered.
func (origins *narrowingViewOrigins) resolved() map[int]bool {
	resolved := map[int]bool{}
	for key, slot := range origins.slots {
		resolved[slot] = len(origins.sites[key]) != 0 && !slices.ContainsFunc(origins.sites[key], func(read *ast.Node) bool { return !origins.lowered[read] })
	}
	return resolved
}

// viewOrigins is where program's views' values enter them, for the passes that ask what a view reaches: ViewOrigins
// without the nil of each resolved narrowing view, and the values its reads lowered to (ViewNarrowings), less every
// slot in [skipStart, skipEnd) and the values given for it, as a cast leaves out the views it makes itself.
func (l *lowering) viewOrigins(program *ir.Program, skipStart, skipEnd int) []ir.Expression {
	resolved := l.narrowingOrigins.resolved()
	l.noteNarrowingViewOrigins(program, resolved)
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

// narrowingReadsLeftUnlowered, when a test sets it, names the programs whose narrowing reads give their views no
// value and no lowered mark, as a read some road other than expression lowered would: every narrowing view of such
// a program stays unresolved (Language's must on #ga8cxre). No live program is known to lower a read that way, so a
// test stands one in. Production leaves it nil.
var narrowingReadsLeftUnlowered func(*ast.SourceFile) bool

// narrowingViewOriginsJudged, when a test sets it, records each lowering's narrowing views as viewOrigins last judged
// them, keyed by the entry file's directory, as narrowedArmViewSites records the floor's sites. A view with a read
// that never lowered stays Unknown, which a program's output shows only where an array it holds is read, so a test
// pins that every read the floor sends through a view lowers and gives the view its value. Production leaves it nil.
var narrowingViewOriginsJudged *narrowingViewOriginsRecord

type narrowingViewOriginsRecord struct {
	mutex  sync.Mutex
	judged map[string]narrowingViewOriginsJudgment
}

// narrowingViewOriginsJudgment is one lowering's narrowing views as viewOrigins judged them: how many reads and
// views with a slot there were, the reads not lowered, the views not resolved, and the resolved views no value was
// given for.
type narrowingViewOriginsJudgment struct {
	reads, unlowered, views, unresolved, valueless int
}

// noteNarrowingViewOrigins records program's narrowing views in narrowingViewOriginsJudged, where a test set it.
func (l *lowering) noteNarrowingViewOrigins(program *ir.Program, resolved map[int]bool) {
	if narrowingViewOriginsJudged == nil || l.entry == nil {
		return
	}
	var judgment narrowingViewOriginsJudgment
	for read := range l.narrowingOrigins.keys {
		judgment.reads++
		if !l.narrowingOrigins.lowered[read] {
			judgment.unlowered++
		}
	}
	valued := map[int]bool{}
	for _, narrowing := range program.ViewNarrowings {
		valued[narrowing.Origin] = true
	}
	for _, slot := range l.narrowingOrigins.slots {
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
	narrowingViewOriginsJudged.judged[filepath.Dir(l.program.FileName(l.entry))] = judgment
}
