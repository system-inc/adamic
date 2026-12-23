package lower

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/load"
	"github.com/system-inc/adamic/go/internal/fresh"
)

// The cycle finder (Adamic.md). Reference counting can't free a cycle, and Adamic has no
// collector, so a cycle must not be able to form. One forms only when a slot (a field, readonly or
// not, since a constructor writes a readonly one, an element of an array that isn't readonly, a map's
// value, a variable a function value captures) is set to something that can reach back to what
// holds the slot. Whether it can is visible in the types, so every such slot is found here, from the
// whole program, and each one is refused unless it's declared Weak<Target>, which doesn't count. A
// map's key and a set's element are slots too, now that they may be objects; neither can be declared
// weak, so one that can reach back is refused with the fix of a ReadonlyMap or ReadonlySet.
//
// Reaching is followed through everything the checker knows a value can hold: an object's fields,
// including the fields of every object type in the program that can be seen as it (a Dog seen as an
// Animal brings its owner along), an array's elements, a map's keys and values, and through a
// function type, the variables captured by every function value in the program that can be seen as
// it, since a type doesn't say what a function captured. A Weak isn't followed: it holds nothing.
//
// It runs after lowering, when the variables each function value captures are known.

// closureRecord is a function value the program makes: its type, and the function lowered for it.
type closureRecord struct {
	proven   *checker.Type
	function int
	node     *ast.Node
}

// cycleNode is one thing reaching is followed through: a type, the cell of a captured local, or an
// Apple class by its Objective-C name, which the program may never name (what a subclass's
// stickTo: keeps, an NSRecord, whose binding no file of the program loads).
type cycleNode struct {
	proven *checker.Type
	cell   int
	objc   string
}

type cycleFinder struct {
	lowering *lowering

	// seen is every type the program uses, in the order first met, with where it was met. A type can be
	// met with no node (an instantiation lowering made whose type has no declaration, and what use derives
	// from it), so where is read only through whereOf, which never hands a refusal a nil node (#ew207ss).
	// whereFallback is the first module, where whereOf points when nothing nearer is known.
	seen          []*checker.Type
	where         map[*checker.Type]*ast.Node
	whereFallback *ast.Node

	// shapes is every seen object type that isn't an array, a map or a function: what a value seen as
	// some object type may really be. shaped are the literals' own types among them.
	shapes []*checker.Type
	shaped map[*checker.Type]bool

	// scalarShapes shares identical plain literal shapes. These have no hidden
	// members, signatures, or reference fields; their complete structural types
	// are the same, so repeating them adds no reachability edge.
	scalarShapes map[string]bool

	// writes is every write in the program, judged by the relaxation for fresh writes (lowering_fresh.go),
	// worked out the first time a slot needs it.
	writes []fresh.Write

	libraryIterators []libraryIteratorCapture
	// viewAlso is, for each type a checked view lets the program see a value through, the source types the
	// view can hand out there that the finder doesn't relate to it (viewAlsoTable), built once from every view.
	viewAlso map[*checker.Type][]*checker.Type
	// A type's slots and strong links do not change during a walk. Keep their checker
	// queries and compatible views once, rather than deriving them for every slot.
	// These caches are sound only while what reachLinks reads stays fixed once the first query
	// runs: shapes (whose length resets reachCache, reachEdges and shapeIndex), and also statics,
	// closureRecords (whose length resets closures), each function value's Environment, accessorCaptures,
	// localTypes, localAlso and, for functionCache, staticGlobals. All are complete before findCycles
	// today, and each lowering makes a new finder. A pass that adds to any of them mid-walk must reset
	// these caches too.
	fieldCache     map[*checker.Type][]*ast.Symbol
	functionCache  map[*checker.Type]bool
	templateCache  map[*checker.Type]bool
	weakCache      map[*checker.Type]bool
	relationCache  map[[2]*checker.Type]bool
	reachCache     map[cycleReach]bool
	reachEdges     map[cycleNode][]cycleNode
	reachShapes    int
	shapeIndex     map[string][]*checker.Type
	shapeIndexSize int
	literalTypes   map[*checker.Type]*checker.Type
	literalSlots   cycleSlotTrie
	shapeChoices   []*checker.Type
	writeIndex     map[cycleWriteKey][]int
	writeCache     map[cycleWriteSlot]*fresh.Write
	unknownWrite   int
	// closures is closureRecords grouped by type for the closure arm (closureLinksTo), and closureQueries
	// how many relation queries that arm has asked, which TestClosureArmRelatesEachCapturingTypeOnce reads.
	closures       *closureGroups
	closureQueries int
	// allocationShapes and allocationUniversalNames are what mayShareAllocation reads of each type and of the
	// global Object type, allocation graphTypes' index of its candidates and the shapes by their names, and
	// allocationTests how many name tests that index has made (cycle_finder_shared_allocation.go).
	allocationShapes         map[*checker.Type]*allocationShape
	allocationUniversalNames map[string]bool
	allocation               *allocationIndex
	allocationTests          int

	// recordSlots are the seeds slotsOf found whose written value may be a record (noteRecordSlot), and
	// recordCells the captured cells graphTypes seeds, each judged once the graph types are selected
	// (judgeRecordSlots).
	recordSlots []recordSlotNote
	recordCells []recordSlotNote
	// recordStop is the first of them that can hold a record of a type graphTypes didn't select, which
	// no graph region holds, returned by graphTypes after the boundary's refusals.
	recordStop error
	// recordWrites is whether any write site's holder is a record (recordWritten): 0 unread, 1 yes, -1 no.
	recordWrites int
	// assigned is every local an ir.Assign writes after its declaration (reassigned), found once.
	assigned map[int]bool
	// selected is every type graphTypes made a graph type, which unplannedPair reads (#dps0kp6).
	selected []*checker.Type
	// loose is the loose set H and what the loose-slot stop keeps (loose_slots.go).
	loose looseSlots

	// nesting bounds use's walk through a generic that instantiates itself deeper at each level
	// (typeNesting, tsc's isDeeplyNestedType): Own<T> { next: Own<Own<T>> } makes a fresh type at every
	// field, so where never repeats and the walk ran without end (#ykd89v9). deepest is the first type
	// past the bound and deepestAt where it was met; findCycles stops there, since a program whose types
	// the finder can't see to the end of isn't proven free of cycles.
	nesting   typeNesting
	deepest   *checker.Type
	deepestAt *ast.Node

	// gathered is every finding a first-link lowering's run of findCycles met, in the order met, which it returns
	// in place of its first (stop); nil in any other lowering, and in a finder built outside findCycles.
	gathered *firstLinkFindings
}

// stop takes a finding of findCycles, and says whether the caller returns it at once: any lowering but a
// first-link one does, as it always has. A first-link one gathers it and goes on, to the next entry of the arm
// and to the next arm, so firstLinkPass traps every finding of the run together and findCycles runs once for
// them, where on tsc it ran 42 times, some 34 s a run (#wavembw, wall 9). Rerun says the run is left short by
// the finding, so findCycles runs again once these are trapped: an arm that ends at its first finding, or a
// graphTypes stop met before the graph is whole, past which the arms after it read a graph marked only in part.
// A finding that is itself a gathered run's findings, as checkLazyViewReads could give, adds each of its own.
func (finder *cycleFinder) stop(finding error, rerun bool) bool {
	if finder.gathered == nil {
		return true
	}
	leftShort := rerun
	var nested *firstLinkFindings
	if errors.As(finding, &nested) {
		for _, each := range nested.stops {
			finder.gathered.add(each)
		}
		leftShort = leftShort || nested.rerun
	} else {
		finder.gathered.add(finding)
	}
	finder.gathered.rerun = finder.gathered.rerun || leftShort
	return false
}

// findings is what a run of findCycles gathered, as its stop, or nil when it gathered none or isn't gathering.
func (finder *cycleFinder) findings() error {
	if finder.gathered == nil {
		return nil
	}
	return finder.gathered.stopError()
}

// made notes the type of a value just made: an object type as a shape, and what anything else is
// made of as used.
func (finder *cycleFinder) made(proven *checker.Type, where *ast.Node) {
	switch {
	case proven == nil:
	case proven.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0:
		for _, member := range proven.Types() {
			finder.made(member, where)
		}
	case proven.Flags()&checker.TypeFlagsObject == 0 || finder.isFunction(proven):
		finder.use(proven, where)
	case finder.lowering.recordElement(proven) != nil:
		finder.use(finder.lowering.recordElement(proven), where)
	case finder.lowering.isArrayType(proven) ||
		checker.IsTupleType(proven) ||
		finder.lowering.isLibraryType(proven, "Map", "ReadonlyMap", "Set", "ReadonlySet", "Promise"):
		for _, argument := range finder.lowering.checker.GetTypeArguments(proven) {
			finder.use(argument, where)
		}
	default:
		finder.shape(proven, where)
	}
}

// shape notes an object type as one a value may really be, without examining its slots, and uses
// the types of its fields.
func (finder *cycleFinder) shape(proven *checker.Type, where *ast.Node) {
	if finder.shaped[proven] {
		return
	}
	if finder.shaped == nil {
		finder.shaped = map[*checker.Type]bool{}
	}
	finder.shaped[proven] = true
	key, scalar := finder.scalarShapeKey(proven, where)
	if scalar {
		if finder.scalarShapes[key] {
			return
		}
		if finder.scalarShapes == nil {
			finder.scalarShapes = map[string]bool{}
		}
		finder.scalarShapes[key] = true
	}
	finder.shapes = append(finder.shapes, proven)
	for _, field := range finder.fields(proven) {
		finder.use(finder.lowering.checker.GetTypeOfSymbol(field), declaredAt(field, where))
	}
	// A literal cast to a narrower type ({ name, back } as Named) has no variable to carry its regular type,
	// and its fresh type never relates to the narrower one, since the relation judges a fresh type for excess
	// properties. So its regular widened type is a shape too, as a variable's would be, and a value seen as
	// Named may be it, back and all (#sbvnh96). made and use both reach a literal through here. A scalar
	// shape holds no reference, so it can close no cycle and keeps its one shape (TestCycleScalarLiteralShapesOnce).
	if !scalar &&
		proven.Flags()&checker.TypeFlagsObject != 0 &&
		proven.ObjectFlags()&checker.ObjectFlagsFreshLiteral != 0 {
		finder.use(finder.lowering.relatedShape(proven), where)
	}
}

// scalarShapeKey is deliberately limited to plain, directly written scalar
// properties. Reference-bearing, spread, method, accessor, and computed shapes
// retain their individual identities and all their cycle edges.
func (finder *cycleFinder) scalarShapeKey(proven *checker.Type, where *ast.Node) (string, bool) {
	if where == nil || where.Kind != ast.KindObjectLiteralExpression ||
		proven.Flags() != checker.TypeFlagsObject ||
		proven.ObjectFlags()&checker.ObjectFlagsFreshLiteral == 0 ||
		len(finder.lowering.checker.GetIndexInfosOfType(proven)) != 0 ||
		len(finder.lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall)) != 0 ||
		len(finder.lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) != 0 {
		return "", false
	}
	properties := where.AsObjectLiteralExpression().Properties.Nodes
	fields := finder.lowering.checker.GetPropertiesOfType(proven)
	if len(properties) != len(fields) {
		return "", false
	}
	var key strings.Builder
	for index, property := range properties {
		if property.Kind != ast.KindPropertyAssignment || property.Name() == nil ||
			property.Name().Kind != ast.KindIdentifier {
			return "", false
		}
		field := fields[index]
		if field.Name() != property.Name().Text() {
			return "", false
		}
		value := finder.lowering.checker.GetTypeOfSymbol(field)
		// Exact checker identities retain distinct scalar literal values.
		flags := value.Flags()
		boolean := flags&checker.TypeFlagsBoolean != 0 &&
			flags & ^(checker.TypeFlagsBoolean|checker.TypeFlagsUnion) == 0
		if !boolean &&
			flags & ^(checker.TypeFlagsNumber|checker.TypeFlagsString|checker.TypeFlagsBooleanLiteral|
				checker.TypeFlagsNumberLiteral|checker.TypeFlagsStringLiteral|checker.TypeFlagsNull|
				checker.TypeFlagsUndefined) != 0 {
			return "", false
		}
		key.WriteString(strconv.Itoa(len(field.Name())))
		key.WriteByte(':')
		key.WriteString(field.Name())
		fmt.Fprintf(&key, ":%p:%d:%t;", value, field.Flags(), finder.lowering.checker.IsReadonlySymbol(field))
	}
	return key.String(), true
}

// use notes a type the program uses, and every type it's made of.
func (finder *cycleFinder) use(proven *checker.Type, where *ast.Node) {
	if proven == nil {
		return
	}
	if _, isSeen := finder.where[proven]; isSeen || finder.template(proven) {
		return
	}
	finder.where[proven] = where
	ok, leave := finder.nesting.enter(proven)
	defer leave()
	if !ok {
		if finder.deepest == nil {
			finder.deepest, finder.deepestAt = proven, where
		}
		return
	}
	if proven.Flags()&checker.TypeFlagsObject != 0 && proven.ObjectFlags()&checker.ObjectFlagsFreshLiteral != 0 {
		// An object literal's own type, as the literal expression has it. Nothing is written through
		// it: written into a declared type, the object is seen only as that, and kept in a variable
		// of its own, the variable's type is the literal's regular type, which is used where it's
		// declared. It's still what a value may really be.
		finder.shape(proven, where)
		return
	}
	finder.seen = append(finder.seen, proven)
	flags := proven.Flags()
	if flags&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range proven.Types() {
			finder.use(member, where)
		}
		return
	}
	if flags&checker.TypeFlagsObject == 0 {
		return
	}
	if finder.isFunction(proven) {
		return
	}
	if element := finder.lowering.recordElement(proven); element != nil {
		finder.use(element, where)
		return
	}
	if finder.lowering.isArrayType(proven) ||
		checker.IsTupleType(proven) ||
		finder.lowering.isLibraryType(proven, "Map", "ReadonlyMap", "Set", "ReadonlySet", "Promise") {
		for _, argument := range finder.lowering.checker.GetTypeArguments(proven) {
			finder.use(argument, where)
		}
		return
	}
	if !finder.shaped[proven] {
		finder.shapes = append(finder.shapes, proven)
	}
	for _, field := range finder.fields(proven) {
		finder.use(finder.lowering.checker.GetTypeOfSymbol(field), declaredAt(field, where))
	}
}

// whereOf is where a refusal about these types is reported, and never nil: where the first of them that
// was met with a node was met; else where the first that has a declaration in the program is declared, a
// reference by its target's (never the library's, the prelude's or Node's); else the first module. findCycles'
// instantiations are used with classNodeFor's node, nil for a type with no declaration, and what use derives from such
// a type inherits the nil, so on tsc a holder met only that way reached Program.Where with no node and the compiler
// panicked (#ew207ss). The refusal's What names the type, so this is only where it's reported. A finder built outside
// findCycles has no first module stored, and falls back to the program's first file.
func (finder *cycleFinder) whereOf(types ...*checker.Type) *ast.Node {
	for _, proven := range types {
		if where := finder.where[proven]; where != nil {
			return where
		}
	}
	for _, proven := range types {
		if proven == nil {
			continue
		}
		symbol := proven.Symbol()
		if symbol == nil &&
			proven.Flags()&checker.TypeFlagsObject != 0 &&
			proven.ObjectFlags()&checker.ObjectFlagsReference != 0 &&
			proven.Target() != nil {
			symbol = proven.Target().Symbol()
		}
		if symbol == nil {
			continue
		}
		// A declaration in the library, the prelude or Node's types is no place the program can change: an
		// array's is lib's Array, so the refusal points at the program's first file instead.
		for _, declaration := range symbol.Declarations() {
			if file := ast.GetSourceFileOfNode(
				declaration,
			); file != nil && !load.IsLibrary(file) && !load.IsPrelude(file) && !load.IsNodeLibrary(file) {
				return declaration
			}
		}
	}
	if finder.whereFallback != nil {
		return finder.whereFallback
	}
	return finder.lowering.program.Files()[0].AsNode()
}

// declaredAt is where a field is declared, to point at what its type is made of, or otherwise.
func declaredAt(field *ast.Symbol, otherwise *ast.Node) *ast.Node {
	if len(field.Declarations()) > 0 {
		return field.Declarations()[0]
	}
	return otherwise
}

// template reports whether a type is a generic one not yet instantiated, or instantiated with any (a
// class seen from its own declaration): no value has it, and any relates to everything, so it would
// make every slot look cycle-capable.
func (finder *cycleFinder) template(proven *checker.Type) bool {
	if value, ok := finder.templateCache[proven]; ok {
		return value
	}
	value := finder.deriveTemplate(proven)
	if finder.templateCache == nil {
		finder.templateCache = map[*checker.Type]bool{}
	}
	finder.templateCache[proven] = value
	return value
}

// fields includes literal methods, which own closures. Class prototype methods hold no instance data.
func (finder *cycleFinder) fields(proven *checker.Type) []*ast.Symbol {
	if value, ok := finder.fieldCache[proven]; ok {
		return value
	}
	value := finder.deriveFields(proven)
	if finder.fieldCache == nil {
		finder.fieldCache = map[*checker.Type][]*ast.Symbol{}
	}
	finder.fieldCache[proven] = value
	return value
}

// isFunction reports whether a type is a function's, or a class's own (typeof Tag, which new calls).
// A class value holds its static fields, readonly in 0.1, and its prototype, which the checker shows
// as a field of the instance type and isn't one a program can set; seen as an object, that prototype
// read as a mutable field reaching back, and every class made with new was refused.
func (finder *cycleFinder) isFunction(proven *checker.Type) bool {
	if value, ok := finder.functionCache[proven]; ok {
		return value
	}
	value := finder.deriveIsFunction(proven)
	if finder.functionCache == nil {
		finder.functionCache = map[*checker.Type]bool{}
	}
	finder.functionCache[proven] = value
	return value
}

// weak reports whether a slot's type is a Weak<Target>, which holds nothing.
func (finder *cycleFinder) weak(proven *checker.Type) bool {
	if value, ok := finder.weakCache[proven]; ok {
		return value
	}
	value := finder.deriveWeak(proven)
	if finder.weakCache == nil {
		finder.weakCache = map[*checker.Type]bool{}
	}
	finder.weakCache[proven] = value
	return value
}

// slotsOf refuses the first of a type's mutable slots that can close a cycle, unless every write
// into it is proven not to (lowering_fresh.go): then it stands, and a refusal names the write that isn't.
func (finder *cycleFinder) slotsOf(holder *checker.Type) error {
	lowering := finder.lowering
	if holder.Flags()&checker.TypeFlagsObject == 0 || finder.isFunction(holder) {
		return nil
	}
	name := lowering.checker.TypeToString(holder)
	switch {
	case lowering.isArrayType(holder) || checker.IsTupleType(holder):
		if lowering.isLibraryType(holder, "ReadonlyArray") ||
			(checker.IsTupleType(holder) && holder.TargetTupleType().IsReadonly()) {
			return nil
		}
		for _, element := range lowering.checker.GetTypeArguments(holder) {
			if finder.weak(element) || !finder.reaches(element, cycleNode{proven: holder}) {
				continue
			}
			write := finder.cycleUnproven(fresh.WriteElement, holder, "")
			if write == nil {
				continue
			}
			finder.noteRecordSlot(element, holder, write)
			target := finder.present(element)
			return &Refused{
				cycle: true,
				Where: lowering.program.Where(finder.whereOf(holder)),
				What: name +
					", an array whose elements can reach back to an array like it: a cycle reference " +
					"counting can't free, and " +
					finder.writtenAt(write) +
					" may close one (" +
					write.Why +
					")",
				Fix: "declare the elements weak, Weak<" +
					target +
					">[] (import type { Weak } from 'adamic:memory/Weak'" +
					"), which don't count and read undefined once what they " +
					"point to is freed; or make it readonly " +
					target +
					"[]; or write into such an array only values this function made, or only into one it made (adamic/cycle-capable)",
			}
		}
	case lowering.recordElement(holder) != nil:
		element := lowering.recordElement(holder)
		if !finder.weak(element) && finder.reaches(element, cycleNode{proven: holder}) {
			if write := finder.cycleUnproven(fresh.WriteMapEntry, holder, ""); write != nil {
				return &Refused{
					cycle: true,
					Where: lowering.program.Where(finder.whereOf(holder)),
					What: name +
						", a record whose values can reach back to its holder: a cycle reference " +
						"counting cannot free, and " +
						finder.writtenAt(write) +
						" may close one",
					Fix: "use weak links or write only values proven unable to reach the record (adamic/cycle-capable)",
				}
			}
		}
	case lowering.isLibraryType(holder, "ReadonlyMap"), lowering.isLibraryType(holder, "ReadonlySet"):
	case lowering.isLibraryType(holder, "Set"):
		arguments := lowering.checker.GetTypeArguments(holder)
		if len(arguments) == 1 && finder.reaches(arguments[0], cycleNode{proven: holder}) {
			if write := finder.cycleUnproven(fresh.WriteSetElement, holder, ""); write != nil {
				finder.noteRecordSlot(arguments[0], holder, write)
				return &Refused{
					cycle: true,
					Where: lowering.program.Where(finder.whereOf(holder)),
					What: name +
						", a set whose elements can reach back to a set like it: a cycle reference " +
						"counting can't free, and " +
						finder.writtenAt(write) +
						" may close one (" +
						write.Why +
						")",
					Fix: "make it a ReadonlySet, built whole when it's made; or add to such a set only values this function made, or only to one it made (adamic/cycle-capable)",
				}
			}
		}
	case lowering.isLibraryType(holder, "Map"):
		arguments := lowering.checker.GetTypeArguments(holder)
		if len(arguments) == 2 && finder.reaches(arguments[0], cycleNode{proven: holder}) {
			if write := finder.cycleUnproven(fresh.WriteMapEntry, holder, ""); write != nil {
				finder.noteRecordSlot(arguments[0], holder, write)
				return &Refused{
					cycle: true,
					Where: lowering.program.Where(finder.whereOf(holder)),
					What: name +
						", a map whose keys can reach back to a map like it: a cycle reference " +
						"counting can't free, and " +
						finder.writtenAt(write) +
						" may close one (" +
						write.Why +
						")",
					Fix: "make it a ReadonlyMap, built whole when it's made; or set in such a map only keys this function made, or only in one it made (adamic/cycle-capable)",
				}
			}
		}
		if len(arguments) == 2 &&
			!finder.weak(arguments[1]) &&
			finder.reaches(arguments[1], cycleNode{proven: holder}) {
			if write := finder.cycleUnproven(fresh.WriteMapEntry, holder, ""); write != nil {
				finder.noteRecordSlot(arguments[1], holder, write)
				return &Refused{
					cycle: true,
					Where: lowering.program.Where(finder.whereOf(holder)),
					What: name +
						", a map whose values can reach back to a map like it: a cycle reference " +
						"counting can't free, and " +
						finder.writtenAt(write) +
						" may close one (" +
						write.Why +
						")",
					Fix: "declare the values weak, Map<" +
						lowering.checker.TypeToString(arguments[0]) +
						", Weak<" +
						finder.present(arguments[1]) +
						">> (import type { Weak } from 'adamic:memory/Weak'), or make it a ReadonlyMap; or set in such a map only values this function made, or only in one it made (adamic/cycle-capable)",
				}
			}
		}
	default:
		for _, field := range finder.fields(holder) {
			// A readonly field is a slot too: a constructor writes it, after this may have been put
			// somewhere (parent.kids.push(this)), and then that write can close a cycle. Every other
			// way a readonly field gets its value (a literal, an initializer) makes the holder with it,
			// and is no write at all.
			readonly := lowering.checker.IsReadonlySymbol(field)
			proven := lowering.checker.GetTypeOfSymbol(field)
			if finder.weak(proven) || !finder.reaches(proven, cycleNode{proven: holder}) {
				continue
			}
			write := finder.cycleUnproven(fresh.WriteField, holder, field.Name())
			if write == nil {
				continue
			}
			finder.noteRecordSlot(proven, holder, write)
			where := finder.whereOf(holder)
			if len(field.Declarations()) > 0 {
				where = field.Declarations()[0]
			}
			target := lowering.checker.TypeToString(proven)
			kind, orReadonly := "a mutable field", "; or make it readonly"
			if readonly {
				kind, orReadonly = "a readonly field, which its constructor writes,", ""
			}
			return &Refused{
				cycle: true,
				Where: lowering.program.Where(where),
				What: name +
					"." +
					lowering.cycleFieldName(field) +
					", " +
					kind +
					" of type " +
					target +
					", which can reach back to the " +
					name +
					" holding it: a cycle reference counting can't free, and " +
					finder.writtenAt(write) +
					" may close one (" +
					write.Why +
					")",
				Fix: "declare it " +
					lowering.cycleFieldName(field) +
					": Weak<" +
					finder.present(proven) +
					"> (import type { Weak } from 'adamic:memory/Weak'" +
					"), which doesn't count and reads undefined once what " +
					"it points to is freed" +
					orReadonly +
					"; or write into it only values this function made, or only into what it made (adamic/cycle-capable)",
			}
		}
	}
	return nil
}

// reaches reports whether a value of type from can reach target: a value seen as target's type
// (either way round, since either may be what the value really is), or target's cell.
func (finder *cycleFinder) reaches(from *checker.Type, target cycleNode) bool {
	// graphTypes adds allocation views after selecting seeds. Rebuild links for that
	// second graph, since a newly discovered shape may add a strong path.
	if finder.reachEdges == nil || finder.reachShapes != len(finder.shapes) {
		finder.reachEdges = map[cycleNode][]cycleNode{}
		finder.reachCache = map[cycleReach]bool{}
		finder.reachShapes = len(finder.shapes)
	}
	key := cycleReach{from, target}
	if value, ok := finder.reachCache[key]; ok {
		return value
	}
	visited := map[cycleNode]bool{}
	queue := []cycleNode{{proven: from}}
	for len(queue) != 0 {
		node := queue[len(queue)-1]
		if node.proven != nil {
			node.proven = finder.literalType(node.proven)
		}
		queue = queue[:len(queue)-1]
		if visited[node] {
			continue
		}
		visited[node] = true
		if (node.cell != 0 && node == target) || (node.proven != nil &&
			!finder.weak(node.proven) &&
			!finder.template(node.proven) &&
			node.proven.Flags()&checker.TypeFlagsObject != 0 &&
			target.proven != nil &&
			finder.related(node.proven, target.proven)) {
			finder.reachCache[key] = true
			return true
		}
		links, ok := finder.reachEdges[node]
		if !ok {
			links = finder.reachLinks(node)
			finder.reachEdges[node] = links
		}
		queue = append(queue, links...)
	}
	finder.reachCache[key] = false
	return false
}

// appleHolds is what an Apple class's instances may hold, by the leaf table's derivation
// (load.AppleHolds), as nodes to follow: a class the program loads as its type, one it doesn't by its
// Objective-C name; any object as NSObject, whose holds are every class's; a protocol as its
// interface, which the program's delegates can be seen as; a block as every closure the program
// hands Apple. A class the table doesn't know holds anything.
func (finder *cycleFinder) appleHolds(class string) []cycleNode {
	holds, appleHoldsError := load.AppleHolds()
	entries, known := holds[class]
	if appleHoldsError != nil || !known {
		entries = []string{"object", "block"}
	}
	nodes := []cycleNode{}
	for _, entry := range entries {
		kind, name, _ := strings.Cut(entry, " ")
		switch kind {
		case "class":
			if finder.lowering.appleLeaf(name) {
				continue
			}
			if proven := finder.lowering.appleType("class " + name); proven != nil {
				nodes = append(nodes, cycleNode{proven: proven})
			} else {
				nodes = append(nodes, cycleNode{objc: name})
			}
		case "protocol":
			if proven := finder.lowering.appleType("protocol " + name); proven != nil {
				nodes = append(nodes, cycleNode{proven: proven})
			}
		case "object":
			if proven := finder.lowering.appleType("class NSObject"); proven != nil {
				nodes = append(nodes, cycleNode{proven: proven})
			}
			if class != "NSObject" {
				nodes = append(nodes, cycleNode{objc: "NSObject"})
			}
		case "block":
			for _, handed := range finder.lowering.appleHanded {
				nodes = append(nodes, cycleNode{proven: handed})
			}
		}
	}
	return nodes
}

// appleObject reports whether a type, undefined aside, is one of Apple's classes.
func (finder *cycleFinder) appleObject(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range proven.Types() {
			if member.Flags()&checker.TypeFlagsUndefined == 0 && finder.lowering.foreignClassName(member) == "" {
				return false
			}
		}
		return true
	}
	return finder.lowering.foreignClassName(proven) != ""
}

// present is a type as written without undefined, as Weak<Target> wants its Target.
func (finder *cycleFinder) present(proven *checker.Type) string {
	if proven.Flags()&checker.TypeFlagsUnion == 0 {
		return finder.lowering.checker.TypeToString(proven)
	}
	members := []string{}
	for _, member := range proven.Types() {
		if member.Flags()&checker.TypeFlagsUndefined == 0 {
			members = append(members, finder.lowering.checker.TypeToString(member))
		}
	}
	return strings.Join(members, " | ")
}

// related reports whether one value could be seen as both types: one is assignable to the other.
func (finder *cycleFinder) related(one *checker.Type, other *checker.Type) bool {
	first, second := one, other
	if one.Id() > other.Id() {
		first, second = other, one
	}
	key := [2]*checker.Type{first, second}
	if value, ok := finder.relationCache[key]; ok {
		return value
	}
	value := finder.deriveRelated(first, second)
	if finder.relationCache == nil {
		finder.relationCache = map[[2]*checker.Type]bool{}
	}
	finder.relationCache[key] = value
	return value
}

func literalMethod(property *ast.Symbol) bool {
	for _, declaration := range property.Declarations() {
		if declaration.Kind == ast.KindMethodDeclaration && declaration.Parent.Kind == ast.KindObjectLiteralExpression {
			return true
		}
	}
	return false
}

func (finder *cycleFinder) deriveTemplate(proven *checker.Type) bool {
	if proven.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsTypeParameter) != 0 {
		return true
	}
	if proven.Flags()&checker.TypeFlagsObject == 0 || proven.ObjectFlags()&checker.ObjectFlagsReference == 0 {
		return false
	}
	for index, argument := range finder.lowering.checker.GetTypeArguments(proven) {
		if argument.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsTypeParameter) != 0 {
			// An any where the type parameter's own default is any is the lib's, never written: Iterator<string>
			// is Iterator<string, any, any> by its TReturn and TNext. Treating it as a template made every slot
			// typed Iterator, Iterable or IterableIterator hold nothing for cycle finding, selection and the
			// region, so a Map's iterator stored in one leaked its Map (#66acn2a, Lower's find).
			if argument.Flags()&checker.TypeFlagsAny != 0 && anyByDefault(proven, index) {
				continue
			}
			return true
		}
	}
	return false
}

// anyByDefault is whether a reference's type parameter at index declares any as its default, as lib's TReturn
// and TNext do. It reads the declaration, since the checker gives the default no name the shim exports. A
// reference can't tell an any written in that place from the default's: Iterator<string, any> is the type
// Iterator<string> is, so both hold what their other arguments hold. That only finds more, never fewer, since an
// any argument is still a template where a walk meets it. The frozen scanning reference asks this too.
func anyByDefault(reference *checker.Type, index int) bool {
	target := reference.Target()
	if target == nil || target.AsInterfaceType() == nil {
		return false
	}
	parameters := target.AsInterfaceType().TypeParameters()
	if index >= len(parameters) || parameters[index].Symbol() == nil {
		return false
	}
	for _, declaration := range parameters[index].Symbol().Declarations() {
		if declaration.Kind == ast.KindTypeParameter {
			if fallback := declaration.AsTypeParameterDeclaration().DefaultType; fallback != nil &&
				fallback.Kind == ast.KindAnyKeyword {
				return true
			}
		}
	}
	return false
}

func (finder *cycleFinder) deriveFields(proven *checker.Type) []*ast.Symbol {
	fields := []*ast.Symbol{}
	for _, property := range finder.lowering.checker.GetPropertiesOfType(proven) {
		if (property.Flags()&ast.SymbolFlagsMethod == 0 || literalMethod(property)) &&
			!accessorSymbol(property) &&
			!(finder.lowering.isStaticType(proven) && property.Name() == "prototype") {
			fields = append(fields, property)
		}
	}
	return fields
}

func (finder *cycleFinder) deriveIsFunction(proven *checker.Type) bool {
	// The library Function interface has no call or construct signatures. Keep
	// the scanner's explicit classification so its caller field is not an owned edge.
	return finder.lowering.isLibraryType(proven, "Function") ||
		len(finder.lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindCall)) > 0 ||
		(len(
			finder.lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct),
		) > 0 && (!finder.lowering.isStaticType(proven) || len(finder.lowering.staticGlobals) == 0))
}

func (finder *cycleFinder) deriveWeak(proven *checker.Type) bool {
	representation, _ := finder.lowering.representation(proven)
	return representation == ir.Weak
}

func (finder *cycleFinder) reachLinks(node cycleNode) []cycleNode {
	if node.objc != "" {
		return finder.appleHolds(node.objc)
	}
	links := []cycleNode{}
	if node.cell != 0 {
		// An interior async cell retains its owner, not just its declared value.
		// Completion drops private slots; captured slots remain reachable through
		// any escaped cell. Follow every such slot irrespective of signature.
		local := finder.lowering.result.Locals[node.cell-1]
		if local.EnvironmentCell && local.Function >= 0 {
			owner := finder.lowering.result.Functions[local.Function]
			if owner.Suspends() {
				for _, held := range owner.FrameEnvironment {
					if finder.lowering.result.Locals[held].Captured {
						links = append(links, cycleNode{cell: held + 1})
					}
				}
			}
		}
		if proven := finder.lowering.localTypes[node.cell-1]; proven != nil {
			links = append(links, cycleNode{proven: proven})
		}
		// A this shared by every instantiation of a class held the same way is each of them.
		for _, proven := range finder.lowering.localAlso[node.cell-1] {
			links = append(links, cycleNode{proven: proven})
		}

		return links
	}
	proven := node.proven
	flags := proven.Flags()
	if finder.weak(proven) || finder.template(proven) {
		// A Weak holds nothing.
		return nil
	}
	if flags&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range proven.Types() {
			links = append(links, cycleNode{proven: member})
		}
		return links
	}
	if flags&checker.TypeFlagsObject == 0 {
		return nil
	}
	// A value seen as this type through a checked view may be a source type the view's walk met beneath it
	// that the finder doesn't relate to it (viewAlsoTable, #9489gt0).
	for _, held := range finder.viewAlsoOf(proven) {
		links = append(links, cycleNode{proven: held})
	}
	switch {
	case finder.lowering.isLibraryType(proven, "MapIterator", "SetIterator"):
		// A type can't say whether it's a collection's iterator or a generator declared as one. No
		// slot this walks holds a generator's call while generators aren't values (#qk8rztp S1,
		// TestNoSlotTheIteratorArmWalksHoldsAGenerator); once one can, this arm must add the frame's
		// links too (Lower, q6).
		links = append(links, finder.libraryIteratorCaptures(proven)...)
	case finder.isFunction(proven):
		// Construct signatures can hide constructor objects behind an interface.
		if finder.lowering.isLibraryType(proven, "Function") ||
			len(finder.lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) > 0 {
			for symbol := range finder.lowering.statics {
				actual := finder.lowering.checker.GetTypeOfSymbol(symbol)
				if finder.lowering.checker.IsTypeAssignableTo(actual, proven) {
					links = append(links, cycleNode{proven: actual})
				}
			}
		}
		// What a function value holds is what it captured: the cells of every function value the
		// program makes that can be seen as this type.
		links = append(links, finder.closureLinksTo(proven)...)
	case finder.lowering.recordElement(proven) != nil:
		links = append(links, cycleNode{proven: finder.lowering.recordElement(proven)})
	case finder.lowering.isArrayType(proven) ||
		checker.IsTupleType(proven) ||
		finder.lowering.isLibraryType(proven, "Map", "ReadonlyMap", "Set", "ReadonlySet", "Promise"):
		for _, argument := range finder.lowering.checker.GetTypeArguments(proven) {
			links = append(links, cycleNode{proven: argument})
		}
	default:
		if finder.lowering.isStaticType(proven) {
			if parent := finder.lowering.staticBase(finder.lowering.staticClass(proven, nil)); parent != nil {
				links = append(
					links,
					cycleNode{proven: finder.lowering.checker.GetTypeOfSymbol(finder.lowering.symbol(parent.Name()))},
				)
			}
		}
		for _, accessor := range finder.lowering.accessorCaptures {
			if finder.lowering.checker.IsTypeAssignableTo(accessor.holder, proven) {
				for _, local := range finder.lowering.result.Functions[accessor.function].Environment {
					links = append(links, cycleNode{cell: local + 1})
				}
			}
		}
		if class := finder.lowering.foreignClassName(proven); !finder.lowering.appleLeaf(class) {
			for _, field := range finder.fields(proven) {
				links = append(links, cycleNode{proven: finder.lowering.checker.GetTypeOfSymbol(field)})
			}
			if class != "" {
				links = append(links, cycleNode{objc: class})
			}
		}
		// A value seen as this type may be any object type the program has that can be seen as
		// it, with fields this type doesn't show.
		for _, shape := range finder.shapeCandidates(proven) {
			if shape != proven && finder.lowering.checker.IsTypeAssignableTo(shape, proven) {
				links = append(links, cycleNode{proven: shape})
			}
		}
	}
	return links
}

// closureGroups is closureRecords grouped by type, for the closure arm of reachLinks and graphLinks
// (closureLinksTo). That arm related every function value the program makes to every function type a walk
// met: on tsc, 6,378 values times 8,318 types, 18 million queries, which spent the checker's relation
// budget inside 30 seconds (#c0eypws). A value that captured nothing adds no link, so it's never related,
// and values of one type are related once, by their type.
type closureGroups struct {
	// types are the distinct types of the function values that captured something, in the order first met.
	types []*checker.Type
	// captures are those values in closureRecords' order, so the links come out in the order relating
	// each value on its own added them.
	captures []closureCapture
	// records is how many closureRecords these were grouped from.
	records int
}

// closureCapture is one function value that captured something: its type's index in closureGroups.types,
// and the locals it captured (closureLinks).
type closureCapture struct {
	group  int
	locals []int
}

// groupClosures groups the lowering's closureRecords by type (closureGroups).
func groupClosures(lowering *lowering) *closureGroups {
	groups := &closureGroups{records: len(lowering.closureRecords)}
	groupOf := map[*checker.Type]int{}
	for _, closure := range lowering.closureRecords {
		locals := lowering.closureLinks(closure)
		if len(locals) == 0 {
			continue
		}
		group, grouped := groupOf[closure.proven]
		if !grouped {
			group = len(groups.types)
			groupOf[closure.proven] = group
			groups.types = append(groups.types, closure.proven)
		}
		groups.captures = append(groups.captures, closureCapture{group: group, locals: locals})
	}
	return groups
}

// closureLinksTo is the cells captured by every function value the program makes that can be seen as
// proven, which is what a value of that function type holds, in closureRecords' order. Each distinct type
// of a value that captured something is related to proven once (closureGroups).
func (finder *cycleFinder) closureLinksTo(proven *checker.Type) []cycleNode {
	if finder.closures == nil || finder.closures.records != len(finder.lowering.closureRecords) {
		finder.closures = groupClosures(finder.lowering)
	}
	assignable := make([]bool, len(finder.closures.types))
	for group, closureType := range finder.closures.types {
		finder.closureQueries++
		assignable[group] = finder.lowering.checker.IsTypeAssignableTo(closureType, proven)
	}
	links := []cycleNode{}
	for _, capture := range finder.closures.captures {
		if !assignable[capture.group] {
			continue
		}
		for _, local := range capture.locals {
			links = append(links, cycleNode{cell: local + 1})
		}
	}
	return links
}

func (finder *cycleFinder) deriveRelated(one *checker.Type, other *checker.Type) bool {
	if one == other {
		return true
	}
	if finder.isFunction(one) || finder.isFunction(other) {
		return false
	}
	// A fresh literal is related by its regular widened type, as shape holds it beside the fresh one
	// (the census): the relation judges a fresh type for excess properties, so { name, back } as Named would
	// otherwise never be what a value seen as Named reaches (#sbvnh96).
	oneShape, otherShape := finder.lowering.relatedShape(one), finder.lowering.relatedShape(other)
	return finder.lowering.checker.IsTypeAssignableTo(oneShape, otherShape) ||
		finder.lowering.checker.IsTypeAssignableTo(otherShape, oneShape)
}

// viewAlsoOf is the source types a checked view can hand out as proven that the finder doesn't relate to it
// (viewAlsoTable), for this finder's views.
func (finder *cycleFinder) viewAlsoOf(proven *checker.Type) []*checker.Type {
	if finder.viewAlso == nil {
		finder.viewAlso = viewAlsoTable(finder.lowering, finder.related, finder.isFunction, finder.shapes)
	}
	return finder.viewAlso[proven]
}

// viewAlsoTable is, for each type a checked view lets the program see a value through, the source types the
// view can hand out there that related doesn't relate to it (#9489gt0, Lower's ruling). A view tests at most its
// top: interfaceCast's tag, a member cast's or a kind cast's (view.cast). Beneath that nothing is tested, so a
// field the target narrows (Base.f: Y1 | Y2 seen as Narrow.f: Y1) hands out a Y2 as a Y1, and a Y1 slot it's
// stored in holds what a Y2 holds. The finder took two types for one allocation only when they relate, so that
// cycle went unseen and leaked, in a graph program or a plain one. Each view's source and target are walked in
// step, through fields, index values, and array, tuple, Map and Set elements, and every source arm beneath an
// untested position that doesn't relate to a target arm there is an edge from that arm to it: reachLinks and
// graphLinks follow it, so the cycle is found and held as a graph region rather than stopped.
//
// It's keyed by type, so it's program-wide: every Y1 links to Y2, not only the one under Narrow, which finds
// more, never fewer. A literal at depth rules no arm out, since no read beneath a view checks one; were it to
// prune an edge, the next read road that skips its check would reopen this. A related arm pairs on, its fields
// with the target's. An unrelated one pairs on too, since a value read out of it through the target's field is
// its field's value seen as the target's. The walk is bounded by the pairs it has met, and by typeNesting: where
// a generic grows deeper on its path, the whole source is linked to the target and the walk stops there, which
// reachLinks then walks on its own bound.
//
// A view with no source names no type its value was. A function constructor's new is one of its candidates, each
// laid by the writes through its declared this (functionConstructor.thisType), so each this type is the source.
// The other road that records none today, a speculative result, admits only scalar fields, so nothing beneath it
// can be handed out. Any view with no source and no candidates whose target holds a field that isn't a plain
// scalar or a function links the target to every shape the program has, failing closed (Lower's should 2).
func viewAlsoTable(
	lowering *lowering,
	related func(one, other *checker.Type) bool,
	isFunction func(*checker.Type) bool,
	shapes []*checker.Type,
) map[*checker.Type][]*checker.Type {
	table := map[*checker.Type][]*checker.Type{}
	linked := map[[2]*checker.Type]bool{}
	link := func(viewed, held *checker.Type) {
		if viewed == held || linked[[2]*checker.Type{viewed, held}] {
			return
		}
		linked[[2]*checker.Type{viewed, held}] = true
		table[viewed] = append(table[viewed], held)
	}
	skip := func(proven *checker.Type) bool {
		return proven == nil || viewPairScalar(proven) || isFunction(proven)
	}
	arms := func(proven *checker.Type, flags checker.TypeFlags) []*checker.Type {
		if proven.Flags()&flags != 0 {
			return proven.Types()
		}
		return []*checker.Type{proven}
	}
	container := func(proven *checker.Type) bool {
		return lowering.isArrayType(proven) ||
			checker.IsTupleType(proven) ||
			lowering.isLibraryType(proven, "Map", "ReadonlyMap", "Set", "ReadonlySet")
	}
	type step struct {
		source, target *checker.Type
		tested         bool
	}
	walked := map[step]bool{}
	var nesting typeNesting
	var pair func(source, target *checker.Type, tested bool)
	members := func(source, target *checker.Type) {
		if container(source) && container(target) {
			sourceArguments, targetArguments := lowering.checker.GetTypeArguments(
				source,
			), lowering.checker.GetTypeArguments(target)
			for index, targetArgument := range targetArguments {
				switch {
				case index < len(sourceArguments) &&
					(checker.IsTupleType(source) == checker.IsTupleType(target) || checker.IsTupleType(target)):
					pair(sourceArguments[index], targetArgument, false)
				case len(sourceArguments) == 1 && lowering.isArrayType(source):
					pair(sourceArguments[0], targetArgument, false)
				}
			}
			if checker.IsTupleType(source) && lowering.isArrayType(target) && len(targetArguments) == 1 {
				for _, sourceArgument := range sourceArguments {
					pair(sourceArgument, targetArguments[0], false)
				}
			}
		}
		for _, info := range lowering.checker.GetIndexInfosOfType(target) {
			for _, own := range lowering.checker.GetIndexInfosOfType(source) {
				if own.KeyType() == info.KeyType() {
					pair(own.ValueType(), info.ValueType(), false)
				}
			}
		}
		for _, field := range lowering.checker.GetPropertiesOfType(target) {
			held := lowering.checker.GetPropertyOfType(source, field.Name())
			if held == nil {
				// A source with an index signature holds the field among its values.
				for _, own := range lowering.checker.GetIndexInfosOfType(source) {
					pair(own.ValueType(), lowering.checker.GetTypeOfSymbol(field), false)
				}
				continue
			}
			pair(lowering.checker.GetTypeOfSymbol(held), lowering.checker.GetTypeOfSymbol(field), false)
		}
	}
	pair = func(source, target *checker.Type, tested bool) {
		concreteSource, concreteTarget := lowering.concrete(source), lowering.concrete(target)
		if skip(concreteSource) || skip(concreteTarget) {
			return
		}
		present := lowering.checker.GetNonNullableType(concreteSource)
		viewed := lowering.checker.GetNonNullableType(concreteTarget)
		if present == viewed || walked[step{present, viewed, tested}] {
			return
		}
		walked[step{present, viewed, tested}] = true
		enteredSource, leaveSource := nesting.enter(present)
		defer leaveSource()
		enteredTarget, leaveTarget := nesting.enter(viewed)
		defer leaveTarget()
		if !enteredSource || !enteredTarget {
			for _, seen := range arms(viewed, checker.TypeFlagsUnion|checker.TypeFlagsIntersection) {
				link(seen, present)
			}
			return
		}
		for _, held := range arms(present, checker.TypeFlagsUnion) {
			if skip(held) {
				continue
			}
			for _, seen := range arms(viewed, checker.TypeFlagsUnion|checker.TypeFlagsIntersection) {
				if skip(seen) {
					continue
				}
				if related(held, seen) {
					members(held, seen)
					continue
				}
				// The cast's tag test told these arms apart at the top.
				if tested {
					continue
				}
				link(seen, held)
				members(held, seen)
			}
		}
	}
	for _, view := range lowering.viewSources {
		if view.source != nil {
			pair(view.source, view.target, view.cast)
			continue
		}
		candidates, sourced := 0, 0
		if roads := lowering.functionConstructorScan; roads != nil {
			for _, made := range lowering.functionConstructorNews {
				if made.node != view.node {
					continue
				}
				for _, index := range made.candidates {
					candidates++
					if index >= 0 && index < len(roads.ordered) && roads.ordered[index].thisType != nil {
						pair(roads.ordered[index].thisType, view.target, false)
						sourced++
					}
				}
			}
		}
		if candidates != 0 && sourced == candidates {
			continue
		}
		target := lowering.checker.GetNonNullableType(lowering.concrete(view.target))
		for _, field := range lowering.checker.GetPropertiesOfType(target) {
			if held := lowering.checker.GetTypeOfSymbol(field); skip(held) {
				continue
			}
			for _, seen := range arms(target, checker.TypeFlagsUnion|checker.TypeFlagsIntersection) {
				for _, shape := range shapes {
					link(seen, shape)
				}
			}
			break
		}
	}
	return table
}

func (finder *cycleFinder) shapeCandidates(proven *checker.Type) []*checker.Type {
	if finder.shapeIndex == nil || finder.shapeIndexSize != len(finder.shapes) {
		finder.shapeIndex = map[string][]*checker.Type{}
		finder.shapeChoices = nil
		included := map[*checker.Type]bool{}
		for _, shape := range finder.shapes {
			shape = finder.literalType(shape)
			if included[shape] {
				continue
			}
			included[shape] = true
			finder.shapeChoices = append(finder.shapeChoices, shape)
			for _, property := range finder.lowering.checker.GetPropertiesOfType(shape) {
				finder.shapeIndex[property.Name()] = append(finder.shapeIndex[property.Name()], shape)
			}
		}
		finder.shapeIndexSize = len(finder.shapes)
	}
	candidates := finder.shapeChoices
	for _, property := range finder.lowering.checker.GetPropertiesOfType(proven) {
		if property.Flags()&ast.SymbolFlagsOptional == 0 && len(finder.shapeIndex[property.Name()]) < len(candidates) {
			candidates = finder.shapeIndex[property.Name()]
		}
	}
	return candidates
}

func (finder *cycleFinder) literalType(proven *checker.Type) *checker.Type {
	if prior := finder.literalTypes[proven]; prior != nil {
		return prior
	}
	if finder.literalTypes == nil {
		finder.literalTypes = map[*checker.Type]*checker.Type{}
	}
	actual := proven
	if proven.Flags()&checker.TypeFlagsObject != 0 &&
		proven.ObjectFlags()&checker.ObjectFlagsObjectLiteral != 0 &&
		!finder.isFunction(proven) &&
		len(finder.lowering.checker.GetIndexInfosOfType(proven)) == 0 {
		properties := finder.lowering.checker.GetPropertiesOfType(proven)
		// A paired setter can have a write type different from its getter's read
		// type. Keep accessor identities rather than reducing them to read slots.
		for _, property := range properties {
			if accessorSymbol(property) {
				finder.literalTypes[proven] = proven
				return proven
			}
		}
		trie := &finder.literalSlots
		for _, property := range properties {
			key := cycleSlotKey{
				flags: property.Flags(),
				held: (property.Flags()&ast.SymbolFlagsMethod == 0 || literalMethod(property)) &&
					!accessorSymbol(property),
				name:     property.Name(),
				proven:   finder.lowering.checker.GetTypeOfSymbol(property),
				optional: property.Flags()&ast.SymbolFlagsOptional != 0,
				readonly: finder.lowering.checker.IsReadonlySymbol(property),
			}
			if trie.next == nil {
				trie.next = map[cycleSlotKey]*cycleSlotTrie{}
			}
			next := trie.next[key]
			if next == nil {
				next = &cycleSlotTrie{}
				trie.next[key] = next
			}
			trie = next
		}
		flags := proven.ObjectFlags()
		if trie.proven == nil {
			trie.proven = map[checker.ObjectFlags]*checker.Type{}
		}
		if prior := trie.proven[flags]; prior != nil {
			actual = prior
		} else {
			trie.proven[flags] = proven
		}
	}
	finder.literalTypes[proven] = actual
	return actual
}

func (finder *cycleFinder) cycleUnproven(kind fresh.WriteKind, holder *checker.Type, name string) *fresh.Write {
	if finder.writes == nil {
		finder.writes = fresh.ProveWrites(finder.lowering.result)
	}
	if finder.writeIndex == nil {
		finder.writeIndex = map[cycleWriteKey][]int{}
		finder.writeCache = map[cycleWriteSlot]*fresh.Write{}
		finder.unknownWrite = -1
		for index, write := range finder.writes {
			if write.Proven {
				continue
			}
			if write.Kind == fresh.WriteUnknown {
				if finder.unknownWrite < 0 {
					finder.unknownWrite = index
				}
				continue
			}
			key := cycleWriteKey{write.Kind, write.Name}
			if write.Kind != fresh.WriteField {
				key.name = ""
			}
			finder.writeIndex[key] = append(finder.writeIndex[key], index)
		}
	}
	slot := cycleWriteSlot{holder, kind, name}
	if write, ok := finder.writeCache[slot]; ok {
		return write
	}
	candidates := finder.writeIndex[cycleWriteKey{kind, name}]
	// A private field has one source symbol and a written name for each native
	// instantiation. Match those names once, preserving the old write order.
	if kind == fresh.WriteField {
		property := finder.lowering.checker.GetPropertyOfType(holder, name)
		if property != nil && len(property.Declarations()) == 1 {
			declared := property.Declarations()[0].Name()
			if declared != nil && declared.Kind == ast.KindPrivateIdentifier {
				candidates = append([]int(nil), candidates...)
				for key, indices := range finder.writeIndex {
					if key.kind == kind && key.name != name &&
						finder.lowering.cycleFieldMatches(holder, name, key.name) {
						candidates = append(candidates, indices...)
					}
				}
			}
		}
	}
	first := finder.unknownWrite
	for _, index := range candidates {
		if first >= 0 && index >= first {
			continue
		}
		write := &finder.writes[index]
		if write.Site == 0 {
			first = index
			continue
		}
		written := finder.lowering.writeSites[write.Site-1].holder
		if written == nil || finder.template(written) || finder.related(holder, written) {
			first = index
		}
	}
	var write *fresh.Write
	if first >= 0 {
		write = &finder.writes[first]
	}
	finder.writeCache[slot] = write
	return write
}

type cycleReach struct {
	from   *checker.Type
	target cycleNode
}

type cycleSlotKey struct {
	flags    ast.SymbolFlags
	held     bool
	name     string
	proven   *checker.Type
	optional bool
	readonly bool
}

type cycleSlotTrie struct {
	next   map[cycleSlotKey]*cycleSlotTrie
	proven map[checker.ObjectFlags]*checker.Type
}

type cycleWriteKey struct {
	kind fresh.WriteKind
	name string
}

type cycleWriteSlot struct {
	holder *checker.Type
	kind   fresh.WriteKind
	name   string
}

// writtenAt names an unproven write: where it is, or, for one lowering didn't record, what it is.
func (finder *cycleFinder) writtenAt(write *fresh.Write) string {
	if write.Site == 0 {
		return "a write in " + finder.lowering.functionName(write.Function)
	}
	return "the write at " + finder.lowering.program.Where(finder.lowering.writeSites[write.Site-1].node)
}

// jsonReferenceReach refuses what an object reference JSON.stringify prints can reach and the
// runtime can't print as Node does, judged as the cycle finder judges reach: through every field,
// element and value, and every object type the program makes that can be seen as a type reached,
// with fields that type doesn't show. A function is left, as Node omits it. It runs after
// graphTypes, so a graph type is known; json_objects.c stops at run time on what a type can't show.
// A first-link lowering's run gathers each read's stop and judges the next read (cycleFinder.stop): a
// read stops at most once, so the reads are judged to the end and ask no run again of their own.
func (finder *cycleFinder) jsonReferenceReach() error {
	for _, read := range finder.lowering.jsonReferenceReads {
		// A first-link lowering passes over a read inside a trapped unit: the unit's stub replaced its code, so it
		// never prints what the value can reach. A live read still stops here, which traps it, and the run again
		// passes over it, where it met the read again, a Gap that abandoned findCycles' judgment (#wavembw, wall 9).
		if finder.lowering.firstLinkSkips(read.node) {
			continue
		}
		seen := map[*checker.Type]bool{}
		queue := []*checker.Type{read.proven}
		for len(queue) != 0 {
			proven := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			if proven == nil || seen[proven] {
				continue
			}
			seen[proven] = true
			reason, next := finder.jsonReach(proven)
			if reason != "" {
				stop := finder.lowering.notYet(read.node, "JSON.stringify "+reason)
				if finder.stop(stop, false) {
					return stop
				}
				break
			}
			queue = append(queue, next...)
		}
	}
	return nil
}

// jsonReach is why JSON.stringify can't print what holds a value of this type, or else the types
// it holds.
func (finder *cycleFinder) jsonReach(proven *checker.Type) (string, []*checker.Type) {
	lowering := finder.lowering
	name := lowering.checker.TypeToString(proven)
	if finder.weak(proven) {
		return "a value that can reach a Weak reference, " +
			name +
			" (Node follows it, so what it reaches could close a cycle)", nil
	}
	if lowering.result.GraphTypes[int(proven.Id())] {
		return "a value that can reach " + name + ", a graph type whose values may form a cycle", nil
	}
	if proven.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		return "", proven.Types()
	}
	if proven.Flags()&checker.TypeFlagsObject == 0 {
		return "", nil
	}
	if len(lowering.checker.GetSignaturesOfType(proven, checker.SignatureKindConstruct)) != 0 {
		return "a value that can reach " + name + ", a class itself", nil
	}
	if finder.isFunction(proven) {
		return "", nil
	}
	if element := lowering.recordElement(proven); element != nil {
		return "", []*checker.Type{element}
	}
	if lowering.isArrayType(proven) || checker.IsTupleType(proven) {
		return "", lowering.checker.GetTypeArguments(proven)
	}
	if lowering.jsonLibrary(proven, map[*checker.Type]bool{}) && !lowering.isLibraryType(proven, errorClasses...) {
		return "a value that can reach " + name + ", a library value whose own fields aren't what Node prints", nil
	}
	// The checker's properties of a class include what its bases declare: a toJSON a base declares is
	// on the prototype chain, and Node calls it as it calls the leaf's own.
	if lowering.checker.GetPropertyOfType(proven, "toJSON") != nil {
		return "a value that can reach " + name + ", which has a toJSON member", nil
	}
	next := []*checker.Type{}
	for _, property := range lowering.checker.GetPropertiesOfType(proven) {
		if accessorSymbol(property) && literalAccessor(property) {
			return "a value that can reach " + name + ", whose own getter Node calls", nil
		}
	}
	for _, field := range finder.fields(proven) {
		next = append(next, lowering.checker.GetTypeOfSymbol(field))
	}
	for _, shape := range finder.shapeCandidates(proven) {
		if shape != proven && lowering.checker.IsTypeAssignableTo(lowering.relatedShape(shape), proven) {
			next = append(next, shape)
		}
	}
	return "", next
}

func (finder *cycleFinder) libraryIteratorMade(node *ast.Node) {
	if node.Kind != ast.KindCallExpression {
		return
	}
	callee := ast.SkipParentheses(node.AsCallExpression().Expression)
	if callee.Kind != ast.KindPropertyAccessExpression {
		return
	}
	access := callee.AsPropertyAccessExpression()
	iterator := finder.lowering.checker.GetTypeAtLocation(node)
	collection := finder.lowering.checker.GetTypeAtLocation(access.Expression)
	if finder.lowering.isLibraryType(iterator, "MapIterator", "SetIterator") &&
		finder.lowering.isLibraryType(collection, "Map", "ReadonlyMap", "Set", "ReadonlySet") {
		finder.libraryIterators = append(finder.libraryIterators, libraryIteratorCapture{iterator, collection})
	}
}

func (finder *cycleFinder) libraryIteratorCaptures(proven *checker.Type) []cycleNode {
	var held []cycleNode
	for _, capture := range finder.libraryIterators {
		if finder.lowering.checker.IsTypeAssignableTo(capture.iterator, proven) {
			held = append(held, cycleNode{proven: capture.collection})
		}
	}
	return held
}

func (finder *cycleFinder) programShapes(candidates []cycleNode) *programShapeIndex {
	index := &programShapeIndex{
		finder: finder,
		types:  map[*checker.Type]*programShape{},
		cache:  map[string][]cycleNode{},
	}
	groups := map[string]*programShape{}
	for _, candidate := range candidates {
		subjectType := candidate.proven
		if subjectType == nil ||
			subjectType.Flags()&checker.TypeFlagsObject == 0 ||
			finder.weak(subjectType) ||
			finder.template(subjectType) ||
			finder.isFunction(subjectType) ||
			finder.programScalarStorage(subjectType) {
			continue
		}
		shape := index.shape(subjectType)
		group := groups[shape.key]
		if group == nil {
			group = shape
			groups[shape.key] = group
			index.groups = append(index.groups, group)
		}
		group.candidates = append(group.candidates, candidate)
	}
	return index
}

// noteRecordSlot keeps a seed whose written value may be a record, with the record types it can write,
// for judgeRecordSlots to judge once graphTypes has selected the program's graph types. The types are
// read here, as the seed is found, before graphTypes adds the allocation views it selects among.
func (finder *cycleFinder) noteRecordSlot(value, holder *checker.Type, write *fresh.Write) {
	records := append(finder.heldRecords(value), finder.writtenRecords(value, holder, write)...)
	if len(records) != 0 {
		finder.recordSlots = append(finder.recordSlots, recordSlotNote{write: write, local: -1, records: records})
	}
}

// noteRecordCell keeps a seeded captured cell the program assigns again with a value that can be a
// record, with the record types it can hold, for judgeRecordSlots.
func (finder *cycleFinder) noteRecordCell(local int, proven *checker.Type) {
	if records := finder.heldRecords(proven); len(records) != 0 && finder.reassigned(local) {
		finder.recordCells = append(finder.recordCells, recordSlotNote{local: local, records: records})
	}
}

// judgeRecordSlots keeps in recordStop the first seed, then the first seeded captured cell, that can
// hold a record of a type graphTypes didn't select, for graphTypes to return after the boundary's
// refusals. A record of a selected type is a graph member: its literal is made in a graph region
// (ir.RecordLiteral's GraphTypes, native emit_records.go's dictionaryLiteral), its writes are seeded
// where they're made (graph_flow.go's collect), and follow plans every other maker of it or stops at
// its demand, so it's on a cycle as any member is (#1vb0x5s). A record of any other type is a counted
// allocation, so a cycle closed by writing one into a graph slot keeps it inside the region and leaks
// it: a.r = { k: a.next.slice() } freed 5 of 20 by the counted build before records joined graph
// regions (#a9e21hc). A record a cycle's types only pass near, never written into a slot on it
// (method_bind.a's dictionary, reached through function values), isn't on any cycle at run time, so it
// lowers.
func (finder *cycleFinder) judgeRecordSlots() {
	for _, note := range finder.recordSlots {
		if !finder.unselectedRecord(note.records) {
			continue
		}
		what := "a record written into a graph slot, where " +
			finder.writtenAt(note.write) +
			" may close a cycle through it, in a graph program: a record of a type the program's graph doesn't select can't join a graph region"
		if note.write.Site == 0 {
			// A write lowering didn't record: still stopped, at the program, and writtenAt names its function.
			finder.recordStop = &NotYet{Where: finder.lowering.result.Source, What: what}
			return
		}
		finder.recordStop = finder.lowering.notYet(finder.lowering.writeSites[note.write.Site-1].node, what)
		return
	}
	// A captured cell assigned again with a value that can be a record seeds a cycle through that record.
	for _, note := range finder.recordCells {
		if finder.unselectedRecord(note.records) {
			finder.recordStop = finder.lowering.notYet(finder.lowering.localNodes[note.local], "a record held by '"+
				finder.lowering.result.Locals[note.local].Name+
				"', a variable a function value captures and the program assigns again, on a cycle, in a graph program: a record of a type the program's graph doesn't select can't join a graph region")
			return
		}
	}
}

// unselectedRecord reports whether any of records is a type graphTypes didn't select, or one the checker
// didn't name, which fails closed.
func (finder *cycleFinder) unselectedRecord(records []*checker.Type) bool {
	for _, record := range records {
		if record == nil || !finder.recordSelected(record) {
			return true
		}
	}
	return false
}

// recordSelected reports whether graphTypes selected a record type, by its own identity or by the
// concrete one a record literal's GraphTypes names (lowering_records.go's recordLiteral).
func (finder *cycleFinder) recordSelected(record *checker.Type) bool {
	return finder.lowering.result.GraphTypes[int(record.Id())] ||
		finder.lowering.result.GraphTypes[int(finder.lowering.concrete(record).Id())]
}

// recordElements is the value types of the records a value of the type can be: its own, or each record
// arm's of a union.
func (finder *cycleFinder) recordElements(proven *checker.Type) []*checker.Type {
	if element := finder.lowering.recordElement(proven); element != nil {
		return []*checker.Type{element}
	}
	var elements []*checker.Type
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range proven.Types() {
			if element := finder.lowering.recordElement(member); element != nil {
				elements = append(elements, element)
			}
		}
	}
	return elements
}

// heldRecords is the record types a value of the type can be, or a container a write makes whole around
// one can hold: a union's record members, and an array's, a tuple's, a map's or a set's type arguments
// that are or hold one. It doesn't look through an object's fields or a function's captures, where
// reachedRecords finds a record held deeper.
func (finder *cycleFinder) heldRecords(proven *checker.Type) []*checker.Type {
	var records []*checker.Type
	finder.heldRecordsSeen(proven, map[*checker.Type]bool{}, &records)
	return records
}

// heldRecordsSeen is heldRecords' walk, which adds each record type it finds to records.
// Mutates: seen is the walk's record of the types it has met, shared down the recursion so a type that holds
// itself ends the walk.
// Mutates: records is the list heldRecords gives back, which each step of the walk adds to.
func (finder *cycleFinder) heldRecordsSeen(
	proven *checker.Type,
	seen map[*checker.Type]bool,
	records *[]*checker.Type,
) {
	if proven == nil || seen[proven] {
		return
	}
	seen[proven] = true
	if finder.lowering.recordElement(proven) != nil {
		*records = append(*records, proven)
		return
	}
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range proven.Types() {
			finder.heldRecordsSeen(member, seen, records)
		}
		return
	}
	if finder.lowering.isArrayType(proven) {
		finder.heldRecordsSeen(finder.lowering.elementTypeOfArray(proven), seen, records)
		return
	}
	if checker.IsTupleType(proven) ||
		finder.lowering.isLibraryType(proven, "Map", "ReadonlyMap", "Set", "ReadonlySet") {
		for _, argument := range finder.lowering.checker.GetTypeArguments(proven) {
			finder.heldRecordsSeen(argument, seen, records)
		}
	}
}

// reassigned reports whether a local is assigned after its declaration anywhere in the program: an
// ir.Assign to it, which can put a record into a cell a function value already captures (let r; const `finder` =
// () => r; r = { `finder` }). A captured local only ever bound by its declaration, such as the receiver bind
// keeps (method_bind.a's bound_value), isn't stopped here. A record that reaches its own cell through
// its initializer (a hoisted function, or a closure the literal makes) is on the cell's cycle component,
// so its type is selected and it's a graph member (#1vb0x5s).
func (finder *cycleFinder) reassigned(local int) bool {
	if finder.assigned == nil {
		finder.assigned = map[int]bool{}
		visit := func(node any) bool {
			if assign, ok := node.(ir.Assign); ok {
				finder.assigned[assign.Local] = true
			}
			return true
		}
		walk(finder.lowering.result.Main, visit)
		for _, function := range finder.lowering.result.Functions {
			walk(function.Body, visit)
		}
	}
	return finder.assigned[local]
}

// recordWritten reports whether lowering made any write into a record: a write site whose holder is a
// record, or a union with a record among its members (set, defineHidden, ??=, a computed key, or the
// entries form's field write). Object.assign with a record as its target never lowers, so it makes no
// write site: it's NotYet in lowering_records.go's recordObjectCallArguments. It fails closed: a record written
// anywhere makes every empty literal count.
func (finder *cycleFinder) recordWritten() bool {
	if finder.recordWrites == 0 {
		finder.recordWrites = -1
		for _, site := range finder.lowering.writeSites {
			if site.holder != nil && len(finder.recordElementsOf(site.holder)) != 0 {
				finder.recordWrites = 1
				break
			}
		}
	}
	return finder.recordWrites > 0
}

// recordElementsOf is the value types of the records a value of the type can be: its own, or each record
// arm's of a union.
func (finder *cycleFinder) recordElementsOf(proven *checker.Type) []*checker.Type {
	if element := finder.lowering.recordElement(proven); element != nil {
		return []*checker.Type{element}
	}
	var elements []*checker.Type
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range proven.Types() {
			if element := finder.lowering.recordElement(member); element != nil {
				elements = append(elements, element)
			}
		}
	}
	return elements
}

// reachedRecords is the record types the program makes that a value written into a seed's slot can
// reach and that are themselves on the cycle, their values reaching the slot's holder back, by any road
// the finder follows: an object's field, every shape seen as the slot's type (a field a view omits),
// union members, collections' arguments, record elements and the cells function values capture.
// heldRecords asks only the slot's own type, so a.box = { r: { k: a } } and a.count = () => rec, rec a
// record holding a, lowered and leaked: 22 of 102 and 22 of 92 freed by the counted build on main
// 8e3a784a (#t5q4prw). It's asked at the seeds, the writes slotsOf finds may close a cycle, never at
// every record made: a record whose types only pass near a cycle, written into no seed, isn't on one,
// and lowers (method_bind.a's dictionary, #a9e21hc's control). A record type the checker didn't name is
// a nil one, which judgeRecordSlots fails closed on. found is the types already reached, which it adds to.
// Mutates: found is the caller's set of record types already reached, shared across its seeds so each is
// added once.
// Mutates: records is the caller's list of the record types reached, which this adds each new one to.
func (finder *cycleFinder) reachedRecords(
	value, holder *checker.Type,
	found map[*checker.Type]bool,
	records *[]*checker.Type,
) {
	for index := range finder.lowering.graphRecords {
		// An empty literal holds nothing when it's made, and in a program that writes into no record it
		// holds nothing ever, so nothing in it can lead back to the holder: the empty r: {} a graph object
		// starts with and never writes stops nothing (TestGraphFlowWriters' programs, a false stop at
		// 7e4d4fb9). Once any record is written, an empty one counts as any other: a write into it is a seed
		// of its own, judged by the record's selection, but it can still put a container on the cycle that
		// a later write into that container closes, which only this stop sees for a record of a type the
		// graph didn't select (Language's e05 on #t5q4prw). TestGraphEmptyRecordFilledLaterStops holds every
		// road that fills one.
		if finder.lowering.graphRecords[index].empty && !finder.recordWritten() {
			continue
		}
		record := finder.lowering.graphRecords[index].record
		if found[record] {
			continue
		}
		// A record the slot reaches whose values can't lead back to the holder isn't on this cycle: a
		// graph object's record of strings. Both reaches are the finder's, so a view hides neither.
		var element *checker.Type
		if record != nil {
			element = finder.lowering.recordElement(record)
		}
		if element == nil ||
			(finder.reaches(value, cycleNode{proven: record}) && finder.reaches(element, cycleNode{proven: holder})) {
			found[record] = true
			*records = append(*records, record)
		}
	}
}

// writtenRecords is reachedRecords asked of what the seed's writes actually put in the slot, where that
// can be read precisely, and of the slot's type otherwise. A function type links to every closure the
// program makes that fits it, so a field of function type reaches any record a fitting closure
// captures, even one no write ever stores there: method_bind.a writes replaceable.m = (): string =>
// "second", capturing nothing, and the program's bind of a dictionary record fits the same type
// (#t5q4prw, J-1qhv2fc). The precise reading is for one form only: a field written by a plain =, every
// unproven write to it a function literal (arrow or function expression) or a named function's
// identifier. Then the slot holds those functions' own captured cells, and each cell is followed by the
// finder from there. Every other form, a closure reached through a variable, a parameter, a field read
// or a call's result (a bind among them), an element, a Set or a Map, falls back to the slot's type,
// failing closed.
func (finder *cycleFinder) writtenRecords(value, holder *checker.Type, write *fresh.Write) []*checker.Type {
	var records []*checker.Type
	found := map[*checker.Type]bool{}
	cells, precise := finder.writtenFunctionCells(holder, write)
	if !precise {
		finder.reachedRecords(value, holder, found, &records)
		return records
	}
	seen := map[cycleNode]bool{}
	queue := make([]cycleNode, 0, len(cells))
	for _, cell := range cells {
		queue = append(queue, cycleNode{cell: cell + 1})
	}
	for len(queue) != 0 {
		node := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if seen[node] {
			continue
		}
		seen[node] = true
		if node.proven != nil {
			finder.reachedRecords(node.proven, holder, found, &records)
			continue
		}
		queue = append(queue, finder.reachLinks(node)...)
	}
	return records
}

// writtenFunctionCells is the cells captured by every function value the seed's field writes store,
// with precise false when any of them isn't one writtenRecords reads precisely. Every unproven
// write of the field's name is read, a superset of the slot's own (cycleUnproven picks one of them), so
// a write to a like-named field elsewhere can only add cells. An unknown write, or one lowering kept no
// site for, isn't readable, and neither is a private field, whose writes carry a name for each native
// instantiation that cycleUnproven matches and a name match here wouldn't.
func (finder *cycleFinder) writtenFunctionCells(holder *checker.Type, write *fresh.Write) ([]int, bool) {
	if write == nil || write.Kind != fresh.WriteField || finder.unknownWrite >= 0 {
		return nil, false
	}
	property := finder.lowering.checker.GetPropertyOfType(holder, write.Name)
	if property == nil || len(property.Declarations()) != 1 {
		return nil, false
	}
	if declared := property.Declarations()[0].Name(); declared == nil || declared.Kind == ast.KindPrivateIdentifier {
		return nil, false
	}
	var cells []int
	for index := range finder.writes {
		each := &finder.writes[index]
		if each.Proven || each.Kind != fresh.WriteField || each.Name != write.Name {
			continue
		}
		if each.Site == 0 {
			return nil, false
		}
		function := finder.assignedFunction(finder.lowering.writeSites[each.Site-1].node)
		if function < 0 {
			return nil, false
		}
		cells = append(cells, finder.lowering.result.Functions[function].Environment...)
	}
	return cells, true
}

// assignedFunction is the function lowered for what a plain = stores into receiver's field, when that
// is a function literal or a named function's identifier, or -1.
func (finder *cycleFinder) assignedFunction(receiver *ast.Node) int {
	if receiver == nil || receiver.Parent == nil {
		return -1
	}
	access := receiver.Parent
	switch access.Kind {
	case ast.KindPropertyAccessExpression:
		if access.AsPropertyAccessExpression().Expression != receiver {
			return -1
		}
	case ast.KindElementAccessExpression:
		if access.AsElementAccessExpression().Expression != receiver {
			return -1
		}
	default:
		return -1
	}
	assignment := access.Parent
	if assignment == nil ||
		assignment.Kind != ast.KindBinaryExpression ||
		assignment.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsToken ||
		assignment.AsBinaryExpression().Left != access {
		return -1
	}
	written := ast.SkipParentheses(assignment.AsBinaryExpression().Right)
	target := written
	switch written.Kind {
	case ast.KindArrowFunction, ast.KindFunctionExpression:
	case ast.KindIdentifier:
		symbol := finder.lowering.symbol(written)
		if symbol == nil ||
			len(symbol.Declarations()) != 1 ||
			symbol.Declarations()[0].Kind != ast.KindFunctionDeclaration {
			return -1
		}
		target = symbol.Declarations()[0]
	default:
		return -1
	}
	for _, closure := range finder.lowering.closureRecords {
		if closure.node == target {
			return closure.function
		}
	}
	return -1
}
