package lower

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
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
	site := narrowingRead(read)
	lowering.narrowingOrigins.made()
	if slices.Contains(lowering.narrowingOrigins.keys[site], key) {
		return
	}
	lowering.narrowingOrigins.keys[site] = append(lowering.narrowingOrigins.keys[site], key)
	lowering.narrowingOrigins.sites[key] = append(lowering.narrowingOrigins.sites[key], site)
	delete(lowering.narrowingOrigins.lowered, site)
}

// narrowingTagOf is the tag that tells the members observed holds from every other member of declared, or nil where
// there's none, and the narrowing keeps its views. It's a field every member of observed holds as one literal
// (fieldLiteral), the literals all strings, all numbers (an enum's members among them) or all booleans, as a tag
// cast compares them, and that every other member of declared holds as a literal none of them holds, so a value of
// any other member fails the test. A member that isn't an object, a nullish one among them, or whose field isn't a
// literal, as an open enum's swing member's whole enum isn't, leaves no tag: a value held as it could carry any
// value there. So does a field some member holds as a getter.
func (lowering *lowering) narrowingTagOf(declared, observed *checker.Type) *narrowingTag {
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
	for _, property := range lowering.checker.GetPropertiesOfType(members[0]) {
		tag := &narrowingTag{field: property.Name(), plain: true}
		kind := checker.TypeFlags(0)
		for _, member := range members {
			literal := lowering.fieldLiteral(member, property.Name())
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
			literal := lowering.fieldLiteral(other, property.Name())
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
			if field := lowering.checker.GetPropertyOfType(member, tag.field); field == nil ||
				field.Flags()&ast.SymbolFlagsAccessor != 0 {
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
func (lowering *lowering) narrowingSiteTag(read *ast.Node, tag *narrowingTag) error {
	site := narrowingRead(read)
	lowering.narrowingOrigins.made()
	kept, known := lowering.narrowingOrigins.tags[site]
	if _, viewed := lowering.narrowingOrigins.keys[site]; viewed ||
		known && (kept.field != tag.field || !slices.Equal(kept.literals, tag.literals)) {
		return lowering.notYet(read, narrowingTwoWays)
	}
	lowering.narrowingOrigins.tags[site] = tag
	return nil
}

// narrowingTagCheck is value, what read lowered to, tested for read's tag as a tag cast tests its operand
// (ir.CheckedCast): the field read, plainly where every member stores it alike and through its checked read
// otherwise, compared with each literal, and a stop with exit 70 on a mismatch, so a stale arm stops at the read
// before any field of it is read. Only the value read hands its reader is the cast: what's inside it is read's own
// lowered value, a binding's ir.Read of its local, so every pass that reads the local by its own shape still finds
// it. A value that isn't an object can't be tested, and no view stands in for the test, so it stops.
func (lowering *lowering) narrowingTagCheck(read *ast.Node, value ir.Expression) (ir.Expression, error) {
	tag := lowering.narrowingOrigins.tags[read]
	if value.Type() != ir.Object {
		return nil, lowering.notYet(read, "a narrowed read whose value isn't an object, so its tag can't be tested")
	}
	cast := ir.CheckedCast{Value: value, Field: tag.field, CheckedFields: !tag.plain}
	var expected []string
	for _, literal := range tag.literals {
		allowed, fieldType, constant := lowering.literalConstant(literal)
		if !constant {
			return nil, lowering.notYet(
				read,
				"a narrowed read whose tag "+lowering.checker.TypeToString(literal)+" isn't a constant",
			)
		}
		cast.Allowed = append(cast.Allowed, allowed)
		cast.FieldType = fieldType
		// A string is written as the program writes one, 'List'; an enum's member by its name, Kind.A.
		words := lowering.checker.TypeToString(literal)
		if text, isText := literal.AsLiteralType().Value().(string); isText &&
			literal.Flags()&checker.TypeFlagsEnumLiteral == 0 {
			words = "'" + text + "'"
		}
		expected = append(expected, words)
	}
	cast.Message = "narrowing failed: " + sourceExpression(read) + " is no longer " + tag.field + " " +
		strings.Join(expected, " or ")
	lowering.narrowingOrigins.tested[read] = true
	return cast, nil
}

// checkNarrowingTagsTested stops where a read narrowed by a literal tag never lowered through expression, so never
// had its value tested: no view stands in for the test, so a read lowered by another road would be read unchecked.
func (lowering *lowering) checkNarrowingTagsTested() error {
	var untested []*ast.Node
	for read := range lowering.narrowingOrigins.tags {
		if !lowering.narrowingOrigins.tested[read] {
			untested = append(untested, read)
		}
	}
	if len(untested) == 0 {
		return nil
	}
	slices.SortFunc(untested, func(one, other *ast.Node) int {
		return strings.Compare(lowering.program.Where(one), lowering.program.Where(other))
	})
	return lowering.notYet(untested[0], "a narrowed read whose tag test never lowered")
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
