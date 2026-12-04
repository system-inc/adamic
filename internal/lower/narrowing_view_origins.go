package lower

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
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
//
// tags is the tag each read's value is tested for as it lowers (narrowingTagOf), nil where the narrowed members
// have none to test, and unchecked each read some lowering of which wasn't tested (narrowingTagCheck).
type narrowingViewOrigins struct {
	keys      map[*ast.Node][]narrowedCheckedViewKey
	slots     map[narrowedCheckedViewKey]int
	sites     map[narrowedCheckedViewKey][]*ast.Node
	lowered   map[*ast.Node]bool
	tags      map[*ast.Node]*narrowingTag
	unchecked map[*ast.Node]bool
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
	origins.unchecked = map[*ast.Node]bool{}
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
	read = narrowingRead(read)
	l.narrowingOrigins.made()
	if slices.Contains(l.narrowingOrigins.keys[read], key) {
		return
	}
	l.narrowingOrigins.keys[read] = append(l.narrowingOrigins.keys[read], key)
	l.narrowingOrigins.sites[key] = append(l.narrowingOrigins.sites[key], read)
	if l.narrowingOrigins.lowered[read] {
		// What it lowered to before was tested for another tag, if for one, and is in the program as it was.
		l.narrowingOrigins.unchecked[read] = true
	}
	delete(l.narrowingOrigins.lowered, read)
}

// narrowingRead is the node that lowers for read, the node narrowedCheckedViews was given: a property's name, which
// the swing gives, is read as its access (enumTagUnproven's reference).
func narrowingRead(read *ast.Node) *ast.Node {
	if parent := read.Parent; parent != nil && parent.Kind == ast.KindPropertyAccessExpression && parent.AsPropertyAccessExpression().Name() == read {
		return parent
	}
	return read
}

// narrowingTag is the tag a narrowing site's value is tested for where it lowers (Adamic's ruling on #ga8cxre): the
// field and the literals of the members it was narrowed to.
type narrowingTag struct {
	field    string
	literals []*checker.Type
}

// narrowingSiteTag keeps the tag read's value is tested for, read being narrowed from declared to observed. A read
// narrowed again to another tag keeps none, failing closed.
func (l *lowering) narrowingSiteTag(read *ast.Node, declared, observed *checker.Type) {
	read = narrowingRead(read)
	l.narrowingOrigins.made()
	tag := l.narrowingTagOf(declared, observed)
	if kept, known := l.narrowingOrigins.tags[read]; known && !narrowingTagsEqual(kept, tag) {
		tag = nil
	}
	l.narrowingOrigins.tags[read] = tag
}

// narrowingTagOf is the tag that tells the members observed holds from every other member of declared, or nil where
// there's none. It's a field each member of observed holds as one literal (fieldLiteral), and every other member
// of declared holds as a literal none of them holds. A member that isn't an object, a nullish one among them, or
// one whose field isn't a literal leaves no tag: a value held as it could carry any value there, so a test of the
// field couldn't tell it from the narrowed members. The literals are all strings, all numbers (an enum's members
// among them) or all booleans, as a cast's tag test compares them.
func (l *lowering) narrowingTagOf(declared, observed *checker.Type) *narrowingTag {
	members := []*checker.Type{observed}
	if observed.Flags()&checker.TypeFlagsUnion != 0 {
		members = observed.Types()
	}
	narrowed := map[*checker.Type]bool{}
	for _, member := range members {
		if member.Flags()&checker.TypeFlagsObject == 0 {
			return nil
		}
		narrowed[member] = true
	}
	others := []*checker.Type{declared}
	if declared.Flags()&checker.TypeFlagsUnion != 0 {
		others = declared.Types()
	}
	others = slices.DeleteFunc(slices.Clone(others), func(other *checker.Type) bool { return narrowed[other] })
	for _, property := range l.checker.GetPropertiesOfType(members[0]) {
		tag := &narrowingTag{field: property.Name}
		flags := checker.TypeFlags(0)
		for _, member := range members {
			literal := l.fieldLiteral(member, property.Name)
			if literal == nil {
				tag = nil
				break
			}
			kind := literal.Flags() & (checker.TypeFlagsStringLiteral | checker.TypeFlagsNumberLiteral | checker.TypeFlagsBooleanLiteral)
			if flags != 0 && kind != flags {
				tag = nil
				break
			}
			flags = kind
			if !slices.Contains(tag.literals, literal) {
				tag.literals = append(tag.literals, literal)
			}
		}
		for _, other := range others {
			if tag == nil {
				break
			}
			if other.Flags()&checker.TypeFlagsObject == 0 {
				return nil
			}
			if literal := l.fieldLiteral(other, property.Name); literal == nil || slices.Contains(tag.literals, literal) {
				tag = nil
			}
		}
		if tag != nil {
			return tag
		}
	}
	return nil
}

// narrowingTagsEqual is whether two tags test the same field for the same literals.
func narrowingTagsEqual(one, other *narrowingTag) bool {
	if one == nil || other == nil {
		return one == other
	}
	return one.field == other.field && slices.Equal(one.literals, other.literals)
}

// narrowingTagCheck is value, what read lowered to, tested for read's tag as a cast's tag test is (ir.CheckedCast):
// the field read through its checked read, compared with each literal, and a stop with exit 70 on a mismatch, so a
// stale arm stops at the read before any field of it is read. Every reader of read's value reads the cast, which
// is the same object. A read with no tag, or whose value isn't an object, is given back as it is and marked
// unchecked.
func (l *lowering) narrowingTagCheck(read *ast.Node, value ir.Expression) ir.Expression {
	tag := l.narrowingOrigins.tags[read]
	if tag == nil || value.Type() != ir.Object {
		l.narrowingOrigins.unchecked[read] = true
		return value
	}
	var expected []string
	cast := ir.CheckedCast{Value: value, Field: tag.field, CheckedFields: true}
	for _, literal := range tag.literals {
		allowed, fieldType, constant := l.literalConstant(literal)
		if !constant {
			l.narrowingOrigins.unchecked[read] = true
			return value
		}
		cast.Allowed = append(cast.Allowed, allowed)
		cast.FieldType = fieldType
		expected = append(expected, l.checker.TypeToString(literal))
	}
	cast.Message = "narrowing failed: this " + sourceExpression(read) + "'s " + tag.field + " is not " + strings.Join(expected, " or ")
	return cast
}

// tagChecked is whether key's view has a read and every one of its reads lowered tested for its tag
// (narrowingTagCheck), so no value reaches the view's member without its tag having been read there.
func (origins *narrowingViewOrigins) tagChecked(key narrowedCheckedViewKey) bool {
	reads := origins.sites[key]
	if len(reads) == 0 {
		return false
	}
	for _, read := range reads {
		if !origins.lowered[read] || origins.tags[read] == nil || origins.unchecked[read] {
			return false
		}
	}
	return true
}

// narrowingOrigin adds value, what read lowered to, as an origin of each view read was recorded for that has a
// slot, and marks read lowered. A read lowered more than once, a generic's body in each instance, adds a value
// each time.
func (l *lowering) narrowingOrigin(read *ast.Node, value ir.Expression) {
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
