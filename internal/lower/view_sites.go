package lower

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/internal/ir"
)

// view judged every property access of the program at every cast into a checked view, walking every node
// of every module each time, so lowering cost casts times program size: tsc's 1,700 such casts over 79
// files spent about 51 s of the census's 183 s of unit time there (#q1hyhzc). An access's answer,
// checkedViewReceiverField, reads only the CheckedFields keys with its name, a view member's "id:name" or
// a record's bare name, and PlainReceivers for its id, which plainReceiver decides at the id's first ask
// and never again. So it changes only when a key of its name is added, and a true answer stays true as
// keys only grow. The walk now runs over an index of the program's accesses built once, and asks again
// only the accesses whose name gained a key since view last judged them (viewWalkIndexed).

// viewSiteIndex is every property access, every element access a write targets (judgeViewKeyedWrite,
// #13p3y0c) and every named getter of a program's modules, each in the preorder view's walk visits
// them: ForEachChild over each module node, in module order. It's a function of the program alone, so
// one serves every lowering of a latent run (stage3/census/latent's statecopy shares it); modules is
// the order it was built from, and a different one builds it again.
type viewSiteIndex struct {
	modules  []*ast.SourceFile
	accesses []*ast.Node
	getters  []*ast.Node
}

// viewSiteIndexBuilds, when a test sets it, counts the site indexes built, so a pin holds view to one
// build however many casts a program makes. It's nil outside that test.
var viewSiteIndexBuilds atomic.Pointer[atomic.Int64]

// viewWalkCompare, set only by tests, runs viewWalkWhole beside every indexed walk and panics where the
// two disagree (viewWalkCompared). Tests that set it aren't parallel, and no parallel test runs beside a
// sequential one.
var viewWalkCompare atomic.Bool

// sites is the index for modules, built again when it was built from another order.
func (index *viewSiteIndex) sites(modules []*ast.SourceFile) *viewSiteIndex {
	if index.modules != nil && slices.Equal(index.modules, modules) {
		return index
	}
	index.modules, index.accesses, index.getters = modules, nil, nil
	// viewWalkWhole's recursion, without its stop, so the order is its order.
	var visit ast.Visitor
	visit = func(part *ast.Node) bool {
		if part.Kind == ast.KindPropertyAccessExpression ||
			(part.Kind == ast.KindElementAccessExpression && ast.IsAssignmentTarget(part)) {
			index.accesses = append(index.accesses, part)
		}
		if part.Kind == ast.KindGetAccessor && part.Name() != nil {
			index.getters = append(index.getters, part)
		}
		part.ForEachChild(visit)
		return false
	}
	for _, module := range modules {
		module.AsNode().ForEachChild(visit)
	}
	if counter := viewSiteIndexBuilds.Load(); counter != nil {
		counter.Add(1)
	}
	return index
}

// markCheckedField is the one place lowering adds a CheckedFields key, so viewWalkIndexed knows which
// names gained one: checkedFieldWrites counts each new key under the field name it checks. Only
// readiness writes past it, and only once lowering is done, where no view is made again.
// TestCheckedFieldsAreWrittenThroughMarkCheckedField holds every other write to it. RecordFree is
// whether the view registering it is one no record can be read through (viewRecordFree), false wherever
// that isn't known; it's kept for every registration of the key, a key already present included, since
// any one view a record may reach is enough to keep the key's reads stopped (checkRecordGuardedReads).
func (lowering *lowering) markCheckedField(key, name string, recordFree bool) {
	if lowering.result.CheckedFields == nil {
		lowering.result.CheckedFields = map[string]bool{}
	}
	if lowering.checkedFieldRecordFree == nil {
		lowering.checkedFieldRecordFree = map[string]bool{}
	}
	if _, seen := lowering.checkedFieldRecordFree[key]; !recordFree {
		lowering.checkedFieldRecordFree[key] = false
	} else if !seen {
		lowering.checkedFieldRecordFree[key] = true
	}
	if lowering.result.CheckedFields[key] {
		return
	}
	lowering.result.CheckedFields[key] = true
	if lowering.checkedFieldWrites == nil {
		lowering.checkedFieldWrites = map[string]int{}
	}
	lowering.checkedFieldWrites[name]++
}

// viewWalk judges every property access a view's checked fields reach, refusing the first that can't be
// checked, in preorder, and gives the getters named as its fields. A view made under a type mapper walks
// whole: concrete instantiates an access's receiver by the mapper in force, so an access can be asked
// under an id no view without it asks, and its answer isn't the one the index holds.
func (lowering *lowering) viewWalk(
	node *ast.Node,
	modules []*ast.SourceFile,
	fields map[string]bool,
) ([]*ast.Node, error) {
	if lowering.typeMapper != nil {
		return lowering.viewWalkWhole(modules, fields)
	}
	if viewWalkCompare.Load() {
		return lowering.viewWalkCompared(node, modules, fields)
	}
	return lowering.viewWalkIndexed(modules, fields)
}

// viewWalkIndexed is viewWalkWhole over the index. An access found checked is checked still, and its
// judgment, where one is kept (keepsViewJudgments), is read back rather than made again. An access
// whose name gained no key since its last judging can't have changed, so it's skipped, side effects
// included: its ids were asked then, and plainReceiver answers an id once. Any other access is asked as
// the whole walk asks it. A name's count is read at the call's start, so a key one access adds during
// the walk leaves its name to be asked again next call: an access before it in preorder, such as a
// rigid type parameter's whose constraint is the union another access registers, found unchecked here
// as the whole walk finds it, and checked from the next view on.
func (lowering *lowering) viewWalkIndexed(modules []*ast.SourceFile, fields map[string]bool) ([]*ast.Node, error) {
	if lowering.viewSites == nil {
		lowering.viewSites = &viewSiteIndex{}
	}
	index := lowering.viewSites.sites(modules)
	written := maps.Clone(lowering.checkedFieldWrites)
	// stale is each name met in this walk, true when its accesses are asked: never judged, or judged at
	// another count.
	stale := map[string]bool{}
	for _, part := range index.accesses {
		// A keyed write is asked every walk, as the whole walk asks it, in its place in preorder, so the
		// first refusal is the whole walk's.
		if part.Kind == ast.KindElementAccessExpression {
			if refused := lowering.judgeViewKeyedWrite(part); refused != nil {
				return nil, refused
			}
			continue
		}
		name := part.Name().Text()
		known := lowering.viewSiteTrue[part]
		if !known {
			asked, met := stale[name]
			if !met {
				seen, judged := lowering.viewSiteSeen[name]
				asked = !judged || seen != written[name]
				stale[name] = asked
			}
			if !asked {
				continue
			}
		}
		// A checked access's judgment is kept where keepsViewJudgments says it can't change, and read
		// back in its place, so its refusal stops the walk where judging it again would have (#715zjph).
		if known && lowering.keepsViewJudgments() {
			if refused, kept := lowering.viewSiteJudged[part]; kept {
				if refused != nil {
					return nil, refused
				}
				continue
			}
		}
		checked, refused := lowering.judgeViewAccess(part, known)
		if checked {
			lowering.markViewSiteTrue(part)
			if lowering.keepsViewJudgments() {
				lowering.keepViewSiteJudged(part, refused)
			}
		}
		// A refusal leaves viewSiteSeen as it was: the accesses after it weren't asked.
		if refused != nil {
			return nil, refused
		}
	}
	for name, asked := range stale {
		if asked {
			if lowering.viewSiteSeen == nil {
				lowering.viewSiteSeen = map[string]int{}
			}
			lowering.viewSiteSeen[name] = written[name]
		}
	}
	// A getter named as a contract field is judged by what can reach this view, once lowering is done
	// (refuseReachedContractGetters), never by its name alone (#c7w6j0y).
	var getters []*ast.Node
	for _, getter := range index.getters {
		if name, named := memberKeyText(getter); named && fields[name] {
			getters = append(getters, getter)
		}
	}
	return getters, nil
}

func (lowering *lowering) markViewSiteTrue(part *ast.Node) {
	if lowering.viewSiteTrue == nil {
		lowering.viewSiteTrue = map[*ast.Node]bool{}
	}
	lowering.viewSiteTrue[part] = true
}

// keepsViewJudgments is whether a checked access's judgment can be kept and read back for it. Every
// view's indexed walk judged each access already found checked again, and each judgment computes the
// representation of its receiver and its field, so lowering cost casts times accesses: 200 kind-union
// casts beside 2,000 writes lowered in 2.72 s (Loom job J-9bt4dja), and on tsc's entry census
// judgeViewAccess was 80 s of 1,413 s of CPU. A known access's judgment reads only its own types and, for a write,
// recordSourceSlotWrite, which finds a target it recorded and gives nil again. Two things can still move
// it. representation reads the substitution of the instantiation being lowered, so a judgment made
// under one substitution may differ under another, and none is kept or read while one is in force;
// outside an instantiation the answer reads only the access's own types. And once certifySourceSlots
// has judged the reads, recordSourceSlotWrite gives every write its stop, so nothing is kept or read
// after that either, though Lower makes no view then (#715zjph).
func (lowering *lowering) keepsViewJudgments() bool {
	return len(lowering.substitution) == 0 && !lowering.sourceSlotsJudged
}

func (lowering *lowering) keepViewSiteJudged(part *ast.Node, refused error) {
	if lowering.viewSiteJudged == nil {
		lowering.viewSiteJudged = map[*ast.Node]error{}
	}
	lowering.viewSiteJudged[part] = refused
}

// viewWalkState is what the whole walk can change and the indexed walk keeps, held apart so the
// comparison mode runs both from one state.
type viewWalkState struct {
	checkedFields      map[string]bool
	plainReceivers     ir.SortedMap[int, bool]
	plainAsked         map[int]bool
	viewTypes          map[int]*checker.Type
	checkedFieldWrites map[string]int
	viewSiteSeen       map[string]int
	viewSiteTrue       map[*ast.Node]bool
	viewSiteJudged     map[*ast.Node]error
	sourceSlotWrites   []sourceSlotWrite
}

func (lowering *lowering) viewWalkState() viewWalkState {
	return viewWalkState{
		checkedFields:      maps.Clone(lowering.result.CheckedFields),
		plainReceivers:     maps.Clone(lowering.result.PlainReceivers),
		plainAsked:         maps.Clone(lowering.plainAsked),
		viewTypes:          maps.Clone(lowering.viewTypes),
		checkedFieldWrites: maps.Clone(lowering.checkedFieldWrites),
		viewSiteSeen:       maps.Clone(lowering.viewSiteSeen),
		viewSiteTrue:       maps.Clone(lowering.viewSiteTrue),
		viewSiteJudged:     maps.Clone(lowering.viewSiteJudged),
		sourceSlotWrites:   slices.Clone(lowering.sourceSlotWrites),
	}
}

func (lowering *lowering) restoreViewWalkState(state viewWalkState) {
	lowering.result.CheckedFields = state.checkedFields
	lowering.result.PlainReceivers = state.plainReceivers
	lowering.plainAsked = state.plainAsked
	lowering.viewTypes = state.viewTypes
	lowering.checkedFieldWrites = state.checkedFieldWrites
	lowering.viewSiteSeen = state.viewSiteSeen
	lowering.viewSiteTrue = state.viewSiteTrue
	lowering.viewSiteJudged = state.viewSiteJudged
	lowering.sourceSlotWrites = state.sourceSlotWrites
}

// viewWalkCompared runs the whole walk, puts back the state it began from, runs the indexed walk, and
// panics where the two differ in the refusal, the getters, CheckedFields, PlainReceivers or the writes
// recorded for the source-slot certificate (judgeViewAccess). Lowering goes on from the indexed walk's
// state, so the rest of the program is lowered as production lowers it.
func (lowering *lowering) viewWalkCompared(
	node *ast.Node,
	modules []*ast.SourceFile,
	fields map[string]bool,
) ([]*ast.Node, error) {
	before := lowering.viewWalkState()
	wholeGetters, wholeRefused := lowering.viewWalkWhole(modules, fields)
	wholeFields, wholePlain, wholeWrites := lowering.result.CheckedFields, lowering.result.PlainReceivers, lowering.sourceSlotWrites
	lowering.restoreViewWalkState(before)
	getters, refused := lowering.viewWalkIndexed(modules, fields)
	var differences []string
	if fmt.Sprint(wholeRefused) != fmt.Sprint(refused) {
		differences = append(differences, "refusal: whole "+fmt.Sprint(wholeRefused)+", indexed "+fmt.Sprint(refused))
	}
	if !slices.Equal(wholeGetters, getters) {
		differences = append(
			differences,
			"getters: whole "+lowering.viewWalkPlaces(wholeGetters)+", indexed "+lowering.viewWalkPlaces(getters),
		)
	}
	if !maps.Equal(wholeFields, lowering.result.CheckedFields) {
		differences = append(differences, "CheckedFields: only whole "+
			viewWalkOnly(wholeFields, lowering.result.CheckedFields, func(key string) string { return key })+
			", only indexed "+
			viewWalkOnly(lowering.result.CheckedFields, wholeFields, func(key string) string { return key }))
	}
	if !maps.Equal(wholePlain, lowering.result.PlainReceivers) {
		differences = append(differences, "PlainReceivers: only whole "+
			viewWalkOnly[int](wholePlain, lowering.result.PlainReceivers, strconv.Itoa)+
			", only indexed "+
			viewWalkOnly[int](lowering.result.PlainReceivers, wholePlain, strconv.Itoa))
	}
	if !slices.EqualFunc(
		wholeWrites,
		lowering.sourceSlotWrites,
		func(one, other sourceSlotWrite) bool { return one.target == other.target },
	) {
		targets := func(writes []sourceSlotWrite) []*ast.Node {
			var nodes []*ast.Node
			for _, write := range writes {
				nodes = append(nodes, write.target)
			}
			return nodes
		}
		differences = append(differences, "source-slot writes: whole "+
			lowering.viewWalkPlaces(targets(wholeWrites))+
			", indexed "+
			lowering.viewWalkPlaces(targets(lowering.sourceSlotWrites)))
	}
	if len(differences) != 0 {
		// Invariant: the indexed walk answers for every view what the whole walk does (#q1hyhzc), which this
		// comparison, run only where a test turns it on, holds it to.
		panic("view walk comparison (#q1hyhzc): the indexed walk of the view at " +
			lowering.program.Where(node) +
			" isn't the whole walk's; " +
			strings.Join(differences, "; "))
	}
	return getters, refused
}

// viewWalkPlaces is where each getter is, for a comparison's message.
func (lowering *lowering) viewWalkPlaces(getters []*ast.Node) string {
	places := []string{}
	for _, getter := range getters {
		places = append(places, lowering.program.Where(getter))
	}
	return "[" + strings.Join(places, " ") + "]"
}

// viewWalkOnly is every key of one map that the other lacks or holds with another value, sorted.
func viewWalkOnly[K comparable](one, other map[K]bool, text func(K) string) string {
	keys := []string{}
	for key, value := range one {
		if held, found := other[key]; !found || held != value {
			keys = append(keys, text(key))
		}
	}
	sort.Strings(keys)
	return "[" + strings.Join(keys, " ") + "]"
}
