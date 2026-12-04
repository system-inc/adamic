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

// narrowingTagOf is the tag that tells the members observed holds from every other member of declared, or nil where
// there's none, and the narrowing keeps its views. It's a field every member of observed holds as one literal
// (fieldLiteral), the literals all strings, all numbers (an enum's members among them) or all booleans, as a tag
// cast compares them, and that every other member of declared holds as a literal none of them holds, so a value of
// any other member fails the test. A member that isn't an object, a nullish one among them, or whose field isn't a
// literal, as an open enum's swing member's whole enum isn't, leaves no tag: a value held as it could carry any
// value there. So does a field some member holds as a getter.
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
	if len(others) == 0 {
		return nil
	}
	literalKinds := checker.TypeFlagsStringLiteral | checker.TypeFlagsNumberLiteral | checker.TypeFlagsBooleanLiteral
	for _, property := range l.checker.GetPropertiesOfType(members[0]) {
		tag := &narrowingTag{field: property.Name, plain: true}
		kind := checker.TypeFlags(0)
		for _, member := range members {
			literal := l.fieldLiteral(member, property.Name)
			if literal == nil || kind != 0 && literal.Flags()&literalKinds != kind {
				tag = nil
				break
			}
			kind = literal.Flags() & literalKinds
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
			literal := l.fieldLiteral(other, property.Name)
			if literal == nil || slices.Contains(tag.literals, literal) {
				tag = nil
				break
			}
			tag.plain = tag.plain && literal.Flags()&literalKinds == kind
		}
		// A getter answers each read itself, from no slot a test could read, so a field one member holds as a getter
		// is no tag: the narrowing keeps its views, which refuse the getter as they did. A class's instance may hold
		// the field other than in a plain slot, so its read is the checked one.
		for _, member := range append(slices.Clone(members), others...) {
			if tag == nil {
				break
			}
			if field := l.checker.GetPropertyOfType(member, tag.field); field == nil || field.Flags&ast.SymbolFlagsAccessor != 0 {
				tag = nil
			} else if isClassInstance(member) {
				tag.plain = false
			}
		}
		if tag != nil {
			return tag
		}
	}
	return nil
}

// narrowingSiteTag keeps tag as what read's value is tested for, in place of the views narrowedCheckedViews would
// register. A read already given another tag, or views, stops, failing closed: one test can't stand for both.
func (l *lowering) narrowingSiteTag(read *ast.Node, tag *narrowingTag) error {
	site := narrowingRead(read)
	l.narrowingOrigins.made()
	kept, known := l.narrowingOrigins.tags[site]
	if _, viewed := l.narrowingOrigins.keys[site]; viewed || known && (kept.field != tag.field || !slices.Equal(kept.literals, tag.literals)) {
		return l.notYet(read, narrowingTwoWays)
	}
	l.narrowingOrigins.tags[site] = tag
	return nil
}

// narrowingTagCheck is value, what read lowered to, tested for read's tag as a tag cast tests its operand
// (ir.CheckedCast): the field read, plainly where every member stores it alike and through its checked read
// otherwise, compared with each literal, and a stop with exit 70 on a mismatch, so a stale arm stops at the read
// before any field of it is read. Only the value read hands its reader is the cast: what's inside it is read's own
// lowered value, a binding's ir.Read of its local, so every pass that reads the local by its own shape still finds
// it. A value that isn't an object can't be tested, and no view stands in for the test, so it stops.
func (l *lowering) narrowingTagCheck(read *ast.Node, value ir.Expression) (ir.Expression, error) {
	tag := l.narrowingOrigins.tags[read]
	if value.Type() != ir.Object {
		return nil, l.notYet(read, "a narrowed read whose value isn't an object, so its tag can't be tested")
	}
	cast := ir.CheckedCast{Value: value, Field: tag.field, CheckedFields: !tag.plain}
	var expected []string
	for _, literal := range tag.literals {
		allowed, fieldType, constant := l.literalConstant(literal)
		if !constant {
			return nil, l.notYet(read, "a narrowed read whose tag "+l.checker.TypeToString(literal)+" isn't a constant")
		}
		cast.Allowed = append(cast.Allowed, allowed)
		cast.FieldType = fieldType
		// A string is written as the program writes one, 'List'; an enum's member by its name, Kind.A.
		words := l.checker.TypeToString(literal)
		if text, isText := literal.AsLiteralType().Value().(string); isText && literal.Flags()&checker.TypeFlagsEnumLiteral == 0 {
			words = "'" + text + "'"
		}
		expected = append(expected, words)
	}
	cast.Message = "narrowing failed: " + sourceExpression(read) + " is no longer " + tag.field + " " + strings.Join(expected, " or ")
	l.narrowingOrigins.tested[read] = true
	return cast, nil
}

// checkNarrowingTagsTested stops where a read narrowed by a literal tag never lowered through expression, so never
// had its value tested: no view stands in for the test, so a read lowered by another road would be read unchecked.
func (l *lowering) checkNarrowingTagsTested() error {
	var untested []*ast.Node
	for read := range l.narrowingOrigins.tags {
		if !l.narrowingOrigins.tested[read] {
			untested = append(untested, read)
		}
	}
	if len(untested) == 0 {
		return nil
	}
	slices.SortFunc(untested, func(one, other *ast.Node) int { return strings.Compare(l.program.Where(one), l.program.Where(other)) })
	return l.notYet(untested[0], "a narrowed read whose tag test never lowered")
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
