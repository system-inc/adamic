package lower

import (
	"slices"
	"sync"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// narrowingViewOrigins is where each narrowing view's value enters it (Adamic's ruling on #ga8cxre). A view
// narrowedCheckedViews registers is given no value, so its ViewOrigins slot holds nil, whose reach is Unknown,
// and one such view anywhere would make every aggregate a readonly array view could reach demanded, a plain
// local array pushed and sliced among them. Its value enters at each read the floor or the swing sent through
// it, so each such read's lowered value is its origin, as a cast's value is a cast's. keys is each read's
// views, slots each view's ViewOrigins slot, sites each view's reads, and lowered each read that has lowered
// (narrowingOrigin). A view whose every read has lowered is resolved: its nil gives way to the values those
// reads lowered to (viewOrigins). A view with a read that never lowered keeps its nil, Unknown, failing closed.
//
// A narrowing by a literal tag registers no view: tags is each such read's tag (narrowingTagOf), which its value
// is tested for as it lowers (narrowingTagCheck), and tested each such read that was.
type narrowingViewOrigins struct {
	keys    map[*ast.Node][]narrowedCheckedViewKey
	slots   map[narrowedCheckedViewKey]int
	sites   map[narrowedCheckedViewKey][]*ast.Node
	lowered map[*ast.Node]bool
	tags    map[*ast.Node]*narrowingTag
	tested  map[*ast.Node]bool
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
	origins.tags = map[*ast.Node]*narrowingTag{}
	origins.tested = map[*ast.Node]bool{}
}

// narrowingRead is the node that lowers for read, the node narrowedCheckedViews was given: a property's name, which
// the swing gives, is read as its access (enumTagUnproven's reference).
func narrowingRead(read *ast.Node) *ast.Node {
	if parent := read.Parent; parent != nil &&
		parent.Kind == ast.KindPropertyAccessExpression &&
		parent.AsPropertyAccessExpression().Name() == read {
		return parent
	}
	return read
}

// narrowingTag is what a narrowing by a literal tag tests its read's value for, in place of a view (Adamic's ruling
// on #ga8cxre): the field, the literals of the members the read was narrowed to, and whether the field may be read
// plainly, every member of the declared union storing it at the one representation the literals have.
type narrowingTag struct {
	field    string
	literals []*checker.Type
	plain    bool
}

// narrowingTwoWays is the stop for a read narrowed both by a literal tag and another way, whose one test can't
// stand for both.
const narrowingTwoWays = "a narrowed read tested for one tag and narrowed another way too"

// viewWindow is where a proof's views begin (castRoad): the lengths of ViewOrigins, ViewNarrowings and
// contractGetters before it. A proof's view is no view, so closeViewWindow takes back everything past them.
type viewWindow struct {
	origins, narrowings, getters int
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
		resolved[slot] = len(origins.sites[key]) != 0 &&
			!slices.ContainsFunc(origins.sites[key], func(read *ast.Node) bool { return !origins.lowered[read] })
	}
	return resolved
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
